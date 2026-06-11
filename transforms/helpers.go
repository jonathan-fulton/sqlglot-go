// Package transforms is a function-for-function port of Python
// sqlglot/transforms.py: AST -> AST rewrites used by dialect generators.
//
// The exp-level builder helpers that Python's transforms rely on
// (exp.select, exp.alias_, exp.column, exp.cast, exp.func, fluent Select
// methods, scope walking, ...) are ported here as package-internal
// tCamelCase helpers so the exp package stays untouched.
package transforms

import (
	"fmt"
	"strings"
	"sync"
	"unicode"

	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// UnsupportedError mirrors sqlglot.errors.UnsupportedError. Transforms panic
// with *UnsupportedError; Python's generator catches it in preprocess and
// reports it via self.unsupported (see Preprocess for the Go coupling notes).
type UnsupportedError struct{ Message string }

func (e *UnsupportedError) Error() string { return e.Message }

func raiseUnsupported(msg string) {
	panic(&UnsupportedError{Message: msg})
}

// truthy mirrors Python truthiness for raw arg values.
func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case []any:
		return len(x) > 0
	case *exp.Expression:
		return x != nil
	case int:
		return x != 0
	case int64:
		return x != 0
	case float64:
		return x != 0
	}
	return true
}

// findNewName mirrors helper.find_new_name.
func findNewName(taken map[string]bool, base string) string {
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

func toSet(names []string) map[string]bool {
	set := make(map[string]bool, len(names))
	for _, n := range names {
		set[n] = true
	}
	return set
}

// nameSequence mirrors helper.name_sequence.
func nameSequence(prefix string) func() string {
	i := 0
	return func() string {
		name := fmt.Sprintf("%s%d", prefix, i)
		i++
		return name
	}
}

// seqGet mirrors helper.seq_get.
func seqGet(list []*exp.Expression, index int) *exp.Expression {
	if index >= 0 && index < len(list) {
		return list[index]
	}
	return nil
}

// numericTypes mirrors DataType.NUMERIC_TYPES.
var numericTypes = map[exp.DType]bool{
	exp.DTypeBIGINT: true, exp.DTypeINT: true, exp.DTypeINT128: true,
	exp.DTypeINT256: true, exp.DTypeMEDIUMINT: true, exp.DTypeSMALLINT: true,
	exp.DTypeTINYINT: true, exp.DTypeUBIGINT: true, exp.DTypeUINT: true,
	exp.DTypeUINT128: true, exp.DTypeUINT256: true, exp.DTypeUMEDIUMINT: true,
	exp.DTypeUSMALLINT: true, exp.DTypeUTINYINT: true, exp.DTypeBIT: true,
	exp.DTypeDOUBLE: true, exp.DTypeFLOAT: true, exp.DTypeBIGDECIMAL: true,
	exp.DTypeDECIMAL: true, exp.DTypeDECIMAL32: true, exp.DTypeDECIMAL64: true,
	exp.DTypeDECIMAL128: true, exp.DTypeDECIMAL256: true, exp.DTypeDECFLOAT: true,
	exp.DTypeMONEY: true, exp.DTypeSMALLMONEY: true, exp.DTypeUDECIMAL: true,
	exp.DTypeUDOUBLE: true,
}

// temporalTypes mirrors DataType.TEMPORAL_TYPES.
var temporalTypes = map[exp.DType]bool{
	exp.DTypeDATE: true, exp.DTypeDATE32: true, exp.DTypeDATETIME: true,
	exp.DTypeDATETIME2: true, exp.DTypeDATETIME64: true, exp.DTypeSMALLDATETIME: true,
	exp.DTypeTIME: true, exp.DTypeTIMESTAMP: true, exp.DTypeTIMESTAMPNTZ: true,
	exp.DTypeTIMESTAMPLTZ: true, exp.DTypeTIMESTAMPTZ: true, exp.DTypeTIMESTAMP_MS: true,
	exp.DTypeTIMESTAMP_NS: true, exp.DTypeTIMESTAMP_S: true, exp.DTypeTIMETZ: true,
}

// tSafeIdentifier mirrors SAFE_IDENTIFIER_RE (^[_a-zA-Z][\w]*$).
func tSafeIdentifier(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		if i == 0 {
			if r != '_' && !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') {
				return false
			}
		} else if r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// tToIdentifier mirrors exp.to_identifier(name, quoted=..., copy=...).
// name is nil, a string, or an Identifier expression; quoted is nil or bool.
func tToIdentifier(name any, quoted any, copy bool) *exp.Expression {
	switch v := name.(type) {
	case nil:
		return nil
	case *exp.Expression:
		if v == nil {
			return nil
		}
		if !v.Is(exp.Identifier) {
			panic("transforms: name needs to be a string or an Identifier")
		}
		if copy {
			return v.Copy()
		}
		return v
	case string:
		q, isBool := quoted.(bool)
		if !isBool {
			q = !tSafeIdentifier(v)
		}
		return exp.New(exp.Identifier, "this", v, "quoted", q)
	}
	panic("transforms: name needs to be a string or an Identifier")
}

// tColumn mirrors exp.column(col, table=..., quoted=..., copy=...).
func tColumn(col any, table any, quoted any, copy bool) *exp.Expression {
	colVal := any(nil)
	if c, ok := col.(*exp.Expression); ok && c.Is(exp.Star) {
		colVal = c
	} else {
		colVal = tToIdentifier(col, quoted, copy)
	}
	return exp.New(exp.Column,
		"this", colVal,
		"table", tToIdentifier(table, quoted, copy),
		"db", nil,
		"catalog", nil,
	)
}

// tNumber mirrors exp.Literal.number.
func tNumber(v any) *exp.Expression {
	return exp.New(exp.Literal, "this", fmt.Sprint(v), "is_string", false)
}

// tString mirrors exp.Literal.string.
func tString(s string) *exp.Expression {
	return exp.New(exp.Literal, "this", s, "is_string", true)
}

// tConvert mirrors exp.convert for the value shapes transforms use.
func tConvert(value any, copy bool) *exp.Expression {
	switch v := value.(type) {
	case *exp.Expression:
		if copy {
			return v.Copy()
		}
		return v
	case bool:
		return exp.New(exp.Boolean, "this", v)
	case int:
		return tNumber(v)
	case int64:
		return tNumber(v)
	case string:
		return tString(v)
	}
	panic(fmt.Sprintf("transforms: cannot convert %T", value))
}

// tWrap mirrors expressions._wrap.
func tWrap(e *exp.Expression, kind exp.Kind) *exp.Expression {
	if e.Is(kind) {
		return exp.New(exp.Paren, "this", e)
	}
	return e
}

// tBinop mirrors Condition._binop (reverse=False).
func tBinop(kind exp.Kind, this *exp.Expression, other any) *exp.Expression {
	t := this.Copy()
	o := tConvert(other, true)
	if !t.Is(kind) && !o.Is(kind) {
		t = tWrap(t, exp.Binary)
		o = tWrap(o, exp.Binary)
	}
	return exp.New(kind, "this", t, "expression", o)
}

// tCondition mirrors exp.condition for Expression inputs.
func tCondition(e *exp.Expression, copy bool) *exp.Expression {
	if copy {
		return e.Copy()
	}
	return e
}

// tCombine mirrors expressions._combine (wrap=True).
func tCombine(kind exp.Kind, copy bool, expressions ...*exp.Expression) *exp.Expression {
	var conditions []*exp.Expression
	for _, e := range expressions {
		if e != nil {
			conditions = append(conditions, tCondition(e, copy))
		}
	}
	this := conditions[0]
	rest := conditions[1:]
	if len(rest) > 0 {
		this = tWrap(this, exp.Connector)
	}
	for _, e := range rest {
		this = exp.New(kind, "this", this, "expression", tWrap(e, exp.Connector))
	}
	return this
}

// tAnd mirrors exp.and_ (wrap=True).
func tAnd(copy bool, expressions ...*exp.Expression) *exp.Expression {
	return tCombine(exp.And, copy, expressions...)
}

// tOr mirrors exp.or_ (wrap=True).
func tOr(copy bool, expressions ...*exp.Expression) *exp.Expression {
	return tCombine(exp.Or, copy, expressions...)
}

// tNot mirrors exp.not_.
func tNot(e *exp.Expression, copy bool) *exp.Expression {
	this := tCondition(e, copy)
	return exp.New(exp.Not, "this", tWrap(this, exp.Connector))
}

// tMaybeParseProjection mirrors maybe_parse for the string shapes the
// transforms pass to exp.select (bare numbers and column names); Expressions
// are used as-is, like Python.
func tMaybeParseProjection(v any) *exp.Expression {
	switch x := v.(type) {
	case *exp.Expression:
		return x
	case string:
		return tParseSimple(x)
	}
	panic(fmt.Sprintf("transforms: cannot parse %T as a projection", v))
}

// tParseSimple parses the trivial SQL snippets Python's transforms feed to
// maybe_parse: integer literals and bare (or dotted) column names.
func tParseSimple(s string) *exp.Expression {
	isNumber := s != ""
	for _, r := range s {
		if r < '0' || r > '9' {
			isNumber = false
			break
		}
	}
	if isNumber {
		return exp.New(exp.Literal, "this", s, "is_string", false)
	}
	if s == "*" {
		return exp.New(exp.Star)
	}
	if tSafeIdentifier(s) {
		return exp.New(exp.Column, "this", exp.New(exp.Identifier, "this", s, "quoted", false))
	}
	panic(fmt.Sprintf("transforms: cannot parse %q (full parser not wired into transforms)", s))
}

// kindHasArg reports whether "name" is a declared arg of kind (Python's
// `name in exp.arg_types`).
func kindHasArg(k exp.Kind, name string) bool {
	for _, at := range k.ArgTypes() {
		if at.Name == name {
			return true
		}
	}
	return false
}

// tAlias_ mirrors exp.alias_(expression, alias, table=..., quoted=..., copy=...).
// table is false/nil, true, or a []any of column names/identifiers.
func tAlias_(expression *exp.Expression, alias any, table any, quoted any, copy bool) *exp.Expression {
	e := expression
	if copy {
		e = expression.Copy()
	}
	aliasIdent := tToIdentifier(alias, quoted, true)

	tableTruthy := false
	var tableCols []any
	switch tv := table.(type) {
	case bool:
		tableTruthy = tv
	case []any:
		tableTruthy = len(tv) > 0
		tableCols = tv
	case nil:
	default:
		panic("transforms: tAlias_ table must be bool or []any")
	}

	if tableTruthy {
		tableAlias := exp.New(exp.TableAlias, "this", aliasIdent)
		e.Set("alias", tableAlias)
		for _, col := range tableCols {
			tableAlias.Append("columns", tToIdentifier(col, quoted, true))
		}
		return e
	}

	if kindHasArg(e.Kind(), "alias") && !e.IsExactly(exp.Window) {
		e.Set("alias", aliasIdent)
		return e
	}
	return exp.New(exp.Alias, "this", e, "alias", aliasIdent)
}

// tAs mirrors Expr.as_(alias) with defaults (quoted=None, copy=True, table=False).
func tAs(e *exp.Expression, alias any) *exp.Expression {
	return tAlias_(e, alias, nil, nil, true)
}

// tSelectAppend mirrors Select.select(*expressions, append=True, copy=...).
func tSelectAppend(instance *exp.Expression, copy bool, expressions ...any) *exp.Expression {
	inst := instance
	if copy {
		inst = instance.Copy()
	}
	parsed := []any{}
	for _, e := range expressions {
		if e == nil {
			continue
		}
		parsed = append(parsed, tMaybeParseProjection(e))
	}
	if existing := inst.GetList("expressions"); len(existing) > 0 {
		parsed = append(append([]any{}, existing...), parsed...)
	}
	inst.Set("expressions", parsed)
	return inst
}

// tSelect mirrors exp.select(*expressions).
func tSelect(expressions ...any) *exp.Expression {
	return tSelectAppend(exp.New(exp.Select), false, expressions...)
}

// tFrom mirrors Select.from_(expression, copy=...): non-From expressions are
// wrapped in From; bare table-name strings parse like Python's "FROM <name>".
func tFrom(instance *exp.Expression, expression any, copy bool) *exp.Expression {
	var fromExpr *exp.Expression
	switch v := expression.(type) {
	case string:
		fromExpr = exp.New(exp.From, "this",
			exp.New(exp.Table, "this", exp.New(exp.Identifier, "this", v, "quoted", false)))
	case *exp.Expression:
		if v.Is(exp.From) {
			fromExpr = v
		} else {
			fromExpr = exp.New(exp.From, "this", v)
		}
	default:
		panic("transforms: tFrom expects a string or expression")
	}
	inst := instance
	if copy {
		inst = instance.Copy()
	}
	inst.Set("from_", fromExpr)
	return inst
}

// tWhere mirrors Query.where(*expressions, append=True, copy=...).
func tWhere(instance *exp.Expression, copy bool, expressions ...*exp.Expression) *exp.Expression {
	var filtered []*exp.Expression
	for _, e := range expressions {
		if e == nil {
			continue
		}
		if e.Is(exp.Where) {
			e = e.This()
		}
		filtered = append(filtered, e)
	}
	if len(filtered) == 0 {
		return instance
	}
	inst := instance
	if copy {
		inst = instance.Copy()
	}
	if existing := inst.GetExpr("where"); existing != nil {
		filtered = append([]*exp.Expression{existing.This()}, filtered...)
	}
	node := tAnd(copy, filtered...)
	inst.Set("where", exp.New(exp.Where, "this", node))
	return inst
}

// tSubquery mirrors Query.subquery(alias, copy=...). alias is nil, a string,
// or a TableAlias expression.
func tSubquery(q *exp.Expression, alias any, copy bool) *exp.Expression {
	inst := q
	if copy {
		inst = q.Copy()
	}
	var aliasVal any
	switch a := alias.(type) {
	case nil:
		aliasVal = nil
	case *exp.Expression:
		aliasVal = a
	case string:
		if a != "" {
			aliasVal = exp.New(exp.TableAlias, "this", tToIdentifier(a, nil, true))
		}
	}
	return exp.New(exp.Subquery, "this", inst, "alias", aliasVal)
}

// tUnion mirrors exp.union(left, right, distinct=..., copy=...).
func tUnion(left, right *exp.Expression, distinct, copy bool) *exp.Expression {
	l, r := left, right
	if copy {
		l, r = left.Copy(), right.Copy()
	}
	return exp.New(exp.Union, "this", l, "expression", r, "distinct", distinct)
}

// tJoinCross mirrors Select.join(expression, join_type="CROSS", copy=...).
func tJoinCross(instance, expression *exp.Expression, copy bool) *exp.Expression {
	join := expression
	if !join.Is(exp.Join) {
		join = exp.New(exp.Join, "this", expression)
	}
	if join.This().Is(exp.Select) {
		join.This().Replace(tSubquery(join.This(), nil, true))
	}
	join.Set("kind", "CROSS")
	inst := instance
	if copy {
		inst = instance.Copy()
	}
	parsed := append(append([]any{}, inst.GetList("joins")...), join)
	inst.Set("joins", parsed)
	return inst
}

// tCast mirrors exp.cast(expression, to, copy=...) for DType targets.
func tCast(expression *exp.Expression, to exp.DType, copy bool) *exp.Expression {
	e := expression
	if copy {
		e = expression.Copy()
	}
	dataType := exp.New(exp.DataType, "this", to)
	if e.Is(exp.Cast) {
		// Python: don't re-cast if the existing cast is to an equivalent type
		// (base-dialect TYPE_MAPPING is the identity for the types used here).
		if existing, ok := e.GetExpr("to").Get("this").(exp.DType); ok && existing == to {
			return e
		}
	}
	c := exp.New(exp.Cast, "this", e, "to", dataType)
	c.SetType(dataType)
	return c
}

// funcKindByName mirrors exp.FUNCTION_BY_NAME (SQL name -> Func kind).
var funcKindByName = sync.OnceValue(func() map[string]exp.Kind {
	m := make(map[string]exp.Kind)
	for k := exp.Kind(1); ; k++ {
		if strings.HasPrefix(k.String(), "Kind(") {
			break
		}
		for _, name := range k.FuncSQLNames() {
			m[name] = k
		}
	}
	return m
})

// tFunc mirrors exp.func(name, *args) for the base dialect: args are copied,
// known function names resolve to their Func kind via from_arg_list, COALESCE
// uses the base parser's build_coalesce, and unknown names become Anonymous.
func tFunc(name string, args ...any) *exp.Expression {
	converted := make([]*exp.Expression, len(args))
	for i, a := range args {
		// maybe_parse(arg, copy=True): expressions are copied, everything
		// else is stringified and parsed.
		switch v := a.(type) {
		case *exp.Expression:
			converted[i] = v.Copy()
		case string:
			converted[i] = tParseSimple(v)
		case int:
			converted[i] = tNumber(v)
		default:
			panic("transforms: tFunc cannot parse argument")
		}
	}
	upper := strings.ToUpper(name)

	switch upper {
	case "COALESCE", "IFNULL", "NVL":
		// parser.build_coalesce
		rest := make([]any, 0)
		for _, e := range converted[1:] {
			rest = append(rest, e)
		}
		return exp.New(exp.Coalesce,
			"this", seqGet(converted, 0),
			"expressions", rest,
			"is_nvl", nil,
			"is_null", nil,
		)
	}

	if kind, ok := funcKindByName()[upper]; ok {
		anyArgs := make([]any, len(converted))
		for i, e := range converted {
			anyArgs[i] = e
		}
		f := exp.FromArgList(kind, anyArgs)
		if msgs := f.ErrorMessages(anyArgs); len(msgs) > 0 {
			panic("transforms: " + msgs[0])
		}
		return f
	}
	return exp.New(exp.Anonymous, "this", name, "expressions", exp.ToList(converted))
}

// tArray mirrors exp.array(*expressions, copy=...).
func tArray(copy bool, expressions ...*exp.Expression) *exp.Expression {
	list := make([]any, 0, len(expressions))
	for _, e := range expressions {
		if copy {
			e = e.Copy()
		}
		list = append(list, e)
	}
	return exp.New(exp.Array, "expressions", list)
}

// tName mirrors Expr.name including the overrides relevant to transforms.
func tName(e *exp.Expression) string {
	switch {
	case e == nil:
		return ""
	case e.Is(exp.Star):
		return "*"
	case e.Is(exp.Null):
		return "NULL"
	case e.Is(exp.Dot):
		return tName(e.Expr())
	case e.Is(exp.From):
		return tName(e.This())
	case e.Is(exp.Placeholder):
		if s := e.Text("this"); s != "" {
			return s
		}
		return "?"
	}
	return e.Text("this")
}

// tAliasOrName mirrors Expr.alias_or_name (From/Join delegate to this).
func tAliasOrName(e *exp.Expression) string {
	if e.Is(exp.From, exp.Join) {
		return tAliasOrName(e.This())
	}
	if alias := e.Alias(); alias != "" {
		return alias
	}
	return tName(e)
}

// tOutputName mirrors Expr.output_name for the node types that can appear as
// projections.
func tOutputName(e *exp.Expression) string {
	switch {
	case e == nil:
		return ""
	case e.Is(exp.Alias):
		return e.Alias()
	case e.Is(exp.Subquery):
		return e.Alias()
	case e.Is(exp.Paren):
		return tName(e.This())
	case e.Is(exp.Bracket):
		if exprs := e.Expressions(); len(exprs) == 1 {
			return tOutputName(exprs[0])
		}
		return ""
	case e.Is(exp.JSONExtractScalar):
		return tOutputName(e.Expr())
	case e.Is(exp.JSONExtract):
		if len(e.Expressions()) == 0 {
			return tOutputName(e.Expr())
		}
		return ""
	case e.Is(exp.Column), e.Is(exp.Literal), e.Is(exp.Identifier), e.Is(exp.Star),
		e.Is(exp.Cast), e.Is(exp.Dot), e.Is(exp.TableColumn):
		return tName(e)
	}
	return ""
}

// tIsStar mirrors Expr.is_star for projection nodes (Star, Column(this=Star),
// Dot chains ending in a star).
func tIsStar(e *exp.Expression) bool {
	if e == nil {
		return false
	}
	if e.Is(exp.Dot) {
		return tIsStar(e.Expr())
	}
	return e.IsStar()
}

// tSelects mirrors Query.selects.
func tSelects(e *exp.Expression) []*exp.Expression {
	switch {
	case e == nil:
		return nil
	case e.Is(exp.Select):
		return e.Expressions()
	case e.Is(exp.SetOperation):
		x := e
		for x.Is(exp.SetOperation) {
			x = x.This().Unnest()
		}
		return tSelects(x)
	case e.Is(exp.Subquery), e.Is(exp.DerivedTable):
		if this := e.This(); this.Is(exp.Query) {
			return tSelects(this)
		}
		return nil
	}
	return nil
}

// tNamedSelects mirrors Select.named_selects (and the generic
// `[s.output_name for s in selects]` fallback for other queries).
func tNamedSelects(e *exp.Expression) []string {
	if e.Is(exp.Select) {
		var selects []string
		for _, s := range e.Expressions() {
			if tAliasOrName(s) != "" {
				selects = append(selects, tOutputName(s))
			} else if s.Is(exp.Aliases) {
				for _, a := range s.Expressions() {
					selects = append(selects, tName(a))
				}
			}
		}
		return selects
	}
	var out []string
	for _, s := range tSelects(e) {
		out = append(out, tOutputName(s))
	}
	return out
}

// tSelectIsStar mirrors Select.is_star.
func tSelectIsStar(e *exp.Expression) bool {
	for _, s := range e.Expressions() {
		if tIsStar(s) {
			return true
		}
	}
	return false
}

// tUnnestNode mirrors Expr.unnest (Subquery override unwraps subqueries,
// the base implementation unwraps parens).
func tUnnestNode(e *exp.Expression) *exp.Expression {
	if e.Is(exp.Subquery) {
		for e.Is(exp.Subquery) {
			e = e.This()
		}
		return e
	}
	return e.Unnest()
}

// bfsLazy walks e like Python's lazy `for node in e.find_all(...)` loops: the
// callback runs on each matching node *before* its children are enqueued, so
// in-loop mutations affect the traversal the same way they do in Python.
func bfsLazy(e *exp.Expression, fn func(*exp.Expression), kinds ...exp.Kind) {
	e.BFS(nil, func(node *exp.Expression) bool {
		if node.Is(kinds...) {
			fn(node)
		}
		return true
	})
}

// reverseChildren yields node's child expressions in reverse arg order
// (mirroring `reversed(node.args.values())` in walk_in_scope).
func reverseChildren(node *exp.Expression, yield func(*exp.Expression) bool) bool {
	keys := node.ArgKeys()
	for i := len(keys) - 1; i >= 0; i-- {
		switch v := node.Get(keys[i]).(type) {
		case []any:
			for j := len(v) - 1; j >= 0; j-- {
				if x, ok := v[j].(*exp.Expression); ok {
					if !yield(x) {
						return false
					}
				}
			}
		case *exp.Expression:
			if !yield(v) {
				return false
			}
		}
	}
	return true
}

// tIsDerivedTable mirrors optimizer.scope._is_derived_table.
func tIsDerivedTable(e *exp.Expression) bool {
	return e.Is(exp.Subquery) &&
		(e.Alias() != "" || e.This().Is(exp.Select, exp.SetOperation))
}

// tIsFromOrJoin mirrors optimizer.scope._is_from_or_join.
func tIsFromOrJoin(e *exp.Expression) bool {
	parent := e.Parent()
	for parent != nil && parent.IsExactly(exp.Subquery) {
		parent = parent.Parent()
	}
	return parent.IsExactly(exp.From, exp.Join)
}

// walkInScope mirrors optimizer.scope.walk_in_scope (prune=None).
func walkInScope(expression *exp.Expression, yield func(*exp.Expression) bool) bool {
	stack := []*exp.Expression{expression}
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		if !yield(node) {
			return false
		}

		if node != expression && node.Is(exp.CTE, exp.Query) &&
			(node.Is(exp.CTE) ||
				(node.Parent().Is(exp.From, exp.Join) && tIsDerivedTable(node)) ||
				node.Parent().Is(exp.UDTF) ||
				node.Is(exp.Select, exp.SetOperation)) {
			if node.Is(exp.Subquery, exp.UDTF) {
				for _, key := range []string{"joins", "laterals", "pivots"} {
					for _, arg := range exp.ExprList(node.GetList(key)) {
						if !walkInScope(arg, yield) {
							return false
						}
					}
				}
			}
			continue
		}

		if !reverseChildren(node, func(x *exp.Expression) bool {
			stack = append(stack, x)
			return true
		}) {
			return false
		}
	}
	return true
}

// findAllInScope mirrors optimizer.scope.find_all_in_scope.
func findAllInScope(expression *exp.Expression, fn func(*exp.Expression), kinds ...exp.Kind) {
	walkInScope(expression, func(node *exp.Expression) bool {
		if node.Is(kinds...) {
			fn(node)
		}
		return true
	})
}

// FindAllInScope exposes optimizer.scope.find_all_in_scope for dialect
// generator transforms (e.g. snowflake's _eliminate_dot_variant_lookup).
func FindAllInScope(expression *exp.Expression, fn func(*exp.Expression), kinds ...exp.Kind) {
	findAllInScope(expression, fn, kinds...)
}

// WalkInScope exposes optimizer.scope.walk_in_scope for dialect generator
// transforms.
func WalkInScope(expression *exp.Expression, yield func(*exp.Expression) bool) {
	walkInScope(expression, yield)
}

// ScopeReferenceNames exposes the source-reference names of a scope (a
// minimal port of `{name for name, _ in Scope(expression).references}`).
func ScopeReferenceNames(expression *exp.Expression) map[string]bool {
	return tScopeReferenceNames(expression)
}

// FindNewName exposes helper.find_new_name.
func FindNewName(taken map[string]bool, base string) string {
	return findNewName(taken, base)
}

// tGetSourceAlias mirrors optimizer.scope._get_source_alias.
func tGetSourceAlias(e *exp.Expression) string {
	aliasName := e.Alias()
	if aliasName == "" {
		if aliasArg := e.GetExpr("alias"); aliasArg.Is(exp.TableAlias) {
			if cols := exp.ExprList(aliasArg.GetList("columns")); len(cols) == 1 {
				aliasName = tName(cols[0])
			}
		}
	}
	return aliasName
}

// tScopeReferenceNames is a minimal local port of
// `{name for name, _ in Scope(expression).references}`: the names of tables,
// derived tables and UDTFs that act as sources of this scope.
func tScopeReferenceNames(expression *exp.Expression) map[string]bool {
	var tables, derivedTables, udtfs []*exp.Expression

	walkInScope(expression, func(node *exp.Expression) bool {
		if node == expression {
			return true
		}
		switch {
		case node.Is(exp.Dot) && tIsStar(node):
		case node.IsExactly(exp.Column):
		case node.Is(exp.Table) && !node.Parent().Is(exp.JoinHint):
			tables = append(tables, node)
		case node.Is(exp.JoinHint):
		case node.IsExactly(exp.Lateral) ||
			(node.Is(exp.UDTF) && node.Parent().Is(exp.From, exp.Join)):
			udtfs = append(udtfs, node)
		case node.Is(exp.CTE):
		case tIsDerivedTable(node) && tIsFromOrJoin(node):
			derivedTables = append(derivedTables, node)
		}
		return true
	})

	names := map[string]bool{}
	for _, t := range tables {
		names[t.AliasOrName()] = true
	}
	for _, e := range derivedTables {
		names[tGetSourceAlias(e)] = true
	}
	for _, e := range udtfs {
		names[tGetSourceAlias(e)] = true
	}
	return names
}

// exprIndex returns the position of target (by identity) in a list arg.
func exprIndex(list []any, target *exp.Expression) int {
	for i, v := range list {
		if x, ok := v.(*exp.Expression); ok && x == target {
			return i
		}
	}
	return -1
}
