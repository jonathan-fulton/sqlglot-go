// Partial port of Python sqlglot/parsers/spark2.py (subset needed by the
// conformance fixtures); builds on the hive parser maps like Python's class
// inheritance.
package parser

import "github.com/jonathanfulton/sqlglot-go/exp"

// spark2Functions mirrors (a subset of) Spark2Parser.FUNCTIONS.
var spark2Functions = func() map[string]func(p *Parser, args []any) *exp.Expression {
	m := map[string]func(p *Parser, args []any) *exp.Expression{}
	for k, v := range hiveFunctions {
		m[k] = v
	}

	m["DAYOFMONTH"] = func(p *Parser, args []any) *exp.Expression {
		return exp.New(exp.DayOfMonth, "this", exp.New(exp.TsOrDsToDate, "this", seqGetA(args, 0)))
	}
	m["DAYOFWEEK"] = func(p *Parser, args []any) *exp.Expression {
		return exp.New(exp.DayOfWeek, "this", exp.New(exp.TsOrDsToDate, "this", seqGetA(args, 0)))
	}
	m["DAYOFYEAR"] = func(p *Parser, args []any) *exp.Expression {
		return exp.New(exp.DayOfYear, "this", exp.New(exp.TsOrDsToDate, "this", seqGetA(args, 0)))
	}
	m["ELEMENT_AT"] = func(p *Parser, args []any) *exp.Expression {
		var expressions []any
		if second := seqGetA(args, 1); second != nil {
			expressions = append(expressions, second)
		}
		return exp.New(exp.Bracket,
			"this", seqGetA(args, 0),
			"expressions", expressions,
			"offset", 1,
			"safe", false,
		)
	}
	m["FROM_UTC_TIMESTAMP"] = func(p *Parser, args []any) *exp.Expression {
		this := asExpr(seqGetA(args, 0))
		if this == nil {
			this = exp.NewVar("")
		}
		return exp.New(exp.AtTimeZone,
			"this", exp.NewCast(this, exp.New(exp.DataType, "this", exp.DTypeTIMESTAMP)),
			"zone", seqGetA(args, 1),
		)
	}
	m["WEEKOFYEAR"] = func(p *Parser, args []any) *exp.Expression {
		return exp.New(exp.WeekOfYear, "this", exp.New(exp.TsOrDsToDate, "this", seqGetA(args, 0)))
	}

	return m
}()

// spark2FunctionParsers mirrors (a subset of) Spark2Parser.FUNCTION_PARSERS.
var spark2FunctionParsers = func() map[string]func(p *Parser) *exp.Expression {
	m := map[string]func(p *Parser) *exp.Expression{}
	for k, v := range hiveFunctionParsers {
		m[k] = v
	}
	m["APPROX_PERCENTILE"] = func(p *Parser) *exp.Expression {
		return parseQuantileFunction(p, exp.ApproxQuantile)
	}
	return m
}()

func init() {
	RegisterDialect("spark2", &Overrides{
		Functions:       spark2Functions,
		FunctionParsers: spark2FunctionParsers,
	})
}
