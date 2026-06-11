// Port of Python sqlglot/typing/__init__.py: the base EXPRESSION_METADATA
// table mapping expression kinds to type-annotation specs, plus the
// per-dialect dispatch (each dialect's EXPRESSION_METADATA lives in
// typing_<dialect>.go, mirroring sqlglot/typing/<dialect>.py).
package optimizer

import (
	"sync"

	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// timestampExpressions mirrors typing.TIMESTAMP_EXPRESSIONS.
var timestampExpressions = []exp.Kind{
	exp.CurrentTimestamp,
	exp.StrToTime,
	exp.TimeStrToTime,
	exp.TimestampAdd,
	exp.TimestampSub,
	exp.UnixToTime,
}

// returns registers {"returns": dtype} specs for kinds.
func (m ExprMetadata) returns(dtype exp.DType, kinds ...exp.Kind) {
	for _, k := range kinds {
		m[k] = ExprSpec{Returns: dtype}
	}
}

// returnsType registers a shared DataType expression (Python's module-level
// exp.DataType.from_str values) for kinds.
func (m ExprMetadata) returnsType(dataType *exp.Expression, kinds ...exp.Kind) {
	for _, k := range kinds {
		m[k] = ExprSpec{ReturnsType: dataType}
	}
}

// annotate registers {"annotator": fn} specs for kinds.
func (m ExprMetadata) annotate(fn AnnotatorFunc, kinds ...exp.Kind) {
	for _, k := range kinds {
		m[k] = ExprSpec{Annotator: fn}
	}
}

// copy mirrors EXPRESSION_METADATA.copy() / {**EXPRESSION_METADATA, ...}.
func (m ExprMetadata) copy() ExprMetadata {
	out := make(ExprMetadata, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// subclassKinds mirrors helper.subclasses(exp.__name__, bases): all kinds
// that are (subclasses of) one of bases.
func subclassKinds(bases ...exp.Kind) []exp.Kind {
	var out []exp.Kind
	for k := exp.Kind(1); int(k) <= exp.NumKinds(); k++ {
		if k.Isa(bases[0]) {
			out = append(out, k)
			continue
		}
		for _, base := range bases[1:] {
			if k.Isa(base) {
				out = append(out, k)
				break
			}
		}
	}
	return out
}

// annotateByArgsFn builds an annotator for the common
// `self._annotate_by_args(e, *keys)` lambdas.
func annotateByArgsFn(keys ...string) AnnotatorFunc {
	args := make([]any, len(keys))
	for i, k := range keys {
		args[i] = k
	}
	return func(a *TypeAnnotator, e *exp.Expression) {
		a.annotateByArgs(e, args, false, false)
	}
}

// annotateByArgsPromoteFn mirrors `_annotate_by_args(e, *keys, promote=True)`.
func annotateByArgsPromoteFn(keys ...string) AnnotatorFunc {
	args := make([]any, len(keys))
	for i, k := range keys {
		args[i] = k
	}
	return func(a *TypeAnnotator, e *exp.Expression) {
		a.annotateByArgs(e, args, true, false)
	}
}

// annotateByArgsArrayFn mirrors `_annotate_by_args(e, *keys, array=True)`.
func annotateByArgsArrayFn(keys ...string) AnnotatorFunc {
	args := make([]any, len(keys))
	for i, k := range keys {
		args[i] = k
	}
	return func(a *TypeAnnotator, e *exp.Expression) {
		a.annotateByArgs(e, args, false, true)
	}
}

// baseExpressionMetadata builds typing.EXPRESSION_METADATA. Entries are
// applied in the same order as Python's dict literal, so later entries
// override earlier ones.
func baseExpressionMetadata() ExprMetadata {
	m := ExprMetadata{}

	m.annotate(func(a *TypeAnnotator, e *exp.Expression) { a.annotateBinary(e) },
		subclassKinds(exp.Binary)...)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) { a.annotateUnary(e) },
		subclassKinds(exp.Unary, exp.Alias, exp.IgnoreNulls, exp.RespectNulls)...)

	m.returns(exp.DTypeBIGINT,
		exp.ApproxDistinct,
		exp.ArraySize,
		exp.CountIf,
		exp.DenseRank,
		exp.Int64,
		exp.Ntile,
		exp.Rank,
		exp.RowNumber,
		exp.UnixSeconds,
		exp.UnixMicros,
		exp.UnixMillis,
	)
	m.returns(exp.DTypeBINARY,
		exp.FromBase32,
		exp.FromBase64,
	)
	m.returns(exp.DTypeBOOLEAN,
		exp.All,
		exp.Any,
		exp.ArrayContains,
		exp.Between,
		exp.Boolean,
		exp.Contains,
		exp.EndsWith,
		exp.Exists,
		exp.In,
		exp.IsInf,
		exp.IsNan,
		exp.LogicalAnd,
		exp.LogicalOr,
		exp.RegexpLike,
		exp.StartsWith,
	)
	m.returns(exp.DTypeDATE,
		exp.CurrentDate,
		exp.Date,
		exp.DateFromParts,
		exp.DateStrToDate,
		exp.DiToDate,
		exp.LastDay,
		exp.StrToDate,
		exp.TimeStrToDate,
		exp.TsOrDsToDate,
	)
	m.returns(exp.DTypeDATETIME,
		exp.CurrentDatetime,
		exp.Datetime,
		exp.DatetimeAdd,
		exp.DatetimeSub,
	)
	m.returns(exp.DTypeDOUBLE,
		exp.Asin,
		exp.Asinh,
		exp.Acos,
		exp.CovarPop,
		exp.CovarSamp,
		exp.Acosh,
		exp.ApproxQuantile,
		exp.Atan,
		exp.Atanh,
		exp.Avg,
		exp.Cbrt,
		exp.Cos,
		exp.Cosh,
		exp.Cot,
		exp.Degrees,
		exp.Exp,
		exp.Kurtosis,
		exp.Ln,
		exp.Log,
		exp.Pi,
		exp.Pow,
		exp.PercentileCont,
		exp.Quantile,
		exp.Radians,
		exp.Round,
		exp.SafeDivide,
		exp.Sin,
		exp.Sinh,
		exp.Sqrt,
		exp.Stddev,
		exp.StddevPop,
		exp.StddevSamp,
		exp.Rand,
		exp.Tan,
		exp.Tanh,
		exp.ToDouble,
		exp.CumeDist,
		exp.PercentRank,
		exp.Variance,
		exp.VariancePop,
		exp.Skewness,
	)
	m.returns(exp.DTypeINT,
		exp.Ascii,
		exp.BitLength,
		exp.Ceil,
		exp.DatetimeDiff,
		exp.DayOfMonth,
		exp.DayOfWeek,
		exp.DayOfYear,
		exp.Getbit,
		exp.Hour,
		exp.TimestampDiff,
		exp.TimeDiff,
		exp.Unicode,
		exp.DateToDi,
		exp.Levenshtein,
		exp.Length,
		exp.Sign,
		exp.StrPosition,
		exp.TsOrDiToDi,
		exp.Quarter,
		exp.UnixDate,
	)
	m.returns(exp.DTypeINTERVAL,
		exp.Interval,
		exp.JustifyDays,
		exp.JustifyHours,
		exp.JustifyInterval,
		exp.MakeInterval,
	)
	m.returns(exp.DTypeJSON,
		exp.ParseJSON,
	)
	m.returns(exp.DTypeTIME,
		exp.CurrentTime,
		exp.Localtime,
		exp.Time,
		exp.TimeAdd,
		exp.TimeSub,
	)
	m.returns(exp.DTypeTIMESTAMPLTZ,
		exp.TimestampLtzFromParts,
	)
	m.returns(exp.DTypeTIMESTAMPTZ,
		exp.CurrentTimestampLTZ,
		exp.TimestampTzFromParts,
	)
	m.returns(exp.DTypeTIMESTAMP, timestampExpressions...)
	m.returns(exp.DTypeTINYINT,
		exp.Day,
		exp.DayOfWeekIso,
		exp.Month,
		exp.Week,
		exp.WeekOfYear,
		exp.Year,
		exp.YearOfWeek,
		exp.YearOfWeekIso,
	)
	m.returns(exp.DTypeVARCHAR,
		exp.ArrayToString,
		exp.Concat,
		exp.ConcatWs,
		exp.Chr,
		exp.CurrentCatalog,
		exp.CurrentSchema,
		exp.CurrentVersion,
		exp.CurrentUser,
		exp.Dayname,
		exp.DateToDateStr,
		exp.DPipe,
		exp.GroupConcat,
		exp.Initcap,
		exp.Lower,
		exp.MD5,
		exp.Monthname,
		exp.SHA,
		exp.SHA2,
		exp.Substring,
		exp.String,
		exp.TimeToStr,
		exp.TimeToTimeStr,
		exp.Trim,
		exp.ToBase32,
		exp.ToBase64,
		exp.Translate,
		exp.TsOrDsToDateStr,
		exp.UnixToStr,
		exp.UnixToTimeStr,
		exp.Upper,
		exp.RawString,
		exp.SessionUser,
		exp.Space,
	)
	m.annotate(annotateByArgsFn("this"),
		exp.Abs,
		exp.AnyValue,
		exp.ArrayConcatAgg,
		exp.ArrayReverse,
		exp.ArraySlice,
		exp.Filter,
		exp.FirstValue,
		exp.HavingMax,
		exp.LastValue,
		exp.Limit,
		exp.NthValue,
		exp.Order,
		exp.SortArray,
		exp.Window,
	)
	m.annotate(annotateByArgsFn("this", "expressions"),
		exp.ArrayConcat,
		exp.Coalesce,
		exp.Greatest,
		exp.Least,
		exp.Max,
		exp.Min,
	)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) { a.annotateByArrayElement(e) },
		exp.ArrayFirst,
		exp.ArrayLast,
	)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) {
		udfType, err := a.Schema.GetUDFType(e, "", nil)
		if err != nil {
			panic(err)
		}
		a.setType(e, udfType)
	}, exp.Anonymous)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) { a.annotateTimeunit(e) },
		exp.DateAdd,
		exp.DateSub,
		exp.DateTrunc,
	)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) { a.setType(e, e.GetExpr("to")) },
		exp.Cast,
		exp.TryCast,
	)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) { a.annotateMap(e) },
		exp.Map,
		exp.VarMap,
	)
	m.annotate(annotateByArgsArrayFn("expressions"), exp.Array)
	m.annotate(annotateByArgsArrayFn("this"), exp.ArrayAgg)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) { a.annotateBracket(e) }, exp.Bracket)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) {
		args := []any{}
		for _, ifExpr := range exp.ExprList(e.GetList("ifs")) {
			args = append(args, ifExpr.GetExpr("true"))
		}
		args = append(args, "default")
		a.annotateByArgs(e, args, false, false)
	}, exp.Case)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) {
		if truthy(e.Get("big_int")) {
			a.setType(e, dtExpr(exp.DTypeBIGINT))
		} else {
			a.setType(e, dtExpr(exp.DTypeINT))
		}
	}, exp.Count, exp.DateDiff)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) {}, exp.DataType)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) { a.annotateDiv(e) }, exp.Div)
	m.annotate(annotateByArgsFn("expressions"), exp.Distinct)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) { a.annotateDot(e) }, exp.Dot)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) { a.annotateExplode(e) }, exp.Explode)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) { a.annotateExtract(e) }, exp.Extract)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) {
		if truthy(e.Get("is_integer")) {
			a.setType(e, dtExpr(exp.DTypeBIGINT))
		} else {
			a.setType(e, dtExpr(exp.DTypeBINARY))
		}
	}, exp.HexString)
	m.annotate(annotateByArgsArrayFn("start", "end", "step"), exp.GenerateSeries)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) {
		a.setType(e, dtFromStr("ARRAY<DATE>", ""))
	}, exp.GenerateDateArray)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) {
		a.setType(e, dtFromStr("ARRAY<TIMESTAMP>", ""))
	}, exp.GenerateTimestampArray)
	m.annotate(annotateByArgsFn("true", "false"), exp.If)
	m.annotate(annotateByArgsFn("this", "default"), exp.Lag, exp.Lead)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) { a.annotateLiteral(e) }, exp.Literal)
	m.returns(exp.DTypeNULL, exp.Null)
	m.annotate(annotateByArgsFn("this", "expression"), exp.Nullif)
	m.annotate(annotateByArgsFn("expression"), exp.PropertyEQ)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) { a.annotateStruct(e) }, exp.Struct)
	m.annotate(annotateByArgsPromoteFn("this", "expressions"), exp.Sum)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) {
		if truthy(e.Get("with_tz")) {
			a.setType(e, dtExpr(exp.DTypeTIMESTAMPTZ))
		} else {
			a.setType(e, dtExpr(exp.DTypeTIMESTAMP))
		}
	}, exp.Timestamp)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) { a.annotateToMap(e) }, exp.ToMap)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) { a.annotateUnnest(e) }, exp.Unnest)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) { a.annotateWithinGroup(e) }, exp.WithinGroup)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) { a.annotateSubquery(e) }, exp.Subquery)

	return m
}

// typingModuleByDialect maps a dialect name to the sqlglot.typing module its
// EXPRESSION_METADATA comes from (resolved from the Python class hierarchy).
var typingModuleByDialect = map[string]string{
	"bigquery":    "bigquery",
	"clickhouse":  "clickhouse",
	"databricks":  "spark",
	"doris":       "mysql",
	"duckdb":      "duckdb",
	"dune":        "presto",
	"fabric":      "tsql",
	"hive":        "hive",
	"materialize": "postgres",
	"mysql":       "mysql",
	"postgres":    "postgres",
	"presto":      "presto",
	"redshift":    "redshift",
	"risingwave":  "postgres",
	"singlestore": "mysql",
	"snowflake":   "snowflake",
	"spark":       "spark",
	"spark2":      "spark2",
	"starrocks":   "mysql",
	"trino":       "presto",
	"tsql":        "tsql",
}

var (
	expressionMetadataMu    sync.Mutex
	expressionMetadataCache = map[string]ExprMetadata{}
)

// expressionMetadataFor resolves a dialect's EXPRESSION_METADATA, building
// and caching the per-module tables on first use.
func expressionMetadataFor(dialectName string) ExprMetadata {
	expressionMetadataMu.Lock()
	defer expressionMetadataMu.Unlock()
	return expressionMetadataModule(typingModuleByDialect[dialectName])
}

// expressionMetadataModule returns (building if needed) the metadata table
// of one sqlglot.typing module; callers must hold expressionMetadataMu.
func expressionMetadataModule(module string) ExprMetadata {
	if cached, ok := expressionMetadataCache[module]; ok {
		return cached
	}

	var m ExprMetadata
	switch module {
	case "bigquery":
		m = bigqueryExpressionMetadata()
	case "clickhouse":
		m = clickhouseExpressionMetadata()
	case "duckdb":
		m = duckdbExpressionMetadata()
	case "hive":
		m = hiveExpressionMetadata()
	case "mysql":
		m = mysqlExpressionMetadata()
	case "postgres":
		m = postgresExpressionMetadata()
	case "presto":
		m = prestoExpressionMetadata()
	case "redshift":
		m = redshiftExpressionMetadata()
	case "snowflake":
		m = snowflakeExpressionMetadata()
	case "spark":
		m = sparkExpressionMetadata()
	case "spark2":
		m = spark2ExpressionMetadata()
	case "tsql":
		m = tsqlExpressionMetadata()
	default:
		m = baseExpressionMetadata()
	}

	expressionMetadataCache[module] = m
	return m
}
