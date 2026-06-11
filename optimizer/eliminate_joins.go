// Port of Python sqlglot/optimizer/eliminate_joins.py.
package optimizer

import (
	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// EliminateJoins mirrors eliminate_joins.eliminate_joins: remove unused joins
// from an expression. This only removes joins when we know that the join
// condition doesn't produce duplicate rows.
func EliminateJoins(expression *exp.Expression) (result *exp.Expression, err error) {
	defer catchOptimizeError(&err)

	for _, scope := range TraverseScope(expression) {
		joins := exp.ExprList(scope.Expression.GetList("joins"))
		if len(joins) == 0 {
			continue
		}

		// If any columns in this scope aren't qualified, it's hard to determine
		// if a join isn't used. It's probably possible to infer this from the
		// outputs of derived tables. But for now, let's just skip this rule.
		if len(scope.UnqualifiedColumns()) > 0 {
			continue
		}

		// Reverse the joins so we can remove chains of unused joins
		for i := len(joins) - 1; i >= 0; i-- {
			join := joins[i]
			if isSemiOrAntiJoin(join) {
				continue
			}

			alias := aliasOrName(join)
			if shouldEliminateJoin(scope, join, alias) {
				join.Pop()
				scope.RemoveSource(alias)
			}
		}
	}

	return expression, nil
}

// shouldEliminateJoin mirrors eliminate_joins._should_eliminate_join.
func shouldEliminateJoin(scope *Scope, join *exp.Expression, alias string) bool {
	innerSource, ok := scope.Sources.Get(alias)
	if !ok || !innerSource.IsScope() {
		return false
	}
	if joinIsUsed(scope, join, alias) {
		return false
	}
	if joinSide(join) == "LEFT" && isJoinedOnAllUniqueOutputs(innerSource.Scope, join) {
		return true
	}
	return join.GetExpr("on") == nil && hasSingleOutputRow(innerSource.Scope)
}

// joinIsUsed mirrors eliminate_joins._join_is_used: we need to find all
// columns that reference this join, but columns in the ON clause shouldn't
// count.
func joinIsUsed(scope *Scope, join *exp.Expression, alias string) bool {
	onClauseColumns := map[*exp.Expression]bool{}
	if on := join.GetExpr("on"); on != nil {
		for _, column := range on.FindAll(exp.Column) {
			onClauseColumns[column] = true
		}
	}
	for _, column := range scope.SourceColumns(alias) {
		if !onClauseColumns[column] {
			return true
		}
	}
	return false
}

// isJoinedOnAllUniqueOutputs mirrors
// eliminate_joins._is_joined_on_all_unique_outputs.
func isJoinedOnAllUniqueOutputs(scope *Scope, join *exp.Expression) bool {
	uniqueOutputs := uniqueOutputsOf(scope)
	if len(uniqueOutputs) == 0 {
		return false
	}

	_, joinKeys, _ := joinCondition(join)
	for _, c := range joinKeys {
		delete(uniqueOutputs, exprName(c))
	}
	return len(uniqueOutputs) == 0
}

// uniqueOutputsOf mirrors eliminate_joins._unique_outputs: determine output
// columns of scope that must have a unique combination per row.
func uniqueOutputsOf(scope *Scope) map[string]bool {
	expr := scope.Expression
	if expr.Get("distinct") != nil {
		return stringSet(namedSelects(expr))
	}

	if group := expr.GetExpr("group"); group != nil {
		groupedExpressions := exprSetOf(group.Expressions()...)
		groupedOutputs := newExprSet()

		uniqueOutputs := map[string]bool{}
		for _, sel := range exprSelects(expr) {
			output := sel.Unalias()
			if groupedExpressions.has(output) {
				groupedOutputs.add(output)
				uniqueOutputs[aliasOrName(sel)] = true
			}
		}

		// All the grouped expressions must be in the output
		if groupedExpressions.minus(groupedOutputs).len() == 0 {
			return uniqueOutputs
		}
		return map[string]bool{}
	}

	if hasSingleOutputRow(scope) {
		return stringSet(namedSelects(expr))
	}

	return map[string]bool{}
}

// hasSingleOutputRow mirrors eliminate_joins._has_single_output_row.
func hasSingleOutputRow(scope *Scope) bool {
	if !scope.Expression.Is(exp.Select) {
		return false
	}
	allAggs := true
	for _, e := range exprSelects(scope.Expression) {
		if !e.Unalias().Is(exp.AggFunc) {
			allAggs = false
			break
		}
	}
	return allAggs || isLimit1(scope) || scope.Expression.GetExpr("from_") == nil
}

// isLimit1 mirrors eliminate_joins._is_limit_1.
func isLimit1(scope *Scope) bool {
	limit := scope.Expression.GetExpr("limit")
	return limit != nil && limit.Expr() != nil && limit.Expr().Text("this") == "1"
}

// joinCondition mirrors eliminate_joins.join_condition: extract the
// (source key, join key, remaining predicate) triple from a join expression.
func joinCondition(join *exp.Expression) ([]*exp.Expression, []*exp.Expression, *exp.Expression) {
	name := aliasOrName(join)
	on := join.GetExpr("on")
	if on == nil {
		on = exp.NewTrue()
	} else {
		on = on.Copy()
	}
	var sourceKey []*exp.Expression
	var joinKey []*exp.Expression

	extractCondition := func(condition *exp.Expression) {
		left, right := unnestOperands(condition)
		leftTables := columnTableNames(left, "")
		rightTables := columnTableNames(right, "")

		if leftTables[name] && !rightTables[name] {
			joinKey = append(joinKey, left)
			sourceKey = append(sourceKey, right)
			condition.Replace(exp.NewTrue())
		} else if rightTables[name] && !leftTables[name] {
			joinKey = append(joinKey, right)
			sourceKey = append(sourceKey, left)
			condition.Replace(exp.NewTrue())
		}
	}

	// find the join keys
	// SELECT
	// FROM x
	// JOIN y
	//   ON x.a = y.b AND y.b > 1
	//
	// should pull y.b as the join key and x.a as the source key
	if Normalized(on, false) {
		if !on.Is(exp.And) {
			on = oAnd(false, on, exp.NewTrue())
		}

		for _, condition := range on.Flatten(true) {
			if condition.Is(exp.EQ) {
				extractCondition(condition)
			}
		}
	} else if Normalized(on, true) {
		var conditions []*exp.Expression

		for _, condition := range on.Flatten(true) {
			var parts []*exp.Expression
			for _, part := range condition.Flatten(true) {
				if part.Is(exp.EQ) {
					parts = append(parts, part)
				}
			}
			if conditions == nil {
				conditions = parts
			} else {
				var temp []*exp.Expression
				for _, p := range parts {
					var cs []*exp.Expression
					for _, c := range conditions {
						if exprEqual(p, c) {
							cs = append(cs, c)
						}
					}
					if len(cs) > 0 {
						temp = append(temp, p)
						temp = append(temp, cs...)
					}
				}
				conditions = temp
			}
		}

		for _, condition := range conditions {
			extractCondition(condition)
		}
	}

	return sourceKey, joinKey, on
}

func stringSet(items []string) map[string]bool {
	out := map[string]bool{}
	for _, s := range items {
		out[s] = true
	}
	return out
}
