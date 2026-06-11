// Port of Python sqlglot/optimizer/merge_subqueries.py.
package optimizer

import (
	"sort"

	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// MergeSubqueries mirrors merge_subqueries.merge_subqueries: rewrite the AST
// to merge derived tables into the outer query. This also merges CTEs if
// they are selected from only once.
func MergeSubqueries(expression *exp.Expression, leaveTablesIsolated bool) (result *exp.Expression, err error) {
	defer catchOptimizeError(&err)
	expression = mergeCTEs(expression, leaveTablesIsolated)
	expression = mergeDerivedTables(expression, leaveTablesIsolated)
	return expression, nil
}

// unmergableArgs mirrors merge_subqueries.UNMERGABLE_ARGS: Select args other
// than expressions/from_/joins/where/order/hint make a derived table
// unmergable.
var unmergableArgs = func() []string {
	mergable := map[string]bool{
		"expressions": true,
		"from_":       true,
		"joins":       true,
		"where":       true,
		"order":       true,
		"hint":        true,
	}
	var out []string
	for _, at := range exp.Select.ArgTypes() {
		if !mergable[at.Name] {
			out = append(out, at.Name)
		}
	}
	return out
}()

// safeToReplaceUnwrapped mirrors merge_subqueries.SAFE_TO_REPLACE_UNWRAPPED.
var safeToReplaceUnwrapped = []exp.Kind{exp.Column, exp.EQ, exp.Func, exp.NEQ, exp.Paren}

// mergeCTEs mirrors merge_subqueries.merge_ctes.
func mergeCTEs(expression *exp.Expression, leaveTablesIsolated bool) *exp.Expression {
	scopes := TraverseScope(expression)

	// All places where we select from CTEs. We key on the CTE scope so we can
	// detect CTEs that are selected from multiple times.
	type cteSelection struct {
		outerScope *Scope
		innerScope *Scope
		table      *exp.Expression
	}
	cteSelections := map[*Scope][]cteSelection{}
	var cteOrder []*Scope
	for _, outerScope := range scopes {
		for _, name := range outerScope.SelectedSourceNames() {
			selected := outerScope.SelectedSources()[name]
			if selected.Source.IsScope() && selected.Source.Scope.IsCTE() {
				innerScope := selected.Source.Scope
				if _, ok := cteSelections[innerScope]; !ok {
					cteOrder = append(cteOrder, innerScope)
				}
				cteSelections[innerScope] = append(cteSelections[innerScope], cteSelection{
					outerScope: outerScope,
					innerScope: innerScope,
					table:      selected.Node,
				})
			}
		}
	}

	for _, key := range cteOrder {
		selections := cteSelections[key]
		if len(selections) != 1 {
			continue
		}
		outerScope, innerScope, table := selections[0].outerScope, selections[0].innerScope, selections[0].table
		fromOrJoin := table.FindAncestor(exp.From, exp.Join)
		if !fromOrJoin.Is(exp.From, exp.Join) {
			continue
		}
		if mergeable(outerScope, innerScope, leaveTablesIsolated, fromOrJoin) {
			alias := table.AliasOrName()
			renameInnerSources(outerScope, innerScope, alias)
			mergeFrom(outerScope, innerScope, table, alias)
			mergeExpressions(outerScope, innerScope, alias)
			mergeOrder(outerScope, innerScope)
			mergeJoins(outerScope, innerScope, fromOrJoin)
			mergeWhere(outerScope, innerScope, fromOrJoin)
			mergeHints(outerScope, innerScope)
			popCTE(innerScope)
			outerScope.ClearCache()
		}
	}
	return expression
}

// mergeDerivedTables mirrors merge_subqueries.merge_derived_tables.
func mergeDerivedTables(expression *exp.Expression, leaveTablesIsolated bool) *exp.Expression {
	for _, outerScope := range TraverseScope(expression) {
		for _, subquery := range outerScope.DerivedTables() {
			fromOrJoin := subquery.FindAncestor(exp.From, exp.Join)
			if !fromOrJoin.Is(exp.From, exp.Join) {
				continue
			}
			alias := subquery.AliasOrName()
			source, ok := outerScope.Sources.Get(alias)
			if !ok || !source.IsScope() {
				continue
			}
			innerScope := source.Scope
			if mergeable(outerScope, innerScope, leaveTablesIsolated, fromOrJoin) {
				renameInnerSources(outerScope, innerScope, alias)
				mergeFrom(outerScope, innerScope, subquery, alias)
				mergeExpressions(outerScope, innerScope, alias)
				mergeOrder(outerScope, innerScope)
				mergeJoins(outerScope, innerScope, fromOrJoin)
				mergeWhere(outerScope, innerScope, fromOrJoin)
				mergeHints(outerScope, innerScope)
				outerScope.ClearCache()
			}
		}
	}

	return expression
}

// mergeable mirrors merge_subqueries._mergeable: whether the inner select can
// be merged into the outer query.
func mergeable(outerScope, innerScope *Scope, leaveTablesIsolated bool, fromOrJoin *exp.Expression) bool {
	innerSelect := innerScope.Expression.Unnest()

	isAWindowExpressionInUnmergableOperation := func() bool {
		windowAliases := map[string]bool{}
		for _, s := range exprSelects(innerSelect) {
			if s.Find(exp.Window) != nil {
				windowAliases[aliasOrName(s)] = true
			}
		}
		if len(windowAliases) == 0 {
			return false
		}
		innerSelectName := aliasOrName(fromOrJoin)
		for _, column := range outerScope.Columns() {
			if column.FindAncestor(exp.Where, exp.Group, exp.Order, exp.Join, exp.Having, exp.AggFunc) != nil &&
				column.Text("table") == innerSelectName && windowAliases[exprName(column)] {
				return true
			}
		}
		return false
	}

	outerSelectJoinsOnInnerSelectJoin := func() bool {
		// All columns from the inner select in the ON clause must be from the
		// first FROM table.
		if !fromOrJoin.Is(exp.Join) {
			return false
		}

		alias := aliasOrName(fromOrJoin)

		on := fromOrJoin.GetExpr("on")
		if on == nil {
			return false
		}
		var selections []string
		for _, c := range on.FindAll(exp.Column) {
			if c.Text("table") == alias {
				selections = append(selections, exprName(c))
			}
		}
		innerFrom := innerScope.Expression.GetExpr("from_")
		if innerFrom == nil {
			return false
		}
		innerFromTable := aliasOrName(innerFrom)
		innerProjections := map[string]*exp.Expression{}
		for _, s := range exprSelects(innerScope.Expression) {
			innerProjections[aliasOrName(s)] = s
		}
		for _, selection := range selections {
			projection, ok := innerProjections[selection]
			if !ok {
				continue
			}
			for _, col := range projection.FindAll(exp.Column) {
				if col.Text("table") != innerFromTable {
					return true
				}
			}
		}
		return false
	}

	isRecursive := func() bool {
		// Recursive CTEs look like this:
		//     WITH RECURSIVE cte AS (
		//       SELECT * FROM x  <-- inner scope
		//       UNION ALL
		//       SELECT * FROM cte  <-- outer scope
		//     )
		cte := innerScope.Expression.Parent()
		node := outerScope.Expression.Parent()

		for node != nil {
			if node == cte {
				return true
			}
			node = node.Parent()
		}
		return false
	}

	if !outerScope.Expression.Is(exp.Select) || selectIsStarExpr(outerScope.Expression) {
		return false
	}
	if !innerSelect.Is(exp.Select) {
		return false
	}
	for _, arg := range unmergableArgs {
		if truthy(innerSelect.Get(arg)) {
			return false
		}
	}
	if innerSelect.GetExpr("from_") == nil {
		return false
	}
	if len(outerScope.Pivots()) > 0 {
		return false
	}
	for _, e := range innerSelect.Expressions() {
		if e.Find(exp.AggFunc, exp.Select, exp.Explode) != nil {
			return false
		}
	}
	if leaveTablesIsolated && len(outerScope.SelectedSources()) > 1 {
		return false
	}
	if fromOrJoin.Is(exp.Join) && truthy(innerSelect.Get("joins")) {
		return false
	}
	if fromOrJoin.Is(exp.Join) && innerSelect.GetExpr("where") != nil {
		if side := joinSide(fromOrJoin); side == "FULL" || side == "LEFT" || side == "RIGHT" {
			return false
		}
	}
	if fromOrJoin.Is(exp.From) && innerSelect.GetExpr("where") != nil {
		for _, j := range exp.ExprList(outerScope.Expression.GetList("joins")) {
			if side := joinSide(j); side == "FULL" || side == "RIGHT" {
				return false
			}
		}
	}
	if outerSelectJoinsOnInnerSelectJoin() {
		return false
	}
	if isAWindowExpressionInUnmergableOperation() {
		return false
	}
	if isRecursive() {
		return false
	}
	if innerSelect.GetExpr("order") != nil && outerScope.IsUnion() {
		return false
	}
	if seqGetExpr(innerSelect.Expressions(), 0).Is(exp.QueryTransform) {
		return false
	}
	return true
}

// renameInnerSources mirrors merge_subqueries._rename_inner_sources: renames
// any sources in the inner query that conflict with names in the outer query.
func renameInnerSources(outerScope, innerScope *Scope, alias string) {
	innerTaken := map[string]bool{}
	for _, name := range innerScope.SelectedSourceNames() {
		innerTaken[name] = true
	}
	taken := map[string]bool{}
	var conflicts []string
	for _, name := range outerScope.SelectedSourceNames() {
		taken[name] = true
		if innerTaken[name] && name != alias {
			conflicts = append(conflicts, name)
		}
	}
	for name := range innerTaken {
		taken[name] = true
	}
	sort.Strings(conflicts)

	for _, conflict := range conflicts {
		newName := findNewNameInSet(taken, conflict)

		node := innerScope.SelectedSources()[conflict].Node
		newAlias := exp.ToIdentifier(newName, nil)

		if node.Is(exp.Table) && node.Alias() != "" {
			node.Set("alias", exp.New(exp.TableAlias, "this", newAlias))
		} else if node.Is(exp.Table) {
			node.Replace(aliasExpr(node, newName, false))
		} else if node.Parent().Is(exp.Subquery) {
			node.Parent().Set("alias", exp.New(exp.TableAlias, "this", newAlias))
		}

		for _, column := range innerScope.SourceColumns(conflict) {
			column.Set("table", exp.ToIdentifier(newName, nil))
		}

		innerScope.RenameSource(conflict, newName)
		taken[newName] = true
	}
}

// mergeFrom mirrors merge_subqueries._merge_from: merge the FROM clause of
// the inner query into the outer query.
func mergeFrom(outerScope, innerScope *Scope, nodeToReplace *exp.Expression, alias string) {
	newSubquery := innerScope.Expression.GetExpr("from_").This()
	newSubquery.Set("joins", nodeToReplace.Get("joins"))
	nodeToReplaceAliasOrName := nodeToReplace.AliasOrName()
	nodeToReplace.Replace(newSubquery)
	for _, joinHint := range outerScope.JoinHints() {
		for _, table := range joinHint.FindAll(exp.Table) {
			if table.AliasOrName() == nodeToReplaceAliasOrName {
				table.Set("this", exp.ToIdentifier(newSubquery.AliasOrName(), nil))
			}
		}
	}
	outerScope.RemoveSource(alias)
	if source, ok := innerScope.Sources.Get(newSubquery.AliasOrName()); ok {
		outerScope.AddSource(newSubquery.AliasOrName(), source)
	}
}

// mergeJoins mirrors merge_subqueries._merge_joins: merge JOIN clauses of the
// inner query into the outer query.
func mergeJoins(outerScope, innerScope *Scope, fromOrJoin *exp.Expression) {
	var newJoins []*exp.Expression

	for _, join := range exp.ExprList(innerScope.Expression.GetList("joins")) {
		newJoins = append(newJoins, join)
		if source, ok := innerScope.Sources.Get(aliasOrName(join)); ok {
			outerScope.AddSource(aliasOrName(join), source)
		}
	}

	if len(newJoins) > 0 {
		outerJoins := exp.ExprList(outerScope.Expression.GetList("joins"))

		// Maintain the join order
		position := 0
		if fromOrJoin.Is(exp.Join) {
			for i, j := range outerJoins {
				if j == fromOrJoin {
					position = i + 1
					break
				}
			}
		}
		merged := append([]*exp.Expression{}, outerJoins[:position]...)
		merged = append(merged, newJoins...)
		merged = append(merged, outerJoins[position:]...)

		outerScope.Expression.Set("joins", exp.ToList(merged))
	}
}

// mergeExpressions mirrors merge_subqueries._merge_expressions: merge
// projections of the inner query into the outer query.
func mergeExpressions(outerScope, innerScope *Scope, alias string) {
	// Collect all columns that reference the alias of the inner query
	outerColumns := map[string][]*exp.Expression{}
	for _, column := range outerScope.Columns() {
		if column.Text("table") == alias {
			outerColumns[exprName(column)] = append(outerColumns[exprName(column)], column)
		}
	}

	// Replace columns with the projection expression in the inner query
	for _, projection := range innerScope.Expression.Expressions() {
		projectionName := aliasOrName(projection)
		if projectionName == "" {
			continue
		}
		columnsToReplace := outerColumns[projectionName]
		if len(columnsToReplace) == 0 {
			continue
		}

		expression := projection.Unalias()
		mustWrapExpression := !expression.Is(safeToReplaceUnwrapped...)

		isNumber := expression.IsNumber()
		last := len(columnsToReplace) - 1

		for i, column := range columnsToReplace {
			parent := column.Parent()

			// Ensures that we don't merge literal numbers in GROUP BY as they have
			// positional context, e.g. don't transform
			// `SELECT a FROM (SELECT 6 AS a) GROUP BY a` to `SELECT 6 AS a GROUP BY 6`
			if isNumber && parent.Is(exp.Group) {
				column.Replace(exp.ToIdentifier(exprName(column), nil))
				continue
			}

			// Ensures we don't alter the intended operator precedence if there's
			// additional context surrounding the outer expression (i.e. it's not a
			// simple projection).
			if parent.Is(exp.Unary, exp.Binary) && mustWrapExpression {
				expression = oParen(expression, false)
			}

			// make sure we do not accidentally change the name of the column
			replacement := expression
			if parent.Is(exp.Select) && exprName(column) != exprName(expression) {
				replacement = aliasExpr(expression, exprName(column), false)
				expression = replacement
			}

			if i < last {
				column.Replace(replacement.Copy())
			} else {
				column.Replace(replacement)
			}
		}
	}
}

// mergeWhere mirrors merge_subqueries._merge_where: merge the WHERE clause of
// the inner query into the outer query.
func mergeWhere(outerScope, innerScope *Scope, fromOrJoin *exp.Expression) {
	where := innerScope.Expression.GetExpr("where")
	if where == nil || where.This() == nil {
		return
	}

	expression := outerScope.Expression

	if fromOrJoin.Is(exp.Join) {
		// Merge predicates from an outer join to the ON clause if it only has
		// columns that are already joined
		sources := map[string]bool{}
		if from := expression.GetExpr("from_"); from != nil {
			sources[aliasOrName(from)] = true
		}

		for _, join := range exp.ExprList(expression.GetList("joins")) {
			source := aliasOrName(join)
			sources[source] = true
			if source == aliasOrName(fromOrJoin) {
				break
			}
		}

		isSubset := true
		for table := range columnTableNames(where.This(), "") {
			if !sources[table] {
				isSubset = false
				break
			}
		}
		if isSubset {
			joinOn(fromOrJoin, true, where.This())
			return
		}
	}

	selWhere(expression, where.This())
}

// mergeOrder mirrors merge_subqueries._merge_order: merge the ORDER clause of
// the inner query into the outer query.
func mergeOrder(outerScope, innerScope *Scope) {
	innerOrder := innerScope.Expression.GetExpr("order")
	if innerOrder == nil {
		return
	}

	for _, arg := range []string{"group", "distinct", "having", "order"} {
		if truthy(outerScope.Expression.Get(arg)) {
			return
		}
	}
	if len(outerScope.SelectedSources()) != 1 {
		return
	}
	for _, e := range outerScope.Expression.Expressions() {
		if e.Find(exp.AggFunc) != nil {
			return
		}
	}

	outerScope.Expression.Set("order", innerOrder)
}

// mergeHints mirrors merge_subqueries._merge_hints.
func mergeHints(outerScope, innerScope *Scope) {
	innerScopeHint := innerScope.Expression.GetExpr("hint")
	if innerScopeHint == nil {
		return
	}
	outerScopeHint := outerScope.Expression.GetExpr("hint")
	if outerScopeHint != nil {
		for _, hintExpression := range innerScopeHint.Expressions() {
			outerScopeHint.Append("expressions", hintExpression)
		}
	} else {
		outerScope.Expression.Set("hint", innerScopeHint)
	}
}

// popCTE mirrors merge_subqueries._pop_cte: remove the CTE from the AST.
func popCTE(innerScope *Scope) {
	cte := innerScope.Expression.Parent()
	if cte == nil {
		return
	}
	with := cte.Parent()
	if with == nil {
		return
	}
	if len(with.Expressions()) == 1 {
		with.Pop()
	} else {
		cte.Pop()
	}
}
