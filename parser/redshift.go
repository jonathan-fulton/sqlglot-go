// Port of sqlglot/parsers/redshift.py (RedshiftParser overrides). Only
// functions/lambdas are ported; all class-level data lives in the generated
// settings tables.

package parser

import (
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/dialect"
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// _build_date_delta
func redshiftBuildDateDelta(kind exp.Kind) func(p *Parser, args []any) *exp.Expression {
	return func(p *Parser, args []any) *exp.Expression {
		expr := exp.New(kind,
			"this", seqGetA(args, 2),
			"expression", seqGetA(args, 1),
			"unit", dlhMapDatePart(asExpr(seqGetA(args, 0)), dialect.FlagsFor("")),
		)
		if kind == exp.TsOrDsAdd {
			expr.Set("return_type", exp.New(exp.DataType, "this", exp.DTypeTIMESTAMP))
		}

		return expr
	}
}

// _parse_object_transform
func redshiftParseObjectTransform(p *Parser) *exp.Expression {
	this := p.parseColumn()
	var keep, set []*exp.Expression
	if p.match(tokens.KEEP) {
		keep = p.parseCSV((*Parser).parsePrimary)
	}
	if p.match(tokens.SET) {
		set = p.parseCSV((*Parser).parseExpression)
	}
	return p.expr(exp.New(exp.ObjectTransform,
		"this", this,
		"keep", exp.ToList(keep),
		"set_", exp.ToList(set),
	))
}

// _parse_approximate_count
func redshiftParseApproximateCount(p *Parser) *exp.Expression {
	index := p.index - 1
	fn := p.parseFunction(false, true, false)

	if fn.Is(exp.Count) && fn.This().Is(exp.Distinct) {
		return p.expr(exp.New(exp.ApproxDistinct, "this", anyOrNil(seqGet(fn.This().Expressions(), 0))))
	}
	if fn.Is(exp.WithinGroup) && fn.This().Is(exp.PercentileDisc) {
		ordered := seqGet(fn.Expr().Expressions(), 0)
		var this any
		if ordered != nil {
			this = anyOrNil(ordered.This())
		}
		return p.expr(exp.New(exp.ApproxQuantile,
			"this", this,
			"quantile", fn.This().This(),
		))
	}
	p.retreat(index)
	return nil
}

func init() {
	RegisterDialectExtending("redshift", "postgres", &Overrides{
		// FUNCTIONS (GET_BIT is removed from the Postgres table via the
		// generated key set; the inherited impl entry is unreachable)
		Functions: map[string]func(p *Parser, args []any) *exp.Expression{
			"ADD_MONTHS": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.TsOrDsAdd,
					"this", seqGetA(args, 0),
					"expression", seqGetA(args, 1),
					"unit", exp.NewVar("month"),
					"return_type", exp.New(exp.DataType, "this", exp.DTypeTIMESTAMP),
				)
			},
			"CONVERT_TIMEZONE": func(p *Parser, args []any) *exp.Expression {
				// build_convert_timezone(args, "UTC")
				if len(args) == 2 {
					return exp.New(exp.ConvertTimezone,
						"source_tz", literalString("UTC"),
						"target_tz", seqGetA(args, 0),
						"timestamp", seqGetA(args, 1),
					)
				}
				return exp.FromArgList(exp.ConvertTimezone, args)
			},
			"DATEADD":   redshiftBuildDateDelta(exp.TsOrDsAdd),
			"DATE_ADD":  redshiftBuildDateDelta(exp.TsOrDsAdd),
			"DATEDIFF":  redshiftBuildDateDelta(exp.TsOrDsDiff),
			"DATE_DIFF": redshiftBuildDateDelta(exp.TsOrDsDiff),
			"GETDATE": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.CurrentTimestamp, args)
			},
			"LISTAGG": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.GroupConcat, args)
			},
			"REGEXP_SUBSTR": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.RegexpExtract,
					"this", seqGetA(args, 0),
					"expression", seqGetA(args, 1),
					"position", seqGetA(args, 2),
					"occurrence", seqGetA(args, 3),
					"parameters", seqGetA(args, 4),
				)
			},
			"SPLIT_TO_ARRAY": func(p *Parser, args []any) *exp.Expression {
				expression := seqGetA(args, 1)
				if !truthy(expression) {
					expression = literalString(",")
				}
				return exp.New(exp.StringToArray, "this", seqGetA(args, 0), "expression", expression)
			},
			"ARRAY_CONTAINS": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.ArrayContains,
					"this", seqGetA(args, 0),
					"expression", seqGetA(args, 1),
					"check_null", seqGetA(args, 2),
				)
			},
			"STRTOL": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.FromBase, args)
			},
			"TEXTLEN": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.Length, args)
			},
		},

		// NO_PAREN_FUNCTION_PARSERS
		NoParenFunctionParsers: map[string]func(p *Parser) *exp.Expression{
			"APPROXIMATE": redshiftParseApproximateCount,
			"SYSDATE": func(p *Parser) *exp.Expression {
				return p.expr(exp.New(exp.CurrentTimestamp, "sysdate", true))
			},
		},

		// FUNCTION_PARSERS
		FunctionParsers: map[string]func(p *Parser) *exp.Expression{
			"OBJECT_TRANSFORM": redshiftParseObjectTransform,
		},

		// _parse_table
		ParseTable: func(p *Parser, schema, joins bool, aliasTokens map[tokens.TokenType]bool, parseBracket, isDBReference, parsePartition, consumePipe bool) *exp.Expression {
			// Redshift supports UNPIVOTing SUPER objects, e.g. `UNPIVOT foo.obj[0] AS val AT attr`
			unpivot := p.match(tokens.UNPIVOT)
			table := p.parseTableBase(schema, joins, aliasTokens, parseBracket, isDBReference, false, false)

			if unpivot {
				return p.expr(exp.New(exp.Pivot, "this", table, "unpivot", true))
			}
			return table
		},

		// _parse_convert
		ParseConvert: func(p *Parser, strict bool, safe any) *exp.Expression {
			to := p.parseTypes(false, false, true, false)
			p.match(tokens.COMMA)
			this := p.parseBitwise()
			return p.expr(exp.New(exp.Cast, "this", this, "to", to, "safe", safe))
		},

		// _parse_projections
		ParseProjections: func(p *Parser) ([]*exp.Expression, []*exp.Expression) {
			projections, _ := p.parseProjectionsBase()
			if strings.ToUpper(p.prev.Text) == "EXCLUDE" && p.curr.Valid() {
				p.retreat(p.index - 1)
			}

			// EXCLUDE clause always comes at the end of the projection list and applies to it as a whole
			var exclude []*exp.Expression
			if p.matchTextSeq("EXCLUDE") {
				exclude = p.parseWrappedCSV((*Parser).parseExpression, tokens.COMMA, true)
			}

			if len(exclude) > 0 && len(projections) > 0 {
				if expr := projections[len(projections)-1]; expr.Is(exp.Alias) && strings.ToUpper(expr.Alias()) == "EXCLUDE" {
					projections[len(projections)-1] = expr.This().Pop()
				}
			}

			return projections, exclude
		},
	})
}
