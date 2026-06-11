package parser

// This file ports the "function machinery" family from Python parser.py:
// _parse_function/_parse_function_call and the FUNCTION_PARSERS,
// NO_PAREN_FUNCTION_PARSERS and LAMBDAS dispatch tables, the module-level
// build_* function builders (the FUNCTIONS dict), brackets, lambdas, and
// windows.

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/timefmt"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// sqlglotAnonymous mirrors exp.SQLGLOT_ANONYMOUS.
const sqlglotAnonymous = "sqlglot.anonymous"

// ---- small local helpers ----

// literalString mirrors exp.Literal.string.
func literalString(s string) *exp.Expression {
	return exp.New(exp.Literal, "this", s, "is_string", true)
}

// literalNumber mirrors exp.Literal.number.
func literalNumber(s string) *exp.Expression {
	return exp.New(exp.Literal, "this", s, "is_string", false)
}

// seqGetA mirrors helper.seq_get for []any arg lists.
func seqGetA(args []any, i int) any {
	if i >= 0 && i < len(args) {
		return args[i]
	}
	return nil
}

// sliceFrom mirrors Python args[i:] (always a list, possibly empty).
func sliceFrom(args []any, i int) []any {
	if i < len(args) {
		return args[i:]
	}
	return []any{}
}

// asExpr returns the element as an expression (nil if absent or not one).
func asExpr(v any) *exp.Expression {
	e, _ := v.(*exp.Expression)
	return e
}

// temporalTypes mirrors exp.DataType.TEMPORAL_TYPES.
var temporalTypes = map[exp.DType]bool{
	exp.DTypeDATE:          true,
	exp.DTypeDATE32:        true,
	exp.DTypeDATETIME:      true,
	exp.DTypeDATETIME2:     true,
	exp.DTypeDATETIME64:    true,
	exp.DTypeSMALLDATETIME: true,
	exp.DTypeTIME:          true,
	exp.DTypeTIMESTAMP:     true,
	exp.DTypeTIMESTAMPNTZ:  true,
	exp.DTypeTIMESTAMPLTZ:  true,
	exp.DTypeTIMESTAMPTZ:   true,
	exp.DTypeTIMESTAMP_MS:  true,
	exp.DTypeTIMESTAMP_NS:  true,
	exp.DTypeTIMESTAMP_S:   true,
	exp.DTypeTIMETZ:        true,
}

// formatTimeText runs timefmt.FormatTime with FORMAT_MAPPING or TIME_MAPPING,
// mirroring the format_time call in _parse_cast. format_time returns None for
// empty input, which Literal.string then renders as the string "None".
func (p *Parser) formatTimeText(s string) string {
	mapping := p.flags.FormatMapping
	if len(mapping) == 0 {
		mapping = p.flags.TimeMapping
	}
	formatted := timefmt.FormatTime(s, mapping)
	if formatted == "" {
		return "None"
	}
	return formatted
}

// applyIndexOffset mirrors expressions.apply_index_offset. Python annotates
// `this`/`expression` with optimizer.annotate_types (not ported); pre-annotated
// types and integer literals are still visible. Mirrors the generator's
// f2ApplyIndexOffset port of the same Python helper.
func applyIndexOffset(this *exp.Expression, expressions []*exp.Expression, offset int) []*exp.Expression {
	if offset == 0 || len(expressions) != 1 {
		return expressions
	}

	expression := expressions[0]

	if t := this.Type(); t != nil {
		dt, _ := t.Get("this").(exp.DType)
		if dt != exp.DTypeUNKNOWN && dt != exp.DTypeARRAY {
			return expressions
		}
	}

	n := expression
	neg := false
	for n.Is(exp.Neg) {
		neg = !neg
		n = n.This()
	}
	if n.IsExactly(exp.Literal) && !n.GetBool("is_string") {
		if v, err := strconv.ParseInt(n.Name(), 10, 64); err == nil {
			if neg {
				v = -v
			}
			v += int64(offset)
			var out *exp.Expression
			if v < 0 {
				out = exp.New(exp.Neg, "this",
					exp.New(exp.Literal, "this", strconv.FormatInt(-v, 10), "is_string", false))
			} else {
				out = exp.New(exp.Literal, "this", strconv.FormatInt(v, 10), "is_string", false)
			}
			return []*exp.Expression{out}
		}
	}

	return expressions
}

// columnParts mirrors Column.parts (catalog, db, table, name order).
func columnParts(column *exp.Expression) []*exp.Expression {
	var parts []*exp.Expression
	for _, part := range []string{"catalog", "db", "table", "this"} {
		if e := column.GetExpr(part); e != nil {
			parts = append(parts, e)
		}
	}
	return parts
}

// columnToDot mirrors Column.to_dot(include_dots=True).
func columnToDot(column *exp.Expression) *exp.Expression {
	parts := columnParts(column)
	parent := column.Parent()

	for parent.Is(exp.Dot) {
		parts = append(parts, parent.Expr())
		parent = parent.Parent()
	}

	if len(parts) > 1 {
		copies := make([]*exp.Expression, len(parts))
		for i, part := range parts {
			copies[i] = part.Copy()
		}
		return exp.DotBuild(copies...)
	}
	return parts[0]
}

// ---- module-level builders (parser.py lines 45-290) ----

// build_var_map
func (p *Parser) buildVarMap(args []any) *exp.Expression {
	if len(args) == 1 {
		if e := asExpr(args[0]); e.IsStar() {
			return exp.New(exp.StarMap, "this", e)
		}
	}

	var keys []any
	var values []any
	for i := 0; i < len(args); i += 2 {
		keys = append(keys, args[i])
		if i+1 < len(args) {
			values = append(values, args[i+1])
		}
	}

	return exp.New(exp.VarMap,
		"keys", exp.New(exp.Array, "expressions", keys),
		"values", exp.New(exp.Array, "expressions", values),
	)
}

// build_like
func buildLike(args []any) *exp.Expression {
	like := exp.New(exp.Like, "this", seqGetA(args, 1), "expression", seqGetA(args, 0))
	if len(args) > 2 {
		return exp.New(exp.Escape, "this", like, "expression", seqGetA(args, 2))
	}
	return like
}

// build_logarithm
func (p *Parser) buildLogarithm(args []any) *exp.Expression {
	// Default argument order is base, expression
	this := seqGetA(args, 0)
	expression := seqGetA(args, 1)

	if truthy(expression) {
		if !p.flags.LogBaseFirst {
			this, expression = expression, this
		}
		return exp.New(exp.Log, "this", this, "expression", expression)
	}

	kind := exp.Log
	if p.settings.LogDefaultsToLn {
		kind = exp.Ln
	}
	return exp.New(kind, "this", this)
}

// build_hex
func (p *Parser) buildHex(args []any) *exp.Expression {
	arg := seqGetA(args, 0)
	if p.flags.HexLowercase {
		return exp.New(exp.LowerHex, "this", arg)
	}
	return exp.New(exp.Hex, "this", arg)
}

// build_lower
func buildLower(args []any) *exp.Expression {
	// LOWER(HEX(..)) can be simplified to LowerHex to simplify its transpilation
	arg := asExpr(seqGetA(args, 0))
	if arg.Is(exp.Hex) {
		return exp.New(exp.LowerHex, "this", arg.This())
	}
	return exp.New(exp.Lower, "this", arg)
}

// build_upper
func buildUpper(args []any) *exp.Expression {
	// UPPER(HEX(..)) can be simplified to Hex to simplify its transpilation
	arg := asExpr(seqGetA(args, 0))
	if arg.Is(exp.Hex) {
		return exp.New(exp.Hex, "this", arg.This())
	}
	return exp.New(exp.Upper, "this", arg)
}

// build_extract_json_with_path
func (p *Parser) buildExtractJSONWithPath(kind exp.Kind, args []any) *exp.Expression {
	expression := exp.New(kind,
		"this", seqGetA(args, 0),
		"expression", anyOrNil(p.toJSONPath(asExpr(seqGetA(args, 1)))),
	)
	if len(args) > 2 && kind == exp.JSONExtract {
		expression.Set("expressions", sliceFrom(args, 2))
	}
	if kind == exp.JSONExtractScalar {
		expression.Set("scalar_only", p.flags.JsonExtractScalarScalarOnly)
	}
	return expression
}

// build_mod
func buildMod(args []any) *exp.Expression {
	this := seqGetA(args, 0)
	expression := seqGetA(args, 1)

	// Wrap the operands if they are binary nodes, e.g. MOD(a + 1, 7) -> (a + 1) % 7
	if e := asExpr(this); e.Is(exp.Binary) {
		this = exp.New(exp.Paren, "this", e)
	}
	if e := asExpr(expression); e.Is(exp.Binary) {
		expression = exp.New(exp.Paren, "this", e)
	}

	return exp.New(exp.Mod, "this", this, "expression", expression)
}

// build_pad
func buildPad(args []any, isLeft bool) *exp.Expression {
	return exp.New(exp.Pad,
		"this", seqGetA(args, 0),
		"expression", seqGetA(args, 1),
		"fill_pattern", seqGetA(args, 2),
		"is_left", isLeft,
	)
}

// build_array_constructor
func (p *Parser) buildArrayConstructor(kind exp.Kind, args []*exp.Expression, bracketKind tokens.TokenType) *exp.Expression {
	arrayExp := exp.New(kind, "expressions", args)

	if kind == exp.Array && p.flags.HasDistinctArrayConstructors {
		arrayExp.Set("bracket_notation", bracketKind == tokens.L_BRACKET)
	}

	return arrayExp
}

// build_convert_timezone (default_source_tz=None in the base FUNCTIONS table)
func buildConvertTimezone(args []any) *exp.Expression {
	if len(args) == 2 {
		return exp.New(exp.ConvertTimezone,
			"source_tz", nil,
			"target_tz", seqGetA(args, 0),
			"timestamp", seqGetA(args, 1),
		)
	}
	return exp.FromArgList(exp.ConvertTimezone, args)
}

// build_trim
func buildTrim(args []any, isLeft bool) *exp.Expression {
	this := seqGetA(args, 0)
	expression := seqGetA(args, 1)

	position := "LEADING"
	if !isLeft {
		position = "TRAILING"
	}
	return exp.New(exp.Trim, "this", this, "expression", expression, "position", position)
}

// build_coalesce (is_nvl=None, is_null=None in the base FUNCTIONS table)
func buildCoalesce(args []any) *exp.Expression {
	return exp.New(exp.Coalesce,
		"this", seqGetA(args, 0),
		"expressions", sliceFrom(args, 1),
		"is_nvl", nil,
		"is_null", nil,
	)
}

// build_locate_strposition
func buildLocateStrposition(args []any) *exp.Expression {
	return exp.New(exp.StrPosition,
		"this", seqGetA(args, 1),
		"substr", seqGetA(args, 0),
		"position", seqGetA(args, 2),
	)
}

// build_array_append
func (p *Parser) buildArrayAppend(args []any) *exp.Expression {
	return exp.New(exp.ArrayAppend,
		"this", seqGetA(args, 0),
		"expression", seqGetA(args, 1),
		"null_propagation", p.flags.ArrayFuncsPropagatesNulls,
	)
}

// build_array_prepend
func (p *Parser) buildArrayPrepend(args []any) *exp.Expression {
	return exp.New(exp.ArrayPrepend,
		"this", seqGetA(args, 0),
		"expression", seqGetA(args, 1),
		"null_propagation", p.flags.ArrayFuncsPropagatesNulls,
	)
}

// build_array_concat
func (p *Parser) buildArrayConcat(args []any) *exp.Expression {
	return exp.New(exp.ArrayConcat,
		"this", seqGetA(args, 0),
		"expressions", sliceFrom(args, 1),
		"null_propagation", p.flags.ArrayFuncsPropagatesNulls,
	)
}

// build_array_remove
func (p *Parser) buildArrayRemove(args []any) *exp.Expression {
	return exp.New(exp.ArrayRemove,
		"this", seqGetA(args, 0),
		"expression", seqGetA(args, 1),
		"null_propagation", p.flags.ArrayFuncsPropagatesNulls,
	)
}

// customFunctionBuilder dispatches the FUNCTIONS dict entries that don't
// resolve through Func.from_arg_list (parser.py FUNCTIONS, line 328).
func (p *Parser) customFunctionBuilder(name string, args []any) *exp.Expression {
	if p.over != nil && p.over.Functions != nil {
		if f, ok := p.over.Functions[name]; ok {
			return f(p, args)
		}
	}

	switch name {
	case "COALESCE", "IFNULL", "NVL":
		return buildCoalesce(args)
	case "ARRAY":
		return exp.New(exp.Array, "expressions", args)
	case "ARRAYAGG", "ARRAY_AGG":
		// ARRAY_AGG_INCLUDES_NULLS is bool|None in Python (only True or None
		// are used); the generated bool flag encodes None as false.
		var nullsExcluded any
		if !p.flags.ArrayAggIncludesNulls {
			nullsExcluded = true
		}
		return exp.New(exp.ArrayAgg, "this", seqGetA(args, 0), "nulls_excluded", nullsExcluded)
	case "ARRAY_APPEND":
		return p.buildArrayAppend(args)
	case "ARRAY_CAT", "ARRAY_CONCAT":
		return p.buildArrayConcat(args)
	case "ARRAY_INTERSECT", "ARRAY_INTERSECTION":
		return exp.New(exp.ArrayIntersect, "expressions", args)
	case "ARRAY_PREPEND":
		return p.buildArrayPrepend(args)
	case "ARRAY_REMOVE":
		return p.buildArrayRemove(args)
	case "COUNT":
		return exp.New(exp.Count, "this", seqGetA(args, 0), "expressions", sliceFrom(args, 1), "big_int", true)
	case "CONCAT":
		return exp.New(exp.Concat,
			"expressions", args,
			"safe", !p.flags.StrictStringConcat,
			"coalesce", p.flags.ConcatCoalesce,
		)
	case "CONCAT_WS":
		return exp.New(exp.ConcatWs,
			"expressions", args,
			"safe", !p.flags.StrictStringConcat,
			"coalesce", p.flags.ConcatWsCoalesce,
		)
	case "CONVERT_TIMEZONE":
		return buildConvertTimezone(args)
	case "DATE_TO_DATE_STR":
		return exp.New(exp.Cast,
			"this", seqGetA(args, 0),
			"to", exp.New(exp.DataType, "this", exp.DTypeTEXT),
		)
	case "GENERATE_DATE_ARRAY":
		step := seqGetA(args, 2)
		if !truthy(step) {
			step = exp.New(exp.Interval, "this", literalString("1"), "unit", exp.NewVar("DAY"))
		}
		return exp.New(exp.GenerateDateArray,
			"start", seqGetA(args, 0),
			"end", seqGetA(args, 1),
			"step", step,
		)
	case "GENERATE_UUID", "UUID":
		var isString any
		if p.flags.UuidIsStringType {
			isString = true
		}
		return exp.New(exp.Uuid, "is_string", isString)
	case "GLOB":
		return exp.New(exp.Glob, "this", seqGetA(args, 1), "expression", seqGetA(args, 0))
	case "GREATEST":
		return exp.New(exp.Greatest,
			"this", seqGetA(args, 0),
			"expressions", sliceFrom(args, 1),
			"ignore_nulls", p.flags.LeastGreatestIgnoresNulls,
		)
	case "LEAST":
		return exp.New(exp.Least,
			"this", seqGetA(args, 0),
			"expressions", sliceFrom(args, 1),
			"ignore_nulls", p.flags.LeastGreatestIgnoresNulls,
		)
	case "HEX", "TO_HEX":
		return p.buildHex(args)
	case "JSON_EXTRACT":
		return p.buildExtractJSONWithPath(exp.JSONExtract, args)
	case "JSON_EXTRACT_SCALAR", "JSON_EXTRACT_PATH_TEXT":
		return p.buildExtractJSONWithPath(exp.JSONExtractScalar, args)
	case "JSON_KEYS":
		return exp.New(exp.JSONKeys,
			"this", seqGetA(args, 0),
			"expression", anyOrNil(p.toJSONPath(asExpr(seqGetA(args, 1)))),
		)
	case "LIKE":
		return buildLike(args)
	case "LOG":
		return p.buildLogarithm(args)
	case "LOG2":
		return exp.New(exp.Log, "this", literalNumber("2"), "expression", seqGetA(args, 0))
	case "LOG10":
		return exp.New(exp.Log, "this", literalNumber("10"), "expression", seqGetA(args, 0))
	case "LOWER":
		return buildLower(args)
	case "LPAD", "LEFTPAD":
		return buildPad(args, true)
	case "LTRIM":
		return buildTrim(args, true)
	case "MOD":
		return buildMod(args)
	case "RIGHTPAD", "RPAD":
		return buildPad(args, false)
	case "RTRIM":
		return buildTrim(args, false)
	case "SCOPE_RESOLUTION":
		if len(args) != 2 {
			return exp.New(exp.ScopeResolution, "expression", seqGetA(args, 0))
		}
		return exp.New(exp.ScopeResolution, "this", seqGetA(args, 0), "expression", seqGetA(args, 1))
	case "CHARINDEX", "LOCATE":
		return buildLocateStrposition(args)
	case "TIME_TO_TIME_STR":
		return exp.New(exp.Cast,
			"this", seqGetA(args, 0),
			"to", exp.New(exp.DataType, "this", exp.DTypeTEXT),
		)
	case "TS_OR_DS_TO_DATE_STR":
		return exp.New(exp.Substring,
			"this", exp.New(exp.Cast,
				"this", seqGetA(args, 0),
				"to", exp.New(exp.DataType, "this", exp.DTypeTEXT),
			),
			"start", literalNumber("1"),
			"length", literalNumber("10"),
		)
	case "UNNEST":
		expressions := []any{} // ensure_list(seq_get(args, 0))
		if v := seqGetA(args, 0); v != nil {
			expressions = append(expressions, v)
		}
		return exp.New(exp.Unnest, "expressions", expressions)
	case "UPPER":
		return buildUpper(args)
	case "UUID_STRING":
		var isString any
		if p.flags.UuidIsStringType {
			isString = true
		}
		return exp.New(exp.Uuid,
			"this", seqGetA(args, 0),
			"name", seqGetA(args, 1),
			"is_string", isString,
		)
	case "VAR_MAP":
		return p.buildVarMap(args)
	}
	p.raiseError("No custom function builder for "+name, nil)
	return nil
}

// ---- dispatch tables ----

// noParenFunctionParser dispatches NO_PAREN_FUNCTION_PARSERS (parser.py 1469)
// after membership was checked via p.settings.NoParenFunctionParsersKeys.
func (p *Parser) noParenFunctionParser(name string) *exp.Expression {
	if p.over != nil && p.over.NoParenFunctionParsers != nil {
		if f, ok := p.over.NoParenFunctionParsers[name]; ok {
			return f(p)
		}
	}

	switch name {
	case "ANY":
		return p.expr(exp.New(exp.Any, "this", p.parseBitwise()))
	case "CASE":
		return p.parseCase()
	case "CONNECT_BY_ROOT":
		return p.expr(exp.New(exp.ConnectByRoot, "this", p.parseColumn()))
	case "IF":
		return p.parseIf()
	case "PRIOR":
		// Registered dynamically by _parse_connect_with_prior; the key is only
		// present in NoParenFunctionParsersKeys while parsing CONNECT BY.
		return p.expr(exp.New(exp.Prior, "this", p.parseBitwise()))
	}
	p.raiseError("No no-paren function parser for "+name, nil)
	return nil
}

// functionParser dispatches FUNCTION_PARSERS (parser.py 1487) after
// membership was checked via p.settings.FunctionParsersKeys.
func (p *Parser) functionParser(name string) *exp.Expression {
	if p.over != nil && p.over.FunctionParsers != nil {
		if f, ok := p.over.FunctionParsers[name]; ok {
			return f(p)
		}
	}

	switch name {
	case "ARG_MAX", "ARGMAX", "MAX_BY": // exp.ArgMax.sql_names()
		return p.parseMaxMinBy(exp.ArgMax)
	case "ARG_MIN", "ARGMIN", "MIN_BY": // exp.ArgMin.sql_names()
		return p.parseMaxMinBy(exp.ArgMin)
	case "CAST":
		return p.parseCast(p.settings.StrictCast, nil)
	case "CEIL":
		return p.parseCeilFloor(exp.Ceil)
	case "CONVERT":
		return p.parseConvert(p.settings.StrictCast, nil)
	case "CHAR", "CHR":
		return p.parseChar()
	case "DECODE":
		return p.parseDecode()
	case "EXTRACT":
		return p.parseExtract()
	case "FLOOR":
		return p.parseCeilFloor(exp.Floor)
	case "GAP_FILL":
		return p.parseGapFill()
	case "INITCAP":
		return p.parseInitcap()
	case "JSON_OBJECT":
		return p.parseJSONObject(false)
	case "JSON_OBJECTAGG":
		return p.parseJSONObject(true)
	case "JSON_TABLE":
		return p.parseJSONTable()
	case "MATCH":
		return p.parseMatchAgainst()
	case "NORMALIZE":
		return p.parseNormalize()
	case "OPENJSON":
		return p.parseOpenJSON()
	case "OVERLAY":
		return p.parseOverlay()
	case "POSITION":
		return p.parsePosition(false)
	case "SAFE_CAST", "TRY_CAST":
		return p.parseCast(false, true)
	case "STRING_AGG":
		return p.parseStringAgg()
	case "SUBSTRING":
		return p.parseSubstring()
	case "TRIM":
		return p.parseTrim()
	case "TRY_CONVERT":
		return p.parseConvert(false, true)
	case "XMLELEMENT":
		return p.parseXMLElement()
	case "XMLTABLE":
		return p.parseXMLTable()
	}
	p.raiseError("No function parser for "+name, nil)
	return nil
}

// lambdaParser dispatches LAMBDAS (parser.py 989) after the token was
// matched via p.settings.LambdasKeys.
func (p *Parser) lambdaParser(tt tokens.TokenType, expressions []*exp.Expression) *exp.Expression {
	if p.over != nil && p.over.Lambdas != nil {
		if f, ok := p.over.Lambdas[tt]; ok {
			return f(p, expressions)
		}
	}

	switch tt {
	case tokens.ARROW:
		return p.expr(exp.New(exp.Lambda,
			"this", p.replaceLambda(p.parseDisjunction(), expressions),
			"expressions", expressions,
		))
	case tokens.FARROW:
		return p.expr(exp.New(exp.Kwarg,
			"this", exp.NewVar(expressions[0].Name()),
			"expression", p.parseDisjunction(),
		))
	}
	p.raiseError("No lambda parser for "+tt.String(), nil)
	return nil
}

// ---- methods (in parser.py order) ----

// _parse_function — the frozen signature drops the Python `functions` dict
// override, which is always None in the base parser.
func (p *Parser) parseFunctionBase(anonymous, optionalParens, anyToken bool) *exp.Expression {
	// This allows us to also parse {fn <function>} syntax (Snowflake, MySQL support this)
	// See: https://community.snowflake.com/s/article/SQL-Escape-Sequences
	fnSyntax := false
	if p.matchNA(tokens.L_BRACE) && p.next.Valid() && strings.ToUpper(p.next.Text) == "FN" {
		p.advance(2)
		fnSyntax = true
	}

	fn := p.parseFunctionCall(anonymous, optionalParens, anyToken)

	if fnSyntax {
		p.match(tokens.R_BRACE)
	}

	return fn
}

// _parse_function_args
func (p *Parser) parseFunctionArgs(alias bool) []*exp.Expression {
	return p.parseCSV(func(pp *Parser) *exp.Expression { return pp.parseLambda(alias) })
}

// _parse_function_call
func (p *Parser) parseFunctionCall(anonymous, optionalParens, anyToken bool) *exp.Expression {
	if !p.curr.Valid() {
		return nil
	}

	comments := p.curr.Comments
	prev := p.prev
	token := p.curr
	tokenType := p.curr.Type
	var this any = p.curr.Text
	upper := strings.ToUpper(p.curr.Text)

	afterDot := prev.Type == tokens.DOT
	hasNoParenParser := p.settings.NoParenFunctionParsersKeys[upper]
	if optionalParens && hasNoParenParser && !p.settings.InvalidFuncNameTokens[tokenType] && !afterDot {
		p.advance(1)
		return p.parseWindow(p.noParenFunctionParser(upper), false)
	}

	if p.next.Type != tokens.L_PAREN {
		noParenKind, isNoParen := p.settings.NoParenFunctions[tokenType]
		if optionalParens && isNoParen && !afterDot {
			p.advance(1)
			return p.expr(exp.New(noParenKind))
		}

		return nil
	}

	if anyToken {
		if p.settings.ReservedTokens[tokenType] {
			return nil
		}
	} else if !p.settings.FuncTokens[tokenType] {
		return nil
	}

	p.advance(2)

	hasParser := p.settings.FunctionParsersKeys[upper]
	var result *exp.Expression
	if hasParser && !anonymous {
		result = p.functionParser(upper)
	} else {
		subqueryPredicate := p.settings.SubqueryPredicates[tokenType]

		if subqueryPredicate != 0 {
			var expr *exp.Expression
			if p.settings.SubqueryTokens[p.curr.Type] {
				expr = p.parseSelect(false, false, true, true)
				p.matchRParen()
			} else if prev.Valid() && (prev.Type == tokens.LIKE || prev.Type == tokens.ILIKE) {
				// Backtrack one token since we've consumed the L_PAREN here. Instead, we'd like
				// to parse "LIKE [ANY | ALL] (...)" as a whole into an exp.Tuple or exp.Paren
				p.advance(-1)
				expr = p.parseBitwise()
			}

			if expr != nil {
				return p.expression(exp.New(subqueryPredicate, "this", expr), nil, comments)
			}
		}

		functionKind, isKind := p.settings.FunctionKinds[upper]
		isCustom := p.settings.CustomFunctions[upper]
		function := isKind || isCustom
		knownFunction := function && !anonymous

		alias := !knownFunction || p.settings.FunctionsWithAliasedArgs[upper]
		args := p.parseFunctionArgs(alias)
		argsList := exp.ToList(args)

		var postFuncComments []string
		if p.curr.Valid() {
			postFuncComments = p.curr.Comments
		}
		if knownFunction && len(postFuncComments) > 0 {
			// If the user-inputted comment "/* sqlglot.anonymous */" is following the function
			// call we'll construct it as exp.Anonymous, even if it's "known"
			for _, comment := range postFuncComments {
				if strings.HasPrefix(strings.TrimLeftFunc(comment, unicode.IsSpace), sqlglotAnonymous) {
					knownFunction = false
					break
				}
			}
		}

		if alias && knownFunction {
			args = p.kvToPropEq(args, false)
			argsList = exp.ToList(args)
		}

		if knownFunction {
			var fn *exp.Expression
			p.funcValidationArgs = nil
			if isCustom {
				p.builderArgsOverride = nil
				fn = p.customFunctionBuilder(upper, argsList)
				if p.builderArgsOverride != nil {
					argsList = p.builderArgsOverride
					p.builderArgsOverride = nil
				}
			} else {
				fn = exp.FromArgList(functionKind, argsList)
			}

			validationArgs := argsList
			if p.funcValidationArgs != nil {
				validationArgs = p.funcValidationArgs
				p.funcValidationArgs = nil
			}
			fn = p.validateExpression(fn, validationArgs)
			if p.flags.PreserveOriginalNames {
				fn.Meta()["name"] = this
			}

			result = fn
		} else {
			if tokenType == tokens.IDENTIFIER {
				id := exp.New(exp.Identifier, "this", this, "quoted", true)
				updatePositions(id, token)
				this = id
			}

			result = p.expr(exp.New(exp.Anonymous, "this", this, "expressions", argsList))
		}

		updatePositions(result, token)
	}

	if result != nil {
		result.AddComments(comments, false)
	}

	if hasParser {
		p.matchExpr(tokens.R_PAREN, result)
	} else {
		p.matchRParenExpr(result)
	}
	return p.parseWindow(result, false)
}

// _to_prop_eq
func (p *Parser) toPropEqBase(expression *exp.Expression, index int) *exp.Expression {
	_ = index
	return expression
}

// _kv_to_prop_eq
func (p *Parser) kvToPropEq(expressions []*exp.Expression, parseMap bool) []*exp.Expression {
	transformed := make([]*exp.Expression, 0, len(expressions))

	for index, e := range expressions {
		if e.Is(p.settings.KeyValueDefinitions...) {
			if e.Is(exp.Alias) {
				e = p.expr(exp.New(exp.PropertyEQ, "this", e.Get("alias"), "expression", e.This()))
			}

			if !e.Is(exp.PropertyEQ) {
				var thisArg any
				if parseMap {
					thisArg = e.This()
				} else {
					thisArg = exp.ToIdentifier(e.This().Name(), nil)
				}
				e = p.expr(exp.New(exp.PropertyEQ, "this", thisArg, "expression", e.Expr()))
			}

			if eThis := e.This(); eThis.Is(exp.Column) {
				eThis.Replace(eThis.This())
			}
		} else {
			e = p.toPropEq(e, index)
		}

		transformed = append(transformed, e)
	}

	return transformed
}

// _parse_function_parameter
func (p *Parser) parseFunctionParameterBase() *exp.Expression {
	return p.parseColumnDef(p.parseIdVar(true, nil), false)
}

// _parse_user_defined_function — kind 0 mirrors Python's kind=None (the
// parameter is unused in the base parser).
func (p *Parser) parseUserDefinedFunctionBase(kind tokens.TokenType) *exp.Expression {
	_ = kind
	this := p.parseTableParts(true, false, false, false)

	if !p.match(tokens.L_PAREN) {
		return this
	}

	expressions := p.parseCSV((*Parser).parseFunctionParameter)
	p.matchRParen()
	return p.expr(exp.New(exp.UserDefinedFunction,
		"this", this,
		"expressions", expressions,
		"wrapped", true,
	))
}

// _parse_lambda_arg
func (p *Parser) parseLambdaArgBase() *exp.Expression {
	return p.parseIdVar(true, nil)
}

// _parse_lambda
func (p *Parser) parseLambdaBase(alias bool) *exp.Expression {
	nextTokenType := p.next.Type

	// Fast path: simple atom (column, literal, null, bool) followed by , or )
	if p.settings.LambdaArgTerminators[nextTokenType] {
		if atom := p.parseAtom(); atom != nil {
			return atom
		}
	}

	index := p.index

	if p.match(tokens.L_PAREN) {
		expressions := p.parseCSV((*Parser).parseLambdaArg)

		if !p.match(tokens.R_PAREN) {
			p.retreat(index)
		} else if p.matchSet(p.settings.LambdasKeys) {
			return p.lambdaParser(p.prev.Type, expressions)
		} else {
			p.retreat(index)
		}
	} else if p.settings.TypedLambdaArgs || p.settings.LambdasKeys[nextTokenType] {
		expressions := []*exp.Expression{p.parseLambdaArg()}

		if p.matchSet(p.settings.LambdasKeys) {
			return p.lambdaParser(p.prev.Type, expressions)
		}

		p.retreat(index)
	}

	var this *exp.Expression

	if p.match(tokens.DISTINCT) {
		this = p.expr(exp.New(exp.Distinct,
			"expressions", p.parseCSV((*Parser).parseDisjunction),
		))
	} else {
		p.match(tokens.ALL) // ALL is the default/no-op aggregate modifier (SQL-92)
		this = p.parseSelectOrExpression(alias)
	}

	return p.parseLimit(
		p.parseRespectOrIgnoreNulls(
			p.parseOrder(p.parseHavingMax(p.parseRespectOrIgnoreNulls(this)), false),
		),
		false, false,
	)
}

// _parse_bracket_key_value(is_map=False) — is_map is only used by dialect
// overrides.
func (p *Parser) parseBracketKeyValueBase(isMap bool) *exp.Expression {
	_ = isMap
	return p.parseSlice(p.parseAliasExplicit(p.parseDisjunction()))
}

// _parse_odbc_datetime_literal parses a datetime column in ODBC format, e.g.
// `{d'yyyy-mm-dd'}` parses as a Date column.
// https://learn.microsoft.com/en-us/sql/odbc/reference/develop-app/date-time-and-timestamp-literals
func (p *Parser) parseODBCDatetimeLiteral() *exp.Expression {
	p.match(tokens.VAR)
	kind := p.settings.OdbcDatetimeLiterals[strings.ToLower(p.prev.Text)]
	expression := p.expr(exp.New(kind, "this", p.parseString()))
	if !p.match(tokens.R_BRACE) {
		p.raiseError("Expected }", nil)
	}
	return expression
}

// _parse_bracket
func (p *Parser) parseBracketBase(this *exp.Expression) *exp.Expression {
	if !p.matchSet(p.settings.Brackets) {
		return this
	}

	parseMap := false
	if p.settings.MapKeysAreArbitraryExpressions {
		mapIndex := p.index - 2
		if mapIndex < 0 {
			mapIndex += p.tokensSize // seq_get supports Python negative indexing
		}
		if mapIndex >= 0 && mapIndex < p.tokensSize {
			parseMap = strings.ToUpper(p.tokens[mapIndex].Text) == "MAP"
		}
	}

	bracketKind := p.prev.Type
	if bracketKind == tokens.L_BRACE && p.curr.Valid() && p.curr.Type == tokens.VAR {
		if _, ok := p.settings.OdbcDatetimeLiterals[strings.ToLower(p.curr.Text)]; ok {
			return p.parseODBCDatetimeLiteral()
		}
	}

	expressions := p.parseCSV(func(pp *Parser) *exp.Expression {
		return pp.parseBracketKeyValue(bracketKind == tokens.L_BRACE)
	})

	if bracketKind == tokens.L_BRACKET && !p.match(tokens.R_BRACKET) {
		p.raiseError("Expected ]", nil)
	} else if bracketKind == tokens.L_BRACE && !p.match(tokens.R_BRACE) {
		p.raiseError("Expected }", nil)
	}

	// https://duckdb.org/docs/sql/data_types/struct.html#creating-structs
	if bracketKind == tokens.L_BRACE {
		this = p.expr(exp.New(exp.Struct,
			"expressions", p.kvToPropEq(expressions, parseMap),
		))
	} else if this == nil {
		this = p.buildArrayConstructor(exp.Array, expressions, bracketKind)
	} else {
		if constructorType, ok := p.settings.ArrayConstructors[strings.ToUpper(this.Name())]; ok {
			return p.buildArrayConstructor(constructorType, expressions, bracketKind)
		}

		expressions = applyIndexOffset(this, expressions, -p.flags.IndexOffset)
		bracket := exp.New(exp.Bracket, "this", this, "expressions", expressions)
		this = p.expression(bracket, nil, this.PopComments())
	}

	p.addComments(this)
	return p.parseBracket(this)
}

// _parse_slice
func (p *Parser) parseSlice(this *exp.Expression) *exp.Expression {
	if !p.match(tokens.COLON) {
		return this
	}

	var end *exp.Expression
	if p.matchPairNA(tokens.DASH, tokens.COLON) {
		p.advance(1)
		end = exp.New(exp.Neg, "this", literalNumber("1"))
	} else {
		end = p.parseAssignment()
	}
	var step *exp.Expression
	if p.match(tokens.COLON) {
		step = p.parseUnary()
	}
	return p.expr(exp.New(exp.Slice, "this", this, "expression", end, "step", step))
}

// _parse_case
func (p *Parser) parseCase() *exp.Expression {
	if p.matchNA(tokens.DOT) {
		// Avoid raising on valid expressions like case.*, supported by, e.g., spark & snowflake
		p.retreat(p.index - 1)
		return nil
	}

	var ifs []*exp.Expression
	var defaultExpr *exp.Expression

	comments := p.prevComments
	expression := p.parseDisjunction()

	for p.match(tokens.WHEN) {
		this := p.parseDisjunction()
		p.match(tokens.THEN)
		then := p.parseDisjunction()
		ifs = append(ifs, p.expr(exp.New(exp.If, "this", this, "true", then)))
	}

	if p.match(tokens.ELSE) {
		defaultExpr = p.parseDisjunction()
	}

	if !p.match(tokens.END) {
		// Python checks default.this.sql().upper() == "END"; the generator is
		// not wired into the parser, so the unquoted name is compared instead.
		if defaultExpr.Is(exp.Interval) && strings.ToUpper(defaultExpr.This().Name()) == "END" {
			defaultExpr = exp.NewColumn("interval", nil, nil, nil)
		} else {
			tok := p.prev
			p.raiseError("Expected END after CASE", &tok)
		}
	}

	return p.expression(
		exp.New(exp.Case, "this", expression, "ifs", ifs, "default", defaultExpr),
		nil,
		comments,
	)
}

// _parse_if
func (p *Parser) parseIfBase() *exp.Expression {
	var this *exp.Expression
	if p.match(tokens.L_PAREN) {
		args := p.parseCSV(func(pp *Parser) *exp.Expression {
			return pp.parseAliasExplicit(pp.parseAssignment())
		})
		argsList := exp.ToList(args)
		this = p.validateExpression(exp.FromArgList(exp.If, argsList), argsList)
		p.matchRParen()
	} else {
		index := p.index - 1

		if p.settings.NoParenIfCommands && index == 0 {
			return p.parseAsCommand(p.prev)
		}

		condition := p.parseDisjunction()

		if condition == nil {
			p.retreat(index)
			return nil
		}

		p.match(tokens.THEN)
		trueExpr := p.parseDisjunction()
		var falseExpr *exp.Expression
		if p.match(tokens.ELSE) {
			falseExpr = p.parseDisjunction()
		}
		p.match(tokens.END)
		this = p.expr(exp.New(exp.If, "this", condition, "true", trueExpr, "false", falseExpr))
	}

	return this
}

// _parse_extract
func (p *Parser) parseExtractBase() *exp.Expression {
	this := p.parseFunction(false, true, false)
	if this == nil {
		this = p.parseVarOrString(true)
	}

	if p.match(tokens.FROM) {
		return p.expr(exp.New(exp.Extract, "this", this, "expression", p.parseBitwise()))
	}

	if !p.match(tokens.COMMA) {
		tok := p.prev
		p.raiseError("Expected FROM or comma after EXTRACT", &tok)
	}

	return p.expr(exp.New(exp.Extract, "this", this, "expression", p.parseBitwise()))
}

// _parse_gap_fill
func (p *Parser) parseGapFill() *exp.Expression {
	p.match(tokens.TABLE)
	this := p.parseTable(false, false, nil, false, false, false, false)

	p.match(tokens.COMMA)
	argsList := append(
		exp.NewList(this),
		exp.ToList(p.parseCSV(func(pp *Parser) *exp.Expression { return pp.parseLambda(false) }))...,
	)

	gapFill := exp.FromArgList(exp.GapFill, argsList)
	return p.validateExpression(gapFill, argsList)
}

// _parse_char
func (p *Parser) parseChar() *exp.Expression {
	expressions := p.parseCSV((*Parser).parseAssignment)
	var charset any = false
	if p.match(tokens.USING) {
		charset = anyOrNil(p.parseCharsetName())
	}
	return p.expr(exp.New(exp.Chr, "expressions", expressions, "charset", charset))
}

// _parse_charset_name parses a charset name after USING or CHARACTER SET.
// Dialects that need to preserve quoting for specific name shapes override
// this.
func (p *Parser) parseCharsetNameBase() *exp.Expression {
	return p.parseVar(false, map[tokens.TokenType]bool{
		tokens.BINARY:     true,
		tokens.IDENTIFIER: true,
	}, false)
}

// _parse_cast(strict, safe=None) — safe is tri-state (nil/true/false).
func (p *Parser) parseCast(strict bool, safe any) *exp.Expression {
	this := p.parseAssignment()

	if !p.match(tokens.ALIAS) {
		if p.match(tokens.COMMA) {
			return p.expr(exp.New(exp.CastToStrType, "this", this, "to", p.parseString()))
		}

		p.raiseError("Expected AS after CAST", nil)
	}

	var fmt *exp.Expression
	to := p.parseTypes(false, false, true, true)

	var defaultExpr *exp.Expression
	if p.match(tokens.DEFAULT) {
		defaultExpr = p.parseBitwise()
		p.matchTextSeq("ON", "CONVERSION", "ERROR")
	}

	if p.matchSet(map[tokens.TokenType]bool{tokens.FORMAT: true, tokens.COMMA: true}) {
		fmtString := p.parseWrapped((*Parser).parseString, true)
		fmt = p.parseAtTimeZone(fmtString)

		if to == nil {
			to = exp.New(exp.DataType, "this", exp.DTypeUNKNOWN)
		}
		toThis, _ := to.ThisValue().(exp.DType)
		if temporalTypes[toThis] {
			kind := exp.StrToTime
			if toThis == exp.DTypeDATE {
				kind = exp.StrToDate
			}

			var fmtIn string
			if fmtString != nil {
				fmtIn, _ = fmtString.ThisValue().(string)
			}
			this = p.expr(exp.New(kind,
				"this", this,
				"format", literalString(p.formatTimeText(fmtIn)),
				"safe", safe,
			))

			if fmt.Is(exp.AtTimeZone) && this.Is(exp.StrToTime) {
				this.Set("zone", fmt.Get("zone"))
			}
			return this
		}
	} else if to == nil {
		p.raiseError("Expected TYPE after CAST", nil)
	} else if to.Is(exp.Identifier) {
		to = p.dataTypeFromStr(to.Name(), true)
	} else if dt, _ := to.ThisValue().(exp.DType); dt == exp.DTypeCHAR && p.match(tokens.CHARACTER_SET) {
		to = exp.New(exp.DataType, "this", exp.DTypeCHARACTER_SET)
		to.Set("kind", p.parseVarOrString(false))
	}

	return p.buildCast(strict,
		"this", this,
		"to", to,
		"format", fmt,
		"safe", safe,
		"action", p.parseVarFromOptions(p.settings.CastActions, false),
		"default", defaultExpr,
	)
}

// _parse_string_agg
func (p *Parser) parseStringAgg() *exp.Expression {
	var args []*exp.Expression
	if p.match(tokens.DISTINCT) {
		args = []*exp.Expression{
			p.expr(exp.New(exp.Distinct, "expressions", exp.NewList(p.parseDisjunction()))),
		}
		if p.match(tokens.COMMA) {
			args = append(args, p.parseCSV((*Parser).parseDisjunction)...)
		}
	} else {
		args = p.parseCSV((*Parser).parseDisjunction)
	}

	var onOverflow any
	if p.matchTextSeq("ON", "OVERFLOW") {
		// trino: LISTAGG(expression [, separator] [ON OVERFLOW overflow_behavior])
		if p.matchTextSeq("ERROR") {
			onOverflow = exp.NewVar("ERROR")
		} else {
			p.matchTextSeq("TRUNCATE")
			onOverflow = p.expr(exp.New(exp.OverflowTruncateBehavior,
				"this", p.parseString(),
				"with_count", p.matchTextSeq("WITH", "COUNT") || !p.matchTextSeq("WITHOUT", "COUNT"),
			))
		}
	}

	index := p.index
	if !p.match(tokens.R_PAREN) && len(args) > 0 {
		// postgres: STRING_AGG([DISTINCT] expression, separator [ORDER BY expression1 {ASC | DESC} [, ...]])
		// bigquery: STRING_AGG([DISTINCT] expression [, separator] [ORDER BY key [{ASC | DESC}] [, ... ]] [LIMIT n])
		// The order is parsed through `this` as a canonicalization for WITHIN GROUPs
		args[0] = p.parseLimit(p.parseOrder(args[0], false), false, false)
		return p.expr(exp.New(exp.GroupConcat, "this", args[0], "separator", seqGet(args, 1)))
	}

	// Checks if we can parse an order clause: WITHIN GROUP (ORDER BY <order_by_expression_list> [ASC | DESC]).
	// This is done "manually", instead of letting _parse_window parse it into an exp.WithinGroup node, so that
	// the STRING_AGG call is parsed like in MySQL / SQLite and can thus be transpiled more easily to them.
	if !p.matchTextSeq("WITHIN", "GROUP") {
		p.retreat(index)
		argsList := exp.ToList(args)
		return p.validateExpression(exp.FromArgList(exp.GroupConcat, argsList), argsList)
	}

	// The corresponding match_r_paren will be called in parse_function (caller)
	p.matchLParen()

	return p.expr(exp.New(exp.GroupConcat,
		"this", p.parseOrder(seqGet(args, 0), false),
		"separator", seqGet(args, 1),
		"on_overflow", onOverflow,
	))
}

// _parse_convert(strict, safe=None)
func (p *Parser) parseConvertBase(strict bool, safe any) *exp.Expression {
	this := p.parseBitwise()

	var to *exp.Expression
	if p.match(tokens.USING) {
		to = exp.New(exp.DataType, "this", exp.DTypeCHARACTER_SET)
		to.Set("kind", p.parseCharsetName())
	} else if p.match(tokens.COMMA) {
		to = p.parseTypes(false, false, true, false)
	}

	return p.buildCast(strict, "this", this, "to", to, "safe", safe)
}

// _parse_xml_element
func (p *Parser) parseXMLElement() *exp.Expression {
	var evalname any
	var this *exp.Expression
	if p.matchTextSeq("EVALNAME") {
		evalname = true
		this = p.parseBitwise()
	} else {
		p.matchTextSeq("NAME")
		this = p.parseIdVar(true, nil)
	}

	var expressions any = false
	if p.match(tokens.COMMA) {
		expressions = exp.ToList(p.parseCSV((*Parser).parseBitwise))
	}

	return p.expr(exp.New(exp.XMLElement,
		"this", this,
		"expressions", expressions,
		"evalname", evalname,
	))
}

// _parse_xml_table
func (p *Parser) parseXMLTable() *exp.Expression {
	var namespaces any
	var passing any
	var columns any

	if p.matchTextSeq("XMLNAMESPACES", "(") {
		namespaces = exp.ToList(p.parseXMLNamespace())
		p.matchTextSeq(")", ",")
	}

	this := p.parseString()

	if p.matchTextSeq("PASSING") {
		// The BY VALUE keywords are optional and are provided for semantic clarity
		p.matchTextSeq("BY", "VALUE")
		passing = exp.ToList(p.parseCSV((*Parser).parseColumn))
	}

	byRef := p.matchTextSeq("RETURNING", "SEQUENCE", "BY", "REF")

	if p.matchTextSeq("COLUMNS") {
		columns = exp.ToList(p.parseCSV((*Parser).parseFieldDef))
	}

	return p.expr(exp.New(exp.XMLTable,
		"this", this,
		"namespaces", namespaces,
		"passing", passing,
		"columns", columns,
		"by_ref", byRef,
	))
}

// _parse_xml_namespace
func (p *Parser) parseXMLNamespace() []*exp.Expression {
	var namespaces []*exp.Expression

	for {
		var uri *exp.Expression
		if p.match(tokens.DEFAULT) {
			uri = p.parseString()
		} else {
			uri = p.parseAlias(p.parseString())
		}
		namespaces = append(namespaces, p.expr(exp.New(exp.XMLNamespace, "this", uri)))
		if !p.match(tokens.COMMA) {
			break
		}
	}

	return namespaces
}

// _parse_decode
func (p *Parser) parseDecode() *exp.Expression {
	args := p.parseCSV((*Parser).parseDisjunction)

	if len(args) < 3 {
		return p.expr(exp.New(exp.Decode, "this", seqGet(args, 0), "charset", seqGet(args, 1)))
	}

	return p.expr(exp.New(exp.DecodeCase, "expressions", args))
}

// _parse_json_key_value
func (p *Parser) parseJSONKeyValue() *exp.Expression {
	p.matchTextSeq("KEY")
	key := p.parseColumn()
	p.matchSet(p.settings.JsonKeyValueSeparatorTokens)
	p.matchTextSeq("VALUE")
	value := p.parseBitwise()

	if key == nil && value == nil {
		return nil
	}
	return p.expr(exp.New(exp.JSONKeyValue, "this", key, "expression", value))
}

// _parse_format_json
func (p *Parser) parseFormatJSON(this *exp.Expression) *exp.Expression {
	if this == nil || !p.matchTextSeq("FORMAT", "JSON") {
		return this
	}

	return p.expr(exp.New(exp.FormatJson, "this", this))
}

// _parse_on_handling parses the "X ON Y" or "DEFAULT <expr> ON Y" syntax,
// e.g. NULL ON NULL (Oracle, T-SQL, MySQL). Returns a string, an expression,
// or nil.
func (p *Parser) parseOnHandling(on string, values ...string) any {
	for _, value := range values {
		if p.matchTextSeq(value, "ON", on) {
			return value + " ON " + on
		}
	}

	index := p.index
	if p.match(tokens.DEFAULT) {
		defaultValue := p.parseBitwise()
		if p.matchTextSeq("ON", on) {
			return anyOrNil(defaultValue)
		}

		p.retreat(index)
	}

	return nil
}

// _parse_json_object(agg=False)
func (p *Parser) parseJSONObjectBase(agg bool) *exp.Expression {
	star := p.parseStar()
	var expressions []*exp.Expression
	if star != nil {
		expressions = []*exp.Expression{star}
	} else {
		expressions = p.parseCSV(func(pp *Parser) *exp.Expression {
			return pp.parseFormatJSON(pp.parseJSONKeyValue())
		})
	}
	nullHandling := p.parseOnHandling("NULL", "NULL", "ABSENT")

	var uniqueKeys any
	if p.matchTextSeq("WITH", "UNIQUE") {
		uniqueKeys = true
	} else if p.matchTextSeq("WITHOUT", "UNIQUE") {
		uniqueKeys = false
	}

	p.matchTextSeq("KEYS")

	var returnType any = false
	if p.matchTextSeq("RETURNING") {
		returnType = anyOrNil(p.parseFormatJSON(p.parseType(true, false)))
	}
	var encoding any = false
	if p.matchTextSeq("ENCODING") {
		encoding = anyOrNil(p.parseVar(false, nil, false))
	}

	kind := exp.JSONObject
	if agg {
		kind = exp.JSONObjectAgg
	}
	return p.expr(exp.New(kind,
		"expressions", expressions,
		"null_handling", nullHandling,
		"unique_keys", uniqueKeys,
		"return_type", returnType,
		"encoding", encoding,
	))
}

// _parse_json_column_def — note: like Python, this only implements the
// "JSON_value_column" part.
func (p *Parser) parseJSONColumnDef() *exp.Expression {
	var this *exp.Expression
	var ordinality any
	var kind *exp.Expression
	var nested any
	if !p.matchTextSeq("NESTED") {
		this = p.parseIdVar(true, nil)
		ordinality = p.matchPair(tokens.FOR, tokens.ORDINALITY)
		kind = p.parseTypes(false, false, false, false)
	} else {
		nested = true
	}

	formatJSON := p.matchTextSeq("FORMAT", "JSON")
	var path any = false
	if p.matchTextSeq("PATH") {
		path = anyOrNil(p.parseString())
	}
	var nestedSchema any
	if truthy(nested) {
		nestedSchema = anyOrNil(p.parseJSONSchema())
	}

	return p.expr(exp.New(exp.JSONColumnDef,
		"this", this,
		"kind", kind,
		"path", path,
		"nested_schema", nestedSchema,
		"ordinality", ordinality,
		"format_json", formatJSON,
	))
}

// _parse_json_schema
func (p *Parser) parseJSONSchema() *exp.Expression {
	p.matchTextSeq("COLUMNS")
	return p.expr(exp.New(exp.JSONSchema,
		"expressions", p.parseWrappedCSV((*Parser).parseJSONColumnDef, tokens.COMMA, true),
	))
}

// _parse_json_table
func (p *Parser) parseJSONTable() *exp.Expression {
	this := p.parseFormatJSON(p.parseBitwise())
	var path any = false
	if p.match(tokens.COMMA) {
		path = anyOrNil(p.parseString())
	}
	errorHandling := p.parseOnHandling("ERROR", "ERROR", "NULL")
	emptyHandling := p.parseOnHandling("EMPTY", "ERROR", "NULL")
	schema := p.parseJSONSchema()

	return exp.New(exp.JSONTable,
		"this", this,
		"schema", schema,
		"path", path,
		"error_handling", errorHandling,
		"empty_handling", emptyHandling,
	)
}

// _parse_match_against
func (p *Parser) parseMatchAgainst() *exp.Expression {
	var expressions []*exp.Expression
	if p.matchTextSeq("TABLE") {
		// parse SingleStore MATCH(TABLE ...) syntax
		// https://docs.singlestore.com/cloud/reference/sql-reference/full-text-search-functions/match/
		table := p.parseTable(false, false, nil, false, false, false, false)
		if table != nil {
			expressions = []*exp.Expression{table}
		}
	} else {
		expressions = p.parseCSV((*Parser).parseColumn)
	}

	p.matchTextSeq(")", "AGAINST", "(")

	this := p.parseString()

	var modifier any
	if p.matchTextSeq("IN", "NATURAL", "LANGUAGE", "MODE") {
		text := "IN NATURAL LANGUAGE MODE"
		if p.matchTextSeq("WITH", "QUERY", "EXPANSION") {
			text = text + " WITH QUERY EXPANSION"
		}
		modifier = text
	} else if p.matchTextSeq("IN", "BOOLEAN", "MODE") {
		modifier = "IN BOOLEAN MODE"
	} else if p.matchTextSeq("WITH", "QUERY", "EXPANSION") {
		modifier = "WITH QUERY EXPANSION"
	}

	return p.expr(exp.New(exp.MatchAgainst,
		"this", this,
		"expressions", expressions,
		"modifier", modifier,
	))
}

// _parse_open_json
// https://learn.microsoft.com/en-us/sql/t-sql/functions/openjson-transact-sql?view=sql-server-ver16
func (p *Parser) parseOpenJSON() *exp.Expression {
	this := p.parseBitwise()
	var path any = false
	if p.match(tokens.COMMA) {
		path = anyOrNil(p.parseString())
	}

	parseOpenJSONColumnDef := func(pp *Parser) *exp.Expression {
		this := pp.parseField(true, nil, false)
		kind := pp.parseTypes(false, false, true, false)
		path := pp.parseString()
		asJSON := pp.matchPair(tokens.ALIAS, tokens.JSON)

		return pp.expr(exp.New(exp.OpenJSONColumnDef,
			"this", this, "kind", kind, "path", path, "as_json", asJSON))
	}

	var expressions any
	if p.matchPair(tokens.R_PAREN, tokens.WITH) {
		p.matchLParen()
		expressions = exp.ToList(p.parseCSV(parseOpenJSONColumnDef))
	}

	return p.expr(exp.New(exp.OpenJSON, "this", this, "path", path, "expressions", expressions))
}

// _parse_position(haystack_first=False)
func (p *Parser) parsePositionBase(haystackFirst bool) *exp.Expression {
	args := p.parseCSV((*Parser).parseBitwise)

	if p.match(tokens.IN) {
		return p.expr(exp.New(exp.StrPosition, "this", p.parseBitwise(), "substr", seqGet(args, 0)))
	}

	var haystack, needle *exp.Expression
	if haystackFirst {
		haystack = seqGet(args, 0)
		needle = seqGet(args, 1)
	} else {
		haystack = seqGet(args, 1)
		needle = seqGet(args, 0)
	}

	return p.expr(exp.New(exp.StrPosition,
		"this", haystack,
		"substr", needle,
		"position", seqGet(args, 2),
	))
}

// _parse_substring — Postgres supports the form: substring(string [from int] [for int])
// (despite being undocumented, the reverse order also works)
// https://www.postgresql.org/docs/9.1/functions-string.html @ Table 9-6
func (p *Parser) parseSubstringBase() *exp.Expression {
	args := p.parseCSV((*Parser).parseBitwise)

	var start, length *exp.Expression

	for p.curr.Valid() {
		if p.match(tokens.FROM) {
			start = p.parseBitwise()
		} else if p.match(tokens.FOR) {
			if start == nil {
				start = literalNumber("1")
			}
			length = p.parseBitwise()
		} else {
			break
		}
	}

	if start != nil {
		args = append(args, start)
	}
	if length != nil {
		args = append(args, length)
	}

	argsList := exp.ToList(args)
	return p.validateExpression(exp.FromArgList(exp.Substring, argsList), argsList)
}

// _parse_trim
// https://www.w3resource.com/sql/character-functions/trim.php
// https://docs.oracle.com/javadb/10.8.3.0/ref/rreftrimfunc.html
func (p *Parser) parseTrim() *exp.Expression {
	var position any
	var collation *exp.Expression
	var expression *exp.Expression

	if p.matchTexts(p.settings.TrimTypes) {
		position = strings.ToUpper(p.prev.Text)
	}

	this := p.parseBitwise()
	if p.matchSet(map[tokens.TokenType]bool{tokens.FROM: true, tokens.COMMA: true}) {
		invertOrder := p.prev.Type == tokens.FROM || p.settings.TrimPatternFirst
		expression = p.parseBitwise()

		if invertOrder {
			this, expression = expression, this
		}
	}

	if p.match(tokens.COLLATE) {
		collation = p.parseBitwise()
	}

	return p.expr(exp.New(exp.Trim,
		"this", this,
		"position", position,
		"expression", expression,
		"collation", collation,
	))
}

// _parse_respect_or_ignore_nulls
func (p *Parser) parseRespectOrIgnoreNulls(this *exp.Expression) *exp.Expression {
	if p.curr.Type == tokens.VAR {
		if p.matchTextSeq("IGNORE", "NULLS") {
			return p.expr(exp.New(exp.IgnoreNulls, "this", this))
		}
		if p.matchTextSeq("RESPECT", "NULLS") {
			return p.expr(exp.New(exp.RespectNulls, "this", this))
		}
	}
	return this
}

// _parse_having_max
func (p *Parser) parseHavingMax(this *exp.Expression) *exp.Expression {
	if p.match(tokens.HAVING) {
		p.matchTexts(map[string]bool{"MAX": true, "MIN": true})
		max := strings.ToUpper(p.prev.Text) != "MIN"
		return p.expr(exp.New(exp.HavingMax,
			"this", this,
			"expression", p.parseColumn(),
			"max", max,
		))
	}

	return this
}

// _parse_window(this, alias=False)
func (p *Parser) parseWindowBase(this *exp.Expression, alias bool) *exp.Expression {
	fn := this
	var comments []string
	if fn != nil {
		comments = fn.Comments()
	}

	// T-SQL allows the OVER (...) syntax after WITHIN GROUP.
	// https://learn.microsoft.com/en-us/sql/t-sql/functions/percentile-disc-transact-sql?view=sql-server-ver16
	if p.matchTextSeq("WITHIN", "GROUP") {
		order := p.parseWrapped(func(pp *Parser) *exp.Expression { return pp.parseOrder(nil, false) }, false)
		this = p.expr(exp.New(exp.WithinGroup, "this", this, "expression", order))
	}

	if p.matchPair(tokens.FILTER, tokens.L_PAREN) {
		p.match(tokens.WHERE)
		this = p.expr(exp.New(exp.Filter, "this", this, "expression", p.parseWhere(true)))
		p.matchRParen()
	}

	// SQL spec defines an optional [ { IGNORE | RESPECT } NULLS ] OVER
	// Some dialects choose to implement and some do not.
	// https://dev.mysql.com/doc/refman/8.0/en/window-function-descriptions.html

	// There is some code above in _parse_lambda that handles
	//   SELECT FIRST_VALUE(TABLE.COLUMN IGNORE|RESPECT NULLS) OVER ...

	// The below changes handle
	//   SELECT FIRST_VALUE(TABLE.COLUMN) IGNORE|RESPECT NULLS OVER ...

	// Oracle allows both formats
	//   (https://docs.oracle.com/en/database/oracle/oracle-database/19/sqlrf/img_text/first_value.html)
	//   and Snowflake chose to do the same for familiarity
	//   https://docs.snowflake.com/en/sql-reference/functions/first_value.html#usage-notes
	if this.Is(exp.AggFunc) {
		ignoreRespect := this.Find(exp.IgnoreNulls, exp.RespectNulls)

		if ignoreRespect != nil && ignoreRespect != this {
			ignoreRespect.Replace(ignoreRespect.This())
			this = p.expr(exp.New(ignoreRespect.Kind(), "this", this))
		}
	}

	this = p.parseRespectOrIgnoreNulls(this)

	// bigquery select from window x AS (partition by ...)
	var over any
	if alias {
		p.match(tokens.ALIAS)
	} else if !p.matchSet(p.settings.WindowBeforeParenTokens) {
		return this
	} else {
		over = strings.ToUpper(p.prev.Text)
	}

	if len(comments) > 0 && fn != nil {
		fn.PopComments()
	}

	if !p.match(tokens.L_PAREN) {
		return p.expression(
			exp.New(exp.Window, "this", this, "alias", p.parseIdVar(false, nil), "over", over),
			nil,
			comments,
		)
	}

	windowAlias := p.parseIdVar(false, p.settings.WindowAliasTokens)

	var first any
	if p.match(tokens.FIRST) {
		first = true
	}
	if p.matchTextSeq("LAST") {
		first = false
	}

	partition, order := p.parsePartitionAndOrder()
	kind := ""
	if p.matchSet(map[tokens.TokenType]bool{tokens.ROWS: true, tokens.RANGE: true}) || p.matchTextSeq("GROUPS") {
		kind = p.prev.Text
	}

	var spec *exp.Expression
	if kind != "" {
		p.match(tokens.BETWEEN)
		start := p.parseWindowSpec()

		var end windowSpecBound
		if p.match(tokens.AND) {
			end = p.parseWindowSpec()
		}
		var exclude *exp.Expression
		if p.matchTextSeq("EXCLUDE") {
			exclude = p.parseVarFromOptions(p.settings.WindowExcludeOptions, true)
		}

		spec = p.expr(exp.New(exp.WindowSpec,
			"kind", kind,
			"start", start.value,
			"start_side", start.side,
			"end", end.value,
			"end_side", end.side,
			"exclude", exclude,
		))
	}

	p.matchRParen()

	window := p.expression(
		exp.New(exp.Window,
			"this", this,
			"partition_by", partition,
			"order", order,
			"spec", spec,
			"alias", windowAlias,
			"over", over,
			"first", first,
		),
		nil,
		comments,
	)

	// This covers Oracle's FIRST/LAST syntax: aggregate KEEP (...) OVER (...)
	if p.matchSetNA(p.settings.WindowBeforeParenTokens) {
		return p.parseWindow(window, alias)
	}

	return window
}

// _parse_partition_and_order
func (p *Parser) parsePartitionAndOrderBase() ([]*exp.Expression, *exp.Expression) {
	return p.parsePartitionBy(), p.parseOrder(nil, false)
}

// windowSpecBound holds the {"value": ..., "side": ...} dict returned by
// _parse_window_spec.
type windowSpecBound struct {
	value any
	side  any
}

// _parse_window_spec
func (p *Parser) parseWindowSpec() windowSpecBound {
	p.match(tokens.BETWEEN)

	var value any
	if p.matchTextSeq("UNBOUNDED") {
		value = "UNBOUNDED"
	} else if p.matchTextSeq("CURRENT", "ROW") {
		value = "CURRENT ROW"
	} else {
		value = anyOrNil(p.parseBitwise())
	}
	var side any
	if p.matchTexts(p.settings.WindowSides) {
		side = p.prev.Text
	}
	return windowSpecBound{value: value, side: side}
}

// _replace_lambda
func (p *Parser) replaceLambda(node *exp.Expression, expressions []*exp.Expression) *exp.Expression {
	if node == nil {
		return node
	}

	lambdaTypes := make(map[string]any, len(expressions))
	for _, e := range expressions {
		var typ any = false
		if to := e.Get("to"); truthy(to) {
			typ = to
		}
		lambdaTypes[e.Name()] = typ
	}

	for _, column := range node.FindAll(exp.Column) {
		parts := columnParts(column)
		if len(parts) == 0 {
			continue
		}
		typ, ok := lambdaTypes[parts[0].Name()]
		if !ok {
			continue
		}

		var dotOrID *exp.Expression
		if column.Text("table") != "" {
			dotOrID = columnToDot(column)
		} else {
			dotOrID = column.This()
		}

		if truthy(typ) {
			dotOrID = p.expr(exp.New(exp.Cast, "this", dotOrID, "to", typ))
		}

		parent := column.Parent()
		replaced := false
		for parent.Is(exp.Dot) {
			if !parent.Parent().Is(exp.Dot) {
				parent.Replace(dotOrID)
				replaced = true
				break
			}
			parent = parent.Parent()
		}
		if !replaced {
			if column == node {
				node = dotOrID
			} else {
				column.Replace(dotOrID)
			}
		}
	}
	return node
}

// _parse_normalize
func (p *Parser) parseNormalize() *exp.Expression {
	this := p.parseBitwise()
	var form any = false
	if p.match(tokens.COMMA) {
		form = anyOrNil(p.parseVar(false, nil, false))
	}
	return p.expr(exp.New(exp.Normalize, "this", this, "form", form))
}

// _parse_ceil_floor
func (p *Parser) parseCeilFloor(kind exp.Kind) *exp.Expression {
	args := p.parseCSV(func(pp *Parser) *exp.Expression { return pp.parseLambda(false) })

	this := seqGet(args, 0)
	decimals := seqGet(args, 1)

	var to *exp.Expression
	if p.matchTextSeq("TO") {
		to = p.parseVar(false, nil, false)
	}

	return exp.New(kind, "this", this, "decimals", decimals, "to", to)
}

// _parse_overlay
func (p *Parser) parseOverlay() *exp.Expression {
	parseOverlayArg := func(text string) *exp.Expression {
		if p.match(tokens.COMMA) || p.matchTextSeq(text) {
			return p.parseBitwise()
		}
		return nil
	}

	return p.expr(exp.New(exp.Overlay,
		"this", p.parseBitwise(),
		"expression", parseOverlayArg("PLACING"),
		"from_", parseOverlayArg("FROM"),
		"for_", parseOverlayArg("FOR"),
	))
}

// _parse_max_min_by
func (p *Parser) parseMaxMinBy(kind exp.Kind) *exp.Expression {
	var args []*exp.Expression

	if p.match(tokens.DISTINCT) {
		args = append(args, p.expr(exp.New(exp.Distinct, "expressions", exp.NewList(p.parseLambda(false)))))
		p.match(tokens.COMMA)
	}

	args = append(args, p.parseFunctionArgs(false)...)

	return p.expr(exp.New(kind,
		"this", seqGet(args, 0),
		"expression", seqGet(args, 1),
		"count", seqGet(args, 2),
	))
}

// build_cast — pairs are the **kwargs in call-site order.
func (p *Parser) buildCastBase(strict bool, pairs ...any) *exp.Expression {
	kind := exp.Cast
	if !strict {
		kind = exp.TryCast
	}

	if kind == exp.TryCast {
		// TRY_CAST_REQUIRES_STRING is bool|None in Python; the generated flag
		// encodes it as a *string ("true"/"false"/nil).
		var requiresString any
		if v := p.flags.TryCastRequiresString; v != nil {
			requiresString = *v == "true"
		}
		pairs = append(pairs, "requires_string", requiresString)
	}

	return p.expr(exp.New(kind, pairs...))
}

// _parse_group_concat
func (p *Parser) parseGroupConcatBase() *exp.Expression {
	var args []*exp.Expression

	concatExprs := func(node *exp.Expression, exprs []*exp.Expression) *exp.Expression {
		if node.Is(exp.Distinct) && len(node.Expressions()) > 1 {
			concatExprs := []*exp.Expression{
				p.expr(exp.New(exp.Concat,
					"expressions", node.GetList("expressions"),
					"safe", true,
					"coalesce", p.flags.ConcatCoalesce,
				)),
			}
			node.Set("expressions", concatExprs)
			return node
		}
		if len(exprs) == 1 {
			return exprs[0]
		}
		// Note: Python references the outer `args` here (not `exprs`).
		return p.expr(exp.New(exp.Concat,
			"expressions", args,
			"safe", true,
			"coalesce", p.flags.ConcatCoalesce,
		))
	}

	args = p.parseCSV(func(pp *Parser) *exp.Expression { return pp.parseLambda(false) })

	var this *exp.Expression
	if len(args) > 0 {
		var order *exp.Expression
		if last := args[len(args)-1]; last.Is(exp.Order) {
			order = last
		}

		if order != nil {
			// Order By is the last (or only) expression in the list and has consumed the 'expr' before it,
			// remove 'expr' from exp.Order and add it back to args
			args[len(args)-1] = order.This()
			order.Set("this", concatExprs(order.This(), args))
		}

		if order != nil {
			this = order
		} else {
			this = concatExprs(args[0], args)
		}
	}

	var separator *exp.Expression
	if p.match(tokens.SEPARATOR) {
		separator = p.parseField(false, nil, false)
	}

	return p.expr(exp.New(exp.GroupConcat, "this", this, "separator", separator))
}

// _parse_initcap
func (p *Parser) parseInitcap() *exp.Expression {
	expr := exp.FromArgList(exp.Initcap, exp.ToList(p.parseFunctionArgs(false)))

	// attach dialect's default delimiters
	if expr.Get("expression") == nil {
		expr.Set("expression", literalString(p.flags.InitcapDefaultDelimiterChars))
	}

	return expr
}

// ---- cross-family helpers missing from stubs.go ----
//
// The following methods belong to other families in parser.py but have no
// frozen stub; they are ported here so this family compiles standalone. If
// another family also ports them, deduplicate at merge time.

// _parse_partition_by (DDL/properties family; called by
// _parse_partition_and_order)
func (p *Parser) parsePartitionBy() []*exp.Expression {
	if p.match(tokens.PARTITION_BY) {
		return p.parseCSV((*Parser).parseDisjunction)
	}
	return nil
}
