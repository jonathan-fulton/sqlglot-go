// Port of sqlglot/parsers/spark.py (SparkParser overrides; extends spark2).
// Only functions/lambdas are ported; all class-level data lives in the
// generated settings tables.

package parser

import (
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// _build_datediff: although Spark docs don't mention the "unit" argument,
// Spark3 added support for it at some point; Databricks also supports it.
func sparkBuildDatediff(p *Parser, args []any) *exp.Expression {
	var unit any
	this := seqGetA(args, 0)
	expression := seqGetA(args, 1)

	if len(args) == 3 {
		unit = exp.NewVar(asExpr(this).Name())
		this = args[2]
	}

	return exp.New(exp.DateDiff,
		"this", exp.New(exp.TsOrDsToDate, "this", this),
		"expression", exp.New(exp.TsOrDsToDate, "this", expression),
		"unit", unit,
	)
}

// _build_dateadd
func sparkBuildDateadd(p *Parser, args []any) *exp.Expression {
	expression := seqGetA(args, 1)

	if len(args) == 2 {
		// DATE_ADD(startDate, numDays INTEGER)
		// https://docs.databricks.com/en/sql/language-manual/functions/date_add.html
		return exp.New(exp.TsOrDsAdd,
			"this", seqGetA(args, 0),
			"expression", expression,
			"unit", literalString("DAY"),
		)
	}

	// DATE_ADD / DATEADD / TIMESTAMPADD(unit, value integer, expr)
	// https://docs.databricks.com/en/sql/language-manual/functions/date_add3.html
	return exp.New(exp.TimestampAdd,
		"this", seqGetA(args, 2),
		"expression", expression,
		"unit", seqGetA(args, 0),
	)
}

// _parse_query_parameter
func sparkParseQueryParameter(p *Parser) *exp.Expression {
	this := p.parseIdVar(false, nil)
	p.match(tokens.R_BRACE)
	return p.expr(exp.New(exp.Placeholder, "this", anyOrNil(this), "widget", true))
}

func init() {
	RegisterDialectExtending("spark", "spark2", &Overrides{
		// SET_PARSERS
		SetParsers: map[string]func(p *Parser) *exp.Expression{
			"VAR": func(p *Parser) *exp.Expression {
				return p.parseSetItemAssignment("VARIABLE")
			},
			"VARIABLE": func(p *Parser) *exp.Expression {
				return p.parseSetItemAssignment("VARIABLE")
			},
		},

		// FUNCTIONS
		Functions: map[string]func(p *Parser, args []any) *exp.Expression{
			"ANY_VALUE": hiveBuildWithIgnoreNulls(exp.AnyValue),
			"ARRAY_INSERT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.ArrayInsert,
					"this", seqGetA(args, 0),
					"position", seqGetA(args, 1),
					"expression", seqGetA(args, 2),
					"offset", 1,
				)
			},
			"DATE_ADD":      sparkBuildDateadd,
			"DATEADD":       sparkBuildDateadd,
			"TIMESTAMPADD":  sparkBuildDateadd,
			"TIMESTAMPDIFF": buildDateDelta(exp.TimestampDiff, nil, "DAY", false),
			"DATEDIFF":      sparkBuildDatediff,
			"DATE_DIFF":     sparkBuildDatediff,
			"TIMESTAMP_LTZ": spark2BuildAsCast("TIMESTAMP_LTZ"),
			"TIMESTAMP_NTZ": spark2BuildAsCast("TIMESTAMP_NTZ"),
			"TRY_ELEMENT_AT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Bracket,
					"this", seqGetA(args, 0),
					"expressions", ensureList(seqGetA(args, 1)),
					"offset", 1,
					"safe", true,
				)
			},
			"LIKE":  buildLikeDlh(exp.Like, false),
			"ILIKE": buildLikeDlh(exp.ILike, false),
		},

		// PLACEHOLDER_PARSERS
		PlaceholderParsers: map[tokens.TokenType]func(p *Parser) *exp.Expression{
			tokens.L_BRACE: sparkParseQueryParameter,
		},

		// FUNCTION_PARSERS
		FunctionParsers: map[string]func(p *Parser) *exp.Expression{
			"SUBSTR": func(p *Parser) *exp.Expression {
				return p.parseSubstring()
			},
		},

		// STATEMENT_PARSERS
		StatementParsers: map[tokens.TokenType]func(p *Parser) *exp.Expression{
			tokens.DECLARE: bigqueryParseDeclare,
		},

		// _parse_generated_as_identity
		ParseGeneratedAsIdentity: func(p *Parser) *exp.Expression {
			this := p.parseGeneratedAsIdentityBase()
			if this.Expr() != nil {
				return p.expr(exp.New(exp.ComputedColumnConstraint, "this", this.Expr()))
			}
			return this
		},

		// _parse_pivot_aggregation: Spark 3+ and Databricks support non
		// aggregate functions in PIVOT too, e.g.
		// PIVOT (..., 'foo' AS bar FOR col_to_pivot IN (...))
		ParsePivotAggregation: func(p *Parser) *exp.Expression {
			aggregateExpr := p.parseFunction(false, true, false)
			if aggregateExpr == nil {
				aggregateExpr = p.parseDisjunction()
			}
			return p.parseAliasInternal(aggregateExpr, false)
		},
	})
}
