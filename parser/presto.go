// Partial port of Python sqlglot/parsers/presto.py (subset needed by the
// conformance fixtures); Trino inherits Presto's parser, so the same
// overrides are registered for both dialect names.
package parser

import "github.com/jonathanfulton/sqlglot-go/exp"

// prestoFunctions mirrors (a subset of) PrestoParser.FUNCTIONS.
var prestoFunctions = map[string]func(p *Parser, args []any) *exp.Expression{
	"BITWISE_AND": binaryFromFunction(exp.BitwiseAnd),
	"BITWISE_NOT": func(p *Parser, args []any) *exp.Expression {
		return exp.New(exp.BitwiseNot, "this", seqGetA(args, 0))
	},
	"BITWISE_OR":  binaryFromFunction(exp.BitwiseOr),
	"BITWISE_XOR": binaryFromFunction(exp.BitwiseXor),
	"DATE_DIFF": func(p *Parser, args []any) *exp.Expression {
		return exp.New(exp.DateDiff,
			"this", seqGetA(args, 2),
			"expression", seqGetA(args, 1),
			"unit", seqGetA(args, 0),
		)
	},
	"SHA256": func(p *Parser, args []any) *exp.Expression {
		return exp.New(exp.SHA2, "this", seqGetA(args, 0), "length", literalNumber("256"))
	},
	"STRPOS": func(p *Parser, args []any) *exp.Expression {
		return exp.New(exp.StrPosition,
			"this", seqGetA(args, 0),
			"substr", seqGetA(args, 1),
			"occurrence", seqGetA(args, 2),
		)
	},
}

func init() {
	prestoOverrides := &Overrides{Functions: prestoFunctions}
	RegisterDialect("presto", prestoOverrides)
	RegisterDialect("trino", prestoOverrides)
}
