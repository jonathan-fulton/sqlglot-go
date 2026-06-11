package exp

import (
	"fmt"
	"strings"
)

// Kind identifies an expression's class in the (generated) catalog ported
// from Python's ~1k Expr subclasses. The zero value means "no kind".
type Kind uint16

// String returns the Python class qualname for the kind.
func (k Kind) String() string {
	if int(k) < len(kindNames) {
		return kindNames[k]
	}
	return fmt.Sprintf("Kind(%d)", int(k))
}

// Key returns Python cls.key (the lowercased class name).
func (k Kind) Key() string {
	if int(k) < len(kindKeys) {
		return kindKeys[k]
	}
	return ""
}

// KindByName resolves a Python class qualname to its Kind (0 if unknown).
func KindByName(name string) Kind { return kindByName[name] }

// NumKinds returns the number of generated kinds; valid kinds are
// 1..NumKinds. It supports Go ports of Python's helper.subclasses scans.
func NumKinds() int { return int(numKinds) }

// ArgType describes one declared argument of a kind.
type ArgType struct {
	Name     string
	Required bool
}

// ArgTypes returns the declared args of a kind, in declaration order.
func (k Kind) ArgTypes() []ArgType { return argTypes[k] }

// FuncSQLNames returns the SQL names for Func kinds.
func (k Kind) FuncSQLNames() []string { return funcSQLNames[k] }

// IsVarLenArgs reports whether the kind's last arg is variadic.
func (k Kind) IsVarLenArgs() bool { return varLenArgKinds[k] }

// kindIsa[k] is the set of k's ancestors (including k itself).
var kindIsa = func() []map[Kind]bool {
	isa := make([]map[Kind]bool, numKinds+1)
	for k := Kind(1); k <= numKinds; k++ {
		set := make(map[Kind]bool, len(kindAncestors[k])+1)
		set[k] = true
		for _, a := range kindAncestors[k] {
			set[a] = true
		}
		isa[k] = set
	}
	return isa
}()

// Isa reports whether kind k is sub, or a subclass of sub.
func (k Kind) Isa(sub Kind) bool {
	if k == 0 {
		return false
	}
	return kindIsa[k][sub]
}

// DType mirrors Python's DataType.Type enum; values are the enum value
// strings (e.g. "VARCHAR").
type DType string

// Expression is the single node type for all SQL expressions: a kind plus an
// insertion-ordered args map, mirroring Python's Expr(class, args dict).
//
// Arg values are one of: *Expression, []any (list args), string, bool,
// int/int64, float64, json.Number, DType, or nil.
type Expression struct {
	kind    Kind
	argKeys []string
	args    map[string]any

	parent *Expression
	argKey string
	index  int // position within a list arg; -1 when not in a list

	comments []string // nil mirrors Python None
	typ      *Expression
	meta     map[string]any // nil mirrors Python None
}

// normalizeArg converts typed-nil *Expression values (and nil-element lists)
// into untyped nils so they behave like Python None.
func normalizeArg(v any) any {
	switch x := v.(type) {
	case *Expression:
		if x == nil {
			return nil
		}
	case []*Expression:
		return ToList(x)
	}
	return v
}

// NewList builds a list arg value from items, normalizing typed nils.
func NewList(items ...any) []any {
	out := make([]any, 0, len(items))
	for _, item := range items {
		out = append(out, normalizeArg(item))
	}
	return out
}

// ToList converts a slice of expressions to a list arg value.
func ToList(items []*Expression) []any {
	out := make([]any, 0, len(items))
	for _, item := range items {
		if item == nil {
			out = append(out, nil)
		} else {
			out = append(out, item)
		}
	}
	return out
}

// New creates an expression of the given kind with ordered key/value pairs:
// New(Select, "expressions", list, "where", w). Mirrors Expr(**args): nil
// values are kept (unlike Set, which deletes on nil) and parents are wired.
func New(kind Kind, pairs ...any) *Expression {
	if len(pairs)%2 != 0 {
		panic("exp.New: odd number of key/value pairs")
	}
	e := &Expression{kind: kind, index: -1}
	if len(pairs) > 0 {
		e.args = make(map[string]any, len(pairs)/2)
		for i := 0; i < len(pairs); i += 2 {
			key := pairs[i].(string)
			value := normalizeArg(pairs[i+1])
			if _, exists := e.args[key]; !exists {
				e.argKeys = append(e.argKeys, key)
			}
			e.args[key] = value
			e.setParentFor(key, value, -1)
		}
		applyConstructorHooks(e)
	}
	return e
}

// Kind returns the expression's kind.
func (e *Expression) Kind() Kind { return e.kind }

// Is reports whether e is an instance of kind (including subclassing).
func (e *Expression) Is(kinds ...Kind) bool {
	if e == nil {
		return false
	}
	for _, k := range kinds {
		if e.kind.Isa(k) {
			return true
		}
	}
	return false
}

// IsExactly reports whether e's kind is exactly one of kinds (Python's
// type(e) is X).
func (e *Expression) IsExactly(kinds ...Kind) bool {
	if e == nil {
		return false
	}
	for _, k := range kinds {
		if e.kind == k {
			return true
		}
	}
	return false
}

// Parent returns the parent expression (nil at the root).
func (e *Expression) Parent() *Expression { return e.parent }

// ArgKey returns the key under which e lives in its parent.
func (e *Expression) ArgKey() string { return e.argKey }

// Index returns e's position within a list arg, or -1.
func (e *Expression) Index() int { return e.index }

// ArgKeys returns the arg keys in insertion order. The returned slice must
// not be mutated.
func (e *Expression) ArgKeys() []string { return e.argKeys }

// Get returns the raw arg value for key (nil if absent).
func (e *Expression) Get(key string) any {
	if e == nil || e.args == nil {
		return nil
	}
	return e.args[key]
}

// GetExpr returns the arg as an *Expression (nil if absent or not a node).
func (e *Expression) GetExpr(key string) *Expression {
	v, _ := e.Get(key).(*Expression)
	return v
}

// GetList returns the arg as a list ([]any), or nil.
func (e *Expression) GetList(key string) []any {
	v, _ := e.Get(key).([]any)
	return v
}

// GetBool returns the arg as a bool (false if absent or not a bool).
func (e *Expression) GetBool(key string) bool {
	v, _ := e.Get(key).(bool)
	return v
}

// GetString returns the arg as a string ("" if absent or not a string).
func (e *Expression) GetString(key string) string {
	v, _ := e.Get(key).(string)
	return v
}

// This returns args["this"] as an expression.
func (e *Expression) This() *Expression { return e.GetExpr("this") }

// ThisValue returns the raw args["this"] value.
func (e *Expression) ThisValue() any { return e.Get("this") }

// Expr returns args["expression"] as an expression.
func (e *Expression) Expr() *Expression { return e.GetExpr("expression") }

// Expressions returns args["expressions"] as expressions, skipping
// non-Expression values.
func (e *Expression) Expressions() []*Expression {
	return ExprList(e.GetList("expressions"))
}

// ExprList filters a list arg down to its *Expression elements.
func ExprList(list []any) []*Expression {
	if len(list) == 0 {
		return nil
	}
	out := make([]*Expression, 0, len(list))
	for _, v := range list {
		if x, ok := v.(*Expression); ok {
			out = append(out, x)
		}
	}
	return out
}

// Text mirrors Python Expr.text: string args directly; Identifier/Literal/
// Var nodes' this; Star/Null nodes' name.
func (e *Expression) Text(key string) string {
	field := e.Get(key)
	switch v := field.(type) {
	case string:
		return v
	case *Expression:
		if v.Is(Identifier, Literal, Var) {
			s, _ := v.Get("this").(string)
			return s
		}
		if v.Is(Star, Null) {
			return v.Name()
		}
	}
	return ""
}

// IsString reports whether e is a string Literal.
func (e *Expression) IsString() bool {
	return e.IsExactly(Literal) && e.GetBool("is_string")
}

// IsNumber reports whether e is a number Literal (possibly negated).
func (e *Expression) IsNumber() bool {
	if e == nil {
		return false
	}
	if e.IsExactly(Literal) && !e.GetBool("is_string") {
		return true
	}
	return e.Is(Neg) && e.This().IsNumber()
}

// IsStar mirrors Python Expr.is_star.
func (e *Expression) IsStar() bool {
	if e == nil {
		return false
	}
	return e.Is(Star) || (e.Is(Column) && e.This().Is(Star))
}

// Alias returns the alias arg's name (or text).
func (e *Expression) Alias() string {
	if alias := e.GetExpr("alias"); alias != nil {
		return alias.Name()
	}
	return e.Text("alias")
}

// Name returns text("this").
func (e *Expression) Name() string {
	if e == nil {
		return ""
	}
	return e.Text("this")
}

// AliasOrName returns the alias if set, otherwise the name.
func (e *Expression) AliasOrName() string {
	if alias := e.Alias(); alias != "" {
		return alias
	}
	return e.Name()
}

// Type returns the annotated DataType, mirroring the Python property: data
// types return themselves; casts fall back to their "to" arg.
func (e *Expression) Type() *Expression {
	if e == nil {
		return nil
	}
	if dataTypeKinds[e.kind] {
		return e
	}
	if castKinds[e.kind] && e.typ == nil {
		return e.GetExpr("to")
	}
	return e.typ
}

// SetType sets the annotated type (a DataType expression or nil).
func (e *Expression) SetType(dtype *Expression) { e.typ = dtype }

// RawType returns the annotated type without the cast/data-type fallbacks.
func (e *Expression) RawType() *Expression { return e.typ }

// Comments returns the comments slice (nil mirrors Python None).
func (e *Expression) Comments() []string { return e.comments }

// SetComments replaces the comments slice.
func (e *Expression) SetComments(comments []string) { e.comments = comments }

// Meta returns the metadata map, allocating it on first use (mirrors the
// Python property).
func (e *Expression) Meta() map[string]any {
	if e.meta == nil {
		e.meta = map[string]any{}
	}
	return e.meta
}

// MetaGet reads a meta value without allocating the meta map.
func (e *Expression) MetaGet(key string) any {
	if e.meta == nil {
		return nil
	}
	return e.meta[key]
}

// RawMeta returns the meta map without allocating (nil mirrors None).
func (e *Expression) RawMeta() map[string]any { return e.meta }

// SetRawMeta replaces the meta map.
func (e *Expression) SetRawMeta(meta map[string]any) { e.meta = meta }

// Copy returns a deep copy of e (parent pointers inside the copy are wired;
// the copy itself is a root).
func (e *Expression) Copy() *Expression {
	if e == nil {
		return nil
	}
	root := e.copyInner()
	root.parent = nil
	root.argKey = ""
	root.index = -1
	return root
}

func (e *Expression) copyInner() *Expression {
	c := &Expression{kind: e.kind, index: -1}
	if e.comments != nil {
		c.comments = append([]string(nil), e.comments...)
	}
	if e.typ != nil {
		c.typ = e.typ.Copy()
	}
	if e.meta != nil {
		c.meta = make(map[string]any, len(e.meta))
		for k, v := range e.meta {
			c.meta[k] = v
		}
	}
	if e.args != nil {
		c.args = make(map[string]any, len(e.args))
		c.argKeys = append([]string(nil), e.argKeys...)
		for _, k := range e.argKeys {
			switch v := e.args[k].(type) {
			case *Expression:
				child := v.copyInner()
				child.parent = c
				child.argKey = k
				child.index = -1
				c.args[k] = child
			case []any:
				list := make([]any, len(v))
				for i, item := range v {
					if x, ok := item.(*Expression); ok {
						child := x.copyInner()
						child.parent = c
						child.argKey = k
						child.index = i
						list[i] = child
					} else {
						list[i] = item
					}
				}
				c.args[k] = list
			default:
				c.args[k] = v
			}
		}
	}
	return c
}

// Append adds value to a list arg, creating the list if needed.
func (e *Expression) Append(argKey string, value any) {
	value = normalizeArg(value)
	list, ok := e.args[argKey].([]any)
	if !ok {
		if e.args == nil {
			e.args = map[string]any{}
		}
		if _, exists := e.args[argKey]; !exists {
			e.argKeys = append(e.argKeys, argKey)
		}
		list = nil
	}
	if x, ok := value.(*Expression); ok {
		x.parent = e
		x.argKey = argKey
		x.index = len(list)
	}
	e.args[argKey] = append(list, value)
}

// Set sets an arg, mirroring Python Expr.set (with index=None): nil deletes
// the arg.
func (e *Expression) Set(argKey string, value any) {
	value = normalizeArg(value)
	if value == nil {
		if e.args != nil {
			if _, exists := e.args[argKey]; exists {
				delete(e.args, argKey)
				for i, k := range e.argKeys {
					if k == argKey {
						e.argKeys = append(e.argKeys[:i], e.argKeys[i+1:]...)
						break
					}
				}
			}
		}
		return
	}
	if e.args == nil {
		e.args = map[string]any{}
	}
	if _, exists := e.args[argKey]; !exists {
		e.argKeys = append(e.argKeys, argKey)
	}
	e.args[argKey] = value
	e.setParentFor(argKey, value, -1)
}

// SetIndex mirrors Python Expr.set(arg_key, value, index): it modifies the
// list arg in place at the given index (nil removes the element).
func (e *Expression) SetIndex(argKey string, value any, index int) {
	value = normalizeArg(value)
	list, _ := e.args[argKey].([]any)
	if index < 0 || index >= len(list) || list[index] == nil {
		return
	}

	if value == nil {
		list = append(list[:index], list[index+1:]...)
		for _, v := range list[index:] {
			if x, ok := v.(*Expression); ok {
				x.index--
			}
		}
		e.args[argKey] = list
		return
	}

	if insert, ok := value.([]any); ok {
		newList := make([]any, 0, len(list)-1+len(insert))
		newList = append(newList, list[:index]...)
		newList = append(newList, insert...)
		newList = append(newList, list[index+1:]...)
		list = newList
	} else {
		list[index] = value
	}

	e.args[argKey] = list
	e.setParentFor(argKey, list, -1)
}

func (e *Expression) setParentFor(argKey string, value any, index int) {
	switch v := value.(type) {
	case *Expression:
		v.parent = e
		v.argKey = argKey
		v.index = index
	case []any:
		for i, item := range v {
			if x, ok := item.(*Expression); ok {
				x.parent = e
				x.argKey = argKey
				x.index = i
			}
		}
	}
}

// Depth returns the distance to the root.
func (e *Expression) Depth() int {
	if e.parent != nil {
		return e.parent.Depth() + 1
	}
	return 0
}

// IterExpressions yields child expressions in arg order.
func (e *Expression) IterExpressions(yield func(*Expression) bool) {
	for _, key := range e.argKeys {
		switch v := e.args[key].(type) {
		case []any:
			for _, item := range v {
				if x, ok := item.(*Expression); ok {
					if !yield(x) {
						return
					}
				}
			}
		case *Expression:
			if !yield(v) {
				return
			}
		}
	}
}

func (e *Expression) iterExpressionsReverse(yield func(*Expression) bool) {
	for i := len(e.argKeys) - 1; i >= 0; i-- {
		switch v := e.args[e.argKeys[i]].(type) {
		case []any:
			for j := len(v) - 1; j >= 0; j-- {
				if x, ok := v[j].(*Expression); ok {
					if !yield(x) {
						return
					}
				}
			}
		case *Expression:
			if !yield(v) {
				return
			}
		}
	}
}

// ChildExpressions returns the direct child expressions.
func (e *Expression) ChildExpressions() []*Expression {
	var out []*Expression
	e.IterExpressions(func(x *Expression) bool {
		out = append(out, x)
		return true
	})
	return out
}

// DFS yields e and its descendants depth-first (pre-order). prune may be nil.
func (e *Expression) DFS(prune func(*Expression) bool, yield func(*Expression) bool) {
	stack := []*Expression{e}
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if !yield(node) {
			return
		}
		if prune != nil && prune(node) {
			continue
		}
		node.iterExpressionsReverse(func(x *Expression) bool {
			stack = append(stack, x)
			return true
		})
	}
}

// BFS yields e and its descendants breadth-first. prune may be nil.
func (e *Expression) BFS(prune func(*Expression) bool, yield func(*Expression) bool) {
	queue := []*Expression{e}
	for len(queue) > 0 {
		node := queue[0]
		queue = queue[1:]
		if !yield(node) {
			return
		}
		if prune != nil && prune(node) {
			continue
		}
		node.IterExpressions(func(x *Expression) bool {
			queue = append(queue, x)
			return true
		})
	}
}

// Walk yields e and its descendants (BFS by default, like Python).
func (e *Expression) Walk(bfs bool, yield func(*Expression) bool) {
	if bfs {
		e.BFS(nil, yield)
	} else {
		e.DFS(nil, yield)
	}
}

// Find returns the first descendant (BFS, including e) of one of kinds.
func (e *Expression) Find(kinds ...Kind) *Expression {
	var found *Expression
	e.BFS(nil, func(x *Expression) bool {
		if x.Is(kinds...) {
			found = x
			return false
		}
		return true
	})
	return found
}

// FindAll returns all descendants (BFS, including e) of one of kinds.
func (e *Expression) FindAll(kinds ...Kind) []*Expression {
	var out []*Expression
	e.BFS(nil, func(x *Expression) bool {
		if x.Is(kinds...) {
			out = append(out, x)
		}
		return true
	})
	return out
}

// FindAncestor returns the nearest ancestor of one of kinds.
func (e *Expression) FindAncestor(kinds ...Kind) *Expression {
	ancestor := e.parent
	for ancestor != nil && !ancestor.Is(kinds...) {
		ancestor = ancestor.parent
	}
	return ancestor
}

// ParentSelect returns the nearest Select ancestor.
func (e *Expression) ParentSelect() *Expression { return e.FindAncestor(Select) }

// SameParent reports whether the parent has the same kind as e.
func (e *Expression) SameParent() bool {
	return e.parent != nil && e.parent.kind == e.kind
}

// Root returns the root of the tree.
func (e *Expression) Root() *Expression {
	node := e
	for node.parent != nil {
		node = node.parent
	}
	return node
}

// Unnest removes enclosing parentheses (Expression.unnest). For subqueries it
// mirrors Python's virtual dispatch to Subquery.unnest, returning the first
// non-subquery child instead.
func (e *Expression) Unnest() *Expression {
	node := e
	if node != nil && node.Is(Subquery) {
		for node.Is(Subquery) {
			node = node.This()
		}
		return node
	}
	for node != nil && node.kind == Paren {
		node = node.This()
	}
	return node
}

// Unalias unwraps an Alias node.
func (e *Expression) Unalias() *Expression {
	if e.Is(Alias) {
		return e.This()
	}
	return e
}

// Flatten yields nodes of other kinds beneath chains of e's own kind (e.g.
// flattening nested Ands), unnesting parens unless the node is a subquery.
func (e *Expression) Flatten(unnest bool) []*Expression {
	var out []*Expression
	kind := e.kind
	e.DFS(func(n *Expression) bool {
		return n.parent != nil && n.kind != kind
	}, func(n *Expression) bool {
		if n.kind != kind {
			if unnest && !subqueryKinds[n.kind] {
				out = append(out, n.Unnest())
			} else {
				out = append(out, n)
			}
		}
		return true
	})
	return out
}

// Transform applies fn to every node (DFS) on a copy (or in place when copy
// is false), rebuilding parent links when fn returns a different node.
// Returning nil from fn removes the node.
func (e *Expression) Transform(fn func(*Expression) *Expression, copy bool) *Expression {
	node := e
	if copy {
		node = e.Copy()
	}

	var root *Expression
	var newNode *Expression

	// Python: dfs(prune=lambda n: n is not new_node) — descend only into
	// nodes the callback returned unchanged.
	node.DFS(func(n *Expression) bool { return n != newNode }, func(n *Expression) bool {
		parent, argKey, index := n.parent, n.argKey, n.index
		newNode = fn(n)

		if root == nil {
			root = newNode
		} else if parent != nil && argKey != "" && newNode != n {
			if index >= 0 {
				var v any
				if newNode != nil {
					v = newNode
				}
				parent.SetIndex(argKey, v, index)
			} else if newNode != nil {
				parent.Set(argKey, newNode)
			} else {
				parent.Set(argKey, nil)
			}
		}
		return true
	})

	if root == nil {
		panic("exp.Transform: transformed root to nil")
	}
	return root
}

// Replace swaps e for expression within e's parent and returns expression.
func (e *Expression) Replace(expression *Expression) *Expression {
	parent := e.parent
	if parent == nil || parent == expression {
		return expression
	}

	if key := e.argKey; key != "" {
		if e.index >= 0 {
			var v any
			if expression != nil {
				v = expression
			}
			parent.SetIndex(key, v, e.index)
		} else if expression != nil {
			parent.Set(key, expression)
		} else {
			parent.Set(key, nil)
		}
	}

	if expression != e {
		e.parent = nil
		e.argKey = ""
		e.index = -1
	}
	return expression
}

// Pop removes e from its parent and returns it.
func (e *Expression) Pop() *Expression {
	e.Replace(nil)
	return e
}

// AddComments appends (or prepends) comments, extracting sqlglot.meta
// key=value annotations like Python.
func (e *Expression) AddComments(comments []string, prepend bool) {
	if e.comments == nil {
		e.comments = []string{}
	}
	if len(comments) == 0 {
		return
	}
	for _, comment := range comments {
		if _, metaPart, found := strings.Cut(comment, SQLGlotMeta); found {
			for _, kv := range strings.Split(metaPart, ",") {
				k, v, hasValue := strings.Cut(kv, "=")
				var value any = true
				if hasValue {
					value = toBool(strings.TrimSpace(v))
				}
				e.Meta()[strings.TrimSpace(k)] = value
			}
		}
		if !prepend {
			e.comments = append(e.comments, comment)
		}
	}
	if prepend {
		e.comments = append(append([]string(nil), comments...), e.comments...)
	}
}

// PopComments returns and clears the comments.
func (e *Expression) PopComments() []string {
	comments := e.comments
	e.comments = nil
	if comments == nil {
		return []string{}
	}
	return comments
}

// SQLGlotMeta is the comment marker for inline metadata annotations.
const SQLGlotMeta = "sqlglot.meta"

// toBool mirrors Python helper.to_bool: "true"/"false" parse to bools,
// anything else stays a string.
func toBool(value string) any {
	switch strings.ToLower(value) {
	case "true":
		return true
	case "false":
		return false
	}
	return value
}

// UpdatePositionsFromToken copies a token's position into e's meta.
type PositionToken interface {
	PosLine() int
	PosCol() int
	PosStart() int
	PosEnd() int
}

// UpdatePositions sets line/col/start/end meta, mirroring update_positions.
func (e *Expression) UpdatePositions(line, col, start, end int) *Expression {
	meta := e.Meta()
	meta["line"] = line
	meta["col"] = col
	meta["start"] = start
	meta["end"] = end
	return e
}

// UpdatePositionsFrom copies position meta from another expression.
func (e *Expression) UpdatePositionsFrom(other *Expression) *Expression {
	if other != nil && other.meta != nil {
		meta := e.Meta()
		for _, k := range []string{"line", "col", "start", "end"} {
			if v, ok := other.meta[k]; ok {
				meta[k] = v
			}
		}
	}
	return e
}

// IsPrimitive reports whether the kind is a primitive (skips validation).
func (k Kind) IsPrimitive() bool { return primitiveKinds[k] }

// IsSubquery reports the class-level is_subquery flag.
func (k Kind) IsSubquery() bool { return subqueryKinds[k] }

// IsCast reports the class-level is_cast flag.
func (k Kind) IsCast() bool { return castKinds[k] }

// IsDataType reports the class-level is_data_type flag.
func (k Kind) IsDataType() bool { return dataTypeKinds[k] }

// ErrorMessages mirrors Python Expr.error_messages: missing required args
// and, for Funcs given explicit args, an arg-count check.
func (e *Expression) ErrorMessages(args []any) []string {
	var errors []string
	for _, at := range argTypes[e.kind] {
		if !at.Required {
			continue
		}
		v, ok := e.args[at.Name]
		missing := !ok || v == nil
		if list, isList := v.([]any); isList && len(list) == 0 {
			missing = true
		}
		if missing {
			errors = append(errors, fmt.Sprintf("Required keyword: '%s' missing for %s", at.Name, e.kind))
		}
	}
	if len(args) > 0 && e.Is(Func) && len(args) > len(argTypes[e.kind]) && !varLenArgKinds[e.kind] {
		errors = append(errors, fmt.Sprintf(
			"The number of provided arguments (%d) is greater than the maximum number of supported arguments (%d)",
			len(args), len(argTypes[e.kind])))
	}
	return errors
}
