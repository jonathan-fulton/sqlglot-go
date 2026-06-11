// Port of Python sqlglot/optimizer/eliminate_ctes.py.
package optimizer

import (
	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// EliminateCTEs mirrors eliminate_ctes.eliminate_ctes: remove unused CTEs
// from an expression.
func EliminateCTEs(expression *exp.Expression) (result *exp.Expression, err error) {
	defer catchOptimizeError(&err)

	root := BuildScope(expression)

	if root != nil {
		refCount := root.RefCount()

		// Traverse the scope tree in reverse so we can remove chains of unused CTEs
		scopes := root.Traverse()
		for i := len(scopes) - 1; i >= 0; i-- {
			scope := scopes[i]
			if scope.IsCTE() {
				count := refCount[scope]
				if count <= 0 {
					cteNode := scope.Expression.Parent()
					if cteNode == nil {
						continue
					}
					withNode := cteNode.Parent()
					cteNode.Pop()

					// Pop the entire WITH clause if this is the last CTE
					if withNode != nil && len(withNode.Expressions()) <= 0 {
						withNode.Pop()
					}

					// Decrement the ref count for all sources this CTE selects from
					for _, name := range scope.SelectedSourceNames() {
						selected := scope.SelectedSources()[name]
						if selected.Source.IsScope() {
							refCount[selected.Source.Scope]--
						}
					}
				}
			}
		}
	}

	return expression, nil
}
