// Port of Python sqlglot/typing/postgres.py.
package optimizer

import "github.com/jonathan-fulton/sqlglot-go/exp"

// postgresExpressionMetadata mirrors sqlglot/typing/postgres.py
// EXPRESSION_METADATA.
func postgresExpressionMetadata() ExprMetadata {
	m := expressionMetadataModule("").copy()

	// https://www.postgresql.org/docs/current/functions-window.html
	// NTILE returns integer; other ranking functions return bigint (base
	// default).
	m.returns(exp.DTypeINT, exp.Ntile)

	return m
}
