// Port of Python sqlglot/optimizer/optimize_joins.py.
package optimizer

import (
	"sort"

	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// joinAttrs mirrors optimize_joins.JOIN_ATTRS.
var joinAttrs = []string{"on", "side", "kind", "using", "method"}

// OptimizeJoins mirrors optimize_joins.optimize_joins: removes cross joins if
// possible and reorders joins based on predicate dependencies.
func OptimizeJoins(expression *exp.Expression) (result *exp.Expression, err error) {
	defer catchOptimizeError(&err)

	for _, selectExpr := range expression.FindAll(exp.Select) {
		joins := exp.ExprList(selectExpr.GetList("joins"))

		if !isReorderable(joins) {
			continue
		}

		references := map[string][]*exp.Expression{}
		type crossJoin struct {
			name string
			join *exp.Expression
		}
		var crossJoins []crossJoin

		for _, join := range joins {
			tables := otherTableNames(join)

			if len(tables) > 0 {
				for _, table := range sortedKeys(tables) {
					references[table] = append(references[table], join)
				}
			} else {
				crossJoins = append(crossJoins, crossJoin{aliasOrName(join), join})
			}
		}

		for _, cj := range crossJoins {
			name, join := cj.name, cj.join
			for _, dep := range references[name] {
				on := dep.GetExpr("on")

				if on != nil && on.Is(exp.Connector) {
					if len(otherTableNames(dep)) < 2 {
						continue
					}

					operator := on.Kind()
					for _, predicate := range on.Flatten(true) {
						if columnTableNames(predicate, "")[name] {
							predicate.Replace(exp.NewTrue())
							combined := oCombine(operator, false, join.GetExpr("on"), predicate)
							joinOn(join, false, combined)
						}
					}
				}
			}
		}
	}

	expression = reorderJoins(expression)
	expression = optimizeJoinsNormalize(expression)
	return expression, nil
}

// reorderJoins mirrors optimize_joins.reorder_joins: reorder joins by
// topological sort order based on predicate references.
func reorderJoins(expression *exp.Expression) *exp.Expression {
	for _, from := range expression.FindAll(exp.From) {
		parent := from.Parent()
		if parent == nil {
			panic(&OptimizeError{Message: "FROM clause without parent expression"})
		}
		joins := exp.ExprList(parent.GetList("joins"))

		if !isReorderable(joins) {
			continue
		}

		joinsByName := map[string]*exp.Expression{}
		dag := map[string]map[string]bool{}
		for _, join := range joins {
			name := aliasOrName(join)
			joinsByName[name] = join
			dag[name] = otherTableNames(join)
		}

		var ordered []any
		fromName := aliasOrName(from)
		for _, name := range tsortStrings(dag) {
			if name != fromName {
				if join, ok := joinsByName[name]; ok {
					ordered = append(ordered, join)
				}
			}
		}
		parent.Set("joins", ordered)
	}
	return expression
}

// optimizeJoinsNormalize mirrors optimize_joins.normalize: remove INNER and
// OUTER from joins as they are optional.
func optimizeJoinsNormalize(expression *exp.Expression) *exp.Expression {
	for _, join := range expression.FindAll(exp.Join) {
		hasAttr := false
		for _, k := range joinAttrs {
			if truthy(join.Get(k)) {
				hasAttr = true
				break
			}
		}
		if !hasAttr {
			join.Set("kind", "CROSS")
		}

		if joinKind(join) == "CROSS" {
			join.Set("on", nil)
		} else {
			if kind := joinKind(join); kind == "INNER" || kind == "OUTER" {
				join.Set("kind", nil)
			}

			if join.GetExpr("on") == nil && len(join.GetList("using")) == 0 {
				join.Set("on", exp.NewTrue())
			}
		}
	}
	return expression
}

// otherTableNames mirrors optimize_joins.other_table_names.
func otherTableNames(join *exp.Expression) map[string]bool {
	on := join.GetExpr("on")
	if on == nil {
		return nil
	}
	return columnTableNames(on, aliasOrName(join))
}

// isReorderable mirrors optimize_joins._is_reorderable: joins with a side
// (LEFT, RIGHT, FULL) cannot be reordered easily.
func isReorderable(joins []*exp.Expression) bool {
	for _, join := range joins {
		if joinSide(join) != "" {
			return false
		}
	}
	return true
}

// sortedKeys returns the keys of a string-set in sorted order (used where
// Python iterates a set whose order does not affect the result).
func sortedKeys(set map[string]bool) []string {
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
