// Port of sqlglot/generators/postgres.py (PostgresGenerator overrides). Only
// functions/lambdas/method overrides are ported; all class-level data lives
// in the generated settings tables.

package generator

import (
	"strconv"
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/transforms"
)

// DATE_DIFF_FACTOR
var postgresDateDiffFactor = map[string]string{
	"MICROSECOND": " * 1000000",
	"MILLISECOND": " * 1000",
	"SECOND":      "",
	"MINUTE":      " / 60",
	"HOUR":        " / 3600",
	"DAY":         " / 86400",
}

// ---- local helpers ----

// postgresPyEq mirrors Python Expression.__eq__ (type identity + normalized
// hashable_args equality: None/False/empty-list args are ignored and strings
// compare lowercased).
func postgresPyEq(a, b *exp.Expression) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if a.Kind() != b.Kind() {
		return false
	}
	ka := postgresEqKeys(a)
	kb := postgresEqKeys(b)
	if len(ka) != len(kb) {
		return false
	}
	for k := range ka {
		if !kb[k] || !postgresEqValue(a.Get(k), b.Get(k)) {
			return false
		}
	}
	return true
}

func postgresEqKeys(e *exp.Expression) map[string]bool {
	keys := map[string]bool{}
	for _, k := range e.ArgKeys() {
		switch v := e.Get(k).(type) {
		case nil:
			continue
		case bool:
			if !v {
				continue
			}
		case []any:
			if len(v) == 0 {
				continue
			}
		case *exp.Expression:
			if v == nil {
				continue
			}
		}
		keys[k] = true
	}
	return keys
}

func postgresEqValue(x, y any) bool {
	switch xv := x.(type) {
	case *exp.Expression:
		yv, ok := y.(*exp.Expression)
		return ok && postgresPyEq(xv, yv)
	case string:
		yv, ok := y.(string)
		return ok && strings.ToLower(xv) == strings.ToLower(yv)
	case []any:
		yv, ok := y.([]any)
		if !ok || len(xv) != len(yv) {
			return false
		}
		for i := range xv {
			if !postgresEqValue(xv[i], yv[i]) {
				return false
			}
		}
		return true
	default:
		return x == y
	}
}

// postgresNumberToPyStr mirrors str(literal.to_py()) for number literals
// (including Neg-wrapped ones).
func postgresNumberToPyStr(e *exp.Expression) string {
	neg := false
	n := e
	for n.Is(exp.Neg) {
		neg = !neg
		n = n.This()
	}
	s := n.Name()
	if i, err := strconv.ParseInt(s, 10, 64); err == nil {
		if neg {
			i = -i
		}
		return strconv.FormatInt(i, 10)
	}
	f, _ := strconv.ParseFloat(s, 64)
	if neg {
		f = -f
	}
	return strconv.FormatFloat(f, 'g', -1, 64)
}

// postgresFormatTimeArg mirrors passing self.format_time(e) to self.func
// (Python returns None for a missing format; func drops None args).
func postgresFormatTimeArg(g *Generator, e *exp.Expression) any {
	if s := g.formatTime(e); s != "" {
		return s
	}
	return nil
}

// postgresApplyTransforms mirrors the transform-application half of
// transforms.preprocess (UnsupportedError panics are reported and the
// expression as of the failure is kept).
func postgresApplyTransforms(g *Generator, e *exp.Expression, fns ...transforms.Transform) (out *exp.Expression) {
	out = e
	defer func() {
		if r := recover(); r != nil {
			if uerr, ok := r.(*UnsupportedError); ok {
				g.unsupported(uerr.Message)
				return
			}
			panic(r)
		}
	}()
	for _, fn := range fns {
		out = fn(out)
	}
	return out
}

// ---- module-level helpers, in generators/postgres.py source order ----

// _date_add_sql
func postgresDateAddSQL(kind string) handler {
	return func(g *Generator, e *exp.Expression) string {
		if e.Is(exp.TsOrDsAdd) {
			e = tsOrDsAddCast(e)
		}

		this := g.sql(e, "this")
		unit := e.Get("unit")

		expr := g.simplifyUnlessLiteral(e.Expr())
		if expr.Is(exp.Interval) {
			return this + " " + kind + " " + g.sql(expr)
		} else if expr.Is(exp.Literal) {
			expr.Set("is_string", true)
		} else if expr.IsNumber() {
			expr = dlhStr(postgresNumberToPyStr(expr))
		} else {
			one := dlhNum("1")
			intervalTimesValue := exp.New(exp.Mul,
				"this", exp.New(exp.Interval, "this", one, "unit", unit),
				"expression", expr,
			)
			return this + " " + kind + " " + g.sql(intervalTimesValue)
		}

		return this + " " + kind + " " + g.sql(exp.New(exp.Interval, "this", expr, "unit", unit))
	}
}

// _date_diff_sql
func postgresDateDiffSQL(g *Generator, e *exp.Expression) string {
	unit := strings.ToUpper(e.Text("unit"))
	factor, hasFactor := postgresDateDiffFactor[unit]

	end := "CAST(" + g.sql(e, "this") + " AS TIMESTAMP)"
	start := "CAST(" + g.sql(e, "expression") + " AS TIMESTAMP)"

	if hasFactor {
		return "CAST(EXTRACT(epoch FROM " + end + " - " + start + ")" + factor + " AS BIGINT)"
	}

	age := "AGE(" + end + ", " + start + ")"

	var unitSQL string
	switch unit {
	case "WEEK":
		unitSQL = "EXTRACT(days FROM (" + end + " - " + start + ")) / 7"
	case "MONTH":
		unitSQL = "EXTRACT(year FROM " + age + ") * 12 + EXTRACT(month FROM " + age + ")"
	case "QUARTER":
		unitSQL = "EXTRACT(year FROM " + age + ") * 4 + EXTRACT(month FROM " + age + ") / 3"
	case "YEAR":
		unitSQL = "EXTRACT(year FROM " + age + ")"
	default:
		unitSQL = age
	}

	return "CAST(" + unitSQL + " AS BIGINT)"
}

// _substring_sql
func postgresSubstringSQL(g *Generator, e *exp.Expression) string {
	this := g.sql(e, "this")
	start := g.sql(e, "start")
	length := g.sql(e, "length")

	fromPart := ""
	if start != "" {
		fromPart = " FROM " + start
	}
	forPart := ""
	if length != "" {
		forPart = " FOR " + length
	}

	return "SUBSTRING(" + this + fromPart + forPart + ")"
}

// _auto_increment_to_serial
func postgresAutoIncrementToSerial(expression *exp.Expression) *exp.Expression {
	auto := expression.Find(exp.AutoIncrementColumnConstraint)

	if auto != nil {
		// expression.args["constraints"].remove(auto.parent)
		constraints := expression.GetList("constraints")
		for i, c := range constraints {
			if ce, ok := c.(*exp.Expression); ok && postgresPyEq(ce, auto.Parent()) {
				expression.Set("constraints", append(append([]any{}, constraints[:i]...), constraints[i+1:]...))
				break
			}
		}
		kind := expression.GetExpr("kind")

		switch kind.Get("this") {
		case exp.DTypeINT:
			kind.Replace(exp.New(exp.DataType, "this", exp.DTypeSERIAL))
		case exp.DTypeSMALLINT:
			kind.Replace(exp.New(exp.DataType, "this", exp.DTypeSMALLSERIAL))
		case exp.DTypeBIGINT:
			kind.Replace(exp.New(exp.DataType, "this", exp.DTypeBIGSERIAL))
		}
	}

	return expression
}

// _serial_to_generated
func postgresSerialToGenerated(expression *exp.Expression) *exp.Expression {
	if !expression.Is(exp.ColumnDef) {
		return expression
	}
	kind := expression.GetExpr("kind")
	if kind == nil {
		return expression
	}

	var dataType *exp.Expression
	switch kind.Get("this") {
	case exp.DTypeSERIAL:
		dataType = exp.New(exp.DataType, "this", exp.DTypeINT)
	case exp.DTypeSMALLSERIAL:
		dataType = exp.New(exp.DataType, "this", exp.DTypeSMALLINT)
	case exp.DTypeBIGSERIAL:
		dataType = exp.New(exp.DataType, "this", exp.DTypeBIGINT)
	}

	if dataType != nil {
		expression.GetExpr("kind").Replace(dataType)
		constraints := expression.GetList("constraints")
		generated := exp.New(exp.ColumnConstraint, "kind", exp.New(exp.GeneratedAsIdentityColumnConstraint, "this", false))
		notnull := exp.New(exp.ColumnConstraint, "kind", exp.New(exp.NotNullColumnConstraint))

		contains := func(target *exp.Expression) bool {
			for _, c := range constraints {
				if ce, ok := c.(*exp.Expression); ok && postgresPyEq(ce, target) {
					return true
				}
			}
			return false
		}

		if !contains(notnull) {
			constraints = append([]any{notnull}, constraints...)
		}
		if !contains(generated) {
			constraints = append([]any{generated}, constraints...)
		}
		expression.Set("constraints", constraints)
	}

	return expression
}

// _json_extract_sql
func postgresJSONExtractSQL(name, op string) handler {
	return func(g *Generator, e *exp.Expression) string {
		if truthyValue(e.Get("only_json_types")) {
			return jsonExtractSegments(name, false, op)(g, e)
		}
		return jsonExtractSegments(name, true, "")(g, e)
	}
}

// _unix_to_time_sql
func postgresUnixToTimeSQL(g *Generator, e *exp.Expression) string {
	scale := e.GetExpr("scale")
	timestamp := e.This()

	// scale in (None, exp.UnixToTime.SECONDS) — SECONDS is Literal.number(0)
	if scale == nil || postgresPyEq(scale, dlhNum("0")) {
		return g.funcSQL("TO_TIMESTAMP", timestamp, postgresFormatTimeArg(g, e))
	}

	return g.funcSQL("TO_TIMESTAMP",
		exp.New(exp.Div, "this", timestamp, "expression", exp.FromArgList(exp.Pow, []any{dlhNum("10"), scale})),
		postgresFormatTimeArg(g, e),
	)
}

// _levenshtein_sql
func postgresLevenshteinSQL(g *Generator, e *exp.Expression) string {
	name := "LEVENSHTEIN"
	if truthyValue(e.Get("max_dist")) {
		name = "LEVENSHTEIN_LESS_EQUAL"
	}

	return renameFunc(name)(g, e)
}

// _versioned_anyvalue_sql
func postgresVersionedAnyValueSQL(g *Generator, e *exp.Expression) string {
	// https://www.postgresql.org/docs/16/functions-aggregate.html
	// https://www.postgresql.org/about/featurematrix/
	if g.versionLess(16) {
		return anyValueToMaxSQL(g, e)
	}

	return renameFunc("ANY_VALUE")(g, e)
}

// _round_sql
func postgresRoundSQL(g *Generator, e *exp.Expression) string {
	this := g.sql(e, "this")
	decimals := g.sql(e, "decimals")

	if decimals == "" {
		return g.funcSQL("ROUND", this)
	}

	// Python annotates the expression with optimizer.annotate_types here (not
	// ported); only pre-annotated/cast DOUBLE types reach the decimal cast.
	// ROUND(double precision, integer) is not permitted in Postgres
	// so it's necessary to cast to decimal before rounding.
	if f3IsType(e.This(), exp.DTypeDOUBLE) {
		decimalType := exp.New(exp.DataType, "this", exp.DTypeDECIMAL, "expressions", e.Get("expressions"))
		this = g.sql(exp.New(exp.Cast, "this", this, "to", decimalType))
	}

	return g.funcSQL("ROUND", this, decimals)
}

// ---- method overrides, in generators/postgres.py source order ----

// lateral_sql
func postgresLateralSQL(g *Generator, e *exp.Expression) string {
	sql := g.lateralSQL(e)

	if e.Get("cross_apply") != nil {
		sql = sql + " ON TRUE"
	}

	return sql
}

// schemacommentproperty_sql
func postgresSchemaCommentPropertySQL(g *Generator, e *exp.Expression) string {
	g.unsupported("Table comments are not supported in the CREATE statement")
	return ""
}

// commentcolumnconstraint_sql
func postgresCommentColumnConstraintSQL(g *Generator, e *exp.Expression) string {
	g.unsupported("Column comments are not supported in the CREATE statement")
	return ""
}

// columndef_sql
func postgresColumnDefSQL(g *Generator, e *exp.Expression) string {
	// PostgreSQL places parameter modes BEFORE parameter name
	paramConstraint := e.Find(exp.InOutColumnConstraint)

	if paramConstraint != nil {
		modeSQL := g.sql(paramConstraint)
		paramConstraint.Pop() // Remove to prevent double-rendering
		baseSQL := g.columndefSQL(e)
		return modeSQL + " " + baseSQL
	}

	return g.columndefSQL(e)
}

// postgresIsArrayJSONType mirrors annotate_types(arg).is_type("array<json>")
// for already-known types (annotate_types is not ported; cast targets and
// pre-annotated types are visible through Expression.Type()).
func postgresIsArrayJSONType(e *exp.Expression) bool {
	t := e.Type()
	if t == nil || !t.Is(exp.DataType) {
		return false
	}
	if dt, _ := t.Get("this").(exp.DType); dt != exp.DTypeARRAY {
		return false
	}
	exprs := t.Expressions()
	if len(exprs) != 1 {
		return false
	}
	dt, _ := exprs[0].Get("this").(exp.DType)
	return dt == exp.DTypeJSON && len(exprs[0].Expressions()) == 0
}

// unnest_sql
func postgresUnnestSQL(g *Generator, e *exp.Expression) string {
	exprs := e.Expressions()
	if len(exprs) == 1 {
		arg := exprs[0]
		if arg.Is(exp.GenerateDateArray) {
			// exp.GenerateSeries(**arg.args)
			var pairs []any
			for _, k := range arg.ArgKeys() {
				pairs = append(pairs, k, arg.Get(k))
			}
			generateSeries := exp.New(exp.GenerateSeries, pairs...)

			if e.Parent().Is(exp.From, exp.Join) {
				// exp.select("value::date")
				projection := exp.New(exp.Cast,
					"this", exp.NewColumn(exp.ToIdentifier("value", nil), nil, nil, nil),
					"to", exp.New(exp.DataType, "this", exp.DTypeDATE),
				)

				// exp.Table(this=generate_series).as_("_t", table=["value"])
				table := exp.New(exp.Table, "this", generateSeries)
				tableAlias := exp.New(exp.TableAlias, "this", exp.ToIdentifier("_t", nil))
				table.Set("alias", tableAlias)
				tableAlias.Append("columns", exp.ToIdentifier("value", nil))

				sel := exp.New(exp.Select, "expressions", []any{projection})
				sel.Set("from_", exp.New(exp.From, "this", table))

				// .subquery(expression.args.get("alias") or "_unnested_generate_series")
				var alias *exp.Expression
				if a := e.GetExpr("alias"); a != nil {
					alias = a
				} else {
					alias = exp.New(exp.TableAlias, "this", exp.ToIdentifier("_unnested_generate_series", nil))
				}
				generateSeries = exp.New(exp.Subquery, "this", sel, "alias", alias)
			}

			return g.sql(generateSeries)
		}

		// Python annotates arg with optimizer.annotate_types here (not
		// ported); cast targets and pre-annotated types are still visible.
		this := arg
		if postgresIsArrayJSONType(this) {
			for this.Is(exp.Cast) {
				this = this.This()
			}

			argAsJSON := g.sql(dlhCastType(this, exp.DTypeJSON, f3BaseTypeMapping, true))
			alias := g.sql(e, "alias")
			if alias != "" {
				alias = " AS " + alias
			}

			if truthyValue(e.Get("offset")) {
				g.unsupported("Unsupported JSON_ARRAY_ELEMENTS with offset")
			}

			return "JSON_ARRAY_ELEMENTS(" + argAsJSON + ")" + alias
		}
	}

	return g.unnestSQL(e)
}

// bracket_sql: forms like ARRAY[1, 2, 3][3] aren't allowed; we need to wrap the ARRAY.
func postgresBracketSQL(g *Generator, e *exp.Expression) string {
	if e.This().Is(exp.Array) {
		e.Set("this", f4Paren(e.This(), false))
	}

	return g.bracketSQL(e)
}

// matchagainst_sql
func postgresMatchAgainstSQL(g *Generator, e *exp.Expression) string {
	this := g.sql(e, "this")
	var expressions []string
	for _, x := range e.Expressions() {
		expressions = append(expressions, g.sql(x)+" @@ "+this)
	}
	sql := strings.Join(expressions, " OR ")
	if len(expressions) > 1 {
		return "(" + sql + ")"
	}
	return sql
}

// alterset_sql
func postgresAlterSetSQL(g *Generator, e *exp.Expression) string {
	exprs := g.expressions(e, exprsOpts{Flat: true})
	if exprs != "" {
		exprs = "(" + exprs + ")"
	}

	accessMethod := g.sql(e, "access_method")
	if accessMethod != "" {
		accessMethod = "ACCESS METHOD " + accessMethod
	}
	tablespace := g.sql(e, "tablespace")
	if tablespace != "" {
		tablespace = "TABLESPACE " + tablespace
	}
	option := g.sql(e, "option")

	return "SET " + exprs + accessMethod + tablespace + option
}

// datatype_sql
func postgresDatatypeSQL(g *Generator, e *exp.Expression) string {
	if f3IsType(e, exp.DTypeARRAY) {
		if len(e.GetList("expressions")) > 0 {
			values := g.expressions(e, exprsOpts{Key: "values", Flat: true})
			return g.expressions(e, exprsOpts{Flat: true}) + "[" + values + "]"
		}
		return "ARRAY"
	}

	if f3IsType(e, exp.DTypeENUM) {
		return "ENUM (" + g.expressions(e, exprsOpts{Flat: true}) + ")"
	}

	if f3IsType(e, exp.DTypeDOUBLE, exp.DTypeFLOAT) && len(e.GetList("expressions")) > 0 {
		// Postgres doesn't support precision for REAL and DOUBLE PRECISION types
		return "FLOAT(" + g.expressions(e, exprsOpts{Flat: true}) + ")"
	}

	return g.datatypeSQL(e)
}

// cast_sql
func postgresCastSQL(g *Generator, e *exp.Expression) string {
	this := e.This()

	// Postgres casts DIV() to decimal for transpilation but when roundtripping it's superfluous
	if this.Is(exp.IntDiv) && postgresPyEq(e.GetExpr("to"), exp.New(exp.DataType, "this", exp.DTypeDECIMAL)) {
		return g.sql(this)
	}

	return g.castSQL(e)
}

// array_sql
func postgresArraySQL(g *Generator, e *exp.Expression) string {
	exprs := e.Expressions()
	funcName := g.normalizeFunc("ARRAY")

	if len(exprs) > 0 && exprs[0].Is(exp.Select) {
		return funcName + "(" + g.sql(exprs[0]) + ")"
	}

	return funcName + inlineArraySQL(g, e)
}

// computedcolumnconstraint_sql
func postgresComputedColumnConstraintSQL(g *Generator, e *exp.Expression) string {
	return "GENERATED ALWAYS AS (" + g.sql(e, "this") + ") STORED"
}

// isascii_sql
func postgresIsAsciiSQL(g *Generator, e *exp.Expression) string {
	return "(" + g.sql(e.This()) + " ~ '^[[:ascii:]]*$')"
}

// ignorenulls_sql
func postgresIgnoreNullsSQL(g *Generator, e *exp.Expression) string {
	// https://www.postgresql.org/docs/current/functions-window.html
	g.unsupported("PostgreSQL does not support IGNORE NULLS.")
	return g.sql(e.This())
}

// respectnulls_sql
func postgresRespectNullsSQL(g *Generator, e *exp.Expression) string {
	// https://www.postgresql.org/docs/current/functions-window.html
	g.unsupported("PostgreSQL does not support RESPECT NULLS.")
	return g.sql(e.This())
}

// currentschema_sql (@unsupported_args("this"))
func postgresCurrentSchemaSQL(g *Generator, e *exp.Expression) string {
	g.f3UnsupportedArgs(e, "this")
	return "CURRENT_SCHEMA"
}

// interval_sql
func postgresIntervalSQL(g *Generator, e *exp.Expression) string {
	unit := strings.ToLower(e.Text("unit"))

	this := e.This()
	if strings.HasPrefix(unit, "quarter") && this.Is(exp.Literal) {
		// int(this.to_py()) * 3
		v, err := strconv.Atoi(this.Name())
		if err != nil {
			f, _ := strconv.ParseFloat(this.Name(), 64)
			v = int(f)
		}
		this.Replace(dlhStr(strconv.Itoa(v * 3)))
		e.GetExpr("unit").Replace(exp.NewVar("MONTH"))
	}

	return g.intervalSQL(e)
}

// placeholder_sql
func postgresPlaceholderSQL(g *Generator, e *exp.Expression) string {
	if truthyValue(e.Get("jdbc")) {
		return "?"
	}

	this := ""
	if truthyValue(e.Get("this")) {
		this = "(" + e.Name() + ")"
	}
	return g.settings.NamedPlaceholderToken + this + "s"
}

// arraycontains_sql
func postgresArrayContainsSQL(g *Generator, e *exp.Expression) string {
	// Convert DuckDB's LIST_CONTAINS(array, value) to PostgreSQL
	// PostgreSQL equivalent: CASE WHEN value IS NULL THEN NULL
	//                            ELSE COALESCE(value = ANY(array), FALSE) END
	value := e.Expr()
	array := e.This()

	coalesceExpr := exp.New(exp.Coalesce,
		"this", exp.New(exp.EQ,
			"this", value.Copy(),
			"expression", exp.New(exp.Any, "this", f4Paren(array, false)),
		),
		"expressions", []any{exp.NewFalse()},
	)

	caseExpr := exp.New(exp.Case,
		"ifs", []any{exp.New(exp.If,
			"this", exp.New(exp.Is, "this", value, "expression", exp.NewNull()),
			"true", exp.NewNull(),
		)},
		"default", coalesceExpr,
	)

	return g.sql(caseExpr)
}

func init() {
	RegisterDialect("postgres", map[exp.Kind]handler{
		// TRANSFORMS
		exp.AnyValue:      postgresVersionedAnyValueSQL,
		exp.ArrayConcat:   arrayConcatSQL("ARRAY_CAT"),
		exp.ArrayFilter:   filterArrayUsingUnnest,
		exp.ArrayAppend:   arrayAppendSQL("ARRAY_APPEND", false),
		exp.ArrayPrepend:  arrayAppendSQL("ARRAY_PREPEND", true),
		exp.BitwiseAndAgg: renameFunc("BIT_AND"),
		exp.BitwiseOrAgg:  renameFunc("BIT_OR"),
		exp.BitwiseXor: func(g *Generator, e *exp.Expression) string {
			return g.binary(e, "#")
		},
		exp.BitwiseXorAgg: renameFunc("BIT_XOR"),
		exp.ColumnDef: func(g *Generator, e *exp.Expression) string {
			// transforms.preprocess([_auto_increment_to_serial, _serial_to_generated])
			e = postgresApplyTransforms(g, e, postgresAutoIncrementToSerial, postgresSerialToGenerated)
			return postgresColumnDefSQL(g, e)
		},
		exp.CurrentDate: noParenCurrentDateSQL,
		exp.CurrentTimestamp: func(g *Generator, e *exp.Expression) string {
			return "CURRENT_TIMESTAMP"
		},
		exp.CurrentUser: func(g *Generator, e *exp.Expression) string {
			return "CURRENT_USER"
		},
		exp.CurrentVersion: renameFunc("VERSION"),
		exp.DateAdd:        postgresDateAddSQL("+"),
		exp.DateDiff:       postgresDateDiffSQL,
		exp.DateStrToDate: func(g *Generator, e *exp.Expression) string {
			return datestrtodateSQL(g, e)
		},
		exp.DateSub:                 postgresDateAddSQL("-"),
		exp.Explode:                 renameFunc("UNNEST"),
		exp.ExplodingGenerateSeries: renameFunc("GENERATE_SERIES"),
		exp.GenerateSeries:          generateSeriesSQL("GENERATE_SERIES", ""),
		exp.Getbit:                  getbitSQL,
		exp.GroupConcat: func(g *Generator, e *exp.Expression) string {
			return groupconcatSQL(g, e, "STRING_AGG", ",", false, false)
		},
		exp.IntDiv: renameFunc("DIV"),
		exp.JSONArrayAgg: func(g *Generator, e *exp.Expression) string {
			return g.funcSQLOpts("JSON_AGG", "(", g.sql(e, "order")+")", true, g.sql(e, "this"))
		},
		exp.JSONExtract:       postgresJSONExtractSQL("JSON_EXTRACT_PATH", "->"),
		exp.JSONExtractScalar: postgresJSONExtractSQL("JSON_EXTRACT_PATH_TEXT", "->>"),
		exp.JSONBExtract: func(g *Generator, e *exp.Expression) string {
			return g.binary(e, "#>")
		},
		exp.JSONBExtractScalar: func(g *Generator, e *exp.Expression) string {
			return g.binary(e, "#>>")
		},
		exp.JSONBContains: func(g *Generator, e *exp.Expression) string {
			return g.binary(e, "?")
		},
		exp.ParseJSON: func(g *Generator, e *exp.Expression) string {
			return g.sql(dlhCastType(e.This(), exp.DTypeJSON, f3BaseTypeMapping, true))
		},
		exp.JSONPathKey: jsonPathKeyOnlyName,
		exp.JSONPathRoot: func(g *Generator, e *exp.Expression) string {
			return ""
		},
		exp.JSONPathSubscript: func(g *Generator, e *exp.Expression) string {
			return g.jsonPathPart(e.ThisValue())
		},
		exp.LastDay:        noLastDaySQL,
		exp.LogicalOr:      renameFunc("BOOL_OR"),
		exp.LogicalAnd:     renameFunc("BOOL_AND"),
		exp.Max:            maxOrGreatest,
		exp.MapFromEntries: noMapFromEntriesSQL,
		exp.Min:            minOrLeast,
		exp.Merge:          mergeWithoutTargetSQL,
		exp.PartitionedByProperty: func(g *Generator, e *exp.Expression) string {
			return "PARTITION BY " + g.sql(e, "this")
		},
		exp.PercentileCont: postgresPercentileSQL,
		exp.PercentileDisc: postgresPercentileSQL,
		exp.Pivot:          noPivotSQL,
		exp.Rand:           renameFunc("RANDOM"),
		exp.RegexpLike: func(g *Generator, e *exp.Expression) string {
			return g.binary(e, "~")
		},
		exp.RegexpILike: func(g *Generator, e *exp.Expression) string {
			return g.binary(e, "~*")
		},
		exp.RegexpReplace: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("REGEXP_REPLACE",
				e.Get("this"),
				e.Get("expression"),
				e.Get("replacement"),
				e.Get("position"),
				e.Get("occurrence"),
				regexpReplaceGlobalModifier(e),
			)
		},
		exp.Round: postgresRoundSQL,
		exp.Select: func(g *Generator, e *exp.Expression) string {
			// transforms.preprocess([eliminate_semi_and_anti_joins, eliminate_qualify])
			e = postgresApplyTransforms(g, e, transforms.EliminateSemiAndAntiJoins, transforms.EliminateQualify)
			return g.selectSQL(e)
		},
		exp.SHA2:       sha256SQL,
		exp.SHA2Digest: sha2DigestSQL,
		exp.StrPosition: func(g *Generator, e *exp.Expression) string {
			return strpositionSQL(g, e, "POSITION", false, false, true)
		},
		exp.StrToDate: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TO_DATE", e.Get("this"), postgresFormatTimeArg(g, e))
		},
		exp.StrToTime: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TO_TIMESTAMP", e.Get("this"), postgresFormatTimeArg(g, e))
		},
		exp.StructExtract:      structExtractSQL,
		exp.Substring:          postgresSubstringSQL,
		exp.TimeFromParts:      renameFunc("MAKE_TIME"),
		exp.TimestampFromParts: renameFunc("MAKE_TIMESTAMP"),
		exp.TimestampTrunc:     timestamptruncSQL("DATE_TRUNC", true),
		exp.TimeStrToTime: func(g *Generator, e *exp.Expression) string {
			return timestrtotimeSQL(g, e, false)
		},
		exp.TimeToStr: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TO_CHAR", e.Get("this"), postgresFormatTimeArg(g, e))
		},
		exp.ToChar: func(g *Generator, e *exp.Expression) string {
			if truthyValue(e.Get("format")) {
				return g.functionFallbackSQL(e)
			}
			return g.toCharSQL(e)
		},
		exp.Trim: func(g *Generator, e *exp.Expression) string {
			return trimSQLDlh(g, e, "")
		},
		exp.TryCast: func(g *Generator, e *exp.Expression) string {
			// no_trycast_sql: self.cast_sql(expression)
			return postgresCastSQL(g, e)
		},
		exp.TsOrDsAdd:  postgresDateAddSQL("+"),
		exp.TsOrDsDiff: postgresDateDiffSQL,
		exp.Uuid: func(g *Generator, e *exp.Expression) string {
			return "GEN_RANDOM_UUID()"
		},
		exp.TimeToUnix: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("DATE_PART", dlhStr("epoch"), e.This())
		},
		exp.VariancePop:    renameFunc("VAR_POP"),
		exp.Variance:       renameFunc("VAR_SAMP"),
		exp.Xor:            boolXorSQL,
		exp.Unicode:        renameFunc("ASCII"),
		exp.UnixToTime:     postgresUnixToTimeSQL,
		exp.Levenshtein:    postgresLevenshteinSQL,
		exp.JSONObjectAgg:  renameFunc("JSON_OBJECT_AGG"),
		exp.JSONBObjectAgg: renameFunc("JSONB_OBJECT_AGG"),
		exp.CountIf:        countIfToSum,

		// Method overrides
		exp.Lateral:                  postgresLateralSQL,
		exp.SchemaCommentProperty:    postgresSchemaCommentPropertySQL,
		exp.CommentColumnConstraint:  postgresCommentColumnConstraintSQL,
		exp.Unnest:                   postgresUnnestSQL,
		exp.Bracket:                  postgresBracketSQL,
		exp.MatchAgainst:             postgresMatchAgainstSQL,
		exp.AlterSet:                 postgresAlterSetSQL,
		exp.DataType:                 postgresDatatypeSQL,
		exp.Cast:                     postgresCastSQL,
		exp.Array:                    postgresArraySQL,
		exp.ComputedColumnConstraint: postgresComputedColumnConstraintSQL,
		exp.IsAscii:                  postgresIsAsciiSQL,
		exp.IgnoreNulls:              postgresIgnoreNullsSQL,
		exp.RespectNulls:             postgresRespectNullsSQL,
		exp.CurrentSchema:            postgresCurrentSchemaSQL,
		exp.Interval:                 postgresIntervalSQL,
		exp.Placeholder:              postgresPlaceholderSQL,
		exp.ArrayContains:            postgresArrayContainsSQL,
	}, GenVirtual{})
}

// postgresPercentileSQL mirrors the transforms.preprocess dispatch tail for
// the PercentileCont/PercentileDisc entries (no <key>_sql method exists, so
// a same-kind Func result falls back to function_fallback_sql).
func postgresPercentileSQL(g *Generator, e *exp.Expression) string {
	kind := e.Kind()
	out := postgresApplyTransforms(g, e, transforms.AddWithinGroupForPercentiles)
	if out.Kind() == kind {
		return g.functionFallbackSQL(out)
	}
	return g.callHandler(out.Kind(), out)
}
