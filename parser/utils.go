package parser

import (
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// This file ports Parser's shared utilities: the small dispatch tables
// (string/numeric/primary/placeholder/unary parsers), csv/wrapped helpers,
// id_var/var/identifier parsing, and the statement spine.

func (p *Parser) parseStatementBase() *exp.Expression {
	if !p.curr.Valid() {
		return nil
	}

	if p.matchSet(p.settings.StatementParsersKeys) {
		comments := p.prevComments
		stmt := p.statementParser(p.prev.Type)
		stmt.AddComments(comments, true)
		return stmt
	}

	if p.matchSet(p.tokenizerCommands()) {
		return p.parseCommand()
	}

	if p.matchTextSeq("WHILE") {
		return p.parseWhileblock()
	}

	expression := p.parseExpression()
	if expression != nil {
		expression = p.parseSetOperations(expression)
	} else {
		expression = p.parseSelect(false, false, true, true)
	}

	if expression.Is(exp.Subquery) && p.matchNA(tokens.PIPE_GT) {
		expression = p.parsePipeSyntaxQuery(expression)
	}

	return p.parseQueryModifiers(expression)
}

// statementParser dispatches STATEMENT_PARSERS after the token was matched.
func (p *Parser) statementParser(tt tokens.TokenType) *exp.Expression {
	if p.over != nil && p.over.StatementParsers != nil {
		if f, ok := p.over.StatementParsers[tt]; ok {
			return f(p)
		}
	}

	switch tt {
	case tokens.ALTER:
		return p.parseAlter()
	case tokens.ANALYZE:
		return p.parseAnalyze()
	case tokens.BEGIN:
		return p.parseTransaction()
	case tokens.CACHE:
		return p.parseCache()
	case tokens.COMMENT:
		return p.parseComment(true)
	case tokens.COMMIT, tokens.ROLLBACK:
		return p.parseCommitOrRollback()
	case tokens.COPY:
		return p.parseCopy()
	case tokens.CREATE:
		return p.parseCreate()
	case tokens.DELETE:
		return p.parseDelete()
	case tokens.DESC, tokens.DESCRIBE:
		return p.parseDescribe()
	case tokens.DROP:
		return p.parseDrop(false)
	case tokens.GRANT:
		return p.parseGrant()
	case tokens.REVOKE:
		return p.parseRevoke()
	case tokens.INSERT:
		return p.parseInsert()
	case tokens.KILL:
		return p.parseKill()
	case tokens.LOAD:
		return p.parseLoad()
	case tokens.MERGE:
		return p.parseMerge()
	case tokens.PIVOT:
		return p.parseSimplifiedPivot(false)
	case tokens.PRAGMA:
		return p.expr(exp.New(exp.Pragma, "this", p.parseExpression()))
	case tokens.REFRESH:
		return p.parseRefresh()
	case tokens.SET:
		return p.parseSet()
	case tokens.TRUNCATE:
		return p.parseTruncateTable()
	case tokens.UNCACHE:
		return p.parseUncache()
	case tokens.UNPIVOT:
		return p.parseSimplifiedPivot(true)
	case tokens.UPDATE:
		return p.parseUpdate()
	case tokens.USE:
		return p.parseUse()
	case tokens.SEMICOLON:
		return exp.New(exp.Semicolon)
	}
	p.raiseError("No statement parser for "+tt.String(), nil)
	return nil
}

func (p *Parser) tokenizerCommands() map[tokens.TokenType]bool {
	if settings := tokens.SettingsFor(p.DialectName); settings != nil {
		return settings.Commands
	}
	return nil
}

// parseString mirrors _parse_string (STRING_PARSERS dispatch).
func (p *Parser) parseString() *exp.Expression {
	if p.matchSet(p.settings.StringParsersKeys) {
		return p.stringParser(p.prev.Type, p.prev)
	}
	return p.parsePlaceholder()
}

func (p *Parser) stringParser(tt tokens.TokenType, token tokens.Token) *exp.Expression {
	if p.over != nil && p.over.StringParsers != nil {
		if f, ok := p.over.StringParsers[tt]; ok {
			return f(p, token)
		}
	}

	switch tt {
	case tokens.HEREDOC_STRING, tokens.RAW_STRING:
		return p.expression(exp.New(exp.RawString, "this", token.Text), &token, nil)
	case tokens.NATIONAL_STRING:
		return p.expression(exp.New(exp.National, "this", token.Text), &token, nil)
	case tokens.STRING:
		return p.expression(exp.New(exp.Literal, "this", token.Text, "is_string", true), &token, nil)
	case tokens.UNICODE_STRING:
		var escape any
		if p.matchTextSeq("UESCAPE") {
			escape = p.parseString()
		}
		return p.expression(
			exp.New(exp.UnicodeString, "this", token.Text, "escape", escape), &token, nil)
	}
	return nil
}

// parseNumber mirrors _parse_number (NUMERIC_PARSERS dispatch).
func (p *Parser) parseNumber() *exp.Expression {
	if p.matchSet(p.settings.NumericParsersKeys) {
		return p.numericParser(p.prev.Type, p.prev)
	}
	return p.parsePlaceholder()
}

func (p *Parser) numericParser(tt tokens.TokenType, token tokens.Token) *exp.Expression {
	if p.over != nil && p.over.NumericParsers != nil {
		if f, ok := p.over.NumericParsers[tt]; ok {
			return f(p, token)
		}
	}

	switch tt {
	case tokens.BIT_STRING:
		return p.expression(exp.New(exp.BitString, "this", token.Text), &token, nil)
	case tokens.BYTE_STRING:
		var isBytes any
		if p.flags.ByteStringIsBytesType {
			isBytes = true
		}
		return p.expression(exp.New(exp.ByteString, "this", token.Text, "is_bytes", isBytes), &token, nil)
	case tokens.HEX_STRING:
		var isInteger any
		if p.flags.HexStringIsIntegerType {
			isInteger = true
		}
		return p.expression(exp.New(exp.HexString, "this", token.Text, "is_integer", isInteger), &token, nil)
	case tokens.NUMBER:
		return p.expression(exp.New(exp.Literal, "this", token.Text, "is_string", false), &token, nil)
	}
	return nil
}

// primaryParser dispatches PRIMARY_PARSERS for a matched token.
func (p *Parser) primaryParser(tt tokens.TokenType, token tokens.Token) *exp.Expression {
	if p.over != nil && p.over.PrimaryParsers != nil {
		if f, ok := p.over.PrimaryParsers[tt]; ok {
			return f(p, token)
		}
	}

	switch tt {
	case tokens.HEREDOC_STRING, tokens.RAW_STRING, tokens.NATIONAL_STRING, tokens.STRING,
		tokens.UNICODE_STRING:
		return p.stringParser(tt, token)
	case tokens.BIT_STRING, tokens.BYTE_STRING, tokens.HEX_STRING, tokens.NUMBER:
		return p.numericParser(tt, token)
	case tokens.INTRODUCER:
		return p.parseIntroducer(token)
	case tokens.NULL:
		return p.expr(exp.New(exp.Null))
	case tokens.TRUE:
		return p.expr(exp.New(exp.Boolean, "this", true))
	case tokens.FALSE:
		return p.expr(exp.New(exp.Boolean, "this", false))
	case tokens.SESSION_PARAMETER:
		return p.parseSessionParameter()
	case tokens.STAR:
		return p.parseStarOps()
	}
	return nil
}

// unaryParser dispatches UNARY_PARSERS for a matched token.
func (p *Parser) unaryParser(tt tokens.TokenType) *exp.Expression {
	if p.over != nil && p.over.UnaryParsers != nil {
		if f, ok := p.over.UnaryParsers[tt]; ok {
			return f(p)
		}
	}

	switch tt {
	case tokens.PLUS:
		return p.parseUnary() // Unary + is handled as a no-op
	case tokens.NOT:
		return p.expr(exp.New(exp.Not, "this", p.parseEquality()))
	case tokens.TILDE:
		return p.expr(exp.New(exp.BitwiseNot, "this", p.parseUnary()))
	case tokens.DASH:
		return p.expr(exp.New(exp.Neg, "this", p.parseUnary()))
	case tokens.PIPE_SLASH:
		return p.expr(exp.New(exp.Sqrt, "this", p.parseUnary()))
	case tokens.DPIPE_SLASH:
		return p.expr(exp.New(exp.Cbrt, "this", p.parseUnary()))
	}
	return nil
}

// parsePlaceholder mirrors _parse_placeholder (PLACEHOLDER_PARSERS dispatch).
func (p *Parser) parsePlaceholder() *exp.Expression {
	if p.matchSet(p.settings.PlaceholderParsersKeys) {
		placeholder := p.placeholderParser(p.prev.Type)
		if placeholder != nil {
			return placeholder
		}
		p.advance(-1)
	}
	return nil
}

func (p *Parser) placeholderParser(tt tokens.TokenType) *exp.Expression {
	if p.over != nil && p.over.PlaceholderParsers != nil {
		if f, ok := p.over.PlaceholderParsers[tt]; ok {
			return f(p)
		}
	}

	switch tt {
	case tokens.PLACEHOLDER:
		return p.expr(exp.New(exp.Placeholder))
	case tokens.PARAMETER:
		return p.parseParameter()
	case tokens.COLON:
		if p.matchSet(p.settings.ColonPlaceholderTokens) {
			return p.expr(exp.New(exp.Placeholder, "this", p.prev.Text))
		}
		return nil
	}
	return nil
}

func (p *Parser) parseParameterBase() *exp.Expression {
	this := p.parseIdentifier()
	if this == nil {
		this = p.parsePrimaryOrVar()
	}
	return p.expr(exp.New(exp.Parameter, "this", this))
}

func (p *Parser) parseIdentifier() *exp.Expression {
	if p.match(tokens.IDENTIFIER) {
		return p.identifierExpression(nil, boolPtr(true))
	}
	return p.parsePlaceholder()
}

// identifierExpression mirrors _identifier_expression: quoted may be nil
// (the arg is stored either way, like Python's quoted=None kwarg).
func (p *Parser) identifierExpression(token *tokens.Token, quoted *bool) *exp.Expression {
	tok := p.prev
	if token != nil {
		tok = *token
	}
	var quotedArg any
	if quoted != nil {
		quotedArg = *quoted
	}
	return p.expression(exp.New(exp.Identifier, "this", tok.Text, "quoted", quotedArg), &tok, nil)
}

// parseIdVar mirrors _parse_id_var(any_token=..., tokens=...). Pass nil for
// the default ID_VAR_TOKENS.
func (p *Parser) parseIdVarBase(anyToken bool, tokenSet map[tokens.TokenType]bool) *exp.Expression {
	expression := p.parseIdentifier()
	if expression == nil {
		matched := false
		if anyToken && p.advanceAny(false).Valid() {
			matched = true
		} else {
			if tokenSet == nil {
				tokenSet = p.settings.IdVarTokens
			}
			matched = p.matchSet(tokenSet)
		}
		if matched {
			quoted := p.prev.Type == tokens.STRING
			expression = p.identifierExpression(nil, &quoted)
		}
	}
	return expression
}

func (p *Parser) parseStringAsIdentifier() *exp.Expression {
	if !p.match(tokens.STRING) {
		return nil
	}
	output := exp.ToIdentifier(p.prev.Text, boolPtr(true))
	updatePositions(output, p.prev)
	return output
}

// parseVar mirrors _parse_var(any_token=..., tokens=..., upper=...).
func (p *Parser) parseVar(anyToken bool, tokenSet map[tokens.TokenType]bool, upper bool) *exp.Expression {
	matched := anyToken && p.advanceAny(false).Valid()
	if !matched {
		matched = p.match(tokens.VAR)
	}
	if !matched && tokenSet != nil {
		matched = p.matchSet(tokenSet)
	}
	if matched {
		text := p.prev.Text
		if upper {
			text = strings.ToUpper(text)
		}
		return p.expr(exp.New(exp.Var, "this", text))
	}
	return p.parsePlaceholder()
}

// advanceAny mirrors _advance_any: returns the consumed token or Sentinel.
func (p *Parser) advanceAny(ignoreReserved bool) tokens.Token {
	if p.curr.Valid() && (ignoreReserved || !p.settings.ReservedTokens[p.curr.Type]) {
		p.advance(1)
		return p.prev
	}
	return tokens.Sentinel
}

func (p *Parser) parseVarOrString(upper bool) *exp.Expression {
	if s := p.parseString(); s != nil {
		return s
	}
	return p.parseVar(true, nil, upper)
}

func (p *Parser) parsePrimaryOrVar() *exp.Expression {
	if primary := p.parsePrimary(); primary != nil {
		return primary
	}
	return p.parseVar(true, nil, false)
}

func (p *Parser) parseNull() *exp.Expression {
	if p.match(tokens.NULL) || p.match(tokens.UNKNOWN) {
		return p.expr(exp.New(exp.Null))
	}
	return p.parsePlaceholder()
}

func (p *Parser) parseBoolean() *exp.Expression {
	if p.match(tokens.TRUE) {
		return p.expr(exp.New(exp.Boolean, "this", true))
	}
	if p.match(tokens.FALSE) {
		return p.expr(exp.New(exp.Boolean, "this", false))
	}
	return p.parsePlaceholder()
}

func (p *Parser) parseStar() *exp.Expression {
	if p.match(tokens.STAR) {
		return p.parseStarOps()
	}
	return p.parsePlaceholder()
}

// parseStarOp mirrors _parse_star_op(*keywords).
func (p *Parser) parseStarOp(keywords ...string) []*exp.Expression {
	matched := false
	for _, kw := range keywords {
		if p.matchTextSeq(kw) {
			matched = true
			break
		}
	}
	if !matched {
		return nil
	}
	if p.matchNA(tokens.L_PAREN) {
		return p.parseWrappedCSV((*Parser).parseExpression, tokens.COMMA, false)
	}
	expression := p.parseAliasExplicit(p.parseDisjunction())
	if expression != nil {
		return []*exp.Expression{expression}
	}
	return nil
}

// parseCSV mirrors _parse_csv with the default comma separator.
func (p *Parser) parseCSV(parseMethod func(*Parser) *exp.Expression) []*exp.Expression {
	return p.parseCSVSep(parseMethod, tokens.COMMA)
}

func (p *Parser) parseCSVSep(parseMethod func(*Parser) *exp.Expression, sep tokens.TokenType) []*exp.Expression {
	parseResult := parseMethod(p)
	var items []*exp.Expression
	if parseResult != nil {
		items = append(items, parseResult)
	}

	for p.match(sep) {
		if parseResult != nil {
			p.addComments(parseResult)
		}
		parseResult = parseMethod(p)
		if parseResult != nil {
			items = append(items, parseResult)
		}
	}

	return items
}

func (p *Parser) parseWrappedIdVarsBase(optional bool) []*exp.Expression {
	return p.parseWrappedCSV(func(pp *Parser) *exp.Expression {
		return pp.parseIdVar(true, nil)
	}, tokens.COMMA, optional)
}

func (p *Parser) parseWrappedCSV(parseMethod func(*Parser) *exp.Expression, sep tokens.TokenType, optional bool) []*exp.Expression {
	wrapped := p.match(tokens.L_PAREN)
	if !wrapped && !optional {
		p.raiseError("Expecting (", nil)
	}
	result := p.parseCSVSep(parseMethod, sep)
	if wrapped {
		p.matchRParen()
	}
	return result
}

// parseWrapped mirrors _parse_wrapped for single-expression bodies.
func (p *Parser) parseWrapped(parseMethod func(*Parser) *exp.Expression, optional bool) *exp.Expression {
	wrapped := p.match(tokens.L_PAREN)
	if !wrapped && !optional {
		p.raiseError("Expecting (", nil)
	}
	result := parseMethod(p)
	if wrapped {
		p.matchRParen()
	}
	return result
}

func (p *Parser) parseExpressionList() []*exp.Expression {
	return p.parseCSV((*Parser).parseExpression)
}

func (p *Parser) parseSelectOrExpression(alias bool) *exp.Expression {
	var this *exp.Expression
	if alias {
		this = p.parseAliasExplicit(p.parseAssignment())
	} else {
		this = p.parseAssignment()
	}
	result := p.parseSetOperations(this)
	if result != nil {
		return result
	}
	return p.parseSelect(false, false, true, true)
}

func (p *Parser) parseDDLSelect() *exp.Expression {
	return p.parseQueryModifiers(
		p.parseSetOperations(p.parseSelect(true, false, false, true)),
	)
}

// parseVarFromOptions mirrors _parse_var_from_options.
func (p *Parser) parseVarFromOptions(options map[string][][]string, raiseUnmatched bool) *exp.Expression {
	start := p.curr
	if !start.Valid() {
		return nil
	}

	option := strings.ToUpper(start.Text)
	continuations, found := options[option]

	index := p.index
	p.advance(1)
	matched := false
	for _, keywords := range continuations {
		if p.matchTextSeq(keywords...) {
			option = option + " " + strings.Join(keywords, " ")
			matched = true
			break
		}
	}
	if !matched {
		if len(continuations) > 0 || !found {
			if raiseUnmatched {
				p.raiseError("Unknown option "+option, nil)
			}
			p.retreat(index)
			return nil
		}
	}

	return exp.NewVar(option)
}

func boolPtr(b bool) *bool { return &b }

// truthy mirrors Python truthiness for arg values used in conditions.
func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case int:
		return x != 0
	case []any:
		return len(x) > 0
	case *exp.Expression:
		return x != nil
	default:
		return true
	}
}
