// Port of Python sqlglot/typing/clickhouse.py.
package optimizer

import "github.com/jonathan-fulton/sqlglot-go/exp"

// clickhouseExpressionMetadata mirrors sqlglot/typing/clickhouse.py
// EXPRESSION_METADATA.
func clickhouseExpressionMetadata() ExprMetadata {
	m := expressionMetadataModule("").copy()

	m.returns(exp.DTypeUBIGINT,
		exp.CountIf,
	)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) {
		a.setType(e, dtFromStr("FixedString(16)", "clickhouse"))
	}, exp.MD5Digest)

	return m
}
