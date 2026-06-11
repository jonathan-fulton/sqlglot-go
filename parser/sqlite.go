// Port of sqlglot/parsers/sqlite.py (SQLiteParser overrides). Only
// functions/lambdas are ported; all class-level data lives in the generated
// settings tables.

package parser

import (
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// _build_strftime
func sqliteBuildStrftime(p *Parser, args []any) *exp.Expression {
	if len(args) == 1 {
		args = append(args, exp.New(exp.CurrentTimestamp))
	}
	if len(args) == 2 {
		return exp.New(exp.TimeToStr,
			"this", exp.New(exp.TsOrDsToTimestamp, "this", seqGetA(args, 1)),
			"format", seqGetA(args, 0),
		)
	}
	return exp.New(exp.Anonymous, "this", "STRFTIME", "expressions", args)
}

// _parse_module_property
func sqliteParseModuleProperty(p *Parser) any {
	name := p.parseIdVar(true, nil)
	var expressions any
	if p.matchNA(tokens.L_PAREN) {
		expressions = exp.ToList(p.parseWrappedCSV(func(pp *Parser) *exp.Expression {
			return pp.parseIdVar(true, nil)
		}, tokens.COMMA, false))
	}
	return p.expr(exp.New(exp.ModuleProperty, "this", anyOrNil(name), "expressions", expressions))
}

// _parse_pragma
func sqliteParsePragma(p *Parser) *exp.Expression {
	name := p.parseVar(true, nil, false)

	if p.match(tokens.DOT) {
		name = exp.New(exp.Dot, "this", name, "expression", p.parseVar(true, nil, false))
	}

	p.match(tokens.EQ)

	value := p.parseWrapped(func(pp *Parser) *exp.Expression {
		if unary := pp.parseUnary(); unary != nil {
			return unary
		}
		return pp.parseVar(true, nil, false)
	}, true)

	if value != nil {
		return p.expr(exp.New(exp.Pragma, "this", exp.New(exp.EQ, "this", name, "expression", value)))
	}

	return p.expr(exp.New(exp.Pragma, "this", name))
}

// _parse_attach_detach
func sqliteParseAttachDetach(p *Parser, isAttach bool) *exp.Expression {
	p.match(tokens.DATABASE)
	this := p.parseExpression()

	if isAttach {
		return p.expr(exp.New(exp.Attach, "this", this))
	}
	return p.expr(exp.New(exp.Detach, "this", this))
}

func init() {
	RegisterDialect("sqlite", &Overrides{
		// FUNCTIONS
		Functions: map[string]func(p *Parser, args []any) *exp.Expression{
			"DATETIME": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Anonymous, "this", "DATETIME", "expressions", args)
			},
			"EDITDIST3": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.Levenshtein, args)
			},
			"JSON_GROUP_ARRAY": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.JSONArrayAgg, args)
			},
			"JSON_GROUP_OBJECT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.JSONObjectAgg, "expressions", args)
			},
			"STRFTIME": sqliteBuildStrftime,
			"SQLITE_VERSION": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.CurrentVersion, args)
			},
			"TIME": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Anonymous, "this", "TIME", "expressions", args)
			},
		},

		// PROPERTY_PARSERS
		PropertyParsers: map[string]func(p *Parser) any{
			"USING": sqliteParseModuleProperty,
			"VIRTUAL": func(p *Parser) any {
				return p.expr(exp.New(exp.VirtualProperty))
			},
		},

		// STATEMENT_PARSERS
		StatementParsers: map[tokens.TokenType]func(p *Parser) *exp.Expression{
			tokens.ATTACH: func(p *Parser) *exp.Expression { return sqliteParseAttachDetach(p, true) },
			tokens.DETACH: func(p *Parser) *exp.Expression { return sqliteParseAttachDetach(p, false) },
			tokens.PRAGMA: func(p *Parser) *exp.Expression { return sqliteParsePragma(p) },
		},

		// RANGE_PARSERS
		RangeParsers: map[tokens.TokenType]func(p *Parser, this *exp.Expression) *exp.Expression{
			// https://www.sqlite.org/lang_expr.html
			tokens.MATCH: func(p *Parser, this *exp.Expression) *exp.Expression {
				return p.binaryRange(exp.Match, this, false)
			},
		},

		// _parse_unique
		ParseUnique: func(p *Parser) *exp.Expression {
			// Do not consume more tokens if UNIQUE is used as a standalone constraint, e.g:
			// CREATE TABLE foo (bar TEXT UNIQUE REFERENCES baz ...)
			if p.settings.ConstraintParsersKeys[strings.ToUpper(p.curr.Text)] {
				return p.expr(exp.New(exp.UniqueColumnConstraint))
			}

			return p.parseUniqueBase()
		},
	})
}
