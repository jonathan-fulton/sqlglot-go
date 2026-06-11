// Port of Python sqlglot/typing/duckdb.py.
package optimizer

import "github.com/jonathan-fulton/sqlglot-go/exp"

// duckdbExpressionMetadata mirrors sqlglot/typing/duckdb.py
// EXPRESSION_METADATA.
func duckdbExpressionMetadata() ExprMetadata {
	m := expressionMetadataModule("").copy()

	m.returns(exp.DTypeBIGINT,
		exp.BitLength,
		exp.DateDiff,
		exp.Day,
		exp.DayOfMonth,
		exp.DayOfWeek,
		exp.DayOfWeekIso,
		exp.DayOfYear,
		exp.Extract,
		exp.Hour,
		exp.Length,
		exp.Minute,
		exp.Month,
		exp.Quarter,
		exp.Second,
		exp.Week,
		exp.Year,
	)
	m.returns(exp.DTypeINT128,
		exp.CountIf,
		exp.Factorial,
	)
	m.returns(exp.DTypeDOUBLE,
		exp.Atan2,
		exp.JarowinklerSimilarity,
		exp.TimeToUnix,
	)
	m.returns(exp.DTypeVARCHAR,
		exp.Format,
		exp.Reverse,
	)
	m.annotate(annotateByArgsFn("expression"), exp.DateBin)
	m.annotate(annotateByArgsFn("this"), exp.PercentileDisc)
	m.returns(exp.DTypeTIMESTAMP, exp.Localtimestamp)
	m.returns(exp.DTypeINTERVAL, exp.ToDays)
	m.returns(exp.DTypeTIME, exp.TimeFromParts)

	return m
}
