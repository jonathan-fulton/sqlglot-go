// Port of sqlglot/generators/duckdb.py (DuckDBGenerator). All class-level
// data (TYPE_MAPPING, RESERVED_KEYWORDS, PROPERTIES_LOCATION, ...) is
// generated in settings_gen.go; only the TRANSFORMS lambdas and the _sql
// method overrides live here.
//
// Known deviations (framework limitations, mirrored from sibling helpers):
//   - dialect version settings ("duckdb, version=1.0") are not supported; the
//     version-gated branches (countif_sql, bracket_sql) use the default
//     ("latest") behavior.
//   - optimizer.annotate_types is not ported; where Python annotates on the
//     fly, only literal/cast-derived types are inferred (duckdbExprType).
//   - exp.maybe_parse templates are embedded as their duckdb-rendered
//     single-line SQL (computed from the pinned upstream); under Pretty the
//     template interiors stay single-line, unlike Python.

package generator

import (
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"github.com/jonathanfulton/sqlglot-go/exp"
	"github.com/jonathanfulton/sqlglot-go/transforms"
)

// Regex to detect time zones in timestamps of the form [+|-]TT[:tt]
// The pattern matches timezone offsets that appear after the time portion
var duckdbTimezonePattern = regexp.MustCompile(`:\d{2}.*?[+\-]\d{2}(?::\d{2})?`)

// Characters that must be escaped when building regex expressions in INITCAP
// (insertion-ordered, mirroring the Python dict).
var duckdbRegexEscapeReplacements = []struct{ raw, escaped string }{
	{"\\", "\\\\"},
	{"-", `\-`},
	{"^", `\^`},
	{"[", `\[`},
	{"]", `\]`},
}

func duckdbRegexEscapeChar(ch string) string {
	for _, r := range duckdbRegexEscapeReplacements {
		if r.raw == ch {
			return r.escaped
		}
	}
	return ch
}

// Used in RANDSTR transpilation
const duckdbRandstrCharPool = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
const duckdbRandstrSeed = "123456"

// Whitespace control characters that DuckDB must process with `CHR({val})` calls
var duckdbWsControlCharsToDuck = map[rune]int{
	'\u000b': 11,
	'\u001c': 28,
	'\u001d': 29,
	'\u001e': 30,
	'\u001f': 31,
}

// Days of week to ISO 8601 day-of-week numbers (insertion-ordered)
var duckdbWeekStartDayToDow = []struct {
	day string
	dow int
}{
	{"MONDAY", 1},
	{"TUESDAY", 2},
	{"WEDNESDAY", 3},
	{"THURSDAY", 4},
	{"FRIDAY", 5},
	{"SATURDAY", 6},
	{"SUNDAY", 7},
}

func duckdbWeekStartDow(day string) (int, bool) {
	for _, e := range duckdbWeekStartDayToDow {
		if e.day == day {
			return e.dow, true
		}
	}
	return 0, false
}

var duckdbMaxBitPosition = dlhNum("32768")

// cs/as/ps are Snowflake defaults; DuckDB already behaves the same way, so they are safe to drop.
// Note: "as" is also a reserved keyword in DuckDB, making it impossible to pass through.
var duckdbSnowflakeCollationDefaults = map[string]bool{"cs": true, "as": true, "ps": true}
var duckdbSnowflakeCollationUnsupported = map[string]bool{
	"ci": true, "ai": true, "upper": true, "lower": true, "utf8": true, "bin": true,
	"pi": true, "fl": true, "fu": true, "trim": true, "ltrim": true, "rtrim": true,
}

// Window functions that support IGNORE/RESPECT NULLS in DuckDB
var duckdbIgnoreRespectNullsWindowFunctions = []exp.Kind{
	exp.FirstValue, exp.Lag, exp.LastValue, exp.Lead, exp.NthValue,
}

// SEQ function constants
var duckdbSeqRestricted = []exp.Kind{exp.Where, exp.Having, exp.AggFunc, exp.Order, exp.Select}

// Maps SEQ expression types to their byte width (suffix indicates bytes: SEQ1=1, SEQ2=2, etc.)
var duckdbSeqByteWidth = map[exp.Kind]int{exp.Seq1: 1, exp.Seq2: 2, exp.Seq4: 4, exp.Seq8: 8}

// duckdbDataTypeFromStr hand-builds the few DataType.from_str shapes used in
// this file.
func duckdbArrayOf(inner *exp.Expression) *exp.Expression {
	return exp.New(exp.DataType, "this", exp.DTypeARRAY, "expressions", []any{inner}, "nested", true)
}

// ---- local AST-builder helpers (Python exp.* conveniences) ----

// exp.case(this?)
func duckdbCase(this any) *exp.Expression {
	if this == nil {
		return exp.New(exp.Case)
	}
	return exp.New(exp.Case, "this", this)
}

// Case.when(condition, then) — copy semantics don't matter for the
// generation-only chains in this file.
func duckdbWhen(c *exp.Expression, condition, then any) *exp.Expression {
	c.Append("ifs", exp.New(exp.If, "this", condition, "true", then))
	return c
}

// Case.else_(condition)
func duckdbElse(c *exp.Expression, value any) *exp.Expression {
	c.Set("default", value)
	return c
}

// exp.and_/or_ with wrap=False
func duckdbCombineNoWrap(op exp.Kind, copy bool, exprs ...*exp.Expression) *exp.Expression {
	conds := make([]*exp.Expression, len(exprs))
	for i, x := range exprs {
		if copy {
			conds[i] = x.Copy()
		} else {
			conds[i] = x
		}
	}
	this := conds[0]
	for _, x := range conds[1:] {
		this = exp.New(op, "this", this, "expression", x)
	}
	return this
}

// expression.is_(exp.null()) — Python Condition.is_ copies the receiver.
func duckdbIsNull(e *exp.Expression) *exp.Expression {
	return f4Binop(exp.Is, e, exp.NewNull())
}

// duckdbExprType mirrors what expression.type / is_type can know without the
// optimizer: an already-annotated type, a cast's target type, or (for the
// duckdbAnnotatedType variant, used where Python calls annotate_types) the
// type inferred for a bare literal.
func duckdbExprType(e *exp.Expression) exp.DType {
	if e == nil {
		return ""
	}
	if t := e.Type(); t != nil {
		if dt, ok := t.Get("this").(exp.DType); ok {
			return dt
		}
	}
	if e.Is(exp.Cast) {
		if to := e.GetExpr("to"); to != nil {
			if dt, ok := to.Get("this").(exp.DType); ok {
				return dt
			}
		}
	}
	if e.Is(exp.DataType) {
		if dt, ok := e.Get("this").(exp.DType); ok {
			return dt
		}
	}
	return ""
}

func duckdbAnnotatedType(e *exp.Expression) exp.DType {
	if dt := duckdbExprType(e); dt != "" {
		return dt
	}
	if e != nil && e.IsExactly(exp.Literal) {
		if e.GetBool("is_string") {
			return exp.DTypeVARCHAR
		}
		if _, err := strconv.ParseInt(e.Name(), 10, 64); err == nil {
			return exp.DTypeINT
		}
		return exp.DTypeDOUBLE
	}
	return ""
}

func duckdbIsType(e *exp.Expression, dtypes ...exp.DType) bool {
	dt := duckdbExprType(e)
	for _, d := range dtypes {
		if dt == d {
			return true
		}
	}
	return false
}

func duckdbAnnotatedIsType(e *exp.Expression, dtypes ...exp.DType) bool {
	dt := duckdbAnnotatedType(e)
	for _, d := range dtypes {
		if dt == d {
			return true
		}
	}
	return false
}

// exp.DataType type groups (expressions/datatype.py)
var duckdbTextTypes = []exp.DType{
	exp.DTypeCHAR, exp.DTypeNAME, exp.DTypeNCHAR, exp.DTypeNVARCHAR, exp.DTypeTEXT, exp.DTypeVARCHAR,
}

var duckdbRealTypes = []exp.DType{
	exp.DTypeBIGDECIMAL, exp.DTypeDECFLOAT, exp.DTypeDECIMAL, exp.DTypeDECIMAL128,
	exp.DTypeDECIMAL256, exp.DTypeDECIMAL32, exp.DTypeDECIMAL64, exp.DTypeDOUBLE,
	exp.DTypeFLOAT, exp.DTypeMONEY, exp.DTypeSMALLMONEY, exp.DTypeUDECIMAL, exp.DTypeUDOUBLE,
}

var duckdbFloatTypes = []exp.DType{exp.DTypeDOUBLE, exp.DTypeFLOAT}

var duckdbIntegerTypes = []exp.DType{
	exp.DTypeBIGINT, exp.DTypeBIT, exp.DTypeINT, exp.DTypeINT128, exp.DTypeINT256,
	exp.DTypeMEDIUMINT, exp.DTypeSMALLINT, exp.DTypeTINYINT, exp.DTypeUBIGINT,
	exp.DTypeUINT, exp.DTypeUINT128, exp.DTypeUINT256, exp.DTypeUMEDIUMINT,
	exp.DTypeUSMALLINT, exp.DTypeUTINYINT,
}

var duckdbTemporalTypes = []exp.DType{
	exp.DTypeDATE, exp.DTypeDATE32, exp.DTypeDATETIME, exp.DTypeDATETIME2,
	exp.DTypeDATETIME64, exp.DTypeSMALLDATETIME, exp.DTypeTIME, exp.DTypeTIMESTAMP,
	exp.DTypeTIMESTAMPLTZ, exp.DTypeTIMESTAMPNTZ, exp.DTypeTIMESTAMPTZ,
	exp.DTypeTIMESTAMP_MS, exp.DTypeTIMESTAMP_NS, exp.DTypeTIMESTAMP_S, exp.DTypeTIMETZ,
}

// helper.is_date_unit
var duckdbDateUnits = map[string]bool{
	"day": true, "week": true, "month": true, "quarter": true, "year": true, "year_month": true,
}

func duckdbIsDateUnit(e *exp.Expression) bool {
	return e != nil && duckdbDateUnits[strings.ToLower(e.Name())]
}

// is_date_unit applied to a possibly-string unit (unit_to_str result)
func duckdbIsDateUnitAny(v any) bool {
	if e, ok := v.(*exp.Expression); ok {
		return duckdbIsDateUnit(e)
	}
	return false
}

// Python Literal scale comparison (scale == exp.UnixToTime.MILLIS, ...)
func duckdbScaleIs(scale *exp.Expression, n string) bool {
	return scale != nil && scale.IsExactly(exp.Literal) && !scale.IsString() && scale.Name() == n
}

// preprocessThen mirrors transforms.preprocess: apply the AST transforms
// (routing UnsupportedError through unsupported), then dispatch through the
// given base generator (Python's `generator=` kwarg / `<key>_sql` lookup).
func preprocessThen(base handler, fns ...transforms.Transform) handler {
	return func(g *Generator, e *exp.Expression) string {
		kind := e.Kind()
		func() {
			defer func() {
				if r := recover(); r != nil {
					if uerr, ok := r.(*transforms.UnsupportedError); ok {
						g.unsupported(uerr.Message)
						return
					}
					panic(r)
				}
			}()
			e = transforms.Preprocess(fns...)(e)
		}()
		if e.Kind() == kind {
			return base(g, e)
		}
		return g.sql(e)
	}
}

// ---- module-level helpers, in generators/duckdb.py source order ----

// _apply_base64_alphabet_replacements
func duckdbApplyBase64AlphabetReplacements(result *exp.Expression, alphabet *exp.Expression, reverse bool) *exp.Expression {
	if alphabet.Is(exp.Literal) && alphabet.IsString() {
		defaults := "+/="
		chars := alphabet.GetString("this")
		for i, defaultChar := range strings.Split(defaults, "") {
			if i >= len([]rune(chars)) {
				break
			}
			newChar := string([]rune(chars)[i])
			if newChar != defaultChar {
				find, replace := defaultChar, newChar
				if reverse {
					find, replace = newChar, defaultChar
				}
				result = exp.New(exp.Replace,
					"this", result,
					"expression", dlhStr(find),
					"replacement", dlhStr(replace),
				)
			}
		}
	}
	return result
}

// _base64_decode_sql
func duckdbBase64DecodeSQL(g *Generator, e *exp.Expression, toString bool) string {
	inputExpr := e.This()
	alphabet := e.GetExpr("alphabet")

	// Handle custom alphabet by replacing non-standard chars with standard ones
	inputExpr = duckdbApplyBase64AlphabetReplacements(inputExpr, alphabet, true)

	// FROM_BASE64 returns BLOB
	inputExpr = exp.New(exp.FromBase64, "this", inputExpr)

	if toString {
		inputExpr = exp.New(exp.Decode, "this", inputExpr)
	}

	return g.sql(inputExpr)
}

// _last_day_sql
func duckdbLastDaySQL(g *Generator, e *exp.Expression) string {
	dateExpr := e.This()
	unit := e.Text("unit")

	if unit == "" || strings.ToUpper(unit) == "MONTH" {
		// Default behavior - use DuckDB's native LAST_DAY
		return g.funcSQL("LAST_DAY", dateExpr)
	}

	switch strings.ToUpper(unit) {
	case "YEAR":
		// Last day of year: December 31st of the same year
		yearExpr := duckdbFuncExtract("YEAR", dateExpr)
		makeDateExpr := exp.New(exp.Anonymous, "this", "MAKE_DATE",
			"expressions", []any{yearExpr, dlhNum("12"), dlhNum("31")})
		return g.sql(makeDateExpr)
	case "QUARTER":
		// Last day of quarter
		yearExpr := duckdbFuncExtract("YEAR", dateExpr)
		quarterExpr := duckdbFuncExtract("QUARTER", dateExpr)

		// Calculate last month of quarter: quarter * 3. Quarter can be 1 to 4
		lastMonthExpr := exp.New(exp.Mul, "this", quarterExpr, "expression", dlhNum("3"))
		firstDayLastMonthExpr := exp.New(exp.Anonymous, "this", "MAKE_DATE",
			"expressions", []any{yearExpr.Copy(), lastMonthExpr, dlhNum("1")})

		// Last day of the last month of the quarter
		lastDayExpr := exp.New(exp.Anonymous, "this", "LAST_DAY", "expressions", []any{firstDayLastMonthExpr})
		return g.sql(lastDayExpr)
	case "WEEK":
		// DuckDB DAYOFWEEK: Sunday=0, Monday=1, ..., Saturday=6
		dow := duckdbFuncExtract("DAYOFWEEK", dateExpr)
		// Days to the last day of week: (7 - dayofweek) % 7, assuming the last day of week is Sunday (Snowflake)
		daysToSundayExpr := exp.New(exp.Mod,
			"this", exp.New(exp.Paren, "this", exp.New(exp.Sub, "this", dlhNum("7"), "expression", dow)),
			"expression", dlhNum("7"),
		)
		intervalExpr := exp.New(exp.Interval, "this", daysToSundayExpr, "unit", exp.NewVar("DAY"))
		addExpr := exp.New(exp.Add, "this", dateExpr, "expression", intervalExpr)
		castExpr := dlhCastType(addExpr, exp.DTypeDATE, f3BaseTypeMapping, true)
		return g.sql(castExpr)
	}

	g.unsupported(fmt.Sprintf("Unsupported date part '%s' in LAST_DAY function", unit))
	return g.functionFallbackSQL(e)
}

// exp.func("EXTRACT", part, value): EXTRACT resolves to exp.Extract with a
// column for the bare part name (exp.func parses "YEAR" into a column).
func duckdbFuncExtract(part string, value *exp.Expression) *exp.Expression {
	return exp.FromArgList(exp.Extract, []any{
		exp.New(exp.Column, "this", exp.ToIdentifier(part, nil)), value,
	})
}

// _is_nanosecond_unit
func duckdbIsNanosecondUnit(unit *exp.Expression) bool {
	return unit.IsExactly(exp.Var, exp.Literal) && strings.ToUpper(unit.Name()) == "NANOSECOND"
}

// _handle_nanosecond_diff
func duckdbHandleNanosecondDiff(g *Generator, endTime, startTime *exp.Expression) string {
	endNs := dlhCastType(endTime, exp.DTypeTIMESTAMP_NS, f3BaseTypeMapping, true)
	startNs := dlhCastType(startTime, exp.DTypeTIMESTAMP_NS, f3BaseTypeMapping, true)

	// Build expression tree: EPOCH_NS(end) - EPOCH_NS(start)
	return g.sql(exp.New(exp.Sub,
		"this", exp.New(exp.Anonymous, "this", "EPOCH_NS", "expressions", []any{endNs}),
		"expression", exp.New(exp.Anonymous, "this", "EPOCH_NS", "expressions", []any{startNs}),
	))
}

// _to_boolean_sql
func duckdbToBooleanSQL(g *Generator, e *exp.Expression) string {
	arg := e.This()
	isSafe := truthyValue(e.Get("safe"))

	baseCaseExpr := duckdbWhen(duckdbWhen(duckdbCase(nil),
		// Handle 'on' -> TRUE (case insensitive)
		f4Binop(exp.EQ,
			exp.New(exp.Upper, "this", dlhCastType(arg, exp.DTypeVARCHAR, f3BaseTypeMapping, true)),
			dlhStr("ON")),
		exp.NewTrue()),
		// Handle 'off' -> FALSE (case insensitive)
		f4Binop(exp.EQ,
			exp.New(exp.Upper, "this", dlhCastType(arg, exp.DTypeVARCHAR, f3BaseTypeMapping, true)),
			dlhStr("OFF")),
		exp.NewFalse())

	var caseExpr *exp.Expression
	if isSafe {
		// TRY_TO_BOOLEAN: handle 'on'/'off' and use TRY_CAST for everything else
		caseExpr = duckdbElse(baseCaseExpr, exp.New(exp.Anonymous, "this", "TRY_CAST",
			"expressions", []any{arg, dlhDataType(exp.DTypeBOOLEAN)}))
	} else {
		// TO_BOOLEAN: handle NaN/INF errors, 'on'/'off', and use regular CAST
		castToReal := exp.New(exp.Anonymous, "this", "TRY_CAST",
			"expressions", []any{arg, dlhDataType(exp.DTypeFLOAT)})

		// Check for NaN and INF values
		nanInfCheck := exp.New(exp.Or,
			"this", exp.New(exp.IsNan, "this", castToReal),
			"expression", exp.New(exp.IsInf, "this", castToReal),
		)

		caseExpr = duckdbElse(duckdbWhen(baseCaseExpr,
			nanInfCheck,
			exp.New(exp.Anonymous, "this", "ERROR", "expressions", []any{
				dlhStr("TO_BOOLEAN: Non-numeric values NaN and INF are not supported"),
			}),
		), dlhCastType(arg, exp.DTypeBOOLEAN, f3BaseTypeMapping, true))
	}

	return g.sql(caseExpr)
}

// _date_sql: BigQuery -> DuckDB conversion for the DATE function
func duckdbDateSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	zone := g.sql(e, "zone")

	if zone != "" {
		// BigQuery considers "this" at UTC, converts it to the specified
		// time zone and then keeps only the DATE part
		// To micmic that, we:
		//   (1) Cast to TIMESTAMP to remove DuckDB's local tz
		//   (2) Apply consecutive AtTimeZone calls for UTC -> zone conversion
		this = dlhCastType(this, exp.DTypeTIMESTAMP, f3BaseTypeMapping, true)
		atUtc := exp.New(exp.AtTimeZone, "this", this, "zone", dlhStr("UTC"))
		this = exp.New(exp.AtTimeZone, "this", atUtc, "zone", zone)
	}

	return g.sql(dlhCastType(this, exp.DTypeDATE, f3BaseTypeMapping, true))
}

// _timediff_sql: BigQuery -> DuckDB conversion for the TIME_DIFF function
func duckdbTimediffSQL(g *Generator, e *exp.Expression) string {
	unit := e.GetExpr("unit")

	if duckdbIsNanosecondUnit(unit) {
		return duckdbHandleNanosecondDiff(g, e.Expr(), e.This())
	}

	this := dlhCastType(e.This(), exp.DTypeTIME, f3BaseTypeMapping, true)
	expr := dlhCastType(e.Expr(), exp.DTypeTIME, f3BaseTypeMapping, true)

	// Although the 2 dialects share similar signatures, BQ seems to inverse
	// the sign of the result so the start/end time operands are flipped
	return g.funcSQL("DATE_DIFF", unitToStr(e, "DAY"), expr, this)
}

// _date_delta_to_binary_interval_op (DuckDB override of the dialect helper)
func duckdbDateDeltaToBinaryIntervalOp(cast bool) handler {
	baseImpl := dateDeltaToBinaryIntervalOp(cast)

	return func(g *Generator, e *exp.Expression) string {
		unit := e.GetExpr("unit")
		intervalValue := e.Expr()

		// Handle NANOSECOND unit (DuckDB doesn't support INTERVAL ... NANOSECOND)
		if duckdbIsNanosecondUnit(unit) {
			if intervalValue.Is(exp.Interval) {
				intervalValue = intervalValue.This()
			}

			timestampNs := dlhCastType(e.This(), exp.DTypeTIMESTAMP_NS, f3BaseTypeMapping, true)

			return g.sql(exp.New(exp.Anonymous, "this", "MAKE_TIMESTAMP_NS", "expressions", []any{
				exp.New(exp.Add,
					"this", exp.New(exp.Anonymous, "this", "EPOCH_NS", "expressions", []any{timestampNs}),
					"expression", intervalValue),
			}))
		}

		// Handle float/decimal interval values as duckDB INTERVAL requires integer expressions
		if intervalValue == nil || intervalValue.Is(exp.Interval) {
			return baseImpl(g, e)
		}

		if duckdbIsType(intervalValue, duckdbRealTypes...) {
			e.Set("expression", dlhCastType(
				exp.FromArgList(exp.Round, []any{intervalValue}),
				exp.DTypeINT, f3BaseTypeMapping, true))
		}

		return baseImpl(g, e)
	}
}

// _array_insert_sql
func duckdbArrayInsertSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	position := e.GetExpr("position")
	element := e.Expr()
	elementArray := exp.New(exp.Array, "expressions", []any{element})
	indexOffset := 0
	if n, ok := f2Int(e.Get("offset")); ok {
		indexOffset = n
	}

	if position == nil || !f4IsInt(position) {
		g.unsupported("ARRAY_INSERT can only be transpiled with a literal position")
		return g.funcSQL("ARRAY_INSERT", this, position, element)
	}

	posValue := dlhIntLiteralValue(position)

	// Normalize one-based indexing to zero-based for slice calculations
	if posValue > 0 {
		posValue = posValue - indexOffset
	} else if posValue < 0 {
		posValue = posValue + indexOffset
	}

	var concatExprs []any
	if posValue == 0 {
		// insert at beginning
		concatExprs = []any{elementArray, this}
	} else if posValue > 0 {
		// Positive position: LIST_CONCAT(arr[1:pos], [elem], arr[pos+1:])
		// 0-based -> DuckDB 1-based slicing
		sliceStart := exp.New(exp.Bracket, "this", this, "expressions", []any{
			exp.New(exp.Slice, "this", dlhNum("1"), "expression", dlhNum(strconv.Itoa(posValue))),
		})
		sliceEnd := exp.New(exp.Bracket, "this", this, "expressions", []any{
			exp.New(exp.Slice, "this", dlhNum(strconv.Itoa(posValue+1))),
		})
		concatExprs = []any{sliceStart, elementArray, sliceEnd}
	} else {
		// Negative position: arr[1:LEN(arr)+pos], [elem], arr[LEN(arr)+pos+1:]
		arrLen := exp.New(exp.Length, "this", this)

		sliceEndPos := f4Binop(exp.Add, arrLen, dlhNum(strconv.Itoa(posValue)))
		sliceStartPos := f4Binop(exp.Add, sliceEndPos, dlhNum("1"))

		sliceStart := exp.New(exp.Bracket, "this", this, "expressions", []any{
			exp.New(exp.Slice, "this", dlhNum("1"), "expression", sliceEndPos),
		})
		sliceEnd := exp.New(exp.Bracket, "this", this, "expressions", []any{
			exp.New(exp.Slice, "this", sliceStartPos),
		})
		concatExprs = []any{sliceStart, elementArray, sliceEnd}
	}

	// All dialects that support ARRAY_INSERT propagate NULLs (Snowflake/Spark/Databricks)
	// Wrap in CASE WHEN array IS NULL THEN NULL ELSE func_expr END
	return g.sql(exp.New(exp.If,
		"this", exp.New(exp.Is, "this", this, "expression", exp.NewNull()),
		"true", exp.NewNull(),
		"false", g.funcSQL("LIST_CONCAT", concatExprs...),
	))
}

// _array_remove_at_sql
func duckdbArrayRemoveAtSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	position := e.GetExpr("position")

	if position == nil || !f4IsInt(position) {
		g.unsupported("ARRAY_REMOVE_AT can only be transpiled with a literal position")
		return g.funcSQL("ARRAY_REMOVE_AT", this, position)
	}

	posValue := dlhIntLiteralValue(position)

	var resultExpr any
	if posValue == 0 {
		// Remove first element: arr[2:]
		resultExpr = exp.New(exp.Bracket, "this", this, "expressions", []any{
			exp.New(exp.Slice, "this", dlhNum("2")),
		})
	} else if posValue > 0 {
		// Remove at positive position: LIST_CONCAT(arr[1:pos], arr[pos+2:])
		leftSlice := exp.New(exp.Bracket, "this", this, "expressions", []any{
			exp.New(exp.Slice, "this", dlhNum("1"), "expression", dlhNum(strconv.Itoa(posValue))),
		})
		rightSlice := exp.New(exp.Bracket, "this", this, "expressions", []any{
			exp.New(exp.Slice, "this", dlhNum(strconv.Itoa(posValue+2))),
		})
		resultExpr = g.funcSQL("LIST_CONCAT", leftSlice, rightSlice)
	} else if posValue == -1 {
		// Remove last element: arr[1:LEN(arr)-1]
		arrLen := exp.New(exp.Length, "this", this)
		sliceEnd := f4Binop(exp.Add, arrLen, dlhNum("-1"))
		resultExpr = exp.New(exp.Bracket, "this", this, "expressions", []any{
			exp.New(exp.Slice, "this", dlhNum("1"), "expression", sliceEnd),
		})
	} else {
		// Remove at negative position: LIST_CONCAT(arr[1:LEN(arr)+pos], arr[LEN(arr)+pos+2:])
		arrLen := exp.New(exp.Length, "this", this)
		sliceEndPos := f4Binop(exp.Add, arrLen, dlhNum(strconv.Itoa(posValue)))
		sliceStartPos := f4Binop(exp.Add, sliceEndPos, dlhNum("2"))

		leftSlice := exp.New(exp.Bracket, "this", this, "expressions", []any{
			exp.New(exp.Slice, "this", dlhNum("1"), "expression", sliceEndPos),
		})
		rightSlice := exp.New(exp.Bracket, "this", this, "expressions", []any{
			exp.New(exp.Slice, "this", sliceStartPos),
		})
		resultExpr = g.funcSQL("LIST_CONCAT", leftSlice, rightSlice)
	}

	// Snowflake ARRAY_FUNCS_PROPAGATES_NULLS=True, so wrap in NULL check
	return g.sql(exp.New(exp.If,
		"this", exp.New(exp.Is, "this", this, "expression", exp.NewNull()),
		"true", exp.NewNull(),
		"false", resultExpr,
	))
}

// _array_sort_sql (@unsupported_args(("expression", ...)))
func duckdbArraySortSQL(g *Generator, e *exp.Expression) string {
	g.f3UnsupportedArgs(e, "expression=DuckDB's ARRAY_SORT does not support a comparator.")
	return g.funcSQL("ARRAY_SORT", e.Get("this"))
}

// _array_contains_sql
func duckdbArrayContainsSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	expr := e.Expr()

	fn := g.funcSQL("ARRAY_CONTAINS", this, expr)

	if truthyValue(e.Get("check_null")) {
		checkNullInArray := exp.New(exp.Nullif,
			"this", exp.New(exp.NEQ,
				"this", exp.New(exp.ArraySize, "this", this),
				"expression", exp.New(exp.Anonymous, "this", "LIST_COUNT", "expressions", []any{this})),
			"expression", exp.NewFalse(),
		)
		return g.sql(exp.New(exp.If, "this", duckdbIsNull(expr), "true", checkNullInArray, "false", fn))
	}

	return fn
}

// _array_overlaps_sql
func duckdbArrayOverlapsSQL(g *Generator, e *exp.Expression) string {
	if !truthyValue(e.Get("null_safe")) {
		return g.binary(e, "&&")
	}

	arr1 := e.This()
	arr2 := e.Expr()

	checkNulls := f4And(false,
		exp.New(exp.NEQ,
			"this", exp.New(exp.ArraySize, "this", arr1.Copy()),
			"expression", exp.New(exp.Anonymous, "this", "LIST_COUNT", "expressions", []any{arr1.Copy()})),
		exp.New(exp.NEQ,
			"this", exp.New(exp.ArraySize, "this", arr2.Copy()),
			"expression", exp.New(exp.Anonymous, "this", "LIST_COUNT", "expressions", []any{arr2.Copy()})),
	)

	overlap := exp.New(exp.ArrayOverlaps, "this", arr1.Copy(), "expression", arr2.Copy())

	return g.sql(duckdbCombineNoWrap(exp.Or, false,
		f4Paren(overlap, false),
		f4Paren(checkNulls, false),
	))
}

// _struct_sql
func duckdbStructSQL(g *Generator, e *exp.Expression) string {
	ancestorCast := e.FindAncestor(exp.Cast, exp.Select)
	if ancestorCast.Is(exp.Select) {
		ancestorCast = nil
	}

	// Empty struct cast works with MAP() since DuckDB can't parse {}
	if len(e.GetList("expressions")) == 0 {
		if ancestorCast.Is(exp.Cast) && duckdbIsType(ancestorCast.GetExpr("to"), exp.DTypeMAP) {
			return "MAP()"
		}
	}

	var args []string

	// BigQuery allows inline construction such as "STRUCT<a STRING, b INTEGER>('str', 1)" which is
	// canonicalized to "ROW('str', 1) AS STRUCT(a TEXT, b INT)" in DuckDB
	// The transformation to ROW will take place if:
	//  1. The STRUCT itself does not have proper fields (key := value) as a "proper" STRUCT would
	//  2. A cast to STRUCT / ARRAY of STRUCTs is found
	isBqInlineStruct := false
	if e.Find(exp.PropertyEQ) == nil && ancestorCast != nil {
		for _, castedType := range ancestorCast.FindAll(exp.DataType) {
			if dt, ok := castedType.Get("this").(exp.DType); ok && dt == exp.DTypeSTRUCT {
				isBqInlineStruct = true
				break
			}
		}
	}

	for i, expr := range e.Expressions() {
		isPropertyEq := expr.Is(exp.PropertyEQ)
		this := expr.This()
		value := expr
		if isPropertyEq {
			value = expr.Expr()
		}

		if isBqInlineStruct {
			args = append(args, g.sql(value))
		} else {
			var key string
			if this.Is(exp.Identifier) {
				key = g.sql(dlhStr(expr.Name()))
			} else if isPropertyEq {
				key = g.sql(this)
			} else {
				key = g.sql(dlhStr(fmt.Sprintf("_%d", i)))
			}

			args = append(args, key+": "+g.sql(value))
		}
	}

	csvArgs := strings.Join(args, ", ")

	if isBqInlineStruct {
		return "ROW(" + csvArgs + ")"
	}
	return "{" + csvArgs + "}"
}

// _datatype_sql
func duckdbDatatypeSQL(g *Generator, e *exp.Expression) string {
	dt, _ := e.Get("this").(exp.DType)
	if dt == exp.DTypeARRAY {
		return g.expressions(e, exprsOpts{Flat: true}) + "[" + g.expressions(e, exprsOpts{Key: "values", Flat: true}) + "]"
	}

	// Modifiers are not supported for TIME, [TIME | TIMESTAMP] WITH TIME ZONE
	if dt == exp.DTypeTIME || dt == exp.DTypeTIMETZ || dt == exp.DTypeTIMESTAMPTZ {
		return string(dt)
	}

	return g.datatypeSQL(e)
}

// _json_format_sql
func duckdbJSONFormatSQL(g *Generator, e *exp.Expression) string {
	sql := g.funcSQL("TO_JSON", e.Get("this"), e.Get("options"))
	return "CAST(" + sql + " AS TEXT)"
}

// _SEQ_BASE: maybe_parse("(ROW_NUMBER() OVER (ORDER BY 1) - 1)")
func duckdbSeqBase() *exp.Expression {
	window := exp.New(exp.Window,
		"this", exp.New(exp.RowNumber),
		"order", exp.New(exp.Order, "expressions", []any{
			exp.New(exp.Ordered, "this", dlhNum("1"), "nulls_first", true),
		}),
	)
	return exp.New(exp.Paren, "this", exp.New(exp.Sub, "this", window, "expression", dlhNum("1")))
}

func duckdbPow2(bits int) *exp.Expression {
	v := new(big.Int).Lsh(big.NewInt(1), uint(bits))
	return dlhNum(v.String())
}

// _build_seq_expression
func duckdbBuildSeqExpression(base *exp.Expression, byteWidth int, signed bool) *exp.Expression {
	bits := byteWidth * 8
	maxVal := duckdbPow2(bits)

	mod := func() *exp.Expression {
		return exp.New(exp.Mod, "this", base.Copy(), "expression", maxVal.Copy())
	}

	if signed {
		half := duckdbPow2(bits - 1)
		// (CASE WHEN :base % :max_val >= :half THEN :base % :max_val - :max_val ELSE :base % :max_val END)
		caseExpr := exp.New(exp.Case,
			"ifs", []any{exp.New(exp.If,
				"this", exp.New(exp.GTE, "this", mod(), "expression", half),
				"true", exp.New(exp.Sub, "this", mod(), "expression", maxVal.Copy()),
			)},
			"default", mod(),
		)
		return exp.New(exp.Paren, "this", caseExpr)
	}
	// :base % :max_val
	return mod()
}

// _seq_to_range_in_generator
func duckdbSeqToRangeInGenerator(expression *exp.Expression) *exp.Expression {
	if !expression.Is(exp.Select) {
		return expression
	}

	from := expression.GetExpr("from_")
	if from == nil || !from.This().Is(exp.TableFromRows) || !from.This().This().Is(exp.Generator) {
		return expression
	}

	return expression.Transform(func(node *exp.Expression) *exp.Expression {
		if node.Is(exp.Seq1, exp.Seq2, exp.Seq4, exp.Seq8) {
			byteWidth := duckdbSeqByteWidth[node.Kind()]
			rangeCol := exp.New(exp.Column, "this", exp.ToIdentifier("range", nil))
			return duckdbBuildSeqExpression(rangeCol, byteWidth, node.Name() == "1")
		}
		return node
	}, false)
}

// _seq_sql
func duckdbSeqSQL(g *Generator, e *exp.Expression, byteWidth int) string {
	// Warn if SEQ is in a restricted context (Select stops search at current scope)
	ancestor := e.FindAncestor(duckdbSeqRestricted...)
	if ancestor != nil &&
		(!ancestor.Is(exp.Order, exp.Select) ||
			(ancestor.Is(exp.Order) && ancestor.Parent().Is(exp.Window))) {
		g.unsupported("SEQ in restricted context is not supported - use CTE or subquery")
	}

	result := duckdbBuildSeqExpression(duckdbSeqBase(), byteWidth, e.Name() == "1")
	return g.sql(result)
}

// _unix_to_time_sql
func duckdbUnixToTimeSQL(g *Generator, e *exp.Expression) string {
	scale := e.GetExpr("scale")
	timestamp := e.This()
	targetType := e.GetExpr("target_type")

	// Check if we need NTZ (naive timestamp in UTC)
	isNtz := false
	if targetType != nil {
		if dt, ok := targetType.Get("this").(exp.DType); ok {
			isNtz = dt == exp.DTypeTIMESTAMP || dt == exp.DTypeTIMESTAMPNTZ
		}
	}

	if duckdbScaleIs(scale, "3") { // exp.UnixToTime.MILLIS
		// EPOCH_MS already returns TIMESTAMP (naive, UTC)
		return g.funcSQL("EPOCH_MS", timestamp)
	}
	if duckdbScaleIs(scale, "6") { // exp.UnixToTime.MICROS
		// MAKE_TIMESTAMP already returns TIMESTAMP (naive, UTC)
		return g.funcSQL("MAKE_TIMESTAMP", timestamp)
	}

	// Other scales: divide and use TO_TIMESTAMP
	if scale != nil && !duckdbScaleIs(scale, "0") { // exp.UnixToTime.SECONDS
		timestamp = exp.New(exp.Div,
			"this", timestamp,
			"expression", exp.FromArgList(exp.Pow, []any{dlhNum("10"), scale}),
		)
	}

	toTimestamp := exp.New(exp.Anonymous, "this", "TO_TIMESTAMP", "expressions", []any{timestamp})

	if isNtz {
		toTimestamp = exp.New(exp.AtTimeZone, "this", toTimestamp, "zone", dlhStr("UTC"))
	}

	return g.sql(toTimestamp)
}

// WRAPPED_JSON_EXTRACT_EXPRESSIONS
var duckdbWrappedJSONExtractExpressions = []exp.Kind{exp.Binary, exp.Bracket, exp.In, exp.Not}

// _arrow_json_extract_sql
func duckdbArrowJSONExtractSQL(g *Generator, e *exp.Expression) string {
	arrowSQL := arrowJSONExtractSQL(g, e)
	if !e.SameParent() && e.Parent().Is(duckdbWrappedJSONExtractExpressions...) {
		arrowSQL = g.wrap(arrowSQL)
	}
	return arrowSQL
}

// _implicit_datetime_cast (default type=DATE)
func duckdbImplicitDatetimeCast(arg *exp.Expression, dtype exp.DType) *exp.Expression {
	if arg.Is(exp.Literal) && arg.IsString() {
		ts := arg.Name()
		if dtype == exp.DTypeDATE && strings.Contains(ts, ":") {
			if duckdbTimezonePattern.MatchString(ts) {
				dtype = exp.DTypeTIMESTAMPTZ
			} else {
				dtype = exp.DTypeTIMESTAMP
			}
		}

		arg = dlhCastType(arg, dtype, f3BaseTypeMapping, true)
	}

	return arg
}

// _week_unit_to_dow
func duckdbWeekUnitToDow(unit *exp.Expression) int {
	// Handle plain Var expressions for ISOWEEK only
	// (Python checks `unit.name.upper() in "ISOWEEK"`, i.e. substring match)
	if unit.IsExactly(exp.Var) && strings.Contains("ISOWEEK", strings.ToUpper(unit.Name())) {
		return 1
	}

	// Handle WeekStart expressions with explicit day
	if unit.Is(exp.WeekStart) {
		if dow, ok := duckdbWeekStartDow(strings.ToUpper(unit.Name())); ok {
			return dow
		}
	}

	return 0
}

// _build_week_trunc_expression
func duckdbBuildWeekTruncExpression(dateExpr *exp.Expression, startDow int, preserveStartDay bool) *exp.Expression {
	shiftDays := 1 - startDow
	if startDow == 7 {
		shiftDays = 1
	}
	// exp.func("DATE_TRUNC", unit=..., this=...): kwargs-only func() builds the
	// expression class directly from the kwargs.
	truncated := exp.New(exp.DateTrunc, "unit", exp.NewVar("WEEK"), "this", dateExpr)

	if shiftDays == 0 {
		return truncated
	}

	shift := exp.New(exp.Interval, "this", dlhStr(strconv.Itoa(shiftDays)), "unit", exp.NewVar("DAY"))
	shiftedDate := exp.New(exp.DateAdd, "this", dateExpr, "expression", shift)
	truncated.Set("this", shiftedDate)

	if preserveStartDay {
		interval := exp.New(exp.Interval, "this", dlhStr(strconv.Itoa(-shiftDays)), "unit", exp.NewVar("DAY"))
		return dlhCastType(
			exp.New(exp.DateAdd, "this", truncated, "expression", interval),
			exp.DTypeDATE, f3BaseTypeMapping, false,
		)
	}

	return truncated
}

// _date_diff_sql
func duckdbDateDiffSQL(g *Generator, e *exp.Expression) string {
	unit := e.GetExpr("unit")

	if duckdbIsNanosecondUnit(unit) {
		return duckdbHandleNanosecondDiff(g, e.This(), e.Expr())
	}

	this := duckdbImplicitDatetimeCast(e.This(), exp.DTypeDATE)
	expr := duckdbImplicitDatetimeCast(e.Expr(), exp.DTypeDATE)

	// DuckDB's WEEK diff does not respect Monday crossing (week boundaries);
	// other units such as MONTH do respect their boundaries.
	datePartBoundary := truthyValue(e.Get("date_part_boundary"))

	// Extract week start day; returns 0 if day is dynamic (column/placeholder)
	weekStart := duckdbWeekUnitToDow(unit)
	if datePartBoundary && weekStart != 0 && this != nil && expr != nil {
		e.Set("unit", dlhStr("WEEK"))

		// Truncate both dates to week boundaries to respect input dialect semantics
		this = duckdbBuildWeekTruncExpression(this, weekStart, false)
		expr = duckdbBuildWeekTruncExpression(expr, weekStart, false)
	}

	return g.funcSQL("DATE_DIFF", unitToStr(e, "DAY"), expr, this)
}

// _generate_datetime_array_sql
func duckdbGenerateDatetimeArraySQL(g *Generator, e *exp.Expression) string {
	isGenerateDateArray := e.Is(exp.GenerateDateArray)

	dtype := exp.DTypeTIMESTAMP
	if isGenerateDateArray {
		dtype = exp.DTypeDATE
	}
	start := duckdbImplicitDatetimeCast(e.GetExpr("start"), dtype)
	end := duckdbImplicitDatetimeCast(e.GetExpr("end"), dtype)

	// BQ's GENERATE_DATE_ARRAY & GENERATE_TIMESTAMP_ARRAY are transformed to DuckDB'S GENERATE_SERIES
	genSeries := exp.New(exp.GenerateSeries, "start", start, "end", end, "step", e.Get("step"))

	if isGenerateDateArray {
		// The GENERATE_SERIES result type is TIMESTAMP array, so to match BQ's semantics for
		// GENERATE_DATE_ARRAY we must cast it back to DATE array
		return g.sql(dlhCast(genSeries, duckdbArrayOf(dlhDataType(exp.DTypeDATE)), f3BaseTypeMapping, true))
	}

	return g.sql(genSeries)
}

// _json_extract_value_array_sql
func duckdbJSONExtractValueArraySQL(g *Generator, e *exp.Expression) string {
	jsonExtract := exp.New(exp.JSONExtract, "this", e.This(), "expression", e.Expr())
	var inner *exp.Expression
	if e.Is(exp.JSONValueArray) {
		inner = dlhDataType(exp.DTypeTEXT) // ARRAY<STRING>
	} else {
		inner = dlhDataType(exp.DTypeJSON) // ARRAY<JSON>
	}
	return g.sql(dlhCast(jsonExtract, duckdbArrayOf(inner), f3BaseTypeMapping, true))
}

// _cast_to_varchar
func duckdbCastToVarchar(arg *exp.Expression) *exp.Expression {
	if arg != nil && duckdbExprType(arg) != "" &&
		!duckdbIsType(arg, append(append([]exp.DType{}, duckdbTextTypes...), exp.DTypeUNKNOWN)...) {
		return dlhCastType(arg, exp.DTypeVARCHAR, f3BaseTypeMapping, true)
	}
	return arg
}

// _cast_to_boolean
func duckdbCastToBoolean(arg *exp.Expression) *exp.Expression {
	if arg != nil && !duckdbIsType(arg, exp.DTypeBOOLEAN) {
		return dlhCastType(arg, exp.DTypeBOOLEAN, f3BaseTypeMapping, true)
	}
	return arg
}

// _is_binary
func duckdbIsBinary(arg *exp.Expression) bool {
	return duckdbIsType(arg, exp.DTypeBINARY, exp.DTypeVARBINARY, exp.DTypeBLOB)
}

// _gen_with_cast_to_blob
func duckdbGenWithCastToBlob(g *Generator, e *exp.Expression, resultSQL string) string {
	if duckdbIsBinary(e) {
		blob := dlhDataType(exp.DTypeBLOB)
		resultSQL = g.sql(exp.New(exp.Cast, "this", resultSQL, "to", blob))
	}
	return resultSQL
}

// _cast_to_bit
func duckdbCastToBit(arg *exp.Expression) *exp.Expression {
	if !duckdbIsBinary(arg) {
		return arg
	}

	if arg.Is(exp.HexString) {
		arg = exp.New(exp.Unhex, "this", dlhStr(arg.GetString("this")))
	}

	return dlhCastType(arg, exp.DTypeBIT, f3BaseTypeMapping, true)
}

// _prepare_binary_bitwise_args
func duckdbPrepareBinaryBitwiseArgs(e *exp.Expression) {
	if duckdbIsBinary(e.This()) {
		e.Set("this", duckdbCastToBit(e.This()))
	}
	if duckdbIsBinary(e.Expr()) {
		e.Set("expression", duckdbCastToBit(e.Expr()))
	}
}

// _day_navigation_sql
func duckdbDayNavigationSQL(g *Generator, e *exp.Expression) string {
	dateExpr := e.This()
	dayNameExpr := e.Expr()

	// Build ISODOW call for current day of week
	isodowCall := exp.New(exp.Anonymous, "this", "ISODOW", "expressions", []any{dateExpr})

	// Determine target day of week
	var targetDow *exp.Expression
	if dayNameExpr.Is(exp.Literal) {
		// Literal day name: lookup target_dow directly
		dayNameStr := strings.ToUpper(dayNameExpr.Name())
		matched := false
		for _, entry := range duckdbWeekStartDayToDow {
			if strings.HasPrefix(entry.day, dayNameStr) {
				targetDow = dlhNum(strconv.Itoa(entry.dow))
				matched = true
				break
			}
		}
		if !matched {
			// Unrecognized day name, use fallback
			return g.functionFallbackSQL(e)
		}
	} else {
		// Non-literal day name: build CASE statement for runtime mapping
		upperDayName := exp.New(exp.Upper, "this", dayNameExpr)
		var ifs []any
		for _, entry := range duckdbWeekStartDayToDow {
			ifs = append(ifs, exp.New(exp.If,
				"this", exp.New(exp.StartsWith,
					"this", upperDayName.Copy(),
					"expression", dlhStr(entry.day[:2])),
				"true", dlhNum(strconv.Itoa(entry.dow)),
			))
		}
		targetDow = exp.New(exp.Case, "ifs", ifs)
	}

	// Calculate days offset and apply interval based on direction
	var dateWithOffset *exp.Expression
	if e.Is(exp.NextDay) {
		// NEXT_DAY: (target_dow - current_dow + 6) % 7 + 1
		daysOffset := f4Binop(exp.Add,
			f4Binop(exp.Mod,
				f4Paren(f4Binop(exp.Add, f4Binop(exp.Sub, targetDow, isodowCall), dlhNum("6")), false),
				dlhNum("7")),
			dlhNum("1"))
		dateWithOffset = f4Binop(exp.Add, dateExpr,
			exp.New(exp.Interval, "this", daysOffset, "unit", exp.NewVar("DAY")))
	} else { // exp.PreviousDay
		// PREVIOUS_DAY: (current_dow - target_dow + 6) % 7 + 1
		daysOffset := f4Binop(exp.Add,
			f4Binop(exp.Mod,
				f4Paren(f4Binop(exp.Add, f4Binop(exp.Sub, isodowCall, targetDow), dlhNum("6")), false),
				dlhNum("7")),
			dlhNum("1"))
		dateWithOffset = f4Binop(exp.Sub, dateExpr,
			exp.New(exp.Interval, "this", daysOffset, "unit", exp.NewVar("DAY")))
	}

	// Build final: CAST(date_with_offset AS DATE)
	return g.sql(dlhCastType(dateWithOffset, exp.DTypeDATE, f3BaseTypeMapping, true))
}

// _anyvalue_sql
func duckdbAnyvalueSQL(g *Generator, e *exp.Expression) string {
	// Transform ANY_VALUE(expr HAVING MAX/MIN having_expr) to ARG_MAX_NULL/ARG_MIN_NULL
	having := e.This()
	if having.Is(exp.HavingMax) {
		funcName := "ARG_MIN_NULL"
		if truthyValue(having.Get("max")) {
			funcName = "ARG_MAX_NULL"
		}
		return g.funcSQL(funcName, having.Get("this"), having.Get("expression"))
	}
	return g.functionFallbackSQL(e)
}

// _bitwise_agg_sql
func duckdbBitwiseAggSQL(g *Generator, e *exp.Expression) string {
	var funcName string
	switch {
	case e.Is(exp.BitwiseOrAgg):
		funcName = "BIT_OR"
	case e.Is(exp.BitwiseAndAgg):
		funcName = "BIT_AND"
	default: // exp.BitwiseXorAgg
		funcName = "BIT_XOR"
	}

	arg := e.This()

	// Python annotates `arg` with optimizer.annotate_types here (literal/cast
	// inference only in the Go port).
	realAndText := append(append([]exp.DType{}, duckdbRealTypes...), duckdbTextTypes...)
	if duckdbAnnotatedIsType(arg, realAndText...) {
		if duckdbAnnotatedIsType(arg, duckdbFloatTypes...) {
			// float types need to be rounded first due to precision loss
			arg = exp.FromArgList(exp.Round, []any{arg})
		}

		arg = dlhCastType(arg, exp.DTypeINT, f3BaseTypeMapping, true)
	}

	return g.funcSQL(funcName, arg)
}

// _literal_sql_with_ws_chr
func duckdbLiteralSQLWithWsChr(g *Generator, literal string) string {
	hasWs := false
	for _, ch := range literal {
		if _, ok := duckdbWsControlCharsToDuck[ch]; ok {
			hasWs = true
			break
		}
	}
	// DuckDB does not support \uXXXX escapes, so we must use CHR() instead of replacing them directly
	if !hasWs {
		return g.sql(dlhStr(literal))
	}

	var sqlSegments []string
	runes := []rune(literal)
	for i := 0; i < len(runes); {
		_, isWs := duckdbWsControlCharsToDuck[runes[i]]
		j := i
		for j < len(runes) {
			_, ws := duckdbWsControlCharsToDuck[runes[j]]
			if ws != isWs {
				break
			}
			j++
		}
		if isWs {
			for _, ch := range runes[i:j] {
				code := duckdbWsControlCharsToDuck[ch]
				sqlSegments = append(sqlSegments, g.funcSQL("CHR", dlhNum(strconv.Itoa(code))))
			}
		} else {
			sqlSegments = append(sqlSegments, g.sql(dlhStr(string(runes[i:j]))))
		}
		i = j
	}

	sql := strings.Join(sqlSegments, " || ")
	if len(sqlSegments) == 1 {
		return sql
	}
	return "(" + sql + ")"
}

// _escape_regex_metachars
func duckdbEscapeRegexMetachars(g *Generator, delimiters *exp.Expression, delimitersSQL string) string {
	if delimiters == nil {
		return delimitersSQL
	}

	if delimiters.IsString() {
		literalValue := delimiters.GetString("this")
		var escaped strings.Builder
		for _, ch := range literalValue {
			escaped.WriteString(duckdbRegexEscapeChar(string(ch)))
		}
		return duckdbLiteralSQLWithWsChr(g, escaped.String())
	}

	escapedSQL := delimitersSQL
	for _, r := range duckdbRegexEscapeReplacements {
		escapedSQL = g.funcSQL("REPLACE",
			escapedSQL,
			g.sql(dlhStr(r.raw)),
			g.sql(dlhStr(r.escaped)),
		)
	}

	return escapedSQL
}

// _build_capitalization_sql
func duckdbBuildCapitalizationSQL(g *Generator, valueToSplit, delimitersSQL string) string {
	// empty string delimiter --> treat value as one word, no need to split
	if delimitersSQL == "''" {
		return "UPPER(LEFT(" + valueToSplit + ", 1)) || LOWER(SUBSTRING(" + valueToSplit + ", 2))"
	}

	// Python builds these with exp.case().when(<sql string>, ...): the strings
	// are maybe_parse'd and re-rendered (CONCAT(a, b, c) comes back as
	// a || b || c in DuckDB); the Go port composes the final SQL directly.
	delimRegexSQL := "'[' || " + delimitersSQL + " || ']'"
	splitRegexSQL := "'([' || " + delimitersSQL + " || ']+|[^' || " + delimitersSQL + " || ']+)'"

	transform := func(parity string) string {
		return g.funcSQL(
			"LIST_TRANSFORM",
			g.funcSQL("REGEXP_EXTRACT_ALL", valueToSplit, splitRegexSQL),
			"(seg, idx) -> CASE WHEN idx % 2 = "+parity+" THEN UPPER(LEFT(seg, 1)) || LOWER(SUBSTRING(seg, 2)) ELSE seg END",
		)
	}

	// REGEXP_EXTRACT_ALL produces a list of string segments, alternating between delimiter and non-delimiter segments.
	// We do not know whether the first segment is a delimiter or not, so we check the first character of the string
	// with REGEXP_MATCHES. If the first char is a delimiter, we capitalize even list indexes, otherwise capitalize odd.
	caseSQL := "CASE WHEN REGEXP_MATCHES(LEFT(" + valueToSplit + ", 1), " + delimRegexSQL + ") THEN " +
		transform("0") + " ELSE " + transform("1") + " END"

	return g.funcSQL("ARRAY_TO_STRING", caseSQL, "''")
}

// _initcap_sql
func duckdbInitcapSQL(g *Generator, e *exp.Expression) string {
	thisSQL := g.sql(e, "this")
	delimiters := e.GetExpr("expression")
	if delimiters == nil {
		// fallback for manually created exp.Initcap w/o delimiters arg
		delimiters = dlhStr(g.flags.InitcapDefaultDelimiterChars)
	}
	delimitersSQL := g.sql(delimiters)

	escapedDelimitersSQL := duckdbEscapeRegexMetachars(g, delimiters, delimitersSQL)

	return duckdbBuildCapitalizationSQL(g, thisSQL, escapedDelimitersSQL)
}

// _boolxor_agg_sql
func duckdbBoolxorAggSQL(g *Generator, e *exp.Expression) string {
	return g.sql(exp.New(exp.EQ,
		"this", exp.New(exp.CountIf, "this", duckdbCastToBoolean(e.This())),
		"expression", dlhNum("1"),
	))
}

// _bitshift_sql
func duckdbBitshiftSQL(g *Generator, e *exp.Expression) string {
	operator := ">>"
	if e.Is(exp.BitwiseLeftShift) {
		operator = "<<"
	}
	resultIsBlob := false
	this := e.This()

	if duckdbIsBinary(this) {
		resultIsBlob = true
		e.Set("this", dlhCastType(this, exp.DTypeBIT, f3BaseTypeMapping, true))
	} else if truthyValue(e.Get("requires_int128")) {
		this.Replace(dlhCastType(this, exp.DTypeINT128, f3BaseTypeMapping, true))
	}

	resultSQL := g.binary(e, operator)

	// Wrap in parentheses if parent is a bitwise operator to "fix" DuckDB precedence issue
	// DuckDB parses: a << b | c << d  as  (a << b | c) << d
	if e.Parent().Is(exp.Binary) {
		resultSQL = g.sql(exp.New(exp.Paren, "this", resultSQL))
	}

	if resultIsBlob {
		resultSQL = g.sql(exp.New(exp.Cast, "this", resultSQL, "to", dlhDataType(exp.DTypeBLOB)))
	}

	return resultSQL
}

// _scale_rounding_sql ("" return mirrors Python None)
func duckdbScaleRoundingSQL(g *Generator, e *exp.Expression, roundingKind exp.Kind) (string, bool) {
	decimals := e.GetExpr("decimals")

	if decimals == nil || e.Get("to") != nil {
		return "", false
	}

	this := e.This()
	if this.Is(exp.Binary) {
		this = exp.New(exp.Paren, "this", this)
	}

	nInt := decimals
	if !(f4IsInt(decimals) || duckdbIsType(decimals, duckdbIntegerTypes...)) {
		nInt = dlhCastType(decimals, exp.DTypeINT, f3BaseTypeMapping, true)
	}

	pow := exp.New(exp.Pow, "this", dlhNum("10"), "expression", nInt)
	rounded := exp.New(roundingKind, "this", exp.New(exp.Mul, "this", this, "expression", pow))
	result := exp.New(exp.Div, "this", rounded, "expression", pow.Copy())

	return duckdbRoundSQL(g, exp.New(exp.Round,
		"this", result, "decimals", decimals, "casts_non_integer_decimals", true)), true
}

// _ceil_floor
func duckdbCeilFloor(g *Generator, e *exp.Expression) string {
	if scaledSQL, ok := duckdbScaleRoundingSQL(g, e, e.Kind()); ok {
		return scaledSQL
	}
	return g.ceilFloor(e)
}

// _regr_val_sql
func duckdbRegrValSQL(g *Generator, e *exp.Expression) string {
	y := e.This()
	x := e.Expr()

	// Determine which argument to check for NULL and which to return based on expression type
	var checkForNull, returnValue *exp.Expression
	if e.Is(exp.RegrValx) {
		// REGR_VALX: check y for NULL, return x
		checkForNull = y
		returnValue = x
	} else {
		// REGR_VALY: check x for NULL, return y
		checkForNull = x
		returnValue = y
	}

	// Get the type from the return argument (Python falls back to
	// annotate_types; literal/cast inference only in the Go port).
	var resultType *exp.Expression
	if t := returnValue.Type(); t != nil {
		resultType = t
	} else if dt := duckdbAnnotatedType(returnValue); dt != "" && dt != exp.DTypeUNKNOWN {
		resultType = dlhDataType(dt)
	}

	// Default to DOUBLE for regression functions if type still unknown
	if resultType == nil {
		resultType = dlhDataType(exp.DTypeDOUBLE)
	} else if dt, ok := resultType.Get("this").(exp.DType); ok && dt == exp.DTypeUNKNOWN {
		resultType = dlhDataType(exp.DTypeDOUBLE)
	}

	// Cast NULL to the same type as return_value to avoid DuckDB type inference issues
	typedNull := exp.New(exp.Cast, "this", exp.NewNull(), "to", resultType)

	return g.sql(exp.New(exp.If,
		"this", exp.New(exp.Is, "this", checkForNull.Copy(), "expression", exp.NewNull()),
		"true", typedNull,
		"false", returnValue.Copy(),
	))
}

// _maybe_corr_null_to_false
func duckdbMaybeCorrNullToFalse(e *exp.Expression) *exp.Expression {
	corr := e
	for corr.Is(exp.Window, exp.Filter) {
		corr = corr.This()
	}

	if !corr.Is(exp.Corr) || !truthyValue(corr.Get("null_on_zero_variance")) {
		return nil
	}

	corr.Set("null_on_zero_variance", false)
	return e
}

// _date_from_parts_sql
func duckdbDateFromPartsSQL(g *Generator, e *exp.Expression) string {
	yearExpr := e.GetExpr("year")
	monthExpr := e.GetExpr("month")
	dayExpr := e.GetExpr("day")

	if truthyValue(e.Get("allow_overflow")) {
		baseDate := exp.New(exp.Anonymous, "this", "MAKE_DATE",
			"expressions", []any{yearExpr, dlhNum("1"), dlhNum("1")})

		if monthExpr != nil {
			baseDate = f4Binop(exp.Add, baseDate,
				exp.New(exp.Interval, "this", f4Binop(exp.Sub, monthExpr, dlhNum("1")), "unit", exp.NewVar("MONTH")))
		}

		if dayExpr != nil {
			baseDate = f4Binop(exp.Add, baseDate,
				exp.New(exp.Interval, "this", f4Binop(exp.Sub, dayExpr, dlhNum("1")), "unit", exp.NewVar("DAY")))
		}

		return g.sql(dlhCastType(baseDate, exp.DTypeDATE, f3BaseTypeMapping, true))
	}

	return g.funcSQL("MAKE_DATE", yearExpr, monthExpr, dayExpr)
}

// _round_arg
func duckdbRoundArg(arg *exp.Expression, roundInput bool) *exp.Expression {
	if roundInput {
		return exp.FromArgList(exp.Round, []any{arg, dlhNum("0")})
	}
	return arg
}

// _boolnot_sql
func duckdbBoolnotSQL(g *Generator, e *exp.Expression) string {
	arg := duckdbRoundArg(e.This(), truthyValue(e.Get("round_input")))
	return g.sql(f4Not(f4Paren(arg, true), true))
}

// _booland_sql
func duckdbBoolandSQL(g *Generator, e *exp.Expression) string {
	roundInput := truthyValue(e.Get("round_input"))
	left := duckdbRoundArg(e.This(), roundInput)
	right := duckdbRoundArg(e.Expr(), roundInput)
	return g.sql(f4Paren(duckdbCombineNoWrap(exp.And, true, f4Paren(left, true), f4Paren(right, true)), true))
}

// _boolor_sql
func duckdbBoolorSQL(g *Generator, e *exp.Expression) string {
	roundInput := truthyValue(e.Get("round_input"))
	left := duckdbRoundArg(e.This(), roundInput)
	right := duckdbRoundArg(e.Expr(), roundInput)
	return g.sql(f4Paren(duckdbCombineNoWrap(exp.Or, true, f4Paren(left, true), f4Paren(right, true)), true))
}

// _xor_sql
func duckdbXorSQL(g *Generator, e *exp.Expression) string {
	roundInput := truthyValue(e.Get("round_input"))
	left := duckdbRoundArg(e.This(), roundInput)
	right := duckdbRoundArg(e.Expr(), roundInput)
	return g.sql(duckdbCombineNoWrap(exp.Or, true,
		f4Paren(duckdbCombineNoWrap(exp.And, true, left.Copy(), f4Paren(f4Not(right, true), true)), true),
		f4Paren(duckdbCombineNoWrap(exp.And, true, f4Paren(f4Not(left, true), true), right.Copy()), true),
	))
}

// _explode_to_unnest_sql: handle LATERAL VIEW EXPLODE/INLINE conversion to UNNEST for DuckDB
func duckdbExplodeToUnnestSQL(g *Generator, e *exp.Expression) string {
	explode := e.This()

	if explode.Is(exp.Inline) {
		// For INLINE, create CROSS JOIN LATERAL (SELECT UNNEST(..., max_depth => 2))
		unnestExpr := exp.New(exp.Unnest, "expressions", []any{
			explode.This(),
			exp.New(exp.Kwarg, "this", exp.NewVar("max_depth"), "expression", dlhNum("2")),
		})
		selectExpr := exp.New(exp.Subquery, "this", exp.New(exp.Select, "expressions", []any{unnestExpr}))

		aliasExpr := e.GetExpr("alias")
		if aliasExpr != nil && aliasExpr.This() == nil {
			// we need to provide a table name if not present
			aliasExpr.Set("this", exp.ToIdentifier(fmt.Sprintf("_u_%d", e.Index()), nil))
		}

		transformedLateralExpr := exp.New(exp.Lateral, "this", selectExpr, "alias", aliasExpr)
		crossJoinLateralExpr := exp.New(exp.Join, "this", transformedLateralExpr, "kind", "CROSS")

		return g.sql(crossJoinLateralExpr)
	}

	// For other cases, use the standard conversion
	return explodeToUnnestSQL(g, e)
}

// _sha_sql
func duckdbShaSQL(g *Generator, e *exp.Expression, hashFunc string, isBinary bool) string {
	arg := e.This()

	// For SHA2 variants, check digest length (DuckDB only supports SHA256)
	if hashFunc == "SHA256" {
		length := e.Text("length")
		if length == "" {
			length = "256"
		}
		if length != "256" {
			g.unsupported("DuckDB only supports SHA256 hashing algorithm.")
		}
	}

	// Cast if type is incompatible with DuckDB
	if dt := duckdbExprType(arg); dt != "" && dt != exp.DTypeUNKNOWN &&
		!duckdbIsType(arg, duckdbTextTypes...) && !duckdbIsBinary(arg) {
		arg = dlhCastType(arg, exp.DTypeVARCHAR, f3BaseTypeMapping, true)
	}

	result := g.funcSQL(hashFunc, arg)
	if isBinary {
		return g.funcSQL("UNHEX", result)
	}
	return result
}

// ---------------------------------------------------------------------------
// DuckDBGenerator templates (exp.maybe_parse class attributes). The constants
// hold the duckdb-rendered SQL of the parsed templates (computed from the
// pinned upstream); placeholders render as $name and are substituted with the
// generated SQL of the replacement expressions.
// ---------------------------------------------------------------------------

// ZIPF_TEMPLATE
const duckdbZipfTemplate = "WITH rand AS (SELECT $random_expr AS r), weights AS (SELECT i, 1.0 / POWER(i, $s) AS w FROM RANGE(1, $n + 1) AS t(i)), cdf AS (SELECT i, SUM(w) OVER (ORDER BY i NULLS FIRST) / SUM(w) OVER () AS p FROM weights) SELECT MIN(i) FROM cdf WHERE p >= (SELECT r FROM rand)"

// NORMAL_TEMPLATE (Box-Muller transform)
const duckdbNormalTemplate = "$mean + ($stddev * SQRT(-2 * LN(GREATEST($u1, 1e-10))) * COS(2 * PI() * $u2))"

// SEEDED_RANDOM_TEMPLATE
const duckdbSeededRandomTemplate = "(ABS(HASH($seed)) % 1000000) / 1000000.0"

// MAPCAT_TEMPLATE
const duckdbMapcatTemplate = "CASE WHEN $map1 IS NULL OR $map2 IS NULL THEN NULL ELSE MAP_FROM_ENTRIES(LIST_FILTER(LIST_TRANSFORM(LIST_DISTINCT(LIST_CONCAT(MAP_KEYS($map1), MAP_KEYS($map2))), __k -> STRUCT_PACK(key := __k, value := COALESCE($map2[__k], $map1[__k]))), __x -> NOT __x.value IS NULL)) END"

// BITMAP_CONSTRUCT_AGG_TEMPLATE
const duckdbBitmapConstructAggTemplate = "SELECT CASE WHEN l IS NULL OR LENGTH(l) = 0 THEN NULL WHEN LENGTH(l) <> LENGTH(LIST_FILTER(l, __v -> __v BETWEEN 0 AND 32767)) THEN NULL WHEN LENGTH(l) < 5 THEN UNHEX(PRINTF('%04X', LENGTH(l)) || h || REPEAT('00', GREATEST(0, 4 - LENGTH(l)) * 2)) ELSE UNHEX('08000000000000000000' || h) END FROM (SELECT l, COALESCE(LIST_REDUCE(LIST_TRANSFORM(l, __x -> PRINTF('%02X%02X', CAST(__x AS INT) & 255, (CAST(__x AS INT) >> 8) & 255)), (__a, __b) -> __a || __b, ''), '') AS h FROM (SELECT LIST_SORT(LIST_DISTINCT(LIST($arg) FILTER(WHERE NOT $arg IS NULL))) AS l))"

// RANDSTR_TEMPLATE
const duckdbRandstrTemplate = "SELECT LISTAGG(SUBSTRING('" + duckdbRandstrCharPool + "', 1 + CAST(FLOOR(random_value * 62) AS INT), 1), '') FROM (SELECT (ABS(HASH(i + $seed)) % 1000) / 1000.0 AS random_value FROM RANGE($length) AS t(i))"

// MINHASH_TEMPLATE
const duckdbMinhashTemplate = "SELECT JSON_OBJECT('state', LIST(min_h ORDER BY seed NULLS FIRST), 'type', 'minhash', 'version', 1) FROM (SELECT seed, LIST_MIN(LIST_TRANSFORM(vals, __v -> HASH(CAST(__v AS TEXT) || CAST(seed AS TEXT)))) AS min_h FROM (SELECT LIST($expr) AS vals), RANGE(0, $k) AS t(seed))"

// MINHASH_COMBINE_TEMPLATE
const duckdbMinhashCombineTemplate = "SELECT JSON_OBJECT('state', LIST(min_h ORDER BY idx NULLS FIRST), 'type', 'minhash', 'version', 1) FROM (SELECT pos AS idx, MIN(val) AS min_h FROM UNNEST(LIST($expr)) AS _(sig) JOIN UNNEST(CAST(sig -> '$.state' AS UBIGINT[])) WITH ORDINALITY AS t(val, pos) ON TRUE GROUP BY pos)"

// APPROXIMATE_SIMILARITY_TEMPLATE
const duckdbApproximateSimilarityTemplate = "SELECT CAST(SUM(CASE WHEN num_distinct = 1 THEN 1 ELSE 0 END) AS DOUBLE) / COUNT(*) FROM (SELECT pos, COUNT(DISTINCT h) AS num_distinct FROM (SELECT h, pos FROM UNNEST(LIST($expr)) AS _(sig) JOIN UNNEST(CAST(sig -> '$.state' AS UBIGINT[])) WITH ORDINALITY AS s(h, pos) ON TRUE) GROUP BY pos)"

// ARRAYS_ZIP_TEMPLATE
const duckdbArraysZipTemplate = "CASE WHEN $null_check THEN NULL WHEN $all_empty_check THEN [$empty_struct] ELSE LIST_TRANSFORM(RANGE(0, $max_len), __i -> $transform_struct) END"

// UUID_V5_TEMPLATE
const duckdbUUIDV5Template = "(SELECT LOWER(SUBSTRING(h, 1, 8) || '-' || SUBSTRING(h, 9, 4) || '-' || '5' || SUBSTRING(h, 14, 3) || '-' || FORMAT('{:02x}', CAST('0x' || SUBSTRING(h, 17, 2) AS INT) & 63 | 128) || SUBSTRING(h, 19, 2) || '-' || SUBSTRING(h, 21, 12)) FROM (SELECT SUBSTRING(SHA1(UNHEX(REPLACE($namespace, '-', '')) || ENCODE($name)), 1, 32) AS h))"

// ARRAY_BAG_TEMPLATE (shared bag semantics frame for ARRAY_EXCEPT/INTERSECTION)
const duckdbArrayBagTemplate = "CASE WHEN $arr1 IS NULL OR $arr2 IS NULL THEN NULL ELSE LIST_TRANSFORM(LIST_FILTER(LIST_ZIP($arr1, GENERATE_SERIES(1, LENGTH($arr1))), pair -> $cond), pair -> pair[1]) END"

// ARRAY_EXCEPT_CONDITION
const duckdbArrayExceptCondition = "LENGTH(LIST_FILTER($arr1[1:pair[2]], e -> e IS NOT DISTINCT FROM pair[1])) > LENGTH(LIST_FILTER($arr2, e -> e IS NOT DISTINCT FROM pair[1]))"

// ARRAY_INTERSECTION_CONDITION
const duckdbArrayIntersectionCondition = "LENGTH(LIST_FILTER($arr1[1:pair[2]], e -> e IS NOT DISTINCT FROM pair[1])) <= LENGTH(LIST_FILTER($arr2, e -> e IS NOT DISTINCT FROM pair[1]))"

// ARRAY_EXCEPT_SET_TEMPLATE
const duckdbArrayExceptSetTemplate = "CASE WHEN $arr1 IS NULL OR $arr2 IS NULL THEN NULL ELSE LIST_FILTER(LIST_DISTINCT($arr1), e -> LENGTH(LIST_FILTER($arr2, x -> x IS NOT DISTINCT FROM e)) = 0) END"

// STRTOK_TO_ARRAY_TEMPLATE
const duckdbStrtokToArrayTemplate = "CASE WHEN $delimiter IS NULL THEN NULL ELSE LIST_FILTER(REGEXP_SPLIT_TO_ARRAY($string, CASE WHEN $delimiter = '' THEN '.^' ELSE '[' || $escaped || ']' END), x -> NOT x = '') END"

// STRTOK_TEMPLATE
const duckdbStrtokTemplate = "CASE WHEN $delimiter = '' AND $string = '' THEN NULL WHEN $delimiter = '' AND $part_index = 1 THEN $string WHEN $delimiter = '' THEN NULL WHEN $part_index < 0 THEN NULL WHEN $string IS NULL OR $delimiter IS NULL OR $part_index IS NULL THEN NULL ELSE $base_func END"

// Snowflake AUTO detects 3 DATE formats: YYYY-MM-DD (ISO-8601), MM/DD/YYYY, DD-MON-YYYY.
const duckdbTrycastDateSlashFmt = "%m/%d/%Y"
const duckdbTrycastDateMonFmt = "%d-%b-%Y"

// duckdbReplacePlaceholders substitutes rendered placeholder SQL into a
// rendered template (exp.replace_placeholders + self.sql, textually). Pairs
// must be ordered with prefix-conflicting names first.
func duckdbReplacePlaceholders(template string, pairs ...string) string {
	return strings.NewReplacer(pairs...).Replace(template)
}

func duckdbHasArg(e *exp.Expression, key string) bool {
	for _, k := range e.ArgKeys() {
		if k == key {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// DuckDBGenerator methods, in Python source order
// ---------------------------------------------------------------------------

// _array_bag_sql
func duckdbArrayBagSQL(g *Generator, condition string, arr1, arr2 *exp.Expression) string {
	arr1SQL := g.sql(arr1)
	arr2SQL := g.sql(arr2)
	cond := "(" + duckdbReplacePlaceholders(condition, "$arr1", arr1SQL, "$arr2", arr2SQL) + ")"
	return duckdbReplacePlaceholders(duckdbArrayBagTemplate,
		"$arr1", arr1SQL, "$arr2", arr2SQL, "$cond", cond)
}

// timeslice_sql
func duckdbTimesliceSQL(g *Generator, e *exp.Expression) string {
	dateExpr := e.This()
	sliceLength := e.Expr()
	unit := e.GetExpr("unit")
	kind := strings.ToUpper(e.Text("kind"))

	// Create INTERVAL expression: INTERVAL 'N' UNIT
	intervalExpr := exp.New(exp.Interval, "this", sliceLength, "unit", unit)

	// Create base time_bucket expression
	timeBucketExpr := exp.New(exp.Anonymous, "this", "time_bucket", "expressions", []any{intervalExpr, dateExpr})

	// Check if we need the end of the slice (default is start)
	if kind != "END" {
		// For 'START', return time_bucket directly
		return g.sql(timeBucketExpr)
	}

	// For 'END', add the interval to get end of slice
	addExpr := exp.New(exp.Add, "this", timeBucketExpr, "expression", intervalExpr.Copy())

	// If input is DATE type, cast result back to DATE to preserve type
	// DuckDB converts DATE to TIMESTAMP when adding intervals
	if duckdbIsType(dateExpr, exp.DTypeDATE) {
		return g.sql(dlhCastType(addExpr, exp.DTypeDATE, f3BaseTypeMapping, true))
	}

	return g.sql(addExpr)
}

// bitmapbucketnumber_sql
func duckdbBitmapBucketNumberSQL(g *Generator, e *exp.Expression) string {
	value := e.This()

	positiveFormula := f4Binop(exp.Add,
		f4Binop(exp.IntDiv, f4Binop(exp.Sub, value, dlhNum("1")), dlhNum("32768")),
		dlhNum("1"))
	nonPositiveFormula := f4Binop(exp.IntDiv, value, dlhNum("32768"))

	// CASE WHEN value > 0 THEN ((value - 1) // 32768) + 1 ELSE value // 32768 END
	caseExpr := duckdbElse(duckdbWhen(duckdbCase(nil),
		exp.New(exp.GT, "this", value, "expression", dlhNum("0")), positiveFormula),
		nonPositiveFormula)
	return g.sql(caseExpr)
}

// bitmapbitposition_sql
func duckdbBitmapBitPositionSQL(g *Generator, e *exp.Expression) string {
	this := e.This()

	return g.sql(exp.New(exp.Mod,
		"this", exp.New(exp.Paren, "this", exp.New(exp.If,
			"this", exp.New(exp.GT, "this", this, "expression", dlhNum("0")),
			"true", f4Binop(exp.Sub, this, dlhNum("1")),
			"false", exp.New(exp.Abs, "this", this),
		)),
		"expression", duckdbMaxBitPosition.Copy(),
	))
}

// bitmapconstructagg_sql
func duckdbBitmapConstructAggSQL(g *Generator, e *exp.Expression) string {
	arg := g.sql(e.This())
	return "(" + duckdbReplacePlaceholders(duckdbBitmapConstructAggTemplate, "$arg", arg) + ")"
}

// getignorecase_sql
func duckdbGetIgnoreCaseSQL(g *Generator, e *exp.Expression) string {
	g.unsupported("DuckDB does not support the GET_IGNORE_CASE() function")
	return g.functionFallbackSQL(e)
}

// compress_sql
func duckdbCompressSQL(g *Generator, e *exp.Expression) string {
	g.unsupported("DuckDB does not support the COMPRESS() function")
	return g.functionFallbackSQL(e)
}

// encrypt_sql
func duckdbEncryptSQL(g *Generator, e *exp.Expression) string {
	g.unsupported("ENCRYPT is not supported in DuckDB")
	return g.functionFallbackSQL(e)
}

// decrypt_sql
func duckdbDecryptSQL(g *Generator, e *exp.Expression) string {
	funcName := "DECRYPT"
	if truthyValue(e.Get("safe")) {
		funcName = "TRY_DECRYPT"
	}
	g.unsupported(funcName + " is not supported in DuckDB")
	return g.functionFallbackSQL(e)
}

// decryptraw_sql
func duckdbDecryptRawSQL(g *Generator, e *exp.Expression) string {
	funcName := "DECRYPT_RAW"
	if truthyValue(e.Get("safe")) {
		funcName = "TRY_DECRYPT_RAW"
	}
	g.unsupported(funcName + " is not supported in DuckDB")
	return g.functionFallbackSQL(e)
}

// encryptraw_sql
func duckdbEncryptRawSQL(g *Generator, e *exp.Expression) string {
	g.unsupported("ENCRYPT_RAW is not supported in DuckDB")
	return g.functionFallbackSQL(e)
}

// parseurl_sql
func duckdbParseUrlSQL(g *Generator, e *exp.Expression) string {
	g.unsupported("PARSE_URL is not supported in DuckDB")
	return g.functionFallbackSQL(e)
}

// parseip_sql
func duckdbParseIpSQL(g *Generator, e *exp.Expression) string {
	g.unsupported("PARSE_IP is not supported in DuckDB")
	return g.functionFallbackSQL(e)
}

// decompressstring_sql
func duckdbDecompressStringSQL(g *Generator, e *exp.Expression) string {
	g.unsupported("DECOMPRESS_STRING is not supported in DuckDB")
	return g.functionFallbackSQL(e)
}

// decompressbinary_sql
func duckdbDecompressBinarySQL(g *Generator, e *exp.Expression) string {
	g.unsupported("DECOMPRESS_BINARY is not supported in DuckDB")
	return g.functionFallbackSQL(e)
}

// jarowinklersimilarity_sql
func duckdbJarowinklerSimilaritySQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	expr := e.Expr()

	if truthyValue(e.Get("case_insensitive")) {
		this = exp.New(exp.Upper, "this", this)
		expr = exp.New(exp.Upper, "this", expr)
	}

	result := exp.New(exp.Anonymous, "this", "JARO_WINKLER_SIMILARITY", "expressions", []any{this, expr})

	if truthyValue(e.Get("integer_scale")) {
		result = dlhCastType(f4Binop(exp.Mul, result, dlhNum("100")), exp.DTypeINT, f3BaseTypeMapping, true)
	}

	return g.sql(result)
}

// nthvalue_sql
func duckdbNthValueSQL(g *Generator, e *exp.Expression) string {
	fromFirst := true
	if duckdbHasArg(e, "from_first") {
		fromFirst = truthyValue(e.Get("from_first"))
	}
	if !fromFirst {
		g.unsupported("DuckDB's NTH_VALUE doesn't support starting from the end ")
	}

	return g.functionFallbackSQL(e)
}

// randstr_sql
func duckdbRandstrSQL(g *Generator, e *exp.Expression) string {
	length := e.This()
	genExpr := e.GetExpr("generator")

	var seedValue *exp.Expression
	if genExpr != nil {
		if genExpr.Is(exp.Rand) {
			// If it's RANDOM(), use its seed if available, otherwise use RANDOM() itself
			seedValue = genExpr.This()
			if seedValue == nil {
				seedValue = genExpr
			}
		} else {
			// Const/int or other expression - use as seed directly
			seedValue = genExpr
		}
	} else {
		// No generator specified, use default seed (arbitrary but deterministic)
		seedValue = dlhNum(duckdbRandstrSeed)
	}

	return "(" + duckdbReplacePlaceholders(duckdbRandstrTemplate,
		"$seed", g.sql(seedValue), "$length", g.sql(length)) + ")"
}

// reduce_sql (@unsupported_args("finish"))
func duckdbReduceSQL(g *Generator, e *exp.Expression) string {
	g.f3UnsupportedArgs(e, "finish")

	arrayArg := e.This()
	initialValue := e.Get("initial")
	mergeLambda := e.GetExpr("merge")

	if mergeLambda != nil {
		mergeLambda.Set("colon", true)
	}

	return g.funcSQL("list_reduce", arrayArg, mergeLambda, initialValue)
}

// zipf_sql
func duckdbZipfSQL(g *Generator, e *exp.Expression) string {
	s := e.This()
	n := e.GetExpr("elementcount")
	gen := e.GetExpr("gen")

	var randomExpr *exp.Expression
	if !gen.Is(exp.Rand) {
		// (ABS(HASH(seed)) % 1000000) / 1000000.0
		randomExpr = exp.New(exp.Div,
			"this", exp.New(exp.Paren, "this", exp.New(exp.Mod,
				"this", exp.New(exp.Abs, "this", exp.New(exp.Anonymous, "this", "HASH", "expressions", []any{gen.Copy()})),
				"expression", dlhNum("1000000"),
			)),
			"expression", dlhNum("1000000.0"),
		)
	} else {
		// Use RANDOM() for non-deterministic output
		randomExpr = exp.New(exp.Rand)
	}

	return "(" + duckdbReplacePlaceholders(duckdbZipfTemplate,
		"$random_expr", g.sql(randomExpr), "$s", g.sql(s), "$n", g.sql(n)) + ")"
}

// tobinary_sql
func duckdbToBinarySQL(g *Generator, e *exp.Expression) string {
	value := e.This()
	formatArg := e.GetExpr("format")
	isSafe := truthyValue(e.Get("safe"))
	isBinary := duckdbIsBinary(e)

	if formatArg == nil && !isBinary {
		funcName := "TO_BINARY"
		if isSafe {
			funcName = "TRY_TO_BINARY"
		}
		return g.funcSQL(funcName, value)
	}

	// Snowflake defaults to HEX encoding when no format is specified
	format := "HEX"
	if formatArg != nil {
		format = strings.ToUpper(formatArg.Name())
	}

	var result string
	switch format {
	case "UTF-8", "UTF8":
		// DuckDB ENCODE always uses UTF-8, no charset parameter needed
		result = g.funcSQL("ENCODE", value)
	case "BASE64":
		result = g.funcSQL("FROM_BASE64", value)
	case "HEX":
		result = g.funcSQL("UNHEX", value)
	default:
		if isSafe {
			return g.sql(exp.NewNull())
		}
		g.unsupported(fmt.Sprintf("format %s is not supported", format))
		result = g.funcSQL("TO_BINARY", value)
	}
	if isSafe {
		return "TRY(" + result + ")"
	}
	return result
}

// tonumber_sql
func duckdbToNumberSQL(g *Generator, e *exp.Expression) string {
	format := e.GetExpr("format")
	precision := e.GetExpr("precision")
	scale := e.GetExpr("scale")

	if format == nil && precision != nil && scale != nil {
		// exp.cast(this, f"DECIMAL({precision.name}, {scale.name})", dialect="duckdb")
		dataType := exp.New(exp.DataType,
			"this", exp.DTypeDECIMAL,
			"expressions", []any{
				exp.New(exp.DataTypeParam, "this", dlhNum(precision.Name())),
				exp.New(exp.DataTypeParam, "this", dlhNum(scale.Name())),
			},
			"nested", false,
		)
		return g.sql(dlhCast(e.This(), dataType, g.settings.TypeMapping, true))
	}

	return g.toNumberSQL(e)
}

// _greatest_least_sql
func duckdbGreatestLeastSQL(g *Generator, e *exp.Expression) string {
	// Get all arguments
	allArgs := append([]*exp.Expression{e.This()}, e.Expressions()...)
	fallbackSQL := g.functionFallbackSQL(e)

	if truthyValue(e.Get("ignore_nulls")) {
		// DuckDB/PostgreSQL behavior: use native GREATEST/LEAST (ignores NULLs)
		return g.sql(fallbackSQL)
	}

	// return NULL if any argument is NULL
	var checks []*exp.Expression
	for _, arg := range allArgs {
		checks = append(checks, duckdbIsNull(arg))
	}
	caseExpr := duckdbWhen(duckdbCase(nil), f4Or(false, checks...), exp.NewNull())
	caseExpr.Set("default", fallbackSQL)
	return g.sql(caseExpr)
}

// generator_sql
func duckdbGeneratorSQL(g *Generator, e *exp.Expression) string {
	// Transpile Snowflake GENERATOR to DuckDB range()
	rowcount := e.Get("rowcount")
	timeLimit := e.Get("time_limit")

	if truthyValue(timeLimit) {
		g.unsupported("GENERATOR TIMELIMIT parameter is not supported in DuckDB")
	}

	if !truthyValue(rowcount) {
		g.unsupported("GENERATOR without ROWCOUNT is not supported in DuckDB")
		return g.funcSQL("range", dlhNum("0"))
	}

	return g.funcSQL("range", rowcount)
}

// lambda_sql (default arrow_sep="->", wrap=True)
func duckdbLambdaSQL(g *Generator, e *exp.Expression, arrowSep string, wrap bool) string {
	prefix := ""
	if truthyValue(e.Get("colon")) {
		prefix = "LAMBDA "
		arrowSep = ":"
		wrap = false
	}

	return prefix + g.lambdaSQL(e, arrowSep, wrap)
}

// show_sql
func duckdbShowSQL(g *Generator, e *exp.Expression) string {
	from := g.sql(e, "from_")
	if from != "" {
		from = " FROM " + from
	}
	return "SHOW " + e.Name() + from
}

// soundex_sql
func duckdbSoundexSQL(g *Generator, e *exp.Expression) string {
	g.unsupported("SOUNDEX is not supported in DuckDB")
	return g.funcSQL("SOUNDEX", e.Get("this"))
}

// sortarray_sql
func duckdbSortArraySQL(g *Generator, e *exp.Expression) string {
	arr := e.This()
	asc := e.GetExpr("asc")
	nullsFirst := e.GetExpr("nulls_first")

	if !asc.Is(exp.Boolean) && !nullsFirst.Is(exp.Boolean) {
		return g.funcSQL("LIST_SORT", arr, asc, nullsFirst)
	}

	// nulls_first == exp.true()
	nullsAreFirst := nullsFirst.Is(exp.Boolean) && truthyValue(nullsFirst.Get("this"))
	var nullsFirstSQL *exp.Expression
	if nullsAreFirst {
		nullsFirstSQL = dlhStr("NULLS FIRST")
	}

	if !asc.Is(exp.Boolean) {
		return g.funcSQL("LIST_SORT", arr, asc, nullsFirstSQL)
	}

	// asc == exp.false()
	descending := asc.Is(exp.Boolean) && !truthyValue(asc.Get("this"))

	if !descending && !nullsAreFirst {
		return g.funcSQL("LIST_SORT", arr)
	}
	if !nullsAreFirst {
		return g.funcSQL("ARRAY_REVERSE_SORT", arr)
	}
	direction := "ASC"
	if descending {
		direction = "DESC"
	}
	return g.funcSQL("LIST_SORT", arr, dlhStr(direction), dlhStr("NULLS FIRST"))
}

// install_sql
func duckdbInstallSQL(g *Generator, e *exp.Expression) string {
	force := ""
	if truthyValue(e.Get("force")) {
		force = "FORCE "
	}
	this := g.sql(e, "this")
	fromClause := g.sql(e, "from_")
	if fromClause != "" {
		fromClause = " FROM " + fromClause
	}
	return force + "INSTALL " + this + fromClause
}

// approxtopk_sql
func duckdbApproxTopKSQL(g *Generator, e *exp.Expression) string {
	g.unsupported("APPROX_TOP_K cannot be transpiled to DuckDB due to incompatible return types. ")
	return g.functionFallbackSQL(e)
}

// fromiso8601timestamp_sql
func duckdbFromISO8601TimestampSQL(g *Generator, e *exp.Expression) string {
	return g.sql(dlhCastType(e.This(), exp.DTypeTIMESTAMPTZ, f3BaseTypeMapping, true))
}

// strposition_sql
func duckdbStrpositionSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	substr := e.GetExpr("substr")
	position := e.GetExpr("position")

	// For BINARY/BLOB: DuckDB's STRPOS doesn't support BLOB types
	// Convert to HEX strings, use STRPOS, then convert hex position to byte position
	if duckdbIsBinary(this) {
		// Build expression: STRPOS(HEX(haystack), HEX(needle))
		hexStrpos := exp.New(exp.StrPosition,
			"this", exp.New(exp.Hex, "this", this),
			"substr", exp.New(exp.Hex, "this", substr),
		)

		return g.sql(dlhCastType(
			f4Binop(exp.Div, f4Binop(exp.Add, hexStrpos, dlhNum("1")), dlhNum("2")),
			exp.DTypeINT, f3BaseTypeMapping, true))
	}

	// For VARCHAR: handle clamp_position
	if truthyValue(e.Get("clamp_position")) && position != nil {
		e = e.Copy()
		e.Set("position", exp.New(exp.If,
			"this", exp.New(exp.LTE, "this", position, "expression", dlhNum("0")),
			"true", dlhNum("1"),
			"false", position.Copy(),
		))
	}

	return strpositionSQL(g, e, "STRPOS", false, false, true)
}

// substring_sql
func duckdbSubstringSQL(g *Generator, e *exp.Expression) string {
	if truthyValue(e.Get("zero_start")) {
		var start, length any
		if s := e.GetExpr("start"); s != nil {
			start = exp.New(exp.If, "this", f4Binop(exp.EQ, s, dlhNum("0")), "true", dlhNum("1"), "false", s)
		}
		if l := e.GetExpr("length"); l != nil {
			length = exp.New(exp.If, "this", f4Binop(exp.LT, l, dlhNum("0")), "true", dlhNum("0"), "false", l)
		}

		return g.funcSQL("SUBSTRING", e.Get("this"), start, length)
	}

	return g.functionFallbackSQL(e)
}

// strtotime_sql
func duckdbStrtotimeSQL(g *Generator, e *exp.Expression) string {
	// Check if target_type requires TIMESTAMPTZ (for LTZ/TZ variants)
	targetType := e.GetExpr("target_type")
	needsTz := false
	if targetType != nil {
		if dt, ok := targetType.Get("this").(exp.DType); ok {
			needsTz = dt == exp.DTypeTIMESTAMPLTZ || dt == exp.DTypeTIMESTAMPTZ
		}
	}

	if truthyValue(e.Get("safe")) {
		formattedTime := g.formatTime(e)
		castType := exp.DTypeTIMESTAMP
		if needsTz {
			castType = exp.DTypeTIMESTAMPTZ
		}
		return g.sql(exp.New(exp.Cast,
			"this", g.funcSQL("TRY_STRPTIME", e.Get("this"), formattedTime),
			"to", dlhDataType(castType)))
	}

	baseSQL := strToTimeSQL(g, e)
	if needsTz {
		return g.sql(exp.New(exp.Cast, "this", baseSQL, "to", dlhDataType(exp.DTypeTIMESTAMPTZ)))
	}
	return baseSQL
}

// strtodate_sql
func duckdbStrtodateSQL(g *Generator, e *exp.Expression) string {
	formattedTime := g.formatTime(e)
	functionName := "STRPTIME"
	if truthyValue(e.Get("safe")) {
		functionName = "TRY_STRPTIME"
	}
	return g.sql(exp.New(exp.Cast,
		"this", g.funcSQL(functionName, e.Get("this"), formattedTime),
		"to", dlhDataType(exp.DTypeDATE)))
}

// parsetime_sql
func duckdbParsetimeSQL(g *Generator, e *exp.Expression) string {
	formattedTime := g.formatTime(e)
	return g.sql(exp.New(exp.Cast,
		"this", g.funcSQL("STRPTIME", e.Get("this"), formattedTime),
		"to", dlhDataType(exp.DTypeTIME)))
}

// tsordstotime_sql
func duckdbTsOrDsToTimeSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	timeFormat := g.formatTime(e)
	safe := truthyValue(e.Get("safe"))
	timeType := dlhDataType(exp.DTypeTIME)
	castKind := exp.Cast
	if safe {
		castKind = exp.TryCast
	}

	if timeFormat != "" {
		funcName := "STRPTIME"
		if safe {
			funcName = "TRY_STRPTIME"
		}
		strptime := exp.New(exp.Anonymous, "this", funcName, "expressions", []any{this, timeFormat})
		return g.sql(exp.New(castKind, "this", strptime, "to", timeType))
	}

	if this.Is(exp.TsOrDsToTime) || duckdbIsType(this, exp.DTypeTIME) {
		return g.sql(this)
	}

	return g.sql(exp.New(castKind, "this", this, "to", timeType))
}

// currentdate_sql
func duckdbCurrentDateSQL(g *Generator, e *exp.Expression) string {
	if e.This() == nil {
		return "CURRENT_DATE"
	}

	expr := exp.New(exp.Cast,
		"this", exp.New(exp.AtTimeZone, "this", exp.New(exp.CurrentTimestamp), "zone", e.This()),
		"to", dlhDataType(exp.DTypeDATE),
	)
	return g.sql(expr)
}

// checkjson_sql
func duckdbCheckJsonSQL(g *Generator, e *exp.Expression) string {
	arg := e.This()
	return g.sql(duckdbElse(duckdbWhen(duckdbCase(nil),
		f4Or(true,
			duckdbIsNull(arg),
			f4Binop(exp.EQ, arg, dlhStr("")),
			exp.New(exp.Anonymous, "this", "json_valid", "expressions", []any{arg}),
		),
		exp.NewNull(),
	), dlhStr("Invalid JSON")))
}

// parsejson_sql
func duckdbParsejsonSQL(g *Generator, e *exp.Expression) string {
	arg := e.This()
	if truthyValue(e.Get("safe")) {
		return g.sql(duckdbElse(duckdbWhen(duckdbCase(nil),
			exp.New(exp.Anonymous, "this", "json_valid", "expressions", []any{arg}),
			dlhCastType(arg.Copy(), exp.DTypeJSON, f3BaseTypeMapping, true),
		), exp.NewNull()))
	}
	return g.funcSQL("JSON", arg)
}

// unicode_sql
func duckdbUnicodeSQL(g *Generator, e *exp.Expression) string {
	if truthyValue(e.Get("empty_is_zero")) {
		return g.sql(duckdbElse(duckdbWhen(duckdbCase(nil),
			f4Binop(exp.EQ, e.This(), dlhStr("")),
			dlhNum("0"),
		), exp.New(exp.Anonymous, "this", "UNICODE", "expressions", []any{e.This()})))
	}

	return g.funcSQL("UNICODE", e.Get("this"))
}

// stripnullvalue_sql
func duckdbStripNullValueSQL(g *Generator, e *exp.Expression) string {
	return g.sql(duckdbElse(duckdbWhen(duckdbCase(nil),
		f4Binop(exp.EQ,
			exp.New(exp.Anonymous, "this", "json_type", "expressions", []any{e.This()}),
			dlhStr("NULL")),
		exp.NewNull(),
	), e.This()))
}

// trunc_sql
func duckdbTruncSQL(g *Generator, e *exp.Expression) string {
	decimals := e.GetExpr("decimals")
	if truthyValue(e.Get("fractions_supported")) && decimals != nil &&
		!duckdbIsType(decimals, exp.DTypeINT) {
		decimals = dlhCastType(decimals, exp.DTypeINT, g.settings.TypeMapping, true)
	}

	return g.funcSQL("TRUNC", e.Get("this"), decimals)
}

// normal_sql
func duckdbNormalSQL(g *Generator, e *exp.Expression) string {
	mean := e.This()
	stddev := e.GetExpr("stddev")
	gen := e.GetExpr("gen")

	// Build two uniform random values [0, 1) for Box-Muller transform
	var u1, u2 string
	if gen.Is(exp.Rand) && gen.This() == nil {
		u1 = g.sql(exp.New(exp.Rand))
		u2 = g.sql(exp.New(exp.Rand))
	} else {
		// Seeded: derive two values using HASH with different inputs
		seed := gen
		if gen.Is(exp.Rand) {
			seed = gen.This()
		}
		u1 = duckdbReplacePlaceholders(duckdbSeededRandomTemplate, "$seed", g.sql(seed))
		u2 = duckdbReplacePlaceholders(duckdbSeededRandomTemplate,
			"$seed", g.sql(exp.New(exp.Add, "this", seed.Copy(), "expression", dlhNum("1"))))
	}

	return duckdbReplacePlaceholders(duckdbNormalTemplate,
		"$mean", g.sql(mean), "$stddev", g.sql(stddev), "$u1", u1, "$u2", u2)
}

// uniform_sql
func duckdbUniformSQL(g *Generator, e *exp.Expression) string {
	minVal := e.This()
	maxVal := e.Expr()
	gen := e.GetExpr("gen")

	// Determine if result should be integer (both bounds are integers).
	isIntResult := f4IsInt(minVal) && f4IsInt(maxVal)

	// Build the random value expression [0, 1)
	var randomExpr *exp.Expression
	if !gen.Is(exp.Rand) {
		// Seed value: (ABS(HASH(seed)) % 1000000) / 1000000.0
		randomExpr = exp.New(exp.Div,
			"this", exp.New(exp.Paren, "this", exp.New(exp.Mod,
				"this", exp.New(exp.Abs, "this", exp.New(exp.Anonymous, "this", "HASH", "expressions", []any{gen})),
				"expression", dlhNum("1000000"),
			)),
			"expression", dlhNum("1000000.0"),
		)
	} else {
		randomExpr = exp.New(exp.Rand)
	}

	// Build: min + random * (max - min [+ 1 for int])
	rangeExpr := exp.New(exp.Sub, "this", maxVal, "expression", minVal)
	if isIntResult {
		rangeExpr = exp.New(exp.Add, "this", rangeExpr, "expression", dlhNum("1"))
	}

	result := exp.New(exp.Add,
		"this", minVal,
		"expression", exp.New(exp.Mul, "this", randomExpr, "expression", exp.New(exp.Paren, "this", rangeExpr)),
	)

	if isIntResult {
		result = exp.New(exp.Cast, "this", exp.New(exp.Floor, "this", result), "to", dlhDataType(exp.DTypeBIGINT))
	}

	return g.sql(result)
}

// timefromparts_sql
func duckdbTimeFromPartsSQL(g *Generator, e *exp.Expression) string {
	nano := e.GetExpr("nano")
	overflow := truthyValue(e.Get("overflow"))

	// Snowflake's TIME_FROM_PARTS supports overflow
	if overflow {
		hour := e.GetExpr("hour")
		minute := e.GetExpr("min")
		sec := e.GetExpr("sec")

		// Check if values are within normal ranges - use MAKE_TIME for efficiency
		if nano == nil && f4IsInt(hour) && f4IsInt(minute) && f4IsInt(sec) {
			hVal := dlhIntLiteralValue(hour)
			mVal := dlhIntLiteralValue(minute)
			sVal := dlhIntLiteralValue(sec)
			if 0 <= hVal && hVal <= 23 && 0 <= mVal && mVal <= 59 && 0 <= sVal && sVal <= 59 {
				return renameFunc("MAKE_TIME")(g, e)
			}
		}

		// Overflow or nanoseconds detected - use INTERVAL arithmetic
		if nano != nil {
			sec = f4Binop(exp.Add, sec, f4Binop(exp.Div, nano.Pop(), dlhNum("1000000000.0")))
		}

		totalSeconds := f4Binop(exp.Add,
			f4Binop(exp.Add,
				f4Binop(exp.Mul, hour, dlhNum("3600")),
				f4Binop(exp.Mul, minute, dlhNum("60"))),
			sec)

		return g.sql(exp.New(exp.Add,
			"this", exp.New(exp.Cast, "this", dlhStr("00:00:00"), "to", dlhDataType(exp.DTypeTIME)),
			"expression", exp.New(exp.Interval, "this", totalSeconds, "unit", exp.NewVar("SECOND")),
		))
	}

	// Default: MAKE_TIME
	if nano != nil {
		e.Set("sec", f4Binop(exp.Add, e.GetExpr("sec"), f4Binop(exp.Div, nano.Pop(), dlhNum("1000000000.0"))))
	}

	return renameFunc("MAKE_TIME")(g, e)
}

// Mappings for EXTRACT/DATE_PART transpilation
var duckdbExtractStrftimeMappings = map[string][2]string{
	"WEEKISO":       {"%V", "INTEGER"},
	"YEAROFWEEK":    {"%G", "INTEGER"},
	"YEAROFWEEKISO": {"%G", "INTEGER"},
	"NANOSECOND":    {"%n", "BIGINT"},
}

// Maps epoch-based specifiers to DuckDB epoch functions
var duckdbExtractEpochMappings = map[string]string{
	"EPOCH_SECOND":      "EPOCH",
	"EPOCH_MILLISECOND": "EPOCH_MS",
	"EPOCH_MICROSECOND": "EPOCH_US",
	"EPOCH_NANOSECOND":  "EPOCH_NS",
}

func duckdbCastTypeFromStr(s string) *exp.Expression {
	switch s {
	case "INTEGER":
		return dlhDataType(exp.DTypeINT)
	case "BIGINT":
		return dlhDataType(exp.DTypeBIGINT)
	}
	return dlhDataType(exp.DType(s))
}

// extract_sql
func duckdbExtractSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	datetimeExpr := e.Expr()

	// TIMESTAMPTZ extractions may produce different results between Snowflake and DuckDB
	// because Snowflake applies server timezone while DuckDB uses local timezone
	if duckdbIsType(datetimeExpr, exp.DTypeTIMESTAMPTZ, exp.DTypeTIMESTAMPLTZ) {
		g.unsupported("EXTRACT from TIMESTAMPTZ / TIMESTAMPLTZ may produce different results due to timezone handling differences")
	}

	partName := strings.ToUpper(this.Name())

	if mapping, ok := duckdbExtractStrftimeMappings[partName]; ok {
		format, castType := mapping[0], mapping[1]

		// Problem: strftime doesn't accept TIME and there's no NANOSECOND function
		// So, for NANOSECOND with TIME, fallback to MICROSECOND * 1000
		isNanoTime := partName == "NANOSECOND" && duckdbIsType(datetimeExpr, exp.DTypeTIME, exp.DTypeTIMETZ)

		if isNanoTime {
			g.unsupported("Parameter NANOSECOND is not supported with TIME type in DuckDB")
			return g.sql(dlhCast(
				exp.New(exp.Mul,
					"this", exp.New(exp.Extract, "this", exp.NewVar("MICROSECOND"), "expression", datetimeExpr),
					"expression", dlhNum("1000"),
				),
				duckdbCastTypeFromStr(castType), f3BaseTypeMapping, true))
		}

		// For NANOSECOND, cast to TIMESTAMP_NS to preserve nanosecond precision
		strftimeInput := datetimeExpr
		if partName == "NANOSECOND" {
			strftimeInput = dlhCastType(datetimeExpr, exp.DTypeTIMESTAMP_NS, f3BaseTypeMapping, true)
		}

		return g.sql(dlhCast(
			exp.New(exp.Anonymous, "this", "STRFTIME", "expressions", []any{strftimeInput, dlhStr(format)}),
			duckdbCastTypeFromStr(castType), f3BaseTypeMapping, true))
	}

	if funcName, ok := duckdbExtractEpochMappings[partName]; ok {
		result := exp.New(exp.Anonymous, "this", funcName, "expressions", []any{datetimeExpr})
		// EPOCH returns float, cast to BIGINT for integer result
		if partName == "EPOCH_SECOND" {
			result = dlhCastType(result, exp.DTypeBIGINT, f3BaseTypeMapping, true)
		}
		return g.sql(result)
	}

	return g.extractSQL(e)
}

// timestampfromparts_sql
func duckdbTimestampFromPartsSQL(g *Generator, e *exp.Expression) string {
	// Check if this is the date/time expression form: TIMESTAMP_FROM_PARTS(date_expr, time_expr)
	dateExpr := e.This()
	timeExpr := e.Expr()

	if dateExpr != nil && timeExpr != nil {
		// In DuckDB, DATE + TIME produces TIMESTAMP
		return g.sql(exp.New(exp.Add, "this", dateExpr, "expression", timeExpr))
	}

	// Component-based form: TIMESTAMP_FROM_PARTS(year, month, day, hour, minute, second, ...)
	sec := e.GetExpr("sec")
	if sec == nil {
		// This shouldn't happen with valid input, but handle gracefully
		return renameFunc("MAKE_TIMESTAMP")(g, e)
	}

	milli := e.GetExpr("milli")
	if milli != nil {
		sec = f4Binop(exp.Add, sec, f4Binop(exp.Div, milli.Pop(), dlhNum("1000.0")))
	}

	nano := e.GetExpr("nano")
	if nano != nil {
		sec = f4Binop(exp.Add, sec, f4Binop(exp.Div, nano.Pop(), dlhNum("1000000000.0")))
	}

	if milli != nil || nano != nil {
		e.Set("sec", sec)
	}

	return renameFunc("MAKE_TIMESTAMP")(g, e)
}

// timestampltzfromparts_sql (@unsupported_args("nano"))
func duckdbTimestampLtzFromPartsSQL(g *Generator, e *exp.Expression) string {
	g.f3UnsupportedArgs(e, "nano")

	// Pop nano so rename_func only passes args that MAKE_TIMESTAMP accepts
	if nano := e.GetExpr("nano"); nano != nil {
		nano.Pop()
	}

	timestamp := renameFunc("MAKE_TIMESTAMP")(g, e)
	return "CAST(" + timestamp + " AS TIMESTAMPTZ)"
}

// timestamptzfromparts_sql (@unsupported_args("nano"))
func duckdbTimestampTzFromPartsSQL(g *Generator, e *exp.Expression) string {
	g.f3UnsupportedArgs(e, "nano")

	// Extract zone before popping
	zone := e.GetExpr("zone")
	// Pop zone and nano so rename_func only passes args that MAKE_TIMESTAMP accepts
	if zone != nil {
		zone = zone.Pop()
	}

	if nano := e.GetExpr("nano"); nano != nil {
		nano.Pop()
	}

	timestamp := renameFunc("MAKE_TIMESTAMP")(g, e)

	if zone != nil {
		// Use AT TIME ZONE to apply the explicit timezone
		return timestamp + " AT TIME ZONE " + g.sql(zone)
	}

	return timestamp
}

// tablesample_sql ("" tablesampleKeyword mirrors Python None)
func duckdbTablesampleSQL(g *Generator, e *exp.Expression, tablesampleKeyword string) string {
	if !e.Parent().Is(exp.Select) {
		// This sample clause only applies to a single source, not the entire resulting relation
		tablesampleKeyword = "TABLESAMPLE"
	}

	if truthyValue(e.Get("size")) {
		method := e.GetExpr("method")
		if method != nil && strings.ToUpper(method.Name()) != "RESERVOIR" {
			g.unsupported(fmt.Sprintf(
				"Sampling method %s is not supported with a discrete sample count, defaulting to reservoir sampling",
				dlhPyStr(method)))
			e.Set("method", exp.NewVar("RESERVOIR"))
		}
	}

	return g.tablesampleSQLKeyword(e, tablesampleKeyword)
}

// join_sql
func duckdbJoinSQL(g *Generator, e *exp.Expression) string {
	kind := strings.ToUpper(e.Text("kind"))
	if !truthyValue(e.Get("using")) && !truthyValue(e.Get("on")) &&
		e.Text("method") == "" &&
		(kind == "" || kind == "INNER" || kind == "OUTER") {
		// Some dialects support `LEFT/INNER JOIN UNNEST(...)` without an explicit ON clause
		// DuckDB doesn't, but we can just add a dummy ON clause that is always true
		if e.This().Is(exp.Unnest) {
			e.Set("on", exp.NewTrue())
			return g.joinSQL(e)
		}

		e.Set("side", nil)
		e.Set("kind", nil)
	}

	return g.joinSQL(e)
}

// countif_sql: Python emits COUNT_IF for dialect.version >= (1, 2) (the
// default); the count_if_to_sum fallback applies only to explicit older
// versions, which the Go port doesn't support.
func duckdbCountIfSQL(g *Generator, e *exp.Expression) string {
	return g.functionFallbackSQL(e)
}

// bracket_sql: the dialect.version < (1, 2) compatibility shim is not
// reachable without version settings; defer to the base implementation.
func duckdbBracketSQL(g *Generator, e *exp.Expression) string {
	return g.bracketSQL(e)
}

// withingroup_sql
func duckdbWithingroupSQL(g *Generator, e *exp.Expression) string {
	fn := e.This()

	// For ARRAY_AGG, DuckDB requires ORDER BY inside the function, not in WITHIN GROUP
	// Transform: ARRAY_AGG(x) WITHIN GROUP (ORDER BY y) -> ARRAY_AGG(x ORDER BY y)
	if fn.Is(exp.ArrayAgg) {
		order := e.Expr()
		if !order.Is(exp.Order) {
			return g.sql(fn)
		}

		// Save the original column for FILTER clause (before wrapping with Order)
		originalThis := fn.This()

		// Move ORDER BY inside ARRAY_AGG by wrapping its argument with Order
		fn.Set("this", exp.New(exp.Order,
			"this", fn.This().Copy(),
			"expressions", order.GetList("expressions"),
		))

		// Generate the ARRAY_AGG function with ORDER BY and add FILTER clause if needed
		arrayAggSQL := g.functionFallbackSQL(fn)
		return g.addArrayaggNullFilter(arrayAggSQL, fn, originalThis)
	}

	// For other functions (like PERCENTILES), use existing logic
	expressionSQL := g.sql(e, "expression")

	if fn.Is(exp.PercentileCont, exp.PercentileDisc) {
		// Make the order key the first arg and slide the fraction to the right
		// https://duckdb.org/docs/sql/aggregates#ordered-set-aggregate-functions
		orderCol := e.Find(exp.Ordered)
		if orderCol != nil {
			fn.Set("expression", fn.This())
			fn.Set("this", orderCol.This())
		}
	}

	this := strings.TrimRight(g.sql(e, "this"), ")")

	return this + expressionSQL + ")"
}

// length_sql
func duckdbLengthSQL(g *Generator, e *exp.Expression) string {
	arg := e.This()

	// Dialects like BQ and Snowflake also accept binary values as args, so
	// DDB will attempt to infer the type or resort to case/when resolution
	if !truthyValue(e.Get("binary")) || (arg.Is(exp.Literal) && arg.IsString()) {
		return g.funcSQL("LENGTH", arg)
	}

	// Python annotates `arg` here (literal/cast inference only in the Go port)
	if duckdbAnnotatedIsType(arg, duckdbTextTypes...) {
		return g.funcSQL("LENGTH", arg)
	}

	// We need these casts to make duckdb's static type checker happy
	blob := dlhCastType(arg, exp.DTypeVARBINARY, f3BaseTypeMapping, true)
	varchar := dlhCastType(arg, exp.DTypeVARCHAR, f3BaseTypeMapping, true)

	caseExpr := duckdbElse(duckdbWhen(
		duckdbCase(exp.New(exp.Anonymous, "this", "TYPEOF", "expressions", []any{arg})),
		dlhStr("BLOB"), exp.New(exp.ByteLength, "this", blob),
	), exp.New(exp.Anonymous, "this", "LENGTH", "expressions", []any{varchar}))
	return g.sql(caseExpr)
}

// bitlength_sql
func duckdbBitLengthSQL(g *Generator, e *exp.Expression) string {
	arg := e.This()
	if !duckdbIsBinary(arg) {
		return g.funcSQL("BIT_LENGTH", arg)
	}

	blob := dlhCastType(arg, exp.DTypeVARBINARY, f3BaseTypeMapping, true)
	return g.sql(f4Binop(exp.Mul, exp.New(exp.ByteLength, "this", blob), dlhNum("8")))
}

// chr_sql (default name="CHR")
func duckdbChrSQL(g *Generator, e *exp.Expression) string {
	arg := e.Expressions()[0]
	if duckdbIsType(arg, duckdbRealTypes...) {
		arg = dlhCastType(arg, exp.DTypeINT, f3BaseTypeMapping, true)
	}
	return g.funcSQL("CHR", arg)
}

// collation_sql
func duckdbCollationSQL(g *Generator, e *exp.Expression) string {
	g.unsupported("COLLATION function is not supported by DuckDB")
	return g.functionFallbackSQL(e)
}

// collate_sql
func duckdbCollateSQL(g *Generator, e *exp.Expression) string {
	if !e.Expr().IsString() {
		return g.collateSQL(e)
	}

	raw := e.Expr().Name()
	if raw == "" {
		return g.sql(e.This())
	}

	var parts []string
	for _, part := range strings.Split(raw, "-") {
		lower := strings.ToLower(part)
		if !duckdbSnowflakeCollationDefaults[lower] {
			if duckdbSnowflakeCollationUnsupported[lower] {
				g.unsupported(fmt.Sprintf("Snowflake collation specifier '%s' has no DuckDB equivalent", part))
			}
			parts = append(parts, lower)
		}
	}

	if len(parts) == 0 {
		return g.sql(e.This())
	}
	return g.collateSQL(exp.New(exp.Collate,
		"this", e.This(), "expression", exp.NewVar(strings.Join(parts, "."))))
}

// _validate_regexp_flags ("" mirrors Python None)
func duckdbValidateRegexpFlags(g *Generator, flags *exp.Expression, supportedFlags string) string {
	if flags == nil {
		return ""
	}

	if !flags.IsString() {
		g.unsupported("Non-literal regexp flags are not fully supported in DuckDB")
		return ""
	}

	flagStr := flags.GetString("this")
	var unsupportedSet []string
	seen := map[string]bool{}
	for _, f := range flagStr {
		if !strings.ContainsRune(supportedFlags, f) && !seen[string(f)] {
			seen[string(f)] = true
			unsupportedSet = append(unsupportedSet, string(f))
		}
	}

	if len(unsupportedSet) > 0 {
		// Python prints sorted(set(...)) with repr quotes: ['x', 'y']
		sortStrings(unsupportedSet)
		quoted := make([]string, len(unsupportedSet))
		for i, s := range unsupportedSet {
			quoted[i] = "'" + s + "'"
		}
		g.unsupported(fmt.Sprintf("Regexp flags [%s] are not supported in this context", strings.Join(quoted, ", ")))
	}

	var kept strings.Builder
	for _, f := range flagStr {
		if strings.ContainsRune(supportedFlags, f) {
			kept.WriteRune(f)
		}
	}
	return kept.String()
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// regexpcount_sql
func duckdbRegexpCountSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	pattern := e.Expr()
	position := e.GetExpr("position")
	parameters := e.GetExpr("parameters")

	// Validate flags - only "ims" flags are supported for embedded patterns
	validatedFlags := duckdbValidateRegexpFlags(g, parameters, "ims")

	if position != nil {
		this = exp.New(exp.Substring, "this", this, "start", position)
	}

	// Embed flags in pattern (REGEXP_EXTRACT_ALL doesn't support flags argument)
	if validatedFlags != "" {
		pattern = exp.New(exp.Concat, "expressions", []any{dlhStr("(?" + validatedFlags + ")"), pattern})
	}

	// Handle empty pattern: Snowflake returns 0, DuckDB would match between every character
	result := duckdbElse(duckdbWhen(duckdbCase(nil),
		exp.New(exp.EQ, "this", pattern, "expression", dlhStr("")),
		dlhNum("0"),
	), exp.New(exp.Length,
		"this", exp.New(exp.Anonymous, "this", "REGEXP_EXTRACT_ALL", "expressions", []any{this, pattern})))

	return g.sql(result)
}

// regexpreplace_sql
func duckdbRegexpReplaceSQL(g *Generator, e *exp.Expression) string {
	subject := e.This()
	pattern := e.Expr()
	replacement := e.GetExpr("replacement")
	if replacement == nil {
		replacement = dlhStr("")
	}
	position := e.GetExpr("position")
	occurrence := e.GetExpr("occurrence")
	modifiers := e.GetExpr("modifiers")

	validatedFlags := duckdbValidateRegexpFlags(g, modifiers, "cimsg")

	// Handle occurrence (only literals supported)
	if occurrence != nil && !f4IsInt(occurrence) {
		g.unsupported("REGEXP_REPLACE with non-literal occurrence")
	} else {
		occurrenceVal := 0
		if occurrence != nil && f4IsInt(occurrence) {
			occurrenceVal = dlhIntLiteralValue(occurrence)
		}
		if occurrenceVal > 1 {
			g.unsupported(fmt.Sprintf("REGEXP_REPLACE occurrence=%d not supported", occurrenceVal))
		} else if occurrenceVal == 0 && !strings.Contains(validatedFlags, "g") &&
			!truthyValue(e.Get("single_replace")) {
			// flag duckdb to do either all or none, single_replace check is for duckdb round trip
			validatedFlags += "g"
		}
	}

	// Handle position (only literals supported)
	var prefix *exp.Expression
	if position != nil && !f4IsInt(position) {
		g.unsupported("REGEXP_REPLACE with non-literal position")
	} else if position != nil && f4IsInt(position) && dlhIntLiteralValue(position) > 1 {
		pos := dlhIntLiteralValue(position)
		prefix = exp.New(exp.Substring,
			"this", subject, "start", dlhNum("1"), "length", dlhNum(strconv.Itoa(pos-1)))
		subject = exp.New(exp.Substring, "this", subject, "start", dlhNum(strconv.Itoa(pos)))
	}

	var flagsArg any
	if validatedFlags != "" {
		flagsArg = dlhStr(validatedFlags)
	}
	result := exp.New(exp.Anonymous, "this", "REGEXP_REPLACE",
		"expressions", []any{subject, pattern, replacement, flagsArg})

	if prefix != nil {
		result = exp.New(exp.Concat, "expressions", []any{prefix, result})
	}

	return g.sql(result)
}

// regexplike_sql
func duckdbRegexpLikeSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	pattern := e.Expr()
	flag := e.GetExpr("flag")

	if truthyValue(e.Get("full_match")) {
		validatedFlags := duckdbValidateRegexpFlags(g, flag, "cims")
		var flagArg any
		if validatedFlags != "" {
			flagArg = dlhStr(validatedFlags)
		}
		return g.funcSQL("REGEXP_FULL_MATCH", this, pattern, flagArg)
	}

	return g.funcSQL("REGEXP_MATCHES", this, pattern, flag)
}

// levenshtein_sql (@unsupported_args("ins_cost", "del_cost", "sub_cost"))
func duckdbLevenshteinSQL(g *Generator, e *exp.Expression) string {
	g.f3UnsupportedArgs(e, "ins_cost", "del_cost", "sub_cost")

	this := e.This()
	expr := e.Expr()
	maxDist := e.GetExpr("max_dist")

	if maxDist == nil {
		return g.funcSQL("LEVENSHTEIN", this, expr)
	}

	// Emulate Snowflake semantics: if distance > max_dist, return max_dist
	levenshtein := exp.New(exp.Levenshtein, "this", this, "expression", expr)
	return g.sql(exp.New(exp.Least, "this", levenshtein, "expressions", []any{maxDist}))
}

// pad_sql
func duckdbPadSQL(g *Generator, e *exp.Expression) string {
	stringArg := e.This()
	fillArg := e.GetExpr("fill_pattern")
	if fillArg == nil {
		fillArg = dlhStr(" ")
	}

	if duckdbIsBinary(stringArg) || duckdbIsBinary(fillArg) {
		lengthArg := e.Expr()
		isLeft := truthyValue(e.Get("is_left"))

		inputLen := exp.New(exp.ByteLength, "this", stringArg)
		charsNeeded := f4Binop(exp.Sub, lengthArg, inputLen)
		padCount := exp.New(exp.Greatest,
			"this", dlhNum("0"), "expressions", []any{charsNeeded}, "ignore_nulls", true)
		repeatExpr := exp.New(exp.Repeat, "this", fillArg, "times", padCount)

		left, right := stringArg, repeatExpr
		if isLeft {
			left, right = right, left
		}

		result := exp.New(exp.DPipe, "this", left, "expression", right)
		return g.sql(result)
	}

	// For VARCHAR: Delegate to parent class (handles PAD_FILL_PATTERN_IS_REQUIRED)
	return g.padSQL(e)
}

// minhash_sql
func duckdbMinhashSQL(g *Generator, e *exp.Expression) string {
	k := e.This()
	exprs := e.Expressions()

	if len(exprs) != 1 || exprs[0].Is(exp.Star) {
		g.unsupported("MINHASH with multiple expressions or * requires manual query restructuring")
		args := []any{k}
		for _, x := range exprs {
			args = append(args, x)
		}
		return g.funcSQL("MINHASH", args...)
	}

	return "(" + duckdbReplacePlaceholders(duckdbMinhashTemplate,
		"$expr", g.sql(exprs[0]), "$k", g.sql(k)) + ")"
}

// minhashcombine_sql
func duckdbMinhashCombineSQL(g *Generator, e *exp.Expression) string {
	return "(" + duckdbReplacePlaceholders(duckdbMinhashCombineTemplate, "$expr", g.sql(e.This())) + ")"
}

// approximatesimilarity_sql
func duckdbApproximateSimilaritySQL(g *Generator, e *exp.Expression) string {
	return "(" + duckdbReplacePlaceholders(duckdbApproximateSimilarityTemplate, "$expr", g.sql(e.This())) + ")"
}

// arrayuniqueagg_sql
func duckdbArrayUniqueAggSQL(g *Generator, e *exp.Expression) string {
	return g.sql(exp.New(exp.Filter,
		"this", exp.New(exp.Anonymous, "this", "LIST", "expressions", []any{
			exp.New(exp.Distinct, "expressions", []any{e.This()}),
		}),
		"expression", exp.New(exp.Where, "this", f4Not(duckdbIsNull(e.This().Copy()), true)),
	))
}

// arrayunionagg_sql
func duckdbArrayUnionAggSQL(g *Generator, e *exp.Expression) string {
	g.unsupported("ARRAY_UNION_AGG is not supported in DuckDB")
	return g.functionFallbackSQL(e)
}

// arraydistinct_sql
func duckdbArrayDistinctSQL(g *Generator, e *exp.Expression) string {
	arr := e.This()
	fn := g.funcSQL("LIST_DISTINCT", arr)

	if truthyValue(e.Get("check_null")) {
		addNullToArray := exp.New(exp.Anonymous, "this", "LIST_APPEND", "expressions", []any{
			exp.New(exp.Anonymous, "this", "LIST_DISTINCT", "expressions", []any{
				exp.New(exp.ArrayCompact, "this", arr),
			}),
			exp.NewNull(),
		})
		return g.sql(exp.New(exp.If,
			"this", exp.New(exp.NEQ,
				"this", exp.New(exp.ArraySize, "this", arr),
				"expression", exp.New(exp.Anonymous, "this", "LIST_COUNT", "expressions", []any{arr})),
			"true", addNullToArray,
			"false", fn,
		))
	}

	return fn
}

// arrayintersect_sql
func duckdbArrayIntersectSQL(g *Generator, e *exp.Expression) string {
	if truthyValue(e.Get("is_multiset")) && len(e.Expressions()) == 2 {
		return duckdbArrayBagSQL(g, duckdbArrayIntersectionCondition,
			e.Expressions()[0], e.Expressions()[1])
	}
	return g.functionFallbackSQL(e)
}

// arrayexcept_sql
func duckdbArrayExceptSQL(g *Generator, e *exp.Expression) string {
	arr1, arr2 := e.This(), e.Expr()
	if truthyValue(e.Get("is_multiset")) {
		return duckdbArrayBagSQL(g, duckdbArrayExceptCondition, arr1, arr2)
	}
	return duckdbReplacePlaceholders(duckdbArrayExceptSetTemplate,
		"$arr1", g.sql(arr1), "$arr2", g.sql(arr2))
}

// arrayslice_sql
func duckdbArraySliceSQL(g *Generator, e *exp.Expression) string {
	start, end := e.GetExpr("start"), e.GetExpr("end")
	var startArg, endArg any
	if start != nil {
		startArg = start
	}
	if end != nil {
		endArg = end
	}

	if truthyValue(e.Get("zero_based")) {
		if start != nil {
			startArg = duckdbElse(duckdbWhen(duckdbCase(nil),
				exp.New(exp.GTE, "this", start.Copy(), "expression", dlhNum("0")),
				exp.New(exp.Add, "this", start.Copy(), "expression", dlhNum("1")),
			), start)
		}
		if end != nil {
			endArg = duckdbElse(duckdbWhen(duckdbCase(nil),
				exp.New(exp.LT, "this", end.Copy(), "expression", dlhNum("0")),
				exp.New(exp.Sub, "this", end.Copy(), "expression", dlhNum("1")),
			), end)
		}
	}

	return g.funcSQL("ARRAY_SLICE", e.Get("this"), startArg, endArg, e.Get("step"))
}

// arrayszip_sql
func duckdbArraysZipSQL(g *Generator, e *exp.Expression) string {
	args := e.Expressions()

	if len(args) == 0 {
		// Return [{}] - using MAP([], []) since DuckDB can't represent empty structs
		return g.sql(exp.New(exp.Array, "expressions", []any{
			exp.New(exp.Map,
				"keys", exp.New(exp.Array, "expressions", []any{}),
				"values", exp.New(exp.Array, "expressions", []any{})),
		}))
	}

	// Build placeholder values for template
	lengths := make([]*exp.Expression, len(args))
	for i, arg := range args {
		lengths[i] = exp.New(exp.Length, "this", arg)
	}
	var maxLen *exp.Expression
	if len(lengths) == 1 {
		maxLen = lengths[0]
	} else {
		maxLen = exp.New(exp.Greatest, "this", lengths[0], "expressions", exp.ToList(lengths[1:]))
	}

	// Empty struct with same schema: {'$1': NULL, '$2': NULL, ...}
	var emptyFields []any
	for i := range args {
		emptyFields = append(emptyFields, exp.New(exp.PropertyEQ,
			"this", dlhStr(fmt.Sprintf("$%d", i+1)), "expression", exp.NewNull()))
	}
	emptyStruct := exp.New(exp.Struct, "expressions", emptyFields)

	// Struct for transform: {'$1': COALESCE(arr1, [])[__i + 1], ...}
	// COALESCE wrapping handles NULL arrays - prevents invalid NULL[i] syntax
	index := f4Binop(exp.Add, exp.New(exp.Column, "this", exp.ToIdentifier("__i", nil)), dlhNum("1"))
	var transformFields []any
	for i, arg := range args {
		coalesced := exp.New(exp.Coalesce,
			"this", arg, "expressions", []any{exp.New(exp.Array, "expressions", []any{})})
		transformFields = append(transformFields, exp.New(exp.PropertyEQ,
			"this", dlhStr(fmt.Sprintf("$%d", i+1)),
			"expression", exp.New(exp.Bracket, "this", coalesced, "expressions", []any{index.Copy()})))
	}
	transformStruct := exp.New(exp.Struct, "expressions", transformFields)

	var nullChecks, emptyChecks []*exp.Expression
	for _, arg := range args {
		nullChecks = append(nullChecks, duckdbIsNull(arg))
		emptyChecks = append(emptyChecks, exp.New(exp.EQ,
			"this", exp.New(exp.Length, "this", arg), "expression", dlhNum("0")))
	}

	return g.sql(duckdbReplacePlaceholders(duckdbArraysZipTemplate,
		"$null_check", g.sql(f4Or(true, nullChecks...)),
		"$all_empty_check", g.sql(f4And(true, emptyChecks...)),
		"$empty_struct", g.sql(emptyStruct),
		"$max_len", g.sql(maxLen),
		"$transform_struct", g.sql(transformStruct),
	))
}

// lower_sql
func duckdbLowerSQL(g *Generator, e *exp.Expression) string {
	resultSQL := g.funcSQL("LOWER", duckdbCastToVarchar(e.This()))
	return duckdbGenWithCastToBlob(g, e, resultSQL)
}

// upper_sql
func duckdbUpperSQL(g *Generator, e *exp.Expression) string {
	resultSQL := g.funcSQL("UPPER", duckdbCastToVarchar(e.This()))
	return duckdbGenWithCastToBlob(g, e, resultSQL)
}

// reverse_sql
func duckdbReverseSQL(g *Generator, e *exp.Expression) string {
	resultSQL := g.funcSQL("REVERSE", duckdbCastToVarchar(e.This()))
	return duckdbGenWithCastToBlob(g, e, resultSQL)
}

// _left_right_sql
func duckdbLeftRightSQL(g *Generator, e *exp.Expression, funcName string) string {
	arg := e.This()
	length := e.Expr()
	isBinary := duckdbIsBinary(arg)

	var result *exp.Expression
	if isBinary {
		// LEFT/RIGHT(blob, n) becomes UNHEX(LEFT/RIGHT(HEX(blob), n * 2))
		// Each byte becomes 2 hex chars, so multiply length by 2
		hexArg := exp.New(exp.Hex, "this", arg)
		hexLength := exp.New(exp.Mul, "this", length, "expression", dlhNum("2"))
		result = exp.New(exp.Unhex,
			"this", exp.New(exp.Anonymous, "this", funcName, "expressions", []any{hexArg, hexLength}))
	} else {
		result = exp.New(exp.Anonymous, "this", funcName, "expressions", []any{arg, length})
	}

	if truthyValue(e.Get("negative_length_returns_empty")) {
		var empty *exp.Expression = dlhStr("")
		if isBinary {
			empty = exp.New(exp.Unhex, "this", empty)
		}
		result = duckdbElse(duckdbWhen(duckdbCase(nil),
			f4Binop(exp.LT, length, dlhNum("0")), empty), result)
	}

	return g.sql(result)
}

// left_sql
func duckdbLeftSQL(g *Generator, e *exp.Expression) string {
	return duckdbLeftRightSQL(g, e, "LEFT")
}

// right_sql
func duckdbRightSQL(g *Generator, e *exp.Expression) string {
	return duckdbLeftRightSQL(g, e, "RIGHT")
}

// rtrimmedlength_sql
func duckdbRtrimmedLengthSQL(g *Generator, e *exp.Expression) string {
	return g.funcSQL("LENGTH", exp.New(exp.Trim, "this", e.This(), "position", "TRAILING"))
}

// stuff_sql
func duckdbStuffSQL(g *Generator, e *exp.Expression) string {
	base := e.This()
	start := e.GetExpr("start")
	length := e.GetExpr("length")
	insertion := e.Expr()
	isBinary := duckdbIsBinary(base)

	var left, right *exp.Expression
	if isBinary {
		// DuckDB's SUBSTRING doesn't accept BLOB; operate on the HEX string instead
		// (each byte = 2 hex chars), then UNHEX back to BLOB
		base = exp.New(exp.Hex, "this", base)
		insertion = exp.New(exp.Hex, "this", insertion)
		left = exp.New(exp.Substring,
			"this", base.Copy(),
			"start", dlhNum("1"),
			"length", f4Binop(exp.Mul, f4Binop(exp.Sub, start.Copy(), dlhNum("1")), dlhNum("2")),
		)
		right = exp.New(exp.Substring,
			"this", base.Copy(),
			"start", f4Binop(exp.Add,
				f4Binop(exp.Mul,
					f4Binop(exp.Sub, f4Binop(exp.Add, start, length), dlhNum("1")),
					dlhNum("2")),
				dlhNum("1")),
		)
	} else {
		left = exp.New(exp.Substring,
			"this", base.Copy(),
			"start", dlhNum("1"),
			"length", f4Binop(exp.Sub, start.Copy(), dlhNum("1")),
		)
		right = exp.New(exp.Substring, "this", base.Copy(), "start", f4Binop(exp.Add, start, length))
	}
	result := exp.New(exp.DPipe,
		"this", exp.New(exp.DPipe, "this", left, "expression", insertion), "expression", right)

	if isBinary {
		result = exp.New(exp.Unhex, "this", result)
	}

	return g.sql(result)
}

// rand_sql
func duckdbRandSQL(g *Generator, e *exp.Expression) string {
	seed := e.This()
	if seed != nil {
		g.unsupported("RANDOM with seed is not supported in DuckDB")
	}

	lower := e.GetExpr("lower")
	upper := e.GetExpr("upper")

	if lower != nil && upper != nil {
		// scale DuckDB's [0,1) to the specified range
		rangeSize := f4Paren(f4Binop(exp.Sub, upper, lower), true)
		scaled := exp.New(exp.Add,
			"this", lower,
			"expression", f4Binop(exp.Mul, exp.New(exp.Anonymous, "this", "random"), rangeSize))

		// For now we assume that if bounds are set, return type is BIGINT. Snowflake/Teradata
		result := dlhCastType(scaled, exp.DTypeBIGINT, f3BaseTypeMapping, true)
		return g.sql(result)
	}

	// Default DuckDB behavior - just return RANDOM() as float
	return "RANDOM()"
}

// bytelength_sql
func duckdbByteLengthSQL(g *Generator, e *exp.Expression) string {
	arg := e.This()

	// Check if it's a text type (handles both literals and annotated expressions)
	if duckdbIsType(arg, duckdbTextTypes...) {
		return g.funcSQL("OCTET_LENGTH", exp.New(exp.Encode, "this", arg))
	}

	// Default: pass through as-is (conservative for DuckDB, handles binary and unannotated)
	return g.funcSQL("OCTET_LENGTH", arg)
}

// base64encode_sql
func duckdbBase64EncodeSQL(g *Generator, e *exp.Expression) string {
	// DuckDB TO_BASE64 requires BLOB input
	// Snowflake BASE64_ENCODE accepts both VARCHAR and BINARY - for VARCHAR it implicitly
	// encodes UTF-8 bytes. We add ENCODE unless the input is a binary type.
	result := e.This()

	// Check if input is a string type - ENCODE only accepts VARCHAR
	if duckdbIsType(result, duckdbTextTypes...) {
		result = exp.New(exp.Encode, "this", result)
	}

	result = exp.New(exp.ToBase64, "this", result)

	maxLineLength := e.GetExpr("max_line_length")
	alphabet := e.GetExpr("alphabet")

	// Handle custom alphabet by replacing standard chars with custom ones
	result = duckdbApplyBase64AlphabetReplacements(result, alphabet, false)

	// Handle max_line_length by inserting newlines every N characters
	lineLength := 0
	if maxLineLength.Is(exp.Literal) && maxLineLength.IsNumber() {
		lineLength = dlhIntLiteralValue(maxLineLength)
	}
	if lineLength > 0 {
		newline := exp.New(exp.Chr, "expressions", []any{dlhNum("10")})
		result = exp.New(exp.Trim,
			"this", exp.New(exp.RegexpReplace,
				"this", result,
				"expression", dlhStr(fmt.Sprintf("(.{%d})", lineLength)),
				"replacement", exp.New(exp.Concat, "expressions", []any{dlhStr(`\1`), newline.Copy()}),
			),
			"expression", newline,
			"position", "TRAILING",
		)
	}

	return g.sql(result)
}

// hex_sql
func duckdbHexSQL(g *Generator, e *exp.Expression) string {
	caseArg := e.GetExpr("case")

	if caseArg == nil {
		return g.funcSQL("HEX", e.Get("this"))
	}

	hexExpr := exp.New(exp.Hex, "this", e.This())
	return g.sql(duckdbElse(duckdbWhen(duckdbWhen(duckdbCase(nil),
		duckdbIsNull(caseArg), exp.NewNull()),
		f4Binop(exp.EQ, caseArg.Copy(), dlhNum("0")), exp.New(exp.Lower, "this", hexExpr.Copy())),
		hexExpr))
}

// replace_sql
func duckdbReplaceSQL(g *Generator, e *exp.Expression) string {
	resultSQL := g.funcSQL("REPLACE",
		duckdbCastToVarchar(e.This()),
		duckdbCastToVarchar(e.Expr()),
		duckdbCastToVarchar(e.GetExpr("replacement")),
	)
	return duckdbGenWithCastToBlob(g, e, resultSQL)
}

// _bitwise_op
func duckdbBitwiseOp(g *Generator, e *exp.Expression, op string) string {
	duckdbPrepareBinaryBitwiseArgs(e)
	resultSQL := g.binary(e, op)
	return duckdbGenWithCastToBlob(g, e, resultSQL)
}

// bitwisexor_sql
func duckdbBitwiseXorSQL(g *Generator, e *exp.Expression) string {
	duckdbPrepareBinaryBitwiseArgs(e)
	resultSQL := g.funcSQL("XOR", e.Get("this"), e.Get("expression"))
	return duckdbGenWithCastToBlob(g, e, resultSQL)
}

// objectinsert_sql
func duckdbObjectInsertSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	key := e.GetExpr("key")
	keySQL := ""
	if key != nil {
		keySQL = key.Name()
	}
	valueSQL := g.sql(e, "value")

	kvSQL := keySQL + " := " + valueSQL

	// If the input struct is empty e.g. transpiling OBJECT_INSERT(OBJECT_CONSTRUCT(), key, value) from Snowflake
	// then we can generate STRUCT_PACK which will build it since STRUCT_INSERT({}, key := value) is not valid DuckDB
	if this.Is(exp.Struct) && len(this.GetList("expressions")) == 0 {
		return g.funcSQL("STRUCT_PACK", kvSQL)
	}

	return g.funcSQL("STRUCT_INSERT", this, kvSQL)
}

// mapcat_sql
func duckdbMapCatSQL(g *Generator, e *exp.Expression) string {
	return duckdbReplacePlaceholders(duckdbMapcatTemplate,
		"$map1", g.sql(e.This()), "$map2", g.sql(e.Expr()))
}

// mapcontainskey_sql
func duckdbMapContainsKeySQL(g *Generator, e *exp.Expression) string {
	return g.funcSQL("ARRAY_CONTAINS",
		exp.New(exp.Anonymous, "this", "MAP_KEYS", "expressions", []any{e.GetExpr("key")}),
		e.Get("this"))
}

// mapdelete_sql
func duckdbMapDeleteSQL(g *Generator, e *exp.Expression) string {
	mapArg := e.This()
	keysToDelete := e.GetList("expressions")

	xDotKey := exp.New(exp.Dot,
		"this", exp.ToIdentifier("x", nil), "expression", exp.ToIdentifier("key", nil))

	lambdaExpr := exp.New(exp.Lambda,
		"this", f4Not(exp.New(exp.In, "this", xDotKey, "expressions", keysToDelete), true),
		"expressions", []any{exp.ToIdentifier("x", nil)},
	)
	result := exp.New(exp.Anonymous, "this", "MAP_FROM_ENTRIES", "expressions", []any{
		exp.New(exp.ArrayFilter,
			"this", exp.New(exp.Anonymous, "this", "MAP_ENTRIES", "expressions", []any{mapArg}),
			"expression", lambdaExpr),
	})
	return g.sql(result)
}

// mappick_sql
func duckdbMapPickSQL(g *Generator, e *exp.Expression) string {
	mapArg := e.This()
	keysToPick := e.Expressions()

	xDotKey := exp.New(exp.Dot,
		"this", exp.ToIdentifier("x", nil), "expression", exp.ToIdentifier("key", nil))

	var lambdaExpr *exp.Expression
	if len(keysToPick) == 1 && duckdbIsType(keysToPick[0], exp.DTypeARRAY) {
		lambdaExpr = exp.New(exp.Lambda,
			"this", exp.New(exp.Anonymous, "this", "ARRAY_CONTAINS", "expressions", []any{keysToPick[0], xDotKey}),
			"expressions", []any{exp.ToIdentifier("x", nil)},
		)
	} else {
		lambdaExpr = exp.New(exp.Lambda,
			"this", exp.New(exp.In, "this", xDotKey, "expressions", exp.ToList(keysToPick)),
			"expressions", []any{exp.ToIdentifier("x", nil)},
		)
	}

	result := exp.New(exp.Anonymous, "this", "MAP_FROM_ENTRIES", "expressions", []any{
		exp.New(exp.Anonymous, "this", "LIST_FILTER", "expressions", []any{
			exp.New(exp.Anonymous, "this", "MAP_ENTRIES", "expressions", []any{mapArg}),
			lambdaExpr,
		}),
	})
	return g.sql(result)
}

// mapsize_sql
func duckdbMapSizeSQL(g *Generator, e *exp.Expression) string {
	return g.funcSQL("CARDINALITY", e.Get("this"))
}

// mapinsert_sql (@unsupported_args("update_flag"))
func duckdbMapInsertSQL(g *Generator, e *exp.Expression) string {
	g.f3UnsupportedArgs(e, "update_flag")

	mapArg := e.This()
	key := e.Get("key")
	value := e.GetExpr("value")

	mapType := mapArg.Type()

	if value != nil {
		if mapType != nil && len(mapType.GetList("expressions")) > 1 {
			// Extract the value type from MAP(key_type, value_type)
			valueType := mapType.Expressions()[1]
			// Cast value to match the map's value type to avoid type conflicts
			value = dlhCast(value, valueType, f3BaseTypeMapping, true)
		}
		// else: polymorphic MAP case - no type parameters available, use value as-is
	}

	// Create a single-entry map for the new key-value pair
	newEntryStruct := exp.New(exp.Struct, "expressions", []any{
		exp.New(exp.PropertyEQ, "this", key, "expression", value),
	})
	newEntry := exp.New(exp.ToMap, "this", newEntryStruct)

	// Use MAP_CONCAT to merge the original map with the new entry
	// This automatically handles both insert and update cases
	result := exp.New(exp.Anonymous, "this", "MAP_CONCAT", "expressions", []any{mapArg, newEntry})

	return g.sql(result)
}

// startswith_sql
func duckdbStartsWithSQL(g *Generator, e *exp.Expression) string {
	return g.funcSQL("STARTS_WITH",
		duckdbCastToVarchar(e.This()),
		duckdbCastToVarchar(e.Expr()),
	)
}

// space_sql
func duckdbSpaceSQL(g *Generator, e *exp.Expression) string {
	// DuckDB's REPEAT requires BIGINT for the count parameter
	return g.sql(exp.New(exp.Repeat,
		"this", dlhStr(" "),
		"times", dlhCastType(e.This(), exp.DTypeBIGINT, f3BaseTypeMapping, true),
	))
}

// tablefromrows_sql
func duckdbTableFromRowsSQL(g *Generator, e *exp.Expression) string {
	// For GENERATOR, unwrap TABLE() - just emit the Generator (becomes RANGE)
	if e.This().Is(exp.Generator) {
		// Preserve alias, joins, and other table-level args
		table := exp.New(exp.Table,
			"this", e.This(),
			"alias", e.Get("alias"),
			"joins", e.Get("joins"),
		)
		return g.sql(table)
	}

	return g.tablefromrowsSQL(e)
}

// unnest_sql
func duckdbUnnestSQL(g *Generator, e *exp.Expression) string {
	explodeArray := truthyValue(e.Get("explode_array"))
	if explodeArray {
		// In BigQuery, UNNESTing a nested array leads to explosion of the top-level array & struct
		// This is transpiled to DDB by transforming "FROM UNNEST(...)" to "FROM (SELECT UNNEST(..., max_depth => 2))"
		e.Append("expressions", exp.New(exp.Kwarg,
			"this", exp.NewVar("max_depth"), "expression", dlhNum("2")))

		// If BQ's UNNEST is aliased, we transform it from a column alias to a table alias in DDB
		alias := e.GetExpr("alias")
		if alias.Is(exp.TableAlias) {
			e.Set("alias", nil)
			if cols := alias.GetList("columns"); len(cols) > 0 {
				alias = exp.New(exp.TableAlias, "this", seqGetDlh(cols, 0))
			}
		}

		unnestSQL := g.unnestSQL(e)
		sel := exp.New(exp.Subquery,
			"this", exp.New(exp.Select, "expressions", []any{unnestSQL}),
			"alias", alias)
		return g.sql(sel)
	}

	return g.unnestSQL(e)
}

func seqGetDlh(list []any, i int) any {
	if i < len(list) {
		return list[i]
	}
	return nil
}

// ignorenulls_sql
func duckdbIgnoreNullsSQL(g *Generator, e *exp.Expression) string {
	this := e.This()

	if this.Is(duckdbIgnoreRespectNullsWindowFunctions...) {
		// DuckDB should render IGNORE NULLS only for the general-purpose
		// window functions that accept it e.g. FIRST_VALUE(... IGNORE NULLS) OVER (...)
		return g.ignoreNullsSQL(e)
	}

	if this.Is(exp.First) {
		this = exp.New(exp.AnyValue, "this", this.This())
	}

	if !this.Is(exp.AnyValue, exp.ApproxQuantiles) {
		g.unsupported("IGNORE NULLS is not supported for non-window functions.")
	}

	return g.sql(this)
}

// split_sql
func duckdbSplitSQL(g *Generator, e *exp.Expression) string {
	baseFunc := exp.New(exp.Anonymous, "this", "STR_SPLIT", "expressions", []any{e.This(), e.Expr()})

	caseExpr := duckdbElse(duckdbCase(nil), baseFunc)
	needsCase := false

	if truthyValue(e.Get("null_returns_null")) {
		caseExpr = duckdbWhen(caseExpr, duckdbIsNull(e.Expr()), exp.NewNull())
		needsCase = true
	}

	if truthyValue(e.Get("empty_delimiter_returns_whole")) {
		// When delimiter is empty string, return input string as single array element
		arrayWithInput := exp.New(exp.Array, "expressions", []any{e.This().Copy()})
		caseExpr = duckdbWhen(caseExpr, f4Binop(exp.EQ, e.Expr(), dlhStr("")), arrayWithInput)
		needsCase = true
	}

	if needsCase {
		return g.sql(caseExpr)
	}
	return g.sql(baseFunc)
}

// splitpart_sql
func duckdbSplitPartSQL(g *Generator, e *exp.Expression) string {
	stringArg := e.This()
	delimiterArg := e.GetExpr("delimiter")
	partIndexArg := e.GetExpr("part_index")

	if delimiterArg != nil && partIndexArg != nil {
		// Handle Snowflake's "index 0 and 1 both return first element" behavior
		var partIndex *exp.Expression = partIndexArg
		if truthyValue(e.Get("part_index_zero_as_one")) {
			// Convert 0 to 1 for compatibility
			partIndex = exp.New(exp.Paren, "this", duckdbElse(duckdbWhen(duckdbCase(nil),
				f4Binop(exp.EQ, partIndexArg, dlhNum("0")), dlhNum("1")), partIndexArg))
		}

		// Use Anonymous to avoid recursion
		baseFuncExpr := exp.New(exp.Anonymous, "this", "SPLIT_PART",
			"expressions", []any{stringArg, delimiterArg, partIndex})
		needsCaseTransform := false
		caseExpr := duckdbElse(duckdbCase(nil), baseFuncExpr)

		if truthyValue(e.Get("empty_delimiter_returns_whole")) {
			// When delimiter is empty string:
			// - Return whole string if part_index is 1 or -1
			// - Return empty string otherwise
			emptyCase := exp.New(exp.Paren, "this", duckdbElse(duckdbWhen(duckdbCase(nil),
				f4Or(true,
					f4Binop(exp.EQ, partIndex, dlhNum("1")),
					f4Binop(exp.EQ, partIndex, dlhNum("-1"))),
				stringArg,
			), dlhStr("")))

			caseExpr = duckdbWhen(caseExpr, f4Binop(exp.EQ, delimiterArg, dlhStr("")), emptyCase)
			needsCaseTransform = true
		}

		if needsCaseTransform {
			return g.sql(caseExpr)
		}
		return g.sql(baseFuncExpr)
	}

	return g.functionFallbackSQL(e)
}

// respectnulls_sql
func duckdbRespectNullsSQL(g *Generator, e *exp.Expression) string {
	if e.This().Is(duckdbIgnoreRespectNullsWindowFunctions...) {
		// DuckDB should render RESPECT NULLS only for the general-purpose
		// window functions that accept it e.g. FIRST_VALUE(... RESPECT NULLS) OVER (...)
		return g.respectNullsSQL(e)
	}

	g.unsupported("RESPECT NULLS is not supported for non-window functions.")
	return g.sql(e, "this")
}

// arraytostring_sql
func duckdbArrayToStringSQL(g *Generator, e *exp.Expression) string {
	null := e.GetExpr("null")

	if truthyValue(e.Get("null_is_empty")) {
		x := exp.ToIdentifier("x", nil)
		listTransform := exp.New(exp.Transform,
			"this", e.This().Copy(),
			"expression", exp.New(exp.Lambda,
				"this", exp.New(exp.Coalesce,
					"this", dlhCastType(x, exp.DTypeTEXT, f3BaseTypeMapping, true),
					"expressions", []any{dlhStr("")}),
				"expressions", []any{x},
			),
		)
		arrayToString := exp.New(exp.ArrayToString,
			"this", listTransform, "expression", e.Expr())
		if truthyValue(e.Get("null_delim_is_null")) {
			return g.sql(duckdbElse(duckdbWhen(duckdbCase(nil),
				duckdbIsNull(e.Expr().Copy()), exp.NewNull()), arrayToString))
		}
		return g.sql(arrayToString)
	}

	if null != nil {
		x := exp.ToIdentifier("x", nil)
		return g.sql(exp.New(exp.ArrayToString,
			"this", exp.New(exp.Transform,
				"this", e.This(),
				"expression", exp.New(exp.Lambda,
					"this", exp.New(exp.Coalesce, "this", x, "expressions", []any{null}),
					"expressions", []any{x},
				),
			),
			"expression", e.Expr(),
		))
	}

	return g.funcSQL("ARRAY_TO_STRING", e.Get("this"), e.Get("expression"))
}

// concatws_sql
func duckdbConcatwsSQL(g *Generator, e *exp.Expression) string {
	// DuckDB-specific: handle binary types using DPipe (||) operator
	exprs := e.Expressions()
	var separator *exp.Expression
	if len(exprs) > 0 {
		separator = exprs[0]
	}
	args := exprs[1:]

	anyBinary := duckdbIsBinary(separator)
	for _, arg := range args {
		if duckdbIsBinary(arg) {
			anyBinary = true
		}
	}

	if anyBinary {
		result := args[0]
		for _, arg := range args[1:] {
			result = exp.New(exp.DPipe,
				"this", exp.New(exp.DPipe, "this", result, "expression", separator),
				"expression", arg)
		}
		return g.sql(result)
	}

	return g.concatwsSQL(e)
}

// _regexp_extract_sql
func duckdbRegexpExtractSQLImpl(g *Generator, e *exp.Expression) string {
	this := e.This()
	group := e.GetExpr("group")
	params := e.GetExpr("parameters")
	position := e.GetExpr("position")
	occurrence := e.GetExpr("occurrence")
	nullIfPosOverflow := truthyValue(e.Get("null_if_pos_overflow"))

	// Handle Snowflake's 'e' flag: it enables capture group extraction
	// In DuckDB, this is controlled by the group parameter directly
	if params != nil && params.IsString() && strings.Contains(params.Name(), "e") {
		params = dlhStr(strings.ReplaceAll(params.Name(), "e", ""))
	}

	validatedFlags := duckdbValidateRegexpFlags(g, params, "cims")

	// Strip default group when no following params (DuckDB default is same as group=0)
	if validatedFlags == "" && group != nil &&
		group.Name() == strconv.Itoa(g.flags.RegexpExtractDefaultGroup) {
		group = nil
	}

	var flagsExpr *exp.Expression
	if validatedFlags != "" {
		flagsExpr = dlhStr(validatedFlags)
	}

	// use substring to handle position argument
	if position != nil && (!f4IsInt(position) || dlhIntLiteralValue(position) > 1) {
		this = exp.New(exp.Substring, "this", this, "start", position)

		if nullIfPosOverflow {
			this = exp.New(exp.Nullif, "this", this, "expression", dlhStr(""))
		}
	}

	isExtractAll := e.Is(exp.RegexpExtractAll)
	nonSingleOccurrence := occurrence != nil && (!f4IsInt(occurrence) || dlhIntLiteralValue(occurrence) > 1)

	name := "REGEXP_EXTRACT"
	if isExtractAll || nonSingleOccurrence {
		name = "REGEXP_EXTRACT_ALL"
	}

	result := exp.New(exp.Anonymous, "this", name,
		"expressions", exp.NewList(this, e.Expr(), group, flagsExpr))

	// Array slicing for REGEXP_EXTRACT_ALL with occurrence
	if isExtractAll && nonSingleOccurrence {
		result = exp.New(exp.Bracket, "this", result,
			"expressions", []any{exp.New(exp.Slice, "this", occurrence)})
	} else if nonSingleOccurrence {
		// ARRAY_EXTRACT for REGEXP_EXTRACT with occurrence > 1
		result = exp.New(exp.Anonymous, "this", "ARRAY_EXTRACT", "expressions", []any{result, occurrence})
	}

	return g.sql(result)
}

// regexpinstr_sql
func duckdbRegexpInstrSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	pattern := e.Expr()
	position := e.GetExpr("position")
	origOcc := e.GetExpr("occurrence")
	occurrence := origOcc
	if occurrence == nil {
		occurrence = dlhNum("1")
	}
	option := e.GetExpr("option")
	parameters := e.GetExpr("parameters")

	validatedFlags := duckdbValidateRegexpFlags(g, parameters, "ims")
	if validatedFlags != "" {
		pattern = exp.New(exp.Concat, "expressions", []any{dlhStr("(?" + validatedFlags + ")"), pattern})
	}

	// Handle starting position offset
	var posOffset *exp.Expression = dlhNum("0")
	if position != nil && (!f4IsInt(position) || dlhIntLiteralValue(position) > 1) {
		this = exp.New(exp.Substring, "this", this, "start", position)
		posOffset = f4Binop(exp.Sub, position, dlhNum("1"))
	}

	// Helper: LIST_SUM(LIST_TRANSFORM(list[1:end], x -> LENGTH(x)))
	sumLengths := func(funcName string, end *exp.Expression) *exp.Expression {
		lst := exp.New(exp.Bracket,
			"this", exp.New(exp.Anonymous, "this", funcName, "expressions", []any{this, pattern}),
			"expressions", []any{exp.New(exp.Slice, "this", dlhNum("1"), "expression", end)},
			"offset", 1,
		)
		transform := exp.New(exp.Anonymous, "this", "LIST_TRANSFORM", "expressions", []any{
			lst,
			exp.New(exp.Lambda,
				"this", exp.New(exp.Length, "this", exp.ToIdentifier("x", nil)),
				"expressions", []any{exp.ToIdentifier("x", nil)}),
		})
		return exp.New(exp.Coalesce,
			"this", exp.New(exp.Anonymous, "this", "LIST_SUM", "expressions", []any{transform}),
			"expressions", []any{dlhNum("0")})
	}

	// Position = 1 + sum(split_lengths[1:occ]) + sum(match_lengths[1:occ-1]) + offset
	basePos := f4Binop(exp.Add,
		f4Binop(exp.Add,
			f4Binop(exp.Add,
				dlhNum("1"),
				sumLengths("STRING_SPLIT_REGEX", occurrence)),
			sumLengths("REGEXP_EXTRACT_ALL", f4Binop(exp.Sub, occurrence, dlhNum("1")))),
		posOffset)

	// option=1: add match length for end position
	if option != nil && f4IsInt(option) && dlhIntLiteralValue(option) == 1 {
		matchAtOcc := exp.New(exp.Bracket,
			"this", exp.New(exp.Anonymous, "this", "REGEXP_EXTRACT_ALL", "expressions", []any{this, pattern}),
			"expressions", []any{occurrence},
			"offset", 1,
		)
		basePos = f4Binop(exp.Add, basePos, exp.New(exp.Coalesce,
			"this", exp.New(exp.Length, "this", matchAtOcc),
			"expressions", []any{dlhNum("0")}))
	}

	// NULL checks for all provided arguments
	// .copy() is used strictly because .is_() alters the node's parent pointer, mutating the parsed AST
	nullArgs := []*exp.Expression{e.This(), e.Expr(), position, origOcc, option, parameters}
	var nullChecks []*exp.Expression
	for _, arg := range nullArgs {
		if arg != nil {
			nullChecks = append(nullChecks, duckdbIsNull(arg.Copy()))
		}
	}

	matches := exp.New(exp.Anonymous, "this", "REGEXP_EXTRACT_ALL", "expressions", []any{this, pattern})

	return g.sql(duckdbElse(duckdbWhen(duckdbWhen(duckdbWhen(duckdbCase(nil),
		f4Or(true, nullChecks...), exp.NewNull()),
		f4Binop(exp.EQ, pattern.Copy(), dlhStr("")), dlhNum("0")),
		f4Binop(exp.LT, exp.New(exp.Length, "this", matches), occurrence), dlhNum("0")),
		basePos))
}

// numbertostr_sql (@unsupported_args("culture"))
func duckdbNumberToStrSQL(g *Generator, e *exp.Expression) string {
	g.f3UnsupportedArgs(e, "culture")

	format := e.GetExpr("format")
	if format != nil && f4IsInt(format) {
		return g.funcSQL("FORMAT", fmt.Sprintf("'{:,.%sf}'", format.Name()), e.Get("this"))
	}

	g.unsupported("Only integer formats are supported by NumberToStr")
	return g.functionFallbackSQL(e)
}

// autoincrementcolumnconstraint_sql
func duckdbAutoIncrementColumnConstraintSQL(g *Generator, e *exp.Expression) string {
	g.unsupported("The AUTOINCREMENT column constraint is not supported by DuckDB")
	return ""
}

// aliases_sql
func duckdbAliasesSQL(g *Generator, e *exp.Expression) string {
	if e.This().Is(exp.Posexplode) {
		return duckdbPosexplodeSQL(g, e.This())
	}

	return g.aliasesSQL(e)
}

// posexplode_sql
func duckdbPosexplodeSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	parent := e.Parent()

	// The default Spark aliases are "pos" and "col", unless specified otherwise
	pos := exp.ToIdentifier("pos", nil)
	col := exp.ToIdentifier("col", nil)

	if parent.Is(exp.Aliases) {
		// Column case: SELECT POSEXPLODE(col) [AS (a, b)]
		parentExprs := parent.Expressions()
		pos, col = parentExprs[0], parentExprs[1]
	} else if parent.Is(exp.Table) {
		// Table case: SELECT * FROM POSEXPLODE(col) [AS (a, b)]
		alias := parent.GetExpr("alias")
		if alias != nil {
			if cols := alias.GetList("columns"); len(cols) >= 2 {
				pos, _ = cols[0].(*exp.Expression)
				col, _ = cols[1].(*exp.Expression)
			}
			alias.Pop()
		}
	}

	// Translate POSEXPLODE to UNNEST + GENERATE_SUBSCRIPTS
	// Note: In Spark pos is 0-indexed, but in DuckDB it's 1-indexed, so we subtract 1 from GENERATE_SUBSCRIPTS
	unnestSQL := g.sql(exp.New(exp.Unnest, "expressions", []any{this}, "alias", col))
	genSubscripts := g.sql(exp.New(exp.Alias,
		"this", f4Binop(exp.Sub,
			exp.New(exp.Anonymous, "this", "GENERATE_SUBSCRIPTS", "expressions", []any{this, dlhNum("1")}),
			dlhNum("1")),
		"alias", pos,
	))

	posexplodeSQL := g.formatArgs(genSubscripts, unnestSQL)

	if parent.Is(exp.From) || (parent != nil && parent.Parent().Is(exp.From)) {
		// SELECT * FROM POSEXPLODE(col) -> SELECT * FROM (SELECT GENERATE_SUBSCRIPTS(...), UNNEST(...))
		return g.sql(exp.New(exp.Subquery, "this", exp.New(exp.Select, "expressions", []any{posexplodeSQL})))
	}

	return posexplodeSQL
}

// addmonths_sql
func duckdbAddMonthsSQL(g *Generator, e *exp.Expression) string {
	// Python annotates with optimizer.annotate_types (literal/cast-only here)
	this := e.This()

	if duckdbAnnotatedIsType(this, duckdbTextTypes...) {
		this = exp.New(exp.Cast, "this", this, "to", dlhDataType(exp.DTypeTIMESTAMP))
	}

	// Detect float/decimal months to apply rounding (Snowflake behavior)
	// DuckDB INTERVAL syntax doesn't support non-integer expressions, so use TO_MONTHS
	monthsExpr := e.Expr()

	// Build interval or to_months expression based on type
	var intervalOrToMonths *exp.Expression
	if duckdbAnnotatedIsType(monthsExpr, exp.DTypeFLOAT, exp.DTypeDOUBLE, exp.DTypeDECIMAL) {
		// Float/decimal case: Round and use TO_MONTHS(CAST(ROUND(value) AS INT))
		intervalOrToMonths = exp.New(exp.Anonymous, "this", "TO_MONTHS", "expressions", []any{
			dlhCastType(exp.FromArgList(exp.Round, []any{monthsExpr}), exp.DTypeINT, f3BaseTypeMapping, true),
		})
	} else {
		// Integer case: standard INTERVAL N MONTH syntax
		intervalOrToMonths = exp.New(exp.Interval, "this", monthsExpr, "unit", exp.NewVar("MONTH"))
	}

	dateAddExpr := exp.New(exp.Add, "this", this, "expression", intervalOrToMonths)

	// Apply end-of-month preservation if Snowflake flag is set
	// CASE WHEN LAST_DAY(date) = date THEN LAST_DAY(result) ELSE result END
	resultExpr := dateAddExpr
	if truthyValue(e.Get("preserve_end_of_month")) {
		resultExpr = duckdbElse(duckdbWhen(duckdbCase(nil),
			exp.New(exp.EQ,
				"this", exp.New(exp.Anonymous, "this", "LAST_DAY", "expressions", []any{this}),
				"expression", this),
			exp.New(exp.Anonymous, "this", "LAST_DAY", "expressions", []any{dateAddExpr}),
		), dateAddExpr)
	}

	// Cast the result back to the original type when the input is DATE or TIMESTAMPTZ
	if dt := duckdbAnnotatedType(this); dt == exp.DTypeDATE || dt == exp.DTypeTIMESTAMPTZ {
		var typeNode *exp.Expression
		if t := this.Type(); t != nil {
			typeNode = t
		} else if this.Is(exp.Cast) {
			typeNode = this.GetExpr("to")
		} else {
			typeNode = dlhDataType(dt)
		}
		return g.sql(exp.New(exp.Cast, "this", resultExpr, "to", typeNode))
	}
	return g.sql(resultExpr)
}

// format_sql
func duckdbFormatSQL(g *Generator, e *exp.Expression) string {
	if strings.ToLower(e.Name()) == "%s" && len(e.Expressions()) == 1 {
		return g.funcSQL("FORMAT", "'{}'", e.Expressions()[0])
	}

	return g.functionFallbackSQL(e)
}

// hexstring_sql
func duckdbHexStringSQL(g *Generator, e *exp.Expression) string {
	// UNHEX('FF') correctly produces blob \xFF in DuckDB
	return g.hexstringSQLRepr(e, "UNHEX")
}

// datetrunc_sql
func duckdbDatetruncSQL(g *Generator, e *exp.Expression) string {
	unitExpr := e.GetExpr("unit")
	date := e.This()

	weekStart := duckdbWeekUnitToDow(unitExpr)
	unit := unitToStr(e, "DAY")

	var result string
	if weekStart != 0 {
		result = g.sql(duckdbBuildWeekTruncExpression(date, weekStart, true))
	} else {
		result = g.funcSQL("DATE_TRUNC", unit, date)
	}

	if truthyValue(e.Get("input_type_preserved")) &&
		duckdbIsType(date, duckdbTemporalTypes...) &&
		!(duckdbIsDateUnitAny(unit) && duckdbIsType(date, exp.DTypeDATE)) {
		return g.sql(exp.New(exp.Cast, "this", result, "to", duckdbTypeNode(date)))
	}

	return result
}

// expression.type for cast/annotated nodes (used where Python casts back to
// the input's annotated type).
func duckdbTypeNode(e *exp.Expression) *exp.Expression {
	if t := e.Type(); t != nil {
		return t
	}
	if e.Is(exp.Cast) {
		return e.GetExpr("to")
	}
	if dt := duckdbExprType(e); dt != "" {
		return dlhDataType(dt)
	}
	return nil
}

// timestamptrunc_sql
func duckdbTimestamptruncSQL(g *Generator, e *exp.Expression) string {
	unit := unitToStr(e, "DAY")
	zone := e.GetExpr("zone")
	timestamp := e.This()
	dateUnit := duckdbIsDateUnitAny(unit)

	if dateUnit && zone != nil {
		// BigQuery's TIMESTAMP_TRUNC with timezone truncates in the target timezone and returns as UTC.
		timestampTz := exp.New(exp.AtTimeZone, "this", timestamp, "zone", zone)
		resultSQL := g.funcSQL("DATE_TRUNC", unit, timestampTz)
		return g.sql(exp.New(exp.AtTimeZone, "this", resultSQL, "zone", zone))
	}

	result := g.funcSQL("DATE_TRUNC", unit, timestamp)
	if truthyValue(e.Get("input_type_preserved")) {
		if timestamp.Type() != nil && duckdbIsType(timestamp, exp.DTypeTIME, exp.DTypeTIMETZ) {
			dummyDate := exp.New(exp.Cast, "this", dlhStr("1970-01-01"), "to", dlhDataType(exp.DTypeDATE))
			dateTime := exp.New(exp.Add, "this", dummyDate, "expression", timestamp)
			result = g.funcSQL("DATE_TRUNC", unit, dateTime)
			return g.sql(exp.New(exp.Cast, "this", result, "to", duckdbTypeNode(timestamp)))
		}

		if duckdbIsType(timestamp, duckdbTemporalTypes...) &&
			!(dateUnit && duckdbIsType(timestamp, exp.DTypeDATE)) {
			return g.sql(exp.New(exp.Cast, "this", result, "to", duckdbTypeNode(timestamp)))
		}
	}

	return result
}

// trim_sql
func duckdbTrimSQL(g *Generator, e *exp.Expression) string {
	if replaced := duckdbCastToVarchar(e.This()); replaced != e.This() {
		e.This().Replace(replaced)
	}
	if expr := e.Expr(); expr != nil {
		if replaced := duckdbCastToVarchar(expr); replaced != expr {
			expr.Replace(replaced)
		}
	}

	resultSQL := g.trimSQL(e)
	return duckdbGenWithCastToBlob(g, e, resultSQL)
}

// round_sql
func duckdbRoundSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	var decimals any
	decimalsExpr := e.GetExpr("decimals")
	if decimalsExpr != nil {
		decimals = decimalsExpr
	}
	truncate := e.GetExpr("truncate")

	// DuckDB requires the scale (decimals) argument to be an INT
	// Some dialects (e.g., Snowflake) allow non-integer scales and cast to an integer internally
	if decimalsExpr != nil && truthyValue(e.Get("casts_non_integer_decimals")) {
		if !(f4IsInt(decimalsExpr) || duckdbIsType(decimalsExpr, duckdbIntegerTypes...)) {
			decimals = dlhCastType(decimalsExpr, exp.DTypeINT, f3BaseTypeMapping, true)
		}
	}

	funcName := "ROUND"
	var truncateArg any
	if truncate != nil {
		truncateArg = truncate
		mode, _ := truncate.Get("this").(string)
		if mode == "" {
			mode = truncate.Name()
		}
		// BigQuery uses ROUND_HALF_EVEN; Snowflake uses HALF_TO_EVEN
		if mode == "ROUND_HALF_EVEN" || mode == "HALF_TO_EVEN" {
			funcName = "ROUND_EVEN"
			truncateArg = nil
		} else if mode == "ROUND_HALF_AWAY_FROM_ZERO" || mode == "HALF_AWAY_FROM_ZERO" {
			// BigQuery uses ROUND_HALF_AWAY_FROM_ZERO; Snowflake uses HALF_AWAY_FROM_ZERO
			truncateArg = nil
		}
	}

	return g.funcSQL(funcName, this, decimals, truncateArg)
}

// trycast_sql
func duckdbTrycastSQL(g *Generator, e *exp.Expression) string {
	to := e.GetExpr("to")
	toType, _ := to.Get("this").(exp.DType)
	src := e.This()

	isTextType := false
	for _, t := range duckdbTextTypes {
		if toType == t {
			isTextType = true
			break
		}
	}

	if truthyValue(e.Get("null_on_text_overflow")) && isTextType && len(to.GetList("expressions")) > 0 {
		return g.sql(duckdbElse(duckdbWhen(duckdbCase(nil),
			exp.New(exp.LTE,
				"this", exp.New(exp.Length, "this", src),
				"expression", to.Expressions()[0].This()),
			dlhCastType(src, exp.DTypeTEXT, f3BaseTypeMapping, true),
		), exp.NewNull()))
	} else if toType == exp.DTypeDATE && truthyValue(e.Get("probe_date_format")) {
		slashStrptime := dlhCastType(
			exp.New(exp.Anonymous, "this", "TRY_STRPTIME",
				"expressions", []any{src, dlhStr(duckdbTrycastDateSlashFmt)}),
			exp.DTypeDATE, f3BaseTypeMapping, true)
		monStrptime := dlhCastType(
			exp.New(exp.Anonymous, "this", "TRY_STRPTIME",
				"expressions", []any{src, dlhStr(duckdbTrycastDateMonFmt)}),
			exp.DTypeDATE, f3BaseTypeMapping, true)
		return g.sql(duckdbElse(duckdbWhen(duckdbWhen(duckdbCase(nil),
			exp.New(exp.Anonymous, "this", "CONTAINS", "expressions", []any{src, dlhStr("/")}),
			slashStrptime),
			exp.New(exp.RegexpLike, "this", src, "expression", dlhStr("[A-Za-z]")),
			monStrptime),
			exp.New(exp.TryCast, "this", src, "to", to)))
	}

	return g.tryCastSQL(e)
}

// strtok_sql
func duckdbStrtokSQL(g *Generator, e *exp.Expression) string {
	stringArg := e.This()
	delimiterArg := e.GetExpr("delimiter")
	partIndexArg := e.GetExpr("part_index")

	if delimiterArg != nil && partIndexArg != nil {
		// Escape regex chars and build character class at runtime using REGEXP_REPLACE
		escapedDelimiter := exp.New(exp.Anonymous, "this", "REGEXP_REPLACE", "expressions", []any{
			delimiterArg,
			dlhStr(`([\[\]^.\-*+?(){}|$\\])`), // Escape problematic regex chars
			dlhStr(`\\\1`),                    // Replace with escaped version using $1 backreference
			dlhStr("g"),                       // Global flag
		})
		// CASE WHEN delimiter = '' THEN '' ELSE CONCAT('[', escaped_delimiter, ']') END
		regexPattern := duckdbElse(duckdbWhen(duckdbCase(nil),
			f4Binop(exp.EQ, delimiterArg, dlhStr("")), dlhStr("")),
			exp.New(exp.Concat, "expressions", []any{dlhStr("["), escapedDelimiter, dlhStr("]")},
				"safe", true, "coalesce", false))

		// STRTOK skips empty strings, so we need to filter them out
		// LIST_FILTER(REGEXP_SPLIT_TO_ARRAY(string, pattern), x -> x != '')[index]
		splitArray := exp.New(exp.Anonymous, "this", "REGEXP_SPLIT_TO_ARRAY",
			"expressions", []any{stringArg, regexPattern})
		x := exp.ToIdentifier("x", nil)
		isEmpty := f4Binop(exp.EQ, x, dlhStr(""))
		filteredArray := exp.New(exp.Anonymous, "this", "LIST_FILTER", "expressions", []any{
			splitArray,
			exp.New(exp.Lambda, "this", f4Not(isEmpty.Copy(), true), "expressions", []any{x.Copy()}),
		})
		baseFunc := exp.New(exp.Bracket,
			"this", filteredArray, "expressions", []any{partIndexArg}, "offset", 1)

		return g.sql(duckdbReplacePlaceholders(duckdbStrtokTemplate,
			"$part_index", g.sql(partIndexArg),
			"$delimiter", g.sql(delimiterArg),
			"$string", g.sql(stringArg),
			"$base_func", g.sql(baseFunc),
		))
	}

	return g.functionFallbackSQL(e)
}

// strtoktoarray_sql
func duckdbStrtokToArraySQL(g *Generator, e *exp.Expression) string {
	stringArg := e.This()
	delimiterArg := e.GetExpr("expression")
	if delimiterArg == nil {
		delimiterArg = dlhStr(" ")
	}

	escaped := exp.New(exp.RegexpReplace,
		"this", delimiterArg.Copy(),
		"expression", dlhStr(`([\[\]^.\-*+?(){}|$\\])`),
		"replacement", dlhStr(`\\\1`),
		"modifiers", dlhStr("g"),
	)
	return g.sql(duckdbReplacePlaceholders(duckdbStrtokToArrayTemplate,
		"$delimiter", g.sql(delimiterArg),
		"$string", g.sql(stringArg),
		"$escaped", g.sql(escaped),
	))
}

// approxquantile_sql
func duckdbApproxQuantileSQL(g *Generator, e *exp.Expression) string {
	result := g.funcSQL("APPROX_QUANTILE", e.Get("this"), e.Get("quantile"))

	// DuckDB returns integers for APPROX_QUANTILE, cast to DOUBLE if the expected type is a real type
	if f3IsType(e, duckdbRealTypes...) {
		result = "CAST(" + result + " AS DOUBLE)"
	}

	return result
}

// approxquantiles_sql
func duckdbApproxQuantilesSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	var numQuantilesExpr *exp.Expression
	if this.Is(exp.Distinct) {
		// APPROX_QUANTILES requires 2 args and DISTINCT node grabs both
		if len(this.Expressions()) < 2 {
			g.unsupported("APPROX_QUANTILES requires a bucket count argument")
			return g.functionFallbackSQL(e)
		}
		numQuantilesExpr = this.Expressions()[1].Pop()
	} else {
		numQuantilesExpr = e.Expr()
	}

	if !numQuantilesExpr.Is(exp.Literal) || !f4IsInt(numQuantilesExpr) {
		g.unsupported("APPROX_QUANTILES bucket count must be a positive integer")
		return g.functionFallbackSQL(e)
	}

	numQuantiles := dlhIntLiteralValue(numQuantilesExpr)
	if numQuantiles <= 0 {
		g.unsupported("APPROX_QUANTILES bucket count must be a positive integer")
		return g.functionFallbackSQL(e)
	}

	var quantiles []any
	for i := 0; i <= numQuantiles; i++ {
		quantiles = append(quantiles, dlhNum(duckdbDecimalDiv(i, numQuantiles)))
	}

	return g.sql(exp.New(exp.ApproxQuantile,
		"this", this, "quantile", exp.New(exp.Array, "expressions", quantiles)))
}

// duckdbDecimalDiv mirrors str(Decimal(i) / Decimal(n)): exact result when the
// division terminates, otherwise 28 significant digits with ROUND_HALF_EVEN.
func duckdbDecimalDiv(i, n int) string {
	if i == 0 {
		return "0"
	}
	num := big.NewInt(int64(i))
	den := big.NewInt(int64(n))
	gcd := new(big.Int).GCD(nil, nil, num, den)
	num.Div(num, gcd)
	den.Div(den, gcd)

	// terminating if den = 2^a * 5^b
	d := new(big.Int).Set(den)
	for new(big.Int).Mod(d, big.NewInt(2)).Sign() == 0 {
		d.Div(d, big.NewInt(2))
	}
	for new(big.Int).Mod(d, big.NewInt(5)).Sign() == 0 {
		d.Div(d, big.NewInt(5))
	}

	rat := new(big.Rat).SetFrac(num, den)
	if d.Cmp(big.NewInt(1)) == 0 {
		// exact: find the minimal number of decimals
		for prec := 0; ; prec++ {
			s := rat.FloatString(prec)
			if new(big.Rat).SetFrac(num, den).Cmp(mustRat(s)) == 0 {
				return s
			}
		}
	}

	// 28 significant digits, round half even. For 0 < i/n, magnitude < ...;
	// compute digits before the decimal point.
	f, _ := rat.Float64()
	intDigits := 0
	for v := f; v >= 1; v /= 10 {
		intDigits++
	}
	decimals := 28 - intDigits
	s := rat.FloatString(decimals + 1) // one extra digit to apply half-even
	return roundHalfEvenDecimalString(s)
}

func mustRat(s string) *big.Rat {
	r, _ := new(big.Rat).SetString(s)
	return r
}

// roundHalfEvenDecimalString drops the last digit of a fixed-point decimal
// string, rounding half to even.
func roundHalfEvenDecimalString(s string) string {
	last := s[len(s)-1]
	body := s[:len(s)-1]
	roundUp := false
	if last > '5' {
		roundUp = true
	} else if last == '5' {
		// half: check the previous digit's parity (FloatString output of a
		// non-terminating rational is never exactly half, but keep it correct)
		prev := body[len(body)-1]
		roundUp = (prev-'0')%2 == 1
	}
	if !roundUp {
		return body
	}
	digits := []byte(body)
	for i := len(digits) - 1; i >= 0; i-- {
		if digits[i] == '.' {
			continue
		}
		if digits[i] < '9' {
			digits[i]++
			return string(digits)
		}
		digits[i] = '0'
	}
	return "1" + string(digits)
}

// jsonextractscalar_sql
func duckdbJSONExtractScalarSQL(g *Generator, e *exp.Expression) string {
	if truthyValue(e.Get("scalar_only")) {
		e = exp.New(exp.JSONExtractScalar,
			"this", renameFunc("JSON_VALUE")(g, e),
			"expression", "'$'")
	}
	return duckdbArrowJSONExtractSQL(g, e)
}

// bitwisenot_sql
func duckdbBitwiseNotSQL(g *Generator, e *exp.Expression) string {
	this := e.This()

	if duckdbIsBinary(this) {
		e.SetType(dlhDataType(exp.DTypeBINARY))
	}

	arg := duckdbCastToBit(this)

	if this.Is(exp.Neg) {
		arg = exp.New(exp.Paren, "this", arg)
	}

	e.Set("this", arg)

	resultSQL := "~" + g.sql(e, "this")

	return duckdbGenWithCastToBlob(g, e, resultSQL)
}

// window_sql
func duckdbWindowSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	if this.Is(exp.Corr) || (this.Is(exp.Filter) && this.This().Is(exp.Corr)) {
		return duckdbCorrSQL(g, e)
	}

	return g.windowSQL(e)
}

// filter_sql
func duckdbFilterSQL(g *Generator, e *exp.Expression) string {
	if e.This().Is(exp.Corr) {
		return duckdbCorrSQL(g, e)
	}

	return g.filterSQL(e)
}

// _corr_sql
func duckdbCorrSQL(g *Generator, e *exp.Expression) string {
	if e.Is(exp.Corr) && !truthyValue(e.Get("null_on_zero_variance")) {
		return g.funcSQL("CORR", e.Get("this"), e.Get("expression"))
	}

	corrExpr := duckdbMaybeCorrNullToFalse(e)
	if corrExpr == nil {
		if e.Is(exp.Window) {
			return g.windowSQL(e)
		}
		if e.Is(exp.Filter) {
			return g.filterSQL(e)
		}
		corrExpr = e
	}

	return g.sql(duckdbElse(duckdbWhen(duckdbCase(nil),
		exp.New(exp.IsNan, "this", corrExpr), exp.NewNull()), corrExpr))
}

// uuid_sql
func duckdbUuidSQL(g *Generator, e *exp.Expression) string {
	namespace := e.This()
	name := e.GetExpr("name")

	// UUID v5 (namespace + name) - Emulate using SHA1
	if namespace != nil && name != nil {
		return g.sql(duckdbReplacePlaceholders(duckdbUUIDV5Template,
			"$namespace", g.sql(namespace), "$name", g.sql(name)))
	}

	return g.uuidSQL(e)
}

// ---------------------------------------------------------------------------
// Registration: the TRANSFORMS dict plus the auto-discovered _sql methods.
// ---------------------------------------------------------------------------

func init() {
	dateDelta := duckdbDateDeltaToBinaryIntervalOp(true)

	RegisterDialect("duckdb", map[exp.Kind]handler{
		// TRANSFORMS
		exp.AnyValue:       duckdbAnyvalueSQL,
		exp.ApproxDistinct: approxCountDistinctSQL,
		exp.Boolnot:        duckdbBoolnotSQL,
		exp.Booland:        duckdbBoolandSQL,
		exp.Boolor:         duckdbBoolorSQL,
		exp.Array:          preprocessThen(inlineArrayUnlessQuery, transforms.InheritStructFieldNames),
		exp.ArrayAppend:    arrayAppendSQL("LIST_APPEND", false),
		exp.ArrayCompact:   arrayCompactSQL,
		exp.ArrayConstructCompact: func(g *Generator, e *exp.Expression) string {
			return g.sql(exp.New(exp.ArrayCompact,
				"this", exp.New(exp.Array, "expressions", e.GetList("expressions"))))
		},
		exp.ArrayConcat:   arrayConcatSQL("LIST_CONCAT"),
		exp.ArrayContains: duckdbArrayContainsSQL,
		exp.ArrayOverlaps: duckdbArrayOverlapsSQL,
		exp.ArrayFilter:   renameFunc("LIST_FILTER"),
		exp.ArrayInsert:   duckdbArrayInsertSQL,
		exp.ArrayPosition: func(g *Generator, e *exp.Expression) string {
			if truthyValue(e.Get("zero_based")) {
				return g.sql(exp.New(exp.Sub,
					"this", exp.New(exp.ArrayPosition, "this", e.This(), "expression", e.Expr()),
					"expression", dlhNum("1"),
				))
			}
			return g.funcSQL("ARRAY_POSITION", e.Get("this"), e.Get("expression"))
		},
		exp.ArrayRemoveAt: duckdbArrayRemoveAtSQL,
		exp.ArrayRemove:   removeFromArrayUsingFilter,
		exp.ArraySort:     duckdbArraySortSQL,
		exp.ArrayPrepend:  arrayAppendSQL("LIST_PREPEND", true),
		exp.ArraySum:      renameFunc("LIST_SUM"),
		exp.ArrayMax:      renameFunc("LIST_MAX"),
		exp.ArrayMin:      renameFunc("LIST_MIN"),
		exp.Base64DecodeBinary: func(g *Generator, e *exp.Expression) string {
			return duckdbBase64DecodeSQL(g, e, false)
		},
		exp.Base64DecodeString: func(g *Generator, e *exp.Expression) string {
			return duckdbBase64DecodeSQL(g, e, true)
		},
		exp.BitwiseAnd: func(g *Generator, e *exp.Expression) string {
			return duckdbBitwiseOp(g, e, "&")
		},
		exp.BitwiseAndAgg:    duckdbBitwiseAggSQL,
		exp.BitwiseCount:     renameFunc("BIT_COUNT"),
		exp.BitwiseLeftShift: duckdbBitshiftSQL,
		exp.BitwiseOr: func(g *Generator, e *exp.Expression) string {
			return duckdbBitwiseOp(g, e, "|")
		},
		exp.BitwiseOrAgg:            duckdbBitwiseAggSQL,
		exp.BitwiseRightShift:       duckdbBitshiftSQL,
		exp.BitwiseXorAgg:           duckdbBitwiseAggSQL,
		exp.CommentColumnConstraint: noCommentColumnConstraintSQL,
		exp.Corr:                    duckdbCorrSQL,
		exp.CosineDistance:          renameFunc("LIST_COSINE_DISTANCE"),
		exp.CurrentTime: func(g *Generator, e *exp.Expression) string {
			return "CURRENT_TIME"
		},
		exp.CurrentSchemas: func(g *Generator, e *exp.Expression) string {
			var arg any = e.This()
			if e.This() == nil {
				arg = exp.NewTrue()
			}
			return g.funcSQL("current_schemas", arg)
		},
		exp.CurrentTimestamp: func(g *Generator, e *exp.Expression) string {
			if truthyValue(e.Get("sysdate")) {
				return g.sql(exp.New(exp.AtTimeZone,
					"this", exp.NewVar("CURRENT_TIMESTAMP"), "zone", dlhStr("UTC")))
			}
			return "CURRENT_TIMESTAMP"
		},
		exp.CurrentVersion: renameFunc("version"),
		exp.Localtime: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "this")
			return "LOCALTIME"
		},
		exp.DayOfMonth:   renameFunc("DAYOFMONTH"),
		exp.DayOfWeek:    renameFunc("DAYOFWEEK"),
		exp.DayOfWeekIso: renameFunc("ISODOW"),
		exp.DayOfYear:    renameFunc("DAYOFYEAR"),
		exp.Dayname: func(g *Generator, e *exp.Expression) string {
			if truthyValue(e.Get("abbreviated")) {
				return g.funcSQL("STRFTIME", e.Get("this"), dlhStr("%a"))
			}
			return g.funcSQL("DAYNAME", e.Get("this"))
		},
		exp.Monthname: func(g *Generator, e *exp.Expression) string {
			if truthyValue(e.Get("abbreviated")) {
				return g.funcSQL("STRFTIME", e.Get("this"), dlhStr("%b"))
			}
			return g.funcSQL("MONTHNAME", e.Get("this"))
		},
		exp.DataType:      duckdbDatatypeSQL,
		exp.Date:          duckdbDateSQL,
		exp.DateAdd:       dateDelta,
		exp.DateFromParts: duckdbDateFromPartsSQL,
		exp.DateSub:       dateDelta,
		exp.DateDiff:      duckdbDateDiffSQL,
		exp.DateStrToDate: datestrtodateSQL,
		exp.Datetime:      noDatetimeSQL,
		exp.DatetimeDiff:  duckdbDateDiffSQL,
		exp.DatetimeSub:   dateDelta,
		exp.DatetimeAdd:   dateDelta,
		exp.DateToDi: func(g *Generator, e *exp.Expression) string {
			return "CAST(STRFTIME(" + g.sql(e, "this") + ", " + g.flags.DateintFormat + ") AS INT)"
		},
		exp.Decode: func(g *Generator, e *exp.Expression) string {
			return encodeDecodeSQL(g, e, "DECODE", false)
		},
		exp.HexDecodeString: func(g *Generator, e *exp.Expression) string {
			return g.sql(exp.New(exp.Decode, "this", exp.New(exp.Unhex, "this", e.This())))
		},
		exp.DiToDate: func(g *Generator, e *exp.Expression) string {
			return "CAST(STRPTIME(CAST(" + g.sql(e, "this") + " AS TEXT), " + g.flags.DateintFormat + ") AS DATE)"
		},
		exp.Encode: func(g *Generator, e *exp.Expression) string {
			return encodeDecodeSQL(g, e, "ENCODE", false)
		},
		exp.EqualNull: func(g *Generator, e *exp.Expression) string {
			return g.sql(exp.New(exp.NullSafeEQ, "this", e.This(), "expression", e.Expr()))
		},
		exp.EuclideanDistance:      renameFunc("LIST_DISTANCE"),
		exp.GenerateDateArray:      duckdbGenerateDatetimeArraySQL,
		exp.GenerateSeries:         generateSeriesSQL("GENERATE_SERIES", "RANGE"),
		exp.GenerateTimestampArray: duckdbGenerateDatetimeArraySQL,
		exp.Getbit:                 getbitSQL,
		exp.GroupConcat: func(g *Generator, e *exp.Expression) string {
			return groupconcatSQL(g, e, "LISTAGG", ",", false, false)
		},
		exp.Explode: renameFunc("UNNEST"),
		exp.IcebergProperty: func(g *Generator, e *exp.Expression) string {
			return ""
		},
		exp.IntDiv: func(g *Generator, e *exp.Expression) string {
			return g.binary(e, "//")
		},
		exp.IsInf: renameFunc("ISINF"),
		exp.IsNan: renameFunc("ISNAN"),
		exp.IsNullValue: func(g *Generator, e *exp.Expression) string {
			return g.sql(f4Binop(exp.EQ,
				exp.New(exp.Anonymous, "this", "JSON_TYPE", "expressions", []any{e.This()}),
				dlhStr("NULL")))
		},
		exp.IsArray: func(g *Generator, e *exp.Expression) string {
			return g.sql(f4Binop(exp.EQ,
				exp.New(exp.Anonymous, "this", "JSON_TYPE", "expressions", []any{e.This()}),
				dlhStr("ARRAY")))
		},
		exp.Ceil:             duckdbCeilFloor,
		exp.Floor:            duckdbCeilFloor,
		exp.JSONBExists:      renameFunc("JSON_EXISTS"),
		exp.JSONExtract:      duckdbArrowJSONExtractSQL,
		exp.JSONExtractArray: duckdbJSONExtractValueArraySQL,
		exp.JSONFormat:       duckdbJSONFormatSQL,
		exp.JSONValueArray:   duckdbJSONExtractValueArraySQL,
		exp.Lateral:          duckdbExplodeToUnnestSQL,
		exp.LogicalOr: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("BOOL_OR", duckdbCastToBoolean(e.This()))
		},
		exp.LogicalAnd: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("BOOL_AND", duckdbCastToBoolean(e.This()))
		},
		exp.Select: preprocessThen((*Generator).selectSQL, duckdbSeqToRangeInGenerator),
		exp.Seq1: func(g *Generator, e *exp.Expression) string {
			return duckdbSeqSQL(g, e, 1)
		},
		exp.Seq2: func(g *Generator, e *exp.Expression) string {
			return duckdbSeqSQL(g, e, 2)
		},
		exp.Seq4: func(g *Generator, e *exp.Expression) string {
			return duckdbSeqSQL(g, e, 4)
		},
		exp.Seq8: func(g *Generator, e *exp.Expression) string {
			return duckdbSeqSQL(g, e, 8)
		},
		exp.BoolxorAgg: duckdbBoolxorAggSQL,
		exp.MakeInterval: func(g *Generator, e *exp.Expression) string {
			return noMakeIntervalSQL(g, e, " ")
		},
		exp.Initcap: duckdbInitcapSQL,
		exp.MD5Digest: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("UNHEX", g.funcSQL("MD5", e.Get("this")))
		},
		exp.SHA: func(g *Generator, e *exp.Expression) string {
			return duckdbShaSQL(g, e, "SHA1", false)
		},
		exp.SHA1Digest: func(g *Generator, e *exp.Expression) string {
			return duckdbShaSQL(g, e, "SHA1", true)
		},
		exp.SHA2: func(g *Generator, e *exp.Expression) string {
			return duckdbShaSQL(g, e, "SHA256", false)
		},
		exp.SHA2Digest: func(g *Generator, e *exp.Expression) string {
			return duckdbShaSQL(g, e, "SHA256", true)
		},
		exp.MonthsBetween:  monthsBetweenSQL,
		exp.NextDay:        duckdbDayNavigationSQL,
		exp.PercentileCont: renameFunc("QUANTILE_CONT"),
		exp.PercentileDisc: renameFunc("QUANTILE_DISC"),
		// DuckDB doesn't allow qualified columns inside of PIVOT expressions.
		exp.Pivot:       preprocessThen((*Generator).pivotSQL, transforms.UnqualifyColumns),
		exp.PreviousDay: duckdbDayNavigationSQL,
		exp.RegexpILike: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("REGEXP_MATCHES", e.Get("this"), e.Get("expression"), dlhStr("i"))
		},
		exp.RegexpSplit: renameFunc("STR_SPLIT_REGEX"),
		exp.RegrValx:    duckdbRegrValSQL,
		exp.RegrValy:    duckdbRegrValSQL,
		exp.Return: func(g *Generator, e *exp.Expression) string {
			return g.sql(e, "this")
		},
		exp.ReturnsProperty: func(g *Generator, e *exp.Expression) string {
			if e.This().Is(exp.Schema) {
				return "TABLE"
			}
			return ""
		},
		exp.StrToUnix: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("EPOCH", g.funcSQL("STRPTIME", e.Get("this"), g.formatTime(e)))
		},
		exp.Struct:       duckdbStructSQL,
		exp.Transform:    renameFunc("LIST_TRANSFORM"),
		exp.TimeAdd:      dateDelta,
		exp.TimeSub:      dateDelta,
		exp.Time:         noTimeSQL,
		exp.TimeDiff:     duckdbTimediffSQL,
		exp.Timestamp:    noTimestampSQL,
		exp.TimestampAdd: dateDelta,
		exp.TimestampDiff: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("DATE_DIFF", dlhStr(dlhPyStr(e.GetExpr("unit"))), e.Get("expression"), e.Get("this"))
		},
		exp.TimestampSub: dateDelta,
		exp.TimeStrToDate: func(g *Generator, e *exp.Expression) string {
			return g.sql(dlhCastType(e.This(), exp.DTypeDATE, f3BaseTypeMapping, true))
		},
		exp.TimeStrToTime: func(g *Generator, e *exp.Expression) string {
			return timestrtotimeSQL(g, e, false)
		},
		exp.TimeStrToUnix: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("EPOCH", dlhCastType(e.This(), exp.DTypeTIMESTAMP, f3BaseTypeMapping, true))
		},
		exp.TimeToStr: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("STRFTIME", e.Get("this"), g.formatTime(e))
		},
		exp.ToBoolean: duckdbToBooleanSQL,
		exp.ToVariant: func(g *Generator, e *exp.Expression) string {
			return g.sql(dlhCastType(e.This(), exp.DTypeVARIANT, g.settings.TypeMapping, true))
		},
		exp.TimeToUnix: renameFunc("EPOCH"),
		exp.TsOrDiToDi: func(g *Generator, e *exp.Expression) string {
			return "CAST(SUBSTR(REPLACE(CAST(" + g.sql(e, "this") + " AS TEXT), '-', ''), 1, 8) AS INT)"
		},
		exp.TsOrDsAdd: dateDelta,
		exp.TsOrDsDiff: func(g *Generator, e *exp.Expression) string {
			unit := "DAY"
			if u := e.GetExpr("unit"); u != nil {
				unit = dlhPyStr(u)
			}
			return g.funcSQL("DATE_DIFF",
				"'"+unit+"'",
				dlhCastType(e.Expr(), exp.DTypeTIMESTAMP, f3BaseTypeMapping, true),
				dlhCastType(e.This(), exp.DTypeTIMESTAMP, f3BaseTypeMapping, true),
			)
		},
		exp.UnixMicros: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("EPOCH_US", duckdbImplicitDatetimeCast(e.This(), exp.DTypeDATE))
		},
		exp.UnixMillis: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("EPOCH_MS", duckdbImplicitDatetimeCast(e.This(), exp.DTypeDATE))
		},
		exp.UnixSeconds: func(g *Generator, e *exp.Expression) string {
			return g.sql(exp.New(exp.Cast,
				"this", g.funcSQL("EPOCH", duckdbImplicitDatetimeCast(e.This(), exp.DTypeDATE)),
				"to", dlhDataType(exp.DTypeBIGINT)))
		},
		exp.UnixToStr: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("STRFTIME", g.funcSQL("TO_TIMESTAMP", e.Get("this")), g.formatTime(e))
		},
		exp.DatetimeTrunc: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("DATE_TRUNC", unitToStr(e, "DAY"),
				dlhCastType(e.This(), exp.DTypeDATETIME, f3BaseTypeMapping, true))
		},
		exp.UnixToTime: duckdbUnixToTimeSQL,
		exp.UnixToTimeStr: func(g *Generator, e *exp.Expression) string {
			return "CAST(TO_TIMESTAMP(" + g.sql(e, "this") + ") AS TEXT)"
		},
		exp.VariancePop: renameFunc("VAR_POP"),
		exp.WeekOfYear:  renameFunc("WEEKOFYEAR"),
		exp.YearOfWeek: func(g *Generator, e *exp.Expression) string {
			return g.sql(exp.New(exp.Extract,
				"this", exp.New(exp.Var, "this", "ISOYEAR"), "expression", e.This()))
		},
		exp.YearOfWeekIso: func(g *Generator, e *exp.Expression) string {
			return g.sql(exp.New(exp.Extract,
				"this", exp.New(exp.Var, "this", "ISOYEAR"), "expression", e.This()))
		},
		exp.Xor:            duckdbXorSQL,
		exp.JSONObjectAgg:  renameFunc("JSON_GROUP_OBJECT"),
		exp.JSONBObjectAgg: renameFunc("JSON_GROUP_OBJECT"),
		exp.DateBin:        renameFunc("TIME_BUCKET"),
		exp.LastDay:        duckdbLastDaySQL,

		// _sql method overrides (auto-discovered in Python)
		exp.TimeSlice:             duckdbTimesliceSQL,
		exp.BitmapBucketNumber:    duckdbBitmapBucketNumberSQL,
		exp.BitmapBitPosition:     duckdbBitmapBitPositionSQL,
		exp.BitmapConstructAgg:    duckdbBitmapConstructAggSQL,
		exp.GetIgnoreCase:         duckdbGetIgnoreCaseSQL,
		exp.Compress:              duckdbCompressSQL,
		exp.Encrypt:               duckdbEncryptSQL,
		exp.Decrypt:               duckdbDecryptSQL,
		exp.DecryptRaw:            duckdbDecryptRawSQL,
		exp.EncryptRaw:            duckdbEncryptRawSQL,
		exp.ParseUrl:              duckdbParseUrlSQL,
		exp.ParseIp:               duckdbParseIpSQL,
		exp.DecompressString:      duckdbDecompressStringSQL,
		exp.DecompressBinary:      duckdbDecompressBinarySQL,
		exp.JarowinklerSimilarity: duckdbJarowinklerSimilaritySQL,
		exp.NthValue:              duckdbNthValueSQL,
		exp.Randstr:               duckdbRandstrSQL,
		exp.Reduce:                duckdbReduceSQL,
		exp.Zipf:                  duckdbZipfSQL,
		exp.ToBinary:              duckdbToBinarySQL,
		exp.ToNumber:              duckdbToNumberSQL,
		exp.Generator:             duckdbGeneratorSQL,
		exp.Greatest:              duckdbGreatestLeastSQL,
		exp.Least:                 duckdbGreatestLeastSQL,
		exp.Lambda: func(g *Generator, e *exp.Expression) string {
			return duckdbLambdaSQL(g, e, "->", true)
		},
		exp.Show:                  duckdbShowSQL,
		exp.Soundex:               duckdbSoundexSQL,
		exp.SortArray:             duckdbSortArraySQL,
		exp.Install:               duckdbInstallSQL,
		exp.ApproxTopK:            duckdbApproxTopKSQL,
		exp.FromISO8601Timestamp:  duckdbFromISO8601TimestampSQL,
		exp.StrPosition:           duckdbStrpositionSQL,
		exp.Substring:             duckdbSubstringSQL,
		exp.StrToTime:             duckdbStrtotimeSQL,
		exp.StrToDate:             duckdbStrtodateSQL,
		exp.ParseTime:             duckdbParsetimeSQL,
		exp.TsOrDsToTime:          duckdbTsOrDsToTimeSQL,
		exp.CurrentDate:           duckdbCurrentDateSQL,
		exp.CheckJson:             duckdbCheckJsonSQL,
		exp.ParseJSON:             duckdbParsejsonSQL,
		exp.Unicode:               duckdbUnicodeSQL,
		exp.StripNullValue:        duckdbStripNullValueSQL,
		exp.Trunc:                 duckdbTruncSQL,
		exp.Normal:                duckdbNormalSQL,
		exp.Uniform:               duckdbUniformSQL,
		exp.TimeFromParts:         duckdbTimeFromPartsSQL,
		exp.Extract:               duckdbExtractSQL,
		exp.TimestampFromParts:    duckdbTimestampFromPartsSQL,
		exp.TimestampLtzFromParts: duckdbTimestampLtzFromPartsSQL,
		exp.TimestampTzFromParts:  duckdbTimestampTzFromPartsSQL,
		exp.TableSample: func(g *Generator, e *exp.Expression) string {
			return duckdbTablesampleSQL(g, e, "")
		},
		exp.Join:                          duckdbJoinSQL,
		exp.CountIf:                       duckdbCountIfSQL,
		exp.Bracket:                       duckdbBracketSQL,
		exp.WithinGroup:                   duckdbWithingroupSQL,
		exp.Length:                        duckdbLengthSQL,
		exp.BitLength:                     duckdbBitLengthSQL,
		exp.Chr:                           duckdbChrSQL,
		exp.Collation:                     duckdbCollationSQL,
		exp.Collate:                       duckdbCollateSQL,
		exp.RegexpCount:                   duckdbRegexpCountSQL,
		exp.RegexpReplace:                 duckdbRegexpReplaceSQL,
		exp.RegexpLike:                    duckdbRegexpLikeSQL,
		exp.Levenshtein:                   duckdbLevenshteinSQL,
		exp.Pad:                           duckdbPadSQL,
		exp.Minhash:                       duckdbMinhashSQL,
		exp.MinhashCombine:                duckdbMinhashCombineSQL,
		exp.ApproximateSimilarity:         duckdbApproximateSimilaritySQL,
		exp.ArrayUniqueAgg:                duckdbArrayUniqueAggSQL,
		exp.ArrayUnionAgg:                 duckdbArrayUnionAggSQL,
		exp.ArrayDistinct:                 duckdbArrayDistinctSQL,
		exp.ArrayIntersect:                duckdbArrayIntersectSQL,
		exp.ArrayExcept:                   duckdbArrayExceptSQL,
		exp.ArraySlice:                    duckdbArraySliceSQL,
		exp.ArraysZip:                     duckdbArraysZipSQL,
		exp.Lower:                         duckdbLowerSQL,
		exp.Upper:                         duckdbUpperSQL,
		exp.Reverse:                       duckdbReverseSQL,
		exp.Left:                          duckdbLeftSQL,
		exp.Right:                         duckdbRightSQL,
		exp.RtrimmedLength:                duckdbRtrimmedLengthSQL,
		exp.Stuff:                         duckdbStuffSQL,
		exp.Rand:                          duckdbRandSQL,
		exp.ByteLength:                    duckdbByteLengthSQL,
		exp.Base64Encode:                  duckdbBase64EncodeSQL,
		exp.Hex:                           duckdbHexSQL,
		exp.Replace:                       duckdbReplaceSQL,
		exp.BitwiseXor:                    duckdbBitwiseXorSQL,
		exp.ObjectInsert:                  duckdbObjectInsertSQL,
		exp.MapCat:                        duckdbMapCatSQL,
		exp.MapContainsKey:                duckdbMapContainsKeySQL,
		exp.MapDelete:                     duckdbMapDeleteSQL,
		exp.MapPick:                       duckdbMapPickSQL,
		exp.MapSize:                       duckdbMapSizeSQL,
		exp.MapInsert:                     duckdbMapInsertSQL,
		exp.StartsWith:                    duckdbStartsWithSQL,
		exp.Space:                         duckdbSpaceSQL,
		exp.TableFromRows:                 duckdbTableFromRowsSQL,
		exp.Unnest:                        duckdbUnnestSQL,
		exp.IgnoreNulls:                   duckdbIgnoreNullsSQL,
		exp.Split:                         duckdbSplitSQL,
		exp.SplitPart:                     duckdbSplitPartSQL,
		exp.RespectNulls:                  duckdbRespectNullsSQL,
		exp.ArrayToString:                 duckdbArrayToStringSQL,
		exp.ConcatWs:                      duckdbConcatwsSQL,
		exp.RegexpExtract:                 duckdbRegexpExtractSQLImpl,
		exp.RegexpExtractAll:              duckdbRegexpExtractSQLImpl,
		exp.RegexpInstr:                   duckdbRegexpInstrSQL,
		exp.NumberToStr:                   duckdbNumberToStrSQL,
		exp.AutoIncrementColumnConstraint: duckdbAutoIncrementColumnConstraintSQL,
		exp.Aliases:                       duckdbAliasesSQL,
		exp.Posexplode:                    duckdbPosexplodeSQL,
		exp.AddMonths:                     duckdbAddMonthsSQL,
		exp.Format:                        duckdbFormatSQL,
		exp.HexString:                     duckdbHexStringSQL,
		exp.DateTrunc:                     duckdbDatetruncSQL,
		exp.TimestampTrunc:                duckdbTimestamptruncSQL,
		exp.Trim:                          duckdbTrimSQL,
		exp.Round:                         duckdbRoundSQL,
		exp.TryCast:                       duckdbTrycastSQL,
		exp.Strtok:                        duckdbStrtokSQL,
		exp.StrtokToArray:                 duckdbStrtokToArraySQL,
		exp.ApproxQuantile:                duckdbApproxQuantileSQL,
		exp.ApproxQuantiles:               duckdbApproxQuantilesSQL,
		exp.JSONExtractScalar:             duckdbJSONExtractScalarSQL,
		exp.BitwiseNot:                    duckdbBitwiseNotSQL,
		exp.Window:                        duckdbWindowSQL,
		exp.Filter:                        duckdbFilterSQL,
		exp.Uuid:                          duckdbUuidSQL,
	}, GenVirtual{})
}
