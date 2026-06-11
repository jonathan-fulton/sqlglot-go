package optimizer

// Ports of the sqlglot/helper.py and exp-builder utilities that
// optimizer/simplify.py and optimizer/normalize.py rely on. They live here
// (package optimizer) so the exp package stays untouched, mirroring the
// transforms package's convention.

import (
	"fmt"
	"sort"
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// ---------------------------------------------------------------------------
// Structural hashing / equality (Python Expression.__hash__ / __eq__).
// ---------------------------------------------------------------------------

// exprKey returns a canonical structural key for an expression, mirroring
// Python's Expression.__hash__: the class key plus all args in sorted-key
// order, lowercasing plain strings (except for _hash_raw_args classes) and
// skipping None/False values. Two expressions are == in Python iff they have
// the same type and hash; here iff their keys are equal.
func exprKey(e *exp.Expression) string {
	var sb strings.Builder
	appendExprKey(&sb, e)
	return sb.String()
}

func appendExprKey(sb *strings.Builder, e *exp.Expression) {
	sb.WriteString(e.Kind().Key())
	sb.WriteByte('(')
	keys := append([]string(nil), e.ArgKeys()...)
	sort.Strings(keys)

	// _hash_raw_args = True on Literal and Identifier.
	if e.Is(exp.Literal, exp.Identifier) {
		for _, k := range keys {
			v := e.Get(k)
			if truthy(v) {
				sb.WriteString(k)
				sb.WriteByte('=')
				appendKeyValue(sb, v, false)
				sb.WriteByte(';')
			}
		}
		sb.WriteByte(')')
		return
	}

	for _, k := range keys {
		switch v := e.Get(k).(type) {
		case nil:
		case []any:
			for _, x := range v {
				if x == nil || x == false {
					sb.WriteString(k)
					sb.WriteByte(';')
					continue
				}
				sb.WriteString(k)
				sb.WriteByte('=')
				appendKeyValue(sb, x, true)
				sb.WriteByte(';')
			}
		case bool:
			if v {
				sb.WriteString(k)
				sb.WriteString("=#t;")
			}
		default:
			sb.WriteString(k)
			sb.WriteByte('=')
			appendKeyValue(sb, v, true)
			sb.WriteByte(';')
		}
	}
	sb.WriteByte(')')
}

func appendKeyValue(sb *strings.Builder, v any, lower bool) {
	switch x := v.(type) {
	case *exp.Expression:
		appendExprKey(sb, x)
	case string:
		if lower {
			x = strings.ToLower(x)
		}
		sb.WriteString(fmt.Sprintf("s%q", x))
	case bool:
		if x {
			sb.WriteString("#t")
		} else {
			sb.WriteString("#f")
		}
	case exp.DType:
		sb.WriteString("d:")
		sb.WriteString(string(x))
	default:
		sb.WriteString(fmt.Sprintf("%T:%v", x, x))
	}
}

// exprEqual mirrors Python Expression.__eq__ (type + hash equality).
func exprEqual(a, b *exp.Expression) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if a.Kind() != b.Kind() {
		return false
	}
	return exprKey(a) == exprKey(b)
}

// whileChanging mirrors helper.while_changing.
func whileChanging(expression *exp.Expression, fn func(*exp.Expression) *exp.Expression) *exp.Expression {
	for {
		startHash := exprKey(expression)
		expression = fn(expression)
		endHash := exprKey(expression)
		if startHash == endHash {
			break
		}
	}
	return expression
}

// ---------------------------------------------------------------------------
// exp builders (Python exp.and_/or_/xor/not_/paren/convert/_binop/...).
// ---------------------------------------------------------------------------

func maybeCopy(e *exp.Expression, copy bool) *exp.Expression {
	if copy {
		return e.Copy()
	}
	return e
}

// oWrap mirrors expressions._wrap.
func oWrap(e *exp.Expression, kind exp.Kind) *exp.Expression {
	if e.Is(kind) {
		return exp.New(exp.Paren, "this", e)
	}
	return e
}

// oCombine mirrors expressions._combine (wrap=True).
func oCombine(kind exp.Kind, copy bool, expressions ...*exp.Expression) *exp.Expression {
	var conditions []*exp.Expression
	for _, e := range expressions {
		if e != nil {
			conditions = append(conditions, maybeCopy(e, copy))
		}
	}
	this := conditions[0]
	rest := conditions[1:]
	if len(rest) > 0 {
		this = oWrap(this, exp.Connector)
	}
	for _, e := range rest {
		this = exp.New(kind, "this", this, "expression", oWrap(e, exp.Connector))
	}
	return this
}

// oAnd / oOr / oXor mirror exp.and_ / exp.or_ / exp.xor.
func oAnd(copy bool, expressions ...*exp.Expression) *exp.Expression {
	return oCombine(exp.And, copy, expressions...)
}

func oOr(copy bool, expressions ...*exp.Expression) *exp.Expression {
	return oCombine(exp.Or, copy, expressions...)
}

func oXor(copy bool, expressions ...*exp.Expression) *exp.Expression {
	return oCombine(exp.Xor, copy, expressions...)
}

// oNot mirrors exp.not_.
func oNot(e *exp.Expression, copy bool) *exp.Expression {
	return exp.New(exp.Not, "this", oWrap(maybeCopy(e, copy), exp.Connector))
}

// oParen mirrors exp.paren.
func oParen(e *exp.Expression, copy bool) *exp.Expression {
	return exp.New(exp.Paren, "this", maybeCopy(e, copy))
}

// oConvert mirrors exp.convert for the value shapes simplify produces.
func oConvert(value any) *exp.Expression {
	switch v := value.(type) {
	case *exp.Expression:
		return v
	case bool:
		return exp.New(exp.Boolean, "this", v)
	case string:
		return oString(v)
	}
	panic(fmt.Sprintf("optimizer: cannot convert %T", value))
}

// oBinop mirrors Condition._binop (reverse=False): copies both operands and
// wraps Binary operands in parens.
func oBinop(kind exp.Kind, this *exp.Expression, other *exp.Expression) *exp.Expression {
	t := this.Copy()
	o := other.Copy()
	if !t.Is(kind) && !o.Is(kind) {
		t = oWrap(t, exp.Binary)
		o = oWrap(o, exp.Binary)
	}
	return exp.New(kind, "this", t, "expression", o)
}

// oString mirrors exp.Literal.string.
func oString(s string) *exp.Expression {
	return exp.New(exp.Literal, "this", s, "is_string", true)
}

// oNumber mirrors exp.Literal.number for pyNum values: negative numbers
// become Neg(abs).
func oNumber(n pyNum) *exp.Expression {
	if n.sign() < 0 {
		return exp.New(exp.Neg, "this", exp.New(exp.Literal, "this", n.abs().String(), "is_string", false))
	}
	return exp.New(exp.Literal, "this", n.String(), "is_string", false)
}

// oDataType builds DataType(this=dtype) (DataType.build for a plain type).
func oDataType(dtype exp.DType) *exp.Expression {
	return exp.New(exp.DataType, "this", dtype)
}

// oCast mirrors exp.cast(expression, to) for fresh (non-Cast) expressions;
// to is copied like DataType.build(copy=True), and the Cast's type is set.
func oCast(e *exp.Expression, to *exp.Expression) *exp.Expression {
	dataType := to.Copy()
	c := exp.New(exp.Cast, "this", e, "to", dataType)
	c.SetType(dataType)
	return c
}

// unnestOperands mirrors Expression.unnest_operands for binary nodes.
func unnestOperands(e *exp.Expression) (*exp.Expression, *exp.Expression) {
	var ops []*exp.Expression
	e.IterExpressions(func(x *exp.Expression) bool {
		ops = append(ops, x.Unnest())
		return true
	})
	if len(ops) < 2 {
		return seqGetExpr(ops, 0), nil
	}
	return ops[0], ops[1]
}

func seqGetExpr(list []*exp.Expression, i int) *exp.Expression {
	if i >= 0 && i < len(list) {
		return list[i]
	}
	return nil
}

// replaceChildren mirrors exp.replace_children.
func replaceChildren(expression *exp.Expression, fn func(*exp.Expression) *exp.Expression) {
	keys := append([]string(nil), expression.ArgKeys()...)
	for _, k := range keys {
		v := expression.Get(k)
		list, isList := v.([]any)
		childNodes := list
		if !isList {
			childNodes = []any{v}
		}
		newChildNodes := make([]any, 0, len(childNodes))
		for _, cn := range childNodes {
			if x, ok := cn.(*exp.Expression); ok {
				newChildNodes = append(newChildNodes, fn(x))
			} else {
				newChildNodes = append(newChildNodes, cn)
			}
		}
		if isList {
			expression.Set(k, newChildNodes)
		} else if len(newChildNodes) > 0 {
			expression.Set(k, newChildNodes[0])
		} else {
			expression.Set(k, nil)
		}
	}
}

// dateRange mirrors the (low, high) tuples in simplify's datetrunc logic.
type dateRange struct {
	lo, hi pyDate
}

// mergeRanges mirrors helper.merge_ranges.
func mergeRanges(ranges []dateRange) []dateRange {
	if len(ranges) == 0 {
		return nil
	}
	sorted_ := append([]dateRange(nil), ranges...)
	sort.SliceStable(sorted_, func(i, j int) bool {
		if c := sorted_[i].lo.cmp(sorted_[j].lo); c != 0 {
			return c < 0
		}
		return sorted_[i].hi.cmp(sorted_[j].hi) < 0
	})
	merged := []dateRange{sorted_[0]}
	for _, r := range sorted_[1:] {
		last := &merged[len(merged)-1]
		if r.lo.cmp(last.hi) <= 0 {
			if r.hi.cmp(last.hi) > 0 {
				last.hi = r.hi
			}
		} else {
			merged = append(merged, r)
		}
	}
	return merged
}
