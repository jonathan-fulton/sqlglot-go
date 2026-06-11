// Port of sqlglot/parsers/tableau.py (TableauParser overrides). Only
// functions/lambdas are ported; all class-level data lives in the generated
// settings tables.

package parser

import (
	"github.com/jonathan-fulton/sqlglot-go/exp"
)

func init() {
	RegisterDialect("tableau", &Overrides{
		// FUNCTIONS (FIND resolves through the generated FunctionKinds table)
		Functions: map[string]func(p *Parser, args []any) *exp.Expression{
			"COUNTD": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Count, "this", exp.New(exp.Distinct, "expressions", args))
			},
			"FINDNTH": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.StrPosition,
					"this", seqGetA(args, 0),
					"substr", seqGetA(args, 1),
					"occurrence", seqGetA(args, 2),
				)
			},
		},
	})
}
