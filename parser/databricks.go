// Port of sqlglot/parsers/databricks.py (DatabricksParser overrides; extends
// spark). Only functions/lambdas are ported; all class-level data lives in
// the generated settings tables.

package parser

import (
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// _parse_curdate: CURDATE, an alias for CURRENT_DATE, has optional parentheses
func databricksParseCurdate(p *Parser) *exp.Expression {
	if p.match(tokens.L_PAREN) {
		p.matchRParen()
	}
	return p.expr(exp.New(exp.CurrentDate))
}

func init() {
	RegisterDialectExtending("databricks", "spark", &Overrides{
		// FUNCTIONS
		Functions: map[string]func(p *Parser, args []any) *exp.Expression{
			"DATEDIFF":  buildDateDelta(exp.DateDiff, nil, "DAY", false),
			"DATE_DIFF": buildDateDelta(exp.DateDiff, nil, "DAY", false),
			"TO_DATE":   buildFormattedTime(exp.TsOrDsToDate, "", nil),
			"UNIFORM": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Uniform,
					"this", seqGetA(args, 0),
					"expression", seqGetA(args, 1),
					"seed", seqGetA(args, 2),
				)
			},
		},

		// NO_PAREN_FUNCTION_PARSERS
		NoParenFunctionParsers: map[string]func(p *Parser) *exp.Expression{
			"CURDATE": databricksParseCurdate,
		},

		// COLUMN_OPERATORS
		ColumnOperators: map[tokens.TokenType]func(p *Parser, this, field *exp.Expression) *exp.Expression{
			tokens.QDCOLON: func(p *Parser, this, to *exp.Expression) *exp.Expression {
				return p.buildCast(false, "this", this, "to", to)
			},
		},

		// _parse_cluster_property
		ParseClusterProperty: func(p *Parser) *exp.Expression {
			if p.matchTexts(map[string]bool{"AUTO": true, "NONE": true}) {
				return p.expr(exp.New(exp.ClusterProperty, "this", strings.ToUpper(p.prev.Text)))
			}
			return p.parseClusterPropertyBase()
		},
	})
}
