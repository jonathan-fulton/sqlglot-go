// Port of Python sqlglot/optimizer/unnest_subqueries.py.
package optimizer

import (
	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// UnnestSubqueries mirrors unnest_subqueries.unnest_subqueries: rewrite the
// AST to convert some predicates with subqueries into joins. Scalar
// subqueries become cross joins; correlated or vectorized subqueries become
// a group by so it is not a many-to-many left join.
func UnnestSubqueries(expression *exp.Expression) (result *exp.Expression, err error) {
	defer catchOptimizeError(&err)

	nextAliasName := nameSequence("_u_")

	for _, scope := range TraverseScope(expression) {
		selectExpr := scope.Expression
		parent := selectExpr.ParentSelect()
		if parent == nil {
			continue
		}
		if external := scope.ExternalColumns(); len(external) > 0 {
			decorrelate(selectExpr, parent, external, nextAliasName)
		} else if scope.ScopeType == ScopeTypeSubquery {
			unnest(selectExpr, parent, nextAliasName)
		}
	}

	return expression, nil
}

// unnest mirrors unnest_subqueries.unnest.
func unnest(selectExpr, parentSelect *exp.Expression, nextAliasName func() string) {
	if len(exprSelects(selectExpr)) > 1 {
		return
	}

	predicate := selectExpr.FindAncestor(exp.Condition)
	if predicate == nil ||
		// Do not unnest subqueries inside table-valued functions such as
		// FROM GENERATE_SERIES(...), FROM UNNEST(...) etc to preserve join order
		(predicate.Is(exp.Func) && predicate.Parent().Is(exp.Table, exp.From, exp.Join)) ||
		parentSelect != predicate.ParentSelect() ||
		parentSelect.GetExpr("from_") == nil ||
		// NOT IN has three-valued semantics that the LEFT-JOIN-anti rewrite
		// doesn't preserve: a NULL in the subquery makes NOT IN evaluate to NULL
		// for every outer row.
		(predicate.Is(exp.In) && predicate.Parent().Is(exp.Not)) {
		return
	}

	if selectExpr.Is(exp.SetOperation) {
		innerAlias := nextAliasName()
		var projections []*exp.Expression
		for _, s := range exprSelects(selectExpr) {
			projections = append(projections,
				aliasExpr(newColumn(aliasOrName(s), innerAlias), aliasOrName(s), false))
		}
		newSelect := exp.New(exp.Select, "expressions", exp.ToList(projections))
		newSelect.Set("from_", exp.New(exp.From, "this", subqueryWrap(selectExpr.Copy(), innerAlias)))
		selectExpr = newSelect
	}

	alias := nextAliasName()
	clause := predicate.FindAncestor(exp.Having, exp.Where, exp.Join)

	// This subquery returns a scalar and can just be converted to a cross join
	if !predicate.Is(exp.In, exp.Any) {
		column := newColumn(aliasOrName(exprSelects(selectExpr)[0]), alias)

		var clauseParentSelect *exp.Expression
		if clause != nil {
			clauseParentSelect = clause.ParentSelect()
		}

		parentHasAgg := func() bool {
			if truthy(parentSelect.Get("group")) {
				return true
			}
			for _, s := range exprSelects(parentSelect) {
				if FindInScope(s, exp.AggFunc) != nil {
					return true
				}
			}
			return false
		}

		if (clause.Is(exp.Having) && clauseParentSelect == parentSelect) ||
			((clause == nil || clauseParentSelect != parentSelect) && parentHasAgg()) {
			column = exp.New(exp.Max, "this", column)
		} else if !selectExpr.Parent().Is(exp.Subquery) {
			return
		}

		joinType := "CROSS"
		var onClause *exp.Expression
		if predicate.Is(exp.Exists) {
			// If a subquery returns no rows, cross-joining against it incorrectly
			// eliminates all rows from the parent query. Therefore, we use a LEFT
			// JOIN that always matches (ON TRUE), then check for non-NULL column
			// values to determine whether the subquery contained rows.
			column = oNot(exp.New(exp.Is, "this", column, "expression", exp.NewNull()), false)
			joinType = "LEFT"
			onClause = exp.NewTrue()
		}

		if selectExpr.Parent() == nil {
			return
		}
		selectExpr.Parent().Replace(column)
		var on []*exp.Expression
		if onClause != nil {
			on = []*exp.Expression{onClause}
		}
		selJoin(parentSelect, selectExpr, on, joinType, alias)

		return
	}

	if selectExpr.Find(exp.Limit, exp.Offset) != nil {
		return
	}

	if predicate.Is(exp.Any) {
		predicate = predicate.FindAncestor(exp.EQ)

		if predicate == nil || parentSelect != predicate.ParentSelect() {
			return
		}
	}

	column := otherOperand(predicate)
	value := exprSelects(selectExpr)[0]

	joinKey := newColumn(value.Alias(), alias)
	joinKeyNotNull := oNot(exp.New(exp.Is, "this", joinKey, "expression", exp.NewNull()), false)

	if clause.Is(exp.Join) {
		predicate.Replace(exp.NewTrue())
		selWhere(parentSelect, joinKeyNotNull)
	} else {
		predicate.Replace(joinKeyNotNull)
	}

	group := selectExpr.GetExpr("group")

	if group != nil {
		valueSet := exprSetOf(value.This())
		groupSet := exprSetOf(group.Expressions()...)
		if valueSet.minus(groupSet).len() != 0 || groupSet.minus(valueSet).len() != 0 {
			inner := exp.New(exp.Select, "expressions",
				exp.NewList(aliasExpr(newColumn(value.Alias(), "_q"), value.Alias(), false)))
			inner.Set("from_", exp.New(exp.From, "this", subqueryWrap(selectExpr, "_q")))
			selGroupBy(inner, newColumn(value.Alias(), "_q"))
			selectExpr = inner
		}
	} else if FindInScope(value.This(), exp.AggFunc) == nil {
		selectExpr = selGroupBy(selectExpr, value.This())
	}

	var on []*exp.Expression
	if column != nil {
		on = []*exp.Expression{oBinop(exp.EQ, column, joinKey)}
	}
	selJoin(parentSelect, selectExpr, on, "LEFT", alias)
}

// keyEntry holds one (key, column, predicate) triple from decorrelate.
type keyEntry struct {
	key       *exp.Expression
	column    *exp.Expression
	predicate *exp.Expression
}

// decorrelate mirrors unnest_subqueries.decorrelate.
func decorrelate(selectExpr, parentSelect *exp.Expression, externalColumns []*exp.Expression, nextAliasName func() string) {
	where := selectExpr.GetExpr("where")

	if where == nil || where.Find(exp.Or) != nil || selectExpr.Find(exp.Limit, exp.Offset) != nil {
		return
	}

	tableAlias := nextAliasName()
	var keys []keyEntry

	// for all external columns in the where statement, find the relevant
	// predicate keys to convert it into a join
	for _, column := range externalColumns {
		if column.FindAncestor(exp.Where) != where {
			return
		}

		predicate := column.FindAncestor(exp.Predicate)

		if predicate == nil || predicate.FindAncestor(exp.Where) != where {
			return
		}

		if predicate.Is(exp.Binary) {
			containsColumn := false
			if left := predicate.This(); left != nil {
				left.Walk(false, func(node *exp.Expression) bool {
					if node == column {
						containsColumn = true
						return false
					}
					return true
				})
			}
			var key *exp.Expression
			if containsColumn {
				key = predicate.Expr()
			} else {
				key = predicate.This()
			}
			keys = append(keys, keyEntry{key: key, column: column, predicate: predicate})
		} else {
			return
		}
	}

	hasEQ := false
	for _, k := range keys {
		if k.predicate.Is(exp.EQ) {
			hasEQ = true
			break
		}
	}
	if !hasEQ {
		return
	}

	isSubqueryProjection := false
	for _, s := range exprSelects(parentSelect) {
		node := s.Unalias()
		if node.Is(exp.Subquery) && node == selectExpr.Parent() {
			isSubqueryProjection = true
			break
		}
	}

	value := exprSelects(selectExpr)[0]

	// key_aliases: ordered, keyed by structural equality of the key expression
	type keyAlias struct {
		key   *exp.Expression
		alias string
	}
	var keyAliases []keyAlias
	keyAliasFor := func(key *exp.Expression) (string, bool) {
		for _, ka := range keyAliases {
			if exprEqual(ka.key, key) {
				return ka.alias, true
			}
		}
		return "", false
	}

	var groupBy []*exp.Expression
	inGroupBy := func(key *exp.Expression) bool {
		for _, g := range groupBy {
			if exprEqual(g, key) {
				return true
			}
		}
		return false
	}

	for _, k := range keys {
		// if we filter on the value of the subquery, it needs to be unique
		if exprEqual(k.key, value.This()) {
			keyAliases = append(keyAliases, keyAlias{key: k.key, alias: value.Alias()})
			groupBy = append(groupBy, k.key)
		} else {
			if _, ok := keyAliasFor(k.key); !ok {
				keyAliases = append(keyAliases, keyAlias{key: k.key, alias: nextAliasName()})
			}
			// all predicates that are equalities must also be in the unique
			// so that we don't do a many to many join
			if k.predicate.Is(exp.EQ) && !inGroupBy(k.key) {
				groupBy = append(groupBy, k.key)
			}
		}
	}

	parentPredicate := selectExpr.FindAncestor(exp.Predicate)

	// When the subquery is embedded inside a function (e.g. COALESCE, TRIM) in
	// the SELECT list, the ancestor chain contains no Predicate node AND the
	// subquery is not a direct projection.
	if parentPredicate == nil && !isSubqueryProjection {
		return
	}

	// if the value of the subquery is not an agg or a key, we need to collect
	// it into an array so that it can be grouped. For subquery projections, we
	// use a MAX aggregation instead.
	aggFuncKind := exp.ArrayAgg
	if isSubqueryProjection {
		aggFuncKind = exp.Max
	}
	unquoted := false
	if value.Find(exp.AggFunc) == nil && !inGroupBy(value.This()) {
		selSelect(selectExpr, false,
			aliasExprQuoted(exp.New(aggFuncKind, "this", value.This()), value.Alias(), &unquoted))
	}

	// exists queries should not have any selects as it only checks if there are
	// any rows; all selects will be added by the optimizer and only used for
	// join keys
	if parentPredicate.Is(exp.Exists) {
		selectExpr.Set("expressions", []any{})
	}

	for _, ka := range keyAliases {
		if inGroupBy(ka.key) {
			// add all keys to the projections of the subquery
			// so that we can use it as a join key
			if parentPredicate.Is(exp.Exists) || !exprEqual(ka.key, value.This()) {
				selSelect(selectExpr, true, aliasExpr(ka.key.Copy(), ka.alias, false))
			}
		} else {
			selSelect(selectExpr, true,
				aliasExprQuoted(exp.New(aggFuncKind, "this", ka.key.Copy()), ka.alias, &unquoted))
		}
	}

	aliasColumn := newColumn(value.Alias(), tableAlias)
	other := otherOperand(parentPredicate)
	var opTypeKind exp.Kind
	if parentPredicate != nil && parentPredicate.Parent() != nil {
		opTypeKind = parentPredicate.Parent().Kind()
	}

	xIdent := func() *exp.Expression { return exp.ToIdentifier("_x", nil) }
	lambdaOf := func(body *exp.Expression) *exp.Expression {
		return exp.New(exp.Lambda, "this", body, "expressions", exp.NewList(xIdent()))
	}

	switch {
	case parentPredicate.Is(exp.Exists):
		aliasColumn = newColumn(keyAliases[0].alias, tableAlias)
		// NOT <alias> IS NULL
		parentPredicate = parentPredicate.Replace(
			oNot(exp.New(exp.Is, "this", aliasColumn, "expression", exp.NewNull()), false))
	case parentPredicate.Is(exp.All):
		// ARRAY_ALL(<alias>, _x -> <other> <op> _x)
		predicate := exp.New(opTypeKind, "this", other.Copy(), "expression", xIdent())
		parentPredicate = parentPredicate.Parent().Replace(
			exp.New(exp.ArrayAll, "this", aliasColumn, "expression", lambdaOf(predicate)))
	case parentPredicate.Is(exp.Any):
		if inGroupBy(value.This()) {
			predicate := exp.New(opTypeKind, "this", other.Copy(), "expression", aliasColumn)
			parentPredicate = parentPredicate.Parent().Replace(predicate)
		} else {
			predicate := exp.New(opTypeKind, "this", other.Copy(), "expression", xIdent())
			parentPredicate = parentPredicate.Replace(
				exp.New(exp.ArrayAny, "this", aliasColumn, "expression", lambdaOf(predicate)))
		}
	case parentPredicate.Is(exp.In):
		if inGroupBy(value.This()) {
			parentPredicate = parentPredicate.Replace(
				exp.New(exp.EQ, "this", other.Copy(), "expression", aliasColumn))
		} else {
			body := exp.New(exp.EQ, "this", xIdent(), "expression", parentPredicate.This().Copy())
			parentPredicate = parentPredicate.Replace(
				exp.New(exp.ArrayAny, "this", aliasColumn, "expression", lambdaOf(body)))
		}
	default:
		var aliasNode *exp.Expression = aliasColumn
		if isSubqueryProjection && selectExpr.Parent().Alias() != "" {
			aliasNode = aliasExpr(aliasNode, selectExpr.Parent().Alias(), false)
		}

		// COUNT always returns 0 on empty datasets, so we need take that into
		// consideration here by transforming all counts into 0 and using that as
		// the coalesced value
		if value.Find(exp.Count) != nil {
			removeAggs := func(node *exp.Expression) *exp.Expression {
				if node.Is(exp.Count) {
					return numberLiteral(0)
				} else if node.Is(exp.AggFunc) {
					return exp.NewNull()
				}
				return node
			}
			aliasNode = exp.New(exp.Coalesce,
				"this", aliasNode,
				"expressions", exp.NewList(value.This().Transform(removeAggs, true)))
		}

		selectExpr.Parent().Replace(aliasNode)
	}

	for _, k := range keys {
		k.predicate.Replace(exp.NewTrue())
		keyAliasName, _ := keyAliasFor(k.key)
		nested := newColumn(keyAliasName, tableAlias)

		if isSubqueryProjection {
			k.key.Replace(nested)
			if !k.predicate.Is(exp.EQ) {
				selWhere(parentSelect, k.predicate)
			}
			continue
		}

		if inGroupBy(k.key) {
			k.key.Replace(nested)
		} else if k.predicate.Is(exp.EQ) {
			// (<parent_predicate> AND ARRAY_CONTAINS(<nested>, <column>))
			contains := exp.New(exp.ArrayContains, "this", nested, "expression", k.column.Copy())
			parentPredicate = parentPredicate.Replace(oParen(
				exp.New(exp.And, "this", parentPredicate.Copy(), "expression", contains), false))
		} else {
			k.key.Replace(xIdent())
			// (<parent_predicate> AND ARRAY_ANY(<nested>, _x -> <predicate>))
			arrayAny := exp.New(exp.ArrayAny, "this", nested, "expression", lambdaOf(k.predicate.Copy()))
			parentPredicate = parentPredicate.Replace(oParen(
				exp.New(exp.And, "this", parentPredicate.Copy(), "expression", arrayAny), false))
		}
	}

	var on []*exp.Expression
	for _, k := range keys {
		if k.predicate.Is(exp.EQ) {
			on = append(on, k.predicate)
		}
	}
	selJoin(parentSelect, selGroupBy(selectExpr, groupBy...), on, "LEFT", tableAlias)
}

// aliasExprQuoted mirrors exp.alias_(expression, alias, quoted=...) for
// non-table aliases.
func aliasExprQuoted(expression *exp.Expression, aliasName string, quoted *bool) *exp.Expression {
	ident := exp.ToIdentifier(aliasName, quoted)
	if kindHasArg(expression.Kind(), "alias") && expression.Kind() != exp.Window {
		expression.Set("alias", ident)
		return expression
	}
	return exp.New(exp.Alias, "this", expression, "alias", ident)
}

// otherOperand mirrors unnest_subqueries._other_operand.
func otherOperand(expression *exp.Expression) *exp.Expression {
	if expression == nil {
		return nil
	}
	if expression.Is(exp.In) {
		return expression.This()
	}

	if expression.Is(exp.Any, exp.All) {
		return otherOperand(expression.Parent())
	}

	if expression.Is(exp.Binary) {
		if left := expression.This(); left.Is(exp.Subquery, exp.Any, exp.Exists, exp.All) {
			return expression.Expr()
		}
		return expression.This()
	}

	return nil
}
