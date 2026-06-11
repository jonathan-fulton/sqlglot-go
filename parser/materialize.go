// Port of sqlglot/parsers/materialize.py (MaterializeParser overrides). Only
// functions/lambdas are ported; all class-level data lives in the generated
// settings tables.

package parser

import (
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// _parse_map
func materializeParseMap(p *Parser) *exp.Expression {
	if p.match(tokens.L_PAREN) {
		toMap := p.expr(exp.New(exp.ToMap, "this", p.parseSelect(false, false, true, true)))
		p.matchRParen()
		return toMap
	}

	if !p.match(tokens.L_BRACKET) {
		p.raiseError("Expecting [", nil)
	}

	var entries []any
	for _, e := range p.parseCSV(func(pp *Parser) *exp.Expression { return pp.parseLambda(false) }) {
		entries = append(entries, exp.New(exp.PropertyEQ, "this", e.This(), "expression", e.Expr()))
	}

	if !p.match(tokens.R_BRACKET) {
		p.raiseError("Expecting ]", nil)
	}

	return p.expr(exp.New(exp.ToMap, "this", p.expr(exp.New(exp.Struct, "expressions", entries))))
}

func init() {
	RegisterDialectExtending("materialize", "postgres", &Overrides{
		// NO_PAREN_FUNCTION_PARSERS
		NoParenFunctionParsers: map[string]func(p *Parser) *exp.Expression{
			"MAP": materializeParseMap,
		},

		// LAMBDAS
		Lambdas: map[tokens.TokenType]func(p *Parser, expressions []*exp.Expression) *exp.Expression{
			tokens.FARROW: func(p *Parser, expressions []*exp.Expression) *exp.Expression {
				return p.expr(exp.New(exp.Kwarg,
					"this", anyOrNil(seqGet(expressions, 0)),
					"expression", anyOrNil(p.parseAssignment()),
				))
			},
		},

		// _parse_lambda_arg
		ParseLambdaArg: func(p *Parser) *exp.Expression {
			return p.parseField(false, nil, false)
		},
	})
}
