// Port of Python sqlglot/optimizer/pushdown_predicates.py.
package optimizer

import (
	"sort"

	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// prestoLike holds dialects that are (subclasses of) Presto or Athena in
// Python: presto, trino (Trino subclasses Presto), athena and dune (Trino
// subclasses).
var prestoLike = map[string]bool{
	"presto": true,
	"trino":  true,
	"athena": true,
	"dune":   true,
}

// PushdownPredicates mirrors pushdown_predicates.pushdown_predicates: rewrite
// the AST to pushdown predicates into FROMs and JOINs.
func PushdownPredicates(expression *exp.Expression, dialectName string) (result *exp.Expression, err error) {
	defer catchOptimizeError(&err)

	root := BuildScope(expression)

	d, err := getDialect(dialectName)
	if err != nil {
		return nil, err
	}
	unnestRequiresCrossJoin := prestoLike[d.name]

	// Matches simplify(condition, dialect=dialect) in the Python rule.
	simplifier, err := NewSimplifier(dialectName, true)
	if err != nil {
		return nil, err
	}

	if root != nil {
		scopeRefCount := root.RefCount()

		scopes := root.Traverse()
		for i := len(scopes) - 1; i >= 0; i-- {
			scope := scopes[i]
			selectExpr := scope.Expression
			where := selectExpr.GetExpr("where")
			joins := exp.ExprList(selectExpr.GetList("joins"))
			if where != nil {
				selectedSources := scope.SelectedSources()
				selectedOrder := scope.SelectedSourceNames()
				joinIndex := map[string]int{}
				for j, join := range joins {
					joinIndex[aliasOrName(join)] = j
				}

				// a right join can only push down to itself and not the source FROM table
				// presto, trino and athena don't support inner joins where the RHS is an
				// UNNEST expression
				pushdownAllowed := true
				for _, k := range selectedOrder {
					node := selectedSources[k].Node
					parent := node.FindAncestor(exp.Join, exp.From)
					if parent.Is(exp.Join) {
						if joinSide(parent) == "RIGHT" {
							selectedSources = map[string]SelectedSource{k: selectedSources[k]}
							selectedOrder = []string{k}
							break
						}
						if node.Is(exp.Unnest) && unnestRequiresCrossJoin {
							pushdownAllowed = false
							break
						}
					}
				}

				if pushdownAllowed {
					pushdown(where.This(), selectedSources, scopeRefCount, simplifier, joinIndex)
				}
			}

			// joins should only pushdown into itself, not to other joins
			// so we limit the selected sources to only itself
			for _, join := range joins {
				name := aliasOrName(join)
				if selected, ok := scope.SelectedSources()[name]; ok {
					pushdown(
						join.GetExpr("on"),
						map[string]SelectedSource{name: selected},
						scopeRefCount,
						simplifier,
						nil,
					)
				}
			}
		}
	}

	return expression, nil
}

// pushdown mirrors pushdown_predicates.pushdown.
func pushdown(
	condition *exp.Expression,
	sources map[string]SelectedSource,
	scopeRefCount map[any]int,
	simplifier *Simplifier,
	joinIndex map[string]int,
) {
	if condition == nil {
		return
	}

	condition = condition.Replace(simplifier.Simplify(condition, false, false))
	cnfLike := Normalized(condition, false) || !Normalized(condition, true)

	var predicates []*exp.Expression
	if (cnfLike && condition.Is(exp.And)) || (!cnfLike && condition.Is(exp.Or)) {
		predicates = condition.Flatten(true)
	} else {
		predicates = []*exp.Expression{condition}
	}

	if cnfLike {
		pushdownCNF(predicates, sources, scopeRefCount, joinIndex)
	} else {
		pushdownDNF(predicates, sources, scopeRefCount, joinIndex)
	}
}

// pushdownCNF mirrors pushdown_predicates.pushdown_cnf: if the predicates are
// in CNF-like form, we can simply replace each block in the parent.
func pushdownCNF(
	predicates []*exp.Expression,
	sources map[string]SelectedSource,
	scopeRefCount map[any]int,
	joinIndex map[string]int,
) {
	for _, predicate := range predicates {
		nodeNames, nodes := nodesForPredicate(predicate, sources, scopeRefCount)
		for _, name := range nodeNames {
			node := nodes[name]
			if node.Is(exp.Join) {
				joinName := aliasOrName(node)
				predicateTables := columnTableNames(predicate, joinName)

				if len(joinIndex) > 0 {
					// Don't push the predicate if it references tables that appear in later joins
					thisIndex := joinIndex[joinName]
					all := true
					for table := range predicateTables {
						index, ok := joinIndex[table]
						if !ok {
							index = -1
						}
						if index >= thisIndex {
							all = false
							break
						}
					}
					if all {
						predicate.Replace(exp.NewTrue())
						joinOn(node, true, predicate)
						break
					}
				}
			}
			if node.Is(exp.Select) {
				predicate.Replace(exp.NewTrue())
				innerPredicate := replaceAliases(node, predicate)
				if FindInScope(innerPredicate, exp.AggFunc) != nil {
					selHaving(node, innerPredicate)
				} else {
					selWhere(node, innerPredicate)
				}
			}
		}
	}
}

// pushdownDNF mirrors pushdown_predicates.pushdown_dnf: if the predicates are
// in DNF form, we can only push down conditions that are in all blocks.
// Additionally, we can't remove predicates from their original form.
func pushdownDNF(
	predicates []*exp.Expression,
	sources map[string]SelectedSource,
	scopeRefCount map[any]int,
	joinIndex map[string]int,
) {
	// find all the tables that can be pushed down to: those referenced in all
	// blocks of the DNF. (a.x AND b.x) OR (a.y AND c.y) -- only table a.
	pushdownTables := map[string]bool{}

	for _, a := range predicates {
		aTables := columnTableNames(a, "")

		for _, b := range predicates {
			bTables := columnTableNames(b, "")
			for table := range aTables {
				if !bTables[table] {
					delete(aTables, table)
				}
			}
		}

		for table := range aTables {
			pushdownTables[table] = true
		}
	}

	conditions := map[string]*exp.Expression{}

	// pushdown all predicates to their respective nodes
	sortedTables := make([]string, 0, len(pushdownTables))
	for table := range pushdownTables {
		sortedTables = append(sortedTables, table)
	}
	sort.Strings(sortedTables)

	for _, table := range sortedTables {
		var nodeNames []string
		var nodes map[string]*exp.Expression
		for _, predicate := range predicates {
			nodeNames, nodes = nodesForPredicate(predicate, sources, scopeRefCount)

			if _, ok := nodes[table]; !ok {
				continue
			}

			if existing, ok := conditions[table]; ok {
				conditions[table] = oOr(true, existing, predicate)
			} else {
				conditions[table] = predicate
			}
		}

		for _, name := range nodeNames {
			node := nodes[name]
			predicate, ok := conditions[name]
			if !ok {
				continue
			}

			if node.Is(exp.Join) {
				if len(joinIndex) > 0 {
					thisIndex := joinIndex[name]
					predicateTables := columnTableNames(predicate, name)
					all := true
					for t := range predicateTables {
						index, ok := joinIndex[t]
						if !ok {
							index = -1
						}
						if index >= thisIndex {
							all = false
							break
						}
					}
					if !all {
						continue
					}
				}
				joinOn(node, true, predicate)
			} else if node.Is(exp.Select) {
				innerPredicate := replaceAliases(node, predicate)
				if FindInScope(innerPredicate, exp.AggFunc) != nil {
					selHaving(node, innerPredicate)
				} else {
					selWhere(node, innerPredicate)
				}
			}
		}
	}
}

// nodesForPredicate mirrors pushdown_predicates.nodes_for_predicate. It
// returns the table names in insertion (sorted) order plus the name->node
// mapping, standing in for Python's insertion-ordered dict.
func nodesForPredicate(
	predicate *exp.Expression,
	sources map[string]SelectedSource,
	scopeRefCount map[any]int,
) ([]string, map[string]*exp.Expression) {
	var names []string
	nodes := map[string]*exp.Expression{}
	tables := columnTableNames(predicate, "")
	whereCondition := predicate.FindAncestor(exp.Join, exp.Where).Is(exp.Where)

	sortedTables := make([]string, 0, len(tables))
	for table := range tables {
		sortedTables = append(sortedTables, table)
	}
	sort.Strings(sortedTables)

	for _, table := range sortedTables {
		selected, ok := sources[table]
		var node *exp.Expression
		var source Source
		if ok {
			node = selected.Node
			source = selected.Source
		}

		// if the predicate is in a where statement we can try to push it down
		// we want to find the root join or from statement
		if node != nil && whereCondition {
			node = node.FindAncestor(exp.Join, exp.From)
		}

		// a node can reference a CTE which should be pushed down
		if node.Is(exp.From) && source.IsScope() {
			parentScope := source.Scope.Parent
			if parentScope == nil {
				panic(&OptimizeError{Message: "Source node has no parent"})
			}
			if with := parentScope.Expression.GetExpr("with_"); with != nil && with.GetBool("recursive") {
				return nil, map[string]*exp.Expression{}
			}
			node = source.Scope.Expression
		}

		if node.Is(exp.Join) {
			if side := joinSide(node); side != "" && side != "RIGHT" {
				return nil, map[string]*exp.Expression{}
			}
			if _, seen := nodes[table]; !seen {
				names = append(names, table)
			}
			nodes[table] = node
		} else if node.Is(exp.Select) && len(tables) == 1 {
			// We can't push down window expressions
			hasWindowExpression := false
			for _, sel := range exprSelects(node) {
				if sel.Find(exp.Window) != nil {
					hasWindowExpression = true
					break
				}
			}
			// we can't push down predicates to select statements if they are
			// referenced in multiple places.
			if node.GetExpr("group") == nil && scopeRefCount[source.Key()] < 2 && !hasWindowExpression {
				if _, seen := nodes[table]; !seen {
					names = append(names, table)
				}
				nodes[table] = node
			}
		}
	}
	return names, nodes
}

// replaceAliases mirrors pushdown_predicates.replace_aliases.
func replaceAliases(source, predicate *exp.Expression) *exp.Expression {
	aliases := map[string]*exp.Expression{}

	for _, sel := range exprSelects(source) {
		if sel.Is(exp.Alias) {
			aliases[sel.Alias()] = sel.This()
		} else {
			aliases[exprName(sel)] = sel
		}
	}

	return predicate.Transform(func(column *exp.Expression) *exp.Expression {
		if column.Is(exp.Column) {
			if replacement, ok := aliases[exprName(column)]; ok {
				return replacement.Copy()
			}
		}
		return column
	}, true)
}
