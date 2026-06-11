// Port of Python sqlglot/optimizer/simplify.py: AST rewrites that simplify
// expressions. Functions and methods mirror the Python names
// (`Simplifier._simplify` -> simplifyStep, `simplify_not` -> simplifyNot, ...).
package optimizer

import (
	"fmt"
	"sort"
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/dialect"
	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// finalMeta mirrors simplify.FINAL: an expression marked with it should not
// be simplified.
const finalMeta = "final"

// Simplify mirrors simplify.simplify(expression, constant_propagation,
// coalesce_simplification, dialect).
func Simplify(expression *exp.Expression, constantPropagation, coalesceSimplification bool, dialectName string) (*exp.Expression, error) {
	s, err := NewSimplifier(dialectName, true)
	if err != nil {
		return nil, err
	}
	return s.Simplify(expression, constantPropagation, coalesceSimplification), nil
}

// Simplifier mirrors simplify.Simplifier.
type Simplifier struct {
	flags                  *dialect.Flags
	annotateNewExpressions bool
}

// NewSimplifier mirrors Simplifier(dialect, annotate_new_expressions).
func NewSimplifier(dialectName string, annotateNewExpressions bool) (*Simplifier, error) {
	_, flags := dialect.Resolve(dialectName)
	if flags == nil {
		return nil, fmt.Errorf("unknown dialect: %q", dialectName)
	}
	return &Simplifier{flags: flags, annotateNewExpressions: annotateNewExpressions}, nil
}

// Value ranges for byte-sized signed/unsigned integers.
const (
	tinyintMin  = -128
	tinyintMax  = 127
	utinyintMin = 0
	utinyintMax = 255
)

// complementComparison mirrors Simplifier.COMPLEMENT_COMPARISONS (an
// exact-class dict in Python; 0 means "not present").
func complementComparison(k exp.Kind) exp.Kind {
	switch k {
	case exp.LT:
		return exp.GTE
	case exp.GT:
		return exp.LTE
	case exp.LTE:
		return exp.GT
	case exp.GTE:
		return exp.LT
	case exp.EQ:
		return exp.NEQ
	case exp.NEQ:
		return exp.EQ
	}
	return 0
}

// inverseComparison mirrors Simplifier.INVERSE_COMPARISONS.
func inverseComparison(k exp.Kind) exp.Kind {
	switch k {
	case exp.LT:
		return exp.GT
	case exp.GT:
		return exp.LT
	case exp.LTE:
		return exp.GTE
	case exp.GTE:
		return exp.LTE
	}
	return 0
}

// comparisonKinds mirrors Simplifier.COMPARISONS (isinstance checks).
var comparisonKinds = []exp.Kind{exp.LT, exp.LTE, exp.GT, exp.GTE, exp.EQ, exp.NEQ, exp.Is}

// connectorCombinableKinds mirrors Simplifier.CONNECTOR_COMBINABLE.
var connectorCombinableKinds = []exp.Kind{
	exp.Boolean, exp.Literal, exp.Null,
	exp.LT, exp.LTE, exp.GT, exp.GTE, exp.EQ, exp.NEQ, exp.Is,
}

// isInverseDateOp mirrors `type(expression) in INVERSE_DATE_OPS`.
func isInverseDateOp(k exp.Kind) bool {
	switch k {
	case exp.DateAdd, exp.DateSub, exp.DatetimeAdd, exp.DatetimeSub:
		return true
	}
	return false
}

// inverseOp mirrors Simplifier.INVERSE_OPS (exact-class dict).
func inverseOp(k exp.Kind) exp.Kind {
	switch k {
	case exp.DateAdd, exp.DatetimeAdd, exp.Add:
		return exp.Sub
	case exp.DateSub, exp.DatetimeSub, exp.Sub:
		return exp.Add
	}
	return 0
}

// signedIntegerTypes / unsignedIntegerTypes mirror DataType.*_INTEGER_TYPES.
var signedIntegerTypes = map[exp.DType]bool{
	exp.DTypeBIGINT: true, exp.DTypeINT: true, exp.DTypeINT128: true,
	exp.DTypeINT256: true, exp.DTypeMEDIUMINT: true, exp.DTypeSMALLINT: true,
	exp.DTypeTINYINT: true,
}

var unsignedIntegerTypes = map[exp.DType]bool{
	exp.DTypeUBIGINT: true, exp.DTypeUINT: true, exp.DTypeUINT128: true,
	exp.DTypeUINT256: true, exp.DTypeUMEDIUMINT: true, exp.DTypeUSMALLINT: true,
	exp.DTypeUTINYINT: true,
}

// temporalDataTypes mirrors DataType.TEMPORAL_TYPES.
var temporalDataTypes = map[exp.DType]bool{
	exp.DTypeDATE: true, exp.DTypeDATE32: true, exp.DTypeDATETIME: true,
	exp.DTypeDATETIME2: true, exp.DTypeDATETIME64: true, exp.DTypeSMALLDATETIME: true,
	exp.DTypeTIME: true, exp.DTypeTIMESTAMP: true, exp.DTypeTIMESTAMPNTZ: true,
	exp.DTypeTIMESTAMPLTZ: true, exp.DTypeTIMESTAMPTZ: true, exp.DTypeTIMESTAMP_MS: true,
	exp.DTypeTIMESTAMP_NS: true, exp.DTypeTIMESTAMP_S: true, exp.DTypeTIMETZ: true,
}

// joinsSimplifiableToCross mirrors Simplifier.JOINS.
var joinsSimplifiableToCross = map[[2]string]bool{
	{"", ""}: true, {"", "INNER"}: true, {"RIGHT", ""}: true, {"RIGHT", "OUTER"}: true,
}

// ---------------------------------------------------------------------------
// Value predicates (module-level helpers in simplify.py).
// ---------------------------------------------------------------------------

// toPyNumber mirrors to_py() for number literals (incl. Neg).
func toPyNumber(e *exp.Expression) (pyNum, bool) {
	if e == nil {
		return pyNum{}, false
	}
	if e.IsExactly(exp.Literal) && !e.GetBool("is_string") {
		return parsePyNum(e.GetString("this"))
	}
	if e.Is(exp.Neg) {
		n, ok := toPyNumber(e.This())
		if !ok {
			return pyNum{}, false
		}
		return n.neg(), true
	}
	return pyNum{}, false
}

// isIntExpr mirrors Expression.is_int.
func isIntExpr(e *exp.Expression) bool {
	n, ok := toPyNumber(e)
	return ok && n.isIntKind()
}

func isNumberPred(e *exp.Expression) bool { return e.IsNumber() }

func isIntervalPred(e *exp.Expression) bool {
	if !e.Is(exp.Interval) {
		return false
	}
	_, ok := extractInterval(e)
	return ok
}

// isNonNullConstant mirrors _is_nonnull_constant.
func isNonNullConstant(e *exp.Expression) bool {
	return e.Is(exp.Literal, exp.Boolean) || isDateLiteral(e)
}

// isConstant mirrors _is_constant.
func isConstant(e *exp.Expression) bool {
	expr := e
	if e.Is(exp.Neg) {
		expr = e.This()
	}
	return expr.Is(exp.Literal, exp.Boolean, exp.Null) || isDateLiteral(expr)
}

// alwaysTrue mirrors simplify.always_true.
func alwaysTrue(e *exp.Expression) bool {
	if e == nil {
		return false
	}
	if e.Is(exp.Boolean) && e.GetBool("this") {
		return true
	}
	return e.Is(exp.Literal) && !e.GetBool("is_string") && !isZero(e)
}

// alwaysFalse mirrors simplify.always_false.
func alwaysFalse(e *exp.Expression) bool {
	return isFalse(e) || isNull(e) || isZero(e)
}

// isZero mirrors simplify.is_zero.
func isZero(e *exp.Expression) bool {
	if e == nil || !e.Is(exp.Literal) {
		return false
	}
	if e.GetBool("is_string") {
		return false
	}
	n, ok := parsePyNum(e.GetString("this"))
	return ok && n.isZero()
}

// isComplement mirrors simplify.is_complement.
func isComplement(a, b *exp.Expression) bool {
	return b.Is(exp.Not) && exprEqual(b.This(), a)
}

// isFalse mirrors simplify.is_false (`type(a) is exp.Boolean`).
func isFalse(e *exp.Expression) bool {
	return e != nil && e.IsExactly(exp.Boolean) && !e.GetBool("this")
}

// isNull mirrors simplify.is_null (`type(a) is exp.Null`).
func isNull(e *exp.Expression) bool {
	return e != nil && e.IsExactly(exp.Null)
}

// booleanLiteral mirrors simplify.boolean_literal.
func booleanLiteral(condition bool) *exp.Expression {
	if condition {
		return exp.NewTrue()
	}
	return exp.NewFalse()
}

// comparedValues is the cross-type comparison support of eval_boolean: eq is
// always defined; ordering only when ordered is true (Python raises
// TypeError when comparing date to datetime; we bail out instead).
type comparedValues struct {
	cmp     int
	eq      bool
	ordered bool
}

func compareNums(a, b pyNum) comparedValues {
	c := numCmp(a, b)
	return comparedValues{cmp: c, eq: c == 0, ordered: true}
}

func compareStrings(a, b string) comparedValues {
	c := strings.Compare(a, b)
	return comparedValues{cmp: c, eq: c == 0, ordered: true}
}

func compareDates(a, b pyDate) comparedValues {
	if a.isDatetime != b.isDatetime {
		return comparedValues{eq: false, ordered: false}
	}
	c := a.cmp(b)
	return comparedValues{cmp: c, eq: c == 0, ordered: true}
}

// evalBoolean mirrors simplify.eval_boolean.
func evalBoolean(expression *exp.Expression, cv comparedValues) *exp.Expression {
	if expression.Is(exp.EQ, exp.Is) {
		return booleanLiteral(cv.eq)
	}
	if expression.Is(exp.NEQ) {
		return booleanLiteral(!cv.eq)
	}
	if !cv.ordered {
		return nil
	}
	switch {
	case expression.Is(exp.GT):
		return booleanLiteral(cv.cmp > 0)
	case expression.Is(exp.GTE):
		return booleanLiteral(cv.cmp >= 0)
	case expression.Is(exp.LT):
		return booleanLiteral(cv.cmp < 0)
	case expression.Is(exp.LTE):
		return booleanLiteral(cv.cmp <= 0)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Date extraction (cast_as_date / cast_as_datetime / extract_date / ...).
// ---------------------------------------------------------------------------

// castStrAsDate mirrors cast_as_date for str values.
func castStrAsDate(value string) (pyDate, bool) {
	d, ok := pyFromISOFormat(value)
	if !ok {
		return pyDate{}, false
	}
	return d.date(), true
}

// castStrAsDatetime mirrors cast_as_datetime for str values.
func castStrAsDatetime(value string) (pyDate, bool) {
	return pyFromISOFormat(value)
}

// castAsDatetime mirrors cast_as_datetime for date/datetime values.
func castAsDatetime(d pyDate) pyDate {
	return d.asDatetime()
}

// castValue mirrors simplify.cast_value; value is a string or a pyDate.
func castValueStr(value string, to *exp.Expression) (pyDate, bool) {
	if value == "" {
		return pyDate{}, false
	}
	dt, _ := to.Get("this").(exp.DType)
	if dt == exp.DTypeDATE {
		return castStrAsDate(value)
	}
	if temporalDataTypes[dt] {
		return castStrAsDatetime(value)
	}
	return pyDate{}, false
}

func castValueDate(value pyDate, to *exp.Expression) (pyDate, bool) {
	dt, _ := to.Get("this").(exp.DType)
	if dt == exp.DTypeDATE {
		if value.isDatetime {
			return value.date(), true
		}
		return value, true
	}
	if temporalDataTypes[dt] {
		return castAsDatetime(value), true
	}
	return pyDate{}, false
}

// extractDate mirrors simplify.extract_date.
func extractDate(cast *exp.Expression) (pyDate, bool) {
	if cast == nil {
		return pyDate{}, false
	}
	var to *exp.Expression
	if cast.Is(exp.Cast) {
		to = cast.GetExpr("to")
	} else if cast.Is(exp.TsOrDsToDate) && cast.Get("format") == nil {
		to = oDataType(exp.DTypeDATE)
	} else {
		return pyDate{}, false
	}
	if to == nil {
		return pyDate{}, false
	}

	this := cast.This()
	if this.Is(exp.Literal) {
		return castValueStr(this.Name(), to)
	}
	if this.Is(exp.Cast, exp.TsOrDsToDate) {
		value, ok := extractDate(this)
		if !ok {
			return pyDate{}, false
		}
		return castValueDate(value, to)
	}
	return pyDate{}, false
}

// isDateLiteral mirrors simplify._is_date_literal.
func isDateLiteral(e *exp.Expression) bool {
	_, ok := extractDate(e)
	return ok
}

// tryInterval recovers from interval()'s UnsupportedUnit panic.
func tryInterval(unit string, n int) (rd relativeDelta, ok bool) {
	defer func() {
		if r := recover(); r != nil {
			if _, isUnit := r.(unsupportedUnitError); isUnit {
				ok = false
				return
			}
			panic(r)
		}
	}()
	return interval(unit, n), true
}

// extractInterval mirrors simplify.extract_interval.
func extractInterval(expression *exp.Expression) (relativeDelta, bool) {
	this := expression.This()
	var n int
	if num, ok := toPyNumber(this); ok {
		// int(to_py()) truncates Decimals toward zero
		v, fits := num.int64()
		if !fits {
			return relativeDelta{}, false
		}
		n = int(v)
	} else if this != nil && this.IsString() {
		i, ok := parsePyInt(this.GetString("this"))
		if !ok || !i.IsInt64() {
			return relativeDelta{}, false
		}
		n = int(i.Int64())
	} else {
		return relativeDelta{}, false
	}
	unit := strings.ToLower(expression.Text("unit"))
	return tryInterval(unit, n)
}

// extractType mirrors simplify.extract_type.
func extractType(expressions ...*exp.Expression) *exp.Expression {
	for _, e := range expressions {
		var targetType *exp.Expression
		if e.Is(exp.Cast) {
			targetType = e.GetExpr("to")
		} else if e != nil {
			targetType = e.Type()
		}
		if targetType != nil {
			return targetType
		}
	}
	return nil
}

// dateLiteral mirrors simplify.date_literal.
func dateLiteral(d pyDate, targetType *exp.Expression) *exp.Expression {
	temporal := false
	if targetType != nil {
		if dt, ok := targetType.Get("this").(exp.DType); ok {
			temporal = temporalDataTypes[dt]
		}
	}
	if !temporal {
		if d.isDatetime {
			targetType = oDataType(exp.DTypeDATETIME)
		} else {
			targetType = oDataType(exp.DTypeDATE)
		}
	}
	return oCast(oString(d.String()), targetType)
}

// isTypeBoolean mirrors expression.is_type(exp.DType.BOOLEAN).
func isTypeBoolean(e *exp.Expression) bool {
	t := e.Type()
	if t == nil {
		return false
	}
	dt, ok := t.Get("this").(exp.DType)
	return ok && dt == exp.DTypeBOOLEAN
}

// ---------------------------------------------------------------------------
// annotate_types_on_change (mini TypeAnnotator equivalent).
// ---------------------------------------------------------------------------

// ann mirrors the annotate_types_on_change decorator: when a rule changed
// the expression, annotate the new subtree (best-effort, schema-less) and
// preserve the original expression's type on the result.
func (s *Simplifier) ann(original, newExpression *exp.Expression) *exp.Expression {
	if newExpression == nil {
		return nil
	}
	if s.annotateNewExpressions && !exprEqual(original, newExpression) {
		miniAnnotate(newExpression)
		newExpression.SetType(original.Type())
	}
	return newExpression
}

// miniAnnotate is the schema-less subset of TypeAnnotator.annotate used by
// the simplifier: BOOLEAN for predicates/connectors/NOT, literal types, type
// propagation through unary nodes, and "nonnull" metadata propagation.
func miniAnnotate(root *exp.Expression) {
	var visit func(e *exp.Expression)
	visit = func(e *exp.Expression) {
		e.IterExpressions(func(c *exp.Expression) bool {
			visit(c)
			return true
		})
		annotateNodeTypes(e, nil)
	}
	visit(root)
}

// AnnotateNodeTypesForTest exposes the mini annotator (plus schema column
// lookup) so the conformance harness can mirror Python's
// annotate_types(expression, schema=...) test setup.
func AnnotateNodeTypesForTest(e *exp.Expression, schema map[string]map[string]exp.DType) {
	var visit func(e *exp.Expression)
	visit = func(e *exp.Expression) {
		e.IterExpressions(func(c *exp.Expression) bool {
			visit(c)
			return true
		})
		annotateNodeTypes(e, schema)
	}
	visit(e)
}

func annotateNodeTypes(e *exp.Expression, schema map[string]map[string]exp.DType) {
	setType := func(dt exp.DType) {
		if e.RawType() == nil {
			e.SetType(oDataType(dt))
		}
	}
	switch {
	case e.Is(exp.Literal):
		if e.GetBool("is_string") {
			setType(exp.DTypeVARCHAR)
		} else if isIntExpr(e) {
			setType(exp.DTypeINT)
		} else {
			setType(exp.DTypeDOUBLE)
		}
		e.Meta()["nonnull"] = true
	case e.Is(exp.Boolean):
		setType(exp.DTypeBOOLEAN)
	case e.Is(exp.Column):
		if schema != nil {
			if cols, ok := schema[e.Text("table")]; ok {
				if dt, ok := cols[e.Name()]; ok {
					setType(dt)
				}
			}
		}
	case e.Is(exp.Binary):
		if e.Is(exp.Connector) || e.Is(exp.Predicate) {
			setType(exp.DTypeBOOLEAN)
		}
		left, right := e.This(), e.Expr()
		if e.Is(exp.Is) ||
			(left != nil && left.MetaGet("nonnull") == true &&
				right != nil && right.MetaGet("nonnull") == true) {
			e.Meta()["nonnull"] = true
		}
	case e.Is(exp.Unary):
		if e.Is(exp.Not) {
			setType(exp.DTypeBOOLEAN)
		} else if e.RawType() == nil && e.This() != nil {
			e.SetType(e.This().Type())
		}
		if this := e.This(); this != nil && this.MetaGet("nonnull") == true {
			e.Meta()["nonnull"] = true
		}
	case e.Is(exp.Predicate):
		setType(exp.DTypeBOOLEAN)
	}
}

// catchUnsupportedUnit mirrors @catch(ModuleNotFoundError, UnsupportedUnit).
func catchUnsupportedUnit(result **exp.Expression, fallback *exp.Expression) {
	if r := recover(); r != nil {
		if _, ok := r.(unsupportedUnitError); ok {
			*result = fallback
			return
		}
		panic(r)
	}
}

// ---------------------------------------------------------------------------
// Module-level rules.
// ---------------------------------------------------------------------------

// flatten mirrors simplify.flatten: A AND (B AND C) -> A AND B AND C.
func flatten(expression *exp.Expression) *exp.Expression {
	if expression.Is(exp.Connector) {
		for _, node := range expression.ChildExpressions() {
			child := node.Unnest()
			if child.Is(expression.Kind()) {
				node.Replace(child)
			}
		}
	}
	return expression
}

// simplifyParens mirrors simplify.simplify_parens.
func simplifyParens(expression *exp.Expression, flags *dialect.Flags) *exp.Expression {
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

	if flags.RequiresParenthesizedStructAccess &&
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
		(!this.Is(exp.Binary) &&
			!(this.Is(exp.Not, exp.Is) && parentIsPredicate)) ||
		(this.Is(exp.Add) && parent.Is(exp.Add)) ||
		(this.Is(exp.Mul) && parent.Is(exp.Mul)) ||
		(this.Is(exp.Mul) && parent.Is(exp.Add, exp.Sub)) {
		return this
	}

	return expression
}

// propagateConstants mirrors simplify.propagate_constants.
func propagateConstants(expression *exp.Expression, root bool) *exp.Expression {
	if expression.Is(exp.And) &&
		(root || !expression.SameParent()) &&
		Normalized(expression, true) {
		type mappingEntry struct {
			column   *exp.Expression // identity (Python id(l))
			constant *exp.Expression
		}
		constantMapping := map[string]mappingEntry{}

		WalkInScope(expression, func(node *exp.Expression) bool {
			return node.Is(exp.If)
		}, func(expr *exp.Expression) bool {
			if expr.Is(exp.EQ) {
				l, r := expr.This(), expr.Expr()
				if l.Is(exp.Column) && r.Is(exp.Literal) {
					constantMapping[exprKey(l)] = mappingEntry{column: l, constant: r}
				}
			}
			return true
		})

		if len(constantMapping) > 0 {
			for _, column := range FindAllInScope(expression, exp.Column) {
				parent := column.Parent()
				entry, ok := constantMapping[exprKey(column)]
				if ok &&
					column != entry.column &&
					!(parent.Is(exp.Is) && isNull(parent.Expr())) {
					column.Replace(entry.constant.Copy())
				}
			}
		}
	}

	return expression
}

// ---------------------------------------------------------------------------
// Simplifier entrypoint.
// ---------------------------------------------------------------------------

// Simplify mirrors Simplifier.simplify.
func (s *Simplifier) Simplify(expression *exp.Expression, constantPropagation, coalesceSimplification bool) *exp.Expression {
	var wheres []*exp.Expression
	var joins []*exp.Expression

	expression.BFS(func(n *exp.Expression) bool {
		return n.Is(exp.Condition) || n.MetaGet(finalMeta) == true
	}, func(node *exp.Expression) bool {
		if node.MetaGet(finalMeta) == true {
			return true
		}

		// group by expressions cannot be simplified, for example
		// select x + 1 + 1 FROM y GROUP BY x + 1 + 1
		// the projection must exactly match the group by key
		group := node.GetExpr("group")

		if group != nil && node.Is(exp.Select) {
			groups := map[string]bool{}
			for _, g := range group.Expressions() {
				groups[exprKey(g)] = true
			}
			group.Meta()[finalMeta] = true

			for _, sel := range node.Expressions() {
				found := false
				sel.BFS(nil, func(n *exp.Expression) bool {
					if groups[exprKey(n)] {
						found = true
						return false
					}
					return true
				})
				if found {
					sel.Meta()[finalMeta] = true
				}
			}

			if having := node.GetExpr("having"); having != nil {
				found := false
				having.BFS(nil, func(n *exp.Expression) bool {
					if groups[exprKey(n)] {
						found = true
						return false
					}
					return true
				})
				if found {
					having.Meta()[finalMeta] = true
				}
			}
		}

		if node.Is(exp.Condition) {
			simplified := whileChanging(node, func(e *exp.Expression) *exp.Expression {
				return s.simplifyStep(e, constantPropagation, coalesceSimplification)
			})

			if node == expression {
				expression = simplified
			}
		} else if node.Is(exp.Where) {
			wheres = append(wheres, node)
		} else if node.Is(exp.Join) {
			// snowflake match_conditions have very strict ordering rules
			if match := node.GetExpr("match_condition"); match != nil {
				match.Meta()[finalMeta] = true
			}
			joins = append(joins, node)
		}
		return true
	})

	for _, where := range wheres {
		if alwaysTrue(where.This()) {
			where.Pop()
		}
	}
	for _, join := range joins {
		side := strings.ToUpper(join.Text("side"))
		kind := strings.ToUpper(join.Text("kind"))
		if alwaysTrue(join.GetExpr("on")) &&
			!truthy(join.Get("using")) &&
			!truthy(join.Get("method")) &&
			joinsSimplifiableToCross[[2]string{side, kind}] {
			join.GetExpr("on").Pop()
			join.Set("side", nil)
			join.Set("kind", "CROSS")
		}
	}

	return expression
}

// simplifyStep mirrors Simplifier._simplify.
func (s *Simplifier) simplifyStep(expression *exp.Expression, constantPropagation, coalesceSimplification bool) *exp.Expression {
	preTransformationStack := []*exp.Expression{expression}
	type postItem struct {
		node   *exp.Expression
		parent *exp.Expression
	}
	var postTransformationStack []postItem
	var node *exp.Expression

	for len(preTransformationStack) > 0 {
		original := preTransformationStack[len(preTransformationStack)-1]
		preTransformationStack = preTransformationStack[:len(preTransformationStack)-1]
		node = original

		if !node.Is(exp.Binary, exp.Func, exp.Lambda, exp.Predicate, exp.Unary) {
			if node.Is(exp.Query) {
				s.Simplify(node, constantPropagation, coalesceSimplification)
			}
			continue
		}

		parent := node.Parent()
		root := node == expression

		node = s.rewriteBetween(node)
		node = s.uniqSort(node, root)
		node = s.absorbAndEliminate(node, root)
		node = s.simplifyConcat(node)
		node = s.simplifyConditionals(node)

		if constantPropagation {
			node = propagateConstants(node, root)
		}

		if node != original {
			original.Replace(node)
		}

		children := node.ChildExpressions()
		for _, n := range children {
			if n.MetaGet(finalMeta) == true {
				panic("simplify: unexpected FINAL child expression")
			}
		}
		for i := len(children) - 1; i >= 0; i-- {
			if children[i].MetaGet(finalMeta) != true {
				preTransformationStack = append(preTransformationStack, children[i])
			}
		}
		postTransformationStack = append(postTransformationStack, postItem{node, parent})
	}

	for len(postTransformationStack) > 0 {
		item := postTransformationStack[len(postTransformationStack)-1]
		postTransformationStack = postTransformationStack[:len(postTransformationStack)-1]
		original := item.node
		root := original == expression

		// Resets parent, arg_key, index pointers (the previous
		// transformations mutate the AST, leading to an inconsistent state).
		for _, k := range append([]string(nil), original.ArgKeys()...) {
			v := original.Get(k)
			original.Set(k, v)
		}

		// Post-order transformations
		node = s.simplifyNot(original)
		node = flatten(node)
		node = s.simplifyConnectors(node, root)
		node = s.removeComplements(node, root)

		if coalesceSimplification {
			node = s.simplifyCoalesce(node)
		}
		// Python: node.parent = parent. We wire the node into the tree right
		// away instead (Go cannot set the parent pointer alone); the final
		// `original.replace(node)` then becomes incremental. When the
		// captured parent is nil (detached root), mirror `node.parent =
		// None` by popping the node out of whatever still holds it.
		current := original
		if node != current {
			if item.parent == nil {
				node.Pop()
			} else {
				current.Replace(node)
			}
			current = node
		}

		node = s.simplifyLiterals(node, root)
		node = s.simplifyEquality(node)
		node = simplifyParens(node, s.flags)
		node = s.simplifyDatetrunc(node)
		node = s.sortComparison(node)
		node = s.simplifyStartswith(node)

		if node != current {
			current.Replace(node)
		}
	}

	return node
}

// rewriteBetween mirrors Simplifier.rewrite_between.
func (s *Simplifier) rewriteBetween(expression *exp.Expression) *exp.Expression {
	original := expression
	if expression.Is(exp.Between) {
		negate := expression.Parent().Is(exp.Not)

		expression = oAnd(false,
			exp.New(exp.GTE, "this", expression.This().Copy(), "expression", expression.GetExpr("low")),
			exp.New(exp.LTE, "this", expression.This().Copy(), "expression", expression.GetExpr("high")),
		)

		if negate {
			expression = oParen(expression, false)
		}
	}
	return s.ann(original, expression)
}

// simplifyNot mirrors Simplifier.simplify_not (Demorgan's Law and friends).
func (s *Simplifier) simplifyNot(expression *exp.Expression) *exp.Expression {
	if expression.Is(exp.Not) {
		this := expression.This()
		if isNull(this) {
			return s.ann(expression, oAnd(false, exp.NewNull(), exp.NewTrue()))
		}
		if complement := complementComparison(this.Kind()); complement != 0 {
			right := this.Expr()
			if right.IsExactly(exp.All) {
				right = exp.New(exp.Any, "this", right.This())
			} else if right.IsExactly(exp.Any) {
				right = exp.New(exp.All, "this", right.This())
			}
			return s.ann(expression, exp.New(complement, "this", this.This(), "expression", right))
		}
		if this.Is(exp.Paren) {
			condition := this.Unnest()
			if condition.Is(exp.And) {
				return s.ann(expression, oParen(
					oOr(false,
						oNot(condition.This(), false),
						oNot(condition.Expr(), false),
					),
					false,
				))
			}
			if condition.Is(exp.Or) {
				return s.ann(expression, oParen(
					oAnd(false,
						oNot(condition.This(), false),
						oNot(condition.Expr(), false),
					),
					false,
				))
			}
			if isNull(condition) {
				return s.ann(expression, oAnd(false, exp.NewNull(), exp.NewTrue()))
			}
		}
		if alwaysTrue(this) {
			return s.ann(expression, exp.NewFalse())
		}
		if isFalse(this) {
			return s.ann(expression, exp.NewTrue())
		}
		if this.Is(exp.Not) && s.flags.SafeToEliminateDoubleNegation {
			inner := this.This()
			if isTypeBoolean(inner) {
				// double negation: NOT NOT x -> x, if x is BOOLEAN type
				return s.ann(expression, inner)
			}
		}
	}
	return expression
}

// simplifyConnectors mirrors Simplifier.simplify_connectors.
func (s *Simplifier) simplifyConnectors(expression *exp.Expression, root bool) *exp.Expression {
	original := expression
	if expression.Is(exp.Connector) {
		originalParent := expression.Parent()
		expression = s.flatSimplify(expression, s.simplifyConnectorsPair, root)

		// If we reduced a connector to, e.g., a column, ensure the result
		// stays boolean unless it will end up as an operand of another
		// connector again.
		if !expression.Is(exp.Connector, exp.Boolean) && !isTypeBoolean(expression) {
			for {
				if originalParent.Is(exp.Connector) {
					break
				}
				if !originalParent.Is(exp.Paren) {
					expression = oAnd(false, expression, exp.NewTrue())
					break
				}
				originalParent = originalParent.Parent()
			}
		}
	}

	return s.ann(original, expression)
}

func (s *Simplifier) simplifyConnectorsPair(expression, left, right *exp.Expression) *exp.Expression {
	if expression.Is(exp.And) {
		if isFalse(left) || isFalse(right) {
			return exp.NewFalse()
		}
		if isZero(left) || isZero(right) {
			return exp.NewFalse()
		}
		if (isNull(left) && isNull(right)) ||
			(isNull(left) && alwaysTrue(right)) ||
			(alwaysTrue(left) && isNull(right)) {
			return exp.NewNull()
		}
		if alwaysTrue(left) && alwaysTrue(right) {
			return exp.NewTrue()
		}
		if alwaysTrue(left) {
			return right
		}
		if alwaysTrue(right) {
			return left
		}
		return s.simplifyComparison(expression, left, right, false)
	} else if expression.Is(exp.Or) {
		if alwaysTrue(left) || alwaysTrue(right) {
			return exp.NewTrue()
		}
		if (isNull(left) && isNull(right)) ||
			(isNull(left) && alwaysFalse(right)) ||
			(alwaysFalse(left) && isNull(right)) {
			return exp.NewNull()
		}
		if isFalse(left) {
			return right
		}
		if isFalse(right) {
			return left
		}
		return s.simplifyComparison(expression, left, right, true)
	}
	return nil
}

// simplifyComparison mirrors Simplifier._simplify_comparison.
func (s *Simplifier) simplifyComparison(expression, left, right *exp.Expression, or_ bool) *exp.Expression {
	return s.ann(expression, s.simplifyComparisonInner(expression, left, right, or_))
}

func (s *Simplifier) simplifyComparisonInner(expression, left, right *exp.Expression, or_ bool) *exp.Expression {
	if !left.Is(comparisonKinds...) || !right.Is(comparisonKinds...) {
		return nil
	}

	largs := exprSetOf(left.ChildExpressions()...)
	rargs := exprSetOf(right.ChildExpressions()...)

	matching := largs.intersect(rargs)
	columns := matching.filter(func(m *exp.Expression) bool {
		return !isConstant(m) && m.Find(exp.Rand, exp.Randn) == nil
	})

	if matching.len() > 0 && columns.len() > 0 {
		lRest := largs.minus(columns)
		rRest := rargs.minus(columns)
		if lRest.len() == 0 || rRest.len() == 0 {
			// Python: StopIteration from first() -> return expression
			return expression
		}
		l := lRest.first()
		r := rRest.first()

		var compare func(x, y int) comparedValues
		var values [2]any
		if l.IsNumber() && r.IsNumber() {
			lv, lok := toPyNumber(l)
			rv, rok := toPyNumber(r)
			if !lok || !rok {
				return nil
			}
			values[0], values[1] = lv, rv
			compare = func(x, y int) comparedValues {
				return compareNums(values[x].(pyNum), values[y].(pyNum))
			}
		} else if l.IsString() && r.IsString() {
			values[0], values[1] = l.Name(), r.Name()
			compare = func(x, y int) comparedValues {
				return compareStrings(values[x].(string), values[y].(string))
			}
		} else {
			lv, ok := extractDate(l)
			if !ok {
				return nil
			}
			rv, ok := extractDate(r)
			if !ok {
				return nil
			}
			// python won't compare date and datetime, but many engines will upcast
			values[0], values[1] = castAsDatetime(lv), castAsDatetime(rv)
			compare = func(x, y int) comparedValues {
				return compareDates(values[x].(pyDate), values[y].(pyDate))
			}
		}

		nodes := [2]*exp.Expression{left, right}
		for _, perm := range [][2]int{{0, 1}, {1, 0}} {
			a, b := nodes[perm[0]], nodes[perm[1]]
			cv := compare(perm[0], perm[1])
			if !cv.ordered {
				continue
			}

			if a.Is(exp.LT, exp.LTE) && b.Is(exp.LT, exp.LTE) {
				cond := cv.cmp <= 0
				if or_ {
					cond = cv.cmp > 0
				}
				if cond {
					return left
				}
				return right
			}
			if a.Is(exp.GT, exp.GTE) && b.Is(exp.GT, exp.GTE) {
				cond := cv.cmp >= 0
				if or_ {
					cond = cv.cmp < 0
				}
				if cond {
					return left
				}
				return right
			}

			// we can't ever shortcut to true because the column could be null
			if !or_ {
				if a.Is(exp.LT) && b.Is(exp.GT, exp.GTE) {
					if cv.cmp <= 0 {
						return exp.NewFalse()
					}
				} else if a.Is(exp.GT) && b.Is(exp.LT, exp.LTE) {
					if cv.cmp >= 0 {
						return exp.NewFalse()
					}
				} else if a.Is(exp.EQ) {
					switch {
					case b.Is(exp.LT):
						if cv.cmp >= 0 {
							return exp.NewFalse()
						}
						return a
					case b.Is(exp.LTE):
						if cv.cmp > 0 {
							return exp.NewFalse()
						}
						return a
					case b.Is(exp.GT):
						if cv.cmp <= 0 {
							return exp.NewFalse()
						}
						return a
					case b.Is(exp.GTE):
						if cv.cmp < 0 {
							return exp.NewFalse()
						}
						return a
					case b.Is(exp.NEQ):
						if cv.eq {
							return exp.NewFalse()
						}
						return a
					}
				}
			}
		}
	}
	return nil
}

// removeComplements mirrors Simplifier.remove_complements:
// A AND NOT A -> FALSE (only for non-NULL A); A OR NOT A -> TRUE.
func (s *Simplifier) removeComplements(expression *exp.Expression, root bool) *exp.Expression {
	if expression.Is(exp.And, exp.Or) && (root || !expression.SameParent()) {
		ops := newExprSet()
		for _, op := range expression.Flatten(true) {
			ops.add(op)
		}
		for _, op := range ops.items {
			if op.Is(exp.Not) && op.This() != nil && ops.has(op.This()) {
				if expression.MetaGet("nonnull") == true {
					if expression.Is(exp.And) {
						return s.ann(expression, exp.NewFalse())
					}
					return s.ann(expression, exp.NewTrue())
				}
			}
		}
	}
	return expression
}

// uniqSort mirrors Simplifier.uniq_sort: C AND A AND B AND B -> A AND B AND C.
func (s *Simplifier) uniqSort(expression *exp.Expression, root bool) *exp.Expression {
	original := expression

	if expression.Is(exp.Connector) && (root || !expression.SameParent()) {
		flattened := expression.Flatten(true)

		type genPair struct {
			sql string
			e   *exp.Expression
		}
		var resultFunc func(bool, ...*exp.Expression) *exp.Expression
		var arr []genPair
		deduped := false

		if expression.Is(exp.Xor) {
			resultFunc = oXor
			// Do not deduplicate XOR as A XOR A != A if A == True
			for _, e := range flattened {
				arr = append(arr, genPair{gen(e), e})
			}
		} else {
			if expression.Is(exp.And) {
				resultFunc = oAnd
			} else {
				resultFunc = oOr
			}
			deduped = true
			index := map[string]int{}
			for _, e := range flattened {
				k := gen(e)
				if i, ok := index[k]; ok {
					arr[i].e = e // Python dict comprehension: last value wins
				} else {
					index[k] = len(arr)
					arr = append(arr, genPair{k, e})
				}
			}
		}

		// check if the operands are already sorted, if not sort them
		// A AND C AND B -> A AND B AND C
		sortNeeded := false
		for i := 1; i < len(arr); i++ {
			if arr[i].sql < arr[i-1].sql {
				sortNeeded = true
				break
			}
		}
		if sortNeeded {
			sorted_ := append([]genPair(nil), arr...)
			sort.SliceStable(sorted_, func(i, j int) bool { return sorted_[i].sql < sorted_[j].sql })
			exprs := make([]*exp.Expression, len(sorted_))
			for i, p := range sorted_ {
				exprs[i] = p.e
			}
			expression = resultFunc(false, exprs...)
		} else if deduped && len(arr) < len(flattened) {
			// we didn't have to sort but maybe we need to dedup
			uniqueOperand := flattened[0]
			if len(arr) == 1 {
				expression = oAnd(false, uniqueOperand, exp.NewTrue())
			} else {
				exprs := make([]*exp.Expression, len(arr))
				for i, p := range arr {
					exprs[i] = p.e
				}
				expression = resultFunc(false, exprs...)
			}
		}
	}

	return s.ann(original, expression)
}

// absorbAndEliminate mirrors Simplifier.absorb_and_eliminate:
//
//	absorption: A AND (A OR B) -> A ; A AND (NOT A OR B) -> A AND B ; ...
//	elimination: (A AND B) OR (A AND NOT B) -> A ; (A OR B) AND (A OR NOT B) -> A
func (s *Simplifier) absorbAndEliminate(expression *exp.Expression, root bool) *exp.Expression {
	original := expression
	if expression.Is(exp.And, exp.Or) && (root || !expression.SameParent()) {
		kind := exp.And
		if expression.Is(exp.And) {
			kind = exp.Or
		}

		ops := expression.Flatten(true)

		// Set of all operands, used to find complements for absorption.
		opSet := map[string]bool{}
		// Sub-operands, used to find subsets for absorption.
		subops := map[string][]map[string]bool{}
		// Pairs of complements, used for elimination.
		type pairEntry struct {
			other      *exp.Expression
			complement *exp.Expression
		}
		pairs := map[string][]pairEntry{}

		pairKey := func(x, y *exp.Expression) string {
			kx, ky := exprKey(x), exprKey(y)
			if kx == ky {
				return kx
			}
			if ky < kx {
				kx, ky = ky, kx
			}
			return kx + "\x00" + ky
		}

		// Populate the lookup tables
		for _, op := range ops {
			k := exprKey(op)
			opSet[k] = true

			if !op.Is(kind) {
				// In cases like: A OR (A AND B); subop will be A
				subops[k] = append(subops[k], map[string]bool{k: true})
				continue
			}

			// In cases like: (A AND B) OR (A AND B AND C)
			subset := map[string]bool{}
			for _, i := range op.Flatten(true) {
				subset[exprKey(i)] = true
			}
			for i := range subset {
				subops[i] = append(subops[i], subset)
			}

			a, b := unnestOperands(op)
			if a.Is(exp.Not) {
				pairs[pairKey(a.This(), b)] = append(pairs[pairKey(a.This(), b)], pairEntry{op, b})
			}
			if b.Is(exp.Not) {
				pairs[pairKey(a, b.This())] = append(pairs[pairKey(a, b.This())], pairEntry{op, a})
			}
		}

		for _, op := range ops {
			if !op.Is(kind) {
				continue
			}

			a, b := unnestOperands(op)

			// Absorb
			if a.Is(exp.Not) && opSet[exprKey(a.This())] {
				if kind == exp.And {
					a.Replace(exp.NewTrue())
				} else {
					a.Replace(exp.NewFalse())
				}
				continue
			}
			if b.Is(exp.Not) && opSet[exprKey(b.This())] {
				if kind == exp.And {
					b.Replace(exp.NewTrue())
				} else {
					b.Replace(exp.NewFalse())
				}
				continue
			}
			superset := map[string]bool{}
			for _, i := range op.Flatten(true) {
				superset[exprKey(i)] = true
			}
			absorbed := false
			for i := range superset {
				for _, subset := range subops[i] {
					if isProperSubset(subset, superset) {
						absorbed = true
						break
					}
				}
				if absorbed {
					break
				}
			}
			if absorbed {
				if kind == exp.And {
					op.Replace(exp.NewFalse())
				} else {
					op.Replace(exp.NewTrue())
				}
				continue
			}

			// Eliminate
			for _, entry := range pairs[pairKey(a, b)] {
				op.Replace(entry.complement)
				entry.other.Replace(entry.complement)
			}
		}
	}

	return s.ann(original, expression)
}

func isProperSubset(subset, superset map[string]bool) bool {
	if len(subset) >= len(superset) {
		return false
	}
	for k := range subset {
		if !superset[k] {
			return false
		}
	}
	return true
}

// simplifyEquality mirrors Simplifier.simplify_equality: x + 1 = 3 -> x = 2.
func (s *Simplifier) simplifyEquality(expression *exp.Expression) (result *exp.Expression) {
	result = expression
	defer catchUnsupportedUnit(&result, expression)

	if expression.Is(comparisonKinds...) {
		l, r := expression.This(), expression.Expr()

		if inverseOp(l.Kind()) == 0 {
			return expression
		}

		var aPredicate, bPredicate func(*exp.Expression) bool
		if r.IsNumber() {
			aPredicate = isNumberPred
			bPredicate = isNumberPred
		} else if isDateLiteral(r) {
			aPredicate = isDateLiteral
			bPredicate = isIntervalPred
		} else {
			return expression
		}

		var a, b *exp.Expression
		if isInverseDateOp(l.Kind()) {
			a = l.This()
			b = intervalOf(l)
		} else {
			a, b = l.This(), l.Expr()
		}

		if !aPredicate(a) && bPredicate(b) {
			// pass
		} else if !aPredicate(b) && bPredicate(a) {
			a, b = b, a
		} else {
			return expression
		}

		return s.ann(expression, exp.New(expression.Kind(),
			"this", a,
			"expression", exp.New(inverseOp(l.Kind()), "this", r, "expression", b),
		))
	}
	return expression
}

// intervalOf mirrors IntervalOp.interval().
func intervalOf(l *exp.Expression) *exp.Expression {
	var unit *exp.Expression
	if u := l.GetExpr("unit"); u != nil {
		unit = u.Copy()
	}
	return exp.New(exp.Interval, "this", l.Expr().Copy(), "unit", unit)
}

// simplifyLiterals mirrors Simplifier.simplify_literals.
func (s *Simplifier) simplifyLiterals(expression *exp.Expression, root bool) *exp.Expression {
	if expression.Is(exp.Binary) && !expression.Is(exp.Connector) {
		return s.ann(expression, s.flatSimplify(expression, s.simplifyBinary, root))
	}

	if expression.Is(exp.Neg) && expression.This().Is(exp.Neg) {
		return s.ann(expression, expression.This().This())
	}

	if isInverseDateOp(expression.Kind()) {
		if simplified := s.simplifyBinary(expression, expression.This(), intervalOf(expression)); simplified != nil {
			return s.ann(expression, simplified)
		}
		return expression
	}

	return expression
}

// simplifyIntegerCast mirrors Simplifier._simplify_integer_cast.
func (s *Simplifier) simplifyIntegerCast(expr *exp.Expression) *exp.Expression {
	var this *exp.Expression
	if expr.Is(exp.Cast) && expr.This().Is(exp.Cast) {
		this = s.simplifyIntegerCast(expr.This())
	} else {
		this = expr.This()
	}

	if expr.Is(exp.Cast) && isIntExpr(this) {
		num, _ := toPyNumber(this)
		v, fits := num.int64()
		to, _ := expr.GetExpr("to").Get("this").(exp.DType)

		// Remove the (up)cast from small (byte-sized) integers in predicates
		// which is side-effect free.
		if fits &&
			((v >= tinyintMin && v <= tinyintMax && signedIntegerTypes[to]) ||
				(v >= utinyintMin && v <= utinyintMax && unsignedIntegerTypes[to])) {
			return this
		}
	}

	return expr
}

// simplifyBinary mirrors Simplifier._simplify_binary.
func (s *Simplifier) simplifyBinary(expression, a, b *exp.Expression) *exp.Expression {
	if expression.Is(comparisonKinds...) {
		a = s.simplifyIntegerCast(a)
		b = s.simplifyIntegerCast(b)
	}

	if expression.Is(exp.Is) {
		var c *exp.Expression
		not := false
		if b.Is(exp.Not) {
			c = b.This()
			not = true
		} else {
			c = b
		}

		if isNull(c) {
			if a.Is(exp.Literal) {
				return booleanLiteral(not)
			}
			if isNull(a) {
				return booleanLiteral(!not)
			}
		}
	} else if expression.Is(exp.NullSafeEQ, exp.NullSafeNEQ, exp.PropertyEQ) {
		return nil
	} else if (isNull(a) || isNull(b)) && expression.Parent().Is(exp.If) {
		return exp.NewNull()
	}

	if a.IsNumber() && b.IsNumber() {
		numA, okA := toPyNumber(a)
		numB, okB := toPyNumber(b)
		if !okA || !okB {
			return nil
		}

		if expression.Is(exp.Add) {
			return oNumber(numAdd(numA, numB))
		}
		if expression.Is(exp.Mul) {
			return oNumber(numMul(numA, numB))
		}

		// We only simplify Sub, Div if a and b have the same parent because
		// they're not associative
		if expression.Is(exp.Sub) {
			if a.Parent() == b.Parent() {
				return oNumber(numSub(numA, numB))
			}
			return nil
		}
		if expression.Is(exp.Div) {
			// engines have differing int div behavior so intdiv is not safe
			if (numA.isIntKind() && numB.isIntKind()) || a.Parent() != b.Parent() {
				return nil
			}
			q, ok := numDiv(numA, numB)
			if !ok {
				return nil
			}
			return oNumber(q)
		}

		if boolean := evalBoolean(expression, compareNums(numA, numB)); boolean != nil {
			return boolean
		}
	} else if a.IsString() && b.IsString() {
		if boolean := evalBoolean(expression, compareStrings(a.GetString("this"), b.GetString("this"))); boolean != nil {
			return boolean
		}
	} else if isDateLiteral(a) && b.Is(exp.Interval) {
		date, dateOk := extractDate(a)
		delta, deltaOk := extractInterval(b)
		if dateOk && deltaOk {
			if expression.Is(exp.Add, exp.DateAdd, exp.DatetimeAdd) {
				return dateLiteral(date.addDelta(delta), extractType(a))
			}
			if expression.Is(exp.Sub, exp.DateSub, exp.DatetimeSub) {
				return dateLiteral(date.subDelta(delta), extractType(a))
			}
		}
	} else if a.Is(exp.Interval) && isDateLiteral(b) {
		delta, deltaOk := extractInterval(a)
		date, dateOk := extractDate(b)
		// you cannot subtract a date from an interval
		if deltaOk && dateOk && expression.Is(exp.Add) {
			return dateLiteral(date.addDelta(delta), extractType(b))
		}
	} else if isDateLiteral(a) && isDateLiteral(b) {
		if expression.Is(exp.Predicate) {
			dateA, _ := extractDate(a)
			dateB, _ := extractDate(b)
			if boolean := evalBoolean(expression, compareDates(dateA, dateB)); boolean != nil {
				return boolean
			}
		}
	}

	return nil
}

// simplifyCoalesce mirrors Simplifier.simplify_coalesce.
func (s *Simplifier) simplifyCoalesce(expression *exp.Expression) *exp.Expression {
	// COALESCE(x) -> x
	if expression.Is(exp.Coalesce) &&
		(len(expression.Expressions()) == 0 || isNonNullConstant(expression.This())) &&
		// COALESCE is also used as a Spark partitioning hint
		!expression.Parent().Is(exp.Hint) {
		return s.ann(expression, expression.This())
	}

	if s.flags.CoalesceComparisonNonStandard {
		return expression
	}

	if !expression.Is(comparisonKinds...) {
		return expression
	}

	var coalesce, other *exp.Expression
	if expression.This().Is(exp.Coalesce) {
		coalesce = expression.This()
		other = expression.Expr()
	} else if expression.Expr().Is(exp.Coalesce) {
		coalesce = expression.Expr()
		other = expression.This()
	} else {
		return expression
	}

	// This transformation is valid for non-constants, but it really only
	// does anything if they are both constants.
	if !isConstant(other) {
		return expression
	}

	// Find the first constant arg
	var arg *exp.Expression
	argIndex := -1
	for i, candidate := range coalesce.Expressions() {
		if isConstant(candidate) {
			arg = candidate
			argIndex = i
			break
		}
	}
	if argIndex < 0 {
		return expression
	}

	coalesce.Set("expressions", append([]any{}, coalesce.GetList("expressions")[:argIndex]...))

	// Remove the COALESCE function. This is an optimization, skipping a
	// simplify iteration, since we already remove COALESCE at the top of
	// this function.
	this := coalesce
	if len(coalesce.Expressions()) == 0 {
		this = coalesce.This()
	}

	// This expression is more complex than when we started, but it will get
	// simplified further
	return s.ann(expression, oParen(
		oOr(false,
			oAnd(false,
				oNot(oBinop(exp.Is, this, exp.NewNull()), false),
				expression.Copy(),
			),
			oAnd(false,
				oBinop(exp.Is, this, exp.NewNull()),
				exp.New(expression.Kind(), "this", arg.Copy(), "expression", other.Copy()),
			),
		),
		false,
	))
}

// simplifyConcat mirrors Simplifier.simplify_concat: reduces all groups that
// contain string literals by concatenating them.
func (s *Simplifier) simplifyConcat(expression *exp.Expression) *exp.Expression {
	if !expression.Is(exp.Concat, exp.DPipe) ||
		// We can't reduce a CONCAT_WS call if we don't statically know the separator
		(expression.Is(exp.ConcatWs) && !seqGetExpr(expression.Expressions(), 0).IsString()) {
		return expression
	}

	var sepExpr *exp.Expression
	sep := ""
	var expressions []*exp.Expression
	isConcatWs := expression.Is(exp.ConcatWs)
	if isConcatWs {
		all := expression.Expressions()
		sepExpr = all[0]
		expressions = all[1:]
		sep = sepExpr.Name()
	} else {
		expressions = expression.Expressions()
	}

	source := expressions
	if len(source) == 0 {
		source = expression.Flatten(true)
	}

	var newArgs []*exp.Expression
	for i := 0; i < len(source); {
		isStringGroup := source[i].IsString()
		j := i
		for j < len(source) && source[j].IsString() == isStringGroup {
			j++
		}
		if isStringGroup {
			parts := make([]string, 0, j-i)
			for _, str := range source[i:j] {
				parts = append(parts, str.Name())
			}
			newArgs = append(newArgs, oString(strings.Join(parts, sep)))
		} else {
			newArgs = append(newArgs, source[i:j]...)
		}
		i = j
	}

	if len(newArgs) == 1 && newArgs[0].IsString() {
		return s.ann(expression, newArgs[0])
	}

	if isConcatWs {
		newArgs = append([]*exp.Expression{sepExpr}, newArgs...)
		return s.ann(expression, exp.New(exp.ConcatWs, "expressions", exp.ToList(newArgs)))
	}
	if expression.Is(exp.DPipe) {
		result := newArgs[0]
		for _, e := range newArgs[1:] {
			result = exp.New(exp.DPipe, "this", result, "expression", e)
		}
		return s.ann(expression, result)
	}

	return s.ann(expression, exp.New(exp.Concat,
		"expressions", exp.ToList(newArgs),
		"safe", expression.Get("safe"),
		"coalesce", expression.Get("coalesce"),
	))
}

// simplifyConditionals mirrors Simplifier.simplify_conditionals: simplifies
// IF/CASE if their condition is statically known.
func (s *Simplifier) simplifyConditionals(expression *exp.Expression) *exp.Expression {
	if expression.Is(exp.Case) {
		this := expression.This()
		// Python iterates the live `ifs` list while popping from it, which
		// skips the element following a removed one; mirror with an index.
		for i := 0; i < len(expression.GetList("ifs")); i++ {
			caseIf, _ := expression.GetList("ifs")[i].(*exp.Expression)
			if caseIf == nil {
				continue
			}
			cond := caseIf.This()
			if this != nil {
				// Convert CASE x WHEN matching_value ... to CASE WHEN x = matching_value ...
				cond = cond.Replace(oBinop(exp.EQ, this.Pop(), cond))
			}

			if alwaysTrue(cond) {
				return s.ann(expression, caseIf.GetExpr("true"))
			}

			if alwaysFalse(cond) {
				caseIf.Pop()
				if len(expression.GetList("ifs")) == 0 {
					if def := expression.GetExpr("default"); def != nil {
						return s.ann(expression, def)
					}
					return s.ann(expression, exp.NewNull())
				}
			}
		}
	} else if expression.Is(exp.If) && !expression.Parent().Is(exp.Case) {
		if alwaysTrue(expression.This()) {
			return s.ann(expression, expression.GetExpr("true"))
		}
		if alwaysFalse(expression.This()) {
			if f := expression.GetExpr("false"); f != nil {
				return s.ann(expression, f)
			}
			return s.ann(expression, exp.NewNull())
		}
	}

	return expression
}

// simplifyStartswith mirrors Simplifier.simplify_startswith.
func (s *Simplifier) simplifyStartswith(expression *exp.Expression) *exp.Expression {
	if expression.Is(exp.StartsWith) &&
		expression.This().IsString() &&
		expression.Expr().IsString() {
		return s.ann(expression, oConvert(strings.HasPrefix(expression.Name(), expression.Expr().Name())))
	}

	return expression
}

// isDatetruncPredicate mirrors Simplifier._is_datetrunc_predicate.
func (s *Simplifier) isDatetruncPredicate(left, right *exp.Expression) bool {
	return left.Is(exp.DateTrunc, exp.TimestampTrunc) && isDateLiteral(right)
}

// datetruncRange mirrors simplify._datetrunc_range.
func (s *Simplifier) datetruncRange(date pyDate, unit string) (dateRange, bool) {
	floor := dateFloor(date, unit, s.flags.WeekOffset)
	if !date.equal(floor) {
		// This will always be False, except for NULL values.
		return dateRange{}, false
	}
	return dateRange{lo: floor, hi: floor.addDelta(interval(unit, 1))}, true
}

// datetruncEqExpression mirrors simplify._datetrunc_eq_expression.
func datetruncEqExpression(left *exp.Expression, drange dateRange, targetType *exp.Expression) *exp.Expression {
	return oAnd(false,
		oBinop(exp.GTE, left, dateLiteral(drange.lo, targetType)),
		oBinop(exp.LT, left, dateLiteral(drange.hi, targetType)),
	)
}

// datetruncBinaryTransform mirrors Simplifier.DATETRUNC_BINARY_COMPARISONS.
func (s *Simplifier) datetruncBinaryTransform(comparison exp.Kind, l *exp.Expression, dt pyDate, unit string, targetType *exp.Expression) *exp.Expression {
	weekOffset := s.flags.WeekOffset
	switch comparison {
	case exp.LT:
		floor := dateFloor(dt, unit, weekOffset)
		value := dt
		if !dt.equal(floor) {
			value = floor.addDelta(interval(unit, 1))
		}
		return oBinop(exp.LT, l, dateLiteral(value, targetType))
	case exp.GT:
		return oBinop(exp.GTE, l, dateLiteral(dateFloor(dt, unit, weekOffset).addDelta(interval(unit, 1)), targetType))
	case exp.LTE:
		return oBinop(exp.LT, l, dateLiteral(dateFloor(dt, unit, weekOffset).addDelta(interval(unit, 1)), targetType))
	case exp.GTE:
		return oBinop(exp.GTE, l, dateLiteral(dateCeil(dt, unit, weekOffset), targetType))
	case exp.EQ:
		drange, ok := s.datetruncRange(dt, unit)
		if !ok {
			return nil
		}
		return datetruncEqExpression(l, drange, targetType)
	case exp.NEQ:
		drange, ok := s.datetruncRange(dt, unit)
		if !ok {
			return nil
		}
		return oAnd(false,
			oBinop(exp.LT, l, dateLiteral(drange.lo, targetType)),
			oBinop(exp.GTE, l, dateLiteral(drange.hi, targetType)),
		)
	}
	return nil
}

// isDatetruncComparison mirrors `comparison in DATETRUNC_COMPARISONS`.
func isDatetruncComparison(k exp.Kind) bool {
	switch k {
	case exp.In, exp.LT, exp.GT, exp.LTE, exp.GTE, exp.EQ, exp.NEQ:
		return true
	}
	return false
}

// simplifyDatetrunc mirrors Simplifier.simplify_datetrunc: simplify
// expressions like DATE_TRUNC('year', x) >= CAST('2021-01-01' AS DATE).
func (s *Simplifier) simplifyDatetrunc(expression *exp.Expression) (result *exp.Expression) {
	result = expression
	defer catchUnsupportedUnit(&result, expression)

	comparison := expression.Kind()

	if expression.Is(exp.DateTrunc, exp.TimestampTrunc) {
		this := expression.This()
		truncType := extractType(this)
		date, ok := extractDate(this)
		unit := expression.GetExpr("unit")
		if ok && unit != nil {
			return s.ann(expression, dateLiteral(
				dateFloor(date, strings.ToLower(unit.Name()), s.flags.WeekOffset),
				truncType,
			))
		}
	} else if !isDatetruncComparison(comparison) {
		return expression
	}

	if expression.Is(exp.Binary) {
		l, r := expression.This(), expression.Expr()

		if !s.isDatetruncPredicate(l, r) || !l.Is(exp.DateTrunc, exp.TimestampTrunc) {
			return expression
		}

		truncArg := l.This()
		unit := strings.ToLower(l.GetExpr("unit").Name())
		date, ok := extractDate(r)

		if !ok {
			return expression
		}

		if transformed := s.datetruncBinaryTransform(comparison, truncArg, date, unit, extractType(r)); transformed != nil {
			return s.ann(expression, transformed)
		}
		return expression
	}

	if expression.Is(exp.In) {
		l := expression.This()
		rs := expression.Expressions()

		allPredicates := len(rs) > 0
		for _, r := range rs {
			if !s.isDatetruncPredicate(l, r) {
				allPredicates = false
				break
			}
		}

		if allPredicates && l.Is(exp.DateTrunc, exp.TimestampTrunc) {
			unit := strings.ToLower(l.GetExpr("unit").Name())

			var ranges []dateRange
			for _, r := range rs {
				date, ok := extractDate(r)
				if !ok {
					return expression
				}
				if drange, ok := s.datetruncRange(date, unit); ok {
					ranges = append(ranges, drange)
				}
			}

			if len(ranges) == 0 {
				return expression
			}

			merged := mergeRanges(ranges)
			targetType := extractType(rs...)

			ors := make([]*exp.Expression, 0, len(merged))
			for _, drange := range merged {
				ors = append(ors, datetruncEqExpression(l, drange, targetType))
			}
			return s.ann(expression, oOr(false, ors...))
		}
	}

	return expression
}

// sortComparison mirrors Simplifier.sort_comparison.
func (s *Simplifier) sortComparison(expression *exp.Expression) *exp.Expression {
	if complementComparison(expression.Kind()) != 0 {
		l, r := expression.This(), expression.Expr()
		lColumn := l.Is(exp.Column)
		rColumn := r.Is(exp.Column)
		lConst := isConstant(l)
		rConst := isConstant(r)

		if (lColumn && !rColumn) ||
			(rConst && !lConst) ||
			r.Is(exp.SubqueryPredicate) {
			return expression
		}
		if (rColumn && !lColumn) || (lConst && !rConst) || gen(l) > gen(r) {
			kind := inverseComparison(expression.Kind())
			if kind == 0 {
				kind = expression.Kind()
			}
			return s.ann(expression, exp.New(kind, "this", r, "expression", l))
		}
	}
	return expression
}

// flatSimplify mirrors Simplifier._flat_simplify.
func (s *Simplifier) flatSimplify(expression *exp.Expression, simplifier func(expression, a, b *exp.Expression) *exp.Expression, root bool) *exp.Expression {
	if root || !expression.SameParent() {
		var operands []*exp.Expression
		queue := append([]*exp.Expression(nil), expression.Flatten(false)...)
		size := len(queue)

		// The pairwise scan below is O(n^2); for connectors, skip it when no
		// operand can possibly combine (see Python comment).
		if expression.Is(exp.Connector) {
			combinable := false
			for _, op := range queue {
				if op.Is(connectorCombinableKinds...) {
					combinable = true
					break
				}
			}
			if !combinable {
				return expression
			}
		}

		for len(queue) > 0 {
			a := queue[0]
			queue = queue[1:]

			combined := false
			for _, b := range queue {
				result := simplifier(expression, a, b)

				if result != nil && result != expression {
					// Python: queue.remove(b) removes the first element that
					// compares (structurally) equal to b.
					for i, candidate := range queue {
						if exprEqual(candidate, b) {
							queue = append(queue[:i], queue[i+1:]...)
							break
						}
					}
					queue = append([]*exp.Expression{result}, queue...)
					combined = true
					break
				}
			}
			if !combined {
				operands = append(operands, a)
			}
		}

		if len(operands) < size {
			result := operands[0]
			for _, b := range operands[1:] {
				result = exp.New(expression.Kind(), "this", result, "expression", b)
			}
			return result
		}
	}
	return expression
}

// ---------------------------------------------------------------------------
// Small structural-equality set used by _simplify_comparison.
// ---------------------------------------------------------------------------

type exprSet struct {
	keys  map[string]bool
	items []*exp.Expression
}

func newExprSet() *exprSet { return &exprSet{keys: map[string]bool{}} }

func exprSetOf(items ...*exp.Expression) *exprSet {
	s := newExprSet()
	for _, item := range items {
		s.add(item)
	}
	return s
}

func (s *exprSet) add(e *exp.Expression) {
	k := exprKey(e)
	if !s.keys[k] {
		s.keys[k] = true
		s.items = append(s.items, e)
	}
}

func (s *exprSet) has(e *exp.Expression) bool { return s.keys[exprKey(e)] }

func (s *exprSet) len() int { return len(s.items) }

func (s *exprSet) first() *exp.Expression { return s.items[0] }

func (s *exprSet) intersect(other *exprSet) *exprSet {
	out := newExprSet()
	for _, item := range s.items {
		if other.has(item) {
			out.add(item)
		}
	}
	return out
}

func (s *exprSet) minus(other *exprSet) *exprSet {
	out := newExprSet()
	for _, item := range s.items {
		if !other.has(item) {
			out.add(item)
		}
	}
	return out
}

func (s *exprSet) filter(pred func(*exp.Expression) bool) *exprSet {
	out := newExprSet()
	for _, item := range s.items {
		if pred(item) {
			out.add(item)
		}
	}
	return out
}
