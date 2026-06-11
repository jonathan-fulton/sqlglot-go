// Port of Python sqlglot/typing/snowflake.py.
package optimizer

import (
	"fmt"

	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// snowflakeDateParts mirrors typing.snowflake.DATE_PARTS.
var snowflakeDateParts = map[string]bool{
	"DAY": true, "WEEK": true, "MONTH": true, "QUARTER": true, "YEAR": true,
}

const (
	snowflakeMaxPrecision = 38
	snowflakeMaxScale     = 37
)

// snowflakeAnnotateReverse mirrors _annotate_reverse: Snowflake treats
// REVERSE(NULL) as a VARCHAR.
func snowflakeAnnotateReverse(a *TypeAnnotator, expression *exp.Expression) {
	a.annotateByArgs(expression, []any{"this"}, false, false)
	if isType(expression, exp.DTypeNULL) {
		a.setType(expression, dtExpr(exp.DTypeVARCHAR))
	}
}

// snowflakeAnnotateTimestampFromParts mirrors _annotate_timestamp_from_parts:
// TIMESTAMP_FROM_PARTS with time_zone -> TIMESTAMPTZ, without -> TIMESTAMP.
func snowflakeAnnotateTimestampFromParts(a *TypeAnnotator, expression *exp.Expression) {
	if truthy(expression.Get("zone")) {
		a.setType(expression, dtExpr(exp.DTypeTIMESTAMPTZ))
	} else {
		a.setType(expression, dtExpr(exp.DTypeTIMESTAMP))
	}
}

// snowflakeAnnotateDateOrTimeAdd mirrors _annotate_date_or_time_add.
func snowflakeAnnotateDateOrTimeAdd(a *TypeAnnotator, expression *exp.Expression) {
	if isType(expression.This(), exp.DTypeDATE) &&
		!snowflakeDateParts[upperString(expression.Text("unit"))] {
		a.setType(expression, dtExpr(exp.DTypeTIMESTAMPNTZ))
	} else {
		a.annotateByArgs(expression, []any{"this"}, false, false)
	}
}

// snowflakeAnnotateDecodeCase mirrors _annotate_decode_case: DECODE's type
// is inferred from its return values (ret1, ret2, ..., default) only.
func snowflakeAnnotateDecodeCase(a *TypeAnnotator, expression *exp.Expression) {
	expressions := expression.Expressions()

	// Return values are at indices 2, 4, 6, ... and the last element (if
	// even length) is the default.
	var returnTypes []*exp.Expression
	for i := 2; i < len(expressions); i += 2 {
		returnTypes = append(returnTypes, expressions[i].Type())
	}
	if len(expressions)%2 == 0 {
		returnTypes = append(returnTypes, expressions[len(expressions)-1].Type())
	}

	// Determine the common type from all return values
	var lastType *exp.Expression
	for _, retType := range returnTypes {
		if lastType == nil {
			lastType = retType
		}
		lastType = a.maybeCoerce(lastType, retType)
	}

	a.setType(expression, lastType)
}

// snowflakeAnnotateArgMaxMin mirrors _annotate_arg_max_min.
func snowflakeAnnotateArgMaxMin(a *TypeAnnotator, expression *exp.Expression) {
	if truthy(expression.Get("count")) {
		a.setType(expression, dtExpr(exp.DTypeARRAY))
	} else {
		a.setType(expression, expression.This().Type())
	}
}

// snowflakeAnnotateWithinGroup mirrors _annotate_within_group: for
// PercentileDisc/PercentileCont, re-annotate to the ordered expression's
// type.
func snowflakeAnnotateWithinGroup(a *TypeAnnotator, expression *exp.Expression) {
	orderExpr := expression.Expr()
	if expression.This().Is(exp.PercentileDisc, exp.PercentileCont) &&
		orderExpr.Is(exp.Order) &&
		len(orderExpr.Expressions()) == 1 &&
		orderExpr.Expressions()[0].Is(exp.Ordered) {
		a.setType(expression, orderExpr.Expressions()[0].This().Type())
	} else {
		a.setType(expression, expression.This().Type())
	}
}

// snowflakeAnnotateMedian mirrors _annotate_median: DOUBLE for FLOAT/DOUBLE
// input, otherwise NUMBER(min(p+3, 38), min(s+3, 37)).
func snowflakeAnnotateMedian(a *TypeAnnotator, expression *exp.Expression) {
	a.annotateByArgs(expression, []any{"this"}, false, false)

	inputType := expression.This().Type()

	if typeThis(inputType) == exp.DTypeDOUBLE {
		a.setType(expression, dtExpr(exp.DTypeDOUBLE))
	} else {
		exprs := typeExpressions(inputType)

		precision := literalInt(thisExpr(seqGet(exprs, 0)), snowflakeMaxPrecision)
		scale := literalInt(thisExpr(seqGet(exprs, 1)), 0)

		newPrecision := min(precision+3, snowflakeMaxPrecision)
		newScale := min(scale+3, snowflakeMaxScale)

		a.setType(expression, dtFromStr(fmt.Sprintf("NUMBER(%d, %d)", newPrecision, newScale), "snowflake"))
	}
}

// snowflakeAnnotateVariance mirrors _annotate_variance: DECFLOAT ->
// DECFLOAT(38), FLOAT/DOUBLE -> FLOAT, NUMBER(p, 0) -> NUMBER(38, 6),
// NUMBER(p, s) -> NUMBER(38, max(12, s)).
func snowflakeAnnotateVariance(a *TypeAnnotator, expression *exp.Expression) {
	a.annotateByArgs(expression, []any{"this"}, false, false)

	inputType := expression.This().Type()

	if typeThis(inputType) == exp.DTypeDECFLOAT {
		a.setType(expression, dtFromStr("DECFLOAT", "snowflake"))
	} else if typeThis(inputType) == exp.DTypeFLOAT || typeThis(inputType) == exp.DTypeDOUBLE {
		a.setType(expression, dtExpr(exp.DTypeDOUBLE))
	} else {
		scale := literalInt(thisExpr(seqGet(typeExpressions(inputType), 1)), 0)

		// If scale is 0 (INT, BIGINT, NUMBER(p,0)): return NUMBER(38, 6).
		// Otherwise, Snowflake appears to assign scale through MAX(12, s).
		newScale := 6
		if scale != 0 {
			newScale = max(12, scale)
		}

		a.setType(expression, dtFromStr(fmt.Sprintf("NUMBER(%d, %d)", snowflakeMaxPrecision, newScale), "snowflake"))
	}
}

// snowflakeAnnotateKurtosis mirrors _annotate_kurtosis: DECFLOAT ->
// DECFLOAT, DOUBLE/FLOAT -> DOUBLE, otherwise NUMBER(38, 12).
func snowflakeAnnotateKurtosis(a *TypeAnnotator, expression *exp.Expression) {
	a.annotateByArgs(expression, []any{"this"}, false, false)
	inputType := expression.This().Type()

	if typeThis(inputType) == exp.DTypeDECFLOAT {
		a.setType(expression, dtFromStr("DECFLOAT", "snowflake"))
	} else if typeThis(inputType) == exp.DTypeFLOAT || typeThis(inputType) == exp.DTypeDOUBLE {
		a.setType(expression, dtExpr(exp.DTypeDOUBLE))
	} else {
		a.setType(expression, dtFromStr(fmt.Sprintf("NUMBER(%d, 12)", snowflakeMaxPrecision), "snowflake"))
	}
}

// snowflakeAnnotateMathWithFloatDecfloat mirrors
// _annotate_math_with_float_decfloat: DECFLOAT is preserved, everything
// else returns DOUBLE.
func snowflakeAnnotateMathWithFloatDecfloat(a *TypeAnnotator, expression *exp.Expression) {
	a.annotateByArgs(expression, []any{"this"}, false, false)

	if isType(expression.This(), exp.DTypeDECFLOAT) {
		a.setType(expression, expression.This().Type())
	} else {
		a.setType(expression, dtExpr(exp.DTypeDOUBLE))
	}
}

// snowflakeAnnotateStrToTime mirrors _annotate_str_to_time.
func snowflakeAnnotateStrToTime(a *TypeAnnotator, expression *exp.Expression) {
	targetType := exp.DTypeTIMESTAMP
	if targetTypeArg := expression.GetExpr("target_type"); targetTypeArg.Is(exp.DataType) {
		targetType = typeThis(targetTypeArg)
	}
	a.setType(expression, dtExpr(targetType))
}

// snowflakeExpressionMetadata mirrors sqlglot/typing/snowflake.py
// EXPRESSION_METADATA.
func snowflakeExpressionMetadata() ExprMetadata {
	m := expressionMetadataModule("").copy()

	m.annotate(annotateByArgsFn("this"),
		exp.AddMonths,
		exp.Ceil,
		exp.DateTrunc,
		exp.Floor,
		exp.Left,
		exp.Mode,
		exp.Pad,
		exp.Right,
		exp.Round,
		exp.Stuff,
		exp.Substring,
		exp.TimeSlice,
		exp.TimestampTrunc,
	)
	m.returns(exp.DTypeARRAY,
		exp.ApproxTopK,
		exp.ApproxTopKEstimate,
		exp.Array,
		exp.ArrayAgg,
		exp.ArrayAppend,
		exp.ArrayCompact,
		exp.ArrayConcat,
		exp.ArrayConstructCompact,
		exp.ArrayPrepend,
		exp.ArrayRemove,
		exp.ArraysZip,
		exp.ArrayUniqueAgg,
		exp.ArrayUnionAgg,
		exp.MapKeys,
		exp.RegexpExtractAll,
		exp.Split,
		exp.StringToArray,
		exp.StrtokToArray,
	)
	m.returns(exp.DTypeBIGINT,
		exp.BitmapBitPosition,
		exp.BitmapBucketNumber,
		exp.BitmapCount,
		exp.Factorial,
		exp.GroupingId,
		exp.MD5NumberLower64,
		exp.MD5NumberUpper64,
		exp.Rand,
		exp.Seq8,
		exp.Zipf,
	)
	m.returns(exp.DTypeBINARY,
		exp.Base64DecodeBinary,
		exp.BitmapConstructAgg,
		exp.BitmapOrAgg,
		exp.Compress,
		exp.DecompressBinary,
		exp.Decrypt,
		exp.DecryptRaw,
		exp.Encrypt,
		exp.EncryptRaw,
		exp.HexString,
		exp.MD5Digest,
		exp.SHA1Digest,
		exp.SHA2Digest,
		exp.ToBinary,
		exp.TryBase64DecodeBinary,
		exp.TryHexDecodeBinary,
		exp.Unhex,
	)
	m.returns(exp.DTypeBOOLEAN,
		exp.Booland,
		exp.Boolnot,
		exp.Boolor,
		exp.BoolxorAgg,
		exp.EqualNull,
		exp.IsNullValue,
		exp.MapContainsKey,
		exp.Search,
		exp.SearchIp,
		exp.ToBoolean,
	)
	m.returns(exp.DTypeDATE,
		exp.NextDay,
		exp.PreviousDay,
	)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) {
		a.setType(e, dtFromStr("NUMBER", "snowflake"))
	},
		exp.BitwiseAndAgg,
		exp.BitwiseOrAgg,
		exp.BitwiseXorAgg,
		exp.RegexpCount,
		exp.RegexpInstr,
		exp.ToNumber,
	)
	m.returns(exp.DTypeDOUBLE,
		exp.ApproxPercentileEstimate,
		exp.ApproximateSimilarity,
		exp.CosineDistance,
		exp.CovarPop,
		exp.CovarSamp,
		exp.DotProduct,
		exp.EuclideanDistance,
		exp.ManhattanDistance,
		exp.MonthsBetween,
		exp.Normal,
	)
	m.annotate(snowflakeAnnotateKurtosis, exp.Kurtosis)
	m.returns(exp.DTypeDECFLOAT,
		exp.ToDecfloat,
		exp.TryToDecfloat,
	)
	m.annotate(snowflakeAnnotateMathWithFloatDecfloat,
		exp.Acos,
		exp.Asin,
		exp.Atan,
		exp.Atan2,
		exp.Cbrt,
		exp.Cos,
		exp.Cot,
		exp.Degrees,
		exp.Exp,
		exp.Ln,
		exp.Log,
		exp.Pow,
		exp.Radians,
		exp.RegrAvgx,
		exp.RegrAvgy,
		exp.RegrCount,
		exp.RegrIntercept,
		exp.RegrR2,
		exp.RegrSlope,
		exp.RegrSxx,
		exp.RegrSxy,
		exp.RegrSyy,
		exp.RegrValx,
		exp.RegrValy,
		exp.Sin,
		exp.Sqrt,
		exp.Tan,
		exp.Tanh,
	)
	m.returns(exp.DTypeINT,
		exp.ByteLength,
		exp.DenseRank,
		exp.Grouping,
		exp.JarowinklerSimilarity,
		exp.MapSize,
		exp.Minute,
		exp.Ntile,
		exp.Rank,
		exp.RowNumber,
		exp.RtrimmedLength,
		exp.Second,
		exp.Seq1,
		exp.Seq2,
		exp.Seq4,
		exp.WidthBucket,
	)
	m.returns(exp.DTypeOBJECT,
		exp.ApproxPercentileAccumulate,
		exp.ApproxPercentileCombine,
		exp.ApproxTopKAccumulate,
		exp.ApproxTopKCombine,
		exp.ObjectAgg,
		exp.ParseIp,
		exp.ParseUrl,
		exp.XMLGet,
	)
	m.returns(exp.DTypeMAP,
		exp.MapCat,
		exp.MapDelete,
		exp.MapInsert,
		exp.MapPick,
	)
	m.returns(exp.DTypeFILE,
		exp.ToFile,
	)
	m.returns(exp.DTypeTIME,
		exp.TimeFromParts,
		exp.TsOrDsToTime,
	)
	m.returns(exp.DTypeTIMESTAMPLTZ,
		exp.CurrentTimestamp,
		exp.Localtimestamp,
	)
	m.returns(exp.DTypeTINYINT,
		exp.DayOfMonth,
		exp.DayOfWeek,
		exp.DayOfYear,
		exp.Quarter,
	)
	m.returns(exp.DTypeVARCHAR,
		exp.AIAgg,
		exp.AIClassify,
		exp.AISummarizeAgg,
		exp.Base64DecodeString,
		exp.Base64Encode,
		exp.CheckJson,
		exp.CheckXml,
		exp.Collate,
		exp.Collation,
		exp.CurrentAccount,
		exp.CurrentAccountName,
		exp.CurrentAvailableRoles,
		exp.CurrentClient,
		exp.CurrentDatabase,
		exp.CurrentIpAddress,
		exp.CurrentSchemas,
		exp.CurrentSecondaryRoles,
		exp.CurrentSession,
		exp.CurrentStatement,
		exp.CurrentTransaction,
		exp.CurrentWarehouse,
		exp.CurrentOrganizationUser,
		exp.CurrentRegion,
		exp.CurrentRole,
		exp.CurrentRoleType,
		exp.CurrentOrganizationName,
		exp.DecompressString,
		exp.HexDecodeString,
		exp.Hex,
		exp.Randstr,
		exp.RegexpExtract,
		exp.RegexpReplace,
		exp.Repeat,
		exp.Replace,
		exp.Soundex,
		exp.SoundexP123,
		exp.SplitPart,
		exp.Strtok,
		exp.TryBase64DecodeString,
		exp.TryHexDecodeString,
		exp.Uuid,
	)
	m.returns(exp.DTypeVARIANT,
		exp.Minhash,
		exp.MinhashCombine,
	)
	m.annotate(snowflakeAnnotateVariance,
		exp.Variance,
		exp.VariancePop,
	)
	m.annotate(snowflakeAnnotateArgMaxMin, exp.ArgMax, exp.ArgMin)
	m.annotate(annotateByArgsFn("expressions"), exp.ConcatWs)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) {
		if truthy(e.Get("source_tz")) {
			a.setType(e, dtExpr(exp.DTypeTIMESTAMPNTZ))
		} else {
			a.setType(e, dtExpr(exp.DTypeTIMESTAMPTZ))
		}
	}, exp.ConvertTimezone)
	m.annotate(snowflakeAnnotateDateOrTimeAdd, exp.DateAdd)
	m.annotate(snowflakeAnnotateDecodeCase, exp.DecodeCase)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) {
		a.setType(e, dtFromStr("NUMBER(19, 0)", "snowflake"))
	}, exp.HashAgg)
	m.annotate(snowflakeAnnotateMedian, exp.Median)
	m.annotate(snowflakeAnnotateReverse, exp.Reverse)
	m.annotate(snowflakeAnnotateStrToTime, exp.StrToTime)
	m.annotate(snowflakeAnnotateDateOrTimeAdd, exp.TimeAdd)
	m.annotate(snowflakeAnnotateTimestampFromParts, exp.TimestampFromParts)
	m.annotate(snowflakeAnnotateWithinGroup, exp.WithinGroup)

	return m
}
