// annotator is a focused stand-in for annotate_types.TypeAnnotator, covering
// only the type information the qualification rules read back:
//
//   - STRUCT types of columns, for struct-star expansion (BigQuery's
//     `t.col.*` and RisingWave's `(col).*`), traced through schema types and
//     CTE/derived-table projections of STRUCT(...) values and array literals.
//   - Element types of UNNEST expressions, which BigQuery's
//     ANNOTATE_ALL_SCOPES pass persists on the Unnest nodes so that the
//     resolver can expand struct fields of unnested sources.
//
// The full TypeAnnotator (coercions, function signatures, etc.) is not
// ported; everything outside this subset simply stays untyped, which only
// affects type-driven rewrites that the qualify fixtures don't exercise.
package optimizer

import (
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/schema"
)

type annotator struct {
	schema  schema.Schema
	dialect *qualifyDialect
}

// annotateScope stands in for TypeAnnotator.annotate_scope for the supported
// subset: it types the scope's qualified columns (and the UNNEST expression
// itself for UDTF scopes), leaving unknown types unset.
func (a *annotator) annotateScope(s *Scope) {
	expression := s.Expression
	if expression.Is(exp.Unnest, exp.Lateral) {
		a.typeOf(expression, s)
		return
	}

	for _, column := range s.Columns() {
		if column.Text("table") != "" {
			a.typeOf(column, s)
		}
	}
	for _, star := range s.Stars() {
		if star.Is(exp.Dot) {
			for _, column := range star.FindAll(exp.Column) {
				if column.Text("table") != "" {
					a.typeOf(column, s)
				}
			}
		}
	}
}

// typeOf computes (and caches on the node) the DataType of e, or nil when it
// cannot be inferred within the supported subset.
func (a *annotator) typeOf(e *exp.Expression, s *Scope) *exp.Expression {
	if e == nil {
		return nil
	}
	if t := e.Type(); t != nil && !qIsType(t, exp.DTypeUNKNOWN) {
		return t
	}

	var t *exp.Expression
	switch {
	case e.IsExactly(exp.Literal):
		switch {
		case e.GetBool("is_string"):
			t = dataTypeOf(exp.DTypeVARCHAR)
		case strings.ContainsAny(e.GetString("this"), ".eE"):
			t = dataTypeOf(exp.DTypeDOUBLE)
		default:
			t = dataTypeOf(exp.DTypeINT)
		}
	case e.Is(exp.Boolean):
		t = dataTypeOf(exp.DTypeBOOLEAN)
	case e.Is(exp.Paren):
		t = a.typeOf(e.This(), s)
	case e.IsExactly(exp.Alias):
		t = a.typeOf(e.This(), s)
	case e.Is(exp.Struct):
		t = a.structType(e, s)
	case e.Is(exp.Array):
		if element := a.typeOf(qSeqGet(e.Expressions(), 0), s); element != nil {
			t = exp.New(exp.DataType,
				"this", exp.DTypeARRAY,
				"expressions", exp.NewList(element.Copy()),
				"nested", true,
			)
		}
	case e.Is(exp.Unnest):
		argType := a.typeOf(qSeqGet(e.Expressions(), 0), s)
		if argType != nil && qIsType(argType, exp.DTypeARRAY) {
			if elements := argType.Expressions(); len(elements) > 0 {
				t = elements[0].Copy()
			}
		} else if argType != nil {
			t = argType.Copy()
		}
	case e.Is(exp.Subquery):
		if sel := qSeqGet(exprSelects(e.This()), 0); sel != nil {
			t = a.typeOf(sel, s)
		}
	case e.Is(exp.Column):
		t = a.columnType(e, s)
	}

	if t != nil {
		e.SetType(t)
	}
	return t
}

// structType mirrors TypeAnnotator._annotate_struct: nil when any field's
// type is unknown.
func (a *annotator) structType(st *exp.Expression, s *Scope) *exp.Expression {
	var fields []any
	for _, expr := range st.Expressions() {
		field := a.structValue(expr, s)
		if field == nil {
			return nil
		}
		fields = append(fields, field)
	}
	return exp.New(exp.DataType,
		"this", exp.DTypeSTRUCT,
		"expressions", fields,
		"nested", true,
	)
}

// structValue mirrors TypeAnnotator._annotate_struct_value: named fields
// become ColumnDefs, anonymous fields contribute their bare DataType.
func (a *annotator) structValue(expr *exp.Expression, s *Scope) *exp.Expression {
	var this *exp.Expression
	kind := a.typeOf(expr, s)

	if aliasArg := expr.GetExpr("alias"); aliasArg != nil {
		// Case: STRUCT(key AS value)
		this = aliasArg.Copy()
	} else if expr.Expr() != nil {
		// Case: STRUCT(key = value) or STRUCT(key := value)
		this = expr.This().Copy()
		kind = a.typeOf(expr.Expr(), s)
	} else if expr.Is(exp.Column) {
		// Case: STRUCT(c)
		this = expr.This().Copy()
	}

	if kind != nil && qIsType(kind, exp.DTypeUNKNOWN) {
		return nil
	}

	if this != nil {
		return exp.New(exp.ColumnDef, "this", this, "kind", kind)
	}

	return kind
}

// columnType resolves a qualified column's type through the scope chain:
// schema lookups for table sources, projection types for scope sources.
func (a *annotator) columnType(column *exp.Expression, s *Scope) *exp.Expression {
	table := column.Text("table")
	if table == "" {
		return nil
	}

	var source Source
	for sc := s; sc != nil; sc = sc.Parent {
		if src, ok := sc.Sources.Get(table); ok {
			source = src
			break
		}
	}

	switch {
	case source.Table != nil:
		colType, err := a.schema.GetColumnType(source.Table, column, "", nil)
		if err == nil && colType != nil && !qIsType(colType, exp.DTypeUNKNOWN) {
			return colType.Copy()
		}
	case source.Scope != nil:
		for _, sel := range exprSelects(source.Scope.Expression) {
			if outputName(sel) != column.Name() {
				continue
			}
			if t := sel.Type(); t != nil && !qIsType(t, exp.DTypeUNKNOWN) {
				return t.Copy()
			}
			if t := a.typeOf(sel.Unalias(), source.Scope); t != nil {
				return t.Copy()
			}
			return nil
		}
	}

	return nil
}
