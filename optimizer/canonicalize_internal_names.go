// Port of Python sqlglot/optimizer/canonicalize_internal_names.py.
package optimizer

import (
	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// CanonicalizeInternalNames mirrors
// canonicalize_internal_names.canonicalize_internal_names: rewrite a query to
// a canonical structural form. Preserves data-contract names (base-table
// names and columns, top-level output aliases) and canonicalizes internal
// names (table aliases, CTE/subquery names, internal column aliases) to
// sequential _tN / _cN. Assumes the expression has already been processed by
// qualify (or equivalent).
func CanonicalizeInternalNames(expression *exp.Expression) (result *exp.Expression, err error) {
	defer catchOptimizeError(&err)

	// Top-level output scopes: their aliases are the query's data contract.
	// Regular UNION takes names from the left branch; UNION BY NAME takes names
	// from the union of all branches.
	outputScopeExprs := map[*exp.Expression]bool{}
	stack := []*exp.Expression{expression}
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if node.Is(exp.SetOperation) {
			stack = append(stack, node.This().Unnest())
			if truthy(node.Get("by_name")) {
				stack = append(stack, node.Expr().Unnest())
			}
		} else {
			outputScopeExprs[node] = true
		}
	}

	nextTable := nameSequence("_t")
	nextColumn := nameSequence("_c")

	canon := func(ident *exp.Expression, name string) {
		ident.Set("this", name)
		ident.Set("quoted", true)
	}

	scopeTable := map[any]string{}
	scopeOutputs := map[*exp.Expression]map[string]string{}

	// Shared across scopes so a Table referenced from multiple scopes
	// (LATERAL/UNNEST) gets consistent column names
	tableColumns := map[*exp.Expression]map[string]string{}

	for _, scope := range TraverseScope(expression) {
		scopeExpr := scope.Expression
		isOutputScope := outputScopeExprs[scopeExpr]

		columnsBySource := map[string][]*exp.Expression{}
		for _, col := range scope.Columns() {
			columnsBySource[col.Text("table")] = append(columnsBySource[col.Text("table")], col)
		}
		for _, tableCol := range scope.TableColumns() {
			columnsBySource[exprName(tableCol)] = append(columnsBySource[exprName(tableCol)], tableCol)
		}

		// tableMap: source name -> (source's canonical name, per-reference alias)
		type tableEntry struct {
			sourceCanon string
			refAlias    string
		}
		tableMap := map[string]tableEntry{}
		refCanonTaken := map[string]bool{}

		for _, sourceName := range scope.Sources.Names() {
			source, _ := scope.Sources.Get(sourceName)
			sourceCols := columnsBySource[sourceName]

			var aliasHolder *exp.Expression
			isBaseSource := !source.IsScope()

			var canonT string
			var childOutput map[string]string
			var nameMap map[string]string

			if isBaseSource {
				if source.Table == nil {
					continue
				}
				canonT = scopeTable[source.Table]
				if canonT == "" {
					canonT = nextTable()
					scopeTable[source.Table] = canonT
				}
				childOutput = map[string]string{}
				nameMap = tableColumns[source.Table]
				if nameMap == nil {
					nameMap = map[string]string{}
					tableColumns[source.Table] = nameMap
				}
			} else {
				// Key by the expression so a recursive CTE's self-reference (a
				// separate Scope whose expression is the same object as the CTE's
				// base branch) shares the base branch's output mapping.
				srcExpr := source.Scope.Expression
				childOutput = scopeOutputs[srcExpr]

				parent := srcExpr.Parent()
				if parent.Is(exp.CTE, exp.Subquery) {
					aliasHolder = parent
				} else if parent.Is(exp.SetOperation) {
					if cte := parent.Parent(); cte.Is(exp.CTE) {
						if with := cte.Parent(); with.Is(exp.With) && with.GetBool("recursive") {
							aliasHolder = cte
						}
					}
				}
				if aliasHolder == nil && source.Scope.IsUDTF() {
					aliasHolder = srcExpr
				}

				var tableKey any
				if aliasHolder != nil {
					tableKey = aliasHolder
				} else {
					tableKey = source.Scope
				}
				canonT = scopeTable[tableKey]

				if canonT == "" {
					canonT = nextTable()
					scopeTable[tableKey] = canonT
				} else {
					aliasHolder = nil // already renamed on a previous encounter
				}

				nameMap = map[string]string{}
			}

			var refAlias string
			if refCanonTaken[canonT] {
				refAlias = nextTable()
			} else {
				refAlias = canonT
				refCanonTaken[canonT] = true
			}

			tableMap[sourceName] = tableEntry{sourceCanon: canonT, refAlias: refAlias}

			for _, srcCol := range sourceCols {
				// BigQuery whole-row struct ref (`SELECT t FROM t`): the identifier
				// IS the table alias, so rename it to this reference's alias.
				if srcCol.Is(exp.TableColumn) {
					canon(srcCol.This(), refAlias)
					continue
				}

				oldName := exprName(srcCol)
				canonCol, ok := nameMap[oldName]

				if !ok {
					if isBaseSource {
						canonCol = oldName
					} else {
						canonCol = childOutput[oldName]
						if canonCol == "" {
							canonCol = nextColumn()
						}
					}

					nameMap[oldName] = canonCol
				}

				// Base-table column refs are part of the data contract => preserve
				// verbatim (including quote state). Scope-sourced column refs are
				// internal handles pointing at CTE/subquery aliases; they must
				// match, so canon.
				if !isBaseSource {
					canon(srcCol.This(), canonCol)
				}

				if tableID := srcCol.GetExpr("table"); tableID != nil {
					canon(tableID, refAlias)
				}
			}

			if aliasHolder != nil {
				if alias := aliasHolder.GetExpr("alias"); alias != nil {
					if aliasThis := alias.This(); aliasThis.Is(exp.Identifier) {
						// The CTE/Subquery name itself uses sourceCanon (canonT), not
						// refAlias: it's the source's identity, not a reference.
						canon(aliasThis, canonT)
					}
					if columns := exp.ExprList(alias.GetList("columns")); len(columns) > 0 {
						var newColumns []any
						for _, c := range columns {
							name := nameMap[exprName(c)]
							if name == "" {
								name = exprName(c)
							}
							quoted := c.GetBool("quoted")
							newColumns = append(newColumns, exp.ToIdentifier(name, &quoted))
						}
						alias.Set("columns", newColumns)
					}
				}

				// BigQuery UNNEST ... WITH OFFSET AS <id> declares a pseudo-column
				// via the offset arg (not the alias).
				if aliasHolder.Is(exp.Unnest) {
					if offsetID := aliasHolder.GetExpr("offset"); offsetID.Is(exp.Identifier) {
						if mapped, ok := nameMap[exprName(offsetID)]; ok {
							canon(offsetID, mapped)
						}
					}
				}
			}
		}

		// PIVOT output column names are bound to the IN-clause literals, so only
		// the alias (which qualifies column refs like `my_pivot.x`) is
		// canonicalized.
		for _, pivot := range scope.Pivots() {
			pivotAlias := pivot.GetExpr("alias")
			if pivotAlias == nil || !pivotAlias.This().Is(exp.Identifier) {
				continue
			}
			pivotCols := columnsBySource[exprName(pivotAlias.This())]
			if len(pivotCols) == 0 {
				continue
			}

			canonT := nextTable()
			canon(pivotAlias.This(), canonT)

			for _, pivotCol := range pivotCols {
				if tableID := pivotCol.GetExpr("table"); tableID != nil {
					canon(tableID, canonT)
				}
			}
		}

		for _, table := range scope.Tables() {
			entry, ok := tableMap[table.AliasOrName()]
			if !ok {
				continue
			}

			// Real tables (qualified with db/catalog) keep their physical name;
			// CTE/subquery references get the source's canonical _tN.
			if table.This().Is(exp.Identifier) && !truthy(table.Get("db")) {
				canon(table.This(), entry.sourceCanon)
			}

			if alias := table.GetExpr("alias"); alias != nil {
				// The reference alias uses refAlias, which is unique per Table node
				// so multiple references to the same source can coexist.
				if aliasThis := alias.This(); aliasThis.Is(exp.Identifier) {
					canon(aliasThis, entry.refAlias)
				}
				if columns := exp.ExprList(alias.GetList("columns")); len(columns) > 0 {
					tc := tableColumns[table]
					var newColumns []any
					for _, c := range columns {
						name := ""
						if tc != nil {
							name = tc[exprName(c)]
						}
						if name == "" {
							name = exprName(c)
						}
						quoted := c.GetBool("quoted")
						newColumns = append(newColumns, exp.ToIdentifier(name, &quoted))
					}
					alias.Set("columns", newColumns)
				}
			}
		}

		outputMap := map[string]string{}
		if scopeExpr.Is(exp.Select) {
			for _, sel := range exprSelects(scopeExpr) {
				if sel.Is(exp.Alias) {
					oldAlias := sel.Alias()
					var newName string
					if isOutputScope {
						newName = oldAlias
					} else {
						newName = nextColumn()
						quoted := true
						sel.Set("alias", exp.ToIdentifier(newName, &quoted))
					}

					outputMap[oldAlias] = newName
				}
			}
		} else if scopeExpr.Is(exp.SetOperation) && len(scope.UnionScopes) > 0 {
			// Regular UNION names come from the left branch. UNION BY NAME folds
			// in right-branch names too.
			for k, v := range scopeOutputs[scope.UnionScopes[0].Expression] {
				outputMap[k] = v
			}
			if truthy(scopeExpr.Get("by_name")) && len(scope.UnionScopes) > 1 {
				for k, v := range scopeOutputs[scope.UnionScopes[1].Expression] {
					if _, ok := outputMap[k]; !ok {
						outputMap[k] = v
					}
				}
			}
		} else if scope.IsUDTF() && len(scope.SubqueryScopes) > 0 {
			for k, v := range scopeOutputs[scope.SubqueryScopes[0].Expression] {
				outputMap[k] = v
			}
		}

		scopeOutputs[scopeExpr] = outputMap

		// Unqualified alias references (ORDER BY a, HAVING a > 5, ...)
		for _, col := range FindAllInScope(scopeExpr, exp.Column) {
			if col.Text("table") == "" {
				if mapped, ok := outputMap[exprName(col)]; ok {
					canon(col.This(), mapped)
				}
			}
		}

		// UBN matches branches by original alias. When both branches are
		// internal and aliased to distinct _cN, matching originals land on
		// different slots and UBN splits them into disjoint output columns,
		// dropping data. Align the right branch's canonicals to the left's.
		if scopeExpr.Is(exp.SetOperation) && truthy(scopeExpr.Get("by_name")) && len(scope.UnionScopes) > 1 {
			leftScope, rightScope := scope.UnionScopes[0], scope.UnionScopes[1]
			leftOut := scopeOutputs[leftScope.Expression]
			rightOut := scopeOutputs[rightScope.Expression]

			rename := map[string]string{}
			for origName, leftCanon := range leftOut {
				rightCanon := rightOut[origName]
				if rightCanon != "" && rightCanon != leftCanon {
					rename[rightCanon] = leftCanon
				}
			}

			if len(rename) > 0 {
				renameStack := []*exp.Expression{rightScope.Expression}
				for len(renameStack) > 0 {
					node := renameStack[len(renameStack)-1]
					renameStack = renameStack[:len(renameStack)-1]
					if node.Is(exp.SetOperation) {
						renameStack = append(renameStack, node.This(), node.Expr())
						continue
					}
					if !node.Is(exp.Select) {
						continue
					}
					for _, sel := range exprSelects(node) {
						if sel.Is(exp.Alias) {
							if aid := sel.GetExpr("alias"); aid.Is(exp.Identifier) {
								if mapped, ok := rename[exprName(aid)]; ok {
									canon(aid, mapped)
								}
							}
						}
					}
					for _, col := range FindAllInScope(node, exp.Column) {
						if col.Text("table") == "" {
							if mapped, ok := rename[exprName(col)]; ok {
								canon(col.This(), mapped)
							}
						}
					}
				}

				newRightOut := map[string]string{}
				for k, v := range rightOut {
					if mapped, ok := rename[v]; ok {
						newRightOut[k] = mapped
					} else {
						newRightOut[k] = v
					}
				}
				scopeOutputs[rightScope.Expression] = newRightOut
			}
		}
	}

	return expression, nil
}
