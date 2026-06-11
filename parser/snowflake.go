// Partial port of Python sqlglot/parsers/snowflake.py: the FUNCTIONS /
// FUNCTION_PARSERS / TYPE_CONVERTERS entries needed by the conformance
// fixtures. Remaining overrides (SHOW parsers, staged-file syntax, ...) are
// still pending.
package parser

import (
	"strings"

	"github.com/jonathanfulton/sqlglot-go/dialect"
	"github.com/jonathanfulton/sqlglot-go/exp"
	"github.com/jonathanfulton/sqlglot-go/tokens"
)

// mapDatePart ports dialect.map_date_part for a dialect's flags.
func mapDatePart(part *exp.Expression, flags *dialect.Flags) *exp.Expression {
	if part == nil {
		return nil
	}
	if part.Is(exp.Column) && columnPartsCount(part) != 1 {
		return part
	}
	mapped := flags.DatePartMapping[strings.ToUpper(part.Name())]
	if mapped == "" {
		return part
	}
	if part.IsString() {
		return literalString(mapped)
	}
	return exp.NewVar(mapped)
}

// columnPartsCount mirrors len(exp.Column.parts).
func columnPartsCount(column *exp.Expression) int {
	count := 0
	for _, key := range []string{"catalog", "db", "table", "this"} {
		if column.GetExpr(key) != nil {
			count++
		}
	}
	return count
}

// exprIsInt mirrors Expr.is_int for literal-ish expressions.
func exprIsInt(e *exp.Expression) bool {
	return e != nil && e.IsNumber() && dlhIsInt(e.Name())
}

// wrapBinary mirrors exp._wrap(expression, exp.Binary).
func wrapBinary(e *exp.Expression) *exp.Expression {
	if e.Is(exp.Binary) {
		return exp.New(exp.Paren, "this", e)
	}
	return e
}

// snowflakeTimestampTypes mirrors snowflake.TIMESTAMP_TYPES (used in
// _build_datetime).
var snowflakeTimestampTypes = map[exp.DType]bool{
	exp.DTypeTIMESTAMP:    true,
	exp.DTypeTIMESTAMPLTZ: true,
	exp.DTypeTIMESTAMPNTZ: true,
	exp.DTypeTIMESTAMPTZ:  true,
}

// snowflakeBuildApproxTopK mirrors _build_approx_top_k: k defaults to 1 if
// omitted, per Snowflake documentation.
func snowflakeBuildApproxTopK(p *Parser, args []any) *exp.Expression {
	if len(args) == 1 {
		args = append(args, literalNumber("1"))
	}
	return exp.FromArgList(exp.ApproxTopK, args)
}

// snowflakeBuildToNumber mirrors _build_to_number.
func snowflakeBuildToNumber(args []any, safe bool) *exp.Expression {
	secondArg := asExpr(seqGetA(args, 1))

	var format, precision, scale any
	if secondArg != nil && secondArg.IsNumber() {
		precision = secondArg
		scale = seqGetA(args, 2)
		if asExpr(scale) == nil {
			scale = literalNumber("0")
		}
	} else {
		format = secondArg
		precision = seqGetA(args, 2)
		if asExpr(precision) == nil {
			precision = literalNumber("38")
		}
		scale = seqGetA(args, 3)
		if asExpr(scale) == nil {
			scale = literalNumber("0")
		}
	}

	return exp.New(exp.ToNumber,
		"this", seqGetA(args, 0),
		"format", format,
		"precision", precision,
		"scale", scale,
		"safe", safe,
	)
}

// snowflakeBuildDateFromParts mirrors _build_date_from_parts.
func snowflakeBuildDateFromParts(p *Parser, args []any) *exp.Expression {
	return exp.New(exp.DateFromParts,
		"year", seqGetA(args, 0),
		"month", seqGetA(args, 1),
		"day", seqGetA(args, 2),
		"allow_overflow", true,
	)
}

// snowflakeBuildDatetime mirrors _build_datetime.
func snowflakeBuildDatetime(name string, kind exp.DType, safe bool) func(p *Parser, args []any) *exp.Expression {
	return func(p *Parser, args []any) *exp.Expression {
		value := asExpr(seqGetA(args, 0))
		scaleOrFmt := asExpr(seqGetA(args, 1))

		intValue := value != nil && dlhIsInt(value.Name())
		intScaleOrFmt := exprIsInt(scaleOrFmt)

		if value.Is(exp.Literal, exp.Neg) || (value != nil && scaleOrFmt != nil) {
			// Converts calls like `TO_TIME('01:02:03')` into casts
			if len(args) == 1 && value.IsString() && !intValue {
				var cast *exp.Expression
				if safe {
					cast = exp.New(exp.TryCast,
						"this", value,
						"to", exp.New(exp.DataType, "this", kind),
						"requires_string", true,
					)
				} else {
					cast = exp.NewCast(value, exp.New(exp.DataType, "this", kind))
				}
				if safe && kind == exp.DTypeDATE {
					cast.Set("probe_date_format", true)
				}
				return cast
			}

			// Handles `TO_TIMESTAMP(str, fmt)` and `TO_TIMESTAMP(num, scale)`
			// as special cases so we can transpile them, since they're
			// relatively common
			if snowflakeTimestampTypes[kind] {
				if !safe && (intScaleOrFmt || (intValue && scaleOrFmt == nil)) {
					unixExpr := exp.New(exp.UnixToTime, "this", value, "scale", scaleOrFmt)
					unixExpr.Set("target_type", exp.New(exp.DataType, "this", kind))
					return unixExpr
				}
				if scaleOrFmt != nil && !intScaleOrFmt {
					// Format string provided (e.g., 'YYYY-MM-DD'), use StrToTime
					strToTime := buildFormattedTime(exp.StrToTime, "", nil)(p, args)
					strToTime.Set("safe", safe)
					strToTime.Set("target_type", exp.New(exp.DataType, "this", kind))
					return strToTime
				}
			}
		}

		// Handle DATE/TIME with format strings - allow intValue if a format
		// string is provided
		hasFormatString := scaleOrFmt != nil && !intScaleOrFmt
		if (kind == exp.DTypeDATE || kind == exp.DTypeTIME) && (!intValue || hasFormatString) {
			klass := exp.TsOrDsToDate
			if kind != exp.DTypeDATE {
				klass = exp.TsOrDsToTime
			}
			formattedExpr := buildFormattedTime(klass, "", nil)(p, args)
			formattedExpr.Set("safe", safe)
			return formattedExpr
		}

		return exp.New(exp.Anonymous, "this", name, "expressions", args)
	}
}

// snowflakeBuildBitwise mirrors _build_bitwise.
func snowflakeBuildBitwise(kind exp.Kind, name string) func(p *Parser, args []any) *exp.Expression {
	return func(p *Parser, args []any) *exp.Expression {
		if len(args) == 3 {
			// Special handling for bitwise operations with padside argument
			if kind == exp.BitwiseAnd || kind == exp.BitwiseOr || kind == exp.BitwiseXor {
				return exp.New(kind,
					"this", seqGetA(args, 0),
					"expression", seqGetA(args, 1),
					"padside", seqGetA(args, 2),
				)
			}
			return exp.New(exp.Anonymous, "this", name, "expressions", args)
		}

		result := binaryFromFunction(kind)(p, args)

		// Snowflake specifies INT128 for bitwise shifts
		if kind == exp.BitwiseLeftShift || kind == exp.BitwiseRightShift {
			result.Set("requires_int128", true)
		}

		return result
	}
}

// snowflakeBuildIfFromDiv0 mirrors _build_if_from_div0.
func snowflakeBuildIfFromDiv0(p *Parser, args []any) *exp.Expression {
	lhs := wrapBinary(asExpr(seqGetA(args, 0)))
	rhs := wrapBinary(asExpr(seqGetA(args, 1)))

	eq := exp.New(exp.EQ, "this", rhs, "expression", literalNumber("0"))
	notNull := exp.New(exp.Not, "this", exp.New(exp.Is, "this", lhs, "expression", exp.NewNull()))
	cond := exp.New(exp.And, "this", exp.New(exp.Paren, "this", eq), "expression", notNull)
	return exp.New(exp.If,
		"this", cond,
		"true", literalNumber("0"),
		"false", exp.New(exp.Div, "this", lhs, "expression", rhs),
	)
}

// snowflakeBuildIfFromDiv0Null mirrors _build_if_from_div0null: returns 0
// when the divisor is 0 OR NULL.
func snowflakeBuildIfFromDiv0Null(p *Parser, args []any) *exp.Expression {
	lhs := wrapBinary(asExpr(seqGetA(args, 0)))
	rhs := wrapBinary(asExpr(seqGetA(args, 1)))

	eq := exp.New(exp.EQ, "this", rhs, "expression", literalNumber("0"))
	isNull := exp.New(exp.Is, "this", rhs, "expression", exp.NewNull())
	cond := exp.New(exp.Or,
		"this", exp.New(exp.Paren, "this", eq),
		"expression", exp.New(exp.Paren, "this", isNull),
	)
	return exp.New(exp.If,
		"this", cond,
		"true", literalNumber("0"),
		"false", exp.New(exp.Div, "this", lhs, "expression", rhs),
	)
}

// snowflakeBuildIfFromZeroifnull mirrors _build_if_from_zeroifnull.
func snowflakeBuildIfFromZeroifnull(p *Parser, args []any) *exp.Expression {
	cond := exp.New(exp.Is, "this", seqGetA(args, 0), "expression", exp.NewNull())
	return exp.New(exp.If, "this", cond, "true", literalNumber("0"), "false", seqGetA(args, 0))
}

// snowflakeBuildIfFromNullifzero mirrors _build_if_from_nullifzero.
func snowflakeBuildIfFromNullifzero(p *Parser, args []any) *exp.Expression {
	cond := exp.New(exp.EQ, "this", seqGetA(args, 0), "expression", literalNumber("0"))
	return exp.New(exp.If, "this", cond, "true", exp.NewNull(), "false", seqGetA(args, 0))
}

// snowflakeBuildSearch mirrors _build_search.
func snowflakeBuildSearch(p *Parser, args []any) *exp.Expression {
	pairs := []any{"this", seqGetA(args, 0), "expression", seqGetA(args, 1)}
	for _, arg := range sliceFrom(args, 2) {
		if kwarg := asExpr(arg); kwarg.Is(exp.Kwarg) {
			pairs = append(pairs, strings.ToLower(kwarg.Name()), kwarg)
		}
	}
	return exp.New(exp.Search, pairs...)
}

// snowflakeBuildRegexpReplace mirrors _build_regexp_replace.
func snowflakeBuildRegexpReplace(p *Parser, args []any) *exp.Expression {
	regexpReplace := exp.FromArgList(exp.RegexpReplace, args)

	if regexpReplace.GetExpr("replacement") == nil {
		regexpReplace.Set("replacement", literalString(""))
	}

	return regexpReplace
}

// snowflakeBuildRegexpLike mirrors _build_regexp_like.
func snowflakeBuildRegexpLike(p *Parser, args []any) *exp.Expression {
	return exp.New(exp.RegexpLike,
		"this", seqGetA(args, 0),
		"expression", seqGetA(args, 1),
		"flag", seqGetA(args, 2),
		"full_match", true,
	)
}

// snowflakeDateTruncToTime mirrors _date_trunc_to_time.
func snowflakeDateTruncToTime(p *Parser, args []any) *exp.Expression {
	trunc := dateTruncToTime(p, args)
	unit := mapDatePart(trunc.GetExpr("unit"), p.flags)
	trunc.Set("unit", unit)
	isTimeInput := dlhExprType(trunc.This()) == exp.DTypeTIME || dlhExprType(trunc.This()) == exp.DTypeTIMETZ
	isDateUnit := unit != nil && dlhDateUnits[strings.ToLower(unit.Name())]
	if (trunc.Is(exp.TimestampTrunc) && isDateUnit || isTimeInput) ||
		(trunc.Is(exp.DateTrunc) && !isDateUnit) {
		trunc.Set("input_type_preserved", true)
	}
	return trunc
}

// dlhDateUnits mirrors helper.DATE_UNITS.
var dlhDateUnits = map[string]bool{
	"day": true, "week": true, "month": true, "quarter": true, "year": true,
	"year_month": true,
}

// snowflakeBuildRegexpExtract mirrors snowflake's _build_regexp_extract.
func snowflakeBuildRegexpExtract(kind exp.Kind) func(p *Parser, args []any) *exp.Expression {
	return func(p *Parser, args []any) *exp.Expression {
		var group any = asExpr(seqGetA(args, 5))
		if asExpr(group) == nil {
			group = literalNumber("0")
		}
		pairs := []any{
			"this", seqGetA(args, 0),
			"expression", seqGetA(args, 1),
			"position", seqGetA(args, 2),
			"occurrence", seqGetA(args, 3),
			"parameters", seqGetA(args, 4),
			"group", group,
		}
		if kind == exp.RegexpExtract {
			pairs = append(pairs, "null_if_pos_overflow", p.flags.RegexpExtractPositionOverflowReturnsNull)
		}
		return exp.New(kind, pairs...)
	}
}

// snowflakeBuildTimestampFromParts mirrors _build_timestamp_from_parts: it
// supports both TIMESTAMP_FROM_PARTS(y, m, d, h, mi, s [, ns] [, tz]) and
// the Snowflake-specific TIMESTAMP_FROM_PARTS(date_expr, time_expr).
func snowflakeBuildTimestampFromParts(p *Parser, args []any) *exp.Expression {
	if len(args) == 2 {
		return exp.New(exp.TimestampFromParts, "this", seqGetA(args, 0), "expression", seqGetA(args, 1))
	}

	return exp.FromArgList(exp.TimestampFromParts, args)
}

// snowflakeBuildRound mirrors _build_round, unwrapping Snowflake's named
// parameters: EXPR => this, SCALE => decimals, ROUNDING_MODE => truncate.
func snowflakeBuildRound(p *Parser, args []any) *exp.Expression {
	kwargMap := map[string]string{"EXPR": "this", "SCALE": "decimals", "ROUNDING_MODE": "truncate"}
	positionalKeys := []string{"this", "decimals", "truncate"}
	positionalIdx := 0

	pairs := []any{}
	for _, arg := range args {
		argExpr := asExpr(arg)
		if argExpr.Is(exp.Kwarg) {
			if roundKey, ok := kwargMap[strings.ToUpper(argExpr.Name())]; ok {
				pairs = append(pairs, roundKey, argExpr.Expr())
			}
		} else if positionalIdx < len(positionalKeys) {
			pairs = append(pairs, positionalKeys[positionalIdx], arg)
			positionalIdx++
		}
	}

	expression := exp.New(exp.Round, pairs...)
	expression.Set("casts_non_integer_decimals", true)
	return expression
}

// snowflakeParseDatePart ports SnowflakeParser._parse_date_part, handling
// both DATE_PART(part, expr) and DATE_PART(part FROM expr).
func snowflakeParseDatePart(p *Parser) *exp.Expression {
	this := p.parseVar(false, nil, false)
	if this == nil {
		this = p.parseType(true, false)
	}

	if this == nil {
		return nil
	}

	var expression *exp.Expression
	if p.matchSet(map[tokens.TokenType]bool{tokens.FROM: true, tokens.COMMA: true}) {
		expression = p.parseBitwise()
	}
	return p.expr(exp.New(exp.Extract, "this", mapDatePart(this, p.flags), "expression", expression))
}

func snowflakeDateDelta(kind exp.Kind, datePartBoundary bool) func(p *Parser, args []any) *exp.Expression {
	return func(p *Parser, args []any) *exp.Expression {
		e := exp.New(kind,
			"this", seqGetA(args, 2),
			"expression", seqGetA(args, 1),
			"unit", mapDatePart(asExpr(seqGetA(args, 0)), p.flags),
		)
		if datePartBoundary {
			e.Set("date_part_boundary", true)
		}
		return e
	}
}

func init() {
	precision38, scale0 := 38, 0
	toNumber := func(p *Parser, args []any) *exp.Expression { return snowflakeBuildToNumber(args, false) }
	tryToNumber := func(p *Parser, args []any) *exp.Expression { return snowflakeBuildToNumber(args, true) }

	RegisterDialect("snowflake", &Overrides{
		Functions: map[string]func(p *Parser, args []any) *exp.Expression{
			"ADD_MONTHS": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.AddMonths,
					"this", seqGetA(args, 0),
					"expression", seqGetA(args, 1),
					"preserve_end_of_month", true,
				)
			},
			"CURRENT_TIME": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Localtime, "this", seqGetA(args, 0))
			},
			"APPROX_TOP_K":    snowflakeBuildApproxTopK,
			"ARRAY_CONSTRUCT": func(p *Parser, args []any) *exp.Expression { return exp.New(exp.Array, "expressions", args) },
			"BITAND":          snowflakeBuildBitwise(exp.BitwiseAnd, "BITAND"),
			"BIT_AND":         snowflakeBuildBitwise(exp.BitwiseAnd, "BITAND"),
			"BITNOT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.BitwiseNot, "this", seqGetA(args, 0))
			},
			"BIT_NOT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.BitwiseNot, "this", seqGetA(args, 0))
			},
			"BITXOR":         snowflakeBuildBitwise(exp.BitwiseXor, "BITXOR"),
			"BIT_XOR":        snowflakeBuildBitwise(exp.BitwiseXor, "BITXOR"),
			"BITOR":          snowflakeBuildBitwise(exp.BitwiseOr, "BITOR"),
			"BIT_OR":         snowflakeBuildBitwise(exp.BitwiseOr, "BITOR"),
			"BITSHIFTLEFT":   snowflakeBuildBitwise(exp.BitwiseLeftShift, "BITSHIFTLEFT"),
			"BIT_SHIFTLEFT":  snowflakeBuildBitwise(exp.BitwiseLeftShift, "BIT_SHIFTLEFT"),
			"BITSHIFTRIGHT":  snowflakeBuildBitwise(exp.BitwiseRightShift, "BITSHIFTRIGHT"),
			"BIT_SHIFTRIGHT": snowflakeBuildBitwise(exp.BitwiseRightShift, "BIT_SHIFTRIGHT"),
			"BOOLAND": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Booland, "this", seqGetA(args, 0), "expression", seqGetA(args, 1), "round_input", true)
			},
			"BOOLOR": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Boolor, "this", seqGetA(args, 0), "expression", seqGetA(args, 1), "round_input", true)
			},
			"BOOLNOT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Boolnot, "this", seqGetA(args, 0), "round_input", true)
			},
			"BOOLXOR": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Xor, "this", seqGetA(args, 0), "expression", seqGetA(args, 1), "round_input", true)
			},
			"DATE":            snowflakeBuildDatetime("DATE", exp.DTypeDATE, false),
			"DATEFROMPARTS":   snowflakeBuildDateFromParts,
			"DATE_FROM_PARTS": snowflakeBuildDateFromParts,
			"DATE_TRUNC":      snowflakeDateTruncToTime,
			"DATEADD":         snowflakeDateDelta(exp.DateAdd, false),
			"DATEDIFF":        snowflakeDateDelta(exp.DateDiff, true),
			"DAYNAME": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Dayname, "this", seqGetA(args, 0), "abbreviated", true)
			},
			"DIV0":     snowflakeBuildIfFromDiv0,
			"DIV0NULL": snowflakeBuildIfFromDiv0Null,
			"EDITDISTANCE": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Levenshtein,
					"this", seqGetA(args, 0),
					"expression", seqGetA(args, 1),
					"max_dist", seqGetA(args, 2),
				)
			},
			"GREATEST_IGNORE_NULLS": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Greatest, "this", seqGetA(args, 0), "expressions", sliceFrom(args, 1), "ignore_nulls", true)
			},
			"LEAST_IGNORE_NULLS": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Least, "this", seqGetA(args, 0), "expressions", sliceFrom(args, 1), "ignore_nulls", true)
			},
			"LEFT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Left, "this", seqGetA(args, 0), "expression", seqGetA(args, 1), "negative_length_returns_empty", true)
			},
			"RIGHT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Right, "this", seqGetA(args, 0), "expression", seqGetA(args, 1), "negative_length_returns_empty", true)
			},
			"JAROWINKLER_SIMILARITY": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.JarowinklerSimilarity,
					"this", seqGetA(args, 0),
					"expression", seqGetA(args, 1),
					"case_insensitive", true,
					"integer_scale", true,
				)
			},
			"MONTHNAME": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Monthname, "this", seqGetA(args, 0), "abbreviated", true)
			},
			"LAST_DAY": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.LastDay, "this", seqGetA(args, 0), "unit", mapDatePart(asExpr(seqGetA(args, 1)), p.flags))
			},
			"LEN": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Length, "this", seqGetA(args, 0), "binary", true)
			},
			"LENGTH": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Length, "this", seqGetA(args, 0), "binary", true)
			},
			"NULLIFZERO": snowflakeBuildIfFromNullifzero,
			"PARSE_URL": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.ParseUrl, "this", seqGetA(args, 0), "permissive", seqGetA(args, 1))
			},
			"REGEXP_EXTRACT_ALL": snowflakeBuildRegexpExtract(exp.RegexpExtractAll),
			"REGEXP_LIKE":        snowflakeBuildRegexpLike,
			"REGEXP_REPLACE":     snowflakeBuildRegexpReplace,
			"REGEXP_SUBSTR":      snowflakeBuildRegexpExtract(exp.RegexpExtract),
			"REGEXP_SUBSTR_ALL":  snowflakeBuildRegexpExtract(exp.RegexpExtractAll),
			"RANDOM": func(p *Parser, args []any) *exp.Expression {
				// -2^63 and 2^63-1 as floats to avoid overflow
				return exp.New(exp.Rand,
					"this", seqGetA(args, 0),
					"lower", literalNumber("-9.223372036854776e+18"),
					"upper", literalNumber("9.223372036854776e+18"),
				)
			},
			"REPLACE": buildReplaceWithOptionalReplacement,
			"RLIKE":   snowflakeBuildRegexpLike,
			"ROUND":   snowflakeBuildRound,
			"SPLIT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Split,
					"this", seqGetA(args, 0),
					"expression", seqGetA(args, 1),
					"null_returns_null", true,
					"empty_delimiter_returns_whole", true,
				)
			},
			"SQUARE": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Pow, "this", seqGetA(args, 0), "expression", literalNumber("2"))
			},
			"TIMEADD": snowflakeDateDelta(exp.TimeAdd, false),
			"TIMEDIFF": func(p *Parser, args []any) *exp.Expression {
				return snowflakeDateDelta(exp.DateDiff, true)(p, args)
			},
			"TIME_FROM_PARTS": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.TimeFromParts,
					"hour", seqGetA(args, 0),
					"min", seqGetA(args, 1),
					"sec", seqGetA(args, 2),
					"nano", seqGetA(args, 3),
					"overflow", true,
				)
			},
			"TIMESTAMPADD":             snowflakeDateDelta(exp.DateAdd, false),
			"TIMESTAMPDIFF":            snowflakeDateDelta(exp.DateDiff, true),
			"TIMESTAMPFROMPARTS":       snowflakeBuildTimestampFromParts,
			"TIMESTAMP_FROM_PARTS":     snowflakeBuildTimestampFromParts,
			"TIMESTAMPNTZFROMPARTS":    snowflakeBuildTimestampFromParts,
			"TIMESTAMP_NTZ_FROM_PARTS": snowflakeBuildTimestampFromParts,
			"TRY_DECRYPT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Decrypt,
					"this", seqGetA(args, 0),
					"passphrase", seqGetA(args, 1),
					"aad", seqGetA(args, 2),
					"encryption_method", seqGetA(args, 3),
					"safe", true,
				)
			},
			"TRY_DECRYPT_RAW": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.DecryptRaw,
					"this", seqGetA(args, 0),
					"key", seqGetA(args, 1),
					"iv", seqGetA(args, 2),
					"aad", seqGetA(args, 3),
					"encryption_method", seqGetA(args, 4),
					"aead", seqGetA(args, 5),
					"safe", true,
				)
			},
			"TRY_TO_BINARY": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.ToBinary, "this", seqGetA(args, 0), "format", seqGetA(args, 1), "safe", true)
			},
			"TRY_TO_BOOLEAN": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.ToBoolean, "this", seqGetA(args, 0), "safe", true)
			},
			"TRY_TO_DATE":    snowflakeBuildDatetime("TRY_TO_DATE", exp.DTypeDATE, true),
			"TRY_TO_DECIMAL": tryToNumber,
			"TRY_TO_NUMBER":  tryToNumber,
			"TRY_TO_NUMERIC": tryToNumber,
			"TRY_TO_DOUBLE": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.ToDouble, "this", seqGetA(args, 0), "format", seqGetA(args, 1), "safe", true)
			},
			"TRY_TO_FILE": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.ToFile, "this", seqGetA(args, 0), "path", seqGetA(args, 1), "safe", true)
			},
			"TRY_TO_TIME":          snowflakeBuildDatetime("TRY_TO_TIME", exp.DTypeTIME, true),
			"TRY_TO_TIMESTAMP":     snowflakeBuildDatetime("TRY_TO_TIMESTAMP", exp.DTypeTIMESTAMP, true),
			"TRY_TO_TIMESTAMP_LTZ": snowflakeBuildDatetime("TRY_TO_TIMESTAMP_LTZ", exp.DTypeTIMESTAMPLTZ, true),
			"TRY_TO_TIMESTAMP_NTZ": snowflakeBuildDatetime("TRY_TO_TIMESTAMP_NTZ", exp.DTypeTIMESTAMPNTZ, true),
			"TRY_TO_TIMESTAMP_TZ":  snowflakeBuildDatetime("TRY_TO_TIMESTAMP_TZ", exp.DTypeTIMESTAMPTZ, true),
			"TO_DATE":              snowflakeBuildDatetime("TO_DATE", exp.DTypeDATE, false),
			"TO_DECIMAL":           toNumber,
			"TO_NUMBER":            toNumber,
			"TO_NUMERIC":           toNumber,
			"TO_TIME":              snowflakeBuildDatetime("TO_TIME", exp.DTypeTIME, false),
			"TO_TIMESTAMP":         snowflakeBuildDatetime("TO_TIMESTAMP", exp.DTypeTIMESTAMP, false),
			"TO_TIMESTAMP_LTZ":     snowflakeBuildDatetime("TO_TIMESTAMP_LTZ", exp.DTypeTIMESTAMPLTZ, false),
			"TO_TIMESTAMP_NTZ":     snowflakeBuildDatetime("TO_TIMESTAMP_NTZ", exp.DTypeTIMESTAMPNTZ, false),
			"TO_TIMESTAMP_TZ":      snowflakeBuildDatetime("TO_TIMESTAMP_TZ", exp.DTypeTIMESTAMPTZ, false),
			"ZEROIFNULL":           snowflakeBuildIfFromZeroifnull,
			"ILIKE":                buildLikeDlh(exp.ILike, false),
			"SEARCH":               snowflakeBuildSearch,
			"SPLIT_PART": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.SplitPart,
					"this", seqGetA(args, 0),
					"delimiter", seqGetA(args, 1),
					"part_index", seqGetA(args, 2),
					"part_index_zero_as_one", true,
					"empty_delimiter_returns_whole", true,
				)
			},
			"STRTOK": func(p *Parser, args []any) *exp.Expression {
				var delimiter any = asExpr(seqGetA(args, 1))
				if asExpr(delimiter) == nil {
					delimiter = literalString(" ")
				}
				var partIndex any = asExpr(seqGetA(args, 2))
				if asExpr(partIndex) == nil {
					partIndex = literalNumber("1")
				}
				return exp.New(exp.Strtok,
					"this", seqGetA(args, 0),
					"delimiter", delimiter,
					"part_index", partIndex,
				)
			},
			"STRTOK_TO_ARRAY": func(p *Parser, args []any) *exp.Expression {
				var expression any = asExpr(seqGetA(args, 1))
				if asExpr(expression) == nil {
					expression = literalString(" ")
				}
				return exp.New(exp.StrtokToArray, "this", seqGetA(args, 0), "expression", expression)
			},
			"UNICODE": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Unicode, "this", seqGetA(args, 0), "empty_is_zero", true)
			},
		},
		FunctionParsers: map[string]func(p *Parser) *exp.Expression{
			"DATE_PART": snowflakeParseDatePart,
			"SUBSTR":    func(p *Parser) *exp.Expression { return p.parseSubstring() },
		},
		TypeConverters: map[exp.DType]func(p *Parser, dataType *exp.Expression) *exp.Expression{
			// https://docs.snowflake.com/en/sql-reference/data-types-numeric#number
			exp.DTypeDECIMAL: func(p *Parser, dataType *exp.Expression) *exp.Expression {
				return buildDefaultDecimalType(&precision38, &scale0)(dataType)
			},
		},
	})
}
