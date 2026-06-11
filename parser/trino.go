// Port of sqlglot/parsers/trino.py (TrinoParser overrides). Only
// functions/lambdas are ported; all class-level data lives in the generated
// settings tables.

package parser

import (
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// JSON_QUERY_OPTIONS (not generated: parser OPTIONS_TYPE class attribute is
// only consumed by _parse_json_query below).
var trinoJSONQueryOptions = map[string][][]string{
	"WITH": {
		{"WRAPPER"},
		{"ARRAY", "WRAPPER"},
		{"CONDITIONAL", "WRAPPER"},
		{"CONDITIONAL", "ARRAY", "WRAPPED"},
		{"UNCONDITIONAL", "WRAPPER"},
		{"UNCONDITIONAL", "ARRAY", "WRAPPER"},
	},
	"WITHOUT": {
		{"WRAPPER"},
		{"ARRAY", "WRAPPER"},
		{"CONDITIONAL", "WRAPPER"},
		{"CONDITIONAL", "ARRAY", "WRAPPED"},
		{"UNCONDITIONAL", "WRAPPER"},
		{"UNCONDITIONAL", "ARRAY", "WRAPPER"},
	},
}

// _parse_json_query_quote
func trinoParseJSONQueryQuote(p *Parser) *exp.Expression {
	if !(p.matchTextSeq("KEEP", "QUOTES") || p.matchTextSeq("OMIT", "QUOTES")) {
		return nil
	}

	return p.expr(exp.New(exp.JSONExtractQuote,
		"option", strings.ToUpper(p.tokens[p.index-2].Text),
		"scalar", p.matchTextSeq("ON", "SCALAR", "STRING"),
	))
}

// _parse_json_query
func trinoParseJSONQuery(p *Parser) *exp.Expression {
	this := p.parseBitwise()
	var expression *exp.Expression
	if p.match(tokens.COMMA) {
		expression = p.parseBitwise()
	}
	return p.expr(exp.New(exp.JSONExtract,
		"this", anyOrNil(this),
		"expression", anyOrNil(expression),
		"option", anyOrNil(p.parseVarFromOptions(trinoJSONQueryOptions, false)),
		"json_query", true,
		"quote", anyOrNil(trinoParseJSONQueryQuote(p)),
		"on_condition", anyOrNil(p.mysqlParseOnCondition()),
	))
}

func init() {
	RegisterDialectExtending("trino", "presto", &Overrides{
		// FUNCTIONS
		Functions: map[string]func(p *Parser, args []any) *exp.Expression{
			"VERSION": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.CurrentVersion, args)
			},
		},

		// FUNCTION_PARSERS (TRIM is re-added via the generated key set and
		// resolved by the base dispatch switch; the rest need impls here)
		FunctionParsers: map[string]func(p *Parser) *exp.Expression{
			"JSON_QUERY": trinoParseJSONQuery,
			"JSON_VALUE": func(p *Parser) *exp.Expression { return p.mysqlParseJSONValue() },
			"LISTAGG":    func(p *Parser) *exp.Expression { return p.parseStringAgg() },
		},
	})
}
