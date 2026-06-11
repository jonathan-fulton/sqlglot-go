// Shared dialect helper library: a port of the module-level generation
// helpers of Python sqlglot/dialects/dialect.py (everything outside the
// Dialect class). Python helpers with signature (self: Generator, expression)
// become funcs taking (*Generator, *exp.Expression); helpers that *return* a
// generator lambda (e.g. rename_func) become factories returning handler.
//
// Nothing here is registered; per-dialect files wire these into their
// handler maps / overrides.

package generator

import (
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/jonathan-fulton/sqlglot-go/dialect"
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/timefmt"
)

// ---- local helpers (dlh = dialect helpers) ----

// dlhAnyOrNil converts a typed-nil expression to an untyped nil any.
func dlhAnyOrNil(e *exp.Expression) any {
	if e == nil {
		return nil
	}
	return e
}

// dlhStr mirrors exp.Literal.string.
func dlhStr(s string) *exp.Expression {
	return exp.New(exp.Literal, "this", s, "is_string", true)
}

// dlhNum mirrors exp.Literal.number.
func dlhNum(s string) *exp.Expression {
	return exp.New(exp.Literal, "this", s, "is_string", false)
}

// dlhDataType mirrors DataType.build for a bare DataType.Type enum value.
func dlhDataType(t exp.DType) *exp.Expression {
	return exp.New(exp.DataType, "this", t)
}

// dlhCast mirrors exp.cast(expression, to, copy=..., dialect=...): typeMapping
// is the *target* dialect generator TYPE_MAPPING used for the re-cast
// equivalence check (pass f3BaseTypeMapping when Python passes no dialect,
// g.settings.TypeMapping for dialect=self.dialect). dataType is a DataType
// node (built by the caller, mirroring DataType.build).
func dlhCast(this *exp.Expression, dataType *exp.Expression, typeMapping map[exp.DType]string, copy bool) *exp.Expression {
	expr := this
	if copy {
		expr = this.Copy()
	}

	// don't re-cast if the expression is already a cast to an equivalent type
	if expr.Is(exp.Cast) {
		existing, _ := expr.GetExpr("to").Get("this").(exp.DType)
		newType, _ := dataType.Get("this").(exp.DType)
		exMapped, ok := typeMapping[existing]
		if !ok {
			exMapped = string(existing)
		}
		newMapped, ok := typeMapping[newType]
		if !ok {
			newMapped = string(newType)
		}
		if exMapped == newMapped {
			return expr
		}
	}

	c := exp.New(exp.Cast, "this", expr, "to", dataType)
	c.SetType(dataType)
	return c
}

// dlhCastType is dlhCast for a bare DType.
func dlhCastType(this *exp.Expression, to exp.DType, typeMapping map[exp.DType]string, copy bool) *exp.Expression {
	return dlhCast(this, dlhDataType(to), typeMapping, copy)
}

// dlhBaseGenerator backs dlhPyStr (Python str(expression) renders with the
// default "sqlglot" dialect).
var dlhBaseGenerator = sync.OnceValue(func() *Generator {
	g, err := New("", Options{})
	if err != nil {
		panic(err)
	}
	return g
})

// dlhPyStr mirrors Python str(expression) / f"{expression}": the SQL of the
// expression in the base dialect.
func dlhPyStr(e *exp.Expression) string {
	sql, err := dlhBaseGenerator().Generate(e, true)
	if err != nil {
		return ""
	}
	return sql
}

// dlhNormalizeIdentifier mirrors Dialect.normalize_identifier (mutates the
// identifier in place, like Python).
func dlhNormalizeIdentifier(g *Generator, e *exp.Expression) *exp.Expression {
	strategy := g.flags.NormalizationStrategy
	if e.Is(exp.Identifier) && strategy != "CASE_SENSITIVE" &&
		(!e.GetBool("quoted") || strategy == "CASE_INSENSITIVE" || strategy == "CASE_INSENSITIVE_UPPERCASE") {
		normalized := strings.ToLower(e.GetString("this"))
		if strategy == "UPPERCASE" || strategy == "CASE_INSENSITIVE_UPPERCASE" {
			normalized = strings.ToUpper(e.GetString("this"))
		}
		e.Set("this", normalized)
	}
	return e
}

// dlhIntLiteralValue returns the integer value of an (optionally negated)
// integer literal, mirroring Literal.to_py for is_int literals.
func dlhIntLiteralValue(e *exp.Expression) int {
	neg := false
	n := e
	for n.Is(exp.Neg) {
		neg = !neg
		n = n.This()
	}
	v, _ := strconv.Atoi(n.Name())
	if neg {
		v = -v
	}
	return v
}

// dlhDatetimeAddKinds mirrors dialect.py DATETIME_ADD.
var dlhDatetimeAddKinds = []exp.Kind{
	exp.DateAdd, exp.TimeAdd, exp.DatetimeAdd, exp.TsOrDsAdd, exp.TimestampAdd,
}

// dlhSignedIntegerTypes / dlhUnsignedIntegerTypes mirror
// DataType.SIGNED_INTEGER_TYPES / UNSIGNED_INTEGER_TYPES.
var dlhSignedIntegerTypes = []exp.DType{
	exp.DTypeBIGINT, exp.DTypeINT, exp.DTypeINT128, exp.DTypeINT256,
	exp.DTypeMEDIUMINT, exp.DTypeSMALLINT, exp.DTypeTINYINT,
}

var dlhUnsignedIntegerTypes = []exp.DType{
	exp.DTypeUBIGINT, exp.DTypeUINT, exp.DTypeUINT128, exp.DTypeUINT256,
	exp.DTypeUMEDIUMINT, exp.DTypeUSMALLINT, exp.DTypeUTINYINT,
}

// dlhTimezones mirrors sqlglot.time.TIMEZONES (lowercased zoneinfo names,
// dumped from the pinned upstream).
var dlhTimezones = sync.OnceValue(func() map[string]bool {
	set := map[string]bool{}
	for _, name := range strings.Fields(dlhTimezoneData) {
		set[name] = true
	}
	return set
})

// ---- ported module-level helpers, in dialect.py source order ----

// rename_func
func renameFunc(name string) handler {
	return func(g *Generator, e *exp.Expression) string {
		// flatten(expression.args.values())
		var args []any
		for _, key := range e.ArgKeys() {
			value := e.Get(key)
			if list, ok := value.([]any); ok {
				args = append(args, list...)
			} else {
				args = append(args, value)
			}
		}
		return g.funcSQL(name, args...)
	}
}

// bracket_to_element_at_sql
func bracketToElementAtSQL(g *Generator, e *exp.Expression) string {
	offset := 0
	if n, ok := f2Int(e.Get("offset")); ok {
		offset = n
	}
	adjusted := f2ApplyIndexOffset(e.This(), exp.ExprList(e.GetList("expressions")), 1-offset)
	var index any
	if len(adjusted) > 0 {
		index = adjusted[0]
	}
	return g.funcSQL("ELEMENT_AT", e.Get("this"), index)
}

// approx_count_distinct_sql (@unsupported_args("accuracy"))
func approxCountDistinctSQL(g *Generator, e *exp.Expression) string {
	g.f3UnsupportedArgs(e, "accuracy")
	return g.funcSQL("APPROX_COUNT_DISTINCT", e.Get("this"))
}

// if_sql (falseValue may be an *exp.Expression, a string, or nil)
func ifSQL(name string, falseValue any) handler {
	return func(g *Generator, e *exp.Expression) string {
		falseArg := e.Get("false")
		if !truthyValue(falseArg) {
			falseArg = falseValue
		}
		return g.funcSQL(name, e.Get("this"), e.Get("true"), falseArg)
	}
}

// arrow_json_extract_sql
func arrowJSONExtractSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	if g.settings.JsonTypeRequiredForExtraction && this.Is(exp.Literal) && this.IsString() {
		this.Replace(dlhCastType(this, exp.DTypeJSON, f3BaseTypeMapping, true))
	}

	op := "->>"
	if e.Is(exp.JSONExtract) {
		op = "->"
	}
	return g.binary(e, op)
}

// inline_array_sql
func inlineArraySQL(g *Generator, e *exp.Expression) string {
	return "[" + g.expressions(e, exprsOpts{Dynamic: true, NewLine: true, SkipFirst: true, SkipLast: true}) + "]"
}

// inline_array_unless_query
func inlineArrayUnlessQuery(g *Generator, e *exp.Expression) string {
	exprs := e.Expressions()
	if len(exprs) > 0 && exprs[0] != nil && exprs[0].Find(exp.Query) != nil {
		return g.funcSQL("ARRAY", exprs[0])
	}
	return inlineArraySQL(g, e)
}

// no_ilike_sql
func noILikeSQL(g *Generator, e *exp.Expression) string {
	return g.likeSQL(exp.New(exp.Like,
		"this", exp.New(exp.Lower, "this", e.This()),
		"expression", exp.New(exp.Lower, "this", e.Expr()),
		"negate", e.Get("negate"),
	))
}

// no_paren_current_date_sql
func noParenCurrentDateSQL(g *Generator, e *exp.Expression) string {
	zone := g.sql(e, "this")
	if zone != "" {
		return "CURRENT_DATE AT TIME ZONE " + zone
	}
	return "CURRENT_DATE"
}

// no_recursive_cte_sql
func noRecursiveCTESQL(g *Generator, e *exp.Expression) string {
	if truthyValue(e.Get("recursive")) {
		g.unsupported("Recursive CTEs are unsupported")
		e.Set("recursive", false)
	}
	return g.withSQL(e)
}

// no_tablesample_sql
func noTablesampleSQL(g *Generator, e *exp.Expression) string {
	g.unsupported("TABLESAMPLE unsupported")
	return g.sql(e.This())
}

// no_pivot_sql
func noPivotSQL(g *Generator, e *exp.Expression) string {
	g.unsupported("PIVOT unsupported")
	return ""
}

// no_trycast_sql
func noTryCastSQL(g *Generator, e *exp.Expression) string {
	return g.castSQL(e)
}

// no_comment_column_constraint_sql
func noCommentColumnConstraintSQL(g *Generator, e *exp.Expression) string {
	g.unsupported("CommentColumnConstraint unsupported")
	return ""
}

// no_map_from_entries_sql
func noMapFromEntriesSQL(g *Generator, e *exp.Expression) string {
	g.unsupported("MAP_FROM_ENTRIES unsupported")
	return ""
}

// property_sql (module-level; distinct from the (*Generator).propertySQL
// method that ports Generator.property_sql)
func propertySQLDlh(g *Generator, e *exp.Expression) string {
	return g.propertyName(e, true) + "=" + g.sql(e, "value")
}

// strposition_sql (defaults: funcName="STRPOS", supportsPosition=false,
// supportsOccurrence=false, useAnsiPosition=true)
func strpositionSQL(g *Generator, e *exp.Expression, funcName string, supportsPosition, supportsOccurrence, useAnsiPosition bool) string {
	str := e.This()
	substr := e.GetExpr("substr")
	position := e.GetExpr("position")
	occurrence := e.GetExpr("occurrence")
	zero := dlhNum("0")
	one := dlhNum("1")

	if supportsOccurrence && occurrence != nil && supportsPosition && position == nil {
		position = one
	}

	transpilePosition := position != nil && !supportsPosition
	if transpilePosition {
		str = exp.New(exp.Substring, "this", str, "start", position)
	}

	var fn *exp.Expression
	if funcName == "POSITION" && useAnsiPosition {
		fn = exp.New(exp.Anonymous, "this", funcName,
			"expressions", []any{exp.New(exp.In, "this", substr, "field", str)})
	} else {
		var args []any
		if funcName == "LOCATE" || funcName == "CHARINDEX" {
			args = []any{substr, str}
		} else {
			args = []any{str, substr}
		}
		if supportsPosition {
			// Python appends None when position is missing; keep an untyped
			// nil so exp.New's parent wiring skips it like Python does.
			if position != nil {
				args = append(args, position)
			} else {
				args = append(args, nil)
			}
		}
		if occurrence != nil {
			if supportsOccurrence {
				args = append(args, occurrence)
			} else {
				g.unsupported(funcName + " does not support the occurrence parameter.")
			}
		}
		fn = exp.New(exp.Anonymous, "this", funcName, "expressions", args)
	}

	if transpilePosition {
		funcWithOffset := exp.New(exp.Sub, "this", f4Binop(exp.Add, fn, position), "expression", one)
		funcWrapped := exp.New(exp.If, "this", f4Binop(exp.EQ, fn, zero), "true", zero, "false", funcWithOffset)
		return g.sql(funcWrapped)
	}

	return g.sql(fn)
}

// struct_extract_sql
func structExtractSQL(g *Generator, e *exp.Expression) string {
	return g.sql(e, "this") + "." + g.sql(exp.ToIdentifier(e.Expr().Name(), nil))
}

// array_append_sql
func arrayAppendSQL(name string, swapParams bool) handler {
	return func(g *Generator, e *exp.Expression) string {
		this := e.This()
		element := e.Expr()
		args := []any{this, element}
		if swapParams {
			args = []any{element, this}
		}
		funcSQL := g.funcSQL(name, args...)

		sourceNullPropagation := truthyValue(e.Get("null_propagation"))
		targetNullPropagation := g.flags.ArrayFuncsPropagatesNulls

		// No transpilation needed when source and target have matching NULL semantics
		if sourceNullPropagation == targetNullPropagation {
			return funcSQL
		}

		// Source propagates NULLs, target doesn't: wrap in conditional to return NULL explicitly
		if sourceNullPropagation {
			return g.sql(exp.New(exp.If,
				"this", exp.New(exp.Is, "this", this, "expression", exp.NewNull()),
				"true", exp.NewNull(),
				"false", funcSQL,
			))
		}

		// Source doesn't propagate NULLs, target does: use COALESCE to convert NULL to empty array
		coalesced := exp.New(exp.Coalesce, "expressions", []any{this, exp.New(exp.Array, "expressions", []any{})})
		args = []any{coalesced, element}
		if swapParams {
			args = []any{element, coalesced}
		}
		return g.funcSQL(name, args...)
	}
}

// generate_series_sql ("" exclusiveFuncName mirrors Python None)
func generateSeriesSQL(funcName, exclusiveFuncName string) handler {
	return func(g *Generator, e *exp.Expression) string {
		start := e.Get("start")
		end := e.Get("end")
		step := e.Get("step")

		if truthyValue(e.Get("is_end_exclusive")) {
			if exclusiveFuncName != "" {
				return g.funcSQL(exclusiveFuncName, start, end, step)
			}
			adjustedEnd := exp.New(exp.Sub, "this", end, "expression", dlhNum("1"))
			return g.funcSQL(funcName, start, adjustedEnd, step)
		}

		return g.funcSQL(funcName, start, end, step)
	}
}

// array_concat_sql
func arrayConcatSQL(name string) handler {
	// _build_func_call
	buildFuncCall := func(g *Generator, funcName string, args []any) string {
		if g.settings.ArrayConcatIsVarLen {
			return g.funcSQL(funcName, args...)
		} else if len(args) == 1 {
			// Single arg gets empty array to preserve semantics
			return g.funcSQL(funcName, args[0], exp.New(exp.Array, "expressions", []any{}))
		}
		// Snowflake/PostgreSQL/Redshift require binary nesting: ARRAY_CAT(a, ARRAY_CAT(b, c))
		result := g.funcSQL(funcName, args[len(args)-2], args[len(args)-1])
		for i := len(args) - 3; i >= 0; i-- {
			result = funcName + "(" + g.sql(args[i]) + ", " + result + ")"
		}
		return result
	}

	return func(g *Generator, e *exp.Expression) string {
		this := e.This()
		exprs := e.Expressions()
		allArgs := append([]any{this}, exprsToAny(exprs)...)

		sourceNullPropagation := truthyValue(e.Get("null_propagation"))
		targetNullPropagation := g.flags.ArrayFuncsPropagatesNulls

		if sourceNullPropagation == targetNullPropagation || this.Is(exp.Array) || len(exprs) == 0 {
			return buildFuncCall(g, name, allArgs)
		}

		// Case 1: Source propagates NULLs, target doesn't (Snowflake → DuckDB)
		if sourceNullPropagation {
			// Build OR-chain: a IS NULL OR b IS NULL OR c IS NULL
			var combinedCheck *exp.Expression
			for _, arg := range allArgs {
				check := exp.New(exp.Is, "this", arg.(*exp.Expression).Copy(), "expression", exp.NewNull())
				if combinedCheck == nil {
					combinedCheck = check
				} else {
					combinedCheck = exp.New(exp.Or, "this", combinedCheck, "expression", check)
				}
			}

			funcSQL := buildFuncCall(g, name, allArgs)

			return g.sql(exp.New(exp.If,
				"this", combinedCheck,
				"true", exp.NewNull(),
				"false", funcSQL,
			))
		}

		// Case 2: Source doesn't propagate NULLs, target does (DuckDB → Snowflake)
		wrappedArgs := make([]any, len(allArgs))
		for i, arg := range allArgs {
			wrappedArgs[i] = exp.New(exp.Coalesce,
				"expressions", []any{arg.(*exp.Expression).Copy(), exp.New(exp.Array, "expressions", []any{})})
		}
		return buildFuncCall(g, name, wrappedArgs)
	}
}

// var_map_sql (default mapFuncName="MAP")
func varMapSQL(g *Generator, e *exp.Expression, mapFuncName string) string {
	keys := e.GetExpr("keys")
	values := e.GetExpr("values")

	if !keys.Is(exp.Array) || !values.Is(exp.Array) {
		g.unsupported("Cannot convert array columns into map.")
		return g.funcSQL(mapFuncName, keys, values)
	}

	var args []any
	keyExprs := keys.Expressions()
	valueExprs := values.Expressions()
	for i := 0; i < len(keyExprs) && i < len(valueExprs); i++ {
		args = append(args, g.sql(keyExprs[i]), g.sql(valueExprs[i]))
	}

	return g.funcSQL(mapFuncName, args...)
}

// months_between_sql
func monthsBetweenSQL(g *Generator, e *exp.Expression) string {
	date1 := e.This()
	date2 := e.Expr()

	// Cast to DATE to ensure consistent behavior
	date1Cast := dlhCastType(date1, exp.DTypeDATE, f3BaseTypeMapping, false)
	date2Cast := dlhCastType(date2, exp.DTypeDATE, f3BaseTypeMapping, false)

	// Whole months: DATEDIFF('month', date2, date1)
	wholeMonths := exp.New(exp.DateDiff, "this", date1Cast, "expression", date2Cast, "unit", exp.NewVar("month"))

	// Day components
	day1 := exp.New(exp.Day, "this", date1Cast.Copy())
	day2 := exp.New(exp.Day, "this", date2Cast.Copy())

	// Last day of month components
	lastDayOfMonth1 := exp.New(exp.LastDay, "this", date1Cast.Copy())
	lastDayOfMonth2 := exp.New(exp.LastDay, "this", date2Cast.Copy())

	dayOfLastDay1 := exp.New(exp.Day, "this", lastDayOfMonth1)
	dayOfLastDay2 := exp.New(exp.Day, "this", lastDayOfMonth2)

	// Check if both are last day of month
	lastDay1 := exp.New(exp.EQ, "this", day1.Copy(), "expression", dayOfLastDay1)
	lastDay2 := exp.New(exp.EQ, "this", day2.Copy(), "expression", dayOfLastDay2)
	bothLastDay := exp.New(exp.And, "this", lastDay1, "expression", lastDay2)

	// Fractional part: (DAY(date1) - DAY(date2)) / 31.0
	fractional := exp.New(exp.Div,
		"this", exp.New(exp.Paren, "this", exp.New(exp.Sub, "this", day1.Copy(), "expression", day2.Copy())),
		"expression", dlhNum("31.0"),
	)

	// If both are last day of month, fractional = 0, else calculate fractional
	fractionalWithCheck := exp.New(exp.If, "this", bothLastDay, "true", dlhNum("0"), "false", fractional)

	// Final result: whole_months + fractional
	result := exp.New(exp.Add, "this", wholeMonths, "expression", fractionalWithCheck)

	return g.sql(result)
}

// time_format ("" dialectName = base sqlglot dialect, like Python None)
func timeFormat(dialectName string) func(g *Generator, e *exp.Expression) any {
	return func(g *Generator, e *exp.Expression) any {
		// Returns the time format for a given expression, unless it's
		// equivalent to the default time format of the dialect of interest.
		timeFormatSQL := g.formatTime(e)
		if timeFormatSQL == "" {
			// Python format_time returns None for a missing format
			return nil
		}
		if timeFormatSQL != dialect.FlagsFor(dialectName).TimeFormat {
			return timeFormatSQL
		}
		return nil
	}
}

// date_add_interval_sql
func dateAddIntervalSQL(dataType, kind string) handler {
	return func(g *Generator, e *exp.Expression) string {
		this := g.sql(e, "this")
		interval := exp.New(exp.Interval, "this", e.Expr(), "unit", unitToVar(e, "DAY"))
		return dataType + "_" + kind + "(" + this + ", " + g.sql(interval) + ")"
	}
}

// timestamptrunc_sql (defaults: funcName="DATE_TRUNC", zone=false)
func timestamptruncSQL(funcName string, zone bool) handler {
	return func(g *Generator, e *exp.Expression) string {
		args := []any{unitToStr(e, "DAY"), e.Get("this")}
		if zone {
			args = append(args, e.Get("zone"))
		}
		return g.funcSQL(funcName, args...)
	}
}

// no_timestamp_sql
func noTimestampSQL(g *Generator, e *exp.Expression) string {
	zone := e.GetExpr("zone")
	if zone == nil {
		// requires optimizer.annotate_types (not ported); literal-only
		// behavior: Python annotates the Timestamp node, which resolves to
		// TIMESTAMP (the fallback below) unless a type was already set.
		var targetType *exp.Expression
		if t := e.Type(); t != nil {
			targetType = t.Copy()
		} else {
			targetType = dlhDataType(exp.DTypeTIMESTAMP)
		}
		return g.sql(dlhCast(e.This(), targetType, f3BaseTypeMapping, true))
	}
	if dlhTimezones()[strings.ToLower(zone.Name())] {
		return g.sql(exp.New(exp.AtTimeZone,
			"this", dlhCastType(e.This(), exp.DTypeTIMESTAMP, f3BaseTypeMapping, true),
			"zone", zone,
		))
	}
	return g.funcSQL("TIMESTAMP", e.Get("this"), zone)
}

// no_time_sql
func noTimeSQL(g *Generator, e *exp.Expression) string {
	// Transpile BQ's TIME(timestamp, zone) to CAST(TIMESTAMPTZ <timestamp> AT TIME ZONE <zone> AS TIME)
	this := dlhCastType(e.This(), exp.DTypeTIMESTAMPTZ, f3BaseTypeMapping, true)
	expr := dlhCastType(
		exp.New(exp.AtTimeZone, "this", this, "zone", e.Get("zone")),
		exp.DTypeTIME, f3BaseTypeMapping, true,
	)
	return g.sql(expr)
}

// no_datetime_sql
func noDatetimeSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	expr := e.Expr()

	if dlhTimezones()[strings.ToLower(expr.Name())] {
		// Transpile BQ's DATETIME(timestamp, zone) to CAST(TIMESTAMPTZ <timestamp> AT TIME ZONE <zone> AS TIMESTAMP)
		this = dlhCastType(this, exp.DTypeTIMESTAMPTZ, f3BaseTypeMapping, true)
		this = dlhCastType(
			exp.New(exp.AtTimeZone, "this", this, "zone", expr),
			exp.DTypeTIMESTAMP, f3BaseTypeMapping, true,
		)
		return g.sql(this)
	}

	this = dlhCastType(this, exp.DTypeDATE, f3BaseTypeMapping, true)
	expr = dlhCastType(expr, exp.DTypeTIME, f3BaseTypeMapping, true)

	return g.sql(dlhCastType(
		exp.New(exp.Add, "this", this, "expression", expr),
		exp.DTypeTIMESTAMP, f3BaseTypeMapping, true,
	))
}

// left_to_substring_sql
func leftToSubstringSQL(g *Generator, e *exp.Expression) string {
	return g.sql(exp.New(exp.Substring,
		"this", e.This(), "start", dlhNum("1"), "length", e.Expr(),
	))
}

// right_to_substring_sql
func rightToSubstringSQL(g *Generator, e *exp.Expression) string {
	return g.sql(exp.New(exp.Substring,
		"this", e.This(),
		"start", f4Binop(exp.Sub,
			exp.New(exp.Length, "this", e.This()),
			f4Paren(f4Binop(exp.Sub, e.Expr(), dlhNum("1")), true),
		),
	))
}

// timestrtotime_sql (default includePrecision=false)
func timestrtotimeSQL(g *Generator, e *exp.Expression, includePrecision bool) string {
	dtype := exp.DTypeTIMESTAMP
	if truthyValue(e.Get("zone")) {
		dtype = exp.DTypeTIMESTAMPTZ
	}
	datatype := dlhDataType(dtype)

	if e.This().IsExactly(exp.Literal) && includePrecision {
		precision := timefmt.SubsecondPrecision(e.This().Name())
		if precision > 0 {
			datatype = exp.New(exp.DataType, "this", dtype,
				"expressions", []any{exp.New(exp.DataTypeParam, "this", dlhNum(strconv.Itoa(precision)))})
		}
	}

	return g.sql(dlhCast(e.This(), datatype, g.settings.TypeMapping, true))
}

// datestrtodate_sql
func datestrtodateSQL(g *Generator, e *exp.Expression) string {
	return g.sql(dlhCastType(e.This(), exp.DTypeDATE, f3BaseTypeMapping, true))
}

// encode_decode_sql (default replace=true)
// Used for Presto and Duckdb which use functions that don't support charset, and assume utf-8
func encodeDecodeSQL(g *Generator, e *exp.Expression, name string, replace bool) string {
	charset := e.GetExpr("charset")
	if charset != nil {
		lower := strings.ToLower(charset.Name())
		if lower != "utf-8" && lower != "utf8" {
			g.unsupported(fmt.Sprintf("Expected utf-8 character set, got %s.", dlhPyStr(charset)))
		}
	}

	var replaceArg any
	if replace {
		replaceArg = e.Get("replace")
	}
	return g.funcSQL(name, e.Get("this"), replaceArg)
}

// min_or_least
func minOrLeast(g *Generator, e *exp.Expression) string {
	name := "MIN"
	if len(e.GetList("expressions")) > 0 {
		name = "LEAST"
	}
	return renameFunc(name)(g, e)
}

// max_or_greatest
func maxOrGreatest(g *Generator, e *exp.Expression) string {
	name := "MAX"
	if len(e.GetList("expressions")) > 0 {
		name = "GREATEST"
	}
	return renameFunc(name)(g, e)
}

// count_if_to_sum
func countIfToSum(g *Generator, e *exp.Expression) string {
	cond := e.This()

	if e.This().Is(exp.Distinct) {
		cond = e.This().Expressions()[0]
		g.unsupported("DISTINCT is not supported when converting COUNT_IF to SUM")
	}

	// exp.func("if", cond, 1, 0)
	ifExpr := exp.New(exp.If, "this", cond, "true", dlhNum("1"), "false", dlhNum("0"))
	return g.funcSQL("sum", ifExpr)
}

// trim_sql (module-level; default defaultTrimType="")
func trimSQLDlh(g *Generator, e *exp.Expression, defaultTrimType string) string {
	removeChars := g.sql(e, "expression")

	// Use TRIM/LTRIM/RTRIM syntax if the expression isn't database-specific
	if removeChars == "" {
		return g.trimSQL(e)
	}

	target := g.sql(e, "this")
	trimType := g.sql(e, "position")
	if trimType == "" {
		trimType = defaultTrimType
	}
	collation := g.sql(e, "collation")

	if trimType != "" {
		trimType += " "
	}
	removeChars += " "
	fromPart := ""
	if trimType != "" || removeChars != "" {
		fromPart = "FROM "
	}
	if collation != "" {
		collation = " COLLATE " + collation
	}
	return "TRIM(" + trimType + removeChars + fromPart + target + collation + ")"
}

// str_to_time_sql
func strToTimeSQL(g *Generator, e *exp.Expression) string {
	return g.funcSQL("STRPTIME", e.Get("this"), g.formatTime(e))
}

// concat_to_dpipe_sql
func concatToDpipeSQL(g *Generator, e *exp.Expression) string {
	exprs := e.Expressions()
	acc := exprs[0]
	for _, y := range exprs[1:] {
		acc = exp.New(exp.DPipe, "this", acc, "expression", y)
	}
	return g.sql(acc)
}

// concat_ws_to_dpipe_sql
func concatWsToDpipeSQL(g *Generator, e *exp.Expression) string {
	exprs := e.Expressions()
	delim, restArgs := exprs[0], exprs[1:]
	acc := restArgs[0]
	for _, y := range restArgs[1:] {
		acc = exp.New(exp.DPipe, "this", acc, "expression", exp.New(exp.DPipe, "this", delim, "expression", y))
	}
	return g.sql(acc)
}

// regexp_extract_sql (@unsupported_args("position", "occurrence", "parameters"))
func regexpExtractSQL(g *Generator, e *exp.Expression) string {
	g.f3UnsupportedArgs(e, "position", "occurrence", "parameters")

	group := e.GetExpr("group")

	// Do not render group if it's the default value for this dialect
	if group != nil && group.Name() == strconv.Itoa(g.flags.RegexpExtractDefaultGroup) {
		group = nil
	}

	return g.funcSQL(f2SQLName(e.Kind()), e.Get("this"), e.Get("expression"), group)
}

// regexp_replace_sql (@unsupported_args("position", "occurrence", "modifiers"))
func regexpReplaceSQL(g *Generator, e *exp.Expression) string {
	g.f3UnsupportedArgs(e, "position", "occurrence", "modifiers")
	return g.funcSQL("REGEXP_REPLACE", e.Get("this"), e.Get("expression"), e.Get("replacement"))
}

// pivot_column_names
func pivotColumnNames(aggregations []*exp.Expression, dialectName string) []string {
	var names []string
	for _, agg := range aggregations {
		if agg.Is(exp.Alias) {
			names = append(names, agg.Alias())
		} else {
			// Aggregations without aliases are used as suffixes; unquote
			// identifiers because the base parser's _parse_pivot quotes them.
			aggAllUnquoted := agg.Transform(func(node *exp.Expression) *exp.Expression {
				if node.Is(exp.Identifier) {
					return exp.New(exp.Identifier, "this", node.Name(), "quoted", false)
				}
				return node
			}, true)

			name := ""
			if g, err := New(dialectName, Options{}); err == nil {
				g.NormalizeFunctions = "lower"
				name, _ = g.Generate(aggAllUnquoted, true)
			}
			names = append(names, name)
		}
	}
	return names
}

// any_value_to_max_sql
func anyValueToMaxSQL(g *Generator, e *exp.Expression) string {
	return g.funcSQL("MAX", e.Get("this"))
}

// bool_xor_sql
func boolXorSQL(g *Generator, e *exp.Expression) string {
	a := g.sql(e.This())
	b := g.sql(e.Expr())
	return "(" + a + " AND (NOT " + b + ")) OR ((NOT " + a + ") AND " + b + ")"
}

// is_parse_json
func isParseJSON(e *exp.Expression) bool {
	return e.Is(exp.ParseJSON) || (e.Is(exp.Cast) && f3IsType(e, exp.DTypeJSON))
}

// generatedasidentitycolumnconstraint_sql
func generatedAsIdentityColumnConstraintSQL(g *Generator, e *exp.Expression) string {
	start := g.sql(e, "start")
	if start == "" {
		start = "1"
	}
	increment := g.sql(e, "increment")
	if increment == "" {
		increment = "1"
	}
	return "IDENTITY(" + start + ", " + increment + ")"
}

// arg_max_or_min_no_count (@unsupported_args("count"))
func argMaxOrMinNoCount(name string) handler {
	return func(g *Generator, e *exp.Expression) string {
		g.f3UnsupportedArgs(e, "count")
		return g.funcSQL(name, e.Get("this"), e.Get("expression"))
	}
}

// dlhTsOrDsAddReturnType mirrors TsOrDsAdd.return_type:
// DataType.build(args.get("return_type") or DType.DATE).
func dlhTsOrDsAddReturnType(e *exp.Expression) *exp.Expression {
	if rt := e.GetExpr("return_type"); rt != nil {
		return rt.Copy()
	}
	return dlhDataType(exp.DTypeDATE)
}

// ts_or_ds_add_cast
func tsOrDsAddCast(e *exp.Expression) *exp.Expression {
	this := e.This().Copy()

	returnType := dlhTsOrDsAddReturnType(e)
	if dt, _ := returnType.Get("this").(exp.DType); dt == exp.DTypeDATE {
		// If we need to cast to a DATE, we cast to TIMESTAMP first to make sure we
		// can truncate timestamp strings, because some dialects can't cast them to DATE
		this = dlhCastType(this, exp.DTypeTIMESTAMP, f3BaseTypeMapping, true)
	}

	e.This().Replace(dlhCast(this, returnType, f3BaseTypeMapping, true))
	return e
}

// date_delta_sql (default cast=false)
func dateDeltaSQL(name string, cast bool) handler {
	return func(g *Generator, e *exp.Expression) string {
		if cast && e.Is(exp.TsOrDsAdd) {
			e = tsOrDsAddCast(e)
		}

		return g.funcSQL(name, unitToVar(e, "DAY"), e.Get("expression"), e.Get("this"))
	}
}

// date_delta_to_binary_interval_op (default cast=true)
func dateDeltaToBinaryIntervalOp(cast bool) handler {
	return func(g *Generator, e *exp.Expression) string {
		this := e.This()
		unit := unitToVar(e, "DAY")
		op := "-"
		if e.Is(dlhDatetimeAddKinds...) {
			op = "+"
		}

		var toType *exp.Expression
		if cast {
			if e.Is(exp.TsOrDsAdd) {
				toType = dlhTsOrDsAddReturnType(e)
			} else if this.IsString() {
				// Cast string literals (i.e function parameters) to the appropriate type for +/- interval to work
				if e.Is(exp.DatetimeAdd, exp.DatetimeSub) {
					toType = dlhDataType(exp.DTypeDATETIME)
				} else {
					toType = dlhDataType(exp.DTypeDATE)
				}
			}
		}

		if toType != nil {
			this = dlhCast(this, toType, f3BaseTypeMapping, true)
		}

		expr := e.Expr()
		interval := expr
		if !expr.Is(exp.Interval) {
			interval = exp.New(exp.Interval, "this", expr, "unit", unit)
		}

		return g.sql(this) + " " + op + " " + g.sql(interval)
	}
}

// unit_to_str (Python default="DAY"; "" mirrors a falsy default)
func unitToStr(e *exp.Expression, deflt string) *exp.Expression {
	unit := e.GetExpr("unit")
	if unit == nil {
		if deflt != "" {
			return dlhStr(deflt)
		}
		return nil
	}

	if unit.Is(exp.Placeholder) || !unit.IsExactly(exp.Var, exp.Literal) {
		return unit
	}

	return dlhStr(unit.Name())
}

// unit_to_var (Python default="DAY"; "" mirrors a falsy default)
func unitToVar(e *exp.Expression, deflt string) *exp.Expression {
	unit := e.GetExpr("unit")

	if unit.Is(exp.Var, exp.Placeholder, exp.WeekStart, exp.Column) {
		return unit
	}

	value := deflt
	if unit != nil {
		value = unit.Name()
	}
	if value == "" {
		return nil
	}
	return exp.New(exp.Var, "this", value)
}

// map_date_part (flags supplies the dialect's DATE_PART_MAPPING)
func mapDatePart(part *exp.Expression, flags *dialect.Flags) *exp.Expression {
	mapped := ""
	if part != nil && !(part.Is(exp.Column) && f2ColumnPartsLen(part) != 1) {
		mapped = flags.DatePartMapping[strings.ToUpper(part.Name())]
	}
	if mapped != "" {
		if part.IsString() {
			return dlhStr(mapped)
		}
		return exp.NewVar(mapped)
	}

	return part
}

// no_last_day_sql
func noLastDaySQL(g *Generator, e *exp.Expression) string {
	// exp.func("date_trunc", "month", expression.this)
	truncCurrDate := exp.FromArgList(exp.DateTrunc, []any{
		exp.New(exp.Column, "this", exp.ToIdentifier("month", nil)), e.This(),
	})
	// exp.func("date_add", trunc_curr_date, 1, "month")
	plusOneMonth := exp.FromArgList(exp.DateAdd, []any{
		truncCurrDate, dlhNum("1"), exp.New(exp.Column, "this", exp.ToIdentifier("month", nil)),
	})
	// exp.func("date_sub", plus_one_month, 1, "day")
	minusOneDay := exp.FromArgList(exp.DateSub, []any{
		plusOneMonth, dlhNum("1"), exp.New(exp.Column, "this", exp.ToIdentifier("day", nil)),
	})

	return g.sql(dlhCastType(minusOneDay, exp.DTypeDATE, f3BaseTypeMapping, true))
}

// merge_without_target_sql: remove table refs from columns in when statements.
func mergeWithoutTargetSQL(g *Generator, e *exp.Expression) string {
	alias := e.This().GetExpr("alias")

	// normalize(identifier) — mutates the identifier in place like Python's
	// Dialect.normalize_identifier; ok reports a non-None identifier.
	normalize := func(identifier *exp.Expression) (string, bool) {
		if identifier == nil {
			return "", false
		}
		return dlhNormalizeIdentifier(g, identifier).Name(), true
	}

	targets := map[string]bool{}
	nilTarget := false
	if name, ok := normalize(e.This().This()); ok {
		targets[name] = true
	} else {
		nilTarget = true
	}

	if alias != nil {
		if name, ok := normalize(alias.This()); ok {
			targets[name] = true
		} else {
			nilTarget = true
		}
	}

	inTargets := func(identifier *exp.Expression) bool {
		name, ok := normalize(identifier)
		if !ok {
			return nilTarget
		}
		return targets[name]
	}

	for _, when := range e.GetExpr("whens").Expressions() {
		// only remove the target table names from certain parts of WHEN MATCHED / WHEN NOT MATCHED
		// they are still valid in the <condition>, the right hand side of each UPDATE and the VALUES part
		// (not the column list) of the INSERT
		then := when.GetExpr("then")
		if then == nil {
			continue
		}
		if then.Is(exp.Update) {
			for _, equals := range then.FindAll(exp.EQ) {
				equalLhs := equals.This()
				if equalLhs.Is(exp.Column) && inTargets(equalLhs.GetExpr("table")) {
					equalLhs.Replace(exp.NewColumn(equalLhs.This(), nil, nil, nil))
				}
			}
		}
		if then.Is(exp.Insert) {
			columnList := then.This()
			if columnList.Is(exp.Tuple) {
				for _, column := range columnList.Expressions() {
					if inTargets(column.GetExpr("table")) {
						column.Replace(exp.NewColumn(column.This(), nil, nil, nil))
					}
				}
			}
		}
	}

	return g.mergeSQL(e)
}

// json_extract_segments (defaults: quotedIndex=true, op="" mirrors Python None)
func jsonExtractSegments(name string, quotedIndex bool, op string) handler {
	return func(g *Generator, e *exp.Expression) string {
		path := e.Expr()
		if !path.Is(exp.JSONPath) {
			return renameFunc(name)(g, e)
		}

		escape := path.Get("escape")

		var segments []string
		for _, segment := range path.Expressions() {
			segmentSQL := g.sql(segment)
			if segmentSQL == "" {
				continue
			}
			if segment.Is(exp.JSONPathPart) && (quotedIndex || !segment.Is(exp.JSONPathSubscript)) {
				if truthyValue(escape) {
					segmentSQL = g.escapeStr(segmentSQL, true, "", "", false)
				}

				segmentSQL = g.flags.QuoteStart + segmentSQL + g.flags.QuoteEnd
			}

			segments = append(segments, segmentSQL)
		}

		if op != "" {
			return strings.Join(append([]string{g.sql(e.This())}, segments...), " "+op+" ")
		}
		args := []any{e.Get("this")}
		for _, s := range segments {
			args = append(args, s)
		}
		return g.funcSQL(name, args...)
	}
}

// json_path_key_only_name
func jsonPathKeyOnlyName(g *Generator, e *exp.Expression) string {
	if e.This().Is(exp.JSONPathWildcard) {
		g.unsupported("Unsupported wildcard in JSONPathKey expression")
	}

	return e.Name()
}

// filter_array_using_unnest
func filterArrayUsingUnnest(g *Generator, e *exp.Expression) string {
	cond := e.Expr()
	var alias any // string or *exp.Expression (lambda parameter identifier)
	if cond.Is(exp.Lambda) && len(cond.Expressions()) == 1 {
		alias = cond.Expressions()[0]
		cond = cond.This()
	} else if cond.Is(exp.Predicate) {
		alias = "_u"
	} else if e.Is(exp.ArrayRemove) {
		alias = "_u"
		cond = exp.New(exp.NEQ, "this", "_u", "expression", e.Expr())
	} else {
		g.unsupported("Unsupported filter condition")
		return ""
	}

	unnest := exp.New(exp.Unnest, "expressions", []any{e.This()})

	// exp.select(alias).from_(exp.alias_(unnest, None, table=[alias])).where(cond)
	var projection *exp.Expression
	if s, ok := alias.(string); ok {
		projection = exp.New(exp.Column, "this", exp.ToIdentifier(s, nil))
	} else {
		projection = alias.(*exp.Expression).Copy()
	}

	tableAlias := exp.New(exp.TableAlias, "this", nil)
	unnest.Set("alias", tableAlias)
	tableAlias.Append("columns", exp.ToIdentifierExpr(alias, nil, false))

	filtered := exp.New(exp.Select, "expressions", []any{projection})
	filtered.Set("from_", exp.New(exp.From, "this", unnest))
	filtered.Set("where", exp.New(exp.Where, "this", cond))

	return g.sql(exp.New(exp.Array, "expressions", []any{filtered}))
}

// array_compact_sql
func arrayCompactSQL(g *Generator, e *exp.Expression) string {
	lambdaID := exp.ToIdentifier("_u", nil)
	cond := f4Not(exp.New(exp.Is, "this", lambdaID, "expression", exp.NewNull()), true)
	return g.sql(exp.New(exp.ArrayFilter,
		"this", e.This(),
		"expression", exp.New(exp.Lambda, "this", cond, "expressions", []any{lambdaID}),
	))
}

// remove_from_array_using_filter
func removeFromArrayUsingFilter(g *Generator, e *exp.Expression) string {
	lambdaID := exp.ToIdentifier("_u", nil)
	cond := exp.New(exp.NEQ, "this", lambdaID, "expression", e.Expr())

	filterSQL := g.sql(exp.New(exp.ArrayFilter,
		"this", e.This(),
		"expression", exp.New(exp.Lambda, "this", cond, "expressions", []any{lambdaID}),
	))

	// Handle NULL propagation for ArrayRemove
	sourceNullPropagation := truthyValue(e.Get("null_propagation"))
	targetNullPropagation := g.flags.ArrayFuncsPropagatesNulls

	// Source propagates NULLs (Snowflake), target doesn't (DuckDB):
	// When removal value is NULL, return NULL instead of applying filter
	if sourceNullPropagation && !targetNullPropagation {
		removalValue := e.Expr()

		// Optimization: skip wrapper if removal value is a non-NULL literal
		// (e.g., 5, 'a', TRUE) or an array literal (e.g., [1, 2])
		if (removalValue.Is(exp.Literal) && !removalValue.Is(exp.Null)) || removalValue.Is(exp.Array) {
			return filterSQL
		}

		return g.sql(exp.New(exp.If,
			"this", exp.New(exp.Is, "this", removalValue, "expression", exp.NewNull()),
			"true", exp.NewNull(),
			"false", filterSQL,
		))
	}

	return filterSQL
}

// to_number_with_nls_param
func toNumberWithNlsParam(g *Generator, e *exp.Expression) string {
	return g.funcSQL("TO_NUMBER", e.Get("this"), e.Get("format"), e.Get("nlsparam"))
}

// sha256_sql
func sha256SQL(g *Generator, e *exp.Expression) string {
	length := e.Text("length")
	if length == "" {
		length = "256"
	}
	return g.funcSQL("SHA"+length, e.Get("this"))
}

// sha2_digest_sql
func sha2DigestSQL(g *Generator, e *exp.Expression) string {
	length := e.Text("length")
	if length == "" {
		length = "256"
	}
	return g.funcSQL("SHA"+length, e.Get("this"))
}

// sequence_sql
func sequenceSQL(g *Generator, e *exp.Expression) string {
	start := e.GetExpr("start")
	end := e.GetExpr("end")
	step := e.GetExpr("step")

	var targetType *exp.Expression
	if start.Is(exp.Cast) {
		targetType = start.GetExpr("to")
	} else if end.Is(exp.Cast) {
		targetType = end.GetExpr("to")
	}

	if start != nil && end != nil {
		if targetType != nil && f3IsType(targetType, exp.DTypeDATE, exp.DTypeTIMESTAMP) {
			if start.Is(exp.Cast) && targetType == start.GetExpr("to") {
				end = dlhCast(end, targetType, f3BaseTypeMapping, true)
			} else {
				start = dlhCast(start, targetType, f3BaseTypeMapping, true)
			}
		}

		if truthyValue(e.Get("is_end_exclusive")) {
			stepValue := step
			if stepValue == nil {
				stepValue = dlhNum("1")
			}
			end = f4Paren(exp.New(exp.Sub, "this", end, "expression", stepValue), false)

			var seqArgs []any
			for _, arg := range []*exp.Expression{start, end, step} {
				if arg != nil {
					seqArgs = append(seqArgs, arg)
				}
			}
			sequenceCall := exp.New(exp.Anonymous, "this", "SEQUENCE", "expressions", seqArgs)
			zero := dlhNum("0")
			shouldReturnEmpty := f4Or(true,
				exp.New(exp.EQ, "this", stepValue.Copy(), "expression", zero.Copy()),
				f4And(true,
					exp.New(exp.GT, "this", stepValue.Copy(), "expression", zero.Copy()),
					exp.New(exp.GT, "this", start.Copy(), "expression", end.Copy()),
				),
				f4And(true,
					exp.New(exp.LT, "this", stepValue.Copy(), "expression", zero.Copy()),
					exp.New(exp.LT, "this", start.Copy(), "expression", end.Copy()),
				),
			)
			emptyArrayOrSequence := exp.New(exp.If,
				"this", shouldReturnEmpty,
				"true", exp.New(exp.Array, "expressions", []any{}),
				"false", sequenceCall,
			)
			// Python runs self._simplify_unless_literal here; the Go port's
			// simplifyUnlessLiteral is a documented no-op (optimizer.simplify
			// not ported), so all-literal bounds stay unsimplified.
			return g.sql(g.simplifyUnlessLiteral(emptyArrayOrSequence))
		}
	}

	return g.funcSQL("SEQUENCE", start, end, step)
}

// explode_to_unnest_sql
func explodeToUnnestSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	alias := e.GetExpr("alias")

	var crossJoinExpr *exp.Expression
	if this.Is(exp.Posexplode) && alias != nil {
		// Spark's `FROM x LATERAL VIEW POSEXPLODE(y) t AS pos, col` has the following semantics:
		// - The first column is the position and the rest (1 for array, 2 for maps) are the exploded values
		// - The position is 0-based whereas WITH ORDINALITY is 1-based
		// For that matter, we must (1) subtract 1 from the ORDINALITY position and (2) rearrange the columns accordingly, returning:
		// `FROM x CROSS JOIN LATERAL (SELECT pos - 1 AS pos, col FROM UNNEST(y) WITH ORDINALITY AS t(col, pos))
		columns := exp.ExprList(alias.GetList("columns"))
		pos, cols := columns[0], columns[1:]

		// exp.select(exp.alias_(pos - 1, pos), *cols)
		projections := []any{exp.New(exp.Alias, "this", f4Binop(exp.Sub, pos, dlhNum("1")), "alias", pos)}
		for _, col := range cols {
			projections = append(projections, col)
		}
		lateralSubquery := exp.New(exp.Select, "expressions", projections)

		tableAliasColumns := make([]any, 0, len(cols)+1)
		for _, col := range cols {
			tableAliasColumns = append(tableAliasColumns, col)
		}
		tableAliasColumns = append(tableAliasColumns, pos)

		// Python's .from_(...) copies the select instance, so the unnest's
		// table-alias columns and the projections end up as distinct nodes.
		lateralSubquery = lateralSubquery.Copy()
		lateralSubquery.Set("from_", exp.New(exp.From, "this", exp.New(exp.Unnest,
			"expressions", []any{this.This()},
			"offset", true,
			"alias", exp.New(exp.TableAlias, "this", alias.This(), "columns", tableAliasColumns),
		)))

		crossJoinExpr = exp.New(exp.Lateral,
			"this", exp.New(exp.Subquery, "this", lateralSubquery.Copy(), "alias", nil))
	} else if this.Is(exp.Explode) {
		crossJoinExpr = exp.New(exp.Unnest,
			"expressions", []any{this.This()},
			"alias", alias,
		)
	}

	if crossJoinExpr != nil {
		return g.sql(exp.New(exp.Join, "this", crossJoinExpr, "kind", "cross"))
	}

	return g.lateralSQL(e)
}

// timestampdiff_sql
func timestampdiffSQL(g *Generator, e *exp.Expression) string {
	return g.funcSQL("TIMESTAMPDIFF", e.Get("unit"), e.Get("expression"), e.Get("this"))
}

// no_make_interval_sql (default sep=", ")
func noMakeIntervalSQL(g *Generator, e *exp.Expression, sep string) string {
	var args []any
	for _, unit := range e.ArgKeys() {
		value := e.Get(unit)
		if kwarg, ok := value.(*exp.Expression); ok && kwarg.Is(exp.Kwarg) {
			value = kwarg.Expr()
		}

		// Python interpolates str(value), which renders with the base dialect.
		var valueSQL string
		if x, ok := value.(*exp.Expression); ok {
			valueSQL = dlhPyStr(x)
		} else {
			valueSQL = g.sql(value)
		}
		args = append(args, valueSQL+" "+unit)
	}

	return "INTERVAL '" + g.formatArgsSep(sep, args...) + "'"
}

// length_or_char_length_sql
func lengthOrCharLengthSQL(g *Generator, e *exp.Expression) string {
	lengthFunc := "CHAR_LENGTH"
	if truthyValue(e.Get("binary")) {
		lengthFunc = "LENGTH"
	}
	return g.funcSQL(lengthFunc, e.Get("this"))
}

// groupconcat_sql (defaults: funcName="LISTAGG", sep=",", withinGroup=true,
// onOverflow=false; "" sep mirrors Python None)
func groupconcatSQL(g *Generator, e *exp.Expression, funcName string, sep string, withinGroup, onOverflow bool) string {
	this := e.This()

	var separatorArg any
	if s := e.Get("separator"); truthyValue(s) {
		separatorArg = s
	} else if sep != "" {
		separatorArg = dlhStr(sep)
	}
	separator := g.sql(separatorArg)

	onOverflowSQL := g.sql(e, "on_overflow")
	if onOverflow && onOverflowSQL != "" {
		onOverflowSQL = " ON OVERFLOW " + onOverflowSQL
	} else {
		onOverflowSQL = ""
	}

	var limit *exp.Expression
	if this.Is(exp.Limit) && this.This() != nil {
		limit = this
		this = limit.This().Pop()
	}

	order := this.Find(exp.Order)

	if order != nil && order.This() != nil {
		this = order.This().Pop()
	}

	var second any
	if separator != "" || onOverflowSQL != "" {
		second = separator + onOverflowSQL
	}
	args := g.formatArgs(this, second)

	listagg := exp.New(exp.Anonymous, "this", funcName, "expressions", []any{args})

	modifiers := g.sql(limit)

	if order != nil {
		if withinGroup {
			listagg = exp.New(exp.WithinGroup, "this", listagg, "expression", order)
		} else {
			modifiers = g.sql(order) + modifiers
		}
	}

	if modifiers != "" {
		listagg.Set("expressions", []any{args + modifiers})
	}

	return g.sql(listagg)
}

// regexp_replace_global_modifier
func regexpReplaceGlobalModifier(e *exp.Expression) *exp.Expression {
	modifiers := e.GetExpr("modifiers")
	singleReplace := e.Get("single_replace")
	occurrence := e.GetExpr("occurrence")

	if !truthyValue(singleReplace) &&
		(occurrence == nil || (f4IsInt(occurrence) && dlhIntLiteralValue(occurrence) == 0)) {
		if modifiers == nil || modifiers.IsString() {
			// Append 'g' to the modifiers if they are not provided since
			// the semantics of REGEXP_REPLACE from the input dialect
			// is to replace all occurrences of the pattern.
			value := ""
			if modifiers != nil {
				value = modifiers.Name()
			}
			modifiers = dlhStr(value + "g")
		}
	}

	return modifiers
}

// getbit_sql
func getbitSQL(g *Generator, e *exp.Expression) string {
	value := e.This()
	position := e.Expr()

	// expression.is_type(...) requires optimizer.annotate_types (not ported);
	// only an already-annotated type triggers the bitwise transpilation.
	intTypes := append(append([]exp.DType{}, dlhSignedIntegerTypes...), dlhUnsignedIntegerTypes...)
	if !truthyValue(e.Get("zero_is_msb")) && f3IsType(e, intTypes...) {
		// Use bitwise operations: (value >> position) & 1
		shifted := exp.New(exp.BitwiseRightShift, "this", value, "expression", position)
		masked := exp.New(exp.BitwiseAnd, "this", shifted, "expression", dlhNum("1"))
		return g.sql(masked)
	}

	return g.funcSQL("GET_BIT", value, position)
}

// jarowinkler_similarity
func jarowinklerSimilarity(funcName string) handler {
	return func(g *Generator, e *exp.Expression) string {
		this := e.This()
		expr := e.Expr()
		if truthyValue(e.Get("case_insensitive")) {
			this = exp.New(exp.Upper, "this", this)
			expr = exp.New(exp.Upper, "this", expr)
		}

		return g.funcSQL(funcName, this, expr)
	}
}

// dlhTimezoneData is ' '.join(sorted(sqlglot.time.TIMEZONES)) from the pinned
// upstream.
const dlhTimezoneData = "" +
	"africa/abidjan africa/accra africa/addis_ababa africa/algiers africa/asmara " +
	"africa/asmera africa/bamako africa/bangui africa/banjul africa/bissau " +
	"africa/blantyre africa/brazzaville africa/bujumbura africa/cairo " +
	"africa/casablanca africa/ceuta africa/conakry africa/dakar " +
	"africa/dar_es_salaam africa/djibouti africa/douala africa/el_aaiun " +
	"africa/freetown africa/gaborone africa/harare africa/johannesburg africa/juba " +
	"africa/kampala africa/khartoum africa/kigali africa/kinshasa africa/lagos " +
	"africa/libreville africa/lome africa/luanda africa/lubumbashi africa/lusaka " +
	"africa/malabo africa/maputo africa/maseru africa/mbabane africa/mogadishu " +
	"africa/monrovia africa/nairobi africa/ndjamena africa/niamey africa/nouakchott " +
	"africa/ouagadougou africa/porto-novo africa/sao_tome africa/timbuktu " +
	"africa/tripoli africa/tunis africa/windhoek america/adak america/anchorage " +
	"america/anguilla america/antigua america/araguaina " +
	"america/argentina/buenos_aires america/argentina/catamarca " +
	"america/argentina/comodrivadavia america/argentina/cordoba " +
	"america/argentina/jujuy america/argentina/la_rioja america/argentina/mendoza " +
	"america/argentina/rio_gallegos america/argentina/salta " +
	"america/argentina/san_juan america/argentina/san_luis " +
	"america/argentina/tucuman america/argentina/ushuaia america/aruba " +
	"america/asuncion america/atikokan america/atka america/bahia " +
	"america/bahia_banderas america/barbados america/belem america/belize " +
	"america/blanc-sablon america/boa_vista america/bogota america/boise " +
	"america/buenos_aires america/cambridge_bay america/campo_grande " +
	"america/cancun america/caracas america/catamarca america/cayenne " +
	"america/cayman america/chicago america/chihuahua america/ciudad_juarez " +
	"america/coral_harbour america/cordoba america/costa_rica america/creston " +
	"america/cuiaba america/curacao america/danmarkshavn america/dawson " +
	"america/dawson_creek america/denver america/detroit america/dominica " +
	"america/edmonton america/eirunepe america/el_salvador america/ensenada " +
	"america/fort_nelson america/fort_wayne america/fortaleza america/glace_bay " +
	"america/godthab america/goose_bay america/grand_turk america/grenada " +
	"america/guadeloupe america/guatemala america/guayaquil america/guyana " +
	"america/halifax america/havana america/hermosillo " +
	"america/indiana/indianapolis america/indiana/knox america/indiana/marengo " +
	"america/indiana/petersburg america/indiana/tell_city america/indiana/vevay " +
	"america/indiana/vincennes america/indiana/winamac america/indianapolis " +
	"america/inuvik america/iqaluit america/jamaica america/jujuy america/juneau " +
	"america/kentucky/louisville america/kentucky/monticello america/knox_in " +
	"america/kralendijk america/la_paz america/lima america/los_angeles " +
	"america/louisville america/lower_princes america/maceio america/managua " +
	"america/manaus america/marigot america/martinique america/matamoros " +
	"america/mazatlan america/mendoza america/menominee america/merida " +
	"america/metlakatla america/mexico_city america/miquelon america/moncton " +
	"america/monterrey america/montevideo america/montreal america/montserrat " +
	"america/nassau america/new_york america/nipigon america/nome " +
	"america/noronha america/north_dakota/beulah america/north_dakota/center " +
	"america/north_dakota/new_salem america/nuuk america/ojinaga america/panama " +
	"america/pangnirtung america/paramaribo america/phoenix " +
	"america/port-au-prince america/port_of_spain america/porto_acre " +
	"america/porto_velho america/puerto_rico america/punta_arenas " +
	"america/rainy_river america/rankin_inlet america/recife america/regina " +
	"america/resolute america/rio_branco america/rosario america/santa_isabel " +
	"america/santarem america/santiago america/santo_domingo america/sao_paulo " +
	"america/scoresbysund america/shiprock america/sitka america/st_barthelemy " +
	"america/st_johns america/st_kitts america/st_lucia america/st_thomas " +
	"america/st_vincent america/swift_current america/tegucigalpa america/thule " +
	"america/thunder_bay america/tijuana america/toronto america/tortola " +
	"america/vancouver america/virgin america/whitehorse america/winnipeg " +
	"america/yakutat america/yellowknife antarctica/casey antarctica/davis " +
	"antarctica/dumontdurville antarctica/macquarie antarctica/mawson " +
	"antarctica/mcmurdo antarctica/palmer antarctica/rothera " +
	"antarctica/south_pole antarctica/syowa antarctica/troll antarctica/vostok " +
	"arctic/longyearbyen asia/aden asia/almaty asia/amman asia/anadyr asia/aqtau " +
	"asia/aqtobe asia/ashgabat asia/ashkhabad asia/atyrau asia/baghdad " +
	"asia/bahrain asia/baku asia/bangkok asia/barnaul asia/beirut asia/bishkek " +
	"asia/brunei asia/calcutta asia/chita asia/choibalsan asia/chongqing " +
	"asia/chungking asia/colombo asia/dacca asia/damascus asia/dhaka asia/dili " +
	"asia/dubai asia/dushanbe asia/famagusta asia/gaza asia/harbin asia/hebron " +
	"asia/ho_chi_minh asia/hong_kong asia/hovd asia/irkutsk asia/istanbul " +
	"asia/jakarta asia/jayapura asia/jerusalem asia/kabul asia/kamchatka " +
	"asia/karachi asia/kashgar asia/kathmandu asia/katmandu asia/khandyga " +
	"asia/kolkata asia/krasnoyarsk asia/kuala_lumpur asia/kuching asia/kuwait " +
	"asia/macao asia/macau asia/magadan asia/makassar asia/manila asia/muscat " +
	"asia/nicosia asia/novokuznetsk asia/novosibirsk asia/omsk asia/oral " +
	"asia/phnom_penh asia/pontianak asia/pyongyang asia/qatar asia/qostanay " +
	"asia/qyzylorda asia/rangoon asia/riyadh asia/saigon asia/sakhalin " +
	"asia/samarkand asia/seoul asia/shanghai asia/singapore asia/srednekolymsk " +
	"asia/taipei asia/tashkent asia/tbilisi asia/tehran asia/tel_aviv " +
	"asia/thimbu asia/thimphu asia/tokyo asia/tomsk asia/ujung_pandang " +
	"asia/ulaanbaatar asia/ulan_bator asia/urumqi asia/ust-nera asia/vientiane " +
	"asia/vladivostok asia/yakutsk asia/yangon asia/yekaterinburg asia/yerevan " +
	"atlantic/azores atlantic/bermuda atlantic/canary atlantic/cape_verde " +
	"atlantic/faeroe atlantic/faroe atlantic/jan_mayen atlantic/madeira " +
	"atlantic/reykjavik atlantic/south_georgia atlantic/st_helena " +
	"atlantic/stanley australia/act australia/adelaide australia/brisbane " +
	"australia/broken_hill australia/canberra australia/currie australia/darwin " +
	"australia/eucla australia/hobart australia/lhi australia/lindeman " +
	"australia/lord_howe australia/melbourne australia/north australia/nsw " +
	"australia/perth australia/queensland australia/south australia/sydney " +
	"australia/tasmania australia/victoria australia/west australia/yancowinna " +
	"brazil/acre brazil/denoronha brazil/east brazil/west cet cst6cdt " +
	"canada/atlantic canada/central canada/eastern canada/mountain " +
	"canada/newfoundland canada/pacific canada/saskatchewan canada/yukon " +
	"chile/continental chile/easterisland cuba eet est est5edt egypt eire " +
	"etc/gmt etc/gmt+0 etc/gmt+1 etc/gmt+10 etc/gmt+11 etc/gmt+12 etc/gmt+2 " +
	"etc/gmt+3 etc/gmt+4 etc/gmt+5 etc/gmt+6 etc/gmt+7 etc/gmt+8 etc/gmt+9 " +
	"etc/gmt-0 etc/gmt-1 etc/gmt-10 etc/gmt-11 etc/gmt-12 etc/gmt-13 etc/gmt-14 " +
	"etc/gmt-2 etc/gmt-3 etc/gmt-4 etc/gmt-5 etc/gmt-6 etc/gmt-7 etc/gmt-8 " +
	"etc/gmt-9 etc/gmt0 etc/greenwich etc/uct etc/utc etc/universal etc/zulu " +
	"europe/amsterdam europe/andorra europe/astrakhan europe/athens " +
	"europe/belfast europe/belgrade europe/berlin europe/bratislava " +
	"europe/brussels europe/bucharest europe/budapest europe/busingen " +
	"europe/chisinau europe/copenhagen europe/dublin europe/gibraltar " +
	"europe/guernsey europe/helsinki europe/isle_of_man europe/istanbul " +
	"europe/jersey europe/kaliningrad europe/kiev europe/kirov europe/kyiv " +
	"europe/lisbon europe/ljubljana europe/london europe/luxembourg " +
	"europe/madrid europe/malta europe/mariehamn europe/minsk europe/monaco " +
	"europe/moscow europe/nicosia europe/oslo europe/paris europe/podgorica " +
	"europe/prague europe/riga europe/rome europe/samara europe/san_marino " +
	"europe/sarajevo europe/saratov europe/simferopol europe/skopje " +
	"europe/sofia europe/stockholm europe/tallinn europe/tirane europe/tiraspol " +
	"europe/ulyanovsk europe/uzhgorod europe/vaduz europe/vatican europe/vienna " +
	"europe/vilnius europe/volgograd europe/warsaw europe/zagreb " +
	"europe/zaporozhye europe/zurich gb gb-eire gmt gmt+0 gmt-0 gmt0 greenwich " +
	"hst hongkong iceland indian/antananarivo indian/chagos indian/christmas " +
	"indian/cocos indian/comoro indian/kerguelen indian/mahe indian/maldives " +
	"indian/mauritius indian/mayotte indian/reunion iran israel jamaica japan " +
	"kwajalein libya met mst mst7mdt mexico/bajanorte mexico/bajasur " +
	"mexico/general nz nz-chat navajo prc pst8pdt pacific/apia " +
	"pacific/auckland pacific/bougainville pacific/chatham pacific/chuuk " +
	"pacific/easter pacific/efate pacific/enderbury pacific/fakaofo " +
	"pacific/fiji pacific/funafuti pacific/galapagos pacific/gambier " +
	"pacific/guadalcanal pacific/guam pacific/honolulu pacific/johnston " +
	"pacific/kanton pacific/kiritimati pacific/kosrae pacific/kwajalein " +
	"pacific/majuro pacific/marquesas pacific/midway pacific/nauru " +
	"pacific/niue pacific/norfolk pacific/noumea pacific/pago_pago " +
	"pacific/palau pacific/pitcairn pacific/pohnpei pacific/ponape " +
	"pacific/port_moresby pacific/rarotonga pacific/saipan pacific/samoa " +
	"pacific/tahiti pacific/tarawa pacific/tongatapu pacific/truk " +
	"pacific/wake pacific/wallis pacific/yap poland portugal roc rok " +
	"singapore turkey uct us/alaska us/aleutian us/arizona us/central " +
	"us/east-indiana us/eastern us/hawaii us/indiana-starke us/michigan " +
	"us/mountain us/pacific us/samoa utc universal w-su wet zulu"
