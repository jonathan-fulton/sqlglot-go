// Port of Python sqlglot/typing/bigquery.py.
package optimizer

import "github.com/jonathan-fulton/sqlglot-go/exp"

// bigqueryAnnotateMathFunctions mirrors _annotate_math_functions: many
// BigQuery math functions return FLOAT64 for integer inputs and the input
// type otherwise (NUMERIC, BIGNUMERIC, FLOAT64).
func bigqueryAnnotateMathFunctions(a *TypeAnnotator, expression *exp.Expression) {
	this := expression.This()

	if integerTypes[typeThis(this.Type())] {
		a.setType(expression, dtExpr(exp.DTypeDOUBLE))
	} else {
		a.setType(expression, this.Type())
	}
}

// bigqueryAnnotateSafeDivide mirrors _annotate_safe_divide.
func bigqueryAnnotateSafeDivide(a *TypeAnnotator, expression *exp.Expression) {
	if integerTypes[typeThis(expression.This().Type())] &&
		integerTypes[typeThis(expression.Expr().Type())] {
		a.setType(expression, dtExpr(exp.DTypeDOUBLE))
		return
	}

	bigqueryAnnotateByArgsWithCoerce(a, expression)
}

// bigqueryAnnotateByArgsWithCoerce mirrors _annotate_by_args_with_coerce.
func bigqueryAnnotateByArgsWithCoerce(a *TypeAnnotator, expression *exp.Expression) {
	a.setType(expression, a.maybeCoerce(expression.This().Type(), expression.Expr().Type()))
}

// bigqueryAnnotateByArgsApproxTop mirrors _annotate_by_args_approx_top.
func bigqueryAnnotateByArgsApproxTop(a *TypeAnnotator, expression *exp.Expression) {
	structType := exp.New(exp.DataType,
		"this", exp.DTypeSTRUCT,
		"expressions", exp.NewList(expression.This().Type(), exp.New(exp.DataType, "this", exp.DTypeBIGINT)),
		"nested", true,
	)
	a.setType(expression, exp.New(exp.DataType,
		"this", exp.DTypeARRAY,
		"expressions", exp.NewList(structType),
		"nested", true,
	))
}

// bigqueryAnnotateConcat mirrors _annotate_concat: args must be BYTES or
// types that can be cast to STRING, return type is either BYTES or STRING.
func bigqueryAnnotateConcat(a *TypeAnnotator, expression *exp.Expression) {
	annotated := a.annotateByArgs(expression, []any{"expressions"}, false, false)

	if !isType(annotated, exp.DTypeBINARY, exp.DTypeUNKNOWN) {
		a.setType(annotated, dtExpr(exp.DTypeVARCHAR))
	}
}

// bigqueryAnnotateArray mirrors _annotate_array.
func bigqueryAnnotateArray(a *TypeAnnotator, expression *exp.Expression) {
	arrayArgs := expression.Expressions()

	// BigQuery types ARRAY(SELECT ...) from the projection, ARRAY(SELECT ...
	// UNION ALL ...) from the coerced projections, and ARRAY(SELECT AS
	// STRUCT ...) as an array of structs.
	if len(arrayArgs) == 1 {
		unnested := arrayArgs[0].Unnest()
		var projectionType *exp.Expression

		if unnested.Is(exp.Select) {
			// Handle ARRAY(SELECT ...) - single SELECT query
			queryType, _ := unnested.MetaGet("query_type").(*exp.Expression)

			if queryType != nil && typeThis(queryType) == exp.DTypeSTRUCT {
				queryExprs := queryType.Expressions()

				var colDefs []*exp.Expression
				for _, e := range queryExprs {
					if e.Is(exp.ColumnDef) {
						kind := e.GetExpr("kind")
						if !(kind != nil && typeThis(kind) == exp.DTypeUNKNOWN) {
							colDefs = append(colDefs, e)
						}
					}
				}

				if len(colDefs) == len(queryExprs) {
					if unnested.GetString("kind") == "STRUCT" {
						// ARRAY(SELECT AS STRUCT ...) -> ARRAY<STRUCT<col1, col2, ...>>
						projectionType = queryType
					} else if len(colDefs) == 1 && colDefs[0].GetExpr("kind") != nil {
						// ARRAY(SELECT col FROM ...) -> ARRAY<col_type>
						projectionType = colDefs[0].GetExpr("kind")
					}
				}
			}
		} else if unnested.Is(exp.SetOperation) {
			// Handle ARRAY(SELECT ... UNION ALL SELECT ...) - set operations.
			// For the ARRAY constructor, there should only be one projection.
			colTypes := a.getSetopColumnTypes(unnested)
			leftSelects := exprSelects(setopLeft(unnested))
			if colTypes.len() > 0 && len(leftSelects) > 0 {
				firstColName := aliasOrName(leftSelects[0])
				projectionType = colTypes.get(firstColName)
			}
		}

		// If we successfully determine a projection type and it's not
		// UNKNOWN, wrap it in ARRAY
		if projectionType != nil && typeThis(projectionType) != exp.DTypeUNKNOWN {
			elementType := projectionType.Copy()
			arrayType := exp.New(exp.DataType,
				"this", exp.DTypeARRAY,
				"expressions", exp.NewList(elementType),
				"nested", true,
			)
			a.setType(expression, arrayType)
			return
		}
	}

	a.annotateByArgs(expression, []any{"expressions"}, false, true)
}

// bigqueryExpressionMetadata mirrors sqlglot/typing/bigquery.py
// EXPRESSION_METADATA.
func bigqueryExpressionMetadata() ExprMetadata {
	m := expressionMetadataModule("").copy()

	m.annotate(bigqueryAnnotateMathFunctions,
		exp.Avg,
		exp.Ceil,
		exp.Exp,
		exp.Floor,
		exp.Ln,
		exp.Log,
		exp.Round,
		exp.Sqrt,
	)
	m.annotate(annotateByArgsFn("this"),
		exp.ArgMax,
		exp.ArgMin,
		exp.DateAdd,
		exp.DateTrunc,
		exp.DatetimeTrunc,
		exp.GroupConcat,
		exp.IgnoreNulls,
		exp.JSONExtract,
		exp.Left,
		exp.Lower,
		exp.NetFunc,
		exp.Pad,
		exp.PercentileDisc,
		exp.RegexpExtract,
		exp.RegexpReplace,
		exp.Repeat,
		exp.Replace,
		exp.RespectNulls,
		exp.Reverse,
		exp.Right,
		exp.SafeFunc,
		exp.SafeNegate,
		exp.Sign,
		exp.Substring,
		exp.TimestampTrunc,
		exp.Translate,
		exp.Trim,
		exp.Upper,
	)
	m.returns(exp.DTypeBIGINT,
		exp.BitwiseAndAgg,
		exp.BitwiseCount,
		exp.BitwiseOrAgg,
		exp.BitwiseXorAgg,
		exp.ByteLength,
		exp.FarmFingerprint,
		exp.Grouping,
		exp.LaxInt64,
		exp.Length,
		exp.RangeBucket,
		exp.RegexpInstr,
		exp.UnixDate,
	)
	m.returns(exp.DTypeBINARY,
		exp.ByteString,
		exp.CodePointsToBytes,
		exp.MD5Digest,
		exp.SHA,
		exp.SHA2,
		exp.SHA1Digest,
		exp.SHA2Digest,
		exp.Unhex,
	)
	m.returns(exp.DTypeBOOLEAN,
		exp.JSONBool,
		exp.LaxBool,
	)
	m.returns(exp.DTypeDATETIME,
		exp.ParseDatetime,
		exp.TimestampFromParts,
	)
	m.returns(exp.DTypeDOUBLE,
		exp.Atan2,
		exp.Corr,
		exp.CosineDistance,
		exp.Coth,
		exp.CovarPop,
		exp.CovarSamp,
		exp.Csc,
		exp.Csch,
		exp.EuclideanDistance,
		exp.Float64,
		exp.LaxFloat64,
		exp.Sec,
		exp.Sech,
	)
	m.returns(exp.DTypeJSON,
		exp.JSONArray,
		exp.JSONArrayAppend,
		exp.JSONArrayInsert,
		exp.JSONObject,
		exp.JSONRemove,
		exp.JSONSet,
		exp.JSONStripNulls,
	)
	m.returns(exp.DTypeTIME,
		exp.ParseTime,
		exp.TimeFromParts,
		exp.TimeTrunc,
		exp.TsOrDsToTime,
	)
	m.returns(exp.DTypeVARCHAR,
		exp.CodePointsToString,
		exp.Format,
		exp.Host,
		exp.JSONExtractScalar,
		exp.JSONType,
		exp.LaxString,
		exp.LowerHex,
		exp.Normalize,
		exp.RegDomain,
		exp.SafeConvertBytesToString,
		exp.Soundex,
		exp.Uuid,
	)
	m.annotate(bigqueryAnnotateByArgsWithCoerce,
		exp.PercentileCont,
		exp.SafeAdd,
		exp.SafeDivide,
		exp.SafeMultiply,
		exp.SafeSubtract,
	)
	m.annotate(annotateByArgsArrayFn("this"),
		exp.ApproxQuantiles,
		exp.JSONExtractArray,
		exp.RegexpExtractAll,
		exp.Split,
	)
	m.returns(exp.DTypeTIMESTAMPTZ, timestampExpressions...)
	m.annotate(bigqueryAnnotateByArgsApproxTop, exp.ApproxTopK, exp.ApproxTopSum)
	m.annotate(bigqueryAnnotateArray, exp.Array)
	m.annotate(bigqueryAnnotateConcat, exp.Concat)
	m.returns(exp.DTypeDATE, exp.DateFromUnixDate)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) {
		a.setType(e, dtFromStr("ARRAY<TIMESTAMP>", "bigquery"))
	}, exp.GenerateTimestampArray)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) {
		if truthy(e.Get("to_json")) {
			a.setType(e, dtExpr(exp.DTypeJSON))
		} else {
			a.setType(e, dtExpr(exp.DTypeVARCHAR))
		}
	}, exp.JSONFormat)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) {
		a.setType(e, dtFromStr("ARRAY<VARCHAR>", "bigquery"))
	}, exp.JSONKeysAtDepth, exp.JSONValueArray)
	m.returns(exp.DTypeBIGDECIMAL, exp.ParseBignumeric)
	m.returns(exp.DTypeDECIMAL, exp.ParseNumeric)
	m.annotate(bigqueryAnnotateSafeDivide, exp.SafeDivide)
	m.annotate(func(a *TypeAnnotator, e *exp.Expression) {
		a.setType(e, dtFromStr("ARRAY<BIGINT>", "bigquery"))
	}, exp.ToCodePoints)

	return m
}
