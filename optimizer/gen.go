package optimizer

// Port of simplify.py's Gen class: a bare-minimum pseudo-SQL generator that
// produces deterministic, sortable, uniq-able keys for expressions without
// the cost of the real generator. gen() drives uniq_sort/sort_comparison.

import (
	"fmt"
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// gen mirrors simplify.gen(expression).
func gen(expression *exp.Expression) string {
	return newGen().gen(expression, false)
}

type genWriter struct {
	stack []any
	sqls  []string
}

func newGen() *genWriter { return &genWriter{} }

func (g *genWriter) gen(expression *exp.Expression, comments bool) string {
	g.stack = []any{expression}
	g.sqls = g.sqls[:0]

	for len(g.stack) > 0 {
		node := g.stack[len(g.stack)-1]
		g.stack = g.stack[:len(g.stack)-1]

		switch n := node.(type) {
		case *exp.Expression:
			if comments && len(n.Comments()) > 0 {
				g.stack = append(g.stack, " /*"+strings.Join(n.Comments(), ",")+"*/")
			}
			if handler, ok := genDispatch[n.Kind().Key()]; ok {
				handler(g, n)
			} else if n.Is(exp.Func) {
				g.function(n)
			} else {
				key := strings.ToUpper(n.Kind().Key())
				if g.args(n, 0) {
					g.stack = append(g.stack, key+" ")
				} else {
					g.stack = append(g.stack, key)
				}
			}
		case []any:
			for i := len(n) - 1; i >= 0; i-- {
				if n[i] != nil {
					g.stack = append(g.stack, n[i], ",")
				}
			}
			if len(n) > 0 {
				g.stack = g.stack[:len(g.stack)-1]
			}
		default:
			if node != nil {
				g.sqls = append(g.sqls, genStr(node))
			}
		}
	}

	return strings.Join(g.sqls, "")
}

// genStr mirrors Python str() for the raw arg values that can be pushed.
func genStr(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case bool:
		if x {
			return "True"
		}
		return "False"
	case exp.DType:
		return "Type." + string(x)
	default:
		return fmt.Sprint(x)
	}
}

type genHandler func(*genWriter, *exp.Expression)

var genDispatch map[string]genHandler

func init() {
	genDispatch = map[string]genHandler{
		"add":   func(g *genWriter, e *exp.Expression) { g.binary(e, " + ") },
		"alias": genAlias,
		"and":   func(g *genWriter, e *exp.Expression) { g.binary(e, " AND ") },
		"anonymous": func(g *genWriter, e *exp.Expression) {
			var name string
			if this, ok := e.ThisValue().(string); ok {
				name = strings.ToUpper(this)
			} else if this, ok := e.ThisValue().(*exp.Expression); ok && this.Is(exp.Identifier) {
				name = this.GetString("this")
				if this.GetBool("quoted") {
					name = `"` + name + `"`
				} else {
					name = strings.ToUpper(name)
				}
			} else {
				panic(fmt.Sprintf("Anonymous.this expects a str or an Identifier, got '%T'.", e.ThisValue()))
			}
			g.stack = append(g.stack, ")", anyList(e.GetList("expressions")), "(", name)
		},
		"between": func(g *genWriter, e *exp.Expression) {
			g.stack = append(g.stack,
				e.Get("high"),
				" AND ",
				e.Get("low"),
				" BETWEEN ",
				e.This(),
			)
		},
		"boolean": func(g *genWriter, e *exp.Expression) {
			if e.GetBool("this") {
				g.stack = append(g.stack, "TRUE")
			} else {
				g.stack = append(g.stack, "FALSE")
			}
		},
		"bracket": func(g *genWriter, e *exp.Expression) {
			g.stack = append(g.stack, "]", anyList(e.GetList("expressions")), "[", e.This())
		},
		"column": func(g *genWriter, e *exp.Expression) {
			parts := columnParts(e)
			for i := len(parts) - 1; i >= 0; i-- {
				g.stack = append(g.stack, parts[i], ".")
			}
			g.stack = g.stack[:len(g.stack)-1]
		},
		"datatype": func(g *genWriter, e *exp.Expression) {
			g.args(e, 1)
			g.stack = append(g.stack, genDataTypeName(e)+" ")
		},
		"div":        func(g *genWriter, e *exp.Expression) { g.binary(e, " / ") },
		"dot":        func(g *genWriter, e *exp.Expression) { g.binary(e, ".") },
		"eq":         func(g *genWriter, e *exp.Expression) { g.binary(e, " = ") },
		"from":       func(g *genWriter, e *exp.Expression) { g.stack = append(g.stack, e.This(), "FROM ") },
		"gt":         func(g *genWriter, e *exp.Expression) { g.binary(e, " > ") },
		"gte":        func(g *genWriter, e *exp.Expression) { g.binary(e, " >= ") },
		"identifier": genIdentifier,
		"ilike":      func(g *genWriter, e *exp.Expression) { g.binary(e, " ILIKE ") },
		"in": func(g *genWriter, e *exp.Expression) {
			g.stack = append(g.stack, ")")
			g.args(e, 1)
			g.stack = append(g.stack, "(", " IN ", e.This())
		},
		"intdiv": func(g *genWriter, e *exp.Expression) { g.binary(e, " DIV ") },
		"is":     func(g *genWriter, e *exp.Expression) { g.binary(e, " IS ") },
		"like":   func(g *genWriter, e *exp.Expression) { g.binary(e, " Like ") },
		"literal": func(g *genWriter, e *exp.Expression) {
			this := e.GetString("this")
			if e.GetBool("is_string") {
				g.stack = append(g.stack, "'"+this+"'")
			} else {
				g.stack = append(g.stack, this)
			}
		},
		"lt":   func(g *genWriter, e *exp.Expression) { g.binary(e, " < ") },
		"lte":  func(g *genWriter, e *exp.Expression) { g.binary(e, " <= ") },
		"mod":  func(g *genWriter, e *exp.Expression) { g.binary(e, " % ") },
		"mul":  func(g *genWriter, e *exp.Expression) { g.binary(e, " * ") },
		"neg":  func(g *genWriter, e *exp.Expression) { g.unary(e, "-") },
		"neq":  func(g *genWriter, e *exp.Expression) { g.binary(e, " <> ") },
		"not":  func(g *genWriter, e *exp.Expression) { g.unary(e, "NOT ") },
		"null": func(g *genWriter, e *exp.Expression) { g.stack = append(g.stack, "NULL") },
		"or":   func(g *genWriter, e *exp.Expression) { g.binary(e, " OR ") },
		"paren": func(g *genWriter, e *exp.Expression) {
			g.stack = append(g.stack, ")", e.This(), "(")
		},
		"sub": func(g *genWriter, e *exp.Expression) { g.binary(e, " - ") },
		"subquery": func(g *genWriter, e *exp.Expression) {
			g.args(e, 2)
			if alias := e.Get("alias"); alias != nil {
				g.stack = append(g.stack, alias)
			}
			g.stack = append(g.stack, ")", e.This(), "(")
		},
		"table": func(g *genWriter, e *exp.Expression) {
			g.args(e, 4)
			if alias := e.Get("alias"); alias != nil {
				g.stack = append(g.stack, alias)
			}
			parts := tableParts(e)
			for i := len(parts) - 1; i >= 0; i-- {
				g.stack = append(g.stack, parts[i], ".")
			}
			g.stack = g.stack[:len(g.stack)-1]
		},
		"tablealias": func(g *genWriter, e *exp.Expression) {
			if columns := e.GetList("columns"); len(columns) > 0 {
				g.stack = append(g.stack, ")", anyList(columns), "(")
			}
			g.stack = append(g.stack, e.This(), " AS ")
		},
		"var": func(g *genWriter, e *exp.Expression) { g.stack = append(g.stack, e.Get("this")) },
	}
}

func genAlias(g *genWriter, e *exp.Expression) {
	g.stack = append(g.stack, e.Get("alias"), " AS ", e.Get("this"))
}

func genIdentifier(g *genWriter, e *exp.Expression) {
	this := e.GetString("this")
	if e.GetBool("quoted") {
		g.stack = append(g.stack, `"`+this+`"`)
	} else {
		g.stack = append(g.stack, this)
	}
}

func genDataTypeName(e *exp.Expression) string {
	if dt, ok := e.Get("this").(exp.DType); ok {
		return string(dt)
	}
	return genStr(e.Get("this"))
}

func (g *genWriter) binary(e *exp.Expression, op string) {
	g.stack = append(g.stack, e.Get("expression"), op, e.Get("this"))
}

func (g *genWriter) unary(e *exp.Expression, op string) {
	g.stack = append(g.stack, e.Get("this"), op)
}

func (g *genWriter) function(e *exp.Expression) {
	values := make([]any, 0, len(e.ArgKeys()))
	for _, k := range e.ArgKeys() {
		values = append(values, e.Get(k))
	}
	g.stack = append(g.stack, ")", values, "(", funcSQLName(e.Kind()))
}

// funcSQLName mirrors Func.sql_name().
func funcSQLName(kind exp.Kind) string {
	names := kind.FuncSQLNames()
	if len(names) > 0 {
		return names[0]
	}
	return strings.ToUpper(kind.Key())
}

// args mirrors Gen._args.
func (g *genWriter) args(node *exp.Expression, argIndex int) bool {
	argTypes := node.Kind().ArgTypes()
	if argIndex > 0 && argIndex <= len(argTypes) {
		argTypes = argTypes[argIndex:]
	}
	var kvs []any
	for _, at := range argTypes {
		v := node.Get(at.Name)
		if v != nil {
			kvs = append(kvs, []any{":" + at.Name, v})
		}
	}
	if len(kvs) > 0 {
		g.stack = append(g.stack, kvs)
		return true
	}
	return false
}

// columnParts mirrors Column.parts (catalog, db, table, name order).
func columnParts(e *exp.Expression) []any {
	var parts []any
	for _, k := range []string{"catalog", "db", "table", "this"} {
		if v := e.Get(k); truthy(v) {
			parts = append(parts, v)
		}
	}
	return parts
}

// tableParts mirrors Table.parts (catalog, db, table order), flattening Dot
// parts.
func tableParts(e *exp.Expression) []any {
	var parts []any
	for _, k := range []string{"catalog", "db", "this"} {
		part := e.GetExpr(k)
		if part == nil {
			if v := e.Get(k); v != nil {
				parts = append(parts, v)
			}
			continue
		}
		if part.Is(exp.Dot) {
			for _, p := range part.Flatten(true) {
				parts = append(parts, p)
			}
		} else {
			parts = append(parts, part)
		}
	}
	return parts
}

func anyList(list []any) []any { return list }
