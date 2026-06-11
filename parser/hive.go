// Partial port of Python sqlglot/parsers/hive.py: the FUNCTIONS /
// FUNCTION_PARSERS entries needed by the conformance fixtures. The maps are
// exported within the package so the spark2/spark/databricks parsers can
// build on them (mirroring Python's class inheritance).
package parser

import (
	"github.com/jonathanfulton/sqlglot-go/exp"
	"github.com/jonathanfulton/sqlglot-go/tokens"
)

// buildWithIgnoreNulls ports hive.build_with_ignore_nulls.
func buildWithIgnoreNulls(kind exp.Kind) func(p *Parser, args []any) *exp.Expression {
	return func(p *Parser, args []any) *exp.Expression {
		this := exp.New(kind, "this", seqGetA(args, 0))
		if second := asExpr(seqGetA(args, 1)); second.Is(exp.Boolean) && second.Get("this") == true {
			return exp.New(exp.IgnoreNulls, "this", this)
		}
		return this
	}
}

// hiveBuildNamedStruct ports _build_named_struct: map named_struct('k', v,
// ...) to exp.Struct so _annotate_struct sees it.
func hiveBuildNamedStruct(p *Parser, args []any) *exp.Expression {
	var expressions []any
	for i := 0; i+1 < len(args); i += 2 {
		key, value := asExpr(args[i]), args[i+1]
		expressions = append(expressions, exp.New(exp.PropertyEQ,
			"this", exp.ToIdentifier(key.Name(), nil),
			"expression", value,
		))
	}
	return exp.New(exp.Struct, "expressions", expressions)
}

// hiveBuildDateSub ports _build_date_add (used by hive's DATE_SUB, which
// negates the day delta).
func hiveBuildDateSub(p *Parser, args []any) *exp.Expression {
	var expression *exp.Expression
	if second := asExpr(seqGetA(args, 1)); second != nil {
		// expression * -1
		expression = exp.New(exp.Mul, "this", second, "expression", literalNumber("-1"))
	}

	return exp.New(exp.TsOrDsAdd,
		"this", seqGetA(args, 0),
		"expression", expression,
		"unit", literalString("DAY"),
	)
}

// parseQuantileFunction ports HiveParser._parse_quantile_function.
func parseQuantileFunction(p *Parser, kind exp.Kind) *exp.Expression {
	var firstArg *exp.Expression
	if p.match(tokens.DISTINCT) {
		firstArg = p.expr(exp.New(exp.Distinct, "expressions", exp.NewList(p.parseLambda(false))))
	} else {
		p.match(tokens.ALL)
		firstArg = p.parseLambda(false)
	}

	args := []any{firstArg}
	if p.match(tokens.COMMA) {
		for _, arg := range p.parseFunctionArgs(false) {
			args = append(args, arg)
		}
	}

	return exp.FromArgList(kind, args)
}

// hiveFunctions mirrors (a subset of) HiveParser.FUNCTIONS.
var hiveFunctions = map[string]func(p *Parser, args []any) *exp.Expression{
	"COLLECT_LIST": func(p *Parser, args []any) *exp.Expression {
		return exp.New(exp.ArrayAgg, "this", seqGetA(args, 0), "nulls_excluded", true)
	},
	"DATE_ADD": func(p *Parser, args []any) *exp.Expression {
		return exp.New(exp.TsOrDsAdd,
			"this", seqGetA(args, 0),
			"expression", seqGetA(args, 1),
			"unit", literalString("DAY"),
		)
	},
	"DATE_SUB": hiveBuildDateSub,
	"DATEDIFF": func(p *Parser, args []any) *exp.Expression {
		return exp.New(exp.DateDiff,
			"this", exp.New(exp.TsOrDsToDate, "this", seqGetA(args, 0)),
			"expression", exp.New(exp.TsOrDsToDate, "this", seqGetA(args, 1)),
		)
	},
	"DAY": func(p *Parser, args []any) *exp.Expression {
		return exp.New(exp.Day, "this", exp.New(exp.TsOrDsToDate, "this", seqGetA(args, 0)))
	},
	"FIRST":       buildWithIgnoreNulls(exp.First),
	"FIRST_VALUE": buildWithIgnoreNulls(exp.FirstValue),
	"LAST":        buildWithIgnoreNulls(exp.Last),
	"LAST_VALUE":  buildWithIgnoreNulls(exp.LastValue),
	"MAP":         func(p *Parser, args []any) *exp.Expression { return p.buildVarMap(args) },
	"MONTH": func(p *Parser, args []any) *exp.Expression {
		return exp.New(exp.Month, "this", exp.FromArgList(exp.TsOrDsToDate, args))
	},
	"NAMED_STRUCT":       hiveBuildNamedStruct,
	"REGEXP_EXTRACT":     wrapRegexpExtract(exp.RegexpExtract),
	"REGEXP_EXTRACT_ALL": wrapRegexpExtract(exp.RegexpExtractAll),
	"UNIX_TIMESTAMP": func(p *Parser, args []any) *exp.Expression {
		if len(args) == 0 {
			args = []any{exp.New(exp.CurrentTimestamp)}
		}
		return buildFormattedTime(exp.StrToUnix, "", true)(p, args)
	},
	"YEAR": func(p *Parser, args []any) *exp.Expression {
		return exp.New(exp.Year, "this", exp.FromArgList(exp.TsOrDsToDate, args))
	},
}

// wrapRegexpExtract adapts the dialect.py build_regexp_extract factory.
func wrapRegexpExtract(kind exp.Kind) func(p *Parser, args []any) *exp.Expression {
	return buildRegexpExtract(kind)
}

// hiveFunctionParsers mirrors (a subset of) HiveParser.FUNCTION_PARSERS.
var hiveFunctionParsers = map[string]func(p *Parser) *exp.Expression{
	"PERCENTILE":        func(p *Parser) *exp.Expression { return parseQuantileFunction(p, exp.Quantile) },
	"PERCENTILE_APPROX": func(p *Parser) *exp.Expression { return parseQuantileFunction(p, exp.ApproxQuantile) },
}

func init() {
	RegisterDialect("hive", &Overrides{
		Functions:       hiveFunctions,
		FunctionParsers: hiveFunctionParsers,
	})
}
