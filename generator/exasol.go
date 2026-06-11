// Port of sqlglot/generators/exasol.py (ExasolGenerator overrides). Only
// functions/lambdas/method overrides are ported; all class-level data lives
// in the generated settings tables.

package generator

import (
	"strconv"
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/optimizer"
)

// DATE_UNITS (parsers/exasol.py)
var exasolDateUnits = map[string]bool{
	"DAY": true, "WEEK": true, "MONTH": true, "YEAR": true,
	"HOUR": true, "MINUTE": true, "SECOND": true,
}

// _sha2_sql
func exasolSHA2SQL(g *Generator, e *exp.Expression) string {
	funcName := "HASH_SHA512"
	if e.Text("length") == "256" {
		funcName = "HASH_SHA256"
	}
	return g.funcSQL(funcName, e.This())
}

// _date_diff_sql
func exasolDateDiffSQL(g *Generator, e *exp.Expression) string {
	unit := strings.ToUpper(e.Text("unit"))
	if unit == "" {
		unit = "DAY"
	}

	if !exasolDateUnits[unit] {
		g.unsupported("'" + unit + "' is not supported in Exasol.")
		return g.functionFallbackSQL(e)
	}

	return g.funcSQL(unit+"S_BETWEEN", e.This(), e.Expr())
}

// _add_local_prefix_for_aliases
// https://docs.exasol.com/db/latest/sql/select.htm#:~:text=If%20you%20have,local.x%3E10
func exasolAddLocalPrefixForAliases(g *Generator, expression *exp.Expression) *exp.Expression {
	key := func(ident *exp.Expression) string {
		return dlhNormalizeIdentifier(g, ident.Copy()).GetString("this")
	}

	if expression.Is(exp.Select) {
		aliases := map[string]*exp.Expression{}
		for _, sel := range expression.Expressions() {
			if sel.Is(exp.Alias) {
				if alias := sel.GetExpr("alias"); alias != nil {
					aliases[key(alias)] = alias
				}
			}
		}

		table := expression.Find(exp.Table)
		var tableIdent *exp.Expression
		if table != nil {
			tableIdent = table.This()
		}

		if tableIdent != nil && strings.ToUpper(tableIdent.Name()) == "LOCAL" && !tableIdent.GetBool("quoted") {
			quoted := true
			tableIdent.Replace(exp.ToIdentifier(strings.ToUpper(tableIdent.Name()), &quoted))
		}

		prefixLocal := func(visible map[string]*exp.Expression) func(*exp.Expression) *exp.Expression {
			return func(node *exp.Expression) *exp.Expression {
				if node.Is(exp.Column) && node.Text("table") == "" && node.This().Is(exp.Identifier) {
					if alias, ok := visible[key(node.This())]; ok {
						unquoted := false
						return exp.New(exp.Column,
							"this", alias.Copy(),
							"table", exp.ToIdentifier("LOCAL", &unquoted),
						)
					}
				}
				return node
			}
		}

		for _, k := range []string{"where", "group", "having"} {
			if arg := expression.GetExpr(k); arg != nil {
				expression.Set(k, arg.Transform(prefixLocal(aliases), true))
			}
		}

		seenAliases := map[string]*exp.Expression{}
		var newSelects []any
		for _, sel := range expression.Expressions() {
			if sel.Is(exp.Alias) {
				inner := sel.This().Transform(prefixLocal(seenAliases), true)
				sel.Set("this", inner)

				if aliasNode := sel.GetExpr("alias"); aliasNode != nil {
					seenAliases[key(aliasNode)] = aliasNode
				}
				newSelects = append(newSelects, sel)
			} else {
				newSelects = append(newSelects, sel.Transform(prefixLocal(seenAliases), true))
			}
		}
		expression.Set("expressions", newSelects)
	}

	return expression
}

// _trunc_sql
func exasolTruncKindSQL(g *Generator, kind string, e *exp.Expression) string {
	unit := e.Text("unit")
	node := e.This()
	if node.Is(exp.Cast) {
		node = node.This()
	}
	exprSQL := g.sql(node)
	if node.Is(exp.Literal) && node.IsString() {
		if kind == "TIMESTAMP" {
			exprSQL = "TIMESTAMP '" + strings.ReplaceAll(node.GetString("this"), "T", " ") + "'"
		} else {
			exprSQL = "DATE '" + node.GetString("this") + "'"
		}
	}
	return "DATE_TRUNC('" + unit + "', " + exprSQL + ")"
}

// _date_trunc_sql
func exasolDateTruncSQL(g *Generator, e *exp.Expression) string {
	return exasolTruncKindSQL(g, "DATE", e)
}

// _timestamp_trunc_sql
func exasolTimestampTruncSQL(g *Generator, e *exp.Expression) string {
	return exasolTruncKindSQL(g, "TIMESTAMP", e)
}

// is_case_insensitive
func exasolIsCaseInsensitive(node *exp.Expression) bool {
	return node.Is(exp.Collate) && strings.ToUpper(node.Text("expression")) == "UTF8_LCASE"
}

// _substring_index_sql
func exasolSubstringIndexSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	delimiter := e.GetExpr("delimiter")
	countNode := e.GetExpr("count")
	countSQL := g.sql(e, "count")
	num := 0
	if countNode.IsNumber() {
		num = dlhIntLiteralValue(countNode)
	}

	haystackSQL := g.sql(this)
	if num == 0 {
		return g.funcSQL("SUBSTR", haystackSQL, "1", "0")
	}

	fromRight := num < 0
	direction := "1"
	if fromRight {
		direction = "-1"
	}
	occur := countSQL
	if fromRight {
		occur = g.funcSQL("ABS", countSQL)
	}

	delimiterSQL := g.sql(delimiter)

	positionHaystack := haystackSQL
	if exasolIsCaseInsensitive(this) {
		positionHaystack = g.funcSQL("LOWER", haystackSQL)
	}
	positionDelimiter := delimiterSQL
	if exasolIsCaseInsensitive(delimiter) {
		positionDelimiter = g.funcSQL("LOWER", delimiterSQL)
	}

	position := g.funcSQL("INSTR", positionHaystack, positionDelimiter, direction, occur)
	nullablePos := g.funcSQL("NULLIF", position, "0")

	if fromRight {
		start := g.funcSQL("NVL", nullablePos+" + "+g.funcSQL("LENGTH", delimiterSQL), direction)
		return g.funcSQL("SUBSTR", haystackSQL, start)
	}

	length := g.funcSQL("NVL", nullablePos+" - 1", g.funcSQL("LENGTH", haystackSQL))
	return g.funcSQL("SUBSTR", haystackSQL, direction, length)
}

// _qualify_unscoped_star
//
// Exasol doesn't support a bare * alongside other select items, so we rewrite
// SELECT *, <other> FROM <Table> into SELECT T.*, <other> FROM <Table> AS T.
func exasolQualifyUnscopedStar(expression *exp.Expression) *exp.Expression {
	if !expression.Is(exp.Select) {
		return expression
	}

	selectExpressions := expression.Expressions()

	isBareStar := func(e *exp.Expression) bool {
		return e.Is(exp.Star) && e.This() == nil
	}

	hasOtherExpression := false
	var bareStarExpr *exp.Expression
	for _, expr := range selectExpressions {
		hasBareStar := isBareStar(expr)
		if hasBareStar && bareStarExpr == nil {
			bareStarExpr = expr
		} else if !hasBareStar {
			hasOtherExpression = true
		}
		if bareStarExpr != nil && hasOtherExpression {
			break
		}
	}

	if bareStarExpr == nil || !hasOtherExpression {
		return expression
	}

	scope := optimizer.BuildScope(expression)

	if scope == nil {
		return expression
	}
	selected := scope.SelectedSources()
	if len(selected) == 0 {
		return expression
	}

	var tableIdentifiers []*exp.Expression
	seen := map[string]bool{}
	for _, ref := range scope.References() {
		ss, ok := selected[ref.Name]
		if !ok || seen[ref.Name] {
			continue
		}
		seen[ref.Name] = true
		var ident *exp.Expression
		if ss.Node.Is(exp.Table) && ss.Node.This().Is(exp.Identifier) {
			ident = ss.Node.This().Copy()
		} else {
			ident = exp.ToIdentifier(ref.Name, nil)
		}
		tableIdentifiers = append(tableIdentifiers, ident)
	}

	var qualifiedStarColumns []*exp.Expression
	for _, ident := range tableIdentifiers {
		qualifiedStarColumns = append(qualifiedStarColumns,
			exp.New(exp.Column, "this", bareStarExpr.Copy(), "table", ident))
	}

	var newSelectExpressions []any
	for _, selectExpr := range selectExpressions {
		if isBareStar(selectExpr) {
			for _, q := range qualifiedStarColumns {
				newSelectExpressions = append(newSelectExpressions, q)
			}
		} else {
			newSelectExpressions = append(newSelectExpressions, selectExpr)
		}
	}

	expression.Set("expressions", newSelectExpressions)
	return expression
}

// _add_date_sql
func exasolAddDateSQL(g *Generator, e *exp.Expression) string {
	var interval *exp.Expression
	if e.Expr().Is(exp.Interval) {
		interval = e.Expr()
	}

	unit := ""
	if interval != nil {
		unit = interval.Text("unit")
	} else {
		unit = e.Text("unit")
	}
	if unit == "" {
		unit = "DAY"
	}
	unit = strings.ToUpper(unit)

	if !exasolDateUnits[unit] {
		g.unsupported("'" + unit + "' is not supported in Exasol.")
		return g.functionFallbackSQL(e)
	}

	offsetExpr := e.Expr()
	if interval != nil {
		offsetExpr = interval.This()
	}

	if e.Is(exp.DateSub) {
		offsetExpr = exp.New(exp.Neg, "this", offsetExpr)
	}

	return g.funcSQL("ADD_"+unit+"S", e.This(), offsetExpr)
}

// _group_by_all
func exasolGroupByAll(expression *exp.Expression) *exp.Expression {
	if !expression.Is(exp.Select) {
		return expression
	}

	group := expression.GetExpr("group")
	if group == nil || !truthyValue(group.Get("all")) {
		return expression
	}

	// Select.is_star: any star among the projections
	isStar := false
	for _, proj := range expression.Expressions() {
		if proj.IsStar() {
			isStar = true
			break
		}
	}

	if isStar {
		for _, proj := range expression.Expressions() {
			if proj.Find(exp.AggFunc) != nil {
				panic(&UnsupportedError{
					Message: "GROUP BY ALL with star projection and aggregates is not supported by Exasol",
				})
			}
		}
		expression.Set("distinct", exp.New(exp.Distinct))
		expression.Set("group", nil)
		return expression
	}

	var groupPositions []any
	for i, proj := range expression.Expressions() {
		if proj.Find(exp.AggFunc) == nil {
			groupPositions = append(groupPositions, dlhNum(strconv.Itoa(i+1)))
		}
	}

	if len(groupPositions) == 0 {
		expression.Set("group", nil)
		return expression
	}

	group.Set("expressions", groupPositions)
	group.Set("all", nil)

	return expression
}

// select_sql
func exasolSelectSQL(g *Generator, e *exp.Expression) string {
	processed := exasolQualifyUnscopedStar(e)
	processed = exasolAddLocalPrefixForAliases(g, processed)
	processed = exasolGroupByAll(processed)
	return g.selectSQL(processed)
}

// datatype_sql
func exasolDatatypeSQL(g *Generator, e *exp.Expression) string {
	// Exasol supports a fixed default precision of 3 for TIMESTAMP WITH LOCAL
	// TIME ZONE and does not allow specifying a different custom precision
	if f3IsType(e, exp.DTypeTIMESTAMPLTZ) {
		return "TIMESTAMP WITH LOCAL TIME ZONE"
	}

	return g.datatypeSQL(e)
}

// converttimezone_sql
func exasolConvertTimezoneSQL(g *Generator, e *exp.Expression) string {
	return g.funcSQL("CONVERT_TZ", e.Get("timestamp"), e.Get("source_tz"), e.Get("target_tz"), e.Get("options"))
}

// if_sql
func exasolIfSQL(g *Generator, e *exp.Expression) string {
	this := g.sql(e, "this")
	trueSQL := g.sql(e, "true")
	falseSQL := g.sql(e, "false")
	return "IF " + this + " THEN " + trueSQL + " ELSE " + falseSQL + " ENDIF"
}

// use_sql
// https://docs.exasol.com/db/latest/sql/open_schema.htm
func exasolUseSQL(g *Generator, e *exp.Expression) string {
	kind := e.GetExpr("kind")
	if kind != nil && strings.ToUpper(g.sql(kind)) != "SCHEMA" {
		g.unsupported("'USE " + g.sql(kind) + "' is not supported in Exasol")
		return g.useSQL(e)
	}
	return "OPEN SCHEMA " + g.sql(e, "this")
}

// show_sql
// https://docs.exasol.com/db/latest/sql_references/metadata/metadata_system_tables.htm
func exasolShowSQL(g *Generator, e *exp.Expression) string {
	column := func(name string) *exp.Expression {
		return exp.NewColumn(exp.ToIdentifier(name, nil), nil, nil, nil)
	}

	if e.Name() == "TABLES" {
		dbName := e.Text("db")
		var schemaFilter *exp.Expression
		if dbName != "" {
			schemaFilter = dlhStr(strings.ToUpper(dbName))
		} else {
			schemaFilter = exp.New(exp.CurrentSchema)
		}
		sel := exp.New(exp.Select, "expressions", []any{column("TABLE_NAME")})
		sel.Set("from_", exp.New(exp.From, "this", exp.New(exp.Table,
			"this", exp.ToIdentifier("EXA_ALL_TABLES", nil),
			"db", exp.ToIdentifier("SYS", nil),
		)))
		sel.Set("where", exp.New(exp.Where, "this",
			exp.New(exp.EQ, "this", column("TABLE_SCHEMA"), "expression", schemaFilter)))
		return g.sql(sel)
	}

	if e.Name() == "DATABASES" {
		sel := exp.New(exp.Select, "expressions", []any{column("SCHEMA_NAME")})
		sel.Set("from_", exp.New(exp.From, "this", exp.New(exp.Table,
			"this", exp.ToIdentifier("EXA_SCHEMAS", nil),
			"db", exp.ToIdentifier("SYS", nil),
		)))
		return g.sql(sel)
	}

	return g.showSQL(e)
}

// jsonextract_sql
func exasolJSONExtractSQL(g *Generator, e *exp.Expression) string {
	args := []any{e.Get("this"), e.Get("expression")}
	for _, expr := range e.Expressions() {
		args = append(args, expr)
	}
	sql := g.funcSQL("JSON_EXTRACT", args...)

	emits := g.sql(e, "emits")
	if emits != "" {
		sql = sql + " EMITS " + emits
	}

	return sql
}

// regexplike_sql (@unsupported_args("flag"))
func exasolRegexpLikeSQL(g *Generator, e *exp.Expression) string {
	g.f3UnsupportedArgs(e, "flag")
	if !truthyValue(e.Get("full_match")) {
		pattern := e.Expr()
		if pattern.IsString() {
			e.Set("expression", dlhStr(".*"+pattern.Name()+".*"))
		} else {
			e.Set("expression", exp.New(exp.Paren, "this",
				exp.New(exp.Concat, "expressions", []any{dlhStr(".*"), pattern, dlhStr(".*")})))
		}
	}
	return g.binary(e, "REGEXP_LIKE")
}

func init() {
	RegisterDialect("exasol", map[exp.Kind]handler{
		// TRANSFORMS
		// https://docs.exasol.com/db/latest/sql_references/functions/alphabeticallistfunctions/every.htm
		exp.All: renameFunc("EVERY"),
		// https://docs.exasol.com/db/latest/sql_references/functions/alphabeticallistfunctions/bit_and.htm
		exp.BitwiseAnd:        renameFunc("BIT_AND"),
		exp.BitwiseOr:         renameFunc("BIT_OR"),
		exp.BitwiseNot:        renameFunc("BIT_NOT"),
		exp.BitwiseLeftShift:  renameFunc("BIT_LSHIFT"),
		exp.BitwiseRightShift: renameFunc("BIT_RSHIFT"),
		exp.BitwiseXor:        renameFunc("BIT_XOR"),
		exp.CurrentSchema: func(g *Generator, e *exp.Expression) string {
			return "CURRENT_SCHEMA"
		},
		exp.DateDiff:  exasolDateDiffSQL,
		exp.DateAdd:   exasolAddDateSQL,
		exp.TsOrDsAdd: exasolAddDateSQL,
		exp.DateSub:   exasolAddDateSQL,
		// https://docs.exasol.com/db/latest/sql_references/functions/alphabeticallistfunctions/div.htm#DIV
		exp.IntDiv:     renameFunc("DIV"),
		exp.TsOrDsDiff: exasolDateDiffSQL,
		exp.DateTrunc:  exasolDateTruncSQL,
		exp.DayOfWeek: func(g *Generator, e *exp.Expression) string {
			return "CAST(TO_CHAR(" + g.sql(e, "this") + ", 'D') AS INTEGER)"
		},
		exp.DatetimeTrunc: timestamptruncSQL("DATE_TRUNC", false),
		exp.GroupConcat: func(g *Generator, e *exp.Expression) string {
			return groupconcatSQL(g, e, "LISTAGG", ",", true, false)
		},
		// https://docs.exasol.com/db/latest/sql_references/functions/alphabeticallistfunctions/edit_distance.htm#EDIT_DISTANCE
		exp.Levenshtein: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "ins_cost", "del_cost", "sub_cost", "max_dist")
			return renameFunc("EDIT_DISTANCE")(g, e)
		},
		// https://docs.exasol.com/db/latest/sql_references/functions/alphabeticallistfunctions/mod.htm
		exp.Mod: renameFunc("MOD"),
		// https://docs.exasol.com/db/latest/sql_references/functions/alphabeticallistfunctions/from_posix_time.htm
		exp.UnixToTime: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("FROM_POSIX_TIME", e.This())
		},
		// https://docs.exasol.com/db/latest/sql_references/functions/alphabeticallistfunctions/rank.htm
		exp.Rank: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "expressions")
			return "RANK()"
		},
		exp.DenseRank: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "expressions")
			return "DENSE_RANK()"
		},
		// https://docs.exasol.com/db/latest/sql_references/functions/alphabeticallistfunctions/regexp_substr.htm
		exp.RegexpExtract: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "parameters", "group")
			return renameFunc("REGEXP_SUBSTR")(g, e)
		},
		// https://docs.exasol.com/db/latest/sql_references/functions/alphabeticallistfunctions/regexp_replace.htm
		exp.RegexpReplace: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "modifiers")
			return renameFunc("REGEXP_REPLACE")(g, e)
		},
		exp.VariancePop: renameFunc("VAR_POP"),
		exp.ApproxDistinct: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "accuracy")
			return renameFunc("APPROXIMATE_COUNT_DISTINCT")(g, e)
		},
		// https://docs.exasol.com/db/latest/sql_references/functions/alphabeticallistfunctions/to_char%20(datetime).htm
		exp.TimeToStr: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TO_CHAR", e.This(), postgresFormatTimeArg(g, e))
		},
		exp.ToChar: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TO_CHAR", e.This(), postgresFormatTimeArg(g, e))
		},
		// https://docs.exasol.com/db/latest/sql_references/functions/alphabeticallistfunctions/to_date.htm
		exp.TsOrDsToDate: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TO_DATE", e.This(), postgresFormatTimeArg(g, e))
		},
		exp.TimeStrToTime: func(g *Generator, e *exp.Expression) string {
			return timestrtotimeSQL(g, e, false)
		},
		exp.TimestampTrunc: exasolTimestampTruncSQL,
		exp.StrToTime: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TO_DATE", e.This(), postgresFormatTimeArg(g, e))
		},
		exp.CurrentUser: func(g *Generator, e *exp.Expression) string {
			return "CURRENT_USER"
		},
		exp.AtTimeZone: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("CONVERT_TZ", e.This(), "'UTC'", e.Get("zone"))
		},
		// https://docs.exasol.com/db/latest/sql_references/functions/alphabeticallistfunctions/instr.htm
		exp.StrPosition: func(g *Generator, e *exp.Expression) string {
			return strpositionSQL(g, e, "INSTR", true, true, false)
		},
		// https://docs.exasol.com/db/latest/sql_references/functions/alphabeticallistfunctions/hash_sha%5B1%5D.htm#HASH_SHA%5B1%5D
		exp.SHA:  renameFunc("HASH_SHA"),
		exp.SHA2: exasolSHA2SQL,
		exp.MD5:  renameFunc("HASH_MD5"),
		// https://docs.exasol.com/db/latest/sql_references/functions/alphabeticallistfunctions/hashtype_md5.htm
		exp.MD5Digest: renameFunc("HASHTYPE_MD5"),
		// https://docs.exasol.com/db/latest/sql/create_view.htm
		exp.CommentColumnConstraint: func(g *Generator, e *exp.Expression) string {
			return "COMMENT IS " + g.sql(e, "this")
		},
		exp.SubstringIndex: exasolSubstringIndexSQL,
		exp.WeekOfYear:     renameFunc("WEEK"),
		// https://docs.exasol.com/db/latest/sql_references/functions/alphabeticallistfunctions/to_date.htm
		exp.Date: renameFunc("TO_DATE"),
		// https://docs.exasol.com/db/latest/sql_references/functions/alphabeticallistfunctions/to_timestamp.htm
		exp.Timestamp: renameFunc("TO_TIMESTAMP"),
		exp.Quarter: func(g *Generator, e *exp.Expression) string {
			return "CEIL(MONTH(TO_DATE(" + g.sql(e, "this") + "))/3)"
		},
		exp.LastDay: noLastDaySQL,

		// Method overrides
		exp.Select:          exasolSelectSQL,
		exp.DataType:        exasolDatatypeSQL,
		exp.ConvertTimezone: exasolConvertTimezoneSQL,
		exp.If:              exasolIfSQL,
		exp.Use:             exasolUseSQL,
		exp.Show:            exasolShowSQL,
		exp.Collate: func(g *Generator, e *exp.Expression) string {
			return g.sql(e.This())
		},
		exp.JSONExtract: exasolJSONExtractSQL,
		exp.RegexpLike:  exasolRegexpLikeSQL,
	}, GenVirtual{})
}
