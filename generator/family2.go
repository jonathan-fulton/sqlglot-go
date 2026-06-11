package generator

// family2.go ports generator.py methods whose `def` lines fall in
// [2600, 3999]: UPDATE/VALUES, query clauses (FROM/GROUP/HAVING/JOIN/...),
// SELECT and its query-modifier machinery, literals and string escaping,
// operators/connectors, windows, JSON object/array/table functions, and
// assorted scalar expressions (CASE, IN, INTERVAL, TRIM, ...).
//
// Helpers whose Python `def` lies outside the range are ported here as
// local copies with an `f2` prefix (see each comment for the source line).

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/jonathanfulton/sqlglot-go/exp"
)

func init() {
	registerHandlers(map[exp.Kind]handler{
		exp.Update:                (*Generator).updateSQL,
		exp.Values:                func(g *Generator, e *exp.Expression) string { return g.valuesSQL(e, true) },
		exp.Var:                   (*Generator).varSQL,
		exp.Into:                  (*Generator).intoSQL,
		exp.From:                  (*Generator).fromSQL,
		exp.GroupingSets:          (*Generator).groupingsetsSQL,
		exp.Rollup:                (*Generator).rollupSQL,
		exp.RollupIndex:           (*Generator).rollupindexSQL,
		exp.RollupProperty:        (*Generator).rollupproperySQL,
		exp.Cube:                  (*Generator).cubeSQL,
		exp.Group:                 (*Generator).groupSQL,
		exp.Having:                (*Generator).havingSQL,
		exp.Connect:               (*Generator).connectSQL,
		exp.Prior:                 (*Generator).priorSQL,
		exp.Join:                  (*Generator).joinSQL,
		exp.Lambda:                func(g *Generator, e *exp.Expression) string { return g.lambdaSQL(e, "->", true) },
		exp.Lateral:               (*Generator).lateralSQL,
		exp.Limit:                 func(g *Generator, e *exp.Expression) string { return g.limitSQL(e, false) },
		exp.Offset:                (*Generator).offsetSQL,
		exp.SetItem:               (*Generator).setitemSQL,
		exp.Set:                   (*Generator).setSQL,
		exp.QueryBand:             (*Generator).querybandSQL,
		exp.Pragma:                (*Generator).pragmaSQL,
		exp.Lock:                  (*Generator).lockSQL,
		exp.Literal:               (*Generator).literalSQL,
		exp.LoadData:              (*Generator).loaddataSQL,
		exp.Null:                  (*Generator).nullSQL,
		exp.Boolean:               (*Generator).booleanSQL,
		exp.Booland:               (*Generator).boolandSQL,
		exp.Boolor:                (*Generator).boolorSQL,
		exp.Order:                 func(g *Generator, e *exp.Expression) string { return g.orderSQL(e, false) },
		exp.WithFill:              (*Generator).withfillSQL,
		exp.Cluster:               (*Generator).clusterSQL,
		exp.ClusterProperty:       (*Generator).clusterpropertySQL,
		exp.Distribute:            (*Generator).distributeSQL,
		exp.Sort:                  (*Generator).sortSQL,
		exp.Ordered:               (*Generator).orderedSQL,
		exp.MatchRecognizeMeasure: (*Generator).matchrecognizemeasureSQL,
		exp.MatchRecognize:        (*Generator).matchrecognizeSQL,
		exp.ForClause:             (*Generator).forclauseSQL,
		exp.QueryOption:           (*Generator).queryoptionSQL,
		exp.Select:                (*Generator).selectSQL,
		exp.Schema:                (*Generator).schemaSQL,
		exp.Star:                  (*Generator).starSQL,
		exp.Parameter:             (*Generator).parameterSQL,
		exp.SessionParameter:      (*Generator).sessionparameterSQL,
		exp.Placeholder:           (*Generator).placeholderSQL,
		exp.Subquery:              func(g *Generator, e *exp.Expression) string { return g.subquerySQL(e, " AS ") },
		exp.Qualify:               (*Generator).qualifySQL,
		exp.Unnest:                (*Generator).unnestSQL,
		exp.PreWhere:              (*Generator).prewhereSQL,
		exp.Where:                 (*Generator).whereSQL,
		exp.Window:                (*Generator).windowSQL,
		exp.WindowSpec:            (*Generator).windowspecSQL,
		exp.WithinGroup:           (*Generator).withingroupSQL,
		exp.Between:               (*Generator).betweenSQL,
		exp.Bracket:               (*Generator).bracketSQL,
		exp.All:                   (*Generator).allSQL,
		exp.Any:                   (*Generator).anySQL,
		exp.Exists:                (*Generator).existsSQL,
		exp.Case:                  (*Generator).caseSQL,
		exp.Constraint:            (*Generator).constraintSQL,
		exp.NextValueFor:          (*Generator).nextvalueforSQL,
		exp.Extract:               (*Generator).extractSQL,
		exp.Trim:                  (*Generator).trimSQL,
		exp.Concat:                (*Generator).concatSQL,
		exp.ConcatWs:              (*Generator).concatwsSQL,
		exp.Check:                 (*Generator).checkSQL,
		exp.ForeignKey:            (*Generator).foreignkeySQL,
		exp.PrimaryKey:            (*Generator).primarykeySQL,
		exp.If:                    (*Generator).ifSQL,
		exp.MatchAgainst:          (*Generator).matchagainstSQL,
		exp.JSONKeyValue:          (*Generator).jsonkeyvalueSQL,
		exp.JSONPath:              (*Generator).jsonpathSQL,
		exp.FormatJson:            (*Generator).formatjsonSQL,
		exp.FormatPhrase:          (*Generator).formatphraseSQL,
		exp.JSONArray:             (*Generator).jsonarraySQL,
		exp.JSONArrayAgg:          (*Generator).jsonarrayaggSQL,
		exp.JSONColumnDef:         (*Generator).jsoncolumndefSQL,
		exp.JSONSchema:            (*Generator).jsonschemaSQL,
		exp.JSONTable:             (*Generator).jsontableSQL,
		exp.OpenJSONColumnDef:     (*Generator).openjsoncolumndefSQL,
		exp.OpenJSON:              (*Generator).openjsonSQL,
		exp.In:                    (*Generator).inSQL,
		exp.Interval:              (*Generator).intervalSQL,
		exp.Return:                (*Generator).returnSQL,
		exp.Reference:             (*Generator).referenceSQL,
		exp.Anonymous:             (*Generator).anonymousSQL,
		exp.Paren:                 (*Generator).parenSQL,
		exp.Neg:                   (*Generator).negSQL,
		exp.Not:                   (*Generator).notSQL,
		exp.Alias:                 (*Generator).aliasSQL,
		exp.PivotAlias:            (*Generator).pivotaliasSQL,
		exp.Aliases:               (*Generator).aliasesSQL,
		exp.AtIndex:               (*Generator).atindexSQL,
		exp.AtTimeZone:            (*Generator).attimezoneSQL,
		exp.FromTimeZone:          (*Generator).fromtimezoneSQL,
		exp.Add:                   (*Generator).addSQL,
		exp.And:                   func(g *Generator, e *exp.Expression) string { return g.andSQL(e, nil) },
		exp.Or:                    func(g *Generator, e *exp.Expression) string { return g.orSQL(e, nil) },
		exp.Xor:                   func(g *Generator, e *exp.Expression) string { return g.xorSQL(e, nil) },
	})
}

// ---------------------------------------------------------------------------
// Shared local helpers (f2-prefixed copies of out-of-range Python helpers).
// ---------------------------------------------------------------------------

// f2CSV mirrors helper.csv: joins the non-empty args with sep.
func f2CSV(sep string, args ...string) string {
	var parts []string
	for _, arg := range args {
		if arg != "" {
			parts = append(parts, arg)
		}
	}
	return strings.Join(parts, sep)
}

// f2Int converts a numeric arg value (serde decodes ints as json.Number).
func f2Int(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return int(i), true
		}
	}
	return 0, false
}

// f2SQLName mirrors Func.sql_name() for unsupported-message formatting.
func f2SQLName(k exp.Kind) string {
	if names := k.FuncSQLNames(); len(names) > 0 {
		return names[0]
	}
	return k.String()
}

// f2IsInt mirrors Expression.is_int (an integer number literal, possibly
// negated).
func f2IsInt(e *exp.Expression) bool {
	if e == nil || !e.IsNumber() {
		return false
	}
	n := e
	for n.Is(exp.Neg) {
		n = n.This()
	}
	if n == nil || n.Name() == "" {
		return false
	}
	_, err := strconv.ParseInt(n.Name(), 10, 64)
	return err == nil
}

// f2OutputName mirrors Expression.output_name for the classes relevant to
// the methods in this family (Alias/Subquery/Cast/Paren/Bracket/named nodes).
func f2OutputName(e *exp.Expression) string {
	switch {
	case e == nil:
		return ""
	case e.Is(exp.Alias), e.Is(exp.Subquery):
		return e.Alias()
	case e.Kind().IsCast():
		return e.Name()
	case e.Is(exp.Paren):
		return e.This().Name()
	case e.Is(exp.Bracket):
		if exprs := e.Expressions(); len(exprs) == 1 {
			return f2OutputName(exprs[0])
		}
		return ""
	case e.Is(exp.Star):
		return "*"
	case e.Is(exp.Column), e.Is(exp.Literal), e.Is(exp.Identifier),
		e.Is(exp.SessionParameter), e.Is(exp.TableColumn):
		return e.Name()
	}
	return ""
}

// f2Alias mirrors exp.alias_ for Expression inputs with an identifier alias.
func f2Alias(expression *exp.Expression, alias *exp.Expression) *exp.Expression {
	expression = expression.Copy()
	aliasIdent := exp.ToIdentifierExpr(alias, nil, true)

	hasAliasArg := false
	for _, at := range expression.Kind().ArgTypes() {
		if at.Name == "alias" {
			hasAliasArg = true
			break
		}
	}
	if hasAliasArg && expression.Kind().String() != "Window" {
		expression.Set("alias", aliasIdent)
		return expression
	}
	return exp.New(exp.Alias, "this", expression, "alias", aliasIdent)
}

// f2UnsupportedArgs mirrors the @unsupported_args decorator. Entries may be
// "arg" or "arg=custom message".
func (g *Generator) f2UnsupportedArgs(e *exp.Expression, args ...string) {
	target := g.DialectName
	if target == "" {
		target = "Generator"
	}
	for _, arg := range args {
		name, msg, hasMsg := strings.Cut(arg, "=")
		if truthyValue(e.Get(name)) {
			if !hasMsg {
				msg = fmt.Sprintf("Argument '%s' is not supported for expression '%s' when targeting %s.",
					name, e.Kind().String(), target)
			}
			g.unsupported(msg)
		}
	}
}

// f2PrependCTEs is a local copy of prepend_ctes (generator.py:1502).
func (g *Generator) f2PrependCTEs(e *exp.Expression, sql string) string {
	with := g.sql(e, "with_")
	if with != "" {
		sql = with + g.sep(" ") + sql
	}
	return sql
}

// f2Properties is a local copy of properties (generator.py:2023).
func (g *Generator) f2Properties(properties *exp.Expression, prefix, sep, suffix string, wrapped bool) string {
	if len(properties.GetList("expressions")) > 0 {
		expressions := g.expressions(properties, exprsOpts{Sep: sep, NoIndent: true})
		if expressions != "" {
			if wrapped {
				expressions = g.wrap(expressions)
			}
			space := ""
			if strings.TrimSpace(prefix) != "" {
				space = " "
			}
			return prefix + space + expressions + suffix
		}
	}
	return ""
}

// f2Binary is a local copy of binary (generator.py:4516).
func (g *Generator) f2Binary(e *exp.Expression, op string) string {
	var sqls []string
	stack := []any{e}
	binaryKind := e.Kind()

	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		if n, ok := node.(*exp.Expression); ok && n != nil && n.IsExactly(binaryKind) {
			if opFunc := n.Get("operator"); truthyValue(opFunc) {
				op = "OPERATOR(" + g.sql(opFunc) + ")"
			}
			stack = append(stack, n.Get("expression"))
			stack = append(stack, " "+g.maybeComment(op, nil, n.Comments(), false)+" ")
			stack = append(stack, n.Get("this"))
		} else {
			sqls = append(sqls, g.sql(node))
		}
	}

	return strings.Join(sqls, "")
}

// f2SimplifyUnlessLiteral is a local copy of _simplify_unless_literal
// (generator.py:5245). optimizer.simplify is not ported yet, so non-literal
// expressions are returned unchanged.
func (g *Generator) f2SimplifyUnlessLiteral(e *exp.Expression) *exp.Expression {
	return e
}

// f2ApplyIndexOffset is a local copy of apply_index_offset
// (expressions/builders.py:1100). annotate_types/simplify are not ported, so
// only already-annotated types and integer literals (the practical case,
// since same-dialect round trips yield offset 0) are handled.
func f2ApplyIndexOffset(this *exp.Expression, expressions []*exp.Expression, offset int) []*exp.Expression {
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

// f2ConcatToDpipeSQL is a local copy of dialect.concat_to_dpipe_sql
// (dialects/dialect.py:1799).
func (g *Generator) f2ConcatToDpipeSQL(e *exp.Expression) string {
	exprs := e.Expressions()
	if len(exprs) == 0 {
		return ""
	}
	node := exprs[0]
	for _, x := range exprs[1:] {
		node = exp.New(exp.DPipe, "this", node, "expression", x)
	}
	return g.sql(node)
}

// f2MapDatePart is a local copy of dialect.map_date_part
// (dialects/dialect.py:2032).
func (g *Generator) f2MapDatePart(part *exp.Expression) *exp.Expression {
	mapped := ""
	if part != nil && !(part.Is(exp.Column) && f2ColumnPartsLen(part) != 1) {
		mapped = g.flags.DatePartMapping[strings.ToUpper(part.Name())]
	}
	if mapped != "" {
		if part.IsString() {
			return exp.New(exp.Literal, "this", mapped, "is_string", true)
		}
		return exp.NewVar(mapped)
	}
	return part
}

// f2ColumnPartsLen mirrors len(Column.parts).
func f2ColumnPartsLen(column *exp.Expression) int {
	count := 0
	for _, key := range []string{"catalog", "db", "table", "this"} {
		if truthyValue(column.Get(key)) {
			count++
		}
	}
	return count
}

// f2NullOrderingIsFalse recovers Python's tri-state NULL_ORDERING_SUPPORTED
// (bool | None). Settings only stores a bool, so the False-vs-None
// distinction is restored from the upstream generator classes: only BigQuery
// sets it to False; MySQL/T-SQL (and their descendants doris, starrocks,
// fabric) use None. SingleStore overrides back to True.
func (g *Generator) f2NullOrderingIsFalse() bool {
	return g.DialectName == "bigquery"
}

// kindInSet mirrors isinstance(expression, TUPLE_OF_CLASSES) for the
// kind-set tables in Settings (subclass-aware, unlike a direct map lookup).
func kindInSet(e *exp.Expression, set map[exp.Kind]bool) bool {
	if e == nil {
		return false
	}
	if set[e.Kind()] {
		return true
	}
	for kind := range set {
		if e.Is(kind) {
			return true
		}
	}
	return false
}

func containsStr(list []string, s string) bool {
	for _, item := range list {
		if item == s {
			return true
		}
	}
	return false
}

func anyList(items []any) []any { return items }

func exprsToAny(items []*exp.Expression) []any {
	out := make([]any, 0, len(items))
	for _, item := range items {
		out = append(out, item)
	}
	return out
}

// ---------------------------------------------------------------------------
// Ported methods, in generator.py order.
// ---------------------------------------------------------------------------

// f2UpdateFromJoinsSQL is a local copy of _update_from_joins_sql
// (generator.py:2598, two lines shy of this family's range).
// It returns (joinSQL, fromSQL) for UPDATE statements.
func (g *Generator) f2UpdateFromJoinsSQL(e *exp.Expression) (string, string) {
	fromExpr := e.GetExpr("from_")
	if g.settings.UpdateStatementSupportsFrom || !truthyValue(e.Get("from_")) {
		return "", g.sql(e, "from_")
	}

	// Qualify unqualified columns in SET clause with the target table
	targetTable := e.This()
	if targetTable.Is(exp.Table) {
		targetName := exp.ToIdentifier(targetTable.AliasOrName(), nil)
		for _, eq := range e.Expressions() {
			col := eq.This()
			if col.Is(exp.Column) && col.Text("table") == "" {
				col.Set("table", targetName)
			}
		}
	}

	table := fromExpr.This()
	nestedJoins := table.GetList("joins")
	if len(nestedJoins) > 0 {
		table.Set("joins", nil)
	}

	joinSQL := g.sql(exp.New(exp.Join, "this", table, "on", exp.NewTrue()))
	for _, nestedAny := range nestedJoins {
		nested, ok := nestedAny.(*exp.Expression)
		if !ok {
			continue
		}
		if !truthyValue(nested.Get("on")) && !truthyValue(nested.Get("using")) {
			nested.Set("on", exp.NewTrue())
		}
		joinSQL += g.sql(nested)
	}

	return joinSQL, ""
}

// update_sql
func (g *Generator) updateSQL(e *exp.Expression) string {
	hint := g.sql(e, "hint")
	this := g.sql(e, "this")
	joinSQL, fromSQL := g.f2UpdateFromJoinsSQL(e)
	setSQL := g.expressions(e, exprsOpts{Flat: true})
	whereSQL := g.sql(e, "where")
	returning := g.sql(e, "returning")
	order := g.sql(e, "order")
	limit := g.sql(e, "limit")
	var expressionSQL string
	if g.settings.ReturningEnd {
		expressionSQL = fromSQL + whereSQL + returning
	} else {
		expressionSQL = returning + fromSQL + whereSQL
	}
	options := g.expressions(e, exprsOpts{Key: "options"})
	if options != "" {
		options = " OPTION(" + options + ")"
	}
	sql := "UPDATE" + hint + " " + this + joinSQL + " SET " + setSQL + expressionSQL + order + limit + options
	return g.f2PrependCTEs(e, sql)
}

// values_sql
func (g *Generator) valuesSQL(e *exp.Expression, valuesAsTable bool) string {
	valuesAsTable = valuesAsTable && g.settings.ValuesAsTable

	// The VALUES clause is still valid in an `INSERT INTO ..` statement, for example
	if valuesAsTable || e.FindAncestor(exp.From, exp.Join) == nil {
		args := g.expressions(e, exprsOpts{})
		alias := g.sql(e, "alias")
		values := "VALUES" + g.seg("", " ") + args
		if g.settings.WrapDerivedValues && (alias != "" || e.Parent().Is(exp.From, exp.Table)) {
			values = "(" + values + ")"
		}
		values = g.queryModifiers(e, values)
		if alias != "" {
			return values + " AS " + alias
		}
		return values
	}

	// Converts `VALUES...` expression into a series of select unions.
	aliasNode := e.GetExpr("alias")
	var columnNames []*exp.Expression
	if aliasNode != nil {
		columnNames = exp.ExprList(aliasNode.GetList("columns"))
	}

	var selects []*exp.Expression

	for i, tupAny := range e.GetList("expressions") {
		tup, ok := tupAny.(*exp.Expression)
		if !ok {
			continue
		}
		row := tup.GetList("expressions")

		if i == 0 && len(columnNames) > 0 {
			var aliased []any
			for j := 0; j < len(row) && j < len(columnNames); j++ {
				value, _ := row[j].(*exp.Expression)
				aliased = append(aliased, f2Alias(value, columnNames[j]))
			}
			row = aliased
		}

		selects = append(selects, exp.New(exp.Select, "expressions", row))
	}

	if g.Pretty {
		query := selects[0]
		for _, s := range selects[1:] {
			query = exp.New(exp.Union, "this", query, "expression", s, "distinct", false)
		}
		var aliasExpr *exp.Expression
		if aliasNode != nil {
			aliasExpr = aliasNode.This()
		}
		return g.subquerySQL(exp.New(exp.Subquery, "this", query, "alias", aliasExpr), " AS ")
	}

	alias := ""
	if aliasNode != nil {
		alias = " AS " + g.sql(aliasNode, "this")
	}
	var unionParts []string
	for _, s := range selects {
		unionParts = append(unionParts, g.sql(s))
	}
	return "(" + strings.Join(unionParts, " UNION ALL ") + ")" + alias
}

// var_sql
func (g *Generator) varSQL(e *exp.Expression) string {
	return g.sql(e, "this")
}

// into_sql
func (g *Generator) intoSQL(e *exp.Expression) string {
	g.f2UnsupportedArgs(e, "expressions")
	temporary := ""
	if truthyValue(e.Get("temporary")) {
		temporary = " TEMPORARY"
	}
	unlogged := ""
	if truthyValue(e.Get("unlogged")) {
		unlogged = " UNLOGGED"
	}
	tempOrUnlogged := temporary
	if tempOrUnlogged == "" {
		tempOrUnlogged = unlogged
	}
	return g.seg("INTO", " ") + tempOrUnlogged + " " + g.sql(e, "this")
}

// from_sql
func (g *Generator) fromSQL(e *exp.Expression) string {
	return g.seg("FROM", " ") + " " + g.sql(e, "this")
}

// groupingsets_sql
func (g *Generator) groupingsetsSQL(e *exp.Expression) string {
	groupingSets := g.expressions(e, exprsOpts{NoIndent: true})
	return "GROUPING SETS " + g.wrap(groupingSets)
}

// rollup_sql
func (g *Generator) rollupSQL(e *exp.Expression) string {
	expressions := g.expressions(e, exprsOpts{NoIndent: true})
	if expressions != "" {
		return "ROLLUP " + g.wrap(expressions)
	}
	return "WITH ROLLUP"
}

// rollupindex_sql
func (g *Generator) rollupindexSQL(e *exp.Expression) string {
	this := g.sql(e, "this")

	columns := g.expressions(e, exprsOpts{Flat: true})

	fromSQL := g.sql(e, "from_index")
	if fromSQL != "" {
		fromSQL = " FROM " + fromSQL
	}

	propertiesSQL := ""
	if properties := e.GetExpr("properties"); truthyValue(e.Get("properties")) {
		propertiesSQL = " " + g.f2Properties(properties, "PROPERTIES", ", ", "", true)
	}

	return this + "(" + columns + ")" + fromSQL + propertiesSQL
}

// rollupproperty_sql
func (g *Generator) rollupproperySQL(e *exp.Expression) string {
	return "ROLLUP (" + g.expressions(e, exprsOpts{Flat: true}) + ")"
}

// cube_sql
func (g *Generator) cubeSQL(e *exp.Expression) string {
	expressions := g.expressions(e, exprsOpts{NoIndent: true})
	if expressions != "" {
		return "CUBE " + g.wrap(expressions)
	}
	return "WITH CUBE"
}

// group_sql
func (g *Generator) groupSQL(e *exp.Expression) string {
	modifier := ""
	if all, ok := e.Get("all").(bool); ok {
		if all {
			modifier = " ALL"
		} else {
			modifier = " DISTINCT"
		}
	}

	groupBy := g.opExpressions("GROUP BY"+modifier, e, false)

	groupingSets := g.expressions(e, exprsOpts{Key: "grouping_sets"})
	cube := g.expressions(e, exprsOpts{Key: "cube"})
	rollup := g.expressions(e, exprsOpts{Key: "rollup"})

	segIf := func(s string) string {
		if s != "" {
			return g.seg(s, " ")
		}
		return ""
	}
	totals := ""
	if truthyValue(e.Get("totals")) {
		totals = g.seg("WITH TOTALS", " ")
	}
	groupings := f2CSV(g.settings.GroupingsSep, segIf(groupingSets), segIf(cube), segIf(rollup), totals)

	if len(e.GetList("expressions")) > 0 && groupings != "" {
		trimmed := strings.TrimSpace(groupings)
		if trimmed != "WITH CUBE" && trimmed != "WITH ROLLUP" {
			groupBy = groupBy + g.settings.GroupingsSep
		}
	}

	return groupBy + groupings
}

// having_sql
func (g *Generator) havingSQL(e *exp.Expression) string {
	this := g.indentSQL(g.sql(e, "this"), 0, nil, false, false)
	return g.seg("HAVING", " ") + g.sep(" ") + this
}

// connect_sql
func (g *Generator) connectSQL(e *exp.Expression) string {
	start := g.sql(e, "start")
	if start != "" {
		start = g.seg("START WITH "+start, " ")
	}
	nocycle := ""
	if truthyValue(e.Get("nocycle")) {
		nocycle = " NOCYCLE"
	}
	connect := g.sql(e, "connect")
	connect = g.seg("CONNECT BY"+nocycle+" "+connect, " ")
	return start + connect
}

// prior_sql
func (g *Generator) priorSQL(e *exp.Expression) string {
	return "PRIOR " + g.sql(e, "this")
}

// join_sql
func (g *Generator) joinSQL(e *exp.Expression) string {
	joinKind := strings.ToUpper(e.Text("kind"))

	var side string
	if !g.settings.SemiAntiJoinWithSide && (joinKind == "SEMI" || joinKind == "ANTI") {
		side = ""
	} else {
		side = strings.ToUpper(e.Text("side"))
	}

	global := ""
	if truthyValue(e.Get("global_")) {
		global = "GLOBAL"
	}
	hint := ""
	if g.settings.JoinHints {
		hint = strings.ToUpper(e.Text("hint"))
	}
	directed := ""
	if truthyValue(e.Get("directed")) && g.settings.DirectedJoins {
		directed = "DIRECTED"
	}
	var ops []string
	for _, op := range []string{strings.ToUpper(e.Text("method")), global, side, joinKind, hint, directed} {
		if op != "" {
			ops = append(ops, op)
		}
	}
	opSQL := strings.Join(ops, " ")

	matchCond := g.sql(e, "match_condition")
	if matchCond != "" {
		matchCond = " MATCH_CONDITION (" + matchCond + ")"
	}
	onSQL := g.sql(e, "on")
	using := e.GetList("using")

	if onSQL == "" && len(using) > 0 {
		var columns []string
		for _, column := range using {
			columns = append(columns, g.sql(column))
		}
		onSQL = f2CSV(", ", columns...)
	}

	this := e.This()
	thisSQL := g.sql(this)

	exprs := g.expressions(e, exprsOpts{})
	if exprs != "" {
		thisSQL = thisSQL + "," + g.seg(exprs, " ")
	}

	if onSQL != "" {
		onSQL = g.indentSQL(onSQL, 0, nil, true, false)
		space := " "
		if g.Pretty {
			space = g.seg(strings.Repeat(" ", g.Pad), " ")
		}
		if len(using) > 0 {
			onSQL = space + "USING (" + onSQL + ")"
		} else {
			onSQL = space + "ON " + onSQL
		}
	} else if opSQL == "" {
		if this.Is(exp.Lateral) && this.Get("cross_apply") != nil {
			return " " + thisSQL
		}

		return ", " + thisSQL
	}

	if opSQL != "STRAIGHT_JOIN" {
		if opSQL != "" {
			opSQL = opSQL + " JOIN"
		} else {
			opSQL = "JOIN"
		}
	}

	pivots := g.expressions(e, exprsOpts{Key: "pivots", SepEmpty: true, Flat: true})
	return g.seg(opSQL, " ") + " " + thisSQL + matchCond + onSQL + pivots
}

// lambda_sql
func (g *Generator) lambdaSQL(e *exp.Expression, arrowSep string, wrap bool) string {
	args := g.expressions(e, exprsOpts{Flat: true})
	if wrap && len(strings.Split(args, ",")) > 1 {
		args = "(" + args + ")"
	}
	return args + " " + arrowSep + " " + g.sql(e, "this")
}

// lateral_op
func (g *Generator) lateralOpBase(e *exp.Expression) string {
	crossApply := e.Get("cross_apply")

	// https://www.mssqltips.com/sqlservertip/1958/sql-server-cross-apply-and-outer-apply/
	op := ""
	if b, ok := crossApply.(bool); ok {
		if b {
			op = "INNER JOIN "
		} else {
			op = "LEFT JOIN "
		}
	}

	return op + "LATERAL"
}

// lateral_sql
func (g *Generator) lateralSQL(e *exp.Expression) string {
	this := g.sql(e, "this")

	if truthyValue(e.Get("view")) {
		alias := e.GetExpr("alias")
		columns := g.expressions(alias, exprsOpts{Key: "columns", Flat: true})
		table := ""
		if alias.Name() != "" {
			table = " " + alias.Name()
		}
		if columns != "" {
			columns = " AS " + columns
		}
		outer := ""
		if truthyValue(e.Get("outer")) {
			outer = " OUTER"
		}
		opSQL := g.seg("LATERAL VIEW"+outer, " ")
		return opSQL + g.sep(" ") + this + table + columns
	}

	alias := g.sql(e, "alias")
	if alias != "" {
		alias = " AS " + alias
	}

	ordinality := ""
	if truthyValue(e.Get("ordinality")) {
		ordinality = " WITH ORDINALITY" + alias
		alias = ""
	}

	return g.lateralOp(e) + " " + this + alias + ordinality
}

// limit_sql
func (g *Generator) limitSQL(e *exp.Expression, top bool) string {
	this := g.sql(e, "this")

	var args []*exp.Expression
	for _, k := range []string{"offset", "expression"} {
		if arg := e.GetExpr(k); arg != nil {
			if g.settings.LimitOnlyLiterals {
				arg = g.f2SimplifyUnlessLiteral(arg)
			}
			args = append(args, arg)
		}
	}

	var argSQLs []string
	for _, arg := range args {
		argSQLs = append(argSQLs, g.sql(arg))
	}
	argsSQL := strings.Join(argSQLs, ", ")
	if top {
		anyNotNumber := false
		for _, arg := range args {
			if !arg.IsNumber() {
				anyNotNumber = true
				break
			}
		}
		if anyNotNumber {
			argsSQL = "(" + argsSQL + ")"
		}
	}
	expressions := g.expressions(e, exprsOpts{Flat: true})
	limitOptions := g.sql(e, "limit_options")
	if expressions != "" {
		expressions = " BY " + expressions
	}

	keyword := "LIMIT"
	if top {
		keyword = "TOP"
	}
	return this + g.seg(keyword, " ") + " " + argsSQL + limitOptions + expressions
}

// offset_sql
func (g *Generator) offsetSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	value := e.Expr()
	if g.settings.LimitOnlyLiterals {
		value = g.f2SimplifyUnlessLiteral(value)
	}
	expressions := g.expressions(e, exprsOpts{Flat: true})
	if expressions != "" {
		expressions = " BY " + expressions
	}
	return this + g.seg("OFFSET", " ") + " " + g.sql(value) + expressions
}

// setitem_sql
func (g *Generator) setitemSQL(e *exp.Expression) string {
	kind := g.sql(e, "kind")
	if !g.settings.SetAssignmentRequiresVariableKeyword && kind == "VARIABLE" {
		kind = ""
	} else if kind != "" {
		kind = kind + " "
	}
	this := g.sql(e, "this")
	expressions := g.expressions(e, exprsOpts{})
	collate := g.sql(e, "collate")
	if collate != "" {
		collate = " COLLATE " + collate
	}
	global := ""
	if truthyValue(e.Get("global_")) {
		global = "GLOBAL "
	}
	return global + kind + this + expressions + collate
}

// set_sql
func (g *Generator) setSQL(e *exp.Expression) string {
	expressions := " " + g.expressions(e, exprsOpts{Flat: true})
	tag := ""
	if truthyValue(e.Get("tag")) {
		tag = " TAG"
	}
	keyword := "SET"
	if truthyValue(e.Get("unset")) {
		keyword = "UNSET"
	}
	return keyword + tag + expressions
}

// queryband_sql
func (g *Generator) querybandSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	update := ""
	if truthyValue(e.Get("update")) {
		update = " UPDATE"
	}
	scope := g.sql(e, "scope")
	if scope != "" {
		scope = " FOR " + scope
	}

	return "QUERY_BAND = " + this + update + scope
}

// pragma_sql
func (g *Generator) pragmaSQL(e *exp.Expression) string {
	return "PRAGMA " + g.sql(e, "this")
}

// lock_sql
func (g *Generator) lockSQL(e *exp.Expression) string {
	if !g.settings.LockingReadsSupported {
		g.unsupported("Locking reads using 'FOR UPDATE/SHARE' are not supported")
		return ""
	}

	update := truthyValue(e.Get("update"))
	key := truthyValue(e.Get("key"))
	var lockType string
	if update {
		if key {
			lockType = "FOR NO KEY UPDATE"
		} else {
			lockType = "FOR UPDATE"
		}
	} else {
		if key {
			lockType = "FOR KEY SHARE"
		} else {
			lockType = "FOR SHARE"
		}
	}
	expressions := g.expressions(e, exprsOpts{Flat: true})
	if expressions != "" {
		expressions = " OF " + expressions
	}
	wait := e.Get("wait")

	waitSQL := ""
	if wait != nil {
		if w, ok := wait.(*exp.Expression); ok && w.Is(exp.Literal) {
			waitSQL = " WAIT " + g.sql(w)
		} else if truthyValue(wait) {
			waitSQL = " NOWAIT"
		} else {
			waitSQL = " SKIP LOCKED"
		}
	}

	return lockType + expressions + waitSQL
}

// literal_sql
func (g *Generator) literalSQL(e *exp.Expression) string {
	text, _ := e.Get("this").(string)
	if e.GetBool("is_string") {
		text = g.flags.QuoteStart + g.escapeStr(text, true, "", "", false) + g.flags.QuoteEnd
	}
	return text
}

// escape_str ("" for delimiter/escapedDelimiter mirrors Python None)
func (g *Generator) escapeStr(text string, escapeBackslash bool, delimiter, escapedDelimiter string, isByteString bool) string {
	var supportsEscapeSequences bool
	if isByteString {
		supportsEscapeSequences = g.flags.ByteStringsSupportEscapedSequences
	} else {
		supportsEscapeSequences = g.flags.StringsSupportEscapedSequences
	}

	if supportsEscapeSequences {
		var b strings.Builder
		for _, ch := range text {
			s := string(ch)
			if escapeBackslash || s != "\\" {
				if replaced, ok := g.flags.EscapedSequences[s]; ok {
					s = replaced
				}
			}
			b.WriteString(s)
		}
		text = b.String()
	}

	if delimiter == "" {
		delimiter = g.flags.QuoteEnd
	}
	if escapedDelimiter == "" {
		escapedDelimiter = g.escapedQuoteEnd
	}

	return strings.ReplaceAll(g.replaceLineBreaks(text), delimiter, escapedDelimiter)
}

// loaddata_sql
func (g *Generator) loaddataSQL(e *exp.Expression) string {
	isOverwrite := truthyValue(e.Get("overwrite"))
	overwrite := ""
	if isOverwrite {
		overwrite = " OVERWRITE"
	}
	this := g.sql(e, "this")

	files := e.GetExpr("files")
	if truthyValue(e.Get("files")) {
		filesSQL := g.expressions(files, exprsOpts{Flat: true})
		filesSQL = "FILES" + g.wrap(filesSQL)
		if isOverwrite {
			this = " " + this
		} else if truthyValue(e.Get("temp")) {
			this = " INTO TEMP TABLE " + this
		} else {
			this = " INTO TABLE " + this
		}
		return "LOAD DATA" + overwrite + this + " FROM " + filesSQL
	}

	local := ""
	if truthyValue(e.Get("local")) {
		local = " LOCAL"
	}
	inpath := " INPATH " + g.sql(e, "inpath")
	this = " INTO TABLE " + this
	partition := g.sql(e, "partition")
	if partition != "" {
		partition = " " + partition
	}
	inputFormat := g.sql(e, "input_format")
	if inputFormat != "" {
		inputFormat = " INPUTFORMAT " + inputFormat
	}
	serde := g.sql(e, "serde")
	if serde != "" {
		serde = " SERDE " + serde
	}
	return "LOAD DATA" + local + inpath + overwrite + this + partition + inputFormat + serde
}

// null_sql
func (g *Generator) nullSQL(e *exp.Expression) string {
	return "NULL"
}

// boolean_sql
func (g *Generator) booleanSQL(e *exp.Expression) string {
	if truthyValue(e.Get("this")) {
		return "TRUE"
	}
	return "FALSE"
}

// booland_sql
func (g *Generator) boolandSQL(e *exp.Expression) string {
	return "((" + g.sql(e, "this") + ") AND (" + g.sql(e, "expression") + "))"
}

// boolor_sql
func (g *Generator) boolorSQL(e *exp.Expression) string {
	return "((" + g.sql(e, "this") + ") OR (" + g.sql(e, "expression") + "))"
}

// order_sql
func (g *Generator) orderSQL(e *exp.Expression, flat bool) string {
	this := g.sql(e, "this")
	if this != "" {
		this = this + " "
	}
	siblings := ""
	if truthyValue(e.Get("siblings")) {
		siblings = "SIBLINGS "
	}
	return g.opExpressions(this+"ORDER "+siblings+"BY", e, this != "" || flat)
}

// withfill_sql
func (g *Generator) withfillSQL(e *exp.Expression) string {
	fromSQL := g.sql(e, "from_")
	if fromSQL != "" {
		fromSQL = " FROM " + fromSQL
	}
	toSQL := g.sql(e, "to")
	if toSQL != "" {
		toSQL = " TO " + toSQL
	}
	stepSQL := g.sql(e, "step")
	if stepSQL != "" {
		stepSQL = " STEP " + stepSQL
	}
	var interpolatedValues []string
	for _, item := range exp.ExprList(e.GetList("interpolate")) {
		if item.Is(exp.Alias) {
			interpolatedValues = append(interpolatedValues, g.sql(item, "alias")+" AS "+g.sql(item, "this"))
		} else {
			interpolatedValues = append(interpolatedValues, g.sql(item, "this"))
		}
	}
	interpolate := ""
	if len(interpolatedValues) > 0 {
		interpolate = " INTERPOLATE (" + strings.Join(interpolatedValues, ", ") + ")"
	}
	return "WITH FILL" + fromSQL + toSQL + stepSQL + interpolate
}

// cluster_sql
func (g *Generator) clusterSQL(e *exp.Expression) string {
	return g.opExpressions("CLUSTER BY", e, false)
}

// clusterproperty_sql
func (g *Generator) clusterpropertySQL(e *exp.Expression) string {
	if truthyValue(e.Get("this")) {
		g.unsupported("Unsupported CLUSTER BY " + g.sql(e, "this"))
		return ""
	}
	expressions := g.expressions(e, exprsOpts{Flat: true})
	return "CLUSTER BY (" + expressions + ")"
}

// distribute_sql
func (g *Generator) distributeSQL(e *exp.Expression) string {
	return g.opExpressions("DISTRIBUTE BY", e, false)
}

// sort_sql
func (g *Generator) sortSQL(e *exp.Expression) string {
	return g.opExpressions("SORT BY", e, false)
}

// _resolve_ordered_for_null_ordering_simulation
func (g *Generator) resolveOrderedForNullOrderingSimulation(e *exp.Expression) *exp.Expression {
	this := e.This()
	if !(this.Is(exp.Column) && this.Text("table") == "") {
		return nil
	}

	ancestor := e.FindAncestor(exp.Select, exp.Window)
	if !ancestor.Is(exp.Select) {
		return nil
	}

	columnName := this.Name()
	var matched []*exp.Expression
	for _, p := range ancestor.Expressions() {
		if f2OutputName(p) == columnName {
			if p.Is(exp.Alias) {
				matched = append(matched, p.This())
			} else {
				matched = append(matched, p)
			}
		}
	}
	var match *exp.Expression
	if len(matched) == 1 {
		match = matched[0]
	}

	// Skip the substitution when it would be identical to the existing
	// reference (e.g. ``SELECT col FROM t ORDER BY col``).
	if match.Is(exp.Column) && match.Text("table") == "" && match.Name() == columnName {
		return nil
	}

	return match
}

// ordered_sql
func (g *Generator) orderedSQL(e *exp.Expression) string {
	descValue := e.Get("desc")
	desc := truthyValue(descValue)
	asc := !desc

	nullsFirst := truthyValue(e.Get("nulls_first"))
	nullsLast := !nullsFirst
	nullsAreLarge := g.flags.NullOrdering == "nulls_are_large"
	nullsAreSmall := g.flags.NullOrdering == "nulls_are_small"
	nullsAreLast := g.flags.NullOrdering == "nulls_are_last"

	this := g.sql(e, "this")

	sortOrder := ""
	if desc {
		sortOrder = " DESC"
	} else if b, ok := descValue.(bool); ok && !b {
		sortOrder = " ASC"
	}
	nullsSortChange := ""
	if nullsFirst && ((asc && nullsAreLarge) || (desc && nullsAreSmall) || nullsAreLast) {
		nullsSortChange = " NULLS FIRST"
	} else if nullsLast && ((asc && nullsAreSmall) || (desc && nullsAreLarge)) && !nullsAreLast {
		nullsSortChange = " NULLS LAST"
	}

	// If the NULLS FIRST/LAST clause is unsupported, we add another sort key to simulate it
	if nullsSortChange != "" && !g.settings.NullOrderingSupported {
		window := e.FindAncestor(exp.Window, exp.Select)

		var windowThis, spec *exp.Expression
		if window.Is(exp.Window) {
			windowThis = window.This()
			if windowThis.Is(exp.IgnoreNulls, exp.RespectNulls) {
				windowThis = windowThis.This()
			}
			spec = window.GetExpr("spec")
		}

		// Some window functions (e.g. LAST_VALUE, RANK) support NULLS FIRST/LAST
		// without a spec or with a ROWS spec, but not with RANGE
		supportedWindowFunc := kindInSet(windowThis, g.settings.WindowFuncsWithNullOrdering)
		if !(supportedWindowFunc && (spec == nil || strings.ToUpper(spec.Text("kind")) == "ROWS")) {
			if windowThis != nil && spec != nil {
				g.unsupported(fmt.Sprintf(
					"'%s' translation not supported in window function %s",
					strings.TrimSpace(nullsSortChange), f2SQLName(windowThis.Kind())))
				nullsSortChange = ""
			} else if g.f2NullOrderingIsFalse() &&
				((asc && nullsSortChange == " NULLS LAST") || (desc && nullsSortChange == " NULLS FIRST")) {
				// BigQuery does not allow these ordering/nulls combinations when used under
				// an aggregation func or under a window containing one
				ancestor := e.FindAncestor(exp.AggFunc, exp.Window, exp.Select)

				if ancestor.Is(exp.Window) {
					ancestor = ancestor.This()
				}
				if ancestor.Is(exp.AggFunc) {
					g.unsupported(fmt.Sprintf(
						"'%s' translation not supported for aggregate function %s with %s sort order",
						strings.TrimSpace(nullsSortChange), f2SQLName(ancestor.Kind()), sortOrder))
					nullsSortChange = ""
				}
			} else if !g.f2NullOrderingIsFalse() {
				// NULL_ORDERING_SUPPORTED is None
				if f2IsInt(e.This()) {
					g.unsupported(fmt.Sprintf(
						"'%s' translation not supported with positional ordering",
						strings.TrimSpace(nullsSortChange)))
				} else if !e.This().Is(exp.Rand) {
					resolved := g.resolveOrderedForNullOrderingSimulation(e)
					target := this
					if resolved != nil {
						target = g.sql(resolved)
					}
					nullSortOrder := ""
					if nullsSortChange == " NULLS FIRST" {
						nullSortOrder = " DESC"
					}
					this = fmt.Sprintf("CASE WHEN %s IS NULL THEN 1 ELSE 0 END%s, %s", target, nullSortOrder, target)
				}
				nullsSortChange = ""
			}
		}
	}

	withFill := g.sql(e, "with_fill")
	if withFill != "" {
		withFill = " " + withFill
	}

	return this + sortOrder + nullsSortChange + withFill
}

// matchrecognizemeasure_sql
func (g *Generator) matchrecognizemeasureSQL(e *exp.Expression) string {
	windowFrame := g.sql(e, "window_frame")
	if windowFrame != "" {
		windowFrame = windowFrame + " "
	}

	this := g.sql(e, "this")

	return windowFrame + this
}

// matchrecognize_sql
func (g *Generator) matchrecognizeSQL(e *exp.Expression) string {
	partition := g.partitionBySQL(e)
	order := g.sql(e, "order")
	measures := g.expressions(e, exprsOpts{Key: "measures"})
	if measures != "" {
		measures = g.seg("MEASURES"+g.seg(measures, " "), " ")
	}
	rows := g.sql(e, "rows")
	if rows != "" {
		rows = g.seg(rows, " ")
	}
	after := g.sql(e, "after")
	if after != "" {
		after = g.seg(after, " ")
	}
	pattern := g.sql(e, "pattern")
	if pattern != "" {
		pattern = g.seg("PATTERN ("+pattern+")", " ")
	}
	var definitionSQLs []any
	for _, definition := range exp.ExprList(e.GetList("define")) {
		definitionSQLs = append(definitionSQLs, g.sql(definition, "alias")+" AS "+g.sql(definition, "this"))
	}
	definitions := g.expressions(nil, exprsOpts{SQLs: definitionSQLs})
	define := ""
	if definitions != "" {
		define = g.seg("DEFINE"+g.seg(definitions, " "), " ")
	}
	body := partition + order + measures + rows + after + pattern + define
	alias := g.sql(e, "alias")
	if alias != "" {
		alias = " " + alias
	}
	return g.seg("MATCH_RECOGNIZE", " ") + " " + g.wrap(body) + alias
}

// query_modifiers (AFTER_HAVING_MODIFIER_TRANSFORMS from generator.py:64 is
// inlined as the windows/qualify entries below)
func (g *Generator) queryModifiers(e *exp.Expression, sqls ...string) string {
	limit := e.GetExpr("limit")

	if g.settings.LimitFetch == "LIMIT" && limit.Is(exp.Fetch) {
		limit = exp.New(exp.Limit, "expression", limit.GetExpr("count").Copy())
	} else if g.settings.LimitFetch == "FETCH" && limit.Is(exp.Limit) {
		limit = exp.New(exp.Fetch, "direction", "FIRST", "count", limit.Expr().Copy())
	}

	parts := append([]string{}, sqls...)
	for _, join := range exp.ExprList(e.GetList("joins")) {
		parts = append(parts, g.sql(join))
	}
	parts = append(parts, g.sql(e, "match"))
	for _, lateral := range exp.ExprList(e.GetList("laterals")) {
		parts = append(parts, g.sql(lateral))
	}
	parts = append(parts,
		g.sql(e, "prewhere"),
		g.sql(e, "where"),
		g.sql(e, "connect"),
		g.sql(e, "group"),
		g.sql(e, "having"),
	)

	// AFTER_HAVING_MODIFIER_TRANSFORMS: class-level order is cluster,
	// distribute, sort, then the module-level windows and qualify.
	windows := ""
	if truthyValue(e.Get("windows")) {
		windows = g.seg("WINDOW ", " ") + g.expressions(e, exprsOpts{Key: "windows", Flat: true})
	}
	parts = append(parts,
		g.sql(e, "cluster"),
		g.sql(e, "distribute"),
		g.sql(e, "sort"),
		windows,
		g.sql(e, "qualify"),
	)

	parts = append(parts, g.sql(e, "order"))
	parts = append(parts, g.offsetLimitModifiers(e, limit.Is(exp.Fetch), limit)...)
	parts = append(parts, g.afterLimitModifiers(e)...)
	parts = append(parts, g.optionsModifier(e), g.sql(e, "for_"))

	return f2CSV("", parts...)
}

// options_modifier
func (g *Generator) optionsModifierBase(e *exp.Expression) string {
	options := g.expressions(e, exprsOpts{Key: "options"})
	if options != "" {
		return " " + options
	}
	return ""
}

// forclause_sql
func (g *Generator) forclauseSQL(e *exp.Expression) string {
	kind := e.GetString("kind")
	if kind == "BROWSE" {
		return g.sep(" ") + "FOR BROWSE"
	}
	// FOR XML/JSON always carry at least AUTO/PATH. An empty rendering means
	// the target dialect doesn't support QueryOption, so we drop the clause.
	options := g.expressions(e, exprsOpts{Key: "expressions"})
	if options == "" {
		return ""
	}
	return g.sep(" ") + "FOR " + kind + g.seg(options, " ")
}

// queryoption_sql
func (g *Generator) queryoptionSQL(e *exp.Expression) string {
	g.unsupported("Unsupported query option.")
	return ""
}

// offset_limit_modifiers
func (g *Generator) offsetLimitModifiersBase(e *exp.Expression, fetch bool, limit *exp.Expression) []string {
	if fetch {
		return []string{g.sql(e, "offset"), g.sql(limit)}
	}
	return []string{g.sql(limit), g.sql(e, "offset")}
}

// after_limit_modifiers
func (g *Generator) afterLimitModifiersBase(e *exp.Expression) []string {
	locks := g.expressions(e, exprsOpts{Key: "locks", Sep: " "})
	if locks != "" {
		locks = " " + locks
	}
	return []string{locks, g.sql(e, "sample")}
}

// select_sql
func (g *Generator) selectSQL(e *exp.Expression) string {
	into := e.GetExpr("into")
	if !g.settings.SupportsSelectInto && into != nil {
		into.Pop()
	}

	hint := g.sql(e, "hint")
	distinct := g.sql(e, "distinct")
	if distinct != "" {
		distinct = " " + distinct
	}
	kind := g.sql(e, "kind")

	limit := e.GetExpr("limit")
	top := ""
	if limit.Is(exp.Limit) && g.settings.LimitIsTop {
		top = g.limitSQL(limit, true)
		limit.Pop()
	}

	expressions := g.expressions(e, exprsOpts{})

	if kind != "" {
		if containsStr(g.settings.SelectKinds, kind) {
			kind = " AS " + kind
		} else {
			if kind == "STRUCT" {
				var structArgs []any
				for _, item := range e.Expressions() {
					if item.Is(exp.Alias) {
						structArgs = append(structArgs,
							exp.New(exp.PropertyEQ, "this", item.Get("alias"), "expression", item.This()))
					} else {
						structArgs = append(structArgs, item)
					}
				}
				expressions = g.expressions(nil, exprsOpts{
					SQLs: []any{g.sql(exp.New(exp.Struct, "expressions", structArgs))},
				})
			}
			kind = ""
		}
	}

	operationModifiers := g.expressions(e, exprsOpts{Key: "operation_modifiers", Sep: " "})
	if operationModifiers != "" {
		operationModifiers = g.sep(" ") + operationModifiers
	}

	exclude := e.GetList("exclude")

	if !g.settings.StarExcludeRequiresDerivedTable && len(exclude) > 0 {
		excludeSQL := g.expressions(nil, exprsOpts{SQLs: exclude, Flat: true})
		expressions = expressions + g.seg("EXCLUDE", " ") + " (" + excludeSQL + ")"
	}

	// We use LIMIT_IS_TOP as a proxy for whether DISTINCT should go first because tsql and Teradata
	// are the only dialects that use LIMIT_IS_TOP and both place DISTINCT first.
	topDistinct := top + hint + distinct
	if g.settings.LimitIsTop {
		topDistinct = distinct + hint + top
	}
	if expressions != "" {
		expressions = g.sep(" ") + expressions
	}
	intoSQL := ""
	if v := e.Get("into"); truthyValue(v) {
		intoSQL = g.sqlNoComment(v)
	}
	fromSQL := ""
	if v := e.Get("from_"); truthyValue(v) {
		fromSQL = g.sqlNoComment(v)
	}
	sql := g.queryModifiers(e,
		"SELECT"+topDistinct+operationModifiers+kind+expressions,
		intoSQL,
		fromSQL,
	)

	// If both the CTE and SELECT clauses have comments, generate the latter earlier
	if truthyValue(e.Get("with_")) {
		sql = g.maybeComment(sql, e, nil, false)
		e.PopComments()
	}

	sql = g.f2PrependCTEs(e, sql)

	if g.settings.StarExcludeRequiresDerivedTable && len(exclude) > 0 {
		e.Set("exclude", nil)
		subquery := exp.New(exp.Subquery, "this", e, "alias", nil)
		star := exp.New(exp.Star, "except_", exclude)
		sql = g.sql(exp.New(exp.Select,
			"expressions", exp.NewList(star),
			"from_", exp.New(exp.From, "this", subquery)))
	}

	if !g.settings.SupportsSelectInto && into != nil {
		tableKind := ""
		if truthyValue(into.Get("temporary")) {
			tableKind = " TEMPORARY"
		} else if g.settings.SupportsUnloggedTables && truthyValue(into.Get("unlogged")) {
			tableKind = " UNLOGGED"
		}
		sql = "CREATE" + tableKind + " TABLE " + g.sql(into.This()) + " AS " + sql
	}

	return sql
}

// schema_sql
func (g *Generator) schemaSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	sql := g.schemaColumnsSQL(e)
	if this != "" && sql != "" {
		return this + " " + sql
	}
	if this != "" {
		return this
	}
	return sql
}

// schema_columns_sql
func (g *Generator) schemaColumnsSQL(e *exp.Expression) string {
	if len(e.GetList("expressions")) > 0 {
		return "(" + g.sep("") + g.expressions(e, exprsOpts{}) + g.seg(")", "")
	}
	return ""
}

// star_sql
func (g *Generator) starSQL(e *exp.Expression) string {
	except := g.expressions(e, exprsOpts{Key: "except_", Flat: true})
	if except != "" {
		except = g.seg(g.settings.StarExcept, " ") + " (" + except + ")"
	}
	replace := g.expressions(e, exprsOpts{Key: "replace", Flat: true})
	if replace != "" {
		replace = g.seg("REPLACE", " ") + " (" + replace + ")"
	}
	rename := g.expressions(e, exprsOpts{Key: "rename", Flat: true})
	if rename != "" {
		rename = g.seg("RENAME", " ") + " (" + rename + ")"
	}
	return "*" + except + replace + rename
}

// parameter_sql
func (g *Generator) parameterSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	return g.settings.ParameterToken + this
}

// sessionparameter_sql
func (g *Generator) sessionparameterSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	kind := e.Text("kind")
	if kind != "" {
		kind = kind + "."
	}
	return "@@" + kind + this
}

// placeholder_sql
func (g *Generator) placeholderSQL(e *exp.Expression) string {
	if truthyValue(e.Get("this")) {
		return g.settings.NamedPlaceholderToken + e.Name()
	}
	return "?"
}

// subquery_sql
func (g *Generator) subquerySQL(e *exp.Expression, sep string) string {
	alias := g.sql(e, "alias")
	if alias != "" {
		alias = sep + alias
	}
	sample := g.sql(e, "sample")
	if g.flags.AliasPostTablesample && sample != "" {
		alias = sample + alias

		// Set to None so it's not generated again by self.query_modifiers()
		e.Set("sample", nil)
	}

	pivots := g.expressions(e, exprsOpts{Key: "pivots", SepEmpty: true, Flat: true})
	sql := g.queryModifiers(e, g.wrap(e), alias, pivots)
	return g.f2PrependCTEs(e, sql)
}

// qualify_sql
func (g *Generator) qualifySQL(e *exp.Expression) string {
	this := g.indentSQL(g.sql(e, "this"), 0, nil, false, false)
	return g.seg("QUALIFY", " ") + g.sep(" ") + this
}

// unnest_sql
func (g *Generator) unnestSQL(e *exp.Expression) string {
	args := g.expressions(e, exprsOpts{Flat: true})

	alias := e.GetExpr("alias")
	offset := e.Get("offset")

	if g.settings.UnnestWithOrdinality {
		if alias != nil {
			if offsetExpr, ok := offset.(*exp.Expression); ok {
				alias.Append("columns", offsetExpr)
				e.Set("offset", nil)
			}
		}
	}

	var aliasSQL string
	if alias != nil && g.flags.UnnestColumnOnly {
		columns := exp.ExprList(alias.GetList("columns"))
		if len(columns) > 0 {
			aliasSQL = g.sql(columns[0])
		} else {
			aliasSQL = ""
		}
	} else {
		aliasSQL = g.sql(alias)
	}

	if aliasSQL != "" {
		aliasSQL = " AS " + aliasSQL
	}
	var suffix string
	if g.settings.UnnestWithOrdinality {
		if truthyValue(offset) {
			suffix = " WITH ORDINALITY" + aliasSQL
		} else {
			suffix = aliasSQL
		}
	} else {
		if offsetExpr, ok := offset.(*exp.Expression); ok {
			suffix = aliasSQL + " WITH OFFSET AS " + g.sql(offsetExpr)
		} else if truthyValue(offset) {
			suffix = aliasSQL + " WITH OFFSET"
		} else {
			suffix = aliasSQL
		}
	}

	return "UNNEST(" + args + ")" + suffix
}

// prewhere_sql
func (g *Generator) prewhereSQL(e *exp.Expression) string {
	return ""
}

// where_sql
func (g *Generator) whereSQL(e *exp.Expression) string {
	this := g.indentSQL(g.sql(e, "this"), 0, nil, false, false)
	return g.seg("WHERE", " ") + g.sep(" ") + this
}

// window_sql
func (g *Generator) windowSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	partition := g.partitionBySQL(e)
	order := ""
	if orderExpr := e.GetExpr("order"); orderExpr != nil {
		order = g.orderSQL(orderExpr, true)
	}
	spec := g.sql(e, "spec")
	alias := g.sql(e, "alias")
	over := g.sql(e, "over")
	if over == "" {
		over = "OVER"
	}

	asOrOver := over
	if e.ArgKey() == "windows" {
		asOrOver = "AS"
	}
	this = this + " " + asOrOver

	first := ""
	if firstValue := e.Get("first"); firstValue != nil {
		if truthyValue(firstValue) {
			first = "FIRST"
		} else {
			first = "LAST"
		}
	}

	if partition == "" && order == "" && spec == "" && alias != "" {
		return this + " " + alias
	}

	var args []any
	for _, arg := range []string{alias, first, partition, order, spec} {
		if arg != "" {
			args = append(args, arg)
		}
	}
	return this + " (" + g.formatArgsSep(" ", args...) + ")"
}

// partition_by_sql
func (g *Generator) partitionBySQL(e *exp.Expression) string {
	partition := g.expressions(e, exprsOpts{Key: "partition_by", Flat: true})
	if partition != "" {
		return "PARTITION BY " + partition
	}
	return ""
}

// windowspec_sql
func (g *Generator) windowspecSQL(e *exp.Expression) string {
	kind := g.sql(e, "kind")
	start := f2CSV(" ", g.sql(e, "start"), g.sql(e, "start_side"))
	end := f2CSV(" ", g.sql(e, "end"), g.sql(e, "end_side"))
	if end == "" {
		end = "CURRENT ROW"
	}

	windowSpec := kind + " BETWEEN " + start + " AND " + end

	exclude := g.sql(e, "exclude")
	if exclude != "" {
		if g.settings.SupportsWindowExclude {
			windowSpec += " EXCLUDE " + exclude
		} else {
			g.unsupported("EXCLUDE clause is not supported in the WINDOW clause")
		}
	}

	return windowSpec
}

// withingroup_sql
func (g *Generator) withingroupSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	expressionSQL := g.sql(e, "expression")
	if expressionSQL != "" {
		expressionSQL = expressionSQL[1:] // order has a leading space
	}
	return this + " WITHIN GROUP (" + expressionSQL + ")"
}

// between_sql
func (g *Generator) betweenSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	low := g.sql(e, "low")
	high := g.sql(e, "high")
	symmetricValue := e.Get("symmetric")
	symmetric := truthyValue(symmetricValue)

	if symmetric && !g.settings.SupportsBetweenFlags {
		return fmt.Sprintf("(%s BETWEEN %s AND %s OR %s BETWEEN %s AND %s)", this, low, high, this, high, low)
	}

	flag := ""
	if symmetric {
		flag = " SYMMETRIC"
	} else if b, ok := symmetricValue.(bool); ok && !b && g.settings.SupportsBetweenFlags {
		flag = " ASYMMETRIC"
	} // silently drop ASYMMETRIC – semantics identical
	return this + " BETWEEN" + flag + " " + low + " AND " + high
}

// bracket_offset_expressions (nil indexOffset mirrors Python None)
func (g *Generator) bracketOffsetExpressions(e *exp.Expression, indexOffset *int) []*exp.Expression {
	if truthyValue(e.Get("json_access")) {
		return e.Expressions()
	}

	offset := g.flags.IndexOffset
	if indexOffset != nil && *indexOffset != 0 {
		offset = *indexOffset
	}
	sub := 0
	if n, ok := f2Int(e.Get("offset")); ok {
		sub = n
	}
	return f2ApplyIndexOffset(e.This(), e.Expressions(), offset-sub)
}

// bracket_sql
func (g *Generator) bracketSQL(e *exp.Expression) string {
	expressions := g.bracketOffsetExpressions(e, nil)
	var parts []string
	for _, item := range expressions {
		parts = append(parts, g.sql(item))
	}
	return g.sql(e, "this") + "[" + strings.Join(parts, ", ") + "]"
}

// all_sql
func (g *Generator) allSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	if !e.This().Is(exp.Tuple, exp.Paren) {
		this = g.wrap(this)
	}
	return "ALL " + this
}

// any_sql
func (g *Generator) anySQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	if e.This().Is(exp.Select, exp.SetOperation, exp.Paren) {
		if e.This().Is(exp.Select, exp.SetOperation) {
			this = g.wrap(this)
		}
		return "ANY" + this
	}
	return "ANY " + this
}

// exists_sql
func (g *Generator) existsSQL(e *exp.Expression) string {
	return "EXISTS" + g.wrap(e)
}

// case_sql
func (g *Generator) caseSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	var statements []string
	if this != "" {
		statements = append(statements, "CASE "+this)
	} else {
		statements = append(statements, "CASE")
	}

	for _, ifNode := range exp.ExprList(e.GetList("ifs")) {
		statements = append(statements, "WHEN "+g.sql(ifNode, "this"))
		statements = append(statements, "THEN "+g.sql(ifNode, "true"))
	}

	defaultSQL := g.sql(e, "default")

	if defaultSQL != "" {
		statements = append(statements, "ELSE "+defaultSQL)
	}

	statements = append(statements, "END")

	if g.Pretty && g.tooWide(statements) {
		return g.indentSQL(strings.Join(statements, "\n"), 0, nil, true, true)
	}

	return strings.Join(statements, " ")
}

// constraint_sql
func (g *Generator) constraintSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	expressions := g.expressions(e, exprsOpts{Flat: true})
	return "CONSTRAINT " + this + " " + expressions
}

// nextvaluefor_sql
func (g *Generator) nextvalueforSQL(e *exp.Expression) string {
	order := ""
	if orderExpr := e.GetExpr("order"); truthyValue(e.Get("order")) {
		order = " OVER (" + g.orderSQL(orderExpr, true) + ")"
	}
	return "NEXT VALUE FOR " + g.sql(e, "this") + order
}

// extract_sql
func (g *Generator) extractSQL(e *exp.Expression) string {
	this := e.This()
	if g.settings.NormalizeExtractDateParts {
		this = g.f2MapDatePart(this)
	}
	var thisSQL string
	if g.settings.ExtractAllowsQuotes {
		thisSQL = g.sql(this)
	} else {
		thisSQL = this.Name()
	}
	expressionSQL := g.sql(e, "expression")

	return "EXTRACT(" + thisSQL + " FROM " + expressionSQL + ")"
}

// trim_sql
func (g *Generator) trimSQL(e *exp.Expression) string {
	trimType := g.sql(e, "position")

	var funcName string
	switch trimType {
	case "LEADING":
		funcName = "LTRIM"
	case "TRAILING":
		funcName = "RTRIM"
	default:
		funcName = "TRIM"
	}

	return g.funcSQL(funcName, e.This(), e.Expr())
}

// convert_concat_args
func (g *Generator) convertConcatArgs(e *exp.Expression) []*exp.Expression {
	args := e.Expressions()
	if e.Is(exp.ConcatWs) && len(args) > 0 {
		args = args[1:] // Skip the delimiter
	}

	if g.flags.StrictStringConcat && truthyValue(e.Get("safe")) {
		cast := make([]*exp.Expression, 0, len(args))
		for _, arg := range args {
			cast = append(cast, exp.NewCast(arg.Copy(), exp.New(exp.DataType, "this", exp.DTypeTEXT)))
		}
		args = cast
	}

	concatCoalesce := g.flags.ConcatCoalesce
	if e.Is(exp.ConcatWs) {
		concatCoalesce = g.flags.ConcatWsCoalesce
	}

	if !concatCoalesce && truthyValue(e.Get("coalesce")) {
		wrapped := make([]*exp.Expression, 0, len(args))
		for _, arg := range args {
			wrapped = append(wrapped, f2WrapWithCoalesce(arg))
		}
		args = wrapped
	}

	return args
}

// _wrap_with_coalesce (nested in convert_concat_args). annotate_types is not
// ported; string literals and ARRAY-typed expressions (via cast/annotation)
// are detected without it.
func f2WrapWithCoalesce(e *exp.Expression) *exp.Expression {
	isArray := false
	if t := e.Type(); t != nil {
		dt, _ := t.Get("this").(exp.DType)
		isArray = dt == exp.DTypeARRAY
	}
	if e.IsString() || isArray {
		return e
	}

	return exp.FromArgList(exp.Coalesce, []any{e, exp.New(exp.Literal, "this", "", "is_string", true)})
}

// concat_sql
func (g *Generator) concatSQL(e *exp.Expression) string {
	if g.flags.ConcatCoalesce && !truthyValue(e.Get("coalesce")) {
		// Dialect's CONCAT function coalesces NULLs to empty strings, but the expression does not.
		// Transpile to double pipe operators, which typically returns NULL if any args are NULL
		// instead of coalescing them to empty string.
		return g.f2ConcatToDpipeSQL(e)
	}

	expressions := g.convertConcatArgs(e)

	// Some dialects don't allow a single-argument CONCAT call
	if !g.settings.SupportsSingleArgConcat && len(expressions) == 1 {
		return g.sql(expressions[0])
	}

	return g.funcSQL("CONCAT", exprsToAny(expressions)...)
}

// concatws_sql
func (g *Generator) concatwsSQL(e *exp.Expression) string {
	if g.flags.ConcatWsCoalesce && !truthyValue(e.Get("coalesce")) {
		// Dialect's CONCAT_WS function skips NULL args, but the expression does not.
		// Wrap the entire call in a CASE expression that returns NULL if any input IS NULL.
		allArgs := e.Expressions()
		e.Set("coalesce", true)
		var condition *exp.Expression
		for _, arg := range allArgs {
			isNull := exp.New(exp.Is, "this", arg.Copy(), "expression", exp.NewNull())
			if condition == nil {
				condition = isNull
			} else {
				condition = exp.New(exp.Or, "this", condition, "expression", isNull)
			}
		}
		caseNode := exp.New(exp.Case,
			"ifs", exp.NewList(exp.New(exp.If, "this", condition, "true", exp.NewNull())),
			"default", e)
		return g.sql(caseNode)
	}

	var first any
	if exprs := e.Expressions(); len(exprs) > 0 {
		first = exprs[0]
	}
	args := []any{first}
	args = append(args, exprsToAny(g.convertConcatArgs(e))...)
	return g.funcSQL("CONCAT_WS", args...)
}

// check_sql
func (g *Generator) checkSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	return "CHECK (" + this + ")"
}

// foreignkey_sql
func (g *Generator) foreignkeySQL(e *exp.Expression) string {
	expressions := g.expressions(e, exprsOpts{Flat: true})
	if expressions != "" {
		expressions = " (" + expressions + ")"
	}
	reference := g.sql(e, "reference")
	if reference != "" {
		reference = " " + reference
	}
	delete := g.sql(e, "delete")
	if delete != "" {
		delete = " ON DELETE " + delete
	}
	update := g.sql(e, "update")
	if update != "" {
		update = " ON UPDATE " + update
	}
	options := g.expressions(e, exprsOpts{Key: "options", Flat: true, Sep: " "})
	if options != "" {
		options = " " + options
	}
	return "FOREIGN KEY" + expressions + reference + delete + update + options
}

// primarykey_sql
func (g *Generator) primarykeySQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	if this != "" {
		this = " " + this
	}
	expressions := g.expressions(e, exprsOpts{Flat: true})
	include := g.sql(e, "include")
	options := g.expressions(e, exprsOpts{Key: "options", Flat: true, Sep: " "})
	if options != "" {
		options = " " + options
	}
	return "PRIMARY KEY" + this + " (" + expressions + ")" + include + options
}

// if_sql
func (g *Generator) ifSQL(e *exp.Expression) string {
	return g.caseSQL(exp.New(exp.Case, "ifs", exp.NewList(e), "default", e.Get("false")))
}

// matchagainst_sql
func (g *Generator) matchagainstSQL(e *exp.Expression) string {
	var expressions []any
	if g.settings.MatchAgainstTablePrefix != nil && *g.settings.MatchAgainstTablePrefix != "" {
		for _, expr := range e.Expressions() {
			if expr.Is(exp.Table) {
				expressions = append(expressions, "TABLE "+g.sql(expr))
			} else {
				expressions = append(expressions, expr)
			}
		}
	} else {
		expressions = anyList(e.GetList("expressions"))
	}

	modifier := ""
	if v := e.Get("modifier"); truthyValue(v) {
		modifier = " " + g.sql(v)
	}
	return g.funcSQL("MATCH", expressions...) + " AGAINST(" + g.sql(e, "this") + modifier + ")"
}

// jsonkeyvalue_sql
func (g *Generator) jsonkeyvalueSQL(e *exp.Expression) string {
	return g.sql(e, "this") + g.settings.JsonKeyValuePairSep + " " + g.sql(e, "expression")
}

// jsonpath_sql
func (g *Generator) jsonpathSQL(e *exp.Expression) string {
	path := strings.TrimLeft(g.expressions(e, exprsOpts{SepEmpty: true, Flat: true}), ".")

	if truthyValue(e.Get("escape")) {
		path = g.escapeStr(path, true, "", "", false)
	}

	if g.settings.QuoteJsonPath {
		path = g.flags.QuoteStart + path + g.flags.QuoteEnd
	}

	return path
}

// json_path_part
func (g *Generator) jsonPathPart(part any) string {
	if e, ok := part.(*exp.Expression); ok && e != nil {
		if h, ok := baseHandlers[e.Kind()]; ok && e.Is(exp.JSONPathPart) {
			return h(g, e)
		}
		g.unsupported(fmt.Sprintf("Unsupported JSONPathPart type %s", e.Kind()))
		return ""
	}

	if n, ok := f2Int(part); ok {
		if _, isString := part.(string); !isString {
			return strconv.Itoa(n)
		}
	}

	s, _ := part.(string)
	if g.quoteJSONPathKeyUsingBrackets && g.settings.JsonPathSingleQuoteEscape {
		// Mirrors the upstream behavior, where the single-quote-escaped value
		// is overwritten by the raw key.
		return "\\'" + s + "\\'"
	}
	escaped := strings.ReplaceAll(s, `"`, `\"`)
	return `"` + escaped + `"`
}

// formatjson_sql
func (g *Generator) formatjsonSQL(e *exp.Expression) string {
	return g.sql(e, "this") + " FORMAT JSON"
}

// formatphrase_sql
func (g *Generator) formatphraseSQL(e *exp.Expression) string {
	// Output the Teradata column FORMAT override.
	// https://docs.teradata.com/r/Enterprise_IntelliFlex_VMware/SQL-Data-Types-and-Literals/Data-Type-Formats-and-Format-Phrases/FORMAT
	this := g.sql(e, "this")
	fmtSQL := g.sql(e, "format")
	return this + " (FORMAT " + fmtSQL + ")"
}

// _jsonobject_sql (called by the gen-core TRANSFORMS for JSONObject and
// JSONObjectAgg)
func (g *Generator) jsonObjectSQLInner(e *exp.Expression, name string) string {
	nullHandling := ""
	if v := e.Get("null_handling"); truthyValue(v) {
		nullHandling = " " + g.sql(v)
	}

	uniqueKeys := ""
	if v, ok := e.Get("unique_keys").(bool); ok {
		if v {
			uniqueKeys = " WITH UNIQUE KEYS"
		} else {
			uniqueKeys = " WITHOUT UNIQUE KEYS"
		}
	}

	returnType := g.sql(e, "return_type")
	if returnType != "" {
		returnType = " RETURNING " + returnType
	}
	encoding := g.sql(e, "encoding")
	if encoding != "" {
		encoding = " ENCODING " + encoding
	}

	if name == "" {
		if e.Is(exp.JSONObject) {
			name = "JSON_OBJECT"
		} else {
			name = "JSON_OBJECTAGG"
		}
	}

	return g.funcSQLOpts(name, "(", nullHandling+uniqueKeys+returnType+encoding+")", true,
		anyList(e.GetList("expressions"))...)
}

// jsonarray_sql
func (g *Generator) jsonarraySQL(e *exp.Expression) string {
	nullHandling := ""
	if v := e.Get("null_handling"); truthyValue(v) {
		nullHandling = " " + g.sql(v)
	}
	returnType := g.sql(e, "return_type")
	if returnType != "" {
		returnType = " RETURNING " + returnType
	}
	strict := ""
	if truthyValue(e.Get("strict")) {
		strict = " STRICT"
	}
	return g.funcSQLOpts("JSON_ARRAY", "(", nullHandling+returnType+strict+")", true,
		anyList(e.GetList("expressions"))...)
}

// jsonarrayagg_sql
func (g *Generator) jsonarrayaggSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	order := g.sql(e, "order")
	nullHandling := ""
	if v := e.Get("null_handling"); truthyValue(v) {
		nullHandling = " " + g.sql(v)
	}
	returnType := g.sql(e, "return_type")
	if returnType != "" {
		returnType = " RETURNING " + returnType
	}
	strict := ""
	if truthyValue(e.Get("strict")) {
		strict = " STRICT"
	}
	return g.funcSQLOpts("JSON_ARRAYAGG", "(", order+nullHandling+returnType+strict+")", true, this)
}

// jsoncolumndef_sql
func (g *Generator) jsoncolumndefSQL(e *exp.Expression) string {
	path := g.sql(e, "path")
	if path != "" {
		path = " PATH " + path
	}
	nestedSchema := g.sql(e, "nested_schema")

	if nestedSchema != "" {
		return "NESTED" + path + " " + nestedSchema
	}

	this := g.sql(e, "this")
	kind := g.sql(e, "kind")
	if kind != "" {
		kind = " " + kind
	}
	formatJSON := ""
	if truthyValue(e.Get("format_json")) {
		formatJSON = " FORMAT JSON"
	}

	ordinality := ""
	if truthyValue(e.Get("ordinality")) {
		ordinality = " FOR ORDINALITY"
	}
	return this + kind + formatJSON + path + ordinality
}

// jsonschema_sql
func (g *Generator) jsonschemaSQL(e *exp.Expression) string {
	return g.funcSQL("COLUMNS", anyList(e.GetList("expressions"))...)
}

// jsontable_sql
func (g *Generator) jsontableSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	path := g.sql(e, "path")
	if path != "" {
		path = ", " + path
	}
	errorHandling := ""
	if v := e.Get("error_handling"); truthyValue(v) {
		errorHandling = " " + g.sql(v)
	}
	emptyHandling := ""
	if v := e.Get("empty_handling"); truthyValue(v) {
		emptyHandling = " " + g.sql(v)
	}
	schema := g.sql(e, "schema")
	return g.funcSQLOpts("JSON_TABLE", "(", path+errorHandling+emptyHandling+" "+schema+")", true, this)
}

// openjsoncolumndef_sql
func (g *Generator) openjsoncolumndefSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	kind := g.sql(e, "kind")
	path := g.sql(e, "path")
	if path != "" {
		path = " " + path
	}
	asJSON := ""
	if truthyValue(e.Get("as_json")) {
		asJSON = " AS JSON"
	}
	return this + " " + kind + path + asJSON
}

// openjson_sql
func (g *Generator) openjsonSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	path := g.sql(e, "path")
	if path != "" {
		path = ", " + path
	}
	expressions := g.expressions(e, exprsOpts{})
	with := ""
	if expressions != "" {
		with = " WITH (" + g.seg(g.indentSQL(expressions, 0, nil, false, false), "") + g.seg(")", "")
	}
	return "OPENJSON(" + this + path + ")" + with
}

// in_sql
func (g *Generator) inSQL(e *exp.Expression) string {
	query := e.GetExpr("query")
	unnest := e.GetExpr("unnest")
	field := e.GetExpr("field")
	isGlobal := ""
	if truthyValue(e.Get("is_global")) {
		isGlobal = " GLOBAL"
	}

	var inSQL string
	switch {
	case query != nil:
		inSQL = g.sql(query)
	case unnest != nil:
		inSQL = g.inUnnestOp(unnest)
	case field != nil:
		inSQL = g.sql(field)
	default:
		inSQL = "(" + g.expressions(e, exprsOpts{Dynamic: true, NewLine: true, SkipFirst: true, SkipLast: true}) + ")"
	}

	return g.sql(e, "this") + isGlobal + " IN " + inSQL
}

// in_unnest_op
func (g *Generator) inUnnestOpBase(unnest *exp.Expression) string {
	return "(SELECT " + g.sql(unnest) + ")"
}

// interval_sql
func (g *Generator) intervalSQL(e *exp.Expression) string {
	unitExpression := e.GetExpr("unit")
	unit := ""
	if unitExpression != nil {
		unit = g.sql(unitExpression)
	}
	if !g.settings.IntervalAllowsPluralForm {
		if singular, ok := g.settings.TimePartSingulars[unit]; ok {
			unit = singular
		}
	}
	if unit != "" {
		unit = " " + unit
	}

	if g.settings.SingleStringInterval {
		this := ""
		if e.This() != nil {
			this = e.This().Name()
		}
		if this != "" {
			if unitExpression != nil && unitExpression.Is(exp.IntervalSpan) {
				return "INTERVAL '" + this + "'" + unit
			}
			return "INTERVAL '" + this + unit + "'"
		}
		return "INTERVAL" + unit
	}

	this := g.sql(e, "this")
	if this != "" {
		if kindInSet(e.This(), g.settings.UnwrappedIntervalValues) {
			this = " " + this
		} else {
			this = " (" + this + ")"
		}
	}

	return "INTERVAL" + this + unit
}

// return_sql
func (g *Generator) returnSQL(e *exp.Expression) string {
	return "RETURN " + g.sql(e, "this")
}

// reference_sql
func (g *Generator) referenceSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	expressions := g.expressions(e, exprsOpts{Flat: true})
	if expressions != "" {
		expressions = "(" + expressions + ")"
	}
	options := g.expressions(e, exprsOpts{Key: "options", Flat: true, Sep: " "})
	if options != "" {
		options = " " + options
	}
	return "REFERENCES " + this + expressions + options
}

// anonymous_sql
func (g *Generator) anonymousSQL(e *exp.Expression) string {
	// We don't normalize qualified functions such as a.b.foo(), because they can be case-sensitive
	parent := e.Parent()
	isQualified := parent.Is(exp.Dot) && e == parent.Expr()

	return g.funcSQLOpts(g.sql(e, "this"), "(", ")", !isQualified, anyList(e.GetList("expressions"))...)
}

// paren_sql
func (g *Generator) parenSQL(e *exp.Expression) string {
	sql := g.seg(g.indentSQL(g.sql(e, "this"), 0, nil, false, false), "")
	return "(" + sql + g.seg(")", "")
}

// neg_sql
func (g *Generator) negSQL(e *exp.Expression) string {
	// This makes sure we don't convert "- - 5" to "--5", which is a comment
	thisSQL := g.sql(e, "this")
	sep := ""
	if strings.HasPrefix(thisSQL, "-") {
		sep = " "
	}
	return "-" + sep + thisSQL
}

// not_sql
func (g *Generator) notSQL(e *exp.Expression) string {
	return "NOT " + g.sql(e, "this")
}

// alias_sql
func (g *Generator) aliasSQL(e *exp.Expression) string {
	alias := g.sql(e, "alias")
	if alias != "" {
		alias = " AS " + alias
	}
	return g.sql(e, "this") + alias
}

// pivotalias_sql
func (g *Generator) pivotaliasSQL(e *exp.Expression) string {
	alias := e.GetExpr("alias")

	parent := e.Parent()
	var pivot *exp.Expression
	if parent != nil {
		pivot = parent.Parent()
	}

	if pivot.Is(exp.Pivot) && truthyValue(pivot.Get("unpivot")) {
		identifierAlias := alias.Is(exp.Identifier)
		literalAlias := alias.Is(exp.Literal)

		if identifierAlias && !g.settings.UnpivotAliasesAreIdentifiers {
			alias.Replace(exp.New(exp.Literal, "this", f2OutputName(alias), "is_string", true))
		} else if !identifierAlias && literalAlias && g.settings.UnpivotAliasesAreIdentifiers {
			alias.Replace(exp.ToIdentifier(f2OutputName(alias), nil))
		}
	}

	return g.aliasSQL(e)
}

// aliases_sql
func (g *Generator) aliasesSQL(e *exp.Expression) string {
	return g.sql(e, "this") + " AS (" + g.expressions(e, exprsOpts{Flat: true}) + ")"
}

// atindex_sql
func (g *Generator) atindexSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	index := g.sql(e, "expression")
	return this + " AT " + index
}

// attimezone_sql
func (g *Generator) attimezoneSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	zone := g.sql(e, "zone")
	return this + " AT TIME ZONE " + zone
}

// fromtimezone_sql
func (g *Generator) fromtimezoneSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	zone := g.sql(e, "zone")
	return this + " AT TIME ZONE " + zone + " AT TIME ZONE 'UTC'"
}

// add_sql
func (g *Generator) addSQL(e *exp.Expression) string {
	return g.f2Binary(e, "+")
}

// and_sql
func (g *Generator) andSQL(e *exp.Expression, stack *[]any) string {
	return g.connectorSQL(e, "AND", stack)
}

// or_sql
func (g *Generator) orSQL(e *exp.Expression, stack *[]any) string {
	return g.connectorSQL(e, "OR", stack)
}

// xor_sql
func (g *Generator) xorSQL(e *exp.Expression, stack *[]any) string {
	return g.connectorSQL(e, "XOR", stack)
}

// connector_sql (nil stack mirrors Python None)
func (g *Generator) connectorSQL(e *exp.Expression, op string, stack *[]any) string {
	if stack != nil {
		if len(e.GetList("expressions")) > 0 {
			*stack = append(*stack, g.expressions(e, exprsOpts{Sep: " " + op + " "}))
		} else {
			*stack = append(*stack, e.Expr()) // right
			if len(e.Comments()) > 0 && g.Comments {
				op = g.maybeComment(op, nil, e.Comments(), false)
			}
			*stack = append(*stack, op, e.This()) // left
		}
		return op
	}

	localStack := []any{e}
	var sqls []string
	ops := map[string]bool{}

	for len(localStack) > 0 {
		node := localStack[len(localStack)-1]
		localStack = localStack[:len(localStack)-1]

		if n, ok := node.(*exp.Expression); ok && n != nil && n.Is(exp.Connector) {
			// getattr(self, f"{node.key}_sql")(node, stack)
			var nodeOp string
			switch {
			case n.Is(exp.And):
				nodeOp = g.andSQL(n, &localStack)
			case n.Is(exp.Or):
				nodeOp = g.orSQL(n, &localStack)
			case n.Is(exp.Xor):
				nodeOp = g.xorSQL(n, &localStack)
			default:
				nodeOp = g.connectorSQL(n, op, &localStack)
			}
			ops[nodeOp] = true
		} else {
			sql := g.sql(node)
			if len(sqls) > 0 && ops[sqls[len(sqls)-1]] {
				sqls[len(sqls)-1] += " " + sql
			} else {
				sqls = append(sqls, sql)
			}
		}
	}

	sep := " "
	if g.Pretty && g.tooWide(sqls) {
		sep = "\n"
	}
	return strings.Join(sqls, sep)
}

// lateralOp dispatches to a dialect override or the base implementation.
func (g *Generator) lateralOp(e *exp.Expression) string {
	if f := g.virtual.LateralOp; f != nil {
		return f(g, e)
	}
	return g.lateralOpBase(e)
}

// optionsModifier dispatches to a dialect override or the base implementation.
func (g *Generator) optionsModifier(e *exp.Expression) string {
	if f := g.virtual.OptionsModifier; f != nil {
		return f(g, e)
	}
	return g.optionsModifierBase(e)
}

// offsetLimitModifiers dispatches to a dialect override or the base implementation.
func (g *Generator) offsetLimitModifiers(e *exp.Expression, fetch bool, limit *exp.Expression) []string {
	if f := g.virtual.OffsetLimitModifiers; f != nil {
		return f(g, e, fetch, limit)
	}
	return g.offsetLimitModifiersBase(e, fetch, limit)
}

// afterLimitModifiers dispatches to a dialect override or the base implementation.
func (g *Generator) afterLimitModifiers(e *exp.Expression) []string {
	if f := g.virtual.AfterLimitModifiers; f != nil {
		return f(g, e)
	}
	return g.afterLimitModifiersBase(e)
}

// inUnnestOp dispatches to a dialect override or the base implementation.
func (g *Generator) inUnnestOp(unnest *exp.Expression) string {
	if f := g.virtual.InUnnestOp; f != nil {
		return f(g, unnest)
	}
	return g.inUnnestOpBase(unnest)
}
