// Port of sqlglot/parsers/dremio.py (DremioParser overrides). Only
// functions/lambdas are ported; all class-level data lives in the generated
// settings tables. ARRAY_GENERATE_RANGE, BIT_AND, BIT_OR, REGEXP_MATCHES,
// REPEATSTR and DATE_PART resolve through the generated FunctionKinds table.

package parser

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// to_char_is_numeric_handler
func dremioToCharIsNumericHandler(p *Parser, args []any) *exp.Expression {
	expression := buildTimetostrOrTochar(p, args)
	format := asExpr(seqGetA(args, 1))

	if format != nil && expression.Is(exp.ToChar) && format.IsString() && strings.Contains(format.Name(), "#") {
		// Only mark as numeric if format is a literal containing #
		expression.Set("is_numeric", true)
	}

	return expression
}

// build_date_delta_with_cast_interval
func dremioBuildDateDeltaWithCastInterval(kind exp.Kind) func(p *Parser, args []any) *exp.Expression {
	fallbackBuilder := buildDateDelta(kind, nil, "DAY", false)

	return func(p *Parser, args []any) *exp.Expression {
		if len(args) == 2 {
			dateArg := args[0]
			intervalArg := asExpr(args[1])

			if intervalArg.Is(exp.Cast) {
				if to := intervalArg.GetExpr("to"); to.Is(exp.DataType) && to.This().Is(exp.Interval) {
					return exp.New(kind,
						"this", dateArg,
						"expression", intervalArg.This(),
						"unit", to.This().Get("unit"),
					)
				}
			}

			return exp.New(kind, "this", dateArg, "expression", intervalArg)
		}

		return fallbackBuilder(p, args)
	}
}

// dremioIsIntLiteral mirrors isinstance(arg, exp.Literal) and arg.is_int.
func dremioIsIntLiteral(e *exp.Expression) bool {
	return e.Is(exp.Literal) && !e.IsString() && dlhIsInt(e.Name())
}

// datetype_handler
func dremioDatetypeHandler(p *Parser, args []any) *exp.Expression {
	year := asExpr(seqGetA(args, 0))
	month := asExpr(seqGetA(args, 1))
	day := asExpr(seqGetA(args, 2))

	if dremioIsIntLiteral(year) && dremioIsIntLiteral(month) && dremioIsIntLiteral(day) {
		y, _ := strconv.Atoi(year.Name())
		m, _ := strconv.Atoi(month.Name())
		d, _ := strconv.Atoi(day.Name())
		dateStr := fmt.Sprintf("%04d-%02d-%02d", y, m, d)
		return exp.New(exp.Date, "this", literalString(dateStr))
	}

	return exp.New(exp.Cast,
		"this", exp.New(exp.Concat,
			"expressions", []any{year, literalString("-"), month, literalString("-"), day},
			"coalesce", p.flags.ConcatCoalesce,
		),
		"to", exp.New(exp.DataType, "this", exp.DTypeDATE),
	)
}

// _parse_current_date_utc
func dremioParseCurrentDateUTC(p *Parser) *exp.Expression {
	if p.match(tokens.L_PAREN) {
		p.matchRParen()
	}

	return exp.New(exp.Cast,
		"this", exp.New(exp.AtTimeZone,
			"this", exp.New(exp.CurrentTimestamp),
			"zone", literalString("UTC"),
		),
		"to", exp.New(exp.DataType, "this", exp.DTypeDATE),
	)
}

func init() {
	RegisterDialect("dremio", &Overrides{
		// NO_PAREN_FUNCTION_PARSERS
		NoParenFunctionParsers: map[string]func(p *Parser) *exp.Expression{
			"CURRENT_DATE_UTC": dremioParseCurrentDateUTC,
		},

		// FUNCTIONS
		Functions: map[string]func(p *Parser, args []any) *exp.Expression{
			"DATE_ADD":    dremioBuildDateDeltaWithCastInterval(exp.DateAdd),
			"DATE_FORMAT": buildFormattedTime(exp.TimeToStr, "", nil),
			"DATE_SUB":    dremioBuildDateDeltaWithCastInterval(exp.DateSub),
			"TO_CHAR":     dremioToCharIsNumericHandler,
			"TO_DATE":     buildFormattedTime(exp.TsOrDsToDate, "", nil),
			"DATETYPE":    dremioDatetypeHandler,
		},
	})
}
