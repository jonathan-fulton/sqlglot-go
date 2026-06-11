// Port of Python sqlglot/typing/redshift.py.
package optimizer

import "github.com/jonathan-fulton/sqlglot-go/exp"

// redshiftExpressionMetadata mirrors sqlglot/typing/redshift.py
// EXPRESSION_METADATA.
func redshiftExpressionMetadata() ExprMetadata {
	m := expressionMetadataModule("postgres").copy()

	// Redshift's TO_TIMESTAMP returns TIMESTAMPTZ, not TIMESTAMP.
	// https://docs.aws.amazon.com/redshift/latest/dg/r_TO_TIMESTAMP.html
	m.returns(exp.DTypeTIMESTAMPTZ, exp.StrToTime)
	// Redshift's RANK returns INTEGER; DENSE_RANK/NTILE/ROW_NUMBER return
	// BIGINT (base default).
	// https://docs.aws.amazon.com/redshift/latest/dg/r_WF_RANK.html
	m.returns(exp.DTypeINT, exp.Rank)
	// Postgres NTILE is INT, but Redshift's is BIGINT — restore the base
	// default. https://docs.aws.amazon.com/redshift/latest/dg/r_WF_NTILE.html
	m.returns(exp.DTypeBIGINT, exp.Ntile)

	return m
}
