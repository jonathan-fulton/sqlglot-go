// Port of Python sqlglot/typing/spark2.py.
package optimizer

import "github.com/jonathan-fulton/sqlglot-go/exp"

// spark2AnnotateBySimilarArgs mirrors _annotate_by_similar_args: type
// inference for CONCAT-family expressions (CONCAT, LPAD, RPAD).
//
//   - All-BINARY -> BINARY (the binary overload).
//   - Otherwise, if any arg has a known, non-array, non-binary type ->
//     STRING. Spark coerces scalars (dates, ints, etc.) to string when mixed
//     with a string-resolving arg. The binary exclusion preserves the
//     binary+unknown case as UNKNOWN: Spark can't disambiguate the string
//     vs. binary overload there.
//   - Else -> UNKNOWN. Covers all-unknown, binary+unknown, and anything
//     involving arrays (array handling is intentionally out of scope here).
func spark2AnnotateBySimilarArgs(a *TypeAnnotator, expression *exp.Expression, argKeys ...string) {
	var argExprs []*exp.Expression
	for _, key := range argKeys {
		argExprs = append(argExprs, ensureExprList(expression.Get(key))...)
	}

	allBinary := len(argExprs) > 0
	anyKnown := false
	for _, e := range argExprs {
		if !isType(e, exp.DTypeBINARY) {
			allBinary = false
		}
		if e.Type() != nil && !isType(e, exp.DTypeUNKNOWN, exp.DTypeARRAY, exp.DTypeBINARY) {
			anyKnown = true
		}
	}

	var result exp.DType
	if allBinary {
		result = exp.DTypeBINARY
	} else if anyKnown {
		result = exp.DTypeTEXT
	} else {
		result = exp.DTypeUNKNOWN
	}

	a.setType(expression, dtExpr(result))
}

// spark2ExpressionMetadata mirrors sqlglot/typing/spark2.py
// EXPRESSION_METADATA.
func spark2ExpressionMetadata() ExprMetadata {
	m := expressionMetadataModule("hive").copy()

	m.returns(exp.DTypeDOUBLE,
		exp.Atan2,
		exp.Randn,
	)
	m.returns(exp.DTypeVARCHAR,
		exp.Format,
		exp.Right,
	)
	m.annotate(annotateByArgsFn("this"),
		exp.ArrayFilter,
		exp.Substring,
	)
	m.returns(exp.DTypeDATE, exp.AddMonths)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) {
		array := isType(e.GetExpr("quantile"), exp.DTypeARRAY)
		a.annotateByArgs(e, []any{"this"}, false, array)
	}, exp.ApproxQuantile)
	m.returns(exp.DTypeTIMESTAMP, exp.AtTimeZone)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) {
		spark2AnnotateBySimilarArgs(a, e, "expressions")
	}, exp.Concat)
	m.returns(exp.DTypeDATE, exp.NextDay)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) {
		spark2AnnotateBySimilarArgs(a, e, "this", "fill_pattern")
	}, exp.Pad)

	return m
}
