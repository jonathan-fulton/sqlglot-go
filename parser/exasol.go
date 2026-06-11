// Port of sqlglot/parsers/exasol.py (ExasolParser overrides). Only
// functions/lambdas are ported; all class-level data lives in the generated
// settings tables.

package parser

import (
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// DATE_UNITS
var exasolDateUnits = []string{"DAY", "WEEK", "MONTH", "YEAR", "HOUR", "MINUTE", "SECOND"}

// _build_zeroifnull
// https://docs.exasol.com/db/latest/sql_references/functions/alphabeticallistfunctions/zeroifnull.htm
func exasolBuildZeroifnull(p *Parser, args []any) *exp.Expression {
	cond := exp.New(exp.Is, "this", seqGetA(args, 0), "expression", exp.NewNull())
	return exp.New(exp.If, "this", cond, "true", literalNumber("0"), "false", seqGetA(args, 0))
}

// _build_nullifzero
// https://docs.exasol.com/db/latest/sql_references/functions/alphabeticallistfunctions/nullifzero.htm
func exasolBuildNullifzero(p *Parser, args []any) *exp.Expression {
	cond := exp.New(exp.EQ, "this", seqGetA(args, 0), "expression", literalNumber("0"))
	return exp.New(exp.If, "this", cond, "true", exp.NewNull(), "false", seqGetA(args, 0))
}

// _parse_json_extract
func exasolParseJSONExtract(p *Parser) *exp.Expression {
	args := p.parseExpressionList()
	p.matchRParen()

	expression := exp.New(exp.JSONExtract, "expressions", exp.ToList(args))

	if p.matchTextSeq("EMITS") {
		expression.Set("emits", p.parseSchema(nil))
	}

	return expression
}

func init() {
	functions := map[string]func(p *Parser, args []any) *exp.Expression{
		"APPROXIMATE_COUNT_DISTINCT": func(p *Parser, args []any) *exp.Expression {
			return exp.FromArgList(exp.ApproxDistinct, args)
		},
		"BIT_AND": binaryFromFunction(exp.BitwiseAnd),
		"BIT_OR":  binaryFromFunction(exp.BitwiseOr),
		"BIT_XOR": binaryFromFunction(exp.BitwiseXor),
		"BIT_NOT": func(p *Parser, args []any) *exp.Expression {
			return exp.New(exp.BitwiseNot, "this", seqGetA(args, 0))
		},
		"BIT_LSHIFT": binaryFromFunction(exp.BitwiseLeftShift),
		"BIT_RSHIFT": binaryFromFunction(exp.BitwiseRightShift),
		// https://docs.exasol.com/db/latest/sql_references/functions/alphabeticallistfunctions/convert_tz.htm
		"CONVERT_TZ": func(p *Parser, args []any) *exp.Expression {
			return exp.New(exp.ConvertTimezone,
				"source_tz", seqGetA(args, 1),
				"target_tz", seqGetA(args, 2),
				"timestamp", seqGetA(args, 0),
				"options", seqGetA(args, 3),
			)
		},
		"CURDATE": func(p *Parser, args []any) *exp.Expression {
			return exp.FromArgList(exp.CurrentDate, args)
		},
		// https://docs.exasol.com/db/latest/sql_references/functions/alphabeticallistfunctions/date_trunc.htm#DATE_TRUNC
		"DATE_TRUNC": func(p *Parser, args []any) *exp.Expression {
			return exp.New(exp.TimestampTrunc, "this", seqGetA(args, 1), "unit", seqGetA(args, 0))
		},
		"DIV": binaryFromFunction(exp.IntDiv),
		"EVERY": func(p *Parser, args []any) *exp.Expression {
			return exp.New(exp.All, "this", seqGetA(args, 0))
		},
		"EDIT_DISTANCE": func(p *Parser, args []any) *exp.Expression {
			return exp.FromArgList(exp.Levenshtein, args)
		},
		"FROM_POSIX_TIME": func(p *Parser, args []any) *exp.Expression {
			return exp.FromArgList(exp.UnixToTime, args)
		},
		"HASH_SHA": func(p *Parser, args []any) *exp.Expression {
			return exp.FromArgList(exp.SHA, args)
		},
		"HASH_SHA1": func(p *Parser, args []any) *exp.Expression {
			return exp.FromArgList(exp.SHA, args)
		},
		"HASH_MD5": func(p *Parser, args []any) *exp.Expression {
			return exp.FromArgList(exp.MD5, args)
		},
		"HASHTYPE_MD5": func(p *Parser, args []any) *exp.Expression {
			return exp.FromArgList(exp.MD5Digest, args)
		},
		"HASH_SHA256": func(p *Parser, args []any) *exp.Expression {
			return exp.New(exp.SHA2, "this", seqGetA(args, 0), "length", literalNumber("256"))
		},
		"HASH_SHA512": func(p *Parser, args []any) *exp.Expression {
			return exp.New(exp.SHA2, "this", seqGetA(args, 0), "length", literalNumber("512"))
		},
		"NOW": func(p *Parser, args []any) *exp.Expression {
			return exp.FromArgList(exp.CurrentTimestamp, args)
		},
		"NULLIFZERO": exasolBuildNullifzero,
		"REGEXP_LIKE": func(p *Parser, args []any) *exp.Expression {
			return exp.New(exp.RegexpLike,
				"this", seqGetA(args, 0),
				"expression", seqGetA(args, 1),
				"flag", seqGetA(args, 2),
				"full_match", true,
			)
		},
		"REGEXP_SUBSTR": func(p *Parser, args []any) *exp.Expression {
			return exp.FromArgList(exp.RegexpExtract, args)
		},
		"REGEXP_REPLACE": func(p *Parser, args []any) *exp.Expression {
			return exp.New(exp.RegexpReplace,
				"this", seqGetA(args, 0),
				"expression", seqGetA(args, 1),
				"replacement", seqGetA(args, 2),
				"position", seqGetA(args, 3),
				"occurrence", seqGetA(args, 4),
			)
		},
		"TRUNC": func(p *Parser, args []any) *exp.Expression {
			return buildTrunc(p, args, true, "", true, false)
		},
		"TRUNCATE": func(p *Parser, args []any) *exp.Expression {
			return buildTrunc(p, args, true, "", true, false)
		},
		"TO_CHAR": buildTimetostrOrTochar,
		"TO_DATE": buildFormattedTime(exp.TsOrDsToDate, "", nil),
		"USER": func(p *Parser, args []any) *exp.Expression {
			return exp.FromArgList(exp.CurrentUser, args)
		},
		"VAR_POP": func(p *Parser, args []any) *exp.Expression {
			return exp.FromArgList(exp.VariancePop, args)
		},
		"ZEROIFNULL": exasolBuildZeroifnull,
	}
	for _, unit := range exasolDateUnits {
		functions["ADD_"+unit+"S"] = buildDateDelta(exp.DateAdd, nil, unit, false)
		functions[unit+"S_BETWEEN"] = buildDateDelta(exp.DateDiff, nil, unit, false)
	}

	RegisterDialect("exasol", &Overrides{
		Functions: functions,

		// CONSTRAINT_PARSERS
		ConstraintParsers: map[string]func(p *Parser) *exp.Expression{
			"COMMENT": func(p *Parser) *exp.Expression {
				var this any = false
				if p.match(tokens.IS) {
					this = anyOrNil(p.parseString())
				}
				return p.expr(exp.New(exp.CommentColumnConstraint, "this", this))
			},
		},

		// RANGE_PARSERS
		RangeParsers: map[tokens.TokenType]func(p *Parser, this *exp.Expression) *exp.Expression{
			tokens.RLIKE: func(p *Parser, this *exp.Expression) *exp.Expression {
				return p.expr(exp.New(exp.RegexpLike,
					"this", this,
					"expression", p.parseBitwise(),
					"full_match", true,
				))
			},
		},

		// FUNCTION_PARSERS
		FunctionParsers: map[string]func(p *Parser) *exp.Expression{
			// https://docs.exasol.com/db/latest/sql_references/functions/alphabeticallistfunctions/listagg.htm
			// https://docs.exasol.com/db/latest/sql_references/functions/alphabeticallistfunctions/group_concat.htm
			"GROUP_CONCAT": func(p *Parser) *exp.Expression { return p.parseGroupConcat() },
			"LISTAGG":      func(p *Parser) *exp.Expression { return p.parseGroupConcat() },
			// https://docs.exasol.com/db/latest/sql_references/functions/alphabeticallistfunctions/json_value.htm
			"JSON_VALUE": func(p *Parser) *exp.Expression { return p.mysqlParseJSONValue() },
			// https://docs.exasol.com/db/latest/sql_references/functions/alphabeticallistfunctions/json_extract.htm
			"JSON_EXTRACT": exasolParseJSONExtract,
		},

		// _parse_statement
		ParseStatement: func(p *Parser) *exp.Expression {
			// https://docs.exasol.com/db/latest/sql/open_schema.htm
			if p.matchTextSeq("OPEN", "SCHEMA") {
				return p.expr(exp.New(exp.Use, "this", p.parseTable(false, false, nil, false, false, false, false)))
			}
			return p.parseStatementBase()
		},

		// _parse_column
		ParseColumn: func(p *Parser) *exp.Expression {
			column := p.parseColumnBase()
			if !column.Is(exp.Column) {
				return column
			}
			tableIdent := column.GetExpr("table")
			if tableIdent.Is(exp.Identifier) &&
				strings.ToUpper(tableIdent.Name()) == "LOCAL" &&
				!tableIdent.GetBool("quoted") {
				column.Set("table", nil)
			}
			return column
		},
	})
}
