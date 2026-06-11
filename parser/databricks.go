// Partial port of Python sqlglot/parsers/databricks.py (subset needed by
// the conformance fixtures); builds on the spark parser maps like Python's
// class inheritance.
package parser

import "github.com/jonathanfulton/sqlglot-go/exp"

// databricksFunctions mirrors (a subset of) DatabricksParser.FUNCTIONS.
var databricksFunctions = func() map[string]func(p *Parser, args []any) *exp.Expression {
	m := map[string]func(p *Parser, args []any) *exp.Expression{}
	for k, v := range sparkFunctions {
		m[k] = v
	}

	m["DATEDIFF"] = buildDateDelta(exp.DateDiff, nil, "", false)
	m["DATE_DIFF"] = buildDateDelta(exp.DateDiff, nil, "", false)
	m["TO_DATE"] = buildFormattedTime(exp.TsOrDsToDate, "", nil)
	m["UNIFORM"] = func(p *Parser, args []any) *exp.Expression {
		return exp.New(exp.Uniform,
			"this", seqGetA(args, 0),
			"expression", seqGetA(args, 1),
			"seed", seqGetA(args, 2),
		)
	}

	return m
}()

func init() {
	RegisterDialect("databricks", &Overrides{
		Functions:       databricksFunctions,
		FunctionParsers: spark2FunctionParsers,
	})
}
