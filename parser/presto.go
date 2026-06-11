// Port of sqlglot/parsers/presto.py (PrestoParser overrides). Only
// functions/lambdas are ported; all class-level data lives in the generated
// settings tables.

package parser

import (
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// _build_approx_percentile
func prestoBuildApproxPercentile(p *Parser, args []any) *exp.Expression {
	if len(args) == 4 {
		return exp.New(exp.ApproxQuantile,
			"this", seqGetA(args, 0),
			"weight", seqGetA(args, 1),
			"quantile", seqGetA(args, 2),
			"accuracy", seqGetA(args, 3),
		)
	}
	if len(args) == 3 {
		return exp.New(exp.ApproxQuantile,
			"this", seqGetA(args, 0), "quantile", seqGetA(args, 1), "accuracy", seqGetA(args, 2))
	}
	return exp.FromArgList(exp.ApproxQuantile, args)
}

// _build_from_unixtime
func prestoBuildFromUnixtime(p *Parser, args []any) *exp.Expression {
	if len(args) == 3 {
		return exp.New(exp.UnixToTime,
			"this", seqGetA(args, 0),
			"hours", seqGetA(args, 1),
			"minutes", seqGetA(args, 2),
		)
	}
	if len(args) == 2 {
		return exp.New(exp.UnixToTime, "this", seqGetA(args, 0), "zone", seqGetA(args, 1))
	}

	return exp.FromArgList(exp.UnixToTime, args)
}

// _build_to_char
func prestoBuildToChar(p *Parser, args []any) *exp.Expression {
	fmtArg := asExpr(seqGetA(args, 1))
	if fmtArg != nil && fmtArg.IsExactly(exp.Literal) {
		// We uppercase this to match Teradata's format mapping keys
		fmtArg.Set("this", strings.ToUpper(fmtArg.GetString("this")))
	}

	// We use "teradata" on purpose here, because the time formats are different in Presto.
	// See https://prestodb.io/docs/current/functions/teradata.html?highlight=to_char#to_char
	return buildFormattedTime(exp.TimeToStr, "teradata", nil)(p, args)
}

func init() {
	RegisterDialect("presto", &Overrides{
		// FUNCTIONS
		Functions: map[string]func(p *Parser, args []any) *exp.Expression{
			"ARBITRARY": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.AnyValue, args)
			},
			"APPROX_DISTINCT": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.ApproxDistinct, args)
			},
			"APPROX_PERCENTILE": prestoBuildApproxPercentile,
			"BITWISE_AND":       binaryFromFunction(exp.BitwiseAnd),
			"BITWISE_NOT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.BitwiseNot, "this", seqGetA(args, 0))
			},
			"BITWISE_OR":  binaryFromFunction(exp.BitwiseOr),
			"BITWISE_XOR": binaryFromFunction(exp.BitwiseXor),
			"CARDINALITY": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.ArraySize, args)
			},
			"CONTAINS": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.ArrayContains, args)
			},
			"DATE_ADD": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.DateAdd,
					"this", seqGetA(args, 2), "expression", seqGetA(args, 1), "unit", seqGetA(args, 0))
			},
			"DATE_DIFF": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.DateDiff,
					"this", seqGetA(args, 2), "expression", seqGetA(args, 1), "unit", seqGetA(args, 0))
			},
			"DATE_FORMAT": buildFormattedTime(exp.TimeToStr, "", nil),
			"DATE_PARSE":  buildFormattedTime(exp.StrToTime, "", nil),
			"DATE_TRUNC":  dateTruncToTime,
			"DAY_OF_WEEK": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.DayOfWeekIso, args)
			},
			"DOW": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.DayOfWeekIso, args)
			},
			"DOY": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.DayOfYear, args)
			},
			"ELEMENT_AT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Bracket,
					"this", seqGetA(args, 0),
					"expressions", []any{seqGetA(args, 1)},
					"offset", 1,
					"safe", true,
				)
			},
			"FROM_HEX": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.Unhex, args)
			},
			"FROM_UNIXTIME": prestoBuildFromUnixtime,
			"FROM_UTF8": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Decode,
					"this", seqGetA(args, 0), "replace", seqGetA(args, 1),
					"charset", literalString("utf-8"))
			},
			"JSON_FORMAT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.JSONFormat,
					"this", seqGetA(args, 0), "options", seqGetA(args, 1), "is_json", true)
			},
			"LEVENSHTEIN_DISTANCE": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.Levenshtein, args)
			},
			"NOW": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.CurrentTimestamp, args)
			},
			"REGEXP_EXTRACT":     buildRegexpExtract(exp.RegexpExtract),
			"REGEXP_EXTRACT_ALL": buildRegexpExtract(exp.RegexpExtractAll),
			"REGEXP_REPLACE": func(p *Parser, args []any) *exp.Expression {
				var replacement any = asExpr(seqGetA(args, 2))
				if asExpr(replacement) == nil {
					replacement = literalString("")
				}
				return exp.New(exp.RegexpReplace,
					"this", seqGetA(args, 0),
					"expression", seqGetA(args, 1),
					"replacement", replacement,
				)
			},
			"REPLACE": buildReplaceWithOptionalReplacement,
			"ROW": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.Struct, args)
			},
			"SEQUENCE": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.GenerateSeries, args)
			},
			"SET_AGG": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.ArrayUniqueAgg, args)
			},
			"SPLIT_TO_MAP": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.StrToMap, args)
			},
			"STRPOS": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.StrPosition,
					"this", seqGetA(args, 0), "substr", seqGetA(args, 1), "occurrence", seqGetA(args, 2))
			},
			"SLICE": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.ArraySlice, args)
			},
			"TO_CHAR": prestoBuildToChar,
			"TO_UNIXTIME": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.TimeToUnix, args)
			},
			"TO_UTF8": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Encode,
					"this", seqGetA(args, 0), "charset", literalString("utf-8"))
			},
			"MD5": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.MD5Digest, args)
			},
			"SHA256": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.SHA2, "this", seqGetA(args, 0), "length", literalNumber("256"))
			},
			"SHA512": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.SHA2, "this", seqGetA(args, 0), "length", literalNumber("512"))
			},
			"WEEK": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.WeekOfYear, args)
			},
		},
	})
}
