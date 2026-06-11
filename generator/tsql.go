// Port of sqlglot/generators/tsql.py (TSQLGenerator overrides). Only
// functions/lambdas/method overrides are ported; all class-level data lives
// in the generated settings tables.

package generator

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/dialect"
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/timefmt"
	"github.com/jonathan-fulton/sqlglot-go/transforms"
)

// DATE_PART_UNMAPPING
var tsqlDatePartUnmapping = map[string]string{
	"WEEKISO":         "ISO_WEEK",
	"DAYOFWEEK":       "WEEKDAY",
	"TIMEZONE_MINUTE": "TZOFFSET",
}

// BIT_TYPES (exact-type membership, mirroring Python's `type(...) in BIT_TYPES`)
var tsqlBitTypes = map[exp.Kind]bool{
	exp.EQ: true, exp.NEQ: true, exp.Is: true, exp.In: true, exp.Select: true, exp.Alias: true,
}

// OPTIONS_THAT_REQUIRE_EQUAL (parsers/tsql.py module data; duplicated here
// because the generator package does not import the parser package).
var tsqlOptionsThatRequireEqual = map[string]bool{
	"MAX_GRANT_PERCENT": true, "MIN_GRANT_PERCENT": true, "LABEL": true,
}

// tsqlSafeIdentifierRe mirrors exp.SAFE_IDENTIFIER_RE.
var tsqlSafeIdentifierRe = regexp.MustCompile(`^[_a-zA-Z][\w]*$`)

// _format_sql
func tsqlFormatSQL(g *Generator, e *exp.Expression) string {
	fmtArg := e.GetExpr("format")

	var fmtSQL string
	if !e.Is(exp.NumberToStr) {
		if fmtArg != nil && fmtArg.IsString() {
			mappedFmt := timefmt.FormatTime(fmtArg.Name(), dialect.FlagsFor("tsql").InverseTimeMapping)
			fmtSQL = g.sql(dlhStr(mappedFmt))
		} else {
			fmtSQL = g.formatTime(e)
			if fmtSQL == "" {
				fmtSQL = g.sql(fmtArg)
			}
		}
	} else {
		fmtSQL = g.sql(fmtArg)
	}

	return g.funcSQL("FORMAT", e.Get("this"), fmtSQL, e.Get("culture"))
}

// _string_agg_sql
func tsqlStringAggSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	distinct := e.Find(exp.Distinct)
	if distinct != nil {
		// exp.Distinct can appear below an exp.Order or an exp.GroupConcat expression
		g.unsupported("T-SQL STRING_AGG doesn't support DISTINCT.")
		distinct.Pop()
		if exprs := distinct.Expressions(); len(exprs) > 0 {
			this = exprs[0]
		}
	}

	order := ""
	if e.This() != nil && e.This().Is(exp.Order) {
		if e.This().This() != nil {
			this = e.This().This().Pop()
		}
		// Order has a leading space
		order = " WITHIN GROUP (" + g.sql(e.This())[1:] + ")"
	}

	separator := e.GetExpr("separator")
	if separator == nil {
		separator = dlhStr(",")
	}
	return "STRING_AGG(" + g.formatArgs(this, separator) + ")" + order
}

// tsqlSelects mirrors the Query.selects property: Select.selects is the
// projection list, Subquery.selects delegates to this, SetOperation.selects
// delegates to this.unnest().selects.
func tsqlSelects(query *exp.Expression) []*exp.Expression {
	for query != nil && (query.Is(exp.Subquery) || query.Is(exp.SetOperation)) {
		query = query.This().Unnest()
	}
	if query != nil && query.Is(exp.Select) {
		return query.Expressions()
	}
	return nil
}

// tsqlQualifyOutputs mirrors optimizer.qualify_columns.qualify_outputs for
// the derived-table case (the outer alias has no columns, so outer_columns
// is empty). Like Python, the rewritten projection list is only written back
// when the query itself is a Select.
func tsqlQualifyOutputs(query *exp.Expression) {
	selections := tsqlSelects(query)

	newSelections := make([]any, 0, len(selections))
	for i, selection := range selections {
		if selection.Is(exp.Subquery) {
			if f2OutputName(selection) == "" {
				selection.Set("alias", exp.New(exp.TableAlias,
					"this", exp.ToIdentifier("_col_"+strconv.Itoa(i), nil)))
			}
		} else if !selection.Is(exp.Alias, exp.Aliases) && !selection.IsStar() {
			name := f2OutputName(selection)
			if name == "" {
				name = "_col_" + strconv.Itoa(i)
			}
			selection = f3Alias(selection, name)
		}
		newSelections = append(newSelections, selection)
	}

	if len(newSelections) > 0 && query.Is(exp.Select) {
		query.Set("expressions", newSelections)
	}
}

// qualify_derived_table_outputs: ensures all (unnamed) output columns are
// aliased for CTEs and Subqueries.
func tsqlQualifyDerivedTableOutputs(expression *exp.Expression) *exp.Expression {
	alias := expression.GetExpr("alias")

	if expression.Is(exp.CTE, exp.Subquery) &&
		alias != nil && alias.Is(exp.TableAlias) && len(alias.GetList("columns")) == 0 {
		// We keep track of the unaliased column projection indexes instead of the expressions
		// themselves, because the latter are going to be replaced by new nodes when the aliases
		// are added and hence we won't be able to reach these newly added Alias parents
		query := expression.This()
		if query == nil {
			return expression
		}
		var unaliasedColumnIndexes []int
		for i, c := range tsqlSelects(query) {
			if c.Is(exp.Column) && c.Alias() == "" {
				unaliasedColumnIndexes = append(unaliasedColumnIndexes, i)
			}
		}

		tsqlQualifyOutputs(query)

		// Preserve the quoting information of columns for newly added Alias nodes
		querySelects := tsqlSelects(query)
		for _, selectIndex := range unaliasedColumnIndexes {
			aliasNode := querySelects[selectIndex]
			column := aliasNode.This()
			if column != nil && column.This() != nil && column.This().Is(exp.Identifier) {
				if aliasIdent := aliasNode.GetExpr("alias"); aliasIdent != nil {
					aliasIdent.Set("quoted", column.This().Get("quoted"))
				}
			}
		}
	}

	return expression
}

// _json_extract_sql
func tsqlJSONExtractSQL(g *Generator, e *exp.Expression) string {
	jsonQuery := g.funcSQL("JSON_QUERY", e.Get("this"), e.Get("expression"))
	jsonValue := g.funcSQL("JSON_VALUE", e.Get("this"), e.Get("expression"))
	return g.funcSQL("ISNULL", jsonQuery, jsonValue)
}

// _timestrtotime_sql
func tsqlTimestrtotimeSQL(g *Generator, e *exp.Expression) string {
	sql := timestrtotimeSQL(g, e, false)
	if truthyValue(e.Get("zone")) {
		// If there is a timezone, produce an expression like:
		// CAST('2020-01-01 12:13:14-08:00' AS DATETIMEOFFSET) AT TIME ZONE 'UTC'
		// If you dont have AT TIME ZONE 'UTC', wrapping that expression in another cast back to DATETIME2 just drops the timezone information
		return g.sql(exp.New(exp.AtTimeZone, "this", sql, "zone", dlhStr("UTC")))
	}
	return sql
}

// select_sql
func tsqlSelectSQL(g *Generator, e *exp.Expression) string {
	limit := e.GetExpr("limit")
	offset := e.GetExpr("offset")

	if limit != nil && limit.Is(exp.Fetch) && offset == nil {
		// Dialects like Oracle can FETCH directly from a row set but
		// T-SQL requires an ORDER BY + OFFSET clause in order to FETCH
		offset = exp.New(exp.Offset, "expression", dlhNum("0"))
		e.Set("offset", offset)
	}

	if offset != nil {
		if !truthyValue(e.Get("order")) {
			// ORDER BY is required in order to use OFFSET in a query, so we use
			// a noop order by, since we don't really care about the order.
			// See: https://www.microsoftpressstore.com/articles/article.aspx?p=2314819
			subquery := exp.New(exp.Subquery,
				"this", exp.New(exp.Select, "expressions", []any{exp.NewNull()}))
			e.Set("order", exp.New(exp.Order, "expressions", []any{subquery}))
		}

		if limit != nil && limit.Is(exp.Limit) {
			// TOP and OFFSET can't be combined, we need use FETCH instead of TOP
			// we replace here because otherwise TOP would be generated in select_sql
			limit.Replace(exp.New(exp.Fetch, "direction", "FIRST", "count", limit.Expr()))
		}
	}

	return g.selectSQL(e)
}

// convert_sql
func tsqlConvertSQL(g *Generator, e *exp.Expression) string {
	name := "CONVERT"
	if truthyValue(e.Get("safe")) {
		name = "TRY_CONVERT"
	}
	return g.funcSQL(name, e.Get("this"), e.Get("expression"), e.Get("style"))
}

// queryoption_sql
func tsqlQueryOptionSQL(g *Generator, e *exp.Expression) string {
	option := g.sql(e, "this")
	value := g.sql(e, "expression")
	if value != "" {
		optionalEqualSign := ""
		if tsqlOptionsThatRequireEqual[option] {
			optionalEqualSign = "= "
		}
		return option + " " + optionalEqualSign + value
	}
	return option
}

// lateral_op
func tsqlLateralOp(g *Generator, e *exp.Expression) string {
	crossApply, isBool := e.Get("cross_apply").(bool)
	if isBool && crossApply {
		return "CROSS APPLY"
	}
	if isBool && !crossApply {
		return "OUTER APPLY"
	}

	// TODO: perhaps we can check if the parent is a Join and transpile it appropriately
	g.unsupported("LATERAL clause is not supported.")
	return "LATERAL"
}

// splitpart_sql
func tsqlSplitPartSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	splitCount := len(strings.Split(this.Name(), "."))
	delimiter := e.GetExpr("delimiter")
	partIndex := e.GetExpr("part_index")

	allLiterals := this != nil && this.IsExactly(exp.Literal) &&
		delimiter != nil && delimiter.IsExactly(exp.Literal) &&
		partIndex != nil && partIndex.IsExactly(exp.Literal)
	if !allLiterals || (delimiter != nil && delimiter.Name() != ".") || partIndex == nil || splitCount > 4 {
		g.unsupported("SPLIT_PART can be transpiled to PARSENAME only for '.' delimiter and literal values")
		return ""
	}

	idx, _ := strconv.Atoi(partIndex.Name())
	return g.funcSQL("PARSENAME", this, dlhNum(strconv.Itoa(splitCount+1-idx)))
}

// extract_sql
func tsqlExtractSQL(g *Generator, e *exp.Expression) string {
	part := e.This()
	var name any = tsqlDatePartUnmapping[strings.ToUpper(part.Name())]
	if name == "" {
		name = part
	}

	return g.funcSQL("DATEPART", name, e.Get("expression"))
}

// timefromparts_sql
func tsqlTimeFromPartsSQL(g *Generator, e *exp.Expression) string {
	if nano := e.GetExpr("nano"); nano != nil {
		nano.Pop()
		g.unsupported("Specifying nanoseconds is not supported in TIMEFROMPARTS.")
	}

	if e.GetExpr("fractions") == nil {
		e.Set("fractions", dlhNum("0"))
	}
	if e.GetExpr("precision") == nil {
		e.Set("precision", dlhNum("0"))
	}

	return renameFunc("TIMEFROMPARTS")(g, e)
}

// timestampfromparts_sql
func tsqlTimestampFromPartsSQL(g *Generator, e *exp.Expression) string {
	if zone := e.GetExpr("zone"); zone != nil {
		zone.Pop()
		g.unsupported("Time zone is not supported in DATETIMEFROMPARTS.")
	}

	if nano := e.GetExpr("nano"); nano != nil {
		nano.Pop()
		g.unsupported("Specifying nanoseconds is not supported in DATETIMEFROMPARTS.")
	}

	if e.GetExpr("milli") == nil {
		e.Set("milli", dlhNum("0"))
	}

	return renameFunc("DATETIMEFROMPARTS")(g, e)
}

// setitem_sql
func tsqlSetItemSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	if this != nil && this.Is(exp.EQ) && !this.This().Is(exp.Parameter) {
		// T-SQL does not use '=' in SET command, except when the LHS is a variable.
		return g.sql(this.This()) + " " + g.sql(this.Expr())
	}

	return g.setitemSQL(e)
}

// boolean_sql
func tsqlBooleanSQL(g *Generator, e *exp.Expression) string {
	ancestor := e.FindAncestor(exp.Values, exp.Select)
	if (e.Parent() != nil && tsqlBitTypes[e.Parent().Kind()]) ||
		(ancestor != nil && ancestor.Is(exp.Values)) {
		if truthyValue(e.Get("this")) {
			return "1"
		}
		return "0"
	}

	if truthyValue(e.Get("this")) {
		return "(1 = 1)"
	}
	return "(1 = 0)"
}

// is_sql
func tsqlIsSQL(g *Generator, e *exp.Expression) string {
	if e.Expr() != nil && e.Expr().Is(exp.Boolean) {
		return g.binary(e, "=")
	}
	return g.binary(e, "IS")
}

// createable_sql
func tsqlCreateableSQL(g *Generator, e *exp.Expression, locations map[string][]*exp.Expression) string {
	sql := g.sql(e, "this")
	properties := e.GetExpr("properties")

	start := g.identifierStart
	hasTemporary := false
	if properties != nil {
		for _, prop := range properties.Expressions() {
			if prop.Is(exp.TemporaryProperty) {
				hasTemporary = true
				break
			}
		}
	}
	if !strings.HasPrefix(sql, "#") && !strings.HasPrefix(sql, start+"#") && hasTemporary {
		if strings.HasPrefix(sql, start) {
			sql = start + "#" + sql[len(start):]
		} else {
			sql = "#" + sql
		}
	}

	return sql
}

// tsqlTableName mirrors exp.table_name(table).
func tsqlTableName(table *exp.Expression) string {
	var parts []string
	for _, key := range []string{"catalog", "db", "this"} {
		part := table.GetExpr(key)
		if part == nil {
			continue
		}
		if tsqlSafeIdentifierRe.MatchString(part.Name()) {
			parts = append(parts, part.Name())
		} else {
			quoted := part.Copy()
			quoted.Set("quoted", true)
			parts = append(parts, dlhPyStr(quoted))
		}
	}
	return strings.Join(parts, ".")
}

// create_sql
func tsqlCreateSQL(g *Generator, e *exp.Expression) string {
	kind := strings.ToUpper(e.Text("kind"))
	exists := e.Get("exists")
	e.Set("exists", nil)

	var ctasExpression *exp.Expression
	likeProperty := e.Find(exp.LikeProperty)
	if likeProperty != nil {
		ctasExpression = likeProperty.This()
	} else {
		ctasExpression = e.Expr()
	}

	if kind == "VIEW" {
		e.This().Set("catalog", nil)
		with := e.GetExpr("with_")
		if ctasExpression != nil && with != nil {
			// We've already preprocessed the Create expression to bubble up any nested CTEs,
			// but CREATE VIEW actually requires the WITH clause to come after it so we need
			// to amend the AST by moving the CTEs to the CREATE VIEW statement's query.
			ctasExpression.Set("with_", with.Pop())
		}
	} else if kind == "FUNCTION" && ctasExpression != nil && ctasExpression.Is(exp.Return) {
		body := ctasExpression.This().Unnest()
		with := e.GetExpr("with_")
		if body != nil && body.Is(exp.Query) && with != nil {
			// Similar to the VIEW branch, the table-valued functions require the WITH clause
			// to stay inside the RETURN body, so we move back any CTEs that were bubbled up.
			body.Set("with_", with.Pop())
		}
	}

	table := e.Find(exp.Table)

	// Convert CTAS statement to SELECT .. INTO ..
	var sql string
	if kind == "TABLE" && ctasExpression != nil {
		if ctasExpression.Is(exp.Select, exp.SetOperation) {
			ctasExpression = exp.New(exp.Subquery, "this", ctasExpression)
		}

		properties := e.GetExpr("properties")
		isTemp := false
		if properties != nil {
			for _, p := range properties.Expressions() {
				if p.Is(exp.TemporaryProperty) {
					isTemp = true
					break
				}
			}
		}

		// exp.select("*").from_(exp.alias_(ctas_expression, "temp", table=True))
		aliased := ctasExpression
		aliased.Set("alias", exp.New(exp.TableAlias, "this", exp.ToIdentifier("temp", nil)))
		selectInto := exp.New(exp.Select, "expressions", []any{exp.New(exp.Star)})
		selectInto.Set("from_", exp.New(exp.From, "this", aliased))
		selectInto.Set("into", exp.New(exp.Into, "this", table, "temporary", isTemp))

		if likeProperty != nil {
			selectInto.Set("limit", exp.New(exp.Limit, "expression", dlhNum("0")))
		}

		sql = g.sql(selectInto)
	} else {
		sql = g.createSQL(e)
	}

	if truthyValue(exists) {
		identifierName := ""
		if table != nil {
			identifierName = tsqlTableName(table)
		}
		identifier := g.sql(dlhStr(identifierName))
		sqlWithCtes := g.prependCTEs(e, sql)
		sqlLiteral := g.sql(dlhStr(sqlWithCtes))
		switch kind {
		case "SCHEMA":
			return "IF NOT EXISTS (SELECT * FROM INFORMATION_SCHEMA.SCHEMATA WHERE SCHEMA_NAME = " + identifier + ") EXEC(" + sqlLiteral + ")"
		case "TABLE":
			conditions := []*exp.Expression{
				exp.New(exp.EQ, "this", exp.NewColumn("TABLE_NAME", nil, nil, nil), "expression", dlhStr(table.Name())),
			}
			if db := table.Text("db"); db != "" {
				conditions = append(conditions, exp.New(exp.EQ,
					"this", exp.NewColumn("TABLE_SCHEMA", nil, nil, nil), "expression", dlhStr(db)))
			}
			if catalog := table.Text("catalog"); catalog != "" {
				conditions = append(conditions, exp.New(exp.EQ,
					"this", exp.NewColumn("TABLE_CATALOG", nil, nil, nil), "expression", dlhStr(catalog)))
			}
			where := conditions[0]
			for _, cond := range conditions[1:] {
				where = exp.New(exp.And, "this", where, "expression", cond)
			}
			return "IF NOT EXISTS (SELECT * FROM INFORMATION_SCHEMA.TABLES WHERE " + dlhPyStr(where) + ") EXEC(" + sqlLiteral + ")"
		case "INDEX":
			index := g.sql(dlhStr(e.This().Text("this")))
			return "IF NOT EXISTS (SELECT * FROM sys.indexes WHERE object_id = object_id(" + identifier + ") AND name = " + index + ") EXEC(" + sqlLiteral + ")"
		}
	} else if truthyValue(e.Get("replace")) {
		sql = strings.Replace(sql, "CREATE OR REPLACE ", "CREATE OR ALTER ", 1)
	}

	return g.prependCTEs(e, sql)
}

// into_sql (@unsupported_args("unlogged", "expressions"))
func tsqlIntoSQL(g *Generator, e *exp.Expression) string {
	g.f3UnsupportedArgs(e, "unlogged", "expressions")
	if truthyValue(e.Get("temporary")) {
		// If the Into expression has a temporary property, push this down to the Identifier
		table := e.Find(exp.Table)
		if table != nil && table.This() != nil && table.This().Is(exp.Identifier) {
			table.This().Set("temporary", true)
		}
	}

	return g.seg("INTO", " ") + " " + g.sql(e, "this")
}

// count_sql
func tsqlCountSQL(g *Generator, e *exp.Expression) string {
	funcName := "COUNT"
	if truthyValue(e.Get("big_int")) {
		funcName = "COUNT_BIG"
	}
	return renameFunc(funcName)(g, e)
}

// datediff_sql
func tsqlDateDiffSQL(g *Generator, e *exp.Expression) string {
	funcName := "DATEDIFF"
	if truthyValue(e.Get("big_int")) {
		funcName = "DATEDIFF_BIG"
	}
	return dateDeltaSQL(funcName, false)(g, e)
}

// offset_sql
func tsqlOffsetSQL(g *Generator, e *exp.Expression) string {
	return g.offsetSQL(e) + " ROWS"
}

// version_sql
func tsqlVersionSQL(g *Generator, e *exp.Expression) string {
	name := e.Name()
	if name == "TIMESTAMP" {
		name = "SYSTEM_TIME"
	}
	this := "FOR " + name
	expr := e.GetExpr("expression")
	kind := e.Text("kind")
	var exprSQL string
	if kind == "FROM" || kind == "BETWEEN" {
		args := expr.Expressions()
		sep := "AND"
		if kind == "FROM" {
			sep = "TO"
		}
		var first, second *exp.Expression
		if len(args) > 0 {
			first = args[0]
		}
		if len(args) > 1 {
			second = args[1]
		}
		exprSQL = g.sql(first) + " " + sep + " " + g.sql(second)
	} else {
		exprSQL = g.sql(expr)
	}

	if exprSQL != "" {
		exprSQL = " " + exprSQL
	}
	return this + " " + kind + exprSQL
}

// returnsproperty_sql
func tsqlReturnsPropertySQL(g *Generator, e *exp.Expression) string {
	table := g.sql(e, "table")
	if table != "" {
		table = table + " "
	}
	return "RETURNS " + table + g.sql(e, "this")
}

// returning_sql
func tsqlReturningSQL(g *Generator, e *exp.Expression) string {
	into := g.sql(e, "into")
	if into != "" {
		into = g.seg("INTO "+into, " ")
	}
	return g.seg("OUTPUT", " ") + " " + g.expressions(e, exprsOpts{Flat: true}) + into
}

// transaction_sql
func tsqlTransactionSQL(g *Generator, e *exp.Expression) string {
	this := g.sql(e, "this")
	if this != "" {
		this = " " + this
	}
	mark := g.sql(e, "mark")
	if mark != "" {
		mark = " WITH MARK " + mark
	}
	return "BEGIN TRANSACTION" + this + mark
}

// commit_sql
func tsqlCommitSQL(g *Generator, e *exp.Expression) string {
	this := g.sql(e, "this")
	if this != "" {
		this = " " + this
	}
	durability := ""
	if v, ok := e.Get("durability").(bool); ok {
		if v {
			durability = " WITH (DELAYED_DURABILITY = ON)"
		} else {
			durability = " WITH (DELAYED_DURABILITY = OFF)"
		}
	}
	return "COMMIT TRANSACTION" + this + durability
}

// rollback_sql
func tsqlRollbackSQL(g *Generator, e *exp.Expression) string {
	this := g.sql(e, "this")
	if this != "" {
		this = " " + this
	}
	return "ROLLBACK TRANSACTION" + this
}

// identifier_sql
func tsqlIdentifierSQL(g *Generator, e *exp.Expression) string {
	identifier := g.identifierSQL(e)

	var prefix string
	if truthyValue(e.Get("global_")) {
		prefix = "##"
	} else if truthyValue(e.Get("temporary")) {
		prefix = "#"
	} else {
		return identifier
	}

	start := g.identifierStart
	if truthyValue(e.Get("quoted")) && strings.HasPrefix(identifier, start) {
		return start + prefix + identifier[len(start):]
	}

	return prefix + identifier
}

// constraint_sql
func tsqlConstraintSQL(g *Generator, e *exp.Expression) string {
	this := g.sql(e, "this")
	expressions := g.expressions(e, exprsOpts{Flat: true, Sep: " "})
	return "CONSTRAINT " + this + " " + expressions
}

// _uncast_text
func tsqlUncastText(g *Generator, e *exp.Expression, name string) string {
	this := e.This()
	var thisSQL string
	if this != nil && this.Is(exp.Cast) && f3IsType(this, exp.DTypeTEXT) {
		thisSQL = g.sql(this, "this")
	} else {
		thisSQL = g.sql(this)
	}
	expressionSQL := g.sql(e, "expression")
	var exprArg any
	if expressionSQL != "" {
		exprArg = expressionSQL
	}
	return g.funcSQL(name, thisSQL, exprArg)
}

// length_sql
func tsqlLengthSQL(g *Generator, e *exp.Expression) string {
	return tsqlUncastText(g, e, "LEN")
}

// right_sql
func tsqlRightSQL(g *Generator, e *exp.Expression) string {
	return tsqlUncastText(g, e, "RIGHT")
}

// left_sql
func tsqlLeftSQL(g *Generator, e *exp.Expression) string {
	return tsqlUncastText(g, e, "LEFT")
}

// partition_sql
func tsqlPartitionSQL(g *Generator, e *exp.Expression) string {
	return "WITH (PARTITIONS(" + g.expressions(e, exprsOpts{Flat: true}) + "))"
}

// alter_sql
func tsqlAlterSQL(g *Generator, e *exp.Expression) string {
	actions := e.GetList("actions")
	if len(actions) > 0 {
		if action, ok := actions[0].(*exp.Expression); ok && action.Is(exp.AlterRename) {
			return "EXEC sp_rename '" + g.sql(e.This()) + "', '" + action.This().Name() + "'"
		}
	}
	return g.alterSQL(e)
}

// drop_sql
func tsqlDropSQL(g *Generator, e *exp.Expression) string {
	if e.Text("kind") == "VIEW" {
		e.This().Set("catalog", nil)
	}
	return g.dropSQL(e)
}

// options_modifier
func tsqlOptionsModifier(g *Generator, e *exp.Expression) string {
	options := g.expressions(e, exprsOpts{Key: "options"})
	if options != "" {
		return " OPTION" + g.wrap(options)
	}
	return ""
}

// dpipe_sql
func tsqlDPipeSQL(g *Generator, e *exp.Expression) string {
	flat := e.Flatten(false)
	this := flat[0]
	for _, x := range flat[1:] {
		this = exp.New(exp.Add, "this", this, "expression", x)
	}
	return g.sql(this)
}

// isascii_sql
func tsqlIsAsciiSQL(g *Generator, e *exp.Expression) string {
	return "(PATINDEX(CONVERT(VARCHAR(MAX), 0x255b5e002d7f5d25) COLLATE Latin1_General_BIN, " + g.sql(e.This()) + ") = 0)"
}

// columndef_sql
func tsqlColumnDefSQL(g *Generator, e *exp.Expression) string {
	this := g.columndefSQLSep(e, " ")
	deflt := g.sql(e, "default")
	if deflt != "" {
		deflt = " = " + deflt
	}
	output := g.sql(e, "output")
	if output != "" {
		output = " " + output
	}
	return this + deflt + output
}

// coalesce_sql
func tsqlCoalesceSQL(g *Generator, e *exp.Expression) string {
	funcName := "COALESCE"
	if truthyValue(e.Get("is_null")) {
		funcName = "ISNULL"
	}
	return renameFunc(funcName)(g, e)
}

// storedprocedure_sql
func tsqlStoredProcedureSQL(g *Generator, e *exp.Expression) string {
	this := g.sql(e, "this")
	expressions := g.expressions(e, exprsOpts{})
	if truthyValue(e.Get("wrapped")) {
		expressions = g.wrap(expressions)
	} else {
		expressions = " " + expressions
	}
	if strings.TrimSpace(expressions) != "" {
		return this + expressions
	}
	return this
}

// ifblock_sql
func tsqlIfBlockSQL(g *Generator, e *exp.Expression) string {
	this := g.sql(e, "this")
	trueSQL := g.sql(e, "true")
	if trueSQL != "" {
		trueSQL = " " + trueSQL
	} else {
		trueSQL = " "
	}
	falseSQL := g.sql(e, "false")
	if falseSQL != "" {
		falseSQL = "; ELSE BEGIN " + falseSQL
	}
	return "IF " + this + " BEGIN" + trueSQL + falseSQL
}

// whileblock_sql
func tsqlWhileBlockSQL(g *Generator, e *exp.Expression) string {
	this := g.sql(e, "this")
	body := g.sql(e, "body")
	if body != "" {
		body = " " + body
	} else {
		body = " "
	}
	return "WHILE " + this + " BEGIN" + body
}

// execute_sql
func tsqlExecuteSQL(g *Generator, e *exp.Expression) string {
	this := g.sql(e, "this")
	expressions := g.expressions(e, exprsOpts{})
	if expressions != "" {
		expressions = " " + expressions
	}
	return "EXECUTE " + this + expressions
}

func init() {
	RegisterDialect("tsql", map[exp.Kind]handler{
		// TRANSFORMS
		exp.AnyValue:      anyValueToMaxSQL,
		exp.Atan2:         renameFunc("ATN2"),
		exp.ArrayToString: renameFunc("STRING_AGG"),
		exp.AutoIncrementColumnConstraint: func(g *Generator, e *exp.Expression) string {
			return "IDENTITY"
		},
		exp.Ceil:    renameFunc("CEILING"),
		exp.Chr:     renameFunc("CHAR"),
		exp.DateAdd: dateDeltaSQL("DATEADD", false),
		exp.CTE:     preprocessThen((*Generator).cteSQL, tsqlQualifyDerivedTableOutputs),
		exp.CurrentDate: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("GETDATE")
		},
		exp.CurrentTimestamp:    renameFunc("GETDATE"),
		exp.CurrentTimestampLTZ: renameFunc("SYSDATETIMEOFFSET"),
		exp.DateStrToDate:       datestrtodateSQL,
		exp.GeneratedAsIdentityColumnConstraint: func(g *Generator, e *exp.Expression) string {
			return generatedAsIdentityColumnConstraintSQL(g, e)
		},
		exp.GroupConcat:       tsqlStringAggSQL,
		exp.If:                renameFunc("IIF"),
		exp.JSONExtract:       tsqlJSONExtractSQL,
		exp.JSONExtractScalar: tsqlJSONExtractSQL,
		exp.LastDay: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("EOMONTH", e.Get("this"))
		},
		exp.Ln:  renameFunc("LOG"),
		exp.Max: maxOrGreatest,
		exp.MD5: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("HASHBYTES", dlhStr("MD5"), e.Get("this"))
		},
		exp.Min:           minOrLeast,
		exp.NumberToStr:   tsqlFormatSQL,
		exp.Repeat:        renameFunc("REPLICATE"),
		exp.CurrentSchema: renameFunc("SCHEMA_NAME"),
		exp.Select: preprocessThen(tsqlSelectSQL,
			transforms.EliminateDistinctOn,
			transforms.EliminateSemiAndAntiJoins,
			transforms.EliminateQualify,
			transforms.UnnestGenerateDateArrayUsingRecursiveCte,
		),
		exp.Stddev: renameFunc("STDEV"),
		exp.StrPosition: func(g *Generator, e *exp.Expression) string {
			return strpositionSQL(g, e, "CHARINDEX", true, false, false)
		},
		exp.Subquery: preprocessThen(func(g *Generator, e *exp.Expression) string {
			return g.subquerySQL(e, " AS ")
		}, tsqlQualifyDerivedTableOutputs),
		exp.SHA: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("HASHBYTES", dlhStr("SHA1"), e.Get("this"))
		},
		exp.SHA1Digest: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("HASHBYTES", dlhStr("SHA1"), e.Get("this"))
		},
		exp.SHA2: func(g *Generator, e *exp.Expression) string {
			length := "256"
			if l := e.GetExpr("length"); l != nil {
				length = l.Name()
			}
			return g.funcSQL("HASHBYTES", dlhStr("SHA2_"+length), e.Get("this"))
		},
		exp.TemporaryProperty: func(g *Generator, e *exp.Expression) string {
			return ""
		},
		exp.TimeStrToTime: tsqlTimestrtotimeSQL,
		exp.TimeToStr:     tsqlFormatSQL,
		exp.TimestampAdd:  dateDeltaSQL("DATEADD", false),
		exp.Trim: func(g *Generator, e *exp.Expression) string {
			return trimSQLDlh(g, e, "")
		},
		exp.TsOrDsAdd:  dateDeltaSQL("DATEADD", true),
		exp.TsOrDsDiff: dateDeltaSQL("DATEDIFF", false),
		exp.TimestampTrunc: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("DATETRUNC", e.Get("unit"), e.Get("this"))
		},
		exp.Trunc: func(g *Generator, e *exp.Expression) string {
			var decimals any = e.GetExpr("decimals")
			if !truthyValue(decimals) {
				decimals = dlhNum("0")
			}
			return g.funcSQL("ROUND", e.Get("this"), decimals, dlhNum("1"))
		},
		exp.Uuid: func(g *Generator, e *exp.Expression) string {
			return "NEWID()"
		},
		exp.DateFromParts: renameFunc("DATEFROMPARTS"),

		// Method overrides
		exp.Convert:            tsqlConvertSQL,
		exp.QueryOption:        tsqlQueryOptionSQL,
		exp.SplitPart:          tsqlSplitPartSQL,
		exp.Extract:            tsqlExtractSQL,
		exp.TimeFromParts:      tsqlTimeFromPartsSQL,
		exp.TimestampFromParts: tsqlTimestampFromPartsSQL,
		exp.SetItem:            tsqlSetItemSQL,
		exp.Boolean:            tsqlBooleanSQL,
		exp.Is:                 tsqlIsSQL,
		exp.Create:             tsqlCreateSQL,
		exp.Into:               tsqlIntoSQL,
		exp.Count:              tsqlCountSQL,
		exp.DateDiff:           tsqlDateDiffSQL,
		exp.Offset:             tsqlOffsetSQL,
		exp.Version:            tsqlVersionSQL,
		exp.ReturnsProperty:    tsqlReturnsPropertySQL,
		exp.Returning:          tsqlReturningSQL,
		exp.Transaction:        tsqlTransactionSQL,
		exp.Commit:             tsqlCommitSQL,
		exp.Rollback:           tsqlRollbackSQL,
		exp.Identifier:         tsqlIdentifierSQL,
		exp.Constraint:         tsqlConstraintSQL,
		exp.Length:             tsqlLengthSQL,
		exp.Right:              tsqlRightSQL,
		exp.Left:               tsqlLeftSQL,
		exp.Partition:          tsqlPartitionSQL,
		exp.Alter:              tsqlAlterSQL,
		exp.Drop:               tsqlDropSQL,
		exp.DPipe:              tsqlDPipeSQL,
		exp.IsAscii:            tsqlIsAsciiSQL,
		exp.ColumnDef:          tsqlColumnDefSQL,
		exp.Coalesce:           tsqlCoalesceSQL,
		exp.StoredProcedure:    tsqlStoredProcedureSQL,
		exp.IfBlock:            tsqlIfBlockSQL,
		exp.WhileBlock:         tsqlWhileBlockSQL,
		exp.Execute:            tsqlExecuteSQL,
		exp.ExecuteSql:         tsqlExecuteSQL,
	}, GenVirtual{
		ScopeResolution: func(g *Generator, rhs, scopeName string) string {
			return scopeName + "::" + rhs
		},
		LateralOp:       tsqlLateralOp,
		CreateableSQL:   tsqlCreateableSQL,
		OptionsModifier: tsqlOptionsModifier,
	})
}
