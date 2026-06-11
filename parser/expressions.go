package parser

// This file ports the "expression chain" family of Python sqlglot's Parser:
// the precedence-climbing chain (_parse_expression .. _parse_unary), range
// parsing (RANGE_PARSERS), types (_parse_types and friends), columns/fields
// (_parse_column, _parse_column_ops, COLUMN_OPERATORS), aliases, and the
// small literal-ish parsers (_parse_introducer, _parse_session_parameter,
// _parse_star_ops, _parse_comprehension, _parse_operator,
// _parse_odbc_datetime_literal).

import (
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/jsonpath"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// TIME_ZONE_RE (parser.py)
var timeZoneRE = regexp.MustCompile(`:.*?[a-zA-Z\+\-]`)

// exp.INTERVAL_STRING_RE (expressions/builders.py)
var intervalStringRE = regexp.MustCompile(`\s*(-?[0-9]+(?:\.[0-9]+)?)\s*([a-zA-Z]+)\s*`)

// exp.INTERVAL_DAY_TIME_RE (expressions/builders.py); Python uses re.match,
// hence the ^ anchor.
var intervalDayTimeRE = regexp.MustCompile(`^\s*-?\s*\d+(?:\.\d+)?\s+(?:-?(?:\d+:)?\d+:\d+(?:\.\d+)?|-?(?:\d+:){1,2}|:)\s*`)

// matchKindTable mirrors self._match_set(TABLE) over a token->expression-kind
// table (ASSIGNMENT, DISJUNCTION, ...), returning the kind for the matched
// token.
func (p *Parser) matchKindTable(table map[tokens.TokenType]exp.Kind) (exp.Kind, bool) {
	if kind, ok := table[p.curr.Type]; ok {
		p.advance(1)
		return kind, true
	}
	return 0, false
}

// listOrNil converts a possibly-nil expression slice to an arg value,
// preserving Python's None-vs-list distinction.
func listOrNil(items []*exp.Expression) any {
	if items == nil {
		return nil
	}
	return exp.ToList(items)
}

// pyNumberString mirrors str(e.to_py()) for number literals (possibly
// Neg-wrapped): integers are normalized via int(), other numbers keep the
// Decimal text form.
func pyNumberString(e *exp.Expression) string {
	neg := false
	node := e
	for node.Is(exp.Neg) {
		neg = !neg
		node = node.This()
	}
	text := node.GetString("this")
	if v, ok := new(big.Int).SetString(strings.ReplaceAll(text, "_", ""), 10); ok {
		if neg {
			v.Neg(v)
		}
		return v.String()
	}
	if neg {
		return "-" + text
	}
	return text
}

// pyNumberValue mirrors e.to_py() for number literals where the raw value is
// needed (e.g. JSONPathSubscript indices).
func pyNumberValue(e *exp.Expression) any {
	s := pyNumberString(e)
	if v, err := strconv.Atoi(s); err == nil {
		return v
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return f
	}
	return s
}

// isAlphaString mirrors Python str.isalpha.
func isAlphaString(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsLetter(r) {
			return false
		}
	}
	return true
}

// columnToDotNoDots mirrors exp.Column.to_dot(include_dots=False); the
// include_dots=True form is columnToDot in functions.go.
func columnToDotNoDots(column *exp.Expression) *exp.Expression {
	parts := columnParts(column)

	if len(parts) > 1 {
		copies := make([]*exp.Expression, len(parts))
		for i, part := range parts {
			copies[i] = part.Copy()
		}
		return exp.DotBuild(copies...)
	}
	return parts[0]
}

// castExpr mirrors exp.cast(expression, to, copy=False) for an already-built
// DataType target and a freshly-built (non-Cast) expression: the re-cast
// elision branch can never trigger at our call sites.
func castExpr(expression, to *exp.Expression) *exp.Expression {
	c := exp.New(exp.Cast, "this", expression, "to", to)
	c.SetType(to)
	return c
}

// dialectTokenize mirrors self.dialect.tokenize(sql).
func (p *Parser) dialectTokenize(sql string) ([]tokens.Token, error) {
	return tokens.NewTokenizer(tokens.SettingsFor(p.DialectName)).Tokenize(sql)
}

// dataTypeFromStr mirrors exp.DataType.from_str(dtype, dialect=..., udt=...):
// it parses the string with a fresh sub-parser (parse_one into exp.DataType,
// error_level=IGNORE) and falls back to a user-defined type when udt is set.
func (p *Parser) dataTypeFromStr(dtype string, udt bool) *exp.Expression {
	if strings.ToUpper(dtype) == "UNKNOWN" {
		return exp.New(exp.DataType, "this", exp.DTypeUNKNOWN)
	}
	result, perr := p.parseOneIntoDataType(dtype)
	if perr != nil {
		if udt {
			return exp.New(exp.DataType, "this", exp.DTypeUSERDEFINED, "kind", dtype)
		}
		raiseParseError(perr)
	}
	return result
}

// parseOneIntoDataType mirrors parse_one(dtype, read=dialect, into=DataType,
// error_level=ErrorLevel.IGNORE); the into=DataType expression parser is
// _parse_types(allow_identifiers=False, schema=True).
func (p *Parser) parseOneIntoDataType(dtype string) (result *exp.Expression, perr *ParseError) {
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(*ParseError); ok {
				result, perr = nil, e
				return
			}
			panic(r)
		}
	}()

	rawTokens, err := p.dialectTokenize(dtype)
	if err != nil {
		// Python's from_str only catches ParseError; TokenError propagates.
		panic(err)
	}

	sub, errNew := New(p.DialectName)
	if errNew != nil {
		panic(errNew)
	}
	sub.ErrorLevel = ErrorLevelIgnore
	expressions := sub.parseInternal(func(pp *Parser) *exp.Expression {
		return pp.parseTypes(false, true, false, false)
	}, rawTokens, dtype)

	if len(expressions) == 0 || expressions[0] == nil {
		return nil, newParseError("No expression was parsed from '%s'", dtype)
	}
	if len(expressions) > 1 {
		return exp.New(exp.Block, "expressions", exp.ToList(expressions)), nil
	}
	return expressions[0], nil
}

// Dialect.to_json_path (dialects/dialect.py:1108)
func (p *Parser) toJSONPath(path *exp.Expression) *exp.Expression {
	if p.over != nil && p.over.ToJSONPath != nil {
		return p.over.ToJSONPath(p, path)
	}
	return p.toJSONPathBase(path)
}

func (p *Parser) toJSONPathBase(path *exp.Expression) *exp.Expression {
	if path.Is(exp.Literal) {
		pathText := path.Name()
		if path.IsNumber() {
			pathText = "[" + pathText + "]"
		}
		parsed, err := jsonpath.Parse(pathText, p.DialectName)
		if err == nil {
			return parsed
		}
		if _, ok := err.(*jsonpath.ParseError); ok {
			stripped := strings.TrimLeft(pathText, " \t\n\r\x0b\x0c")
			if p.flags.StrictJsonPathSyntax && !strings.HasPrefix(stripped, "lax") &&
				!strings.HasPrefix(stripped, "strict") {
				// Python logs "Invalid JSON path syntax" here; dropped.
				_ = stripped
			}
		} else {
			// Only ParseError is caught in Python; everything else propagates.
			panic(err)
		}
	}
	return path
}

// _can_parse_limit_or_offset
func (p *Parser) canParseLimitOrOffset() bool {
	matched := false
	for _, tt := range p.settings.AmbiguousAliasTokens {
		if p.curr.Type == tt {
			matched = true
			break
		}
	}
	if !matched {
		return false
	}

	index := p.index
	result := p.tryParse(func() *exp.Expression { return p.parseLimit(nil, false, false) }, true) != nil ||
		p.tryParse(func() *exp.Expression { return p.parseOffset(nil) }, true) != nil
	p.retreat(index)

	// MATCH_CONDITION (...) is a special construct that should not be consumed by limit/offset
	if p.next.Type == tokens.MATCH_CONDITION {
		result = false
	}

	return result
}

// _can_parse_named_window
func (p *Parser) canParseNamedWindow() bool {
	// `WINDOW` is in ID_VAR_TOKENS so it could be mistakenly consumed as an implicit alias.
	// Refuse only when the following tokens look like a named-window clause: `WINDOW <id> AS (`.
	if !p.matchNA(tokens.WINDOW) {
		return false
	}

	if p.index+1 >= len(p.tokens) || !p.settings.IdVarTokens[p.tokens[p.index+1].Type] {
		return false
	}

	if p.index+2 >= len(p.tokens) || p.tokens[p.index+2].Type != tokens.ALIAS {
		return false
	}

	return p.index+3 < len(p.tokens) && p.tokens[p.index+3].Type == tokens.L_PAREN
}

// _parse_expression
func (p *Parser) parseExpressionBase() *exp.Expression {
	return p.parseAlias(p.parseAssignment())
}

// _parse_assignment
func (p *Parser) parseAssignmentBase() *exp.Expression {
	this := p.parseDisjunction()
	if this == nil {
		if _, ok := p.settings.Assignment[p.next.Type]; ok {
			// This allows us to parse <non-identifier token> := <expr>
			p.advanceAny(true)
			this = exp.NewColumn(p.prev.Text, nil, nil, nil)
		}
	}

	for {
		kind, ok := p.matchKindTable(p.settings.Assignment)
		if !ok {
			break
		}
		if this.Is(exp.Column) && len(columnParts(this)) == 1 {
			this = this.This()
		}

		comments := p.prevComments
		this = p.expression(
			exp.New(kind, "this", this, "expression", p.parseAssignment()),
			nil,
			comments,
		)
	}

	return this
}

// _parse_disjunction
func (p *Parser) parseDisjunction() *exp.Expression {
	this := p.parseConjunction()
	for {
		kind, ok := p.matchKindTable(p.settings.Disjunction)
		if !ok {
			break
		}
		comments := p.prevComments
		this = p.expression(
			exp.New(kind, "this", this, "expression", p.parseConjunction()),
			nil,
			comments,
		)
	}
	return this
}

// _parse_conjunction
func (p *Parser) parseConjunction() *exp.Expression {
	this := p.parseEquality()
	for {
		kind, ok := p.matchKindTable(p.settings.Conjunction)
		if !ok {
			break
		}
		comments := p.prevComments
		this = p.expression(
			exp.New(kind, "this", this, "expression", p.parseEquality()),
			nil,
			comments,
		)
	}
	return this
}

// _parse_equality
func (p *Parser) parseEqualityBase() *exp.Expression {
	this := p.parseComparison()
	for {
		kind, ok := p.matchKindTable(p.settings.Equality)
		if !ok {
			break
		}
		comments := p.prevComments
		this = p.expression(
			exp.New(kind, "this", this, "expression", p.parseComparison()),
			nil,
			comments,
		)
	}
	return this
}

// _parse_comparison
func (p *Parser) parseComparison() *exp.Expression {
	this := p.parseRange(nil)
	for {
		kind, ok := p.matchKindTable(p.settings.Comparison)
		if !ok {
			break
		}
		comments := p.prevComments
		this = p.expression(
			exp.New(kind, "this", this, "expression", p.parseRange(nil)),
			nil,
			comments,
		)
	}
	return this
}

// _parse_range(this=None)
func (p *Parser) parseRange(this *exp.Expression) *exp.Expression {
	if this == nil {
		this = p.parseBitwise()
	}
	negate := p.match(tokens.NOT)

	if p.matchSet(p.settings.RangeParsersKeys) {
		expression := p.rangeParser(p.prev.Type, this)
		if expression == nil {
			return this
		}
		this = expression
	} else if p.match(tokens.ISNULL) || (negate && p.match(tokens.NULL)) {
		this = p.expr(exp.New(exp.Is, "this", this, "expression", exp.New(exp.Null)))
	}

	// Postgres supports ISNULL and NOTNULL for conditions.
	// https://blog.andreiavram.ro/postgresql-null-composite-type/
	if p.match(tokens.NOTNULL) {
		this = p.expr(exp.New(exp.Is, "this", this, "expression", exp.New(exp.Null)))
		this = p.expr(exp.New(exp.Not, "this", this))
	}

	if negate {
		this = p.negateRange(this)
	}

	if p.match(tokens.IS) {
		this = p.parseIs(this)
	}

	return this
}

// RANGE_PARSERS dispatch (table near parser.py:1187), called after the token
// was matched. binary_range_parser entries go through binaryRange.
func (p *Parser) rangeParser(tt tokens.TokenType, this *exp.Expression) *exp.Expression {
	if p.over != nil && p.over.RangeParsers != nil {
		if f, ok := p.over.RangeParsers[tt]; ok {
			return f(p, this)
		}
	}

	switch tt {
	case tokens.AT_GT:
		return p.binaryRange(exp.ArrayContainsAll, this, false)
	case tokens.BETWEEN:
		return p.parseBetween(this)
	case tokens.GLOB:
		return p.binaryRange(exp.Glob, this, false)
	case tokens.ILIKE:
		return p.binaryRange(exp.ILike, this, false)
	case tokens.IN:
		return p.parseIn(this, false)
	case tokens.IRLIKE:
		return p.binaryRange(exp.RegexpILike, this, false)
	case tokens.IS:
		return p.parseIs(this)
	case tokens.LIKE:
		return p.binaryRange(exp.Like, this, false)
	case tokens.LT_AT:
		return p.binaryRange(exp.ArrayContainsAll, this, true)
	case tokens.OVERLAPS:
		return p.binaryRange(exp.Overlaps, this, false)
	case tokens.RLIKE:
		return p.binaryRange(exp.RegexpLike, this, false)
	case tokens.SIMILAR_TO:
		return p.binaryRange(exp.SimilarTo, this, false)
	case tokens.FOR:
		return p.parseComprehension(this)
	case tokens.QMARK_AMP:
		return p.binaryRange(exp.JSONBContainsAllTopKeys, this, false)
	case tokens.QMARK_PIPE:
		return p.binaryRange(exp.JSONBContainsAnyTopKeys, this, false)
	case tokens.HASH_DASH:
		return p.binaryRange(exp.JSONBDeleteAtPath, this, false)
	case tokens.ADJACENT:
		return p.binaryRange(exp.Adjacent, this, false)
	case tokens.OPERATOR:
		return p.parseOperator(this)
	case tokens.AMP_LT:
		return p.binaryRange(exp.ExtendsLeft, this, false)
	case tokens.AMP_GT:
		return p.binaryRange(exp.ExtendsRight, this, false)
	}
	return notPorted("rangeParser:" + tt.String())
}

// binary_range_parser (parser.py:63)
func (p *Parser) binaryRange(kind exp.Kind, this *exp.Expression, reverseArgs bool) *exp.Expression {
	expression := p.parseBitwise()
	if reverseArgs {
		this, expression = expression, this
	}
	return p.parseEscape(p.expr(exp.New(kind, "this", this, "expression", expression)))
}

// _negate_range
func (p *Parser) negateRangeBase(this *exp.Expression) *exp.Expression {
	if this == nil {
		return this
	}

	expression := this
	if this.Is(exp.Escape) {
		expression = this.This()
	}
	if expression.Is(exp.Like, exp.ILike) {
		expression.Set("negate", true)
		return this
	}

	return p.expr(exp.New(exp.Not, "this", this))
}

// _parse_is(this)
func (p *Parser) parseIs(this *exp.Expression) *exp.Expression {
	index := p.index - 1
	negate := p.match(tokens.NOT)

	if p.matchTextSeq("DISTINCT", "FROM") {
		kind := exp.NullSafeNEQ
		if negate {
			kind = exp.NullSafeEQ
		}
		return p.expr(exp.New(kind, "this", this, "expression", p.parseBitwise()))
	}

	var expression *exp.Expression
	if p.match(tokens.JSON) {
		var kind any = false
		if p.matchTexts(p.settings.IsJsonPredicateKind) {
			kind = strings.ToUpper(p.prev.Text)
		}

		var with_ any
		if p.matchTextSeq("WITH") {
			with_ = true
		} else if p.matchTextSeq("WITHOUT") {
			with_ = false
		}

		unique := p.match(tokens.UNIQUE)
		p.matchTextSeq("KEYS")
		expression = p.expr(exp.New(exp.JSON, "this", kind, "with_", with_, "unique", unique))
	} else {
		expression = p.parseNull()
		if expression == nil {
			expression = p.parseBitwise()
		}
		if expression == nil {
			p.retreat(index)
			return nil
		}
	}

	this = p.expr(exp.New(exp.Is, "this", this, "expression", expression))
	if negate {
		this = p.expr(exp.New(exp.Not, "this", this))
	}
	return p.parseColumnOps(this)
}

var inOpenerTokens = map[tokens.TokenType]bool{tokens.L_PAREN: true, tokens.L_BRACKET: true}

// _parse_in(this, alias=False)
func (p *Parser) parseIn(this *exp.Expression, alias bool) *exp.Expression {
	unnest := p.parseUnnest(false)
	if unnest != nil {
		this = p.expr(exp.New(exp.In, "this", this, "unnest", unnest))
	} else if p.matchSet(inOpenerTokens) {
		matchedLParen := p.prev.Type == tokens.L_PAREN
		expressions := p.parseCSV(func(pp *Parser) *exp.Expression {
			return pp.parseSelectOrExpression(alias)
		})

		if len(expressions) == 1 && expressions[0].Is(exp.Query) {
			query := expressions[0]
			// query.subquery(copy=False)
			subquery := exp.New(exp.Subquery, "this", p.parseQueryModifiers(query), "alias", nil)
			this = p.expr(exp.New(exp.In, "this", this, "query", subquery))
		} else {
			this = p.expr(exp.New(exp.In, "this", this, "expressions", exp.ToList(expressions)))
		}

		if matchedLParen {
			p.matchRParenExpr(this)
		} else if !p.matchExpr(tokens.R_BRACKET, this) {
			p.raiseError("Expecting ]", nil)
		}
	} else {
		this = p.expr(exp.New(exp.In, "this", this, "field", p.parseColumn()))
	}

	return this
}

// _parse_between(this)
func (p *Parser) parseBetween(this *exp.Expression) *exp.Expression {
	var symmetric any
	if p.matchTextSeq("SYMMETRIC") {
		symmetric = true
	} else if p.matchTextSeq("ASYMMETRIC") {
		symmetric = false
	}

	low := p.parseBitwise()
	p.match(tokens.AND)
	high := p.parseBitwise()

	return p.expr(exp.New(exp.Between, "this", this, "low", low, "high", high, "symmetric", symmetric))
}

// _parse_escape(this)
func (p *Parser) parseEscape(this *exp.Expression) *exp.Expression {
	if !p.match(tokens.ESCAPE) {
		return this
	}
	expression := p.parseString()
	if expression == nil {
		expression = p.parseNull()
	}
	return p.expr(exp.New(exp.Escape, "this", this, "expression", expression))
}

// _parse_interval_span(this)
func (p *Parser) parseIntervalSpan(this *exp.Expression) *exp.Expression {
	// handle day-time format interval span with omitted units:
	//   INTERVAL '<number days> hh[:][mm[:ss[.ff]]]' <maybe `unit TO unit`>
	intervalSpanUnitsOmitted := false
	if this != nil && this.IsString() && p.settings.SupportsOmittedIntervalSpanUnit &&
		intervalDayTimeRE.MatchString(this.Name()) {
		index := p.index

		// Var "TO" Var
		firstUnit := p.parseVar(true, nil, true)
		var secondUnit *exp.Expression
		if firstUnit != nil && p.matchTextSeq("TO") {
			secondUnit = p.parseVar(true, nil, true)
		}

		intervalSpanUnitsOmitted = !(firstUnit != nil && secondUnit != nil)

		p.retreat(index)
	}

	var unit *exp.Expression
	if !intervalSpanUnitsOmitted {
		unit = p.parseFunction(false, true, false)
		if unit == nil && (p.curr.Type == tokens.VAR ||
			p.flags.ValidIntervalUnits[strings.ToUpper(p.curr.Text)]) {
			unit = p.parseVar(true, nil, true)
		}
	}

	// Most dialects support, e.g., the form INTERVAL '5' day, thus we try to parse
	// each INTERVAL expression into this canonical form so it's easy to transpile
	if this != nil && this.IsNumber() {
		this = literalString(pyNumberString(this))
	} else if this != nil && this.IsString() {
		parts := intervalStringRE.FindAllStringSubmatch(this.Name(), -1)
		if len(parts) > 0 && unit != nil {
			// Unconsume the eagerly-parsed unit, since the real unit was part of the string
			unit = nil
			p.retreat(p.index - 1)
		}

		if len(parts) == 1 {
			this = literalString(parts[0][1])
			unit = p.expr(exp.New(exp.Var, "this", strings.ToUpper(parts[0][2])))
		}
	}

	if p.settings.IntervalSpans && p.matchTextSeq("TO") {
		expression := p.parseFunction(false, true, false)
		if expression == nil {
			expression = p.parseVar(true, nil, true)
		}
		unit = p.expr(exp.New(exp.IntervalSpan, "this", unit, "expression", expression))
	}

	return p.expr(exp.New(exp.Interval, "this", this, "unit", unit))
}

var stringOrNumberTokens = map[tokens.TokenType]bool{tokens.STRING: true, tokens.NUMBER: true}

// _parse_interval(require_interval=True)
func (p *Parser) parseInterval(requireInterval bool) *exp.Expression {
	index := p.index

	if !p.match(tokens.INTERVAL) && requireInterval {
		return nil
	}

	var this *exp.Expression
	if p.matchNA(tokens.STRING) {
		this = p.parsePrimary()
	} else {
		this = p.parseTerm()
	}

	if this == nil || (this.Is(exp.Column) && this.Text("table") == "" &&
		!this.This().GetBool("quoted") && p.curr.Valid() &&
		!p.flags.ValidIntervalUnits[strings.ToUpper(p.curr.Text)]) {
		p.retreat(index)
		return nil
	}

	interval := p.parseIntervalSpan(this)

	index = p.index
	p.match(tokens.PLUS)

	// Convert INTERVAL 'val_1' unit_1 [+] ... [+] 'val_n' unit_n into a sum of intervals
	if p.matchSetNA(stringOrNumberTokens) {
		return p.expr(exp.New(exp.Add, "this", interval, "expression", p.parseInterval(false)))
	}

	p.retreat(index)
	return interval
}

// _parse_bitwise
func (p *Parser) parseBitwise() *exp.Expression {
	this := p.parseTerm()

	for {
		if kind, ok := p.matchKindTable(p.settings.Bitwise); ok {
			this = p.expr(exp.New(kind, "this", this, "expression", p.parseTerm()))
		} else if p.flags.DpipeIsStringConcat && p.match(tokens.DPIPE) {
			this = p.expr(exp.New(exp.DPipe,
				"this", this,
				"expression", p.parseTerm(),
				"safe", !p.flags.StrictStringConcat,
			))
		} else if p.match(tokens.DQMARK) {
			// expressions=ensure_list(self._parse_term())
			expressions := exp.NewList()
			if term := p.parseTerm(); term != nil {
				expressions = exp.NewList(term)
			}
			this = p.expr(exp.New(exp.Coalesce, "this", this, "expressions", expressions))
		} else if p.matchPair(tokens.LT, tokens.LT) {
			this = p.expr(exp.New(exp.BitwiseLeftShift, "this", this, "expression", p.parseTerm()))
		} else if p.matchPair(tokens.GT, tokens.GT) {
			this = p.expr(exp.New(exp.BitwiseRightShift, "this", this, "expression", p.parseTerm()))
		} else {
			break
		}
	}

	return this
}

// _parse_term
func (p *Parser) parseTerm() *exp.Expression {
	this := p.parseFactor()

	for {
		kind, ok := p.matchKindTable(p.settings.Term)
		if !ok {
			break
		}
		comments := p.prevComments
		expression := p.parseFactor()

		this = p.expression(exp.New(kind, "this", this, "expression", expression), nil, comments)

		if this.Is(exp.Collate) {
			expr := this.Expr()

			// Preserve collations such as pg_catalog."default" (Postgres) as columns, otherwise
			// fallback to Identifier / Var
			if expr.Is(exp.Column) && len(columnParts(expr)) == 1 {
				ident := expr.This()
				if ident.Is(exp.Identifier) {
					if ident.GetBool("quoted") {
						this.Set("expression", ident)
					} else {
						this.Set("expression", exp.NewVar(ident.Name()))
					}
				}
			}
		}
	}

	return this
}

// _parse_factor
func (p *Parser) parseFactor() *exp.Expression {
	parseMethod := (*Parser).parseUnary
	if len(p.settings.Exponent) > 0 {
		parseMethod = (*Parser).parseExponent
	}
	this := p.parseAtTimeZone(parseMethod(p))

	for {
		kind, ok := p.matchKindTable(p.settings.Factor)
		if !ok {
			break
		}
		comments := p.prevComments
		expression := parseMethod(p)

		if expression == nil && kind == exp.IntDiv && isAlphaString(p.prev.Text) {
			p.retreat(p.index - 1)
			return this
		}

		this = p.expression(exp.New(kind, "this", this, "expression", expression), nil, comments)

		if this.Is(exp.Div) {
			this.Set("typed", p.flags.TypedDivision)
			this.Set("safe", p.flags.SafeDivision)
		}
	}

	return this
}

// _parse_exponent
func (p *Parser) parseExponent() *exp.Expression {
	this := p.parseUnary()
	for {
		kind, ok := p.matchKindTable(p.settings.Exponent)
		if !ok {
			break
		}
		comments := p.prevComments
		this = p.expression(
			exp.New(kind, "this", this, "expression", p.parseUnary()),
			nil,
			comments,
		)
	}
	return this
}

// _parse_unary
func (p *Parser) parseUnary() *exp.Expression {
	if p.matchSet(p.settings.UnaryParsersKeys) {
		return p.unaryParser(p.prev.Type)
	}
	return p.parseType(true, false)
}

// _parse_type(parse_interval=True, fallback_to_identifier=False)
func (p *Parser) parseTypeBase(parseInterval, fallbackToIdentifier bool) *exp.Expression {
	if !fallbackToIdentifier {
		if atom := p.parseAtom(); atom != nil {
			return atom
		}
	}

	if parseInterval {
		if interval := p.parseInterval(true); interval != nil {
			return p.parseColumnOps(interval)
		}
	}

	index := p.index
	dataType := p.parseTypes(true, false, false, false)

	// parse_types() returns a Cast if we parsed BQ's inline constructor <type>(<values>) e.g.
	// STRUCT<a INT, b STRING>(1, 'foo'), which is canonicalized to CAST(<values> AS <type>)
	if dataType.Is(exp.Cast) {
		// This constructor can contain ops directly after it, for instance struct unnesting:
		// STRUCT<a INT, b STRING>(1, 'foo').* --> CAST(STRUCT(1, 'foo') AS STRUCT<a iNT, b STRING).*
		return p.parseColumnOps(dataType)
	}

	if dataType != nil {
		index2 := p.index
		this := p.parsePrimary()

		if this.Is(exp.Literal) {
			literal := this.Name()
			this = p.parseColumnOps(this)

			if dt, ok := dataType.ThisValue().(exp.DType); ok && p.settings.TypeLiteralParserKeys[dt] {
				return p.typeLiteralParser(dt, this, dataType)
			}

			if p.settings.ZoneAwareTimestampConstructor &&
				dataType.ThisValue() == exp.DTypeTIMESTAMP && timeZoneRE.MatchString(literal) {
				dataType = exp.New(exp.DataType, "this", exp.DTypeTIMESTAMPTZ) // exp.DType.TIMESTAMPTZ.into_expr()
			}

			return p.expr(exp.New(exp.Cast, "this", this, "to", dataType))
		}

		// The expressions arg gets set by the parser when we have something like DECIMAL(38, 0)
		// in the input SQL. In that case, we'll produce these tokens: DECIMAL ( 38 , 0 )
		//
		// If the index difference here is greater than 1, that means the parser itself must have
		// consumed additional tokens such as the DECIMAL scale and precision in the above example.
		//
		// If it's not greater than 1, then it must be 1, because we've consumed at least the type
		// keyword, meaning that the expressions arg of the DataType must have gotten set by a
		// callable in the TYPE_CONVERTERS mapping. In these cases, we don't really want to return
		// the converted type, but instead retreat and try to parse a Column or Identifier below.
		if len(dataType.GetList("expressions")) > 0 && index2-index > 1 {
			p.retreat(index2)
			return p.parseColumnOps(dataType)
		}

		p.retreat(index)
	}

	if fallbackToIdentifier {
		return p.parseIdVar(true, nil)
	}

	return p.parseColumn()
}

// TYPE_LITERAL_PARSERS dispatch (table at parser.py:1561).
func (p *Parser) typeLiteralParser(dtype exp.DType, this *exp.Expression, dataType *exp.Expression) *exp.Expression {
	if p.over != nil && p.over.TypeLiteralParsers != nil {
		if f, ok := p.over.TypeLiteralParsers[dtype]; ok {
			return f(p, this, dataType)
		}
	}

	_ = dataType
	switch dtype {
	case exp.DTypeJSON:
		return p.expr(exp.New(exp.ParseJSON, "this", this))
	}
	return notPorted("typeLiteralParser:" + string(dtype))
}

// TYPE_CONVERTERS dispatch: the base table is empty; dialect-specific
// converters fail loudly until their dialect parsers are ported.
func (p *Parser) typeConverter(dtype exp.DType, dataType *exp.Expression) *exp.Expression {
	if p.over != nil && p.over.TypeConverters != nil {
		if f, ok := p.over.TypeConverters[dtype]; ok {
			return f(p, dataType)
		}
	}

	_ = dataType
	return notPorted("typeConverter:" + string(dtype))
}

// _parse_type_size
func (p *Parser) parseTypeSize() *exp.Expression {
	this := p.parseType(true, false)
	if this == nil {
		return nil
	}

	if this.Is(exp.Column) && this.Text("table") == "" {
		this = exp.NewVar(strings.ToUpper(this.Name()))
	}

	return p.expr(exp.New(exp.DataTypeParam, "this", this, "expression", p.parseVar(true, nil, false)))
}

// _parse_user_defined_type(identifier)
func (p *Parser) parseUserDefinedTypeBase(identifier *exp.Expression) *exp.Expression {
	typeName := identifier.Name()

	for p.match(tokens.DOT) {
		part := "None" // f"{self._advance_any() and self._prev.text}" when _advance_any() fails
		if p.advanceAny(false).Valid() {
			part = p.prev.Text
		}
		typeName = typeName + "." + part
	}

	return p.dataTypeFromStr(typeName, true)
}

var varOnlyTokens = map[tokens.TokenType]bool{tokens.VAR: true}
var varOrAnyTokens = map[tokens.TokenType]bool{tokens.VAR: true, tokens.ANY: true}
var bracketOrParenTokens = map[tokens.TokenType]bool{tokens.L_BRACKET: true, tokens.L_PAREN: true}
var rBracketOrRParenTokens = map[tokens.TokenType]bool{tokens.R_BRACKET: true, tokens.R_PAREN: true}

// _parse_types(check_func=False, schema=False, allow_identifiers=True, with_collation=False)
func (p *Parser) parseTypesBase(checkFunc, schema, allowIdentifiers, withCollation bool) *exp.Expression {
	index := p.index
	var this *exp.Expression

	var typeToken tokens.TokenType
	if p.matchSet(p.settings.TypeTokens) {
		typeToken = p.prev.Type
	} else {
		var identifier *exp.Expression
		if allowIdentifiers {
			identifier = p.parseIdVar(false, varOnlyTokens)
		}
		if identifier.Is(exp.Identifier) {
			toks, terr := p.dialectTokenize(identifier.Name())
			if terr != nil {
				toks = nil // except TokenError: tokens = None
			}

			if len(toks) > 0 {
				typeToken = toks[0].Type // the walrus assignment happens even when the check fails
			}
			if len(toks) > 0 && p.settings.TypeTokens[typeToken] {
				if len(toks) > 1 {
					return p.dataTypeFromStr(identifier.Name(), false)
				}
			} else if p.flags.SupportsUserDefinedTypes {
				this = p.parseUserDefinedType(identifier)
			} else {
				p.retreat(p.index - 1)
				return nil
			}
		} else {
			return nil
		}
	}

	if typeToken == tokens.PSEUDO_TYPE {
		return p.expr(exp.New(exp.PseudoType, "this", strings.ToUpper(p.prev.Text)))
	}

	if typeToken == tokens.OBJECT_IDENTIFIER {
		return p.expr(exp.New(exp.ObjectIdentifier, "this", strings.ToUpper(p.prev.Text)))
	}

	// https://materialize.com/docs/sql/types/map/
	if typeToken == tokens.MAP && p.match(tokens.L_BRACKET) {
		keyType := p.parseTypes(checkFunc, schema, allowIdentifiers, false)
		if !p.match(tokens.FARROW) {
			p.retreat(index)
			return nil
		}

		valueType := p.parseTypes(checkFunc, schema, allowIdentifiers, false)
		if !p.match(tokens.R_BRACKET) {
			p.retreat(index)
			return nil
		}

		return exp.New(exp.DataType,
			"this", exp.DTypeMAP,
			"expressions", exp.NewList(keyType, valueType),
			"nested", true,
		)
	}

	nested := p.settings.NestedTypeTokens[typeToken]
	isStruct := p.settings.StructTypeTokens[typeToken]
	isAggregate := p.settings.AggregateTypeTokens[typeToken]
	var expressions []*exp.Expression
	maybeFunc := false

	if p.match(tokens.L_PAREN) {
		if isStruct {
			expressions = p.parseCSV(func(pp *Parser) *exp.Expression {
				return pp.parseStructTypes(true)
			})
		} else if nested {
			expressions = p.parseCSV(func(pp *Parser) *exp.Expression {
				return pp.parseTypes(checkFunc, schema, allowIdentifiers, false)
			})
			if typeToken == tokens.NULLABLE && len(expressions) == 1 {
				this = expressions[0]
				this.Set("nullable", true)
				p.matchRParen()
				return this
			}
		} else if p.settings.EnumTypeTokens[typeToken] {
			expressions = p.parseCSV((*Parser).parseEquality)
		} else if typeToken == tokens.JSON {
			// ClickHouse JSON type supports arguments: JSON(col Type, SKIP col, param=value)
			// https://clickhouse.com/docs/sql-reference/data-types/newjson
			expressions = p.parseCSV((*Parser).parseJSONTypeArg)
		} else if isAggregate {
			funcOrIdent := p.parseFunction(true, true, false)
			if funcOrIdent == nil {
				funcOrIdent = p.parseIdVar(false, varOrAnyTokens)
			}
			if funcOrIdent == nil {
				return nil
			}
			expressions = []*exp.Expression{funcOrIdent}
			if p.match(tokens.COMMA) {
				expressions = append(expressions, p.parseCSV(func(pp *Parser) *exp.Expression {
					return pp.parseTypes(checkFunc, schema, allowIdentifiers, false)
				})...)
			}
		} else {
			expressions = p.parseCSV((*Parser).parseTypeSize)

			// https://docs.snowflake.com/en/sql-reference/data-types-vector
			if typeToken == tokens.VECTOR && len(expressions) == 2 {
				expressions = p.parseVectorExpressions(expressions)
			}
		}

		if !p.match(tokens.R_PAREN) {
			p.retreat(index)
			return nil
		}

		maybeFunc = true
	}

	var values []*exp.Expression
	hasValues := false

	if nested && p.match(tokens.LT) {
		if isStruct {
			expressions = p.parseCSV(func(pp *Parser) *exp.Expression {
				return pp.parseStructTypes(true)
			})
		} else {
			expressions = p.parseCSV(func(pp *Parser) *exp.Expression {
				return pp.parseTypes(checkFunc, schema, allowIdentifiers, true)
			})
		}

		if !p.match(tokens.GT) {
			p.raiseError("Expecting >", nil)
		}

		if p.matchSet(bracketOrParenTokens) {
			values = p.parseCSV((*Parser).parseDisjunction)
			hasValues = true
			if len(values) == 0 && isStruct {
				values = nil
				hasValues = false
				p.retreat(p.index - 1)
			} else {
				p.matchSet(rBracketOrRParenTokens)
			}
		}
	}

	if p.settings.Timestamps[typeToken] {
		if p.matchTextSeq("WITH", "TIME", "ZONE") {
			maybeFunc = false
			tzType := exp.DTypeTIMESTAMPTZ
			if p.settings.Times[typeToken] {
				tzType = exp.DTypeTIMETZ
			}
			this = exp.New(exp.DataType, "this", tzType, "expressions", listOrNil(expressions))
		} else if p.matchTextSeq("WITH", "LOCAL", "TIME", "ZONE") {
			maybeFunc = false
			this = exp.New(exp.DataType, "this", exp.DTypeTIMESTAMPLTZ, "expressions", listOrNil(expressions))
		} else if p.matchTextSeq("WITHOUT", "TIME", "ZONE") {
			maybeFunc = false
		}
	} else if typeToken == tokens.INTERVAL {
		if p.flags.ValidIntervalUnits[strings.ToUpper(p.curr.Text)] {
			unit := p.parseVar(false, nil, true)
			if p.matchTextSeq("TO") {
				unit = exp.New(exp.IntervalSpan, "this", unit, "expression", p.parseVar(false, nil, true))
			}

			this = p.expr(exp.New(exp.DataType, "this", p.expr(exp.New(exp.Interval, "unit", unit))))
		} else {
			this = p.expr(exp.New(exp.DataType, "this", exp.DTypeINTERVAL))
		}
	} else if typeToken == tokens.VOID {
		this = exp.New(exp.DataType, "this", exp.DTypeNULL)
	}

	if maybeFunc && checkFunc {
		index2 := p.index
		peek := p.parseString()

		if peek == nil {
			p.retreat(index)
			return nil
		}

		p.retreat(index2)
	}

	if this == nil {
		if p.matchTextSeq("UNSIGNED") {
			unsignedTypeToken := p.settings.SignedToUnsignedTypeToken[typeToken]
			if unsignedTypeToken == 0 {
				p.raiseError("Cannot convert "+typeToken.String()+" to unsigned.", nil)
			}

			if unsignedTypeToken != 0 { // type_token = unsigned_type_token or type_token
				typeToken = unsignedTypeToken
			}
		}

		// NULLABLE without parentheses can be a column (Presto/Trino)
		if typeToken == tokens.NULLABLE && len(expressions) == 0 {
			p.retreat(index)
			return nil
		}

		this = exp.New(exp.DataType,
			"this", exp.DType(typeToken.String()),
			"expressions", listOrNil(expressions),
			"nested", nested,
		)

		// Empty arrays/structs are allowed
		if hasValues {
			cls := exp.Array
			if isStruct {
				cls = exp.Struct
			}
			this = castExpr(exp.New(cls, "expressions", exp.ToList(values)), this)
		}
	} else if len(expressions) > 0 {
		this.Set("expressions", exp.ToList(expressions))
	}

	// https://materialize.com/docs/sql/types/list/#type-name
	for p.match(tokens.LIST) {
		this = exp.New(exp.DataType, "this", exp.DTypeLIST, "expressions", exp.NewList(this), "nested", true)
	}

	index = p.index

	// Postgres supports the INT ARRAY[3] syntax as a synonym for INT[3]
	matchedArray := p.match(tokens.ARRAY)

	for p.curr.Valid() {
		datatypeToken := p.prev.Type
		matchedLBracket := p.match(tokens.L_BRACKET)

		if (!matchedLBracket && !matchedArray) ||
			(datatypeToken == tokens.ARRAY && p.match(tokens.R_BRACKET)) {
			// Postgres allows casting empty arrays such as ARRAY[]::INT[],
			// not to be confused with the fixed size array parsing
			break
		}

		matchedArray = false
		arrayValues := p.parseCSV((*Parser).parseDisjunction)
		if len(arrayValues) > 0 && !schema &&
			(!p.flags.SupportsFixedSizeArrays || datatypeToken == tokens.ARRAY ||
				!p.matchNA(tokens.R_BRACKET)) {
			// Retreating here means that we should not parse the following values as part of the
			// data type, e.g. in DuckDB ARRAY[1] should retreat and instead be parsed into
			// exp.Array, in contrast to INT[x][y] which denotes a fixed-size array data type
			p.retreat(index)
			break
		}

		var valuesArg any // values = self._parse_csv(self._parse_disjunction) or None
		if len(arrayValues) > 0 {
			valuesArg = exp.ToList(arrayValues)
		}
		this = exp.New(exp.DataType,
			"this", exp.DTypeARRAY,
			"expressions", exp.NewList(this),
			"values", valuesArg,
			"nested", true,
		)
		p.match(tokens.R_BRACKET)
	}

	if len(p.settings.TypeConverterKeys) > 0 {
		if dt, ok := this.ThisValue().(exp.DType); ok && p.settings.TypeConverterKeys[dt] {
			this = p.typeConverter(dt, this)
		}
	}

	if withCollation && this.Is(exp.DataType) && p.match(tokens.COLLATE) {
		collate := p.parseIdentifier()
		if collate == nil {
			collate = p.parseColumn()
		}
		this.Set("collate", collate)
	}

	return this
}

// _parse_json_type_arg
func (p *Parser) parseJSONTypeArg() *exp.Expression {
	// Parse a single argument to ClickHouse's JSON type.

	// SKIP col or SKIP REGEXP 'pattern'
	if p.matchTextSeq("SKIP") {
		regexpMatched := p.match(tokens.RLIKE)
		arg := p.parseColumn()
		if arg.Is(exp.Column) {
			arg = columnToDot(arg)
		}
		return p.expr(exp.New(exp.SkipJSONColumn, "regexp", regexpMatched, "expression", arg))
	}

	paramOrCol := p.parseColumn()
	if !paramOrCol.Is(exp.Column) {
		return nil
	}

	// Parameter: name=value (e.g., max_dynamic_paths=2)
	if len(columnParts(paramOrCol)) == 1 && p.match(tokens.EQ) {
		param := paramOrCol.Name()
		value := p.parsePrimary()
		return p.expr(exp.New(exp.EQ, "this", exp.NewVar(param), "expression", value))
	}

	// Column type hint: col_name Type
	col := columnToDot(paramOrCol)
	kind := p.parseTypes(false, false, false, false)
	return p.expr(exp.New(exp.ColumnDef, "this", col, "kind", kind))
}

// _parse_vector_expressions
func (p *Parser) parseVectorExpressionsBase(expressions []*exp.Expression) []*exp.Expression {
	out := []*exp.Expression{p.dataTypeFromStr(expressions[0].Name(), false)}
	return append(out, expressions[1:]...)
}

// _parse_struct_types(type_required=False)
func (p *Parser) parseStructTypesBase(typeRequired bool) *exp.Expression {
	index := p.index

	var this *exp.Expression
	if p.curr.Valid() && p.next.Valid() &&
		p.settings.TypeTokens[p.curr.Type] && p.settings.TypeTokens[p.next.Type] {
		// Takes care of special cases like `STRUCT<list ARRAY<...>>` where the identifier is also a
		// type token. Without this, the list will be parsed as a type and we'll eventually crash
		this = p.parseIdVar(true, nil)
	} else {
		this = p.parseType(false, true)
		if this == nil {
			this = p.parseIdVar(true, nil)
		}
	}

	p.match(tokens.COLON)

	if typeRequired && !this.Is(exp.DataType) && !p.matchSetNA(p.settings.TypeTokens) {
		p.retreat(index)
		return p.parseTypes(false, false, true, false)
	}

	return p.parseColumnDef(this, true)
}

// _parse_at_time_zone(this)
func (p *Parser) parseAtTimeZone(this *exp.Expression) *exp.Expression {
	if !p.matchTextSeq("AT", "TIME", "ZONE") {
		return this
	}
	return p.parseAtTimeZone(
		p.expr(exp.New(exp.AtTimeZone, "this", this, "zone", p.parseUnary())),
	)
}

// _parse_atom
func (p *Parser) parseAtom() *exp.Expression {
	if p.settings.IdentifierTokens[p.curr.Type] {
		if column := p.parseColumn(); column != nil {
			return column
		}
	}

	token := p.curr
	tokenType := token.Type

	if !p.settings.PrimaryParsersKeys[tokenType] {
		return nil
	}

	nextType := p.next.Type

	if p.settings.ColumnOperatorsKeys[nextType] ||
		p.settings.ColumnPostfixTokens[nextType] ||
		(tokenType == tokens.STRING && nextType == tokens.STRING) {
		return nil
	}

	p.advance(1)
	return p.primaryParser(tokenType, token)
}

// _parse_column
func (p *Parser) parseColumnBase() *exp.Expression {
	column := p.parseColumnPartsFast()
	if column == nil {
		this := p.parseColumnReference()
		if this == nil {
			this = p.parseBracket(this)
		}
		if this != nil {
			column = p.parseColumnOps(this)
		} else {
			column = this
		}
	}

	if column != nil {
		if p.flags.SupportsColumnJoinMarks {
			column.Set("join_mark", p.match(tokens.JOIN_MARKER))
		}
		if p.settings.ColonIsVariantExtract {
			column = p.parseColonAsVariantExtract(column)
		}
	}

	return column
}

// _parse_column_parts_fast
func (p *Parser) parseColumnPartsFast() *exp.Expression {
	// Fast path for simple column and dot references (a, a.b, ...).
	//
	// Greedily consumes VAR/IDENTIFIER tokens separated by DOTs, then checks
	// that nothing complex follows. If it does, retreats and returns None so
	// the slow path can handle it. For >4 parts, wraps in exp.Dot nodes.
	index := p.index
	var parts []*exp.Expression
	var allComments []string

	for p.matchSet(p.settings.IdentifierTokens) {
		token := p.prev
		comments := p.prevComments

		if parts == nil && p.settings.NoParenFunctionParsersKeys[strings.ToUpper(token.Text)] {
			p.retreat(index)
			return nil
		}

		hasDot := p.match(tokens.DOT)
		currTT := p.curr.Type

		if !hasDot {
			if p.settings.ColumnOperatorsKeys[currTT] || p.settings.ColumnPostfixTokens[currTT] {
				p.retreat(index)
				return nil
			}
		} else if !p.settings.IdentifierTokens[currTT] {
			p.retreat(index)
			return nil
		}

		if parts == nil {
			parts = []*exp.Expression{}
		}

		if len(comments) > 0 {
			allComments = append(allComments, comments...)
			p.prevComments = nil
		}

		parts = append(parts, p.expression(
			exp.New(exp.Identifier,
				"this", token.Text,
				"quoted", token.Type == tokens.IDENTIFIER,
			),
			&token,
			nil,
		))

		if !hasDot {
			break
		}
	}

	if parts == nil {
		return nil
	}

	n := len(parts)

	var column *exp.Expression
	switch {
	case n == 1:
		column = exp.New(exp.Column, "this", parts[0])
	case n == 2:
		column = exp.New(exp.Column, "this", parts[1], "table", parts[0])
	case n == 3:
		column = exp.New(exp.Column, "this", parts[2], "table", parts[1], "db", parts[0])
	default:
		column = exp.New(exp.Column, "this", parts[3], "table", parts[2], "db", parts[1], "catalog", parts[0])

		for i := 4; i < n; i++ {
			column = exp.New(exp.Dot, "this", column, "expression", parts[i])
		}
	}

	if len(allComments) > 0 {
		column.AddComments(allComments, false)
	}

	return column
}

// _parse_column_reference
func (p *Parser) parseColumnReference() *exp.Expression {
	this := p.parseField(false, nil, false)
	if this == nil && p.matchNA(tokens.VALUES) && p.settings.ValuesFollowedByParen &&
		(!p.next.Valid() || p.next.Type != tokens.L_PAREN) {
		this = p.parseIdVar(true, nil)
	}

	if this.Is(exp.Identifier) {
		// We bubble up comments from the Identifier to the Column
		node := exp.New(exp.Column, "this", this)
		this = p.expression(node, nil, this.PopComments())
	}

	return this
}

// _build_json_extract(this, path_parts, escape)
func (p *Parser) buildJSONExtract(this *exp.Expression, pathParts []*exp.Expression, escape any) (*exp.Expression, []*exp.Expression) {
	if len(pathParts) > 1 {
		this = p.expr(exp.New(exp.JSONExtract,
			"this", this,
			"expression", exp.New(exp.JSONPath, "expressions", exp.ToList(pathParts), "escape", escape),
			"variant_extract", true,
			"requires_json", p.settings.JsonExtractRequiresJsonExpression,
		))
		pathParts = []*exp.Expression{exp.New(exp.JSONPathRoot)}
	}

	return this, pathParts
}

var selectTokenSet = map[tokens.TokenType]bool{tokens.SELECT: true}

// _parse_colon_as_variant_extract(this)
func (p *Parser) parseColonAsVariantExtract(this *exp.Expression) *exp.Expression {
	pathParts := []*exp.Expression{exp.New(exp.JSONPathRoot)}
	var escape any

	for p.match(tokens.COLON) {
		key := p.parseIdVar(true, selectTokenSet)

		if key != nil {
			if key.Is(exp.Identifier) && key.GetBool("quoted") {
				escape = true
			}
			pathParts = append(pathParts, exp.New(exp.JSONPathKey, "this", key.Name()))
		}

		for {
			if p.match(tokens.DOT) {
				nextKey := p.parseIdVar(true, selectTokenSet)

				if nextKey != nil {
					if nextKey.Is(exp.Identifier) && nextKey.GetBool("quoted") {
						escape = true
					}
					pathParts = append(pathParts, exp.New(exp.JSONPathKey, "this", nextKey.Name()))
				}
			} else if p.match(tokens.L_BRACKET) {
				bracketExpr := p.parseBracketKeyValue(false)

				if !p.match(tokens.R_BRACKET) {
					p.raiseError("Expected ]", nil)
				}

				if bracketExpr != nil {
					if bracketExpr.IsString() {
						pathParts = append(pathParts, exp.New(exp.JSONPathKey, "this", bracketExpr.Name()))
						escape = true
					} else if bracketExpr.IsStar() {
						pathParts = append(pathParts, exp.New(exp.JSONPathSubscript, "this", exp.New(exp.JSONPathWildcard)))
					} else if bracketExpr.IsNumber() {
						pathParts = append(pathParts, exp.New(exp.JSONPathSubscript, "this", pyNumberValue(bracketExpr)))
					} else {
						this, pathParts = p.buildJSONExtract(this, pathParts, escape)
						escape = nil

						this = p.expr(exp.New(exp.Bracket,
							"this", this,
							"expressions", exp.NewList(bracketExpr),
							"json_access", true,
						))
					}
				}
			} else if p.match(tokens.DCOLON) {
				this, pathParts = p.buildJSONExtract(this, pathParts, escape)
				escape = nil

				castType := p.parseTypes(false, false, true, false)
				if castType != nil {
					this = p.expr(exp.New(exp.Cast, "this", this, "to", castType))
				} else {
					p.raiseError("Expected type after '::'", nil)
				}
			} else {
				break
			}
		}
	}

	this, _ = p.buildJSONExtract(this, pathParts, escape)

	return this
}

// _parse_dcolon
func (p *Parser) parseDcolonBase() *exp.Expression {
	return p.parseTypes(false, false, true, false)
}

// _parse_column_ops(this)
func (p *Parser) parseColumnOpsBase(this *exp.Expression) *exp.Expression {
	for p.settings.Brackets[p.curr.Type] {
		this = p.parseBracket(this)
	}

	columnOperators := p.settings.ColumnOperatorsKeys
	castColumnOperators := p.settings.CastColumnOperators
	for p.curr.Valid() {
		opToken := p.curr.Type

		if !columnOperators[opToken] {
			break
		}
		// COLUMN_OPERATORS[DOT] is None; every other entry is a callable.
		hasOp := opToken != tokens.DOT
		p.advance(1)

		var field *exp.Expression
		if castColumnOperators[opToken] {
			field = p.parseDcolon()
			if field == nil {
				p.raiseError("Expected type", nil)
			}
		} else if hasOp && p.curr.Valid() {
			field = p.parseColumnReference()
			if field == nil {
				field = p.parseBitwise()
			}
			if field.Is(exp.Column) && p.matchNA(tokens.DOT) {
				field = p.parseColumnOps(field)
			}
		} else {
			field = p.parseField(true, nil, true)
		}

		// Function calls can be qualified, e.g., x.y.FOO()
		// This converts the final AST to a series of Dots leading to the function call
		// https://cloud.google.com/bigquery/docs/reference/standard-sql/functions-reference#function_call_rules
		if field.Is(exp.Func, exp.Window) && this != nil {
			this = this.Transform(func(n *exp.Expression) *exp.Expression {
				if n.Is(exp.Column) {
					return columnToDotNoDots(n)
				}
				return n
			}, true)
		}

		if hasOp {
			this = p.columnOperator(opToken, this, field)
		} else if this.Is(exp.Column) && !truthy(this.Get("catalog")) {
			this = p.expression(
				exp.New(exp.Column,
					"this", field,
					"table", this.ThisValue(),
					"db", this.Get("table"),
					"catalog", this.Get("db"),
				),
				nil,
				this.Comments(),
			)
		} else if field.Is(exp.Window) {
			// Move the exp.Dot's to the window's function
			windowFunc := p.expr(exp.New(exp.Dot, "this", this, "expression", field.This()))
			field.Set("this", windowFunc)
			this = field
		} else {
			this = p.expr(exp.New(exp.Dot, "this", this, "expression", field))
		}

		if field != nil && len(field.Comments()) > 0 {
			this.AddComments(field.PopComments(), false)
		}

		this = p.parseBracket(this)
	}

	return this
}

// COLUMN_OPERATORS dispatch (table at parser.py:1009), invoked after the
// operator token has been consumed. opToken is never DOT here (that entry is
// None in Python).
func (p *Parser) columnOperator(opToken tokens.TokenType, this *exp.Expression, field *exp.Expression) *exp.Expression {
	if p.over != nil && p.over.ColumnOperators != nil {
		if f, ok := p.over.ColumnOperators[opToken]; ok {
			return f(p, this, field)
		}
	}

	switch opToken {
	case tokens.DOTCOLON:
		return p.expr(exp.New(exp.JSONCast, "this", this, "to", field))
	case tokens.DCOLON:
		return p.buildCast(p.settings.StrictCast, "this", this, "to", field)
	case tokens.ARROW:
		return p.expr(exp.New(exp.JSONExtract,
			"this", this,
			"expression", p.toJSONPath(field),
			"only_json_types", p.settings.JsonArrowsRequireJsonType,
		))
	case tokens.DARROW:
		return p.expr(exp.New(exp.JSONExtractScalar,
			"this", this,
			"expression", p.toJSONPath(field),
			"only_json_types", p.settings.JsonArrowsRequireJsonType,
			"scalar_only", p.flags.JsonExtractScalarScalarOnly,
		))
	case tokens.HASH_ARROW:
		return p.expr(exp.New(exp.JSONBExtract, "this", this, "expression", field))
	case tokens.DHASH_ARROW:
		return p.expr(exp.New(exp.JSONBExtractScalar, "this", this, "expression", field))
	case tokens.PLACEHOLDER:
		return p.expr(exp.New(exp.JSONBContains, "this", this, "expression", field))
	}
	return notPorted("columnOperator:" + opToken.String())
}

// _parse_paren
func (p *Parser) parseParen() *exp.Expression {
	if !p.match(tokens.L_PAREN) {
		return nil
	}

	comments := p.prevComments
	query := p.parseSelect(false, false, true, true)

	var expressions []*exp.Expression
	if query != nil {
		expressions = []*exp.Expression{query}
	} else {
		expressions = p.parseExpressionList()
	}

	this := seqGet(expressions, 0)

	if this == nil && p.matchNA(tokens.R_PAREN) {
		this = p.expr(exp.New(exp.Tuple))
	} else if this.Is(exp.Select, exp.SetOperation) { // exp.UNWRAPPED_QUERIES
		this = p.parseSubquery(this, false)
	} else if this.Is(exp.Subquery, exp.Values) {
		this = p.parseSubquery(p.parseQueryModifiers(p.parseSetOperations(this)), false)
	} else if len(expressions) > 1 || p.prev.Type == tokens.COMMA {
		this = p.expr(exp.New(exp.Tuple, "expressions", exp.ToList(expressions)))
	} else {
		this = p.expr(exp.New(exp.Paren, "this", this))
	}

	if this != nil {
		this.AddComments(comments, false)
	}

	p.matchRParenExpr(this)

	if this.Is(exp.Paren) && this.This().Is(exp.AggFunc) {
		return p.parseWindow(this, false)
	}

	return this
}

// _parse_primary
func (p *Parser) parsePrimaryBase() *exp.Expression {
	if p.matchSet(p.settings.PrimaryParsersKeys) {
		tokenType := p.prev.Type
		token := p.prev
		primary := p.primaryParser(tokenType, token)

		if tokenType == tokens.STRING {
			expressions := []*exp.Expression{primary}
			for p.match(tokens.STRING) {
				expressions = append(expressions, literalString(p.prev.Text))
			}

			if len(expressions) > 1 {
				return p.expr(exp.New(exp.Concat,
					"expressions", exp.ToList(expressions),
					"coalesce", p.flags.ConcatCoalesce,
				))
			}
		}

		return primary
	}

	if p.matchPair(tokens.DOT, tokens.NUMBER) {
		return literalNumber("0." + p.prev.Text)
	}

	return p.parseParen()
}

// _parse_field(any_token=False, tokens=None, anonymous_func=False)
func (p *Parser) parseField(anyToken bool, tokenSet map[tokens.TokenType]bool, anonymousFunc bool) *exp.Expression {
	var field *exp.Expression
	if anonymousFunc {
		field = p.parseFunction(anonymousFunc, true, anyToken)
		if field == nil {
			field = p.parsePrimary()
		}
	} else {
		field = p.parsePrimary()
		if field == nil {
			field = p.parseFunction(anonymousFunc, true, anyToken)
		}
	}
	if field == nil {
		field = p.parseIdVar(anyToken, tokenSet)
	}
	return field
}

// _parse_introducer(token)
func (p *Parser) parseIntroducer(token tokens.Token) *exp.Expression {
	literal := p.parsePrimary()
	if literal != nil {
		return p.expression(
			exp.New(exp.Introducer, "this", token.Text, "expression", literal),
			&token,
			nil,
		)
	}

	return p.identifierExpression(&token, nil)
}

// _parse_session_parameter
func (p *Parser) parseSessionParameter() *exp.Expression {
	var kind any
	this := p.parseIdVar(true, nil)
	if this == nil {
		this = p.parsePrimary()
	}

	if this != nil && p.match(tokens.DOT) {
		kind = this.Name()
		this = p.parseVar(false, nil, false)
		if this == nil {
			this = p.parsePrimary()
		}
	}

	return p.expr(exp.New(exp.SessionParameter, "this", this, "kind", kind))
}

// _parse_alias(this, explicit=False)
func (p *Parser) parseAlias(this *exp.Expression) *exp.Expression {
	return p.parseAliasInternal(this, false)
}

// _parse_alias(this, explicit=True)
func (p *Parser) parseAliasExplicit(this *exp.Expression) *exp.Expression {
	return p.parseAliasInternal(this, true)
}

// _parse_alias(this, explicit=...)
func (p *Parser) parseAliasInternalBase(this *exp.Expression, explicit bool) *exp.Expression {
	// In some dialects, LIMIT and OFFSET can act as both identifiers and keywords (clauses)
	// so this section tries to parse the clause version and if it fails, it treats the token
	// as an identifier (alias)
	if p.canParseLimitOrOffset() {
		return this
	}

	// WINDOW is in ID_VAR_TOKENS, so it can be consumed as an implicit alias. Detect the
	// named-window clause shape (`WINDOW <ident> AS (...)`) and avoid swallowing it.
	if p.canParseNamedWindow() {
		return this
	}

	anyToken := p.match(tokens.ALIAS)
	comments := p.prevComments

	if explicit && !anyToken {
		return this
	}

	if p.match(tokens.L_PAREN) {
		aliases := p.expression(
			exp.New(exp.Aliases,
				"this", this,
				"expressions", exp.ToList(p.parseCSV(func(pp *Parser) *exp.Expression {
					return pp.parseIdVar(anyToken, nil)
				})),
			),
			nil,
			comments,
		)
		p.matchRParenExpr(aliases)
		return aliases
	}

	alias := p.parseIdVar(anyToken, p.settings.AliasTokens)
	if alias == nil && p.settings.StringAliases {
		alias = p.parseStringAsIdentifier()
	}

	if alias != nil {
		comments = append(comments, alias.PopComments()...)
		this = p.expression(exp.New(exp.Alias, "this", this, "alias", alias), nil, comments)
		column := this.This()

		// Moves the comment next to the alias in `expr /* comment */ AS alias`
		if len(this.Comments()) == 0 && column != nil && len(column.Comments()) > 0 {
			this.SetComments(column.PopComments())
		}
	}

	return this
}

// _parse_comprehension(this)
func (p *Parser) parseComprehension(this *exp.Expression) *exp.Expression {
	index := p.index
	expression := p.parseColumn()

	var position any = false // position = self._match(COMMA) and self._parse_column()
	if p.match(tokens.COMMA) {
		position = anyOrNil(p.parseColumn())
	}

	if !p.match(tokens.IN) {
		p.retreat(index - 1)
		return nil
	}
	iterator := p.parseColumn()
	var condition any
	if p.matchTextSeq("IF") {
		condition = anyOrNil(p.parseDisjunction())
	}
	return p.expr(exp.New(exp.Comprehension,
		"this", this,
		"expression", expression,
		"position", position,
		"iterator", iterator,
		"condition", condition,
	))
}

// _parse_star_ops
func (p *Parser) parseStarOps() *exp.Expression {
	starToken := p.prev

	if p.matchTextSeqNA("COLUMNS", "(") {
		this := p.parseFunction(false, true, false)
		if this.Is(exp.Columns) {
			this.Set("unpack", true)
		}
		return this
	}

	node := p.expr(exp.New(exp.Star,
		"except_", listOrNil(p.parseStarOp("EXCEPT", "EXCLUDE")),
		"replace", listOrNil(p.parseStarOp("REPLACE")),
		"rename", listOrNil(p.parseStarOp("RENAME")),
	))
	updatePositions(node, starToken)
	return node
}

// _parse_operator(this)
func (p *Parser) parseOperator(this *exp.Expression) *exp.Expression {
	for {
		if !p.match(tokens.L_PAREN) {
			break
		}

		op := ""
		for p.curr.Valid() && !p.match(tokens.R_PAREN) {
			op += p.curr.Text
			p.advance(1)
		}

		comments := p.prevComments
		this = p.expression(
			exp.New(exp.Operator, "this", this, "operator", op, "expression", p.parseBitwise()),
			nil,
			comments,
		)

		if !p.match(tokens.OPERATOR) {
			break
		}
	}

	return this
}
