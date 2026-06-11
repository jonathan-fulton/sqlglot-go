// Port of sqlglot/parsers/oracle.py (OracleParser). Only functions are
// ported; all class-level data lives in the generated settings.

package parser

import (
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// QUERY_RESTRICTIONS
var oracleQueryRestrictions = map[string][][]string{
	"WITH": {{"READ", "ONLY"}, {"CHECK", "OPTION"}},
}

// _build_to_timestamp
func oracleBuildToTimestamp(p *Parser, args []any) *exp.Expression {
	if len(args) == 1 {
		return exp.New(exp.Anonymous, "this", "TO_TIMESTAMP", "expressions", args)
	}

	return buildFormattedTime(exp.StrToTime, "", nil)(p, args)
}

// _parse_to_number
// https://docs.oracle.com/en/database/oracle/oracle-database/19/sqlrf/TO_NUMBER.html
func oracleParseToNumber(p *Parser) *exp.Expression {
	this := p.parseBitwise()

	var deflt *exp.Expression
	if p.match(tokens.DEFAULT) {
		deflt = p.parseBitwise()
		p.matchTextSeq("ON", "CONVERSION", "ERROR")
	}

	var fmt, nlsparam *exp.Expression
	if p.match(tokens.COMMA) {
		fmt = p.parseBitwise()
		if p.match(tokens.COMMA) {
			nlsparam = p.parseBitwise()
		}
	}

	return p.expr(exp.New(exp.ToNumber,
		"this", anyOrNil(this),
		"format", anyOrNil(fmt),
		"nlsparam", anyOrNil(nlsparam),
		"default", anyOrNil(deflt),
	))
}

// _parse_dbms_random
func oracleParseDbmsRandom(p *Parser) *exp.Expression {
	if p.matchTextSeq(".", "VALUE") {
		var lower, upper *exp.Expression
		if p.matchNA(tokens.L_PAREN) {
			lowerUpper := p.parseWrappedCSV((*Parser).parseBitwise, tokens.COMMA, false)
			if len(lowerUpper) == 2 {
				lower, upper = lowerUpper[0], lowerUpper[1]
			}
		}

		return exp.New(exp.Rand, "lower", anyOrNil(lower), "upper", anyOrNil(upper))
	}

	p.retreat(p.index - 1)
	return nil
}

// _parse_json_array
func oracleParseJSONArray(p *Parser, kind exp.Kind, pairs ...any) *exp.Expression {
	allPairs := []any{
		"null_handling", p.parseOnHandling("NULL", "NULL", "ABSENT"),
	}
	var returnType *exp.Expression
	if p.matchTextSeq("RETURNING") {
		returnType = p.parseType(true, false)
	}
	allPairs = append(allPairs, "return_type", anyOrNil(returnType))
	allPairs = append(allPairs, "strict", p.matchTextSeq("STRICT"))
	allPairs = append(allPairs, pairs...)

	return p.expr(exp.New(kind, allPairs...))
}

// _parse_oracle_json_array
func oracleParseOracleJSONArray(p *Parser) *exp.Expression {
	// Note: Python evaluates the keyword arguments before the **kwargs of
	// _parse_json_array, so the expressions are parsed first.
	expressions := exp.ToList(p.parseCSV(func(pp *Parser) *exp.Expression {
		return pp.parseFormatJSON(pp.parseBitwise())
	}))
	return oracleParseJSONArray(p, exp.JSONArray, "expressions", expressions)
}

// _parse_oracle_json_arrayagg
func oracleParseOracleJSONArrayagg(p *Parser) *exp.Expression {
	this := p.parseFormatJSON(p.parseBitwise())
	order := p.parseOrder(nil, false)
	return oracleParseJSONArray(p, exp.JSONArrayAgg, "this", anyOrNil(this), "order", anyOrNil(order))
}

// _parse_hint_args
func oracleParseHintArgs(p *Parser) []*exp.Expression {
	var args []*exp.Expression
	result := p.parseVar(false, nil, false)

	for result != nil {
		args = append(args, result)
		result = p.parseVar(false, nil, false)
	}

	return args
}

// _parse_query_restrictions
func oracleParseQueryRestrictions(p *Parser) *exp.Expression {
	kind := p.parseVarFromOptions(oracleQueryRestrictions, false)

	if kind == nil {
		return nil
	}

	var expression *exp.Expression
	if p.match(tokens.CONSTRAINT) {
		expression = p.parseField(false, nil, false)
	}

	return p.expr(exp.New(exp.QueryOption, "this", kind, "expression", anyOrNil(expression)))
}

// _parse_json_exists
func oracleParseJSONExists(p *Parser) *exp.Expression {
	this := p.parseFormatJSON(p.parseBitwise())
	p.match(tokens.COMMA)
	path := p.toJSONPath(p.parseBitwise())
	var passing []*exp.Expression
	if p.matchTextSeq("PASSING") {
		passing = p.parseCSV(func(pp *Parser) *exp.Expression {
			return pp.parseAlias(pp.parseBitwise())
		})
	}
	return p.expr(exp.New(exp.JSONExists,
		"this", anyOrNil(this),
		"path", anyOrNil(path),
		"passing", exp.ToList(passing),
		"on_condition", anyOrNil(p.mysqlParseOnCondition()),
	))
}

func init() {
	RegisterDialect("oracle", &Overrides{
		// FUNCTIONS
		Functions: map[string]func(p *Parser, args []any) *exp.Expression{
			"NVL": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Coalesce,
					"this", seqGetA(args, 0),
					"expressions", sliceFrom(args, 1),
					"is_nvl", true,
				)
			},
			"SQUARE": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Pow, "this", seqGetA(args, 0), "expression", literalNumber("2"))
			},
			"TO_CHAR":      buildTimetostrOrTochar,
			"TO_TIMESTAMP": oracleBuildToTimestamp,
			"TO_DATE":      buildFormattedTime(exp.StrToDate, "", nil),
			"TRUNC": func(p *Parser, args []any) *exp.Expression {
				return buildTrunc(p, args, false, "DD", true, false)
			},
		},

		// NO_PAREN_FUNCTION_PARSERS
		NoParenFunctionParsers: map[string]func(p *Parser) *exp.Expression{
			"NEXT": func(p *Parser) *exp.Expression { return p.tsqlParseNextValueFor() },
			"PRIOR": func(p *Parser) *exp.Expression {
				return p.expr(exp.New(exp.Prior, "this", anyOrNil(p.parseBitwise())))
			},
			"SYSDATE": func(p *Parser) *exp.Expression {
				return p.expr(exp.New(exp.CurrentTimestamp, "sysdate", true))
			},
			"DBMS_RANDOM": oracleParseDbmsRandom,
		},

		// FUNCTION_PARSERS
		FunctionParsers: map[string]func(p *Parser) *exp.Expression{
			"JSON_ARRAY":    oracleParseOracleJSONArray,
			"JSON_ARRAYAGG": oracleParseOracleJSONArrayagg,
			"JSON_EXISTS":   oracleParseJSONExists,
			"LISTAGG":       (*Parser).parseStringAgg,
			"TO_NUMBER":     oracleParseToNumber,
		},

		// PROPERTY_PARSERS
		PropertyParsers: map[string]func(p *Parser) any{
			"GLOBAL": func(p *Parser) any {
				if !p.matchTextSeq("TEMPORARY") {
					return nil
				}
				return p.expr(exp.New(exp.TemporaryProperty, "this", "GLOBAL"))
			},
			"PRIVATE": func(p *Parser) any {
				if !p.matchTextSeq("TEMPORARY") {
					return nil
				}
				return p.expr(exp.New(exp.TemporaryProperty, "this", "PRIVATE"))
			},
			"FORCE": func(p *Parser) any {
				return p.expr(exp.New(exp.ForceProperty))
			},
		},

		// QUERY_MODIFIER_PARSERS
		QueryModifierParsers: map[tokens.TokenType]func(p *Parser) (string, any){
			tokens.ORDER_SIBLINGS_BY: func(p *Parser) (string, any) {
				return "order", anyOrNil(p.parseOrder(nil, false))
			},
			tokens.WITH: func(p *Parser) (string, any) {
				return "options", []any{anyOrNil(oracleParseQueryRestrictions(p))}
			},
		},

		// TYPE_LITERAL_PARSERS
		TypeLiteralParsers: map[exp.DType]func(p *Parser, this *exp.Expression, dataType *exp.Expression) *exp.Expression{
			exp.DTypeDATE: func(p *Parser, this *exp.Expression, _ *exp.Expression) *exp.Expression {
				return p.expr(exp.New(exp.DateStrToDate, "this", this))
			},
			// https://docs.oracle.com/en/database/oracle/oracle-database/19/refrn/NLS_TIMESTAMP_FORMAT.html
			exp.DTypeTIMESTAMP: func(p *Parser, this *exp.Expression, _ *exp.Expression) *exp.Expression {
				return exp.New(exp.StrToTime,
					"this", this,
					"format", dlhFormatTime(p.flags, `"%Y-%m-%d %H:%M:%S.%f"`),
				)
			},
		},

		// _parse_hint_function_call
		ParseHintFunctionCall: func(p *Parser) *exp.Expression {
			if !p.curr.Valid() || !p.next.Valid() || p.next.Type != tokens.L_PAREN {
				return nil
			}

			name := p.curr.Text

			p.advance(2)
			args := oracleParseHintArgs(p)
			this := p.expr(exp.New(exp.Anonymous, "this", name, "expressions", exp.ToList(args)))
			p.matchRParenExpr(this)
			return this
		},

		// _parse_into
		// https://docs.oracle.com/en/database/oracle/oracle-database/19/lnpls/SELECT-INTO-statement.html
		ParseInto: func(p *Parser) *exp.Expression {
			bulkCollect := p.match(tokens.BULK_COLLECT_INTO)
			if !bulkCollect && !p.match(tokens.INTO) {
				return nil
			}

			index := p.index

			expressions := p.parseExpressionList()
			if len(expressions) == 1 {
				p.retreat(index)
				p.match(tokens.TABLE)
				return p.expr(exp.New(exp.Into,
					"this", anyOrNil(p.parseTable(true, false, nil, false, false, false, false)),
					"bulk_collect", bulkCollect,
				))
			}

			return p.expr(exp.New(exp.Into, "bulk_collect", bulkCollect, "expressions", exp.ToList(expressions)))
		},

		// _parse_connect_with_prior
		ParseConnectWithPrior: func(p *Parser) *exp.Expression {
			return p.parseAssignment()
		},

		// _parse_column_ops
		ParseColumnOps: func(p *Parser, this *exp.Expression) *exp.Expression {
			this = p.parseColumnOpsBase(this)

			if this == nil {
				return this
			}

			index := p.index

			// https://docs.oracle.com/en/database/oracle/oracle-database/26/sqlrf/Interval-Exprs.html
			intervalSpan := p.tryParse(func() *exp.Expression {
				return p.parseIntervalSpan(this)
			}, false)
			if intervalSpan != nil {
				if unit := intervalSpan.GetExpr("unit"); unit != nil && unit.Is(exp.IntervalSpan) {
					return intervalSpan
				}
			}

			p.retreat(index)
			return this
		},

		// _parse_insert_table
		//
		// Oracle does not use AS for INSERT INTO alias
		// https://docs.oracle.com/en/database/oracle/oracle-database/18/sqlrf/INSERT.html
		// Parse table parts without schema to avoid parsing the alias with its columns
		ParseInsertTable: func(p *Parser) *exp.Expression {
			this := p.parseTableParts(true, false, false, false)

			if this != nil && this.Is(exp.Table) {
				aliasName := p.parseIdVar(false, nil)
				if aliasName != nil {
					this.Set("alias", exp.New(exp.TableAlias, "this", aliasName))
				}

				this.Set("partition", anyOrNil(p.parsePartition()))

				// Now parse the schema (column list) if present
				return p.parseSchema(this)
			}

			return this
		},
	})
}
