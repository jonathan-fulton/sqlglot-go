// Port of Python sqlglot/typing/mysql.py.
package optimizer

import "github.com/jonathan-fulton/sqlglot-go/exp"

// mysqlExpressionMetadata mirrors sqlglot/typing/mysql.py
// EXPRESSION_METADATA.
func mysqlExpressionMetadata() ExprMetadata {
	m := expressionMetadataModule("").copy()

	m.returns(exp.DTypeDOUBLE,
		exp.Atan2,
	)
	m.returns(exp.DTypeDATETIME,
		exp.CurrentTimestamp,
		exp.Localtime,
	)
	m.returns(exp.DTypeVARCHAR,
		exp.Elt,
	)
	m.returns(exp.DTypeINT,
		exp.Month,
		exp.Second,
		exp.Week,
	)

	return m
}
