package parser

import (
	"fmt"
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/dialect"
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// Parser is a port of Python sqlglot's recursive-descent Parser. Parse
// errors propagate as panics carrying *ParseError (mirroring Python
// exceptions) and are recovered at the public entry points.
type Parser struct {
	ErrorLevel          ErrorLevel
	ErrorMessageContext int
	MaxErrors           int

	DialectName string
	settings    *Settings
	flags       *dialect.Flags
	over        *Overrides

	sql    string
	errors []*ParseError

	tokens         []tokens.Token
	tokensSize     int
	index          int
	curr           tokens.Token
	next           tokens.Token
	prev           tokens.Token
	prevComments   []string
	pipeCteCounter int
	chunks         [][]tokens.Token
	chunkIndex     int

	// builderArgsOverride mirrors Python FUNCTIONS builders mutating their
	// args list in place (e.g. build_json_extract_path's `del args[2:]`,
	// done to avoid failing in the expression validator due to the arg
	// count). A builder sets it; parseFunctionCall consumes it before
	// validating.
	builderArgsOverride []any

	// funcValidationArgs lets a FUNCTIONS builder narrow the argument list
	// used for arity validation, mirroring Python builders that pop consumed
	// entries from the shared args list (e.g. TSQL's HASHBYTES).
	funcValidationArgs []any
}

// RenderSQL is wired by the top-level sqlglot package to the generator
// (parser cannot import generator without a cycle). It is used by the few
// dialect overrides that render SQL while parsing, mirroring Python's
// self.dialect.generate(...).
var RenderSQL func(dialectName string, e *exp.Expression, normalizeFunctions string) (string, error)

// GeneratorTypeMapping exposes the generator's per-dialect TYPE_MAPPING to
// parser-side cast elision checks; wired by the top-level package.
var GeneratorTypeMapping func(dialectName string) map[exp.DType]string

// New creates a parser for the given dialect name ("" = base sqlglot).
func New(dialectName string) (*Parser, error) {
	settings := SettingsFor(dialectName)
	flags := dialect.FlagsFor(dialectName)
	if settings == nil || flags == nil {
		return nil, fmt.Errorf("parser: unknown dialect %q", dialectName)
	}
	return &Parser{
		ErrorLevel:          ErrorLevelImmediate,
		ErrorMessageContext: 100,
		MaxErrors:           3,
		DialectName:         dialectName,
		settings:            settings,
		flags:               flags,
		over:                overridesFor(dialectName),
	}, nil
}

func (p *Parser) reset() {
	p.sql = ""
	p.errors = nil
	p.tokens = nil
	p.tokensSize = 0
	p.index = 0
	p.curr = tokens.Sentinel
	p.next = tokens.Sentinel
	p.prev = tokens.Sentinel
	p.prevComments = nil
	p.pipeCteCounter = 0
	p.chunks = nil
	p.chunkIndex = 0
}

func (p *Parser) advance(times int) {
	index := p.index + times
	p.index = index
	if index < p.tokensSize {
		p.curr = p.tokens[index]
	} else {
		p.curr = tokens.Sentinel
	}
	if index+1 < p.tokensSize {
		p.next = p.tokens[index+1]
	} else {
		p.next = tokens.Sentinel
	}
	if index > 0 {
		p.prev = p.tokens[index-1]
		p.prevComments = p.tokens[index-1].Comments
	} else {
		p.prev = tokens.Sentinel
		p.prevComments = nil
	}
}

func (p *Parser) advanceChunk() {
	p.index = -1
	p.tokens = p.chunks[p.chunkIndex]
	p.tokensSize = len(p.tokens)
	p.chunkIndex++
	p.advance(1)
}

func (p *Parser) retreat(index int) {
	if index != p.index {
		p.advance(index - p.index)
	}
}

func (p *Parser) addComments(expression *exp.Expression) {
	if expression != nil && len(p.prevComments) > 0 {
		expression.AddComments(p.prevComments, false)
		p.prevComments = nil
	}
}

func (p *Parser) match(tokenType tokens.TokenType) bool {
	if p.curr.Type == tokenType {
		p.advance(1)
		return true
	}
	return false
}

// matchNA is match(advance=False).
func (p *Parser) matchNA(tokenType tokens.TokenType) bool {
	return p.curr.Type == tokenType
}

// matchExpr is match(..., expression=...): attaches pending comments to the
// expression on a match.
func (p *Parser) matchExpr(tokenType tokens.TokenType, expression *exp.Expression) bool {
	if p.curr.Type == tokenType {
		p.advance(1)
		p.addComments(expression)
		return true
	}
	return false
}

func (p *Parser) matchSet(types map[tokens.TokenType]bool) bool {
	if types[p.curr.Type] {
		p.advance(1)
		return true
	}
	return false
}

func (p *Parser) matchSetNA(types map[tokens.TokenType]bool) bool {
	return types[p.curr.Type]
}

func (p *Parser) matchPair(a, b tokens.TokenType) bool {
	if p.curr.Type == a && p.next.Type == b {
		p.advance(2)
		return true
	}
	return false
}

func (p *Parser) matchPairNA(a, b tokens.TokenType) bool {
	return p.curr.Type == a && p.next.Type == b
}

func (p *Parser) matchTexts(texts map[string]bool) bool {
	if p.curr.Type != tokens.STRING && texts[strings.ToUpper(p.curr.Text)] {
		p.advance(1)
		return true
	}
	return false
}

func (p *Parser) matchTextsNA(texts map[string]bool) bool {
	return p.curr.Type != tokens.STRING && texts[strings.ToUpper(p.curr.Text)]
}

func (p *Parser) matchTextSeq(texts ...string) bool {
	index := p.index
	for _, text := range texts {
		if p.curr.Type != tokens.STRING && strings.ToUpper(p.curr.Text) == text {
			p.advance(1)
		} else {
			p.retreat(index)
			return false
		}
	}
	return true
}

// matchTextSeqNA is matchTextSeq(advance=False).
func (p *Parser) matchTextSeqNA(texts ...string) bool {
	index := p.index
	if !p.matchTextSeq(texts...) {
		return false
	}
	p.retreat(index)
	return true
}

func (p *Parser) matchText(text string) bool { return p.matchTextSeq(text) }

func (p *Parser) matchLParen() {
	if !p.match(tokens.L_PAREN) {
		p.raiseError("Expecting (", nil)
	}
}

func (p *Parser) matchRParen() {
	if !p.match(tokens.R_PAREN) {
		p.raiseError("Expecting )", nil)
	}
}

// matchRParenExpr also attaches pending comments to expression.
func (p *Parser) matchRParenExpr(expression *exp.Expression) {
	if !p.matchExpr(tokens.R_PAREN, expression) {
		p.raiseError("Expecting )", nil)
	}
}

func (p *Parser) isConnected() bool {
	return p.prev.Valid() && p.curr.Valid() && p.prev.End+1 == p.curr.Start
}

func (p *Parser) findSQL(start, end tokens.Token) string {
	runes := []rune(p.sql)
	from := start.Start
	to := end.End + 1
	if from < 0 {
		from = 0
	}
	if to > len(runes) {
		to = len(runes)
	}
	if from > to {
		return ""
	}
	return string(runes[from:to])
}

// raiseError mirrors Parser.raise_error: with ErrorLevelImmediate it panics,
// otherwise it records the error.
func (p *Parser) raiseError(message string, token *tokens.Token) {
	var tok tokens.Token
	switch {
	case token != nil && token.Valid():
		tok = *token
	case p.curr.Valid():
		tok = p.curr
	case p.prev.Valid():
		tok = p.prev
	}

	err := &ParseError{
		Message:     fmt.Sprintf("%s. Line %d, Col: %d.", message, tok.Line, tok.Col),
		Description: message,
		Line:        tok.Line,
		Col:         tok.Col,
	}

	if p.ErrorLevel == ErrorLevelImmediate {
		raiseParseError(err)
	}
	p.errors = append(p.errors, err)
}

func (p *Parser) validateExpression(expression *exp.Expression, args []any) *exp.Expression {
	if p.ErrorLevel != ErrorLevelIgnore {
		for _, message := range expression.ErrorMessages(args) {
			p.raiseError(message, nil)
		}
	}
	return expression
}

// tryParse runs parseMethod with ErrorLevelImmediate, returning nil (and
// restoring the cursor) if it raises.
func (p *Parser) tryParse(parseMethod func() *exp.Expression, retreat bool) (result *exp.Expression) {
	index := p.index
	errorLevel := p.ErrorLevel
	p.ErrorLevel = ErrorLevelImmediate

	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(*ParseError); !ok {
				panic(r)
			}
			result = nil
		}
		if result == nil || retreat {
			p.retreat(index)
		}
		p.ErrorLevel = errorLevel
	}()

	return parseMethod()
}

// expression mirrors Parser.expression: sets positions from token, attaches
// comments, and validates.
func (p *Parser) expression(instance *exp.Expression, token *tokens.Token, comments []string) *exp.Expression {
	if token != nil && token.Valid() {
		updatePositions(instance, *token)
	}
	if len(comments) > 0 {
		instance.AddComments(comments, false)
	} else {
		p.addComments(instance)
	}
	if !instance.Kind().IsPrimitive() {
		instance = p.validateExpression(instance, nil)
	}
	return instance
}

// expr is the common expression() call shape with no token or comments.
func (p *Parser) expr(instance *exp.Expression) *exp.Expression {
	return p.expression(instance, nil, nil)
}

func updatePositions(e *exp.Expression, token tokens.Token) {
	e.UpdatePositions(token.Line, token.Col, token.Start, token.End)
}

// Parse parses tokens into one syntax tree per statement.
func (p *Parser) Parse(rawTokens []tokens.Token, sql string) (result []*exp.Expression, err error) {
	defer func() {
		if r := recover(); r != nil {
			if perr, ok := r.(*ParseError); ok {
				result = nil
				err = perr
				return
			}
			panic(r)
		}
	}()
	if p.over != nil && p.over.Parse != nil {
		return p.over.Parse(p, rawTokens, sql), nil
	}
	return p.parseInternal((*Parser).parseStatement, rawTokens, sql), nil
}

func (p *Parser) parseInternal(parseMethod func(*Parser) *exp.Expression, rawTokens []tokens.Token, sql string) []*exp.Expression {
	p.reset()
	p.sql = sql

	total := len(rawTokens)
	chunks := [][]tokens.Token{{}}
	for i, token := range rawTokens {
		if token.Type == tokens.SEMICOLON {
			if len(token.Comments) > 0 {
				chunks = append(chunks, []tokens.Token{token})
			}
			if i < total-1 {
				chunks = append(chunks, []tokens.Token{})
			}
		} else {
			chunks[len(chunks)-1] = append(chunks[len(chunks)-1], token)
		}
	}
	p.chunks = chunks

	return p.parseBatchStatements(parseMethod, false)
}

func (p *Parser) parseBatchStatements(parseMethod func(*Parser) *exp.Expression, sepFirstStatement bool) []*exp.Expression {
	var expressions []*exp.Expression

	// Chunkification binds if/while statements with the first statement of
	// the body.
	if sepFirstStatement {
		p.match(tokens.BEGIN)
		expressions = append(expressions, parseMethod(p))
	}

	chunksLength := len(p.chunks)
	for p.chunkIndex < chunksLength {
		p.advanceChunk()

		if p.matchNA(tokens.ELSE) {
			return expressions
		}

		if len(expressions) > 0 && !p.next.Valid() && p.match(tokens.END) {
			expressions = append(expressions, exp.New(exp.EndStatement))
			continue
		}

		expressions = append(expressions, parseMethod(p))

		if p.index < p.tokensSize {
			p.raiseError("Invalid expression / Unexpected token", nil)
		}

		p.checkErrors()
	}

	return expressions
}

func (p *Parser) checkErrors() {
	if p.ErrorLevel == ErrorLevelRaise && len(p.errors) > 0 {
		messages := make([]string, 0, min(len(p.errors), p.MaxErrors))
		for i, e := range p.errors {
			if i >= p.MaxErrors {
				break
			}
			messages = append(messages, e.Message)
		}
		raiseParseError(&ParseError{Message: strings.Join(messages, "\n\n")})
	}
}

func (p *Parser) warnUnsupported() {
	// Python logs a warning here; the Go port stays silent (the Command
	// fallback itself preserves the behavior that matters).
}

func (p *Parser) parseCommand() *exp.Expression {
	p.warnUnsupported()
	comments := p.prevComments
	return p.expression(
		exp.New(exp.Command,
			"this", strings.ToUpper(p.prev.Text),
			"expression", anyOrNil(p.parseString()),
		),
		nil,
		comments,
	)
}

func (p *Parser) parseAsCommand(start tokens.Token) *exp.Expression {
	for p.curr.Valid() {
		p.advance(1)
	}
	text := []rune(p.findSQL(start, p.prev))
	size := len([]rune(start.Text))
	p.warnUnsupported()
	return exp.New(exp.Command,
		"this", string(text[:min(size, len(text))]),
		"expression", string(text[min(size, len(text)):]),
	)
}

// anyOrNil converts a typed nil *exp.Expression into an untyped nil so arg
// values compare correctly against nil.
func anyOrNil(e *exp.Expression) any {
	if e == nil {
		return nil
	}
	return e
}
