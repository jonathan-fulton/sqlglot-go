// Partial port of Python sqlglot/parsers/spark.py (subset needed by the
// conformance fixtures); builds on the spark2 parser maps like Python's
// class inheritance.
package parser

import "github.com/jonathanfulton/sqlglot-go/exp"

// sparkBuildDateadd ports spark._build_dateadd: the 2-arg form is
// DATE_ADD(startDate, numDays), the 3-arg form is
// DATE_ADD / DATEADD / TIMESTAMPADD(unit, value, expr).
func sparkBuildDateadd(p *Parser, args []any) *exp.Expression {
	expression := seqGetA(args, 1)

	if len(args) == 2 {
		return exp.New(exp.TsOrDsAdd,
			"this", seqGetA(args, 0),
			"expression", expression,
			"unit", literalString("DAY"),
		)
	}

	return exp.New(exp.TimestampAdd,
		"this", seqGetA(args, 2),
		"expression", expression,
		"unit", seqGetA(args, 0),
	)
}

// sparkBuildDatediff ports spark._build_datediff: Spark3/Databricks support
// an optional leading "unit" argument.
func sparkBuildDatediff(p *Parser, args []any) *exp.Expression {
	var unit *exp.Expression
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

// sparkFunctions mirrors (a subset of) SparkParser.FUNCTIONS.
var sparkFunctions = func() map[string]func(p *Parser, args []any) *exp.Expression {
	m := map[string]func(p *Parser, args []any) *exp.Expression{}
	for k, v := range spark2Functions {
		m[k] = v
	}

	m["ANY_VALUE"] = buildWithIgnoreNulls(exp.AnyValue)
	m["ARRAY_INSERT"] = func(p *Parser, args []any) *exp.Expression {
		return exp.New(exp.ArrayInsert,
			"this", seqGetA(args, 0),
			"position", seqGetA(args, 1),
			"expression", seqGetA(args, 2),
			"offset", 1,
		)
	}
	m["DATE_ADD"] = sparkBuildDateadd
	m["DATEADD"] = sparkBuildDateadd
	m["TIMESTAMPADD"] = sparkBuildDateadd
	m["TIMESTAMPDIFF"] = buildDateDelta(exp.TimestampDiff, nil, "", false)
	m["DATEDIFF"] = sparkBuildDatediff
	m["DATE_DIFF"] = sparkBuildDatediff

	return m
}()

func init() {
	RegisterDialect("spark", &Overrides{
		Functions:       sparkFunctions,
		FunctionParsers: spark2FunctionParsers,
	})
}
