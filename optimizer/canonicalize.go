// Port of Python sqlglot/optimizer/canonicalize.py.
package optimizer

import (
	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// Canonicalize mirrors canonicalize.canonicalize: converts a SQL expression
// into a standard form. This method relies on annotate_types because many of
// the conversions rely on type inference.
func Canonicalize(expression *exp.Expression, dialectName string) (result *exp.Expression, err error) {
	defer catchOptimizeError(&err)

	d, err := getDialect(dialectName)
	if err != nil {
		return nil, err
	}

	canonicalizeFn := func(e *exp.Expression) *exp.Expression {
		if !isCanonicalizeType(e) {
			return e
		}
		e = addTextToConcat(e)
		e = replaceDateFuncs(e, d)
		e = coerceType(e, d.flags.PromoteToInferredDatetimeType)
		e = removeRedundantCasts(e)
		e = ensureBools(e, replaceIntPredicate)
		e = removeAscendingOrder(e)
		return e
	}

	return replaceTree(expression, canonicalizeFn), nil
}

// coercibleDateOps mirrors canonicalize.COERCIBLE_DATE_OPS.
var coercibleDateOps = []exp.Kind{
	exp.Add, exp.Sub, exp.EQ, exp.NEQ, exp.GT, exp.GTE, exp.LT, exp.LTE,
	exp.NullSafeEQ, exp.NullSafeNEQ,
}

// isCanonicalizeType mirrors the membership check against
// canonicalize._CANONICALIZE_TYPES.
func isCanonicalizeType(e *exp.Expression) bool {
	if e.Is(coercibleDateOps...) {
		return true
	}
	return e.Is(
		// add_text_to_concat: exp.Add is covered by coercibleDateOps
		// replace_date_funcs
		exp.Date, exp.TsOrDsToDate, exp.Timestamp,
		// coerce_type
		exp.Between, exp.Extract, exp.DateAdd, exp.DateSub, exp.DateTrunc, exp.DateDiff,
		// remove_redundant_casts
		exp.Cast,
		// ensure_bools
		exp.Connector, exp.Not, exp.If, exp.Where, exp.Having,
		// remove_ascending_order
		exp.Ordered,
	)
}

// addTextToConcat mirrors canonicalize.add_text_to_concat.
func addTextToConcat(node *exp.Expression) *exp.Expression {
	if node.Is(exp.Add) && node.Type() != nil && textTypes[dtypeOf(node.Type())] {
		// All known dialects, i.e. Redshift and T-SQL, that support
		// concatenating strings with the + operator do not coalesce NULLs.
		node = exp.New(exp.Concat,
			"expressions", exp.NewList(node.This(), node.Expr()),
			"coalesce", false,
		)
	}
	return node
}

// replaceDateFuncs mirrors canonicalize.replace_date_funcs.
func replaceDateFuncs(node *exp.Expression, d *qualifyDialect) *exp.Expression {
	if node.Is(exp.Date, exp.TsOrDsToDate) &&
		len(node.GetList("expressions")) == 0 &&
		node.GetExpr("zone") == nil &&
		node.This() != nil && node.This().IsString() &&
		isISODate(exprName(node.This())) {
		return canonCast(node.This(), oDataType(exp.DTypeDATE))
	}
	if node.Is(exp.Timestamp) && node.GetExpr("zone") == nil {
		if node.Type() == nil {
			annotated, err := AnnotateTypes(node, nil, d.name)
			if err == nil {
				node = annotated
			}
		}
		to := node.Type()
		if to == nil {
			to = oDataType(exp.DTypeTIMESTAMP)
		}
		return canonCast(node.This(), to)
	}

	return node
}

// coerceType mirrors canonicalize.coerce_type.
func coerceType(node *exp.Expression, promoteToInferredDatetimeType bool) *exp.Expression {
	switch {
	case node.Is(coercibleDateOps...):
		canonCoerceDate(node.This(), node.Expr(), promoteToInferredDatetimeType)
	case node.Is(exp.Between):
		canonCoerceDate(node.This(), node.GetExpr("low"), promoteToInferredDatetimeType)
	case node.Is(exp.Extract):
		if expr := node.Expr(); expr != nil && (expr.Type() == nil || !temporalTypes[dtypeOf(expr.Type())]) {
			replaceCast(node.Expr(), oDataType(exp.DTypeDATETIME))
		}
	case node.Is(exp.DateAdd, exp.DateSub, exp.DateTrunc):
		coerceTimeunitArg(node.This(), node.GetExpr("unit"))
	case node.Is(exp.DateDiff):
		coerceDatediffArgs(node)
	}

	return node
}

// removeRedundantCasts mirrors canonicalize.remove_redundant_casts.
func removeRedundantCasts(expression *exp.Expression) *exp.Expression {
	if expression.Is(exp.Cast) &&
		expression.This() != nil && expression.This().Type() != nil &&
		exprEqual(expression.GetExpr("to"), expression.This().Type()) {
		return expression.This()
	}

	if expression.Is(exp.Date, exp.TsOrDsToDate) &&
		expression.This() != nil && expression.This().Type() != nil &&
		dtypeOf(expression.This().Type()) == exp.DTypeDATE &&
		len(expression.This().Type().GetList("expressions")) == 0 {
		return expression.This()
	}

	return expression
}

// ensureBools mirrors canonicalize.ensure_bools.
func ensureBools(expression *exp.Expression, replaceFunc func(*exp.Expression)) *exp.Expression {
	if expression.Is(exp.Connector) {
		replaceFunc(expression.This())
		replaceFunc(expression.Expr())
	} else if expression.Is(exp.Not) {
		replaceFunc(expression.This())
		// We can't replace num in CASE x WHEN num ..., because it's not the full predicate
	} else if expression.Is(exp.If) &&
		!(expression.Parent().Is(exp.Case) && expression.Parent().This() != nil) {
		replaceFunc(expression.This())
	} else if expression.Is(exp.Where, exp.Having) {
		replaceFunc(expression.This())
	}

	return expression
}

// removeAscendingOrder mirrors canonicalize.remove_ascending_order.
func removeAscendingOrder(expression *exp.Expression) *exp.Expression {
	if expression.Is(exp.Ordered) {
		if desc, ok := expression.Get("desc").(bool); ok && !desc {
			// Convert ORDER BY a ASC to ORDER BY a
			expression.Set("desc", nil)
		}
	}

	return expression
}

// coerceDate mirrors canonicalize._coerce_date.
func canonCoerceDate(a, b *exp.Expression, promoteToInferredDatetimeType bool) {
	if a == nil || b == nil {
		return
	}
	for _, pair := range [][2]*exp.Expression{{a, b}, {b, a}} {
		x, y := pair[0], pair[1]
		if y.Is(exp.Interval) {
			x = coerceTimeunitArg(x, y.GetExpr("unit"))
		}

		xType := x.Type()
		if xType == nil || !temporalTypes[dtypeOf(xType)] ||
			y.Type() == nil || !textTypes[dtypeOf(y.Type())] {
			continue
		}

		targetType := xType
		if promoteToInferredDatetimeType {
			var bType exp.DType
			if y.IsString() {
				dateText := exprName(y)
				if isISODate(dateText) {
					bType = exp.DTypeDATE
				} else if isISODatetime(dateText) {
					bType = exp.DTypeDATETIME
				} else {
					bType = dtypeOf(xType)
				}
			} else {
				// If y is not a datetime string, we conservatively promote it to a
				// DATETIME, in order to ensure there are no surprising truncations
				// due to downcasting
				bType = exp.DTypeDATETIME
			}

			if defaultCoercesTo[dtypeOf(xType)][bType] {
				targetType = oDataType(bType)
			}
		}

		if !exprEqual(targetType, xType) {
			replaceCast(x, targetType)
		}

		replaceCast(y, targetType)
	}
}

// coerceTimeunitArg mirrors canonicalize._coerce_timeunit_arg.
func coerceTimeunitArg(arg, unit *exp.Expression) *exp.Expression {
	if arg == nil || arg.Type() == nil {
		return arg
	}

	if textTypes[dtypeOf(arg.Type())] {
		dateText := exprName(arg)
		isoDate := isISODate(dateText)

		if isoDate && isDateUnit(unit) {
			return arg.Replace(canonCast(arg.Copy(), oDataType(exp.DTypeDATE)))
		}

		// An ISO date is also an ISO datetime, but not vice versa
		if isoDate || isISODatetime(dateText) {
			return arg.Replace(canonCast(arg.Copy(), oDataType(exp.DTypeDATETIME)))
		}
	} else if dtypeOf(arg.Type()) == exp.DTypeDATE && !isDateUnit(unit) {
		return arg.Replace(canonCast(arg.Copy(), oDataType(exp.DTypeDATETIME)))
	}

	return arg
}

// coerceDatediffArgs mirrors canonicalize._coerce_datediff_args.
func coerceDatediffArgs(node *exp.Expression) {
	for _, e := range []*exp.Expression{node.This(), node.Expr()} {
		if e == nil {
			continue
		}
		if e.Type() == nil || !temporalTypes[dtypeOf(e.Type())] {
			e.Replace(canonCast(e.Copy(), oDataType(exp.DTypeDATETIME)))
		}
	}
}

// replaceCast mirrors canonicalize._replace_cast.
func replaceCast(node *exp.Expression, to *exp.Expression) {
	node.Replace(canonCast(node.Copy(), to))
}

// canonCast mirrors exp.cast(expression, to) including the "don't re-cast if
// the expression is already a cast to the correct type" check (with the
// default dialect's empty TYPE_MAPPING).
func canonCast(expression *exp.Expression, to *exp.Expression) *exp.Expression {
	dataType := to.Copy()

	if expression.Is(exp.Cast) {
		existing := expression.GetExpr("to")
		if existing != nil && (exprEqual(existing, dataType) || dtypeOf(existing) == dtypeOf(dataType)) {
			return expression
		}
	}

	c := exp.New(exp.Cast, "this", expression, "to", dataType)
	c.SetType(dataType)
	return c
}

// replaceIntPredicate mirrors canonicalize._replace_int_predicate.
//
// This was originally designed for Presto; there is a similar transform for
// T-SQL. It only operates on int types because Presto has a boolean type
// whereas T-SQL doesn't (people use bits).
func replaceIntPredicate(expression *exp.Expression) {
	if expression == nil {
		return
	}
	if expression.Is(exp.Coalesce) {
		expression.IterExpressions(func(child *exp.Expression) bool {
			replaceIntPredicate(child)
			return true
		})
	} else if expression.Type() != nil && integerTypes[dtypeOf(expression.Type())] {
		expression.Replace(oBinop(exp.NEQ, expression, numberLiteral(0)))
	}
}
