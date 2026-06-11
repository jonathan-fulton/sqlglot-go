// Port of Python sqlglot/typing/tsql.py.
package optimizer

import "github.com/jonathan-fulton/sqlglot-go/exp"

// tsqlExpressionMetadata mirrors sqlglot/typing/tsql.py EXPRESSION_METADATA.
func tsqlExpressionMetadata() ExprMetadata {
	m := expressionMetadataModule("").copy()

	m.returns(exp.DTypeFLOAT,
		exp.Acos,
		exp.Asin,
		exp.Atan,
		exp.Atan2,
		exp.Cos,
		exp.Cot,
		exp.Sin,
		exp.Tan,
	)
	m.returns(exp.DTypeVARCHAR,
		exp.Soundex,
		exp.Stuff,
	)
	m.annotate(annotateByArgsFn("this"),
		exp.Degrees,
		exp.Radians,
	)
	m.returns(exp.DTypeNVARCHAR, exp.CurrentTimezone)
	m.returns(exp.DTypeDATETIME, exp.CurrentTimestamp)

	return m
}
