// Shared dialect helper library: a port of the module-level parse-side
// builders of Python sqlglot/dialects/dialect.py (the FUNCTIONS-table
// builders defined outside the Dialect class). Python builder factories
// (e.g. build_date_delta(exp_class, ...)) become factories returning
// func(p *Parser, args []any) *exp.Expression, matching Overrides.Functions;
// plain builders take (p, args) directly.
//
// build_* helpers that originate in parser.py (build_like, build_mod,
// build_coalesce, build_locate_strposition, ...) already live in
// functions.go and are not duplicated here.
//
// Nothing here is registered; per-dialect files wire these into their
// Functions maps / overrides.

package parser

import (
	"strconv"
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/dialect"
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/timefmt"
)

// ---- local helpers ----

// dlhIsInt mirrors helper.is_int (int(value) succeeding).
func dlhIsInt(s string) bool {
	_, err := strconv.Atoi(strings.TrimSpace(s))
	return err == nil
}

// dlhTextTypes mirrors exp.DataType.TEXT_TYPES.
var dlhTextTypes = map[exp.DType]bool{
	exp.DTypeCHAR:     true,
	exp.DTypeNCHAR:    true,
	exp.DTypeNVARCHAR: true,
	exp.DTypeTEXT:     true,
	exp.DTypeVARCHAR:  true,
	exp.DTypeNAME:     true,
}

// dlhNumericTypes mirrors exp.DataType.NUMERIC_TYPES.
var dlhNumericTypes = map[exp.DType]bool{
	exp.DTypeBIGDECIMAL: true, exp.DTypeBIGINT: true, exp.DTypeBIT: true,
	exp.DTypeDECFLOAT: true, exp.DTypeDECIMAL: true, exp.DTypeDECIMAL128: true,
	exp.DTypeDECIMAL256: true, exp.DTypeDECIMAL32: true, exp.DTypeDECIMAL64: true,
	exp.DTypeDOUBLE: true, exp.DTypeFLOAT: true, exp.DTypeINT: true,
	exp.DTypeINT128: true, exp.DTypeINT256: true, exp.DTypeMEDIUMINT: true,
	exp.DTypeMONEY: true, exp.DTypeSMALLINT: true, exp.DTypeSMALLMONEY: true,
	exp.DTypeTINYINT: true, exp.DTypeUBIGINT: true, exp.DTypeUDECIMAL: true,
	exp.DTypeUDOUBLE: true, exp.DTypeUINT: true, exp.DTypeUINT128: true,
	exp.DTypeUINT256: true, exp.DTypeUMEDIUMINT: true, exp.DTypeUSMALLINT: true,
	exp.DTypeUTINYINT: true,
}

// dlhExprType returns the DType of an expression as far as it can be known
// without the optimizer: an already-annotated type, a cast's target type, or
// the type annotate_types would infer for a bare literal. Full inference
// requires optimizer.annotate_types (not ported); literal-only behavior.
func dlhExprType(e *exp.Expression) exp.DType {
	if e == nil {
		return ""
	}
	if t := e.Type(); t != nil {
		if dt, ok := t.Get("this").(exp.DType); ok {
			return dt
		}
	}
	if e.IsExactly(exp.Literal) {
		if e.GetBool("is_string") {
			return exp.DTypeVARCHAR
		}
		if _, err := strconv.ParseInt(e.Name(), 10, 64); err == nil {
			return exp.DTypeINT
		}
		return exp.DTypeDOUBLE
	}
	// annotate_types' fixed-type functions (the subset needed by TRUNC-style
	// builders; full inference is not ported).
	switch {
	case e.Is(exp.CurrentTimestamp):
		return exp.DTypeTIMESTAMP
	case e.Is(exp.CurrentTimestampLTZ):
		return exp.DTypeTIMESTAMPLTZ
	case e.Is(exp.CurrentDate):
		return exp.DTypeDATE
	case e.Is(exp.CurrentTime):
		return exp.DTypeTIME
	case e.Is(exp.CurrentDatetime):
		return exp.DTypeDATETIME
	}
	return ""
}

// dlhUnitToStr mirrors sqlglot.dialects.dialect.unit_to_str ("" deflt mirrors
// a falsy default).
func dlhUnitToStr(e *exp.Expression, deflt string) *exp.Expression {
	unit := e.GetExpr("unit")
	if unit == nil {
		if deflt != "" {
			return literalString(deflt)
		}
		return nil
	}

	if unit.Is(exp.Placeholder) || !unit.IsExactly(exp.Var, exp.Literal) {
		return unit
	}

	return literalString(unit.Name())
}

// dlhFormatTime mirrors the Dialect.format_time classmethod for a target
// dialect's flags. expression is a string (a quoted time format), an
// *exp.Expression, or nil; the result is an *exp.Expression or nil. An empty
// formatted result becomes the string "None", like Python's
// Literal.string(format_time(...)) when format_time returns None.
func dlhFormatTime(flags *dialect.Flags, expression any) any {
	formatted := func(s string) *exp.Expression {
		out := timefmt.FormatTime(s, flags.TimeMapping)
		if out == "" {
			out = "None"
		}
		return literalString(out)
	}

	switch v := expression.(type) {
	case string:
		// the time formats are quoted
		return formatted(v[1 : len(v)-1])
	case *exp.Expression:
		if v != nil && v.IsString() {
			return formatted(v.GetString("this"))
		}
		return anyOrNil(v)
	}

	return nil
}

// dlhDateUnits mirrors helper.DATE_UNITS.
var dlhDateUnits = map[string]bool{
	"day": true, "week": true, "month": true, "quarter": true, "year": true,
	"year_month": true,
}

// dlhIsDateUnit mirrors helper.is_date_unit.
func dlhIsDateUnit(expression *exp.Expression) bool {
	return expression != nil && dlhDateUnits[strings.ToLower(expression.Name())]
}

// dlhMapDatePart mirrors dialect.map_date_part (flags supplies the target
// dialect's DATE_PART_MAPPING; Python's default dialect is the base dialect,
// i.e. dialect.FlagsFor("")).
func dlhMapDatePart(part *exp.Expression, flags *dialect.Flags) *exp.Expression {
	mapped := ""
	if part != nil && !(part.Is(exp.Column) && len(columnParts(part)) != 1) {
		mapped = flags.DatePartMapping[strings.ToUpper(part.Name())]
	}
	if mapped != "" {
		if part.IsString() {
			return literalString(mapped)
		}
		return exp.NewVar(mapped)
	}

	return part
}

// ---- ported module-level builders, in dialect.py source order ----

// build_formatted_time: helper used for time expressions. dialectOverride ""
// mirrors Python None (use the parser's dialect); deflt is nil, true (the
// dialect's TIME_FORMAT) or a string format.
func buildFormattedTime(kind exp.Kind, dialectOverride string, deflt any) func(p *Parser, args []any) *exp.Expression {
	return func(p *Parser, args []any) *exp.Expression {
		flags := p.flags
		if dialectOverride != "" {
			flags = dialect.FlagsFor(dialectOverride)
		}

		var fmtValue any = asExpr(seqGetA(args, 1))
		if asExpr(fmtValue) == nil {
			if deflt == true {
				fmtValue = flags.TimeFormat
			} else if s, ok := deflt.(string); ok {
				fmtValue = s
			} else {
				fmtValue = nil
			}
		}

		return exp.New(kind, "this", seqGetA(args, 0), "format", dlhFormatTime(flags, fmtValue))
	}
}

// build_date_delta (Python defaults: unitMapping=nil, defaultUnit="DAY",
// supportsTimezone=false; "" defaultUnit mirrors None)
func buildDateDelta(kind exp.Kind, unitMapping map[string]string, defaultUnit string, supportsTimezone bool) func(p *Parser, args []any) *exp.Expression {
	return func(p *Parser, args []any) *exp.Expression {
		unitBased := len(args) >= 3
		hasTimezone := len(args) == 4
		var this any
		if unitBased {
			this = args[2]
		} else {
			this = seqGetA(args, 0)
		}
		var unit *exp.Expression
		if unitBased || defaultUnit != "" {
			if unitBased {
				unit = asExpr(args[0])
			} else {
				unit = literalString(defaultUnit)
			}
			if unitMapping != nil {
				name := unit.Name()
				mapped, ok := unitMapping[strings.ToLower(name)]
				if !ok {
					mapped = name
				}
				unit = exp.NewVar(mapped)
			}
		}
		expression := exp.New(kind, "this", this, "expression", seqGetA(args, 1), "unit", unit)
		if supportsTimezone && hasTimezone {
			expression.Set("zone", args[len(args)-1])
		}
		return expression
	}
}

// build_date_delta_with_interval ("" defaultUnit mirrors None)
func buildDateDeltaWithInterval(kind exp.Kind, defaultUnit string) func(p *Parser, args []any) *exp.Expression {
	return func(p *Parser, args []any) *exp.Expression {
		if len(args) < 2 {
			return nil
		}

		interval := asExpr(args[1])

		if !interval.Is(exp.Interval) {
			if defaultUnit == "" {
				raiseParseError(newParseError("INTERVAL expression expected but got '%s'", pyExprStr(interval)))
			}
			return exp.New(kind,
				"this", args[0],
				"expression", interval,
				"unit", literalString(defaultUnit),
			)
		}

		return exp.New(kind, "this", args[0], "expression", interval.This(), "unit", dlhUnitToStr(interval, "DAY"))
	}
}

// date_trunc_to_time
func dateTruncToTime(p *Parser, args []any) *exp.Expression {
	unit := asExpr(seqGetA(args, 0))
	this := asExpr(seqGetA(args, 1))

	if this.Is(exp.Cast) && dlhExprType(this) == exp.DTypeDATE {
		return exp.New(exp.DateTrunc, "unit", unit, "this", this)
	}
	return exp.New(exp.TimestampTrunc, "this", this, "unit", unit)
}

// binary_from_function
func binaryFromFunction(kind exp.Kind) func(p *Parser, args []any) *exp.Expression {
	return func(p *Parser, args []any) *exp.Expression {
		return exp.New(kind, "this", seqGetA(args, 0), "expression", seqGetA(args, 1))
	}
}

// build_timestamp_trunc: used to represent DATE_TRUNC in Doris, Postgres and
// Starrocks dialects.
func buildTimestampTrunc(p *Parser, args []any) *exp.Expression {
	return exp.New(exp.TimestampTrunc, "this", seqGetA(args, 1), "unit", seqGetA(args, 0))
}

// build_trunc: builder for dialects with overloaded TRUNC (Oracle, Snowflake,
// etc). Python defaults: dateTruncUnabbreviate=true, defaultDateTruncUnit=""
// (None), dateTruncRequiresPart=true, fractionsSupported=false.
// Python uses optimizer.annotate_types to distinguish date vs numeric
// truncation (not ported); literal/cast-only behavior via dlhExprType.
func buildTrunc(p *Parser, args []any, dateTruncUnabbreviate bool, defaultDateTruncUnit string, dateTruncRequiresPart, fractionsSupported bool) *exp.Expression {
	this := asExpr(seqGetA(args, 0))
	second := asExpr(seqGetA(args, 1))

	thisType := dlhExprType(this)
	secondType := dlhExprType(second)

	// Date truncation
	if (this != nil && temporalTypes[thisType] && (second != nil || defaultDateTruncUnit != "")) ||
		(second != nil && dlhTextTypes[secondType]) {
		var unit any = second
		if second == nil {
			unit = literalString(defaultDateTruncUnit)
		}
		return exp.New(exp.DateTrunc, "this", this, "unit", unit, "unabbreviate", dateTruncUnabbreviate)
	}

	// Numeric truncation
	if (this != nil && dlhNumericTypes[thisType]) ||
		(second != nil && dlhNumericTypes[secondType]) ||
		(!dateTruncRequiresPart && second == nil) {
		return exp.New(exp.Trunc, "this", this, "decimals", second, "fractions_supported", fractionsSupported)
	}

	return exp.New(exp.Anonymous, "this", "TRUNC", "expressions", args)
}

// isnull_to_is_null
func isnullToIsNull(p *Parser, args []any) *exp.Expression {
	return exp.New(exp.Paren, "this", exp.New(exp.Is, "this", seqGetA(args, 0), "expression", exp.NewNull()))
}

// build_json_extract_path (Python defaults: zeroBasedIndexing=true,
// arrowReqJsonType=false, jsonType=nil; jsonType is nil or a string)
func buildJSONExtractPath(kind exp.Kind, zeroBasedIndexing, arrowReqJsonType bool, jsonType any) func(p *Parser, args []any) *exp.Expression {
	return func(p *Parser, args []any) *exp.Expression {
		segments := []any{exp.New(exp.JSONPathRoot)}
		for _, arg := range sliceFrom(args, 1) {
			lit := asExpr(arg)
			if !lit.IsExactly(exp.Literal) {
				// We use the fallback parser because we can't really transpile non-literals safely
				return exp.FromArgList(kind, args)
			}

			text := lit.Name()
			if dlhIsInt(text) && (!arrowReqJsonType || !lit.IsString()) {
				index, _ := strconv.Atoi(strings.TrimSpace(text))
				if !zeroBasedIndexing {
					index--
				}
				segments = append(segments, exp.New(exp.JSONPathSubscript, "this", index))
			} else {
				segments = append(segments, exp.New(exp.JSONPathKey, "this", text))
			}
		}

		// This is done to avoid failing in the expression validator due to
		// the arg count (Python: `del args[2:]`).
		if len(args) > 2 {
			p.builderArgsOverride = args[:2]
		}
		pairs := []any{
			"this", seqGetA(args, 0),
			"expression", exp.New(exp.JSONPath, "expressions", segments),
		}

		isJSONB := kind.Isa(exp.JSONBExtract) || kind.Isa(exp.JSONBExtractScalar)
		if !isJSONB {
			pairs = append(pairs, "only_json_types", arrowReqJsonType)
		}

		if jsonType != nil {
			pairs = append(pairs, "json_type", jsonType)
		}

		return exp.New(kind, pairs...)
	}
}

// build_default_decimal_type (nil precision/scale mirror Python None)
func buildDefaultDecimalType(precision, scale *int) func(dtype *exp.Expression) *exp.Expression {
	return func(dtype *exp.Expression) *exp.Expression {
		if len(dtype.GetList("expressions")) > 0 || precision == nil {
			return dtype
		}

		// exp.DataType.from_str(f"DECIMAL({precision}[, {scale}])")
		exprs := []any{exp.New(exp.DataTypeParam, "this", literalNumber(strconv.Itoa(*precision)))}
		if scale != nil {
			exprs = append(exprs, exp.New(exp.DataTypeParam, "this", literalNumber(strconv.Itoa(*scale))))
		}
		return exp.New(exp.DataType, "this", exp.DTypeDECIMAL, "expressions", exprs, "nested", false)
	}
}

// build_timestamp_from_parts
func buildTimestampFromParts(p *Parser, args []any) *exp.Expression {
	if len(args) == 2 {
		// Other dialects don't have the TIMESTAMP_FROM_PARTS(date, time) concept,
		// so we parse this into Anonymous for now instead of introducing complexity
		return exp.New(exp.Anonymous, "this", "TIMESTAMP_FROM_PARTS", "expressions", args)
	}

	return exp.FromArgList(exp.TimestampFromParts, args)
}

// build_like (dialect.py version, parameterized by expression class; named
// with a Dlh suffix because functions.go already has buildLike for the
// parser.py builder of the same name)
func buildLikeDlh(kind exp.Kind, notLike bool) func(p *Parser, args []any) *exp.Expression {
	return func(p *Parser, args []any) *exp.Expression {
		likeExpr := exp.New(kind, "this", seqGetA(args, 0), "expression", seqGetA(args, 1))

		if escape := asExpr(seqGetA(args, 2)); escape != nil {
			likeExpr = exp.New(exp.Escape, "this", likeExpr, "expression", escape)
		}

		if notLike {
			likeExpr = exp.New(exp.Not, "this", likeExpr)
		}

		return likeExpr
	}
}

// build_regexp_extract
func buildRegexpExtract(kind exp.Kind) func(p *Parser, args []any) *exp.Expression {
	return func(p *Parser, args []any) *exp.Expression {
		// The "position" argument specifies the index of the string character to start matching from.
		// `null_if_pos_overflow` reflects the dialect's behavior when position is greater than the string
		// length. If true, returns NULL. If false, returns an empty string. `null_if_pos_overflow` is
		// only needed for exp.RegexpExtract - exp.RegexpExtractAll always returns an empty array if
		// position overflows.
		var group any = asExpr(seqGetA(args, 2))
		if asExpr(group) == nil {
			group = literalNumber(strconv.Itoa(p.flags.RegexpExtractDefaultGroup))
		}
		pairs := []any{
			"this", seqGetA(args, 0),
			"expression", seqGetA(args, 1),
			"group", group,
			"parameters", seqGetA(args, 3),
		}
		if kind == exp.RegexpExtract {
			pairs = append(pairs, "null_if_pos_overflow", p.flags.RegexpExtractPositionOverflowReturnsNull)
		}
		return exp.New(kind, pairs...)
	}
}

// build_timetostr_or_tochar
func buildTimetostrOrTochar(p *Parser, args []any) *exp.Expression {
	if len(args) == 2 {
		this := asExpr(args[0])
		// Python annotates `this` with optimizer.annotate_types (not
		// ported); literal/cast-only behavior via dlhExprType.
		if temporalTypes[dlhExprType(this)] {
			return buildFormattedTime(exp.TimeToStr, "", true)(p, args)
		}
	}

	return exp.FromArgList(exp.ToChar, args)
}

// build_replace_with_optional_replacement
func buildReplaceWithOptionalReplacement(p *Parser, args []any) *exp.Expression {
	var replacement any = asExpr(seqGetA(args, 2))
	if asExpr(replacement) == nil {
		replacement = literalString("")
	}
	return exp.New(exp.Replace,
		"this", seqGetA(args, 0),
		"expression", seqGetA(args, 1),
		"replacement", replacement,
	)
}
