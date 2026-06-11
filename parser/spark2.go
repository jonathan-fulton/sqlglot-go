// Port of sqlglot/parsers/spark2.py (Spark2Parser overrides; extends hive).
// Only functions/lambdas are ported; all class-level data lives in the
// generated settings tables.

package parser

import (
	"strings"

	"github.com/jonathanfulton/sqlglot-go/generator"

	"github.com/jonathanfulton/sqlglot-go/exp"
)

// build_as_cast: exp.Cast(this=seq_get(args, 0), to=exp.DataType.from_str(to_type)).
// DataType.from_str parses with the base dialect (Python passes no dialect).
func spark2BuildAsCast(toType string) func(p *Parser, args []any) *exp.Expression {
	return func(p *Parser, args []any) *exp.Expression {
		return exp.New(exp.Cast, "this", seqGetA(args, 0), "to", spark2DataTypeFromStr(toType))
	}
}

// spark2DataTypeFromStr mirrors exp.DataType.from_str(to_type) with the base
// ("sqlglot") dialect.
func spark2DataTypeFromStr(dtype string) *exp.Expression {
	base, err := New("")
	if err != nil {
		raiseParseError(newParseError("unable to build base parser: %v", err))
	}
	return base.dataTypeFromStr(dtype, false)
}

// spark2CastToTimestamp mirrors exp.cast(this, exp.DType.TIMESTAMP,
// dialect=dialect): the re-cast is elided when the expression is already a
// cast to an equivalent type under the dialect's generator TYPE_MAPPING.
func spark2CastToTimestamp(p *Parser, this *exp.Expression) *exp.Expression {
	if this.Is(exp.Cast) {
		var typeMapping map[exp.DType]string
		if s := generator.SettingsFor(p.DialectName); s != nil {
			typeMapping = s.TypeMapping
		}
		existing, _ := this.GetExpr("to").Get("this").(exp.DType)
		exMapped, ok := typeMapping[existing]
		if !ok {
			exMapped = string(existing)
		}
		newMapped, ok := typeMapping[exp.DTypeTIMESTAMP]
		if !ok {
			newMapped = string(exp.DTypeTIMESTAMP)
		}
		if exMapped == newMapped {
			return this
		}
	}
	return castExpr(this, exp.New(exp.DataType, "this", exp.DTypeTIMESTAMP))
}

// parser.build_trim with reverse_args (the functions.go buildTrim port
// predates the reverse_args parameter).
func spark2BuildTrim(args []any, isLeft, reverseArgs bool) *exp.Expression {
	this := seqGetA(args, 0)
	expression := seqGetA(args, 1)

	if asExpr(expression) != nil && reverseArgs {
		this, expression = expression, this
	}

	position := "LEADING"
	if !isLeft {
		position = "TRAILING"
	}
	return exp.New(exp.Trim, "this", this, "expression", expression, "position", position)
}

// _parse_join_hint (base parser.py method; first needed by spark2)
func spark2ParseJoinHint(p *Parser, funcName string) *exp.Expression {
	args := p.parseCSV(func(pp *Parser) *exp.Expression {
		return pp.parseTable(false, false, nil, false, false, false, false)
	})
	return p.expr(exp.New(exp.JoinHint, "this", strings.ToUpper(funcName), "expressions", exp.ToList(args)))
}

func spark2JoinHintParser(name string) func(p *Parser) *exp.Expression {
	return func(p *Parser) *exp.Expression { return spark2ParseJoinHint(p, name) }
}

func init() {
	RegisterDialectExtending("spark2", "hive", &Overrides{
		// FUNCTIONS
		Functions: map[string]func(p *Parser, args []any) *exp.Expression{
			"BOOLEAN": spark2BuildAsCast("boolean"),
			"DATE":    spark2BuildAsCast("date"),
			"DATE_TRUNC": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.TimestampTrunc,
					"this", seqGetA(args, 1),
					"unit", exp.NewVar(asExpr(seqGetA(args, 0)).Name()),
				)
			},
			"DAYOFMONTH": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.DayOfMonth, "this", exp.New(exp.TsOrDsToDate, "this", seqGetA(args, 0)))
			},
			"DAYOFWEEK": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.DayOfWeek, "this", exp.New(exp.TsOrDsToDate, "this", seqGetA(args, 0)))
			},
			"DAYOFYEAR": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.DayOfYear, "this", exp.New(exp.TsOrDsToDate, "this", seqGetA(args, 0)))
			},
			"DOUBLE": spark2BuildAsCast("double"),
			"ELEMENT_AT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Bracket,
					"this", seqGetA(args, 0),
					"expressions", ensureList(seqGetA(args, 1)),
					"offset", 1,
					"safe", false,
				)
			},
			"FLOAT": spark2BuildAsCast("float"),
			"FROM_UTC_TIMESTAMP": func(p *Parser, args []any) *exp.Expression {
				this := asExpr(seqGetA(args, 0))
				if this == nil {
					this = exp.NewVar("")
				}
				return exp.New(exp.AtTimeZone,
					"this", spark2CastToTimestamp(p, this),
					"zone", seqGetA(args, 1),
				)
			},
			"LTRIM": func(p *Parser, args []any) *exp.Expression {
				return spark2BuildTrim(args, true, true)
			},
			"INT": spark2BuildAsCast("int"),
			"RTRIM": func(p *Parser, args []any) *exp.Expression {
				return spark2BuildTrim(args, false, true)
			},
			"SHIFTLEFT":  binaryFromFunction(exp.BitwiseLeftShift),
			"SHIFTRIGHT": binaryFromFunction(exp.BitwiseRightShift),
			"STRING":     spark2BuildAsCast("string"),
			"TIMESTAMP":  spark2BuildAsCast("timestamp"),
			"TO_TIMESTAMP": func(p *Parser, args []any) *exp.Expression {
				if len(args) == 1 {
					return spark2BuildAsCast("timestamp")(p, args)
				}
				return buildFormattedTime(exp.StrToTime, "", nil)(p, args)
			},
			"TO_UTC_TIMESTAMP": func(p *Parser, args []any) *exp.Expression {
				this := asExpr(seqGetA(args, 0))
				if this == nil {
					this = exp.NewVar("")
				}
				return exp.New(exp.FromTimeZone,
					"this", spark2CastToTimestamp(p, this),
					"zone", seqGetA(args, 1),
				)
			},
			"TRUNC": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.DateTrunc, "unit", seqGetA(args, 1), "this", seqGetA(args, 0))
			},
			"WEEKOFYEAR": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.WeekOfYear, "this", exp.New(exp.TsOrDsToDate, "this", seqGetA(args, 0)))
			},
		},

		// FUNCTION_PARSERS
		FunctionParsers: map[string]func(p *Parser) *exp.Expression{
			"APPROX_PERCENTILE": func(p *Parser) *exp.Expression {
				return hiveParseQuantileFunction(p, exp.ApproxQuantile)
			},
			"BROADCAST":            spark2JoinHintParser("BROADCAST"),
			"BROADCASTJOIN":        spark2JoinHintParser("BROADCASTJOIN"),
			"MAPJOIN":              spark2JoinHintParser("MAPJOIN"),
			"MERGE":                spark2JoinHintParser("MERGE"),
			"SHUFFLEMERGE":         spark2JoinHintParser("SHUFFLEMERGE"),
			"MERGEJOIN":            spark2JoinHintParser("MERGEJOIN"),
			"SHUFFLE_HASH":         spark2JoinHintParser("SHUFFLE_HASH"),
			"SHUFFLE_REPLICATE_NL": spark2JoinHintParser("SHUFFLE_REPLICATE_NL"),
		},

		// ALTER_PARSERS (CHANGE_COLUMN_ALTER_SYNTAX = True from Spark2 on)
		AlterParsers: map[string]func(p *Parser) any{
			"CHANGE": func(p *Parser) any {
				return anyOrNil(hiveParseAlterTableChange(p, true))
			},
		},

		// _parse_drop_column
		ParseDropColumn: func(p *Parser) *exp.Expression {
			if p.matchTextSeq("DROP", "COLUMNS") {
				return p.expr(exp.New(exp.Drop, "this", p.parseSchema(nil), "kind", "COLUMNS"))
			}
			return nil
		},

		// _pivot_column_names
		PivotColumnNames: func(p *Parser, aggregations []*exp.Expression) []string {
			if len(aggregations) == 1 {
				return nil
			}
			return duckdbPivotColumnNames(aggregations, "spark")
		},
	})
}
