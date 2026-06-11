// Port of Python sqlglot/optimizer/annotate_types.py: type inference over
// the AST. Methods mirror the Python names (`TypeAnnotator._annotate_binary`
// -> annotateBinary, ...). The expression-metadata tables that Python keeps
// in sqlglot/typing/ live in the typing*.go files of this package.
package optimizer

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jonathanfulton/sqlglot-go/dialect"
	"github.com/jonathanfulton/sqlglot-go/exp"
	"github.com/jonathanfulton/sqlglot-go/parser"
	"github.com/jonathanfulton/sqlglot-go/schema"
)

// bigintExtractDateParts mirrors BIGINT_EXTRACT_DATE_PARTS: EXTRACT/DATE_PART
// specifiers that return BIGINT instead of INT.
var bigintExtractDateParts = map[string]bool{
	"EPOCH_SECOND":      true,
	"EPOCH_MILLISECOND": true,
	"EPOCH_MICROSECOND": true,
	"EPOCH_NANOSECOND":  true,
	"NANOSECOND":        true,
}

// AnnotatorFunc mirrors the "annotator" lambdas of EXPRESSION_METADATA.
type AnnotatorFunc func(a *TypeAnnotator, e *exp.Expression)

// ExprSpec mirrors one EXPRESSION_METADATA value: either an annotator
// callback, a plain DType to return, or a shared DataType expression
// (Python's module-level exp.DataType.from_str values).
type ExprSpec struct {
	Annotator   AnnotatorFunc
	Returns     exp.DType
	ReturnsType *exp.Expression
}

// ExprMetadata mirrors ExprMetadataType: expression class -> annotation spec.
type ExprMetadata map[exp.Kind]ExprSpec

// AnnotateTypesOptions mirrors the optional kwargs of annotate_types.
type AnnotateTypesOptions struct {
	ExpressionMetadata ExprMetadata
	CoercesTo          map[exp.DType]map[exp.DType]bool
	OverwriteTypes     *bool // nil = true (Python default)
}

// AnnotateTypes mirrors annotate_types(expression, schema=..., dialect=...):
// it infers the types of an expression, annotating its AST accordingly.
// schemaArg accepts the schema.EnsureSchema forms (nil, map[string]any,
// *schema.Mapping or a schema.Schema).
func AnnotateTypes(expression *exp.Expression, schemaArg any, dialectName string, opts ...AnnotateTypesOptions) (result *exp.Expression, err error) {
	var opt AnnotateTypesOptions
	if len(opts) > 0 {
		opt = opts[0]
	}

	s, err := schema.EnsureSchema(schemaArg, dialectName)
	if err != nil {
		return nil, err
	}

	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(error); ok {
				result, err = nil, e
				return
			}
			panic(r)
		}
	}()

	annotator, err := NewTypeAnnotator(s, opt)
	if err != nil {
		return nil, err
	}
	return annotator.Annotate(expression, true), nil
}

// coerceDateLiteral mirrors _coerce_date_literal.
func coerceDateLiteral(l, unit *exp.Expression) exp.DType {
	dateText := l.Name()
	isISODate := isISODate(dateText)

	if isISODate && isDateUnit(unit) {
		return exp.DTypeDATE
	}

	// An ISO date is also an ISO datetime, but not vice versa
	if isISODate || isISODatetime(dateText) {
		return exp.DTypeDATETIME
	}

	return exp.DTypeUNKNOWN
}

// coerceDate mirrors _coerce_date.
func coerceDate(l, unit *exp.Expression) exp.DType {
	if !isDateUnit(unit) {
		return exp.DTypeDATETIME
	}
	if t := l.Type(); t != nil {
		return typeThis(t)
	}
	return exp.DTypeUNKNOWN
}

// binaryCoercionFunc mirrors BinaryCoercionFunc.
type binaryCoercionFunc func(a *TypeAnnotator, l, r *exp.Expression) *exp.Expression

type dtypePair [2]exp.DType

// buildCoercesTo mirrors _build_coerces_to: highest-to-lowest type
// precedence, as specified in Spark's docs (ANSI).
func buildCoercesTo() map[exp.DType]map[exp.DType]bool {
	textPrecedence := []exp.DType{
		exp.DTypeTEXT,
		exp.DTypeNVARCHAR,
		exp.DTypeVARCHAR,
		exp.DTypeNCHAR,
		exp.DTypeCHAR,
	}
	numericPrecedence := []exp.DType{
		exp.DTypeDECFLOAT,
		exp.DTypeDOUBLE,
		exp.DTypeFLOAT,
		exp.DTypeBIGDECIMAL,
		exp.DTypeDECIMAL,
		exp.DTypeBIGINT,
		exp.DTypeINT,
		exp.DTypeSMALLINT,
		exp.DTypeTINYINT,
	}
	timelikePrecedence := []exp.DType{
		exp.DTypeTIMESTAMPLTZ,
		exp.DTypeTIMESTAMPTZ,
		exp.DTypeTIMESTAMP,
		exp.DTypeDATETIME,
		exp.DTypeDATE,
	}

	result := map[exp.DType]map[exp.DType]bool{}
	for _, typePrecedence := range [][]exp.DType{textPrecedence, numericPrecedence, timelikePrecedence} {
		coercesTo := map[exp.DType]bool{}
		for _, dataType := range typePrecedence {
			copied := make(map[exp.DType]bool, len(coercesTo))
			for k := range coercesTo {
				copied[k] = true
			}
			result[dataType] = copied
			coercesTo[dataType] = true
		}
	}
	return result
}

// defaultCoercesTo mirrors TypeAnnotator.COERCES_TO (_COERCES_TO).
var defaultCoercesTo = buildCoercesTo()

// defaultBinaryCoercions mirrors TypeAnnotator.BINARY_COERCIONS.
var defaultBinaryCoercions = func() map[dtypePair]binaryCoercionFunc {
	m := map[dtypePair]binaryCoercionFunc{}

	swapAll := func(pairs map[dtypePair]binaryCoercionFunc) {
		for pair, fn := range pairs {
			m[pair] = fn
		}
		for pair, fn := range pairs {
			fn := fn
			m[dtypePair{pair[1], pair[0]}] = func(a *TypeAnnotator, l, r *exp.Expression) *exp.Expression {
				return fn(a, r, l)
			}
		}
	}

	textInterval := map[dtypePair]binaryCoercionFunc{}
	for text := range textTypes {
		textInterval[dtypePair{text, exp.DTypeINTERVAL}] = func(a *TypeAnnotator, l, r *exp.Expression) *exp.Expression {
			return dtExpr(coerceDateLiteral(l, r.GetExpr("unit")))
		}
	}
	swapAll(textInterval)

	// text + numeric will yield the numeric type to match most dialects'
	// semantics
	textNumeric := map[dtypePair]binaryCoercionFunc{}
	for text := range textTypes {
		for numeric := range numericTypes {
			textNumeric[dtypePair{text, numeric}] = func(a *TypeAnnotator, l, r *exp.Expression) *exp.Expression {
				if numericTypes[typeThis(l.Type())] {
					return l.Type()
				}
				return r.Type()
			}
		}
	}
	swapAll(textNumeric)

	swapAll(map[dtypePair]binaryCoercionFunc{
		{exp.DTypeDATE, exp.DTypeINTERVAL}: func(a *TypeAnnotator, l, r *exp.Expression) *exp.Expression {
			return dtExpr(coerceDate(l, r.GetExpr("unit")))
		},
	})

	return m
}()

// scopeSourceKey mirrors the (Scope, source_name) tuples keying
// _scope_source_selects.
type scopeSourceKey struct {
	scope      *Scope
	sourceName string
}

// typeMap is an insertion-ordered map of column name -> type, standing in
// for Python's dict[str, exp.DataType | exp.DType] values.
type typeMap struct {
	keys []string
	vals map[string]*exp.Expression
}

func newTypeMap() *typeMap {
	return &typeMap{vals: map[string]*exp.Expression{}}
}

func (m *typeMap) set(key string, value *exp.Expression) {
	if _, ok := m.vals[key]; !ok {
		m.keys = append(m.keys, key)
	}
	m.vals[key] = value
}

func (m *typeMap) get(key string) *exp.Expression {
	if m == nil {
		return nil
	}
	return m.vals[key]
}

func (m *typeMap) has(key string) bool {
	if m == nil {
		return false
	}
	_, ok := m.vals[key]
	return ok
}

func (m *typeMap) len() int {
	if m == nil {
		return 0
	}
	return len(m.keys)
}

// TypeAnnotator ports the TypeAnnotator class.
type TypeAnnotator struct {
	Schema      schema.Schema
	dialectName string
	flags       *dialect.Flags

	expressionMetadata ExprMetadata
	coercesTo          map[exp.DType]map[exp.DType]bool
	binaryCoercions    map[dtypePair]binaryCoercionFunc

	// Caches the annotated sub-expressions, to ensure we only visit them once
	visited map[*exp.Expression]bool

	// Caches NULL-annotated expressions to set them to UNKNOWN after type
	// inference is completed
	nullExpressions map[*exp.Expression]bool

	// Databricks and Spark >=v3 actually support NULL (i.e., VOID) as a type
	supportsNullType bool

	// Maps an exp.SetOperation (e.g. UNION) to its projection types
	setopColumnTypes map[*exp.Expression]*typeMap

	// When set to false, this enables partial annotation by skipping
	// already-annotated nodes
	overwriteTypes bool

	// Maps (Scope, source_name) to its column projections and types
	scopeSourceSelects map[scopeSourceKey]*typeMap
}

// NewTypeAnnotator mirrors TypeAnnotator.__init__.
func NewTypeAnnotator(s schema.Schema, opt AnnotateTypesOptions) (*TypeAnnotator, error) {
	dialectName := s.DialectName()
	flags := dialect.FlagsFor(dialectName)
	if flags == nil {
		return nil, fmt.Errorf("annotate_types: unknown dialect %q", dialectName)
	}

	expressionMetadata := opt.ExpressionMetadata
	if expressionMetadata == nil {
		expressionMetadata = expressionMetadataFor(dialectName)
	}

	coercesTo := opt.CoercesTo
	if coercesTo == nil {
		coercesTo = flags.CoercesTo
	}
	if coercesTo == nil {
		coercesTo = defaultCoercesTo
	}

	overwriteTypes := true
	if opt.OverwriteTypes != nil {
		overwriteTypes = *opt.OverwriteTypes
	}

	return &TypeAnnotator{
		Schema:             s,
		dialectName:        dialectName,
		flags:              flags,
		expressionMetadata: expressionMetadata,
		coercesTo:          coercesTo,
		binaryCoercions:    defaultBinaryCoercions,
		visited:            map[*exp.Expression]bool{},
		nullExpressions:    map[*exp.Expression]bool{},
		supportsNullType:   flags.SupportsNullType,
		setopColumnTypes:   map[*exp.Expression]*typeMap{},
		overwriteTypes:     overwriteTypes,
		scopeSourceSelects: map[scopeSourceKey]*typeMap{},
	}, nil
}

// Clear mirrors TypeAnnotator.clear.
func (a *TypeAnnotator) Clear() {
	a.visited = map[*exp.Expression]bool{}
	a.nullExpressions = map[*exp.Expression]bool{}
	a.setopColumnTypes = map[*exp.Expression]*typeMap{}
	a.scopeSourceSelects = map[scopeSourceKey]*typeMap{}
}

// setType mirrors _set_type. targetType is a DataType expression or nil.
func (a *TypeAnnotator) setType(expression, targetType *exp.Expression) *exp.Expression {
	prevType := expression.Type()

	dtype := targetType
	if dtype == nil {
		dtype = dtExpr(exp.DTypeUNKNOWN)
	}
	expression.SetType(dtype)
	a.visited[expression] = true

	if !a.supportsNullType && typeThis(expression.Type()) == exp.DTypeNULL {
		a.nullExpressions[expression] = true
	} else if prevType != nil && typeThis(prevType) == exp.DTypeNULL {
		delete(a.nullExpressions, expression)
	}

	return expression
}

// Annotate mirrors TypeAnnotator.annotate. annotateScope=false avoids costly
// scope traversals when only non-column expressions matter (partial type
// inference), e.g., when simplifying in the optimizer.
func (a *TypeAnnotator) Annotate(expression *exp.Expression, annotateScope bool) *exp.Expression {
	if annotateScope {
		for _, scope := range TraverseScope(expression) {
			a.AnnotateScope(scope)
		}
	}

	// This takes care of non-traversable expressions
	a.annotateExpression(expression, nil)

	// Replace NULL type with the default type of the targeted dialect, since
	// the former is not an actual type; it is mostly used to aid type
	// coercion, e.g. in query set operations.
	nullExpressions := make([]*exp.Expression, 0, len(a.nullExpressions))
	for expr := range a.nullExpressions {
		nullExpressions = append(nullExpressions, expr)
	}
	for _, expr := range nullExpressions {
		a.setType(expr, dtExpr(a.flags.DefaultNullType))
	}

	return expression
}

// getScopeSourceSelects mirrors _get_scope_source_selects.
func (a *TypeAnnotator) getScopeSourceSelects(scope *Scope, sourceName string) *typeMap {
	key := scopeSourceKey{scope: scope, sourceName: sourceName}
	if selects, ok := a.scopeSourceSelects[key]; ok {
		return selects
	}

	selects := newTypeMap()
	source := scope.Sources[sourceName]

	if source.IsScope() {
		expression := source.Scope.Expression

		switch {
		case expression.Is(exp.UDTF):
			var values []*exp.Expression

			if expression.Is(exp.Lateral) {
				if expression.This().Is(exp.Explode) {
					values = []*exp.Expression{expression.This().This()}
				}
			} else if expression.Is(exp.Unnest) {
				values = []*exp.Expression{expression}
			} else if !expression.Is(exp.TableFromRows) {
				if first := seqGet(expression.Expressions(), 0); first != nil {
					values = first.Expressions()
				}
			}

			if len(values) == 0 {
				a.scopeSourceSelects[key] = selects
				return selects
			}

			aliasColumns := aliasColumnNames(expression)

			var expType *exp.Expression
			if expression.Is(exp.Unnest) {
				expType = expression.Type()
			} else if expression.Is(exp.Lateral) && expression.This().Is(exp.Explode) {
				expType = expression.This().Type()
			}

			var structType *exp.Expression
			if expType != nil && typeThis(expType) == exp.DTypeSTRUCT {
				structType = expType
			}

			if structType != nil {
				for _, colDef := range structType.Expressions() {
					if colDef.Is(exp.ColumnDef) && colDef.GetExpr("kind") != nil {
						selects.set(colDef.Name(), colDef.GetExpr("kind"))
					}
				}
			} else {
				for i, alias := range aliasColumns {
					if i >= len(values) {
						break
					}
					selects.set(alias, values[i].Type())
				}
			}

		case expression.Is(exp.SetOperation) &&
			len(exprSelects(setopLeft(expression))) == len(exprSelects(setopRight(expression))):
			selects = a.getSetopColumnTypes(expression)

		case expression.Is(exp.Selectable):
			for _, s := range exprSelects(expression) {
				if s.Type() != nil {
					selects.set(aliasOrName(s), s.Type())
				}
			}
		}
	} else {
		var pivots []*exp.Expression
		if source.Table != nil {
			pivots = exp.ExprList(source.Table.GetList("pivots"))
		} else {
			pivots = scope.Pivots()
		}
		for _, pivot := range pivots {
			if aliasOrName(pivot) != sourceName {
				continue
			}
			parent := pivot.Parent()
			var parentSource Source
			if parent != nil {
				parentSource = scope.Sources[aliasOrName(parent)]
			}

			var srcTypes *typeMap
			if parent != nil && parentSource.IsScope() {
				srcTypes = a.getScopeSourceSelects(scope, aliasOrName(parent))
			} else if parent.Is(exp.Table) {
				if ms, ok := a.Schema.(*schema.MappingSchema); ok {
					found, err := ms.Find(parent, false, true)
					if err != nil {
						panic(err)
					}
					srcTypes = mappingToTypeMap(found)
				}
			}
			if srcTypes == nil {
				srcTypes = newTypeMap()
			}

			if truthy(pivot.Get("unpivot")) {
				selects = a.getUnpivotColumnTypes(pivot, srcTypes)
			} else {
				selects = a.getPivotColumnTypes(pivot, srcTypes)
			}
			break
		}
	}

	a.scopeSourceSelects[key] = selects
	return selects
}

// AnnotateScope mirrors TypeAnnotator.annotate_scope.
func (a *TypeAnnotator) AnnotateScope(scope *Scope) {
	if ms, ok := a.Schema.(*schema.MappingSchema); ok {
		for _, tableColumn := range scope.TableColumns() {
			source := scope.Sources[tableColumn.Name()]

			if source.Table != nil {
				found, err := ms.Find(source.Table, false, true)
				if err != nil {
					panic(err)
				}
				columns, ok := found.(*schema.Mapping)
				if !ok {
					continue
				}

				var columnDefs []any
				for _, c := range columns.Keys() {
					kind, _ := columns.Get(c)
					kindExpr, _ := kind.(*exp.Expression)
					columnDefs = append(columnDefs, exp.New(exp.ColumnDef,
						"this", exp.ToIdentifier(c, nil),
						"kind", kindExpr,
					))
				}
				structType := exp.New(exp.DataType,
					"this", exp.DTypeSTRUCT,
					"expressions", columnDefs,
					"nested", true,
				)
				a.setType(tableColumn, structType)
			} else if source.IsScope() && source.Scope.Expression.Is(exp.Query) {
				queryType, _ := source.Scope.Expression.MetaGet("query_type").(*exp.Expression)
				if queryType == nil {
					queryType = dtExpr(exp.DTypeUNKNOWN)
				}
				if typeThis(queryType) == exp.DTypeSTRUCT {
					a.setType(tableColumn, queryType)
				}
			}
		}
	}

	// Iterate through all the expressions of the current scope in
	// post-order, and annotate
	a.annotateExpression(scope.Expression, scope)
	a.fixupOrderByAliases(scope)

	if a.flags.QueryResultsAreStructs && scope.Expression.Is(exp.Query) {
		var columnDefs []any
		unknownKind := false
		for _, sel := range exprSelects(scope.Expression) {
			var kind *exp.Expression
			if sel.Type() != nil {
				kind = sel.Type().Copy()
				if typeThis(kind) == exp.DTypeUNKNOWN {
					unknownKind = true
				}
			}
			columnDefs = append(columnDefs, exp.New(exp.ColumnDef,
				"this", exp.ToIdentifier(outputName(sel), nil),
				"kind", kind,
			))
		}
		structType := exp.New(exp.DataType,
			"this", exp.DTypeSTRUCT,
			"expressions", columnDefs,
			"nested", true,
		)

		if !unknownKind {
			// We don't use `setType` on purpose here. If we annotated the
			// query directly, then using it in other contexts (e.g.,
			// ARRAY(<query>)) could result in incorrect type annotations,
			// i.e., it shouldn't be interpreted as a STRUCT value.
			scope.Expression.Meta()["query_type"] = structType
		}
	}
}

type annotateStackEntry struct {
	expr              *exp.Expression
	childrenAnnotated bool
}

// annotateExpression mirrors _annotate_expression.
func (a *TypeAnnotator) annotateExpression(expression *exp.Expression, scope *Scope) {
	stack := []annotateStackEntry{{expression, false}}

	for len(stack) > 0 {
		entry := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		expr := entry.expr

		if a.visited[expr] ||
			(!a.overwriteTypes && expr.Type() != nil && !isType(expr, exp.DTypeUNKNOWN)) {
			continue // We've already inferred the expression's type
		}

		if !entry.childrenAnnotated {
			stack = append(stack, annotateStackEntry{expr, true})
			expr.IterExpressions(func(childExpr *exp.Expression) bool {
				stack = append(stack, annotateStackEntry{childExpr, false})
				return true
			})
			continue
		}

		if scope != nil && expr.Is(exp.Column) && expr.Text("table") != "" {
			var source Source
			sourceScope := scope
			for sourceScope != nil && source.IsZero() {
				source = sourceScope.Sources[expr.Text("table")]
				if source.IsZero() {
					sourceScope = sourceScope.Parent
				}
			}

			if source.Table != nil {
				tableColType, err := a.Schema.GetColumnType(source.Table, expr, "", nil)
				if err != nil {
					panic(err)
				}
				if typeThis(tableColType) == exp.DTypeUNKNOWN && len(source.Table.GetList("pivots")) > 0 {
					selectsScope := sourceScope
					if selectsScope == nil {
						selectsScope = scope
					}
					tableColType = a.getScopeSourceSelects(selectsScope, expr.Text("table")).get(expr.Name())
					if tableColType == nil {
						tableColType = dtExpr(exp.DTypeUNKNOWN)
					}
				}

				a.setType(expr, tableColType)
			} else if source.IsScope() && sourceScope != nil {
				colType := a.getScopeSourceSelects(sourceScope, expr.Text("table")).get(expr.Name())
				if colType != nil {
					a.setType(expr, colType)
				} else if source.Scope.Expression.Is(exp.Unnest) {
					a.setType(expr, source.Scope.Expression.Type())
				} else {
					a.setType(expr, dtExpr(exp.DTypeUNKNOWN))
				}
			} else if colType := func() *exp.Expression {
				if source.IsZero() && len(scope.Pivots()) > 0 {
					return a.getScopeSourceSelects(scope, expr.Text("table")).get(expr.Name())
				}
				return nil
			}(); colType != nil {
				a.setType(expr, colType)
			} else {
				a.setType(expr, dtExpr(exp.DTypeUNKNOWN))
			}

			if isType(expr, exp.DTypeJSON) {
				if dotParts := metaStrings(expr.MetaGet("dot_parts")); len(dotParts) > 0 {
					// JSON dot access is case sensitive across all dialects,
					// so we need to undo the normalization.
					i := 0
					parent := expr.Parent()
					for parent.Is(exp.Dot) && i < len(dotParts) {
						quoted := true
						parent.Expr().Replace(exp.ToIdentifier(dotParts[i], &quoted))
						i++
						parent = parent.Parent()
					}

					delete(expr.Meta(), "dot_parts")
				}
			}

			if t := expr.Type(); t != nil {
				if nullable, ok := t.Get("nullable").(bool); ok && !nullable {
					expr.Meta()["nonnull"] = true
				}
			}
			continue
		}

		spec, ok := a.expressionMetadata[expr.Kind()]
		switch {
		case ok && spec.Annotator != nil:
			spec.Annotator(a, expr)
		case ok && spec.ReturnsType != nil:
			a.setType(expr, spec.ReturnsType)
		case ok && spec.Returns != "":
			a.setType(expr, dtExpr(spec.Returns))
		default:
			a.setType(expr, dtExpr(exp.DTypeUNKNOWN))
		}
	}
}

// fixupOrderByAliases mirrors _fixup_order_by_aliases.
func (a *TypeAnnotator) fixupOrderByAliases(scope *Scope) {
	query := scope.Expression
	if !query.Is(exp.Query) {
		return
	}

	order := query.GetExpr("order")
	if order == nil {
		return
	}

	// Build alias -> type map from fully-annotated projections (last match
	// wins, consistent with how _expand_alias_refs handles duplicate aliases).
	aliasTypes := map[string]*exp.Expression{}
	for _, sel := range exprSelects(query) {
		if sel.Is(exp.Alias) && sel.This().Type() != nil && !isType(sel.This(), exp.DTypeUNKNOWN) {
			aliasTypes[sel.Alias()] = sel.This().Type()
		}
	}

	if len(aliasTypes) == 0 {
		return
	}

	for _, ordered := range order.Expressions() {
		var aliasCols []*exp.Expression
		for _, c := range ordered.FindAll(exp.Column) {
			if c.Text("table") == "" && aliasTypes[c.Name()] != nil {
				aliasCols = append(aliasCols, c)
			}
		}
		for _, col := range aliasCols {
			a.setType(col, aliasTypes[col.Name()])
		}

		if len(aliasCols) > 0 {
			ordered.BFS(func(n *exp.Expression) bool { return n.Is(exp.Subquery) }, func(node *exp.Expression) bool {
				if !node.Is(exp.Column, exp.Literal) {
					delete(a.visited, node)
				}
				return true
			})
			a.annotateExpression(ordered, scope)
		}
	}
}

// maybeCoerce mirrors _maybe_coerce: returns type2 if type1 can be coerced
// into it, otherwise type1.
//
// If either type is parameterized (e.g. DECIMAL(18, 2) contains two
// parameters), we assume type1 does not coerce into type2, so we also return
// it in this case.
func (a *TypeAnnotator) maybeCoerce(type1, type2 *exp.Expression) *exp.Expression {
	if type1 == nil {
		type1 = dtExpr(exp.DTypeUNKNOWN)
	}
	if type2 == nil {
		type2 = dtExpr(exp.DTypeUNKNOWN)
	}
	if len(type1.Expressions()) > 0 {
		return type1
	}
	type1Value := typeThis(type1)

	if len(type2.Expressions()) > 0 {
		return type2
	}
	type2Value := typeThis(type2)

	// We propagate the UNKNOWN type upwards if found
	if type1Value == exp.DTypeUNKNOWN || type2Value == exp.DTypeUNKNOWN {
		return dtExpr(exp.DTypeUNKNOWN)
	}

	if type1Value == exp.DTypeNULL {
		return dtExpr(type2Value)
	}
	if type2Value == exp.DTypeNULL {
		return dtExpr(type1Value)
	}

	if a.coercesTo[type1Value][type2Value] {
		return dtExpr(type2Value)
	}
	return dtExpr(type1Value)
}

// getSetopColumnTypes mirrors _get_setop_column_types: computes and returns
// the coerced column types for a SetOperation (UNION, INTERSECT, EXCEPT,
// ...), coercing types across left and right operands for all projections.
func (a *TypeAnnotator) getSetopColumnTypes(setop *exp.Expression) *typeMap {
	if cached, ok := a.setopColumnTypes[setop]; ok {
		return cached
	}

	colTypes := newTypeMap()

	// Validate that left and right have same number of projections
	left, right := exprSelects(setopLeft(setop)), exprSelects(setopRight(setop))
	if !(setop.Is(exp.SetOperation) && len(left) > 0 && len(right) > 0 && len(left) == len(right)) {
		return colTypes
	}

	// Process a chain / sub-tree of set operations
	setop.BFS(func(n *exp.Expression) bool {
		return !n.Is(exp.SetOperation, exp.Subquery)
	}, func(setOp *exp.Expression) bool {
		if !setOp.Is(exp.SetOperation) {
			return true
		}

		setopCols := newTypeMap()
		if truthy(setOp.Get("by_name")) {
			rTypeBySelect := map[string]*exp.Expression{}
			for _, s := range exprSelects(setopRight(setOp)) {
				rTypeBySelect[aliasOrName(s)] = s.Type()
			}
			for _, s := range exprSelects(setopLeft(setOp)) {
				rType := rTypeBySelect[aliasOrName(s)]
				if rType == nil {
					rType = dtExpr(exp.DTypeUNKNOWN)
				}
				setopCols.set(aliasOrName(s), a.maybeCoerce(s.Type(), rType))
			}
		} else {
			ls, rs := exprSelects(setopLeft(setOp)), exprSelects(setopRight(setOp))
			for i := 0; i < len(ls) && i < len(rs); i++ {
				setopCols.set(aliasOrName(ls[i]), a.maybeCoerce(ls[i].Type(), rs[i].Type()))
			}
		}

		// Coerce intermediate results with the previously registered types,
		// if they exist
		for _, colName := range setopCols.keys {
			prev := colTypes.get(colName)
			if prev == nil {
				prev = dtExpr(exp.DTypeNULL)
			}
			colTypes.set(colName, a.maybeCoerce(setopCols.get(colName), prev))
		}
		return true
	})

	a.setopColumnTypes[setop] = colTypes
	return colTypes
}

// getUnpivotColumnTypes mirrors _get_unpivot_column_types.
func (a *TypeAnnotator) getUnpivotColumnTypes(pivot *exp.Expression, srcTypes *typeMap) *typeMap {
	newTypes := newTypeMap()

	for _, field := range exp.ExprList(pivot.GetList("fields")) {
		fieldCol := field.This()
		first := seqGet(field.Expressions(), 0)

		var inSrc *exp.Expression
		if first.Is(exp.PivotAlias) && first.GetExpr("alias") != nil {
			newTypes.set(fieldCol.Name(), first.GetExpr("alias").Type())
			inSrc = first.This()
		} else {
			newTypes.set(fieldCol.Name(), dtExpr(exp.DTypeVARCHAR))
			inSrc = first
		}

		inCols := []*exp.Expression{inSrc}
		if inSrc.Is(exp.Tuple) {
			inCols = inSrc.Expressions()
		}
		valExpr := seqGet(pivot.Expressions(), 0)
		valCols := []*exp.Expression{valExpr}
		if valExpr.Is(exp.Tuple) {
			valCols = valExpr.Expressions()
		}
		for i := 0; i < len(valCols) && i < len(inCols); i++ {
			if valCols[i] == nil || inCols[i] == nil {
				continue
			}
			newTypes.set(outputName(valCols[i]), inCols[i].Type())
		}
	}

	result := newTypeMap()
	for _, pair := range pivotOutputColumns(pivot, srcTypes.keys) {
		type_ := newTypes.get(pair[0])
		if type_ == nil {
			type_ = srcTypes.get(pair[0])
		}
		if type_ != nil {
			result.set(pair[0], type_)
		}
	}
	return result
}

// getPivotColumnTypes mirrors _get_pivot_column_types.
func (a *TypeAnnotator) getPivotColumnTypes(pivot *exp.Expression, srcTypes *typeMap) *typeMap {
	firstField := seqGet(exp.ExprList(pivot.GetList("fields")), 0)
	if !firstField.Is(exp.In) {
		panic(&OptimizeError{Message: fmt.Sprintf("Expected In expression for pivot field, got %s", firstField.Kind())})
	}

	pivotConstants := firstField.Expressions()

	// The first aggColsOffset entries are source columns that pass through
	// the PIVOT unchanged; the rest are the aggregated columns, one per
	// combination of IN value and aggregate function.
	outputToSrc := pivotOutputColumns(pivot, srcTypes.keys)

	var aggTypes []*exp.Expression
	for _, agg := range pivot.Expressions() {
		if agg.Is(exp.Alias) {
			aggTypes = append(aggTypes, agg.This().Type())
		} else {
			aggTypes = append(aggTypes, agg.Type())
		}
	}
	aggColsOffset := len(outputToSrc) - len(pivotConstants)*len(aggTypes)
	if aggColsOffset < 0 {
		panic(&OptimizeError{Message: fmt.Sprintf("Negative pivot column offset: %d", aggColsOffset)})
	}

	newTypes := newTypeMap()

	for _, pair := range outputToSrc[:aggColsOffset] {
		if type_ := srcTypes.get(pair[1]); type_ != nil {
			newTypes.set(pair[0], type_)
		}
	}

	aggCols := outputToSrc[aggColsOffset:]
	for i, pair := range aggCols {
		if i >= len(pivotConstants)*len(aggTypes) {
			break
		}
		if aggType := aggTypes[i%len(aggTypes)]; aggType != nil {
			newTypes.set(pair[0], aggType)
		}
	}

	return newTypes
}

// annotateBinary mirrors _annotate_binary.
func (a *TypeAnnotator) annotateBinary(expression *exp.Expression) *exp.Expression {
	left, right := expression.This(), expression.Expr()
	if left == nil || right == nil {
		// Python logs a warning for badly formed binary expressions.
		a.setType(expression, nil)
		return expression
	}

	leftType, rightType := typeThis(left.Type()), typeThis(right.Type())

	if expression.Is(exp.Connector, exp.Predicate) {
		a.setType(expression, dtExpr(exp.DTypeBOOLEAN))
	} else if coercion, ok := a.binaryCoercions[dtypePair{leftType, rightType}]; ok {
		a.setType(expression, coercion(a, left, right))
	} else {
		a.annotateByArgs(expression, []any{left, right}, false, false)
	}

	if expression.Is(exp.Is) ||
		(left.MetaGet("nonnull") == true && right.MetaGet("nonnull") == true) {
		expression.Meta()["nonnull"] = true
	}

	return expression
}

// annotateUnary mirrors _annotate_unary.
func (a *TypeAnnotator) annotateUnary(expression *exp.Expression) *exp.Expression {
	if expression.Is(exp.Not) {
		a.setType(expression, dtExpr(exp.DTypeBOOLEAN))
	} else {
		a.setType(expression, expression.This().Type())
	}

	if expression.This().MetaGet("nonnull") == true {
		expression.Meta()["nonnull"] = true
	}

	return expression
}

// annotateLiteral mirrors _annotate_literal.
func (a *TypeAnnotator) annotateLiteral(expression *exp.Expression) *exp.Expression {
	if expression.IsString() {
		a.setType(expression, dtExpr(exp.DTypeVARCHAR))
	} else if isIntLiteral(expression) {
		a.setType(expression, dtExpr(exp.DTypeINT))
	} else {
		a.setType(expression, dtExpr(exp.DTypeDOUBLE))
	}

	expression.Meta()["nonnull"] = true

	return expression
}

// annotateByArgs mirrors _annotate_by_args; args entries are arg-key strings,
// *exp.Expression values or []*exp.Expression slices.
func (a *TypeAnnotator) annotateByArgs(expression *exp.Expression, args []any, promote, array bool) *exp.Expression {
	var literalType, nonLiteralType, nestedType *exp.Expression

	for _, arg := range args {
		var expressions []*exp.Expression
		switch v := arg.(type) {
		case string:
			expressions = ensureExprList(expression.Get(v))
		case *exp.Expression:
			if v != nil {
				expressions = []*exp.Expression{v}
			}
		case []*exp.Expression:
			expressions = v
		}

		for _, expr := range expressions {
			exprType := expr.Type()

			if exprType == nil || typeThis(exprType) == exp.DTypeUNKNOWN {
				a.setType(expression, dtExpr(exp.DTypeUNKNOWN))
				return expression
			}

			if nestedType != nil {
				continue
			}

			// Stop coercing at the first nested data type found
			if truthy(exprType.Get("nested")) {
				nestedType = exprType
			} else if expr.Is(exp.Literal) {
				if literalType == nil {
					literalType = exprType
				}
				literalType = a.maybeCoerce(literalType, exprType)
			} else {
				if nonLiteralType == nil {
					nonLiteralType = exprType
				}
				nonLiteralType = a.maybeCoerce(nonLiteralType, exprType)
			}
		}
	}

	var resultType *exp.Expression

	if nestedType != nil {
		resultType = nestedType
	} else if literalType != nil && nonLiteralType != nil {
		if a.flags.PrioritizeNonLiteralTypes {
			literalThisType := typeThis(literalType)
			nonLiteralThisType := typeThis(nonLiteralType)
			if (integerTypes[literalThisType] && integerTypes[nonLiteralThisType]) ||
				(realTypes[literalThisType] && realTypes[nonLiteralThisType]) {
				resultType = nonLiteralType
			}
		}
	} else {
		resultType = literalType
		if resultType == nil {
			resultType = nonLiteralType
		}
		if resultType == nil {
			resultType = dtExpr(exp.DTypeUNKNOWN)
		}
	}

	if resultType == nil {
		resultType = a.maybeCoerce(nonLiteralType, literalType)
	}
	a.setType(expression, resultType)

	if promote {
		if integerTypes[typeThis(expression.Type())] {
			a.setType(expression, dtExpr(exp.DTypeBIGINT))
		} else if floatTypes[typeThis(expression.Type())] {
			a.setType(expression, dtExpr(exp.DTypeDOUBLE))
		}
	}

	if array {
		a.setType(expression, exp.New(exp.DataType,
			"this", exp.DTypeARRAY,
			"expressions", exp.NewList(expression.Type()),
			"nested", true,
		))
	}

	return expression
}

// annotateTimeunit mirrors _annotate_timeunit.
func (a *TypeAnnotator) annotateTimeunit(expression *exp.Expression) *exp.Expression {
	var datatype exp.DType
	thisType := typeThis(expression.This().Type())
	if textTypes[thisType] {
		datatype = coerceDateLiteral(expression.This(), expression.GetExpr("unit"))
	} else if temporalTypes[thisType] {
		datatype = coerceDate(expression.This(), expression.GetExpr("unit"))
	} else {
		datatype = exp.DTypeUNKNOWN
	}

	a.setType(expression, dtExpr(datatype))
	return expression
}

// annotateBracket mirrors _annotate_bracket.
func (a *TypeAnnotator) annotateBracket(expression *exp.Expression) *exp.Expression {
	bracketArg := seqGet(expression.Expressions(), 0)
	this := expression.This()

	switch {
	case bracketArg.Is(exp.Slice):
		a.setType(expression, this.Type())
	case typeThis(this.Type()) == exp.DTypeARRAY:
		a.setType(expression, seqGet(this.Type().Expressions(), 0))
	case this.Is(exp.Map, exp.VarMap) && exprIndex(mapKeys(this), bracketArg) >= 0:
		index := exprIndex(mapKeys(this), bracketArg)
		value := seqGet(mapValues(this), index)
		if value != nil {
			a.setType(expression, value.Type())
		} else {
			a.setType(expression, nil)
		}
	default:
		a.setType(expression, dtExpr(exp.DTypeUNKNOWN))
	}

	return expression
}

// annotateDiv mirrors _annotate_div.
func (a *TypeAnnotator) annotateDiv(expression *exp.Expression) *exp.Expression {
	leftType := typeThis(expression.This().Type())
	rightType := typeThis(expression.Expr().Type())

	if truthy(expression.Get("typed")) && integerTypes[leftType] && integerTypes[rightType] {
		a.setType(expression, dtExpr(exp.DTypeBIGINT))
	} else {
		a.setType(expression, a.maybeCoerce(dtExpr(leftType), dtExpr(rightType)))
		if expression.Type() != nil && !realTypes[typeThis(expression.Type())] {
			a.setType(expression, a.maybeCoerce(expression.Type(), dtExpr(exp.DTypeDOUBLE)))
		}
	}

	return expression
}

// annotateDot mirrors _annotate_dot.
func (a *TypeAnnotator) annotateDot(expression *exp.Expression) *exp.Expression {
	a.setType(expression, nil)

	// Propagate type from qualified UDF calls (e.g., db.my_udf(...))
	if expression.Expr().Is(exp.Anonymous) {
		a.setType(expression, expression.Expr().Type())
		return expression
	}

	thisType := expression.This().Type()

	if thisType != nil && typeThis(thisType) == exp.DTypeSTRUCT {
		for _, e := range thisType.Expressions() {
			if e.Name() == expression.Expr().Name() {
				a.setType(expression, e.GetExpr("kind"))
				break
			}
		}
	}

	return expression
}

// annotateExplode mirrors _annotate_explode.
func (a *TypeAnnotator) annotateExplode(expression *exp.Expression) *exp.Expression {
	a.setType(expression, seqGet(typeExpressions(expression.This().Type()), 0))
	return expression
}

// annotateUnnest mirrors _annotate_unnest.
func (a *TypeAnnotator) annotateUnnest(expression *exp.Expression) *exp.Expression {
	child := seqGet(expression.Expressions(), 0)

	var exprType *exp.Expression
	if child != nil && isType(child, exp.DTypeARRAY) {
		exprType = seqGet(child.Type().Expressions(), 0)
	}

	a.setType(expression, exprType)
	return expression
}

// annotateSubquery mirrors _annotate_subquery: for scalar subqueries
// (subqueries with a single projection), infer the type from that single
// projection. This allows type propagation in cases like:
// SELECT (SELECT 1 AS c) AS c
func (a *TypeAnnotator) annotateSubquery(expression *exp.Expression) *exp.Expression {
	query := unnestNode(expression)

	if query.Is(exp.Query) {
		selects := exprSelects(query)
		if len(selects) == 1 {
			a.setType(expression, selects[0].Type())
			return expression
		}
	}

	a.setType(expression, dtExpr(exp.DTypeUNKNOWN))
	return expression
}

// annotateStructValue mirrors _annotate_struct_value; it returns the struct
// field expression (a DataType or ColumnDef) and whether it is known.
func (a *TypeAnnotator) annotateStructValue(expression *exp.Expression) (*exp.Expression, bool) {
	// Case: STRUCT(key AS value)
	var this *exp.Expression
	kind := expression.Type()

	if alias := expression.GetExpr("alias"); alias != nil {
		this = alias.Copy()
	} else if expression.Expr() != nil {
		// Case: STRUCT(key = value) or STRUCT(key := value)
		this = expression.This().Copy()
		kind = expression.Expr().Type()
	} else if expression.Is(exp.Column) {
		// Case: STRUCT(c)
		this = expression.This().Copy()
	}

	if kind != nil && typeThis(kind) == exp.DTypeUNKNOWN {
		return nil, false
	}

	if this != nil {
		return exp.New(exp.ColumnDef, "this", this, "kind", kind), true
	}

	return kind, true
}

// annotateStruct mirrors _annotate_struct.
func (a *TypeAnnotator) annotateStruct(expression *exp.Expression) *exp.Expression {
	var expressions []any
	for _, expr := range expression.Expressions() {
		structFieldType, ok := a.annotateStructValue(expr)
		if !ok {
			a.setType(expression, nil)
			return expression
		}

		expressions = append(expressions, structFieldType)
	}

	a.setType(expression, exp.New(exp.DataType,
		"this", exp.DTypeSTRUCT,
		"expressions", expressions,
		"nested", true,
	))
	return expression
}

// annotateMap mirrors _annotate_map.
func (a *TypeAnnotator) annotateMap(expression *exp.Expression) *exp.Expression {
	keys := expression.GetExpr("keys")
	values := expression.GetExpr("values")

	mapType := exp.New(exp.DataType, "this", exp.DTypeMAP)
	if keys.Is(exp.Array) && values.Is(exp.Array) {
		keyType := seqGet(typeExpressions(keys.Type()), 0)
		valueType := seqGet(typeExpressions(values.Type()), 0)

		if keyType != nil && valueType != nil {
			mapType.Set("expressions", exp.NewList(keyType, valueType))
			mapType.Set("nested", true)
		}
	}

	a.setType(expression, mapType)
	return expression
}

// annotateToMap mirrors _annotate_to_map.
func (a *TypeAnnotator) annotateToMap(expression *exp.Expression) *exp.Expression {
	mapType := exp.New(exp.DataType, "this", exp.DTypeMAP)
	arg := expression.This()
	if isType(arg, exp.DTypeSTRUCT) {
		for _, colDef := range arg.Type().Expressions() {
			kind := colDef.GetExpr("kind")
			mapType.Set("expressions", exp.NewList(dtExpr(exp.DTypeVARCHAR), kind))
			mapType.Set("nested", true)
			break
		}
	}

	a.setType(expression, mapType)
	return expression
}

// annotateExtract mirrors _annotate_extract.
func (a *TypeAnnotator) annotateExtract(expression *exp.Expression) *exp.Expression {
	part := expression.Name()
	switch {
	case part == "TIME":
		a.setType(expression, dtExpr(exp.DTypeTIME))
	case part == "DATE":
		a.setType(expression, dtExpr(exp.DTypeDATE))
	case bigintExtractDateParts[part]:
		a.setType(expression, dtExpr(exp.DTypeBIGINT))
	default:
		a.setType(expression, dtExpr(exp.DTypeINT))
	}
	return expression
}

// annotateWithinGroup mirrors _annotate_within_group.
func (a *TypeAnnotator) annotateWithinGroup(expression *exp.Expression) *exp.Expression {
	if expression.This().Is(exp.PercentileDisc) {
		order := expression.GetExpr("expression")
		var orderExpressions []*exp.Expression
		if order != nil {
			orderExpressions = order.Expressions()
		}
		var sortType *exp.Expression
		if len(orderExpressions) > 0 {
			sortType = orderExpressions[0].This().Type()
		} else {
			sortType = dtExpr(exp.DTypeUNKNOWN)
		}
		a.setType(expression, sortType)
		return expression
	}

	return a.annotateByArgs(expression, []any{"this"}, false, false)
}

// annotateByArrayElement mirrors _annotate_by_array_element.
func (a *TypeAnnotator) annotateByArrayElement(expression *exp.Expression) *exp.Expression {
	arrayArg := expression.This()
	if typeThis(arrayArg.Type()) == exp.DTypeARRAY {
		elementType := seqGet(arrayArg.Type().Expressions(), 0)
		if elementType == nil {
			elementType = dtExpr(exp.DTypeUNKNOWN)
		}
		a.setType(expression, elementType)
	} else {
		a.setType(expression, dtExpr(exp.DTypeUNKNOWN))
	}

	return expression
}

// ---------------------------------------------------------------------------
// Local ports of the exp/helper utilities annotate_types.py relies on.
// ---------------------------------------------------------------------------

// dtExpr mirrors DType.into_expr(): a fresh DataType expression.
func dtExpr(t exp.DType) *exp.Expression {
	if t == "" {
		t = exp.DTypeUNKNOWN
	}
	return exp.New(exp.DataType, "this", t)
}

// typeThis returns the DType behind a DataType expression ("" for nil).
func typeThis(t *exp.Expression) exp.DType {
	if t == nil {
		return ""
	}
	v, _ := t.Get("this").(exp.DType)
	return v
}

// typeExpressions returns t.expressions (nil-safe).
func typeExpressions(t *exp.Expression) []*exp.Expression {
	if t == nil {
		return nil
	}
	return t.Expressions()
}

// isType mirrors Expr.is_type for plain DType comparisons.
func isType(e *exp.Expression, dtypes ...exp.DType) bool {
	t := e.Type()
	if t == nil {
		return false
	}
	this := typeThis(t)
	for _, dt := range dtypes {
		if this == dt {
			return true
		}
	}
	return false
}

// seqGet mirrors helper.seq_get.
func seqGet(seq []*exp.Expression, index int) *exp.Expression {
	if index < 0 || index >= len(seq) {
		return nil
	}
	return seq[index]
}

// ensureExprList mirrors ensure_list over a raw arg value, keeping only
// expressions.
func ensureExprList(v any) []*exp.Expression {
	switch x := v.(type) {
	case nil:
		return nil
	case *exp.Expression:
		if x == nil {
			return nil
		}
		return []*exp.Expression{x}
	case []any:
		return exp.ExprList(x)
	}
	return nil
}

// isIntLiteral mirrors Literal.is_int for non-negated literals.
func isIntLiteral(e *exp.Expression) bool {
	if e.GetBool("is_string") {
		return false
	}
	name := e.Name()
	if name == "" {
		return false
	}
	for _, ch := range name {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return true
}

// isISODate mirrors helper.is_iso_date (datetime.date.fromisoformat).
func isISODate(text string) bool {
	_, err := time.Parse("2006-01-02", text)
	return err == nil
}

// isoDatetimeLayouts covers the datetime.fromisoformat forms that show up in
// SQL literals.
var isoDatetimeLayouts = []string{
	"2006-01-02",
	"2006-01-02 15:04:05",
	"2006-01-02T15:04:05",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02T15:04:05.999999999",
	"2006-01-02 15:04:05Z07:00",
	"2006-01-02T15:04:05Z07:00",
	"2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02T15:04:05.999999999Z07:00",
	"2006-01-02 15:04",
	"2006-01-02T15:04",
}

// isISODatetime mirrors helper.is_iso_datetime.
func isISODatetime(text string) bool {
	for _, layout := range isoDatetimeLayouts {
		if _, err := time.Parse(layout, text); err == nil {
			return true
		}
	}
	return false
}

// dateUnits mirrors helper.DATE_UNITS.
var dateUnits = map[string]bool{
	"day":        true,
	"week":       true,
	"month":      true,
	"quarter":    true,
	"year":       true,
	"year_month": true,
}

// isDateUnit mirrors helper.is_date_unit.
func isDateUnit(expression *exp.Expression) bool {
	return expression != nil && dateUnits[strings.ToLower(exprName(expression))]
}

// setopLeft / setopRight mirror SetOperation.left/right.
func setopLeft(setop *exp.Expression) *exp.Expression  { return setop.This() }
func setopRight(setop *exp.Expression) *exp.Expression { return setop.Expr() }

// mapKeys / mapValues mirror Map.keys/values and VarMap.keys/values.
func mapKeys(e *exp.Expression) []*exp.Expression {
	if keys := e.GetExpr("keys"); keys != nil {
		return keys.Expressions()
	}
	return nil
}

func mapValues(e *exp.Expression) []*exp.Expression {
	if values := e.GetExpr("values"); values != nil {
		return values.Expressions()
	}
	return nil
}

// exprIndex mirrors list.index over expressions using structural equality.
func exprIndex(list []*exp.Expression, target *exp.Expression) int {
	for i, e := range list {
		if exprEqual(e, target) {
			return i
		}
	}
	return -1
}

// exprEqual mirrors Expression.__eq__: structural equality over kind + args.
func exprEqual(a, b *exp.Expression) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil || a.Kind() != b.Kind() {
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
		if !argValueEqual(a.Get(k), b.Get(k)) {
			return false
		}
	}
	return true
}

func argValueEqual(a, b any) bool {
	switch x := a.(type) {
	case *exp.Expression:
		y, ok := b.(*exp.Expression)
		return ok && exprEqual(x, y)
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !argValueEqual(x[i], y[i]) {
				return false
			}
		}
		return true
	default:
		return a == b
	}
}

// metaStrings converts a meta value into a []string.
func metaStrings(v any) []string {
	switch x := v.(type) {
	case []string:
		return x
	case []any:
		var out []string
		for _, item := range x {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// mappingToTypeMap converts a schema find result (a *schema.Mapping of
// column -> DataType) into a typeMap.
func mappingToTypeMap(found any) *typeMap {
	m, ok := found.(*schema.Mapping)
	if !ok {
		return nil
	}
	out := newTypeMap()
	for _, key := range m.Keys() {
		v, _ := m.Get(key)
		if e, ok := v.(*exp.Expression); ok {
			out.set(key, e)
		} else {
			out.set(key, nil)
		}
	}
	return out
}

// pivotOutputColumns ports exp.Pivot.output_columns: an ordered list of
// (post-rename output name, pre-rename source-side name) pairs, in the order
// the (UN)PIVOT produces them.
func pivotOutputColumns(pivot *exp.Expression, prePivotColumns []string) [][2]string {
	excluded := map[string]bool{}
	var outputs []string

	if truthy(pivot.Get("unpivot")) {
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
		for _, i := range append(append([]*exp.Expression{}, nameColumns...), valueColumns...) {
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

	var renames []*exp.Expression
	if alias := pivot.GetExpr("alias"); alias != nil {
		renames = exp.ExprList(alias.GetList("columns"))
	}

	// `PIVOT(...) AS alias(c1, c2, ...)` renames the operator's output
	// columns positionally from the front (DuckDB, Snowflake): the user's
	// names cover the leading N output columns, remaining columns keep their
	// auto names.
	postRename := preRename
	if len(renames) > 0 {
		var renameNames []string
		for _, r := range renames {
			renameNames = append(renameNames, r.Name())
		}
		postRename = append(renameNames, preRename[min(len(renameNames), len(preRename)):]...)
	}

	// dict(zip(...)): duplicate keys keep their first position but take the
	// last value.
	var result [][2]string
	indexOf := map[string]int{}
	for i := 0; i < len(postRename) && i < len(preRename); i++ {
		if at, ok := indexOf[postRename[i]]; ok {
			result[at][1] = preRename[i]
			continue
		}
		indexOf[postRename[i]] = len(result)
		result = append(result, [2]string{postRename[i], preRename[i]})
	}
	return result
}

// dataTypeCache caches parsed DataType expressions for the
// exp.DataType.from_str metadata values; like Python's module-level
// constants, the parsed instances are shared.
var (
	dataTypeCacheMu sync.Mutex
	dataTypeCache   = map[string]*exp.Expression{}
)

// dtFromStr mirrors exp.DataType.from_str(s, dialect=dialectName).
func dtFromStr(s, dialectName string) *exp.Expression {
	dataTypeCacheMu.Lock()
	defer dataTypeCacheMu.Unlock()
	key := dialectName + "\x00" + s
	if cached, ok := dataTypeCache[key]; ok {
		return cached
	}
	parsed, err := parser.ParseDataType(s, dialectName)
	if err != nil {
		panic(err)
	}
	dataTypeCache[key] = parsed
	return parsed
}

// thisExpr returns e.this as an expression (nil-safe).
func thisExpr(e *exp.Expression) *exp.Expression {
	if e == nil {
		return nil
	}
	return e.This()
}

// upperString mirrors str.upper for the typing tables.
func upperString(s string) string { return strings.ToUpper(s) }

// literalInt extracts an integer from a Literal expression (to_py).
func literalInt(e *exp.Expression, fallback int) int {
	if e == nil {
		return fallback
	}
	if v, err := strconv.Atoi(e.Name()); err == nil {
		return v
	}
	return fallback
}

// ---------------------------------------------------------------------------
// Type-category sets mirroring exp.DataType.*_TYPES.
// ---------------------------------------------------------------------------

func dtypeSet(types ...exp.DType) map[exp.DType]bool {
	m := make(map[exp.DType]bool, len(types))
	for _, t := range types {
		m[t] = true
	}
	return m
}

// textTypes mirrors exp.DataType.TEXT_TYPES.
var textTypes = dtypeSet(
	exp.DTypeCHAR, exp.DTypeNCHAR, exp.DTypeNVARCHAR, exp.DTypeTEXT,
	exp.DTypeVARCHAR, exp.DTypeNAME,
)

// integerTypes mirrors exp.DataType.INTEGER_TYPES.
var integerTypes = dtypeSet(
	exp.DTypeBIGINT, exp.DTypeINT, exp.DTypeINT128, exp.DTypeINT256,
	exp.DTypeMEDIUMINT, exp.DTypeSMALLINT, exp.DTypeTINYINT,
	exp.DTypeUBIGINT, exp.DTypeUINT, exp.DTypeUINT128, exp.DTypeUINT256,
	exp.DTypeUMEDIUMINT, exp.DTypeUSMALLINT, exp.DTypeUTINYINT, exp.DTypeBIT,
)

// floatTypes mirrors exp.DataType.FLOAT_TYPES.
var floatTypes = dtypeSet(exp.DTypeDOUBLE, exp.DTypeFLOAT)

// realTypes mirrors exp.DataType.REAL_TYPES.
var realTypes = dtypeSet(
	exp.DTypeDOUBLE, exp.DTypeFLOAT, exp.DTypeBIGDECIMAL, exp.DTypeDECIMAL,
	exp.DTypeDECIMAL32, exp.DTypeDECIMAL64, exp.DTypeDECIMAL128,
	exp.DTypeDECIMAL256, exp.DTypeDECFLOAT, exp.DTypeMONEY,
	exp.DTypeSMALLMONEY, exp.DTypeUDECIMAL, exp.DTypeUDOUBLE,
)

// numericTypes mirrors exp.DataType.NUMERIC_TYPES (INTEGER | REAL).
var numericTypes = func() map[exp.DType]bool {
	m := map[exp.DType]bool{}
	for t := range integerTypes {
		m[t] = true
	}
	for t := range realTypes {
		m[t] = true
	}
	return m
}()

// temporalTypes mirrors exp.DataType.TEMPORAL_TYPES.
var temporalTypes = dtypeSet(
	exp.DTypeDATE, exp.DTypeDATE32, exp.DTypeDATETIME, exp.DTypeDATETIME2,
	exp.DTypeDATETIME64, exp.DTypeSMALLDATETIME, exp.DTypeTIME,
	exp.DTypeTIMESTAMP, exp.DTypeTIMESTAMPNTZ, exp.DTypeTIMESTAMPLTZ,
	exp.DTypeTIMESTAMPTZ, exp.DTypeTIMESTAMP_MS, exp.DTypeTIMESTAMP_NS,
	exp.DTypeTIMESTAMP_S, exp.DTypeTIMETZ,
)
