// Shared local helpers for the remaining optimizer rules (pushdown_*,
// eliminate_*, merge_subqueries, unnest_subqueries, optimize_joins,
// canonicalize): ports of exp.column_table_names, helper.tsort and the
// Select/Join builder methods (where/having/on/group_by/join/select).
package optimizer

import (
	"sort"
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// columnTableNames mirrors exp.column_table_names: all table names referenced
// through columns in an expression (excluding exclude).
func columnTableNames(expression *exp.Expression, exclude string) map[string]bool {
	out := map[string]bool{}
	for _, column := range expression.FindAll(exp.Column) {
		table := column.Text("table")
		if table != "" && table != exclude {
			out[table] = true
		}
	}
	return out
}

// tsortStrings mirrors helper.tsort for string node names. Each "layer" of
// dependency-free nodes is emitted in sorted order, like Python's
// result.extend(sorted(current)).
func tsortStrings(dag map[string]map[string]bool) []string {
	remaining := map[string]map[string]bool{}
	for node, deps := range dag {
		set := map[string]bool{}
		for dep := range deps {
			set[dep] = true
		}
		remaining[node] = set
	}
	for _, deps := range dag {
		for dep := range deps {
			if _, ok := remaining[dep]; !ok {
				remaining[dep] = map[string]bool{}
			}
		}
	}

	var result []string
	for len(remaining) > 0 {
		var current []string
		for node, deps := range remaining {
			if len(deps) == 0 {
				current = append(current, node)
			}
		}
		if len(current) == 0 {
			panic(&OptimizeError{Message: "Cycle error"})
		}
		for _, node := range current {
			delete(remaining, node)
		}
		for _, deps := range remaining {
			for _, node := range current {
				delete(deps, node)
			}
		}
		sort.Strings(current)
		result = append(result, current...)
	}
	return result
}

// joinSide mirrors Join.side and joinKind mirrors Join.kind (uppercased text).
func joinSide(join *exp.Expression) string {
	return strings.ToUpper(join.Text("side"))
}

func joinKind(join *exp.Expression) string {
	return strings.ToUpper(join.Text("kind"))
}

// ruleTable mirrors exp.table_(name): Table(this=to_identifier(name)).
func ruleTable(name string) *exp.Expression {
	return exp.New(exp.Table, "this", exp.ToIdentifier(name, nil))
}

// conjunctionBuilder mirrors expressions._apply_conjunction_builder for
// expression (non-string) inputs with copy=False: AND the new conditions onto
// instance.args[arg], wrapping the result in `into` when it is a valid kind.
func conjunctionBuilder(instance *exp.Expression, arg string, into exp.Kind, conditions ...*exp.Expression) {
	var filtered []*exp.Expression
	for _, c := range conditions {
		if c != nil {
			filtered = append(filtered, c)
		}
	}
	if len(filtered) == 0 {
		return
	}

	if existing := instance.GetExpr(arg); existing != nil {
		inner := existing
		if into != 0 {
			inner = existing.This()
		}
		filtered = append([]*exp.Expression{inner}, filtered...)
	}

	node := oAnd(false, filtered...)
	if into != 0 {
		instance.Set(arg, exp.New(into, "this", node))
	} else {
		instance.Set(arg, node)
	}
}

// selWhere mirrors Select.where(condition, copy=False).
func selWhere(selectExpr *exp.Expression, conditions ...*exp.Expression) {
	conjunctionBuilder(selectExpr, "where", exp.Where, conditions...)
}

// selHaving mirrors Select.having(condition, copy=False).
func selHaving(selectExpr *exp.Expression, conditions ...*exp.Expression) {
	conjunctionBuilder(selectExpr, "having", exp.Having, conditions...)
}

// joinOn mirrors Join.on(condition, append=..., copy=False).
func joinOn(join *exp.Expression, appendOn bool, conditions ...*exp.Expression) {
	var filtered []*exp.Expression
	for _, c := range conditions {
		if c != nil {
			filtered = append(filtered, c)
		}
	}
	if len(filtered) == 0 {
		return
	}
	if existing := join.GetExpr("on"); existing != nil && appendOn {
		filtered = append([]*exp.Expression{existing}, filtered...)
	}
	join.Set("on", oAnd(false, filtered...))

	if joinKind(join) == "CROSS" {
		join.Set("kind", nil)
	}
}

// selGroupBy mirrors Select.group_by(*expressions, copy=False, append=True)
// for expression inputs.
func selGroupBy(selectExpr *exp.Expression, expressions ...*exp.Expression) *exp.Expression {
	if len(expressions) == 0 {
		return selectExpr
	}
	var parsed []any
	if group := selectExpr.GetExpr("group"); group != nil {
		parsed = append(parsed, group.GetList("expressions")...)
	}
	for _, e := range expressions {
		if e != nil {
			parsed = append(parsed, e)
		}
	}
	selectExpr.Set("group", exp.New(exp.Group, "expressions", parsed))
	return selectExpr
}

// selSelect mirrors Select.select(*expressions, append=..., copy=False) for
// expression inputs.
func selSelect(selectExpr *exp.Expression, appendFlag bool, expressions ...*exp.Expression) *exp.Expression {
	var parsed []any
	if appendFlag {
		parsed = selectExpr.GetList("expressions")
	}
	for _, e := range expressions {
		if e != nil {
			parsed = append(parsed, e)
		}
	}
	selectExpr.Set("expressions", parsed)
	return selectExpr
}

// selJoin mirrors Select.join(expression, on=..., join_type=..., join_alias=...,
// copy=False) for the shapes the optimizer rules build: expression is wrapped
// in a Join (Selects become subqueries), joinType is "LEFT" or "CROSS", and
// the join is appended to the joins list.
func selJoin(selectExpr, expression *exp.Expression, on []*exp.Expression, joinType, joinAlias string) *exp.Expression {
	join := expression
	if !join.Is(exp.Join) {
		join = exp.New(exp.Join, "this", expression)
	}

	if inner := join.This(); inner.Is(exp.Select) {
		// Python's Select.subquery() copies the select, which also repairs any
		// shared-node parent links the rules created while building it.
		join.Set("this", subqueryWrap(inner.Copy(), ""))
	}

	switch strings.ToUpper(joinType) {
	case "LEFT":
		join.Set("side", "LEFT")
	case "CROSS":
		join.Set("kind", "CROSS")
	case "":
	default:
		panic(&OptimizeError{Message: "unsupported join type " + joinType})
	}

	if len(on) > 0 {
		join.Set("on", oAnd(false, on...))
	}

	if joinAlias != "" {
		join.Set("this", aliasExpr(join.This(), joinAlias, true))
	}

	joins := selectExpr.GetList("joins")
	joins = append(joins, join)
	selectExpr.Set("joins", joins)
	return selectExpr
}

// replaceTree mirrors exp.replace_tree: replace an entire tree with the
// result of function calls on each node, traversed in reverse dfs (leaves
// first); newly created nodes are also traversed.
func replaceTree(expression *exp.Expression, fn func(*exp.Expression) *exp.Expression) *exp.Expression {
	var stack []*exp.Expression
	expression.DFS(nil, func(node *exp.Expression) bool {
		stack = append(stack, node)
		return true
	})

	var newNode *exp.Expression
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		newNode = fn(node)

		if newNode != node {
			node.Replace(newNode)
			stack = append(stack, newNode)
		}
	}
	return newNode
}
