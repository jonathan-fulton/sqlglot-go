// Port of Python sqlglot/typing/hive.py.
package optimizer

import "github.com/jonathan-fulton/sqlglot-go/exp"

// hiveExpressionMetadata mirrors sqlglot/typing/hive.py EXPRESSION_METADATA.
func hiveExpressionMetadata() ExprMetadata {
	m := expressionMetadataModule("").copy()

	m.returns(exp.DTypeBINARY,
		exp.Encode,
		exp.Unhex,
	)
	m.returns(exp.DTypeDOUBLE,
		exp.Corr,
		exp.MonthsBetween,
	)
	m.returns(exp.DTypeVARCHAR,
		exp.AddMonths,
		exp.CurrentDatabase,
		exp.CurrentUser,
		exp.CurrentSchema,
		exp.Hex,
		exp.NextDay,
		exp.RegexpExtract,
		exp.Repeat,
		exp.Replace,
		exp.Soundex,
	)
	m.returns(exp.DTypeBIGINT,
		exp.StrToUnix,
		exp.Factorial,
	)
	m.returns(exp.DTypeINT,
		exp.DenseRank,
		exp.Month,
		exp.Ntile,
		exp.Rank,
		exp.RowNumber,
		exp.Second,
	)
	m.returns(exp.DTypeDOUBLE, exp.PercentileDisc)
	m.annotate(annotateByArgsFn("this"),
		exp.ArrayDistinct,
		exp.ArrayExcept,
		exp.First,
		exp.Last,
		exp.Reverse,
	)
	m.annotate(annotateByArgsFn("quantile"), exp.ApproxQuantile)
	m.annotate(annotateByArgsFn("this"), exp.WithinGroup)
	m.annotate(annotateByArgsFn("expressions"), exp.ArrayIntersect)
	m.annotate(annotateByArgsPromoteFn("this", "expressions"), exp.Coalesce)
	m.annotate(annotateByArgsPromoteFn("true", "false"), exp.If)
	m.annotate(annotateByArgsFn("quantile"), exp.Quantile)
	m.returnsType(dtFromStr("ARRAY<STRING>", ""), exp.RegexpSplit)

	return m
}
