// Port of Python sqlglot/optimizer/eliminate_subqueries.py.
package optimizer

import (
	"fmt"

	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// EliminateSubqueries mirrors eliminate_subqueries.eliminate_subqueries:
// rewrite derived tables as CTEs, deduplicating if possible.
func EliminateSubqueries(expression *exp.Expression) (result *exp.Expression, err error) {
	defer catchOptimizeError(&err)
	return eliminateSubqueries(expression), nil
}

func eliminateSubqueries(expression *exp.Expression) *exp.Expression {
	if expression.Is(exp.Subquery) {
		// It's possible to have subqueries at the root, e.g. (SELECT * FROM x) LIMIT 1
		eliminateSubqueries(expression.This())
		return expression
	}

	root := BuildScope(expression)

	if root == nil {
		return expression
	}

	// Map of alias->bool: all aliases that are already used in the expression.
	// We don't want to create new CTEs that conflict with these names.
	taken := map[string]bool{}

	// All CTE aliases in the root scope are taken
	for _, scope := range root.CTEScopes {
		if parent := scope.Expression.Parent(); parent != nil {
			taken[parent.Alias()] = true
		}
	}

	// All table names are taken
	for _, scope := range root.Traverse() {
		for _, name := range scope.Sources.Names() {
			source, _ := scope.Sources.Get(name)
			if !source.IsScope() && source.Table != nil {
				taken[source.Table.Name()] = true
			}
		}
	}

	// Map of expression-hash->alias: existing CTEs in the root expression,
	// used for deduplication.
	existingCTEs := map[string]string{}

	var recursive bool
	if with := root.Expression.GetExpr("with_"); with != nil {
		recursive = with.GetBool("recursive")
		for _, cte := range with.Expressions() {
			existingCTEs[exprKey(cte.This())] = cte.Alias()
		}
	}
	var newCTEs []any

	// We're adding more CTEs, but we want to maintain the DAG order.
	// Derived tables within an existing CTE need to come before the existing CTE.
	for _, cteScope := range root.CTEScopes {
		// Append all the new CTEs from this existing CTE
		for _, scope := range cteScope.Traverse() {
			if scope == cteScope {
				// Don't try to eliminate this CTE itself
				continue
			}
			if newCTE := esEliminate(scope, existingCTEs, taken); newCTE != nil {
				newCTEs = append(newCTEs, newCTE)
			}
		}

		// Append the existing CTE itself
		if cteParent := cteScope.Expression.Parent(); cteParent != nil {
			newCTEs = append(newCTEs, cteParent)
		}
	}

	// Now append the rest
	var chain []*Scope
	chain = append(chain, root.UnionScopes...)
	chain = append(chain, root.SubqueryScopes...)
	chain = append(chain, root.TableScopes...)
	for _, scope := range chain {
		for _, childScope := range scope.Traverse() {
			if newCTE := esEliminate(childScope, existingCTEs, taken); newCTE != nil {
				newCTEs = append(newCTEs, newCTE)
			}
		}
	}

	if len(newCTEs) > 0 {
		query := expression
		if expression.Is(exp.DDL) {
			query = expression.Expr()
		}
		with := exp.New(exp.With, "expressions", newCTEs)
		if recursive {
			with.Set("recursive", true)
		}
		query.Set("with_", with)
	}

	return expression
}

// esEliminate mirrors eliminate_subqueries._eliminate.
func esEliminate(scope *Scope, existingCTEs map[string]string, taken map[string]bool) *exp.Expression {
	if scope.IsDerivedTable() {
		return esEliminateDerivedTable(scope, existingCTEs, taken)
	}

	if scope.IsCTE() {
		return esEliminateCTE(scope, existingCTEs, taken)
	}

	return nil
}

// esEliminateDerivedTable mirrors eliminate_subqueries._eliminate_derived_table.
func esEliminateDerivedTable(scope *Scope, existingCTEs map[string]string, taken map[string]bool) *exp.Expression {
	// This makes sure that we don't:
	// - drop the "pivot" arg from a pivoted subquery
	// - eliminate a lateral correlated subquery
	parentScope := scope.Parent
	if parentScope == nil || len(parentScope.Pivots()) > 0 || parentScope.Expression.Is(exp.Lateral) {
		return nil
	}

	exprParent := scope.Expression.Parent()
	if exprParent == nil || !exprParent.Is(exp.Subquery) {
		return nil
	}

	// Get rid of redundant exp.Subquery expressions, i.e. those that are just used as wrappers
	toReplace := subqueryUnwrap(exprParent)
	name, cte := esNewCTE(scope, existingCTEs, taken)
	tableAliasName := toReplace.Alias()
	if tableAliasName == "" {
		tableAliasName = name
	}
	table := aliasExpr(ruleTable(name), tableAliasName, false)
	table.Set("joins", toReplace.Get("joins"))

	toReplace.Replace(table)

	return cte
}

// esEliminateCTE mirrors eliminate_subqueries._eliminate_cte.
func esEliminateCTE(scope *Scope, existingCTEs map[string]string, taken map[string]bool) *exp.Expression {
	parent := scope.Expression.Parent()
	if parent == nil {
		return nil
	}
	name, cte := esNewCTE(scope, existingCTEs, taken)

	with := parent.Parent()
	parent.Pop()
	if with != nil && len(with.Expressions()) == 0 {
		with.Pop()
	}

	// Rename references to this CTE
	if scope.Parent == nil {
		return cte
	}
	for _, childScope := range scope.Parent.Traverse() {
		for _, sourceName := range childScope.SelectedSourceNames() {
			selected := childScope.SelectedSources()[sourceName]
			if selected.Source.IsScope() && selected.Source.Scope == scope {
				table := selected.Node
				newTable := aliasExpr(ruleTable(name), table.AliasOrName(), false)
				table.Replace(newTable)
			}
		}
	}

	return cte
}

// esNewCTE mirrors eliminate_subqueries._new_cte: returns (name, cte) where
// name is a new name for this CTE in the root scope and cte is a new CTE
// instance (nil if this CTE duplicates an existing one).
func esNewCTE(scope *Scope, existingCTEs map[string]string, taken map[string]bool) (string, *exp.Expression) {
	duplicateCTEAlias := existingCTEs[exprKey(scope.Expression)]
	parent := scope.Expression.Parent()
	name := ""
	if parent != nil {
		name = parent.Alias()
	}

	if name == "" {
		name = findNewNameInSet(taken, "cte")
	}

	if duplicateCTEAlias != "" {
		name = duplicateCTEAlias
	} else if taken[name] {
		name = findNewNameInSet(taken, name)
	}

	taken[name] = true

	if duplicateCTEAlias == "" {
		existingCTEs[exprKey(scope.Expression)] = name
		cte := exp.New(exp.CTE,
			"this", scope.Expression,
			"alias", exp.New(exp.TableAlias, "this", exp.ToIdentifier(name, nil)),
		)
		return name, cte
	}
	return name, nil
}

// findNewNameInSet mirrors helper.find_new_name for set-shaped taken
// collections.
func findNewNameInSet(taken map[string]bool, base string) string {
	if !taken[base] {
		return base
	}
	i := 2
	name := fmt.Sprintf("%s_%d", base, i)
	for taken[name] {
		i++
		name = fmt.Sprintf("%s_%d", base, i)
	}
	return name
}
