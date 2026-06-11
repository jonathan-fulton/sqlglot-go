// Port of sqlglot/parsers/postgres.py (PostgresParser overrides). Only
// functions/lambdas are ported; all class-level data lives in the generated
// settings tables.

package parser

import (
	"github.com/jonathanfulton/sqlglot-go/exp"
	"github.com/jonathanfulton/sqlglot-go/tokens"
)

// exp.to_interval (expressions/builders.py): builds an Interval from a string
// like '1 day' by parsing "INTERVAL {interval}" with the base dialect.
func postgresToInterval(interval string) *exp.Expression {
	sql := "INTERVAL " + interval
	rawTokens, err := tokens.NewTokenizer(tokens.SettingsFor("")).Tokenize(sql)
	if err != nil {
		raiseParseError(newParseError("Invalid interval string."))
	}
	p, perr := New("")
	if perr != nil {
		raiseParseError(newParseError("Invalid interval string."))
	}
	expressions, err := p.Parse(rawTokens, sql)
	if err != nil || len(expressions) == 0 || !expressions[0].Is(exp.Interval) {
		raiseParseError(newParseError("Invalid interval string."))
	}
	return expressions[0]
}

// _build_generate_series
func postgresBuildGenerateSeries(p *Parser, args []any) *exp.Expression {
	// The goal is to convert step values like '1 day' or INTERVAL '1 day' into INTERVAL '1' day
	// Note: postgres allows calls with just two arguments -- the "step" argument defaults to 1
	step := asExpr(seqGetA(args, 2))
	if step != nil {
		if step.IsString() {
			args[2] = postgresToInterval(step.GetString("this"))
		} else if step.Is(exp.Interval) && !truthy(step.Get("unit")) {
			args[2] = postgresToInterval(step.This().GetString("this"))
		}
	}

	return exp.FromArgList(exp.ExplodingGenerateSeries, args)
}

// _build_to_timestamp
func postgresBuildToTimestamp(p *Parser, args []any) *exp.Expression {
	// TO_TIMESTAMP accepts either a single double argument or (text, text)
	if len(args) == 1 {
		// https://www.postgresql.org/docs/current/functions-datetime.html#FUNCTIONS-DATETIME-TABLE
		return exp.FromArgList(exp.UnixToTime, args)
	}

	// https://www.postgresql.org/docs/current/functions-formatting.html
	return buildFormattedTime(exp.StrToTime, "", nil)(p, args)
}

// _build_regexp_replace
func postgresBuildRegexpReplace(p *Parser, args []any) *exp.Expression {
	// The signature of REGEXP_REPLACE is:
	// regexp_replace(source, pattern, replacement [, start [, N ]] [, flags ])
	//
	// Any one of `start`, `N` and `flags` can be column references, meaning that
	// unless we can statically see that the last argument is a non-integer string
	// (eg. not '0'), then it's not possible to construct the correct AST
	var regexpReplace *exp.Expression
	if len(args) > 3 {
		last := asExpr(args[len(args)-1])
		if !dlhIsInt(last.Name()) {
			// Python annotates `last` with optimizer.annotate_types here (not
			// ported); literal/cast-only behavior via dlhExprType.
			if dlhTextTypes[dlhExprType(last)] {
				regexpReplace = exp.FromArgList(exp.RegexpReplace, args[:len(args)-1])
				regexpReplace.Set("modifiers", last)
			}
		}
	}

	if regexpReplace == nil {
		regexpReplace = exp.FromArgList(exp.RegexpReplace, args)
	}
	regexpReplace.Set("single_replace", true)
	return regexpReplace
}

// _build_levenshtein_less_equal
func postgresBuildLevenshteinLessEqual(p *Parser, args []any) *exp.Expression {
	// Postgres has two signatures for levenshtein_less_equal function, but in both cases
	// max_dist is the last argument
	// levenshtein_less_equal(source, target, ins_cost, del_cost, sub_cost, max_d)
	// levenshtein_less_equal(source, target, max_d)
	maxDist := args[len(args)-1]
	args = args[:len(args)-1]

	return exp.New(exp.Levenshtein,
		"this", seqGetA(args, 0),
		"expression", seqGetA(args, 1),
		"ins_cost", seqGetA(args, 2),
		"del_cost", seqGetA(args, 3),
		"sub_cost", seqGetA(args, 4),
		"max_dist", maxDist,
	)
}

// ARG_MODE_TOKENS
var postgresArgModeTokens = map[tokens.TokenType]bool{
	tokens.IN: true, tokens.OUT: true, tokens.INOUT: true, tokens.VARIADIC: true,
}

// _parse_parameter_mode: parse PostgreSQL function parameter mode (IN, OUT,
// INOUT, VARIADIC). Returns the mode token type and whether one was found.
func postgresParseParameterMode(p *Parser) (tokens.TokenType, bool) {
	if !p.matchSetNA(postgresArgModeTokens) || !p.next.Valid() {
		return 0, false
	}

	modeToken := p.curr

	// Check Pattern 1: MODE TYPE
	// Try parsing next token as a built-in type (not UDT)
	// If successful, the keyword is an identifier, not a mode
	isFollowedByBuiltinType := p.tryParse(func() *exp.Expression {
		p.advance(1)
		return p.parseTypes(false, false, false, false)
	}, true)
	if isFollowedByBuiltinType != nil {
		return 0, false // Pattern: "out INT" -> out is parameter name
	}

	// Check Pattern 2: MODE NAME TYPE
	// If next token is an identifier, check if there's a type after it
	// The type can be built-in or user-defined (allow_identifiers=True)
	if !p.settings.IdVarTokens[p.next.Type] {
		return 0, false
	}

	isFollowedByAnyType := p.tryParse(func() *exp.Expression {
		p.advance(2)
		return p.parseTypes(false, false, true, false)
	}, true)

	if isFollowedByAnyType != nil {
		return modeToken.Type, true // Pattern: "OUT x INT" -> OUT is mode
	}

	return 0, false
}

// _create_mode_constraint
func postgresCreateModeConstraint(p *Parser, paramMode tokens.TokenType) *exp.Expression {
	return p.expr(exp.New(exp.InOutColumnConstraint,
		"input_", paramMode == tokens.IN || paramMode == tokens.INOUT,
		"output", paramMode == tokens.OUT || paramMode == tokens.INOUT,
		"variadic", paramMode == tokens.VARIADIC,
	))
}

// _parse_function_parameter
func postgresParseFunctionParameter(p *Parser) *exp.Expression {
	paramMode, hasMode := postgresParseParameterMode(p)

	if hasMode {
		p.advance(1)
	}

	// Parse parameter name and type
	paramName := p.parseIdVar(true, nil)
	columnDef := p.parseColumnDef(paramName, false)

	// Attach mode as constraint
	if hasMode && columnDef != nil {
		constraint := postgresCreateModeConstraint(p, paramMode)
		if !truthy(columnDef.Get("constraints")) {
			columnDef.Set("constraints", []any{})
		}
		constraints := columnDef.GetList("constraints")
		columnDef.Set("constraints", append([]any{constraint}, constraints...))
	}

	return columnDef
}

// _parse_query_parameter
func postgresParseQueryParameter(p *Parser) *exp.Expression {
	var this *exp.Expression
	if p.matchNA(tokens.L_PAREN) {
		this = p.parseWrapped(func(pp *Parser) *exp.Expression {
			return pp.parseIdVar(true, nil)
		}, false)
	}
	p.matchTextSeq("S")
	return p.expr(exp.New(exp.Placeholder, "this", anyOrNil(this)))
}

// _parse_date_part
func postgresParseDatePart(p *Parser) *exp.Expression {
	part := p.parseType(true, false)
	p.match(tokens.COMMA)
	value := p.parseBitwise()

	if part != nil && part.Is(exp.Column, exp.Literal) {
		part = exp.NewVar(part.Name())
	}

	return p.expr(exp.New(exp.Extract, "this", part, "expression", value))
}

// _parse_jsonb_exists
func postgresParseJsonbExists(p *Parser) *exp.Expression {
	this := p.parseBitwise()
	var path any = false
	if p.match(tokens.COMMA) {
		path = anyOrNil(p.toJSONPath(p.parseBitwise()))
	}
	return p.expr(exp.New(exp.JSONBExists, "this", this, "path", path))
}

func init() {
	RegisterDialect("postgres", &Overrides{
		// PROPERTY_PARSERS
		PropertyParsers: map[string]func(p *Parser) *exp.Expression{
			"SET": func(p *Parser) *exp.Expression {
				return p.expr(exp.New(exp.SetConfigProperty, "this", p.parseSetFull(false, false)))
			},
		},

		// PLACEHOLDER_PARSERS
		PlaceholderParsers: map[tokens.TokenType]func(p *Parser) *exp.Expression{
			tokens.PLACEHOLDER: func(p *Parser) *exp.Expression {
				return p.expr(exp.New(exp.Placeholder, "jdbc", true))
			},
			tokens.MOD: postgresParseQueryParameter,
		},

		// FUNCTIONS
		Functions: map[string]func(p *Parser, args []any) *exp.Expression{
			"ARRAY_PREPEND": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.ArrayPrepend, "this", seqGetA(args, 1), "expression", seqGetA(args, 0))
			},
			"BIT_AND": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.BitwiseAndAgg, args)
			},
			"BIT_OR": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.BitwiseOrAgg, args)
			},
			"BIT_XOR": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.BitwiseXorAgg, args)
			},
			"VERSION": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.CurrentVersion, args)
			},
			"DATE_TRUNC": buildTimestampTrunc,
			"DIV": func(p *Parser, args []any) *exp.Expression {
				// exp.cast(binary_from_function(exp.IntDiv)(args), exp.DType.DECIMAL)
				dataType := exp.New(exp.DataType, "this", exp.DTypeDECIMAL)
				cast := exp.New(exp.Cast, "this", binaryFromFunction(exp.IntDiv)(p, args), "to", dataType)
				cast.SetType(dataType)
				return cast
			},
			"GENERATE_SERIES": postgresBuildGenerateSeries,
			"GET_BIT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Getbit, "this", seqGetA(args, 0), "expression", seqGetA(args, 1), "zero_is_msb", true)
			},
			"JSON_EXTRACT_PATH":      buildJSONExtractPath(exp.JSONExtract, true, false, nil),
			"JSON_EXTRACT_PATH_TEXT": buildJSONExtractPath(exp.JSONExtractScalar, true, false, nil),
			"LENGTH": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Length, "this", seqGetA(args, 0), "encoding", seqGetA(args, 1))
			},
			"MAKE_TIME": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.TimeFromParts, args)
			},
			"MAKE_TIMESTAMP": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.TimestampFromParts, args)
			},
			"NOW": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.CurrentTimestamp, args)
			},
			"REGEXP_REPLACE": postgresBuildRegexpReplace,
			"TO_CHAR":        buildFormattedTime(exp.TimeToStr, "", nil),
			"TO_DATE":        buildFormattedTime(exp.StrToDate, "", nil),
			"TO_TIMESTAMP":   postgresBuildToTimestamp,
			"UNNEST": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.Explode, args)
			},
			"SHA256": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.SHA2, "this", seqGetA(args, 0), "length", literalNumber("256"))
			},
			"SHA384": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.SHA2, "this", seqGetA(args, 0), "length", literalNumber("384"))
			},
			"SHA512": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.SHA2, "this", seqGetA(args, 0), "length", literalNumber("512"))
			},
			"LEVENSHTEIN_LESS_EQUAL": postgresBuildLevenshteinLessEqual,
			"JSON_OBJECT_AGG": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.JSONObjectAgg, "expressions", args)
			},
			"JSONB_OBJECT_AGG": func(p *Parser, args []any) *exp.Expression {
				return exp.FromArgList(exp.JSONBObjectAgg, args)
			},
			"WIDTH_BUCKET": func(p *Parser, args []any) *exp.Expression {
				if len(args) == 2 {
					return exp.New(exp.WidthBucket, "this", seqGetA(args, 0), "threshold", seqGetA(args, 1))
				}
				return exp.FromArgList(exp.WidthBucket, args)
			},
		},

		// NO_PAREN_FUNCTION_PARSERS
		NoParenFunctionParsers: map[string]func(p *Parser) *exp.Expression{
			"VARIADIC": func(p *Parser) *exp.Expression {
				return p.expr(exp.New(exp.Variadic, "this", p.parseBitwise()))
			},
		},

		// FUNCTION_PARSERS
		FunctionParsers: map[string]func(p *Parser) *exp.Expression{
			"DATE_PART": postgresParseDatePart,
			"JSON_AGG": func(p *Parser) *exp.Expression {
				return p.expr(exp.New(exp.JSONArrayAgg, "this", p.parseLambda(false), "order", p.parseOrder(nil, false)))
			},
			"JSONB_EXISTS": postgresParseJsonbExists,
		},

		// RANGE_PARSERS
		RangeParsers: map[tokens.TokenType]func(p *Parser, this *exp.Expression) *exp.Expression{
			tokens.DAMP: func(p *Parser, this *exp.Expression) *exp.Expression {
				return p.binaryRange(exp.ArrayOverlaps, this, false)
			},
			tokens.DAT: func(p *Parser, this *exp.Expression) *exp.Expression {
				return p.expr(exp.New(exp.MatchAgainst, "this", p.parseBitwise(), "expressions", []any{this}))
			},
		},

		// STATEMENT_PARSERS
		StatementParsers: map[tokens.TokenType]func(p *Parser) *exp.Expression{
			tokens.END: func(p *Parser) *exp.Expression {
				return p.parseCommitOrRollback()
			},
		},

		// UNARY_PARSERS
		UnaryParsers: map[tokens.TokenType]func(p *Parser) *exp.Expression{
			// The `~` token is remapped from TILDE to RLIKE in Postgres due to the binary REGEXP LIKE operator
			tokens.RLIKE: func(p *Parser) *exp.Expression {
				return p.expr(exp.New(exp.BitwiseNot, "this", p.parseUnary()))
			},
		},

		// COLUMN_OPERATORS (JSON_ARROWS_REQUIRE_JSON_TYPE = True)
		ColumnOperators: map[tokens.TokenType]func(p *Parser, this, field *exp.Expression) *exp.Expression{
			tokens.ARROW: func(p *Parser, this, path *exp.Expression) *exp.Expression {
				return p.validateExpression(
					buildJSONExtractPath(exp.JSONExtract, true, true, nil)(p, []any{this, path}), nil)
			},
			tokens.DARROW: func(p *Parser, this, path *exp.Expression) *exp.Expression {
				return p.validateExpression(
					buildJSONExtractPath(exp.JSONExtractScalar, true, true, nil)(p, []any{this, path}), nil)
			},
		},

		// _parse_function_parameter
		ParseFunctionParameter: postgresParseFunctionParameter,

		// _parse_unique_key
		ParseUniqueKey: func(p *Parser) *exp.Expression {
			return nil
		},

		// _parse_generated_as_identity
		ParseGeneratedAsIdentity: func(p *Parser) *exp.Expression {
			this := p.parseGeneratedAsIdentityBase()

			if p.matchTextSeq("STORED") {
				this = p.expr(exp.New(exp.ComputedColumnConstraint, "this", this.Expr()))
			}

			return this
		},

		// _parse_user_defined_type
		ParseUserDefinedType: func(p *Parser, identifier *exp.Expression) *exp.Expression {
			udtType := identifier

			for p.match(tokens.DOT) {
				part := p.parseIdVar(true, nil)
				if part != nil {
					udtType = exp.New(exp.Dot, "this", udtType, "expression", part)
				}
			}

			// exp.DataType.build(udt_type, udt=True)
			return exp.New(exp.DataType, "this", exp.DTypeUSERDEFINED, "kind", udtType)
		},
	})
}
