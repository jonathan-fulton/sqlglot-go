// Port of Python sqlglot/typing/presto.py.
package optimizer

import "github.com/jonathan-fulton/sqlglot-go/exp"

// prestoExpressionMetadata mirrors sqlglot/typing/presto.py
// EXPRESSION_METADATA.
func prestoExpressionMetadata() ExprMetadata {
	m := expressionMetadataModule("").copy()

	m.returns(exp.DTypeBIGINT,
		exp.BitwiseAnd,
		exp.BitwiseNot,
		exp.BitwiseOr,
		exp.BitwiseXor,
		exp.Length,
		exp.Levenshtein,
		exp.StrPosition,
		exp.WidthBucket,
	)
	m.annotate(annotateByArgsFn("this"),
		exp.Ceil,
		exp.Floor,
		exp.Round,
		exp.Sign,
	)
	m.annotate(annotateByArgsFn("this", "expression"), exp.Mod)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) {
		if e.This() != nil {
			a.annotateByArgs(e, []any{"this"}, false, false)
		} else {
			a.setType(e, dtExpr(exp.DTypeDOUBLE))
		}
	}, exp.Rand)
	m.returns(exp.DTypeVARBINARY, exp.MD5Digest)

	return m
}
