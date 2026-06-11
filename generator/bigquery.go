// Port of sqlglot/generators/bigquery.py (BigQueryGenerator): module-level
// helpers, TRANSFORMS lambdas and method overrides. All class-level data
// tables are generated in settings_gen.go; only functions are ported here.

package generator

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/timefmt"
	"github.com/jonathan-fulton/sqlglot-go/transforms"
)

// DQUOTES_ESCAPING_JSON_FUNCTIONS
var bigqueryDquotesEscapingJSONFunctions = map[string]bool{
	"JSON_QUERY":       true,
	"JSON_VALUE":       true,
	"JSON_QUERY_ARRAY": true,
}

// bigquerySeqGet mirrors helper.seq_get for expression slices.
func bigquerySeqGet(list []*exp.Expression, i int) *exp.Expression {
	if i >= 0 && i < len(list) {
		return list[i]
	}
	return nil
}

// preprocessThen mirrors transforms.preprocess([...]): apply the transforms
// to a copy, then re-dispatch — to the given base handler when the kind is
// unchanged, otherwise through the generator.
func preprocessThen(base handler, fns ...transforms.Transform) handler {
	return func(g *Generator, e *exp.Expression) string {
		expression := e.Copy()
		func() {
			defer func() {
				if r := recover(); r != nil {
					if ue, ok := r.(*transforms.UnsupportedError); ok {
						g.unsupported(ue.Message)
						return
					}
					panic(r)
				}
			}()
			expression = transforms.Preprocess(fns...)(expression)
		}()
		if expression.Kind() == e.Kind() {
			return base(g, expression)
		}
		return g.sqlNoComment(expression)
	}
}

// _derived_table_values_to_unnest
func bigqueryDerivedTableValuesToUnnest(g *Generator, e *exp.Expression) string {
	if e.FindAncestor(exp.From, exp.Join) == nil {
		return g.valuesSQL(e, true)
	}

	var structs []any
	alias := e.GetExpr("alias")
	for _, tup := range e.FindAll(exp.Tuple) {
		tupExprs := tup.Expressions()
		var fieldAliases []any
		if alias != nil && len(alias.GetList("columns")) > 0 {
			fieldAliases = alias.GetList("columns")
		} else {
			for i := range tupExprs {
				fieldAliases = append(fieldAliases, fmt.Sprintf("_c%d", i))
			}
		}
		var expressions []any
		for i, fld := range tupExprs {
			if i >= len(fieldAliases) {
				break
			}
			expressions = append(expressions, exp.New(exp.PropertyEQ,
				"this", exp.ToIdentifierExpr(fieldAliases[i], nil, true),
				"expression", fld,
			))
		}
		structs = append(structs, exp.New(exp.Struct, "expressions", expressions))
	}

	// Due to `UNNEST_COLUMN_ONLY`, it is expected that the table alias be contained in the columns expression
	var aliasNameOnly *exp.Expression
	if alias != nil {
		aliasNameOnly = exp.New(exp.TableAlias, "columns", []any{alias.This()})
	}
	return g.unnestSQL(exp.New(exp.Unnest,
		"expressions", []any{exp.New(exp.Array, "expressions", structs)},
		"alias", aliasNameOnly,
	))
}

// _returnsproperty_sql
func bigqueryReturnsPropertySQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	var thisSQL string
	if this.Is(exp.Schema) {
		thisSQL = g.sql(this, "this") + " <" + g.expressions(this, exprsOpts{}) + ">"
	} else {
		thisSQL = g.sql(this)
	}
	return "RETURNS " + thisSQL
}

// _create_sql
func bigqueryCreateSQL(g *Generator, e *exp.Expression) string {
	returns := e.Find(exp.ReturnsProperty)
	if strings.ToUpper(e.GetString("kind")) == "FUNCTION" && returns != nil &&
		truthyValue(returns.Get("is_table")) {
		e.Set("kind", "TABLE FUNCTION")

		if expr := e.Expr(); expr.Is(exp.Subquery, exp.Literal) {
			e.Set("expression", expr.This())
		}
	}

	return g.createSQL(e)
}

// _alias_ordered_group
//
// https://issuetracker.google.com/issues/162294746
// workaround for bigquery bug when grouping by an expression and then ordering
// WITH x AS (SELECT 1 y)
// SELECT y + 1 z
// FROM x
// GROUP BY x + 1
// ORDER by z
func bigqueryAliasOrderedGroup(expression *exp.Expression) *exp.Expression {
	if expression.Is(exp.Select) {
		group := expression.GetExpr("group")
		order := expression.GetExpr("order")

		if group != nil && order != nil {
			// Python keys the dict by the expression itself (structural
			// hash); the base-dialect SQL is the Go stand-in for that key.
			aliases := map[string]*exp.Expression{}
			for _, sel := range expression.Expressions() {
				if sel.Is(exp.Alias) {
					aliases[dlhPyStr(sel.This())] = sel.GetExpr("alias")
				}
			}

			for _, grouped := range group.Expressions() {
				if f4IsInt(grouped) {
					continue
				}
				if alias := aliases[dlhPyStr(grouped)]; alias != nil {
					grouped.Replace(exp.NewColumn(alias, nil, nil, nil))
				}
			}
		}
	}

	return expression
}

// _pushdown_cte_column_names
//
// BigQuery doesn't allow column names when defining a CTE, so we try to push
// them down.
func bigqueryPushdownCTEColumnNames(expression *exp.Expression) *exp.Expression {
	if expression.Is(exp.CTE) {
		alias := expression.GetExpr("alias")
		var columnNames []*exp.Expression
		if alias != nil {
			columnNames = exp.ExprList(alias.GetList("columns"))
		}
		if len(columnNames) == 0 {
			return expression
		}

		cteQuery := expression.This()

		if bigqueryQueryIsStar(cteQuery) {
			// Python logs a warning here ("Can't push down CTE column names
			// for star queries...") and bails out.
			return expression
		}

		alias.Set("columns", nil)

		selects := bigqueryQuerySelects(cteQuery)
		for i, name := range columnNames {
			if i >= len(selects) {
				break
			}
			sel := selects[i]
			toReplace := sel

			if sel.Is(exp.Alias) {
				sel = sel.This()
			}

			// Inner aliases are shadowed by the CTE column names
			toReplace.Replace(exp.New(exp.Alias,
				"this", sel.Copy(),
				"alias", exp.ToIdentifierExpr(name.Name(), nil, false),
			))
		}
	}

	return expression
}

// bigqueryExprIsStar mirrors Expression.is_star.
func bigqueryExprIsStar(e *exp.Expression) bool {
	return e.Is(exp.Star) ||
		(e.Is(exp.Column) && e.This().Is(exp.Star)) ||
		(e.Is(exp.Dot) && e.Expr().Is(exp.Star))
}

// bigqueryQueryIsStar mirrors Query.is_star for Select/Subquery/SetOperation.
func bigqueryQueryIsStar(e *exp.Expression) bool {
	switch {
	case e.Is(exp.Select):
		for _, proj := range e.Expressions() {
			if bigqueryExprIsStar(proj) {
				return true
			}
		}
	case e.Is(exp.SetOperation):
		return bigqueryQueryIsStar(e.This()) || bigqueryQueryIsStar(e.Expr())
	case e.Is(exp.Subquery):
		return bigqueryQueryIsStar(e.This())
	}
	return false
}

// bigqueryQuerySelects mirrors Query.selects.
func bigqueryQuerySelects(e *exp.Expression) []*exp.Expression {
	switch {
	case e.Is(exp.Select):
		return e.Expressions()
	case e.Is(exp.SetOperation), e.Is(exp.Subquery):
		if this := e.This(); this != nil {
			return bigqueryQuerySelects(this.Unnest())
		}
	}
	return nil
}

// _array_contains_sql
func bigqueryArrayContainsSQL(g *Generator, e *exp.Expression) string {
	unnest := exp.New(exp.Unnest, "expressions", []any{e.This()})
	unnest.Set("alias", exp.New(exp.TableAlias,
		"this", exp.ToIdentifier("_unnest", nil),
		"columns", []any{exp.ToIdentifier("_col", nil)},
	))

	sel := exp.New(exp.Select, "expressions", []any{dlhNum("1")})
	sel.Set("from_", exp.New(exp.From, "this", unnest))
	sel.Set("where", exp.New(exp.Where, "this", exp.New(exp.EQ,
		"this", exp.NewColumn("_col", nil, nil, nil),
		"expression", e.Expr(),
	)))

	return g.sql(exp.New(exp.Exists, "this", sel))
}

// _ts_or_ds_add_sql
func bigqueryTsOrDsAddSQL(g *Generator, e *exp.Expression) string {
	return dateAddIntervalSQL("DATE", "ADD")(g, tsOrDsAddCast(e))
}

// _ts_or_ds_diff_sql
func bigqueryTsOrDsDiffSQL(g *Generator, e *exp.Expression) string {
	e.This().Replace(dlhCastType(e.This(), exp.DTypeTIMESTAMP, f3BaseTypeMapping, true))
	e.Expr().Replace(dlhCastType(e.Expr(), exp.DTypeTIMESTAMP, f3BaseTypeMapping, true))
	unit := unitToVar(e, "DAY")
	return g.funcSQL("DATE_DIFF", e.Get("this"), e.Get("expression"), unit)
}

// _unix_to_time_sql
func bigqueryUnixToTimeSQL(g *Generator, e *exp.Expression) string {
	scale := e.GetExpr("scale")
	timestamp := e.This()

	scaleNum := ""
	if scale != nil && scale.IsExactly(exp.Literal) && !scale.IsString() {
		scaleNum = scale.Name()
	}

	if scale == nil || scaleNum == "0" {
		return g.funcSQL("TIMESTAMP_SECONDS", timestamp)
	}
	if scaleNum == "3" {
		return g.funcSQL("TIMESTAMP_MILLIS", timestamp)
	}
	if scaleNum == "6" {
		return g.funcSQL("TIMESTAMP_MICROS", timestamp)
	}

	unixSeconds := dlhCastType(
		exp.New(exp.Div, "this", timestamp, "expression",
			exp.FromArgList(exp.Pow, []any{dlhNum("10"), scale})),
		exp.DTypeBIGINT, f3BaseTypeMapping, true,
	)
	return g.funcSQL("TIMESTAMP_SECONDS", unixSeconds)
}

// _str_to_datetime_sql
func bigqueryStrToDatetimeSQL(g *Generator, e *exp.Expression) string {
	this := g.sql(e, "this")
	dtype := "DATE"
	if !e.Is(exp.StrToDate) {
		dtype = "TIMESTAMP"
	}

	if truthyValue(e.Get("safe")) {
		fmtSQL := timefmt.FormatTime(g.sql(e, "format"), g.flags.InverseFormatMapping)
		return fmt.Sprintf("SAFE_CAST(%s AS %s FORMAT %s)", this, dtype, fmtSQL)
	}

	fmtSQL := g.formatTime(e)
	return g.funcSQL("PARSE_"+dtype, fmtSQL, this, e.Get("zone"))
}

// _levenshtein_sql (@unsupported_args("ins_cost", "del_cost", "sub_cost"))
func bigqueryLevenshteinSQL(g *Generator, e *exp.Expression) string {
	g.f3UnsupportedArgs(e, "ins_cost", "del_cost", "sub_cost")

	var maxDist any
	if md := e.GetExpr("max_dist"); md != nil {
		maxDist = exp.New(exp.Kwarg, "this", exp.NewVar("max_distance"), "expression", md)
	}

	return g.funcSQL("EDIT_DISTANCE", e.Get("this"), e.Get("expression"), maxDist)
}

// _json_extract_sql
func bigqueryJSONExtractSQL(g *Generator, e *exp.Expression) string {
	name, _ := e.MetaGet("name").(string)
	if name == "" {
		name = f2SQLName(e.Kind())
	}
	upper := strings.ToUpper(name)

	dquoteEscaping := bigqueryDquotesEscapingJSONFunctions[upper]

	if dquoteEscaping {
		g.quoteJSONPathKeyUsingBrackets = false
	}

	sql := renameFunc(upper)(g, e)

	if dquoteEscaping {
		g.quoteJSONPathKeyUsingBrackets = true
	}

	return sql
}

// TS_OR_DS_TYPES
var bigqueryTsOrDsTypes = []exp.Kind{
	exp.TsOrDsToDatetime,
	exp.TsOrDsToTimestamp,
	exp.TsOrDsToTime,
	exp.TsOrDsToDate,
}

// bigqueryTextTypes mirrors exp.DataType.TEXT_TYPES.
var bigqueryTextTypes = map[exp.DType]bool{
	exp.DTypeCHAR:     true,
	exp.DTypeNCHAR:    true,
	exp.DTypeNVARCHAR: true,
	exp.DTypeTEXT:     true,
	exp.DTypeVARCHAR:  true,
	exp.DTypeNAME:     true,
}

// datetrunc_sql
func bigqueryDatetruncSQL(g *Generator, e *exp.Expression) string {
	unit := e.GetExpr("unit")
	var unitSQL any
	if unit.IsString() {
		unitSQL = unit.Name()
	} else {
		unitSQL = g.sql(unit)
	}
	return g.funcSQL("DATE_TRUNC", e.Get("this"), unitSQL, e.Get("zone"))
}

// mod_sql
func bigqueryModSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	expr := e.Expr()
	if this.Is(exp.Paren) {
		this = this.Unnest()
	}
	if expr.Is(exp.Paren) {
		expr = expr.Unnest()
	}
	return g.funcSQL("MOD", this, expr)
}

// column_parts
func bigqueryColumnParts(g *Generator, e *exp.Expression) string {
	if truthyValue(e.MetaGet("quoted_column")) {
		// If a column reference is of the form `dataset.table`.name, we need
		// to preserve the quoted table path, otherwise the reference breaks
		parts := bigqueryColumnPartsList(e)
		names := make([]string, 0, len(parts))
		for _, p := range parts[:len(parts)-1] {
			names = append(names, p.Name())
		}
		tablePath := g.sql(exp.New(exp.Identifier, "this", strings.Join(names, "."), "quoted", true))
		return tablePath + "." + g.sql(e, "this")
	}

	return g.columnPartsBase(e)
}

// bigqueryColumnPartsList mirrors Column.parts.
func bigqueryColumnPartsList(column *exp.Expression) []*exp.Expression {
	var parts []*exp.Expression
	for _, key := range []string{"catalog", "db", "table", "this"} {
		if part := column.GetExpr(key); part != nil {
			parts = append(parts, part)
		}
	}
	return parts
}

// bigqueryTablePartsList mirrors Table.parts (flattening Dots).
func bigqueryTablePartsList(table *exp.Expression) []*exp.Expression {
	var parts []*exp.Expression
	for _, key := range []string{"catalog", "db", "this"} {
		part := table.GetExpr(key)
		if part == nil {
			continue
		}
		if part.Is(exp.Dot) {
			parts = append(parts, part.Flatten(true)...)
		} else {
			parts = append(parts, part)
		}
	}
	return parts
}

// table_parts
func bigqueryTableParts(g *Generator, e *exp.Expression) string {
	// Depending on the context, `x.y` may not resolve to the same data source as `x`.`y`, so
	// we need to make sure the correct quoting is used in each case.
	//
	// For example, if there is a CTE x that clashes with a schema name, then the former will
	// return the table y in that schema, whereas the latter will return the CTE's y column:
	//
	// - WITH x AS (SELECT [1, 2] AS y) SELECT * FROM x, `x.y`   -> cross join
	// - WITH x AS (SELECT [1, 2] AS y) SELECT * FROM x, `x`.`y` -> implicit unnest
	if truthyValue(e.MetaGet("quoted_table")) {
		var names []string
		for _, p := range bigqueryTablePartsList(e) {
			names = append(names, p.Name())
		}
		return g.sql(exp.New(exp.Identifier, "this", strings.Join(names, "."), "quoted", true))
	}

	return g.tablePartsBase(e)
}

// timetostr_sql
func bigqueryTimetostrSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	var funcName string
	switch {
	case this.Is(exp.TsOrDsToDatetime):
		funcName = "FORMAT_DATETIME"
	case this.Is(exp.TsOrDsToTimestamp):
		funcName = "FORMAT_TIMESTAMP"
	case this.Is(exp.TsOrDsToTime):
		funcName = "FORMAT_TIME"
	default:
		funcName = "FORMAT_DATE"
	}

	timeExpr := e
	if this.Is(bigqueryTsOrDsTypes...) {
		timeExpr = this
	}
	return g.funcSQL(funcName, g.formatTime(e), timeExpr.Get("this"), e.Get("zone"))
}

// eq_sql
func bigqueryEqSQL(g *Generator, e *exp.Expression) string {
	// Operands of = cannot be NULL in BigQuery
	if e.This().Is(exp.Null) || e.Expr().Is(exp.Null) {
		if !e.Parent().Is(exp.Update) {
			return "NULL"
		}
	}

	return g.binary(e, "=")
}

// attimezone_sql
func bigqueryAttimezoneSQL(g *Generator, e *exp.Expression) string {
	parent := e.Parent()

	// BigQuery allows CAST(.. AS {STRING|TIMESTAMP} [FORMAT <fmt> [AT TIME ZONE <tz>]]).
	// Only the TIMESTAMP one should use the below conversion, when AT TIME ZONE is included.
	if !parent.Is(exp.Cast) || !f3IsType(parent.GetExpr("to"), exp.DTypeTEXT) {
		return g.funcSQL("TIMESTAMP", g.funcSQL("DATETIME", e.Get("this"), e.Get("zone")))
	}

	return g.attimezoneSQL(e)
}

// cast_sql
func bigqueryCastSQLPrefix(g *Generator, e *exp.Expression, safePrefix string) string {
	this := e.This()

	// This ensures that inline type-annotated ARRAY literals like ARRAY<INT64>[1, 2, 3]
	// are roundtripped unaffected. The inner check excludes ARRAY(SELECT ...) expressions,
	// because they aren't literals and so the above syntax is invalid BigQuery.
	if this.Is(exp.Array) {
		elem := bigquerySeqGet(this.Expressions(), 0)
		if !(elem != nil && elem.Find(exp.Query) != nil) {
			return g.sql(e, "to") + g.sql(this)
		}
	}

	return g.castSQLPrefix(e, safePrefix)
}

func bigqueryCastSQL(g *Generator, e *exp.Expression) string {
	return bigqueryCastSQLPrefix(g, e, "")
}

// trycast_sql
func bigqueryTrycastSQL(g *Generator, e *exp.Expression) string {
	return bigqueryCastSQLPrefix(g, e, "SAFE_")
}

// bracket_sql
func bigqueryBracketSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	expressions := e.Expressions()

	if len(expressions) == 1 && this != nil && f3IsType(this, exp.DTypeSTRUCT) {
		arg := expressions[0]
		// Python annotates `arg` with optimizer.annotate_types (not ported);
		// annotated/string-literal-only behavior below.
		isText := false
		if t := arg.Type(); t != nil {
			if dt, ok := t.Get("this").(exp.DType); ok {
				isText = bigqueryTextTypes[dt]
			}
		} else if arg.IsExactly(exp.Literal) && arg.IsString() {
			isText = true
		}

		if isText {
			// BQ doesn't support bracket syntax with string values for structs
			return g.sql(this) + "." + arg.Name()
		}
	}

	expressionsSQL := g.expressions(e, exprsOpts{Flat: true})
	offset := e.Get("offset")

	if n, ok := f2Int(offset); ok {
		switch n {
		case 0:
			expressionsSQL = "OFFSET(" + expressionsSQL + ")"
		case 1:
			expressionsSQL = "ORDINAL(" + expressionsSQL + ")"
		default:
			g.unsupported(fmt.Sprintf("Unsupported array offset: %d", n))
		}
	} else if offset != nil {
		g.unsupported(fmt.Sprintf("Unsupported array offset: %v", offset))
	}

	if truthyValue(e.Get("safe")) {
		expressionsSQL = "SAFE_" + expressionsSQL
	}

	return g.sql(this) + "[" + expressionsSQL + "]"
}

// in_unnest_op
func bigqueryInUnnestOp(g *Generator, unnest *exp.Expression) string {
	return g.sql(unnest)
}

// version_sql
func bigqueryVersionSQL(g *Generator, e *exp.Expression) string {
	if e.Name() == "TIMESTAMP" {
		e.Set("this", "SYSTEM_TIME")
	}
	return g.versionSQL(e)
}

// contains_sql
func bigqueryContainsSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	expr := e.Expr()

	if this.Is(exp.Lower) && expr.Is(exp.Lower) {
		this = this.This()
		expr = expr.This()
	}

	return g.funcSQL("CONTAINS_SUBSTR", this, expr, e.Get("json_scope"))
}

// clusterproperty_sql
func bigqueryClusterPropertySQL(g *Generator, e *exp.Expression) string {
	if e.This() != nil {
		g.unsupported(fmt.Sprintf("Unsupported CLUSTER BY %s", g.sql(e, "this")))
		return ""
	}
	return g.opExpressions("CLUSTER BY", e, false)
}

func init() {
	RegisterDialect("bigquery", map[exp.Kind]handler{
		exp.AIEmbed:        renameFunc("EMBED"),
		exp.AIGenerate:     renameFunc("GENERATE"),
		exp.AISimilarity:   renameFunc("SIMILARITY"),
		exp.ApproxTopK:     renameFunc("APPROX_TOP_COUNT"),
		exp.ApproxDistinct: renameFunc("APPROX_COUNT_DISTINCT"),
		exp.ArgMax:         argMaxOrMinNoCount("MAX_BY"),
		exp.ArgMin:         argMaxOrMinNoCount("MIN_BY"),
		exp.Array:          inlineArrayUnlessQuery,
		exp.ArrayContains:  bigqueryArrayContainsSQL,
		exp.ArrayFilter:    filterArrayUsingUnnest,
		exp.ArrayRemove:    filterArrayUsingUnnest,
		exp.BitwiseAndAgg:  renameFunc("BIT_AND"),
		exp.BitwiseOrAgg:   renameFunc("BIT_OR"),
		exp.BitwiseXorAgg:  renameFunc("BIT_XOR"),
		exp.BitwiseCount:   renameFunc("BIT_COUNT"),
		exp.ByteLength:     renameFunc("BYTE_LENGTH"),
		exp.Cast: preprocessThen(bigqueryCastSQL,
			transforms.RemovePrecisionParameterizedTypes),
		exp.CollateProperty: func(g *Generator, e *exp.Expression) string {
			if truthyValue(e.Get("default")) {
				return "DEFAULT COLLATE " + g.sql(e, "this")
			}
			return "COLLATE " + g.sql(e, "this")
		},
		exp.Commit:  func(*Generator, *exp.Expression) string { return "COMMIT TRANSACTION" },
		exp.CountIf: renameFunc("COUNTIF"),
		exp.Create:  bigqueryCreateSQL,
		exp.CTE: preprocessThen((*Generator).cteSQL,
			bigqueryPushdownCTEColumnNames),
		exp.DateAdd: dateAddIntervalSQL("DATE", "ADD"),
		exp.DateDiff: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("DATE_DIFF", e.Get("this"), e.Get("expression"), unitToVar(e, "DAY"))
		},
		exp.DateFromParts:    renameFunc("DATE"),
		exp.DateStrToDate:    datestrtodateSQL,
		exp.DateSub:          dateAddIntervalSQL("DATE", "SUB"),
		exp.DatetimeAdd:      dateAddIntervalSQL("DATETIME", "ADD"),
		exp.DatetimeSub:      dateAddIntervalSQL("DATETIME", "SUB"),
		exp.DateFromUnixDate: renameFunc("DATE_FROM_UNIX_DATE"),
		exp.FromTimeZone: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("DATETIME", g.funcSQL("TIMESTAMP", e.Get("this"), e.Get("zone")), "'UTC'")
		},
		exp.GenerateSeries: generateSeriesSQL("GENERATE_ARRAY", ""),
		exp.GroupConcat: func(g *Generator, e *exp.Expression) string {
			return groupconcatSQL(g, e, "STRING_AGG", "", false, false)
		},
		exp.Hex: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("UPPER", g.funcSQL("TO_HEX", g.sql(e, "this")))
		},
		exp.HexString: func(g *Generator, e *exp.Expression) string {
			return g.hexstringSQLRepr(e, "FROM_HEX")
		},
		exp.If:                ifSQL("IF", "NULL"),
		exp.ILike:             noILikeSQL,
		exp.IntDiv:            renameFunc("DIV"),
		exp.Int64:             renameFunc("INT64"),
		exp.JSONBool:          renameFunc("BOOL"),
		exp.JSONExtract:       bigqueryJSONExtractSQL,
		exp.JSONExtractArray:  bigqueryJSONExtractSQL,
		exp.JSONExtractScalar: bigqueryJSONExtractSQL,
		exp.JSONFormat: func(g *Generator, e *exp.Expression) string {
			name := "TO_JSON_STRING"
			if truthyValue(e.Get("to_json")) {
				name = "TO_JSON"
			}
			return g.funcSQL(name, e.Get("this"), e.Get("options"))
		},
		exp.JSONKeysAtDepth: renameFunc("JSON_KEYS"),
		exp.JSONValueArray:  renameFunc("JSON_VALUE_ARRAY"),
		exp.Levenshtein:     bigqueryLevenshteinSQL,
		exp.Max:             maxOrGreatest,
		exp.MD5: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TO_HEX", g.funcSQL("MD5", e.Get("this")))
		},
		exp.MD5Digest: renameFunc("MD5"),
		exp.Min:       minOrLeast,
		exp.Normalize: func(g *Generator, e *exp.Expression) string {
			name := "NORMALIZE"
			if truthyValue(e.Get("is_casefold")) {
				name = "NORMALIZE_AND_CASEFOLD"
			}
			return g.funcSQL(name, e.Get("this"), e.Get("form"))
		},
		exp.PartitionedByProperty: func(g *Generator, e *exp.Expression) string {
			return "PARTITION BY " + g.sql(e, "this")
		},
		exp.RegexpExtract: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("REGEXP_EXTRACT",
				e.Get("this"), e.Get("expression"), e.Get("position"), e.Get("occurrence"))
		},
		exp.RegexpExtractAll: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("REGEXP_EXTRACT_ALL", e.Get("this"), e.Get("expression"))
		},
		exp.RegexpReplace:   regexpReplaceSQL,
		exp.RegexpLike:      renameFunc("REGEXP_CONTAINS"),
		exp.ReturnsProperty: bigqueryReturnsPropertySQL,
		exp.Rollback:        func(*Generator, *exp.Expression) string { return "ROLLBACK TRANSACTION" },
		exp.ParseTime: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("PARSE_TIME", g.formatTime(e), e.Get("this"))
		},
		exp.ParseDatetime: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("PARSE_DATETIME", g.formatTime(e), e.Get("this"))
		},
		exp.Select: preprocessThen((*Generator).selectSQL,
			transforms.ExplodeProjectionToUnnest(0),
			transforms.UnqualifyUnnest,
			transforms.EliminateDistinctOn,
			bigqueryAliasOrderedGroup,
			transforms.EliminateSemiAndAntiJoins,
		),
		exp.SHA:        renameFunc("SHA1"),
		exp.SHA2:       sha256SQL,
		exp.SHA1Digest: renameFunc("SHA1"),
		exp.SHA2Digest: sha2DigestSQL,
		exp.StabilityProperty: func(g *Generator, e *exp.Expression) string {
			if e.Name() == "IMMUTABLE" {
				return "DETERMINISTIC"
			}
			return "NOT DETERMINISTIC"
		},
		exp.String: renameFunc("STRING"),
		exp.StrPosition: func(g *Generator, e *exp.Expression) string {
			return strpositionSQL(g, e, "INSTR", true, true, true)
		},
		exp.StrToDate:          bigqueryStrToDatetimeSQL,
		exp.StrToTime:          bigqueryStrToDatetimeSQL,
		exp.SessionUser:        func(*Generator, *exp.Expression) string { return "SESSION_USER()" },
		exp.TimeAdd:            dateAddIntervalSQL("TIME", "ADD"),
		exp.TimeFromParts:      renameFunc("TIME"),
		exp.TimestampFromParts: renameFunc("DATETIME"),
		exp.TimeSub:            dateAddIntervalSQL("TIME", "SUB"),
		exp.TimestampAdd:       dateAddIntervalSQL("TIMESTAMP", "ADD"),
		exp.TimestampDiff:      renameFunc("TIMESTAMP_DIFF"),
		exp.TimestampSub:       dateAddIntervalSQL("TIMESTAMP", "SUB"),
		exp.TimeStrToTime: func(g *Generator, e *exp.Expression) string {
			return timestrtotimeSQL(g, e, false)
		},
		exp.Transaction:       func(*Generator, *exp.Expression) string { return "BEGIN TRANSACTION" },
		exp.TsOrDsAdd:         bigqueryTsOrDsAddSQL,
		exp.TsOrDsDiff:        bigqueryTsOrDsDiffSQL,
		exp.TsOrDsToTime:      renameFunc("TIME"),
		exp.TsOrDsToDatetime:  renameFunc("DATETIME"),
		exp.TsOrDsToTimestamp: renameFunc("TIMESTAMP"),
		exp.Unhex:             renameFunc("FROM_HEX"),
		exp.UnixDate:          renameFunc("UNIX_DATE"),
		exp.UnixToTime:        bigqueryUnixToTimeSQL,
		exp.Uuid:              func(*Generator, *exp.Expression) string { return "GENERATE_UUID()" },
		exp.Values:            bigqueryDerivedTableValuesToUnnest,
		exp.VariancePop:       renameFunc("VAR_POP"),
		exp.SafeDivide:        renameFunc("SAFE_DIVIDE"),

		// Method overrides (auto-discovered <kind>_sql methods in Python).
		exp.DateTrunc:       bigqueryDatetruncSQL,
		exp.Mod:             bigqueryModSQL,
		exp.TimeToStr:       bigqueryTimetostrSQL,
		exp.EQ:              bigqueryEqSQL,
		exp.AtTimeZone:      bigqueryAttimezoneSQL,
		exp.TryCast:         bigqueryTrycastSQL,
		exp.Bracket:         bigqueryBracketSQL,
		exp.Version:         bigqueryVersionSQL,
		exp.Contains:        bigqueryContainsSQL,
		exp.ClusterProperty: bigqueryClusterPropertySQL,
	}, GenVirtual{
		ColumnParts: bigqueryColumnParts,
		TableParts:  bigqueryTableParts,
		InUnnestOp:  bigqueryInUnnestOp,

		// AFTER_HAVING_MODIFIER_TRANSFORMS: BigQuery requires QUALIFY before
		// WINDOW. https://cloud.google.com/bigquery/docs/reference/standard-sql/query-syntax#window_clause
		AfterHavingModifiers: func(g *Generator, e *exp.Expression) []string {
			return []string{
				g.sql(e, "qualify"),
				g.windowsModifier(e),
			}
		},

		// SAFE_JSON_PATH_KEY_RE = ^[\-\w]*$
		SafeJSONPathKey: func(name string) bool {
			for _, r := range name {
				if r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) {
					continue
				}
				return false
			}
			return true
		},
	})
}
