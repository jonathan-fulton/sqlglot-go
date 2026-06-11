// Local ports of the sqlglot expression builders and helpers that the
// qualification rules use (exp.alias_, exp.column, exp.and_, exp.func,
// Pivot.output_columns, simplify.simplify_parens, structural equality, ...).
package optimizer

import (
	"strconv"
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/parser"
)

// parseIdentifierName mirrors exp.parse_identifier for string names: simple
// names skip the tokenizer round-trip; anything else is parsed with the
// dialect (falling back to exp.to_identifier on parse errors).
func parseIdentifierName(name string, d *qualifyDialect) *exp.Expression {
	if safeIdentifierName(name) {
		return exp.New(exp.Identifier, "this", name, "quoted", false)
	}
	ident, err := parser.ParseIdentifier(name, d.name)
	if err != nil {
		return exp.ToIdentifier(name, nil)
	}
	return ident
}

// kindHasArg reports whether kind declares an arg named name (Python:
// `"alias" in exp.arg_types`).
func kindHasArg(kind exp.Kind, name string) bool {
	for _, at := range kind.ArgTypes() {
		if at.Name == name {
			return true
		}
	}
	return false
}

// aliasExpr mirrors exp.alias_ for expression inputs: with table=true it
// attaches a TableAlias, otherwise it sets the "alias" arg when the node
// supports one (Window excluded) or wraps the node in an Alias.
func aliasExpr(expression *exp.Expression, aliasName string, table bool) *exp.Expression {
	ident := exp.ToIdentifier(aliasName, nil)

	if table {
		expression.Set("alias", exp.New(exp.TableAlias, "this", ident))
		return expression
	}

	if kindHasArg(expression.Kind(), "alias") && expression.Kind() != exp.Window {
		expression.Set("alias", ident)
		return expression
	}
	return exp.New(exp.Alias, "this", expression, "alias", ident)
}

// newColumn mirrors exp.column(col, table=...): col and table are strings or
// expressions (copied like the Python builder).
func newColumn(col any, table any) *exp.Expression {
	return exp.NewColumn(col, table, nil, nil)
}

// newColumnWithFields mirrors exp.column(col, table=..., fields=[...]):
// fields are chained onto the column with Dots.
func newColumnWithFields(col *exp.Expression, table any, fields []*exp.Expression) *exp.Expression {
	column := exp.NewColumn(col, table, nil, nil)
	if len(fields) == 0 {
		return column
	}
	parts := append([]*exp.Expression{column}, fields...)
	return exp.DotBuild(parts...)
}

// coalesceFunc mirrors exp.func("coalesce", *args).
func coalesceFunc(args []*exp.Expression) *exp.Expression {
	anyArgs := make([]any, len(args))
	for i, a := range args {
		anyArgs[i] = a
	}
	return exp.FromArgList(exp.Coalesce, anyArgs)
}

// andConditions mirrors exp.and_(*conditions, copy=False): operands are
// wrapped in parens when they are Connectors.
func andConditions(conditions []*exp.Expression) *exp.Expression {
	if len(conditions) == 0 {
		return nil
	}
	this := conditions[0]
	if len(conditions) > 1 {
		this = wrapConnector(this)
	}
	for _, expression := range conditions[1:] {
		this = exp.New(exp.And, "this", this, "expression", wrapConnector(expression))
	}
	return this
}

// wrapConnector mirrors exp._wrap(expression, exp.Connector).
func wrapConnector(e *exp.Expression) *exp.Expression {
	if e.Is(exp.Connector) {
		return exp.New(exp.Paren, "this", e)
	}
	return e
}

// eq mirrors `lhs.eq(rhs)`.
func eq(lhs, rhs *exp.Expression) *exp.Expression {
	return exp.New(exp.EQ, "this", lhs, "expression", rhs)
}

// selectStarFrom mirrors exp.select("*").from_(source, copy=False).
func selectStarFrom(source *exp.Expression) *exp.Expression {
	return exp.New(exp.Select,
		"expressions", exp.NewList(exp.New(exp.Star)),
		"from_", exp.New(exp.From, "this", source),
	)
}

// subqueryWrap mirrors Query.subquery(alias, copy=False).
func subqueryWrap(instance *exp.Expression, aliasName string) *exp.Expression {
	var tableAlias *exp.Expression
	if aliasName != "" {
		tableAlias = exp.New(exp.TableAlias, "this", exp.ToIdentifier(aliasName, nil))
	}
	return exp.New(exp.Subquery, "this", instance, "alias", tableAlias)
}

// numberLiteral mirrors exp.Literal.number.
func numberLiteral(n int) *exp.Expression {
	return exp.New(exp.Literal, "this", strconv.Itoa(n), "is_string", false)
}

// qIsIntLiteral mirrors Expr.is_int for the Literal/Neg cases.
func qIsIntLiteral(e *exp.Expression) bool {
	if e == nil {
		return false
	}
	if e.Is(exp.Neg) {
		return qIsIntLiteral(e.This())
	}
	if !e.IsExactly(exp.Literal) || e.GetBool("is_string") {
		return false
	}
	_, err := strconv.Atoi(e.GetString("this"))
	return err == nil
}

// qColumnParts mirrors Column.parts: the catalog, db, table and name parts
// that are present, in that order.
func qColumnParts(column *exp.Expression) []*exp.Expression {
	var parts []*exp.Expression
	for _, key := range []string{"catalog", "db", "table", "this"} {
		if part := column.GetExpr(key); part != nil {
			parts = append(parts, part)
		}
	}
	return parts
}

// dotParts mirrors Dot.parts: the flattened parts of a dotted table/column
// reference.
func dotParts(dot *exp.Expression) []*exp.Expression {
	flat := dot.Flatten(true)
	this, rest := flat[0], flat[1:]

	parts := qColumnParts(this)
	return append(parts, rest...)
}

// partsOf dispatches Expr.parts between the Column and Dot overrides.
func partsOf(e *exp.Expression) []*exp.Expression {
	if e.Is(exp.Dot) {
		return dotParts(e)
	}
	return qColumnParts(e)
}

// qTableParts mirrors Table.parts: catalog, db and this, flattening Dots.
func qTableParts(table *exp.Expression) []*exp.Expression {
	var parts []*exp.Expression
	for _, arg := range []string{"catalog", "db", "this"} {
		part := table.GetExpr(arg)
		if part == nil {
			continue
		}
		if part.Is(exp.Dot) {
			parts = append(parts, part.Flatten(true)...)
		} else {
			parts = append(parts, part)
		}
	}
	return parts
}

// subqueryUnwrap mirrors Subquery.unwrap: walk up while this subquery is a
// plain wrapper and its parent is also a Subquery.
func subqueryUnwrap(subquery *exp.Expression) *exp.Expression {
	expression := subquery
	for expression.SameParent() && subqueryIsWrapper(expression) {
		expression = expression.Parent()
	}
	return expression
}

// subqueryIsWrapper mirrors Subquery.is_wrapper: whether this Subquery acts
// as a simple wrapper around another expression.
func subqueryIsWrapper(subquery *exp.Expression) bool {
	for _, key := range subquery.ArgKeys() {
		if key != "this" && subquery.Get(key) != nil {
			return false
		}
	}
	return true
}

// pivotAliasColumnNames mirrors Pivot.alias_column_names (also valid for any
// node carrying a TableAlias).
func pivotAliasColumnNames(pivot *exp.Expression) []string {
	return aliasColumnNames(pivot)
}

// pivotIsUnpivot mirrors Pivot.unpivot.
func pivotIsUnpivot(pivot *exp.Expression) bool {
	return truthy(pivot.Get("unpivot"))
}

// qPivotOutputColumns mirrors Pivot.output_columns, returning the post-rename
// output column names in order (the Python dict's keys).
func qPivotOutputColumns(pivot *exp.Expression, prePivotColumns []string) []string {
	excluded := map[string]bool{}
	var outputs []string

	if pivotIsUnpivot(pivot) {
		var nameColumns []*exp.Expression
		for _, field := range exp.ExprList(pivot.GetList("fields")) {
			if !field.Is(exp.In) {
				continue
			}
			if field.This().Is(exp.Identifier) {
				nameColumns = append(nameColumns, field.This())
			}
			for _, e := range field.Expressions() {
				for _, c := range e.FindAll(exp.Column) {
					excluded[outputName(c)] = true
				}
			}
		}
		var valueColumns []*exp.Expression
		for _, e := range pivot.Expressions() {
			idents := []*exp.Expression{e}
			if e.Is(exp.Tuple) {
				idents = e.Expressions()
			}
			for _, ident := range idents {
				if ident.Is(exp.Identifier) {
					valueColumns = append(valueColumns, ident)
				}
			}
		}
		for _, i := range append(nameColumns, valueColumns...) {
			outputs = append(outputs, i.Name())
		}
	} else {
		for _, c := range pivot.FindAll(exp.Column) {
			excluded[outputName(c)] = true
		}
		for _, c := range exp.ExprList(pivot.GetList("columns")) {
			outputs = append(outputs, outputName(c))
		}
		if len(outputs) == 0 {
			for _, c := range pivot.Expressions() {
				outputs = append(outputs, aliasOrName(c))
			}
		}
	}

	if len(excluded) == 0 || len(outputs) == 0 {
		return nil
	}

	var preRename []string
	for _, c := range prePivotColumns {
		if !excluded[c] {
			preRename = append(preRename, c)
		}
	}
	preRename = append(preRename, outputs...)

	// `PIVOT(...) AS alias(c1, c2, ...)` renames the operator's output columns
	// positionally from the front.
	postRename := preRename
	if aliasArg := pivot.GetExpr("alias"); aliasArg != nil {
		if renames := exp.ExprList(aliasArg.GetList("columns")); len(renames) > 0 {
			var renameNames []string
			for _, r := range renames {
				renameNames = append(renameNames, r.Name())
			}
			if len(renameNames) < len(preRename) {
				postRename = append(renameNames, preRename[len(renameNames):]...)
			} else {
				postRename = renameNames
			}
		}
	}

	// dict(zip(post_rename, pre_rename)): keys deduplicate keeping the first
	// occurrence, truncated to the shorter list.
	n := len(postRename)
	if len(preRename) < n {
		n = len(preRename)
	}
	seen := map[string]bool{}
	var out []string
	for _, name := range postRename[:n] {
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

// udtfSelects mirrors UDTF.selects (the alias columns), plus Unnest's offset
// override.
func udtfSelects(e *exp.Expression) []*exp.Expression {
	var columns []*exp.Expression
	if aliasArg := e.GetExpr("alias"); aliasArg != nil {
		columns = append(columns, exp.ExprList(aliasArg.GetList("columns"))...)
	}
	if e.Is(exp.Unnest) {
		switch offset := e.Get("offset").(type) {
		case bool:
			if offset {
				columns = append(columns, exp.ToIdentifier("offset", nil))
			}
		case *exp.Expression:
			columns = append(columns, offset)
		}
	}
	return columns
}

// udtfNamedSelects mirrors named_selects for Values/Unnest/Lateral sources.
func udtfNamedSelects(e *exp.Expression) []string {
	selects := udtfSelects(e)
	out := make([]string, 0, len(selects))
	for _, s := range selects {
		out = append(out, outputName(s))
	}
	return out
}

// qSimplifyParens ports simplify.simplify_parens (the only simplify rule the
// qualification cluster uses).
func qSimplifyParens(expression *exp.Expression, d *qualifyDialect) *exp.Expression {
	if !expression.Is(exp.Paren) {
		return expression
	}

	this := expression.This()
	parent := expression.Parent()
	parentIsPredicate := parent.Is(exp.Predicate)

	if this.Is(exp.Select) {
		return expression
	}

	if parent.Is(exp.SubqueryPredicate, exp.Bracket) {
		return expression
	}

	if d.flags.RequiresParenthesizedStructAccess &&
		parent.Is(exp.Dot) &&
		parent.Expr().Is(exp.Identifier, exp.Star) {
		return expression
	}

	if this.Is(exp.Predicate) &&
		!(parentIsPredicate ||
			parent.Is(exp.Neg) ||
			(parent.Is(exp.Binary) && !parent.Is(exp.Connector))) {
		return this
	}

	if !parent.Is(exp.Condition, exp.Binary) ||
		parent.Is(exp.Paren) ||
		(!this.Is(exp.Binary) && !(this.Is(exp.Not, exp.Is) && parentIsPredicate)) ||
		(this.Is(exp.Add) && parent.Is(exp.Add)) ||
		(this.Is(exp.Mul) && parent.Is(exp.Mul)) ||
		(this.Is(exp.Mul) && parent.Is(exp.Add, exp.Sub)) {
		return this
	}

	return expression
}

// qExprEqual mirrors Expression.__eq__/__hash__ structural equality: same
// exact class, args compared recursively where None/False values count as
// absent and strings compare case-insensitively.
func qExprEqual(a, b *exp.Expression) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if a.Kind() != b.Kind() {
		return false
	}

	keys := map[string]bool{}
	for _, k := range a.ArgKeys() {
		keys[k] = true
	}
	for _, k := range b.ArgKeys() {
		keys[k] = true
	}
	for k := range keys {
		if !qArgValueEqual(a.Get(k), b.Get(k)) {
			return false
		}
	}
	return true
}

func argValueSignificant(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case []any:
		return len(x) > 0
	}
	return true
}

func qArgValueEqual(va, vb any) bool {
	if !argValueSignificant(va) && !argValueSignificant(vb) {
		return true
	}
	switch a := va.(type) {
	case *exp.Expression:
		b, ok := vb.(*exp.Expression)
		return ok && qExprEqual(a, b)
	case []any:
		b, ok := vb.([]any)
		if !ok || len(a) != len(b) {
			return false
		}
		for i := range a {
			if !qArgValueEqual(a[i], b[i]) {
				return false
			}
		}
		return true
	case string:
		b, ok := vb.(string)
		return ok && strings.EqualFold(a, b)
	default:
		return va == vb
	}
}

// qSeqGet mirrors helper.seq_get.
func qSeqGet(list []*exp.Expression, i int) *exp.Expression {
	if i >= 0 && i < len(list) {
		return list[i]
	}
	return nil
}

// nameSequence mirrors helper.name_sequence.
func nameSequence(prefix string) func() string {
	i := 0
	return func() string {
		name := prefix + strconv.Itoa(i)
		i++
		return name
	}
}

// dataTypeOf builds DataType(this=dtype).
func dataTypeOf(dtype exp.DType) *exp.Expression {
	return exp.New(exp.DataType, "this", dtype)
}

// dtypeOf returns the DType of a DataType expression ("" when absent).
func dtypeOf(dataType *exp.Expression) exp.DType {
	if dataType == nil {
		return ""
	}
	if dt, ok := dataType.Get("this").(exp.DType); ok {
		return dt
	}
	return ""
}

// qIsType mirrors DataType.is_type for a single DType.
func qIsType(dataType *exp.Expression, dtype exp.DType) bool {
	return dtypeOf(dataType) == dtype
}
