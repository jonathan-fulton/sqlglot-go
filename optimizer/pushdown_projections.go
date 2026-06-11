// Port of Python sqlglot/optimizer/pushdown_projections.py.
package optimizer

import (
	"sort"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/schema"
)

// selectAll is the sentinel value meaning an outer query selects ALL columns
// (Python's SELECT_ALL object).
const selectAll = "\x00SELECT_ALL\x00"

// setReturningFunctions mirrors pushdown_projections.SET_RETURNING_FUNCTIONS.
// Posexplode and the *Outer variants are subclasses of Explode, so matching
// Explode covers them too.
var setReturningFunctions = []exp.Kind{exp.Explode, exp.Inline, exp.Unnest}

// defaultSelection mirrors pushdown_projections.default_selection.
func defaultSelection(isAgg bool) *exp.Expression {
	var this *exp.Expression
	if isAgg {
		this = exp.New(exp.Max, "this", numberLiteral(1))
	} else {
		this = numberLiteral(1)
	}
	return exp.New(exp.Alias, "this", this, "alias", exp.ToIdentifier("_", nil))
}

// PushdownProjections mirrors pushdown_projections.pushdown_projections:
// rewrite the AST to remove unused column projections.
func PushdownProjections(expression *exp.Expression, schemaArg any, removeUnusedSelections bool, dialectName string) (result *exp.Expression, err error) {
	defer catchOptimizeError(&err)

	// Map of Scope to all columns being selected by outer queries.
	sch, err := schema.EnsureSchema(schemaArg, dialectName)
	if err != nil {
		return nil, err
	}
	d, err := getDialect(dialectName)
	if err != nil {
		return nil, err
	}

	sourceColumnAliasCount := map[any]int{}
	referencedColumns := map[*Scope]map[string]bool{}

	// We build the scope tree (which is traversed in DFS postorder), then
	// iterate over the result in reverse order. This should ensure that the set
	// of selected columns for a particular scope is completely built by the
	// time we get to it.
	scopes := TraverseScope(expression)
	for i := len(scopes) - 1; i >= 0; i-- {
		scope := scopes[i]
		parentSelections, ok := referencedColumns[scope]
		if !ok {
			parentSelections = map[string]bool{selectAll: true}
		}
		aliasCount := sourceColumnAliasCount[scope]

		// We can't remove columns SELECT DISTINCT nor UNION DISTINCT.
		if truthy(scope.Expression.Get("distinct")) {
			parentSelections = map[string]bool{selectAll: true}
		}

		if scope.Expression.Is(exp.SetOperation) {
			setOp := scope.Expression
			if setOp.Text("kind") != "" || setOp.Text("side") != "" {
				// Do not optimize this set operation if it's using the BigQuery
				// specific kind / side syntax (e.g INNER UNION ALL BY NAME) which
				// changes the semantics of the operation
				continue
			}

			left, right := scope.UnionScopes[0], scope.UnionScopes[1]
			le := left.Expression
			re := right.Expression

			if !le.Is(exp.Selectable) || !re.Is(exp.Selectable) {
				continue
			}

			leSelects := exprSelects(le)
			reSelects := exprSelects(re)
			if len(leSelects) != len(reSelects) {
				return nil, &OptimizeError{Message: "Invalid set operation due to column mismatch."}
			}

			referencedColumns[left] = parentSelections

			if selectIsStarExpr(re) {
				referencedColumns[right] = parentSelections
			} else if !selectIsStarExpr(le) {
				if truthy(scope.Expression.Get("by_name")) {
					referencedColumns[right] = referencedColumns[left]
				} else {
					rightSelections := map[string]bool{}
					for j, sel := range leSelects {
						if parentSelections[selectAll] || parentSelections[aliasOrName(sel)] {
							rightSelections[aliasOrName(reSelects[j])] = true
						}
					}
					referencedColumns[right] = rightSelections
				}
			}
		}

		if scope.Expression.Is(exp.Select) {
			if removeUnusedSelections {
				removeUnusedSelectionsFn(scope, parentSelections, sch, aliasCount, d)
			}

			if scope.ScansAllSubscopeColumns() {
				continue
			}

			// Group columns by source name
			selects := map[string]map[string]bool{}
			for _, col := range scope.Columns() {
				tableName := col.Text("table")
				colName := exprName(col)
				if selects[tableName] == nil {
					selects[tableName] = map[string]bool{}
				}
				selects[tableName][colName] = true
			}

			// Push the selected columns down to the next scope
			for _, name := range scope.SelectedSourceNames() {
				selected := scope.SelectedSources()[name]
				node, source := selected.Node, selected.Source
				if source.IsScope() && source.Scope.Expression.Is(exp.Selectable) {
					sel := seqGetExpr(exprSelects(source.Scope.Expression), 0)

					var columns map[string]bool
					if len(scope.Pivots()) > 0 || sel.Is(exp.QueryTransform) {
						columns = map[string]bool{selectAll: true}
					} else {
						columns = selects[name]
					}

					if referencedColumns[source.Scope] == nil {
						referencedColumns[source.Scope] = map[string]bool{}
					}
					for c := range columns {
						referencedColumns[source.Scope][c] = true
					}
				}

				columnAliases := aliasColumnNames(node)
				if len(columnAliases) > 0 {
					sourceColumnAliasCount[source.Key()] = len(columnAliases)
				}
			}
		}
	}

	return expression, nil
}

// removeUnusedSelectionsFn mirrors
// pushdown_projections._remove_unused_selections.
func removeUnusedSelectionsFn(scope *Scope, parentSelections map[string]bool, sch schema.Schema, aliasCount int, d *qualifyDialect) {
	order := scope.Expression.GetExpr("order")

	orderRefs := map[string]bool{}
	if order != nil {
		// Assume columns without a qualified table are references to output columns
		for _, c := range order.FindAll(exp.Column) {
			if c.Text("table") == "" {
				orderRefs[exprName(c)] = true
			}
		}
	}

	var newSelections []*exp.Expression
	removed := false
	star := false
	isAgg := false

	selectAllFlag := parentSelections[selectAll]

	for _, selection := range exprSelects(scope.Expression) {
		name := aliasOrName(selection)

		if selectAllFlag || parentSelections[name] || orderRefs[name] || aliasCount > 0 {
			newSelections = append(newSelections, selection)
			aliasCount--
		} else if selection.Find(setReturningFunctions...) != nil {
			// A set-returning function multiplies the rows of the whole query, so
			// this projection affects the cardinality of every output column and
			// must be kept even though it is otherwise unreferenced. It is not a
			// positional alias slot, so aliasCount is left untouched.
			newSelections = append(newSelections, selection)
		} else {
			if isStarNode(selection) {
				star = true
			}
			removed = true
		}

		if !isAgg && selection.Find(exp.AggFunc) != nil {
			isAgg = true
		}
	}

	if star {
		rslv := newResolver(scope, sch, d, true)
		names := map[string]bool{}
		for _, s := range newSelections {
			names[aliasOrName(s)] = true
		}

		sortedSelections := make([]string, 0, len(parentSelections))
		for name := range parentSelections {
			if name != selectAll {
				sortedSelections = append(sortedSelections, name)
			}
		}
		sort.Strings(sortedSelections)

		for _, name := range sortedSelections {
			if !names[name] {
				column := newColumn(name, rslv.getTable(name))
				newSelections = append(newSelections,
					exp.New(exp.Alias, "this", column, "alias", exp.ToIdentifier(name, nil)))
			}
		}
	}

	// If there are no remaining selections, just select a single constant
	if len(newSelections) == 0 {
		newSelections = append(newSelections, defaultSelection(isAgg))
	}

	selSelect(scope.Expression, false, newSelections...)

	if removed {
		scope.ClearCache()
	}
}

// selectIsStarExpr mirrors Query.is_star for the Select/SetOperation shapes
// pushdown_projections checks.
func selectIsStarExpr(e *exp.Expression) bool {
	switch {
	case e.Is(exp.Select):
		for _, s := range e.Expressions() {
			if isStarNode(s) {
				return true
			}
		}
		return false
	case e.Is(exp.SetOperation):
		return selectIsStarExpr(e.This().Unnest()) || selectIsStarExpr(e.Expr().Unnest())
	case e.Is(exp.Subquery):
		return selectIsStarExpr(e.This())
	}
	return false
}
