// Port of Python sqlglot/typing/spark.py.
package optimizer

import "github.com/jonathan-fulton/sqlglot-go/exp"

// sparkExpressionMetadata mirrors sqlglot/typing/spark.py
// EXPRESSION_METADATA.
func sparkExpressionMetadata() ExprMetadata {
	m := expressionMetadataModule("spark2").copy()

	m.returns(exp.DTypeDOUBLE,
		exp.Sec,
	)
	m.returns(exp.DTypeINT,
		exp.ArraySize,
	)
	m.returns(exp.DTypeVARCHAR,
		exp.Collation,
		exp.CurrentTimezone,
		exp.Randstr,
	)
	m.annotate(annotateByArgsFn("this"),
		exp.ArrayCompact,
		exp.ArrayInsert,
		exp.BitwiseAndAgg,
		exp.BitwiseOrAgg,
		exp.BitwiseXorAgg,
		exp.Overlay,
	)
	m.returns(exp.DTypeBIGINT, exp.BitmapCount)
	m.returns(exp.DTypeTIMESTAMPNTZ, exp.Localtimestamp)
	m.returns(exp.DTypeBINARY, exp.ToBinary)
	m.returns(exp.DTypeDATE, exp.DateFromUnixDate)
	// 2-arg `date_add(startDate, numDays)` / `date_sub` are routed to
	// TsOrDsAdd by Hive/Spark parsers; both return DATE per the Spark and
	// Databricks contracts.
	m.returns(exp.DTypeDATE, exp.TsOrDsAdd)

	return m
}
