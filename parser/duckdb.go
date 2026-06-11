// Port of sqlglot/parsers/duckdb.py (DuckDBParser) plus the Dialect-level
// method overrides from sqlglot/dialects/duckdb.py. All class-level data
// (token sets, FUNCTIONS keys, ...) is generated in settings_gen.go; only the
// functions/lambdas/method overrides live here.

package parser

import (
	"strings"

	"github.com/jonathanfulton/sqlglot-go/exp"
	"github.com/jonathanfulton/sqlglot-go/generator"
	"github.com/jonathanfulton/sqlglot-go/tokens"
)

// _build_sort_array_desc
func duckdbBuildSortArrayDesc(p *Parser, args []any) *exp.Expression {
	return exp.New(exp.SortArray, "this", seqGetA(args, 0), "asc", exp.NewFalse())
}

// _build_array_prepend
func duckdbBuildArrayPrepend(p *Parser, args []any) *exp.Expression {
	return exp.New(exp.ArrayPrepend, "this", seqGetA(args, 1), "expression", seqGetA(args, 0))
}

// _build_date_diff
func duckdbBuildDateDiff(p *Parser, args []any) *exp.Expression {
	return exp.New(exp.DateDiff, "this", seqGetA(args, 2), "expression", seqGetA(args, 1), "unit", seqGetA(args, 0))
}

// _build_generate_series
func duckdbBuildGenerateSeries(endExclusive bool) func(p *Parser, args []any) *exp.Expression {
	return func(p *Parser, args []any) *exp.Expression {
		// Check https://duckdb.org/docs/sql/functions/nested.html#range-functions
		if len(args) == 1 {
			// DuckDB uses 0 as a default for the series' start when it's omitted
			args = append([]any{literalNumber("0")}, args...)
		}

		genSeries := exp.FromArgList(exp.GenerateSeries, args)
		genSeries.Set("is_end_exclusive", endExclusive)

		return genSeries
	}
}

// _build_make_timestamp
func duckdbBuildMakeTimestamp(p *Parser, args []any) *exp.Expression {
	if len(args) == 1 {
		// exp.UnixToTime.MICROS
		return exp.New(exp.UnixToTime, "this", seqGetA(args, 0), "scale", literalNumber("6"))
	}

	return exp.New(exp.TimestampFromParts,
		"year", seqGetA(args, 0),
		"month", seqGetA(args, 1),
		"day", seqGetA(args, 2),
		"hour", seqGetA(args, 3),
		"min", seqGetA(args, 4),
		"sec", seqGetA(args, 5),
	)
}

// _convert_text_type
func duckdbConvertTextType(dtype *exp.Expression) *exp.Expression {
	dtype.Set("expressions", nil)
	return dtype
}

func init() {
	intPtr := func(n int) *int { return &n }

	RegisterDialect("duckdb", &Overrides{
		Functions: map[string]func(p *Parser, args []any) *exp.Expression{
			"ANY_VALUE": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.IgnoreNulls, "this", exp.FromArgList(exp.AnyValue, args))
			},
			"ARRAY_PREPEND":      duckdbBuildArrayPrepend,
			"ARRAY_REVERSE_SORT": duckdbBuildSortArrayDesc,
			"ARRAY_INTERSECT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.ArrayIntersect, "expressions", args)
			},
			"DATEDIFF":   duckdbBuildDateDiff,
			"DATE_DIFF":  duckdbBuildDateDiff,
			"DATE_TRUNC": dateTruncToTime,
			"DATETRUNC":  dateTruncToTime,
			"DECODE": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Decode, "this", seqGetA(args, 0), "charset", literalString("utf-8"))
			},
			"ENCODE": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Encode, "this", seqGetA(args, 0), "charset", literalString("utf-8"))
			},
			"EPOCH_MS": func(p *Parser, args []any) *exp.Expression {
				// exp.UnixToTime.MILLIS
				return exp.New(exp.UnixToTime, "this", seqGetA(args, 0), "scale", literalNumber("3"))
			},
			"GENERATE_SERIES": duckdbBuildGenerateSeries(false),
			"GET_BIT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Getbit, "this", seqGetA(args, 0), "expression", seqGetA(args, 1), "zero_is_msb", true)
			},
			"JSON_ARRAY": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.JSONArray, "expressions", args)
			},
			"JSON_EXTRACT_PATH": func(p *Parser, args []any) *exp.Expression {
				return p.buildExtractJSONWithPath(exp.JSONExtract, args)
			},
			"JSON_EXTRACT_STRING": func(p *Parser, args []any) *exp.Expression {
				return p.buildExtractJSONWithPath(exp.JSONExtractScalar, args)
			},
			"LIST_CONCAT": func(p *Parser, args []any) *exp.Expression {
				return p.buildArrayConcat(args)
			},
			"LIST_PREPEND":      duckdbBuildArrayPrepend,
			"LIST_REVERSE_SORT": duckdbBuildSortArrayDesc,
			"LIST_VALUE": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Array, "expressions", args)
			},
			"MAKE_TIMESTAMP":     duckdbBuildMakeTimestamp,
			"RANGE":              duckdbBuildGenerateSeries(true),
			"REGEXP_EXTRACT":     buildRegexpExtract(exp.RegexpExtract),
			"REGEXP_EXTRACT_ALL": buildRegexpExtract(exp.RegexpExtractAll),
			"REGEXP_REPLACE": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.RegexpReplace,
					"this", seqGetA(args, 0),
					"expression", seqGetA(args, 1),
					"replacement", seqGetA(args, 2),
					"modifiers", seqGetA(args, 3),
					"single_replace", true,
				)
			},
			"SHA256": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.SHA2, "this", seqGetA(args, 0), "length", literalNumber("256"))
			},
			"STRFTIME": buildFormattedTime(exp.TimeToStr, "", nil),
			"STRPTIME": buildFormattedTime(exp.StrToTime, "", nil),
			"XOR":      binaryFromFunction(exp.BitwiseXor),
		},

		RangeParsers: map[tokens.TokenType]func(p *Parser, this *exp.Expression) *exp.Expression{
			tokens.DAMP: func(p *Parser, this *exp.Expression) *exp.Expression {
				return p.binaryRange(exp.ArrayOverlaps, this, false)
			},
			tokens.CARET_AT: func(p *Parser, this *exp.Expression) *exp.Expression {
				return p.binaryRange(exp.StartsWith, this, false)
			},
			tokens.TILDE: func(p *Parser, this *exp.Expression) *exp.Expression {
				return p.binaryRange(exp.RegexpFullMatch, this, false)
			},
		},

		FunctionParsers: map[string]func(p *Parser) *exp.Expression{
			"GROUP_CONCAT": func(p *Parser) *exp.Expression { return p.parseStringAgg() },
			"LISTAGG":      func(p *Parser) *exp.Expression { return p.parseStringAgg() },
			"STRINGAGG":    func(p *Parser) *exp.Expression { return p.parseStringAgg() },
		},

		NoParenFunctionParsers: map[string]func(p *Parser) *exp.Expression{
			"MAP": func(p *Parser) *exp.Expression { return duckdbParseMap(p) },
			"@": func(p *Parser) *exp.Expression {
				return exp.New(exp.Abs, "this", p.parseBitwise())
			},
		},

		PlaceholderParsers: map[tokens.TokenType]func(p *Parser) *exp.Expression{
			tokens.PARAMETER: func(p *Parser) *exp.Expression {
				if p.match(tokens.NUMBER) || p.matchSet(p.settings.IdVarTokens) {
					return p.expr(exp.New(exp.Placeholder, "this", p.prev.Text))
				}
				return nil
			},
		},

		TypeConverters: map[exp.DType]func(p *Parser, dataType *exp.Expression) *exp.Expression{
			// https://duckdb.org/docs/sql/data_types/numeric
			exp.DTypeDECIMAL: func(p *Parser, dataType *exp.Expression) *exp.Expression {
				return buildDefaultDecimalType(intPtr(18), intPtr(3))(dataType)
			},
			// https://duckdb.org/docs/sql/data_types/text
			exp.DTypeTEXT: func(p *Parser, dataType *exp.Expression) *exp.Expression {
				return duckdbConvertTextType(dataType)
			},
		},

		StatementParsers: map[tokens.TokenType]func(p *Parser) *exp.Expression{
			tokens.ATTACH: func(p *Parser) *exp.Expression { return duckdbParseAttachDetach(p, true) },
			tokens.DETACH: func(p *Parser) *exp.Expression { return duckdbParseAttachDetach(p, false) },
			tokens.FORCE:  func(p *Parser) *exp.Expression { return duckdbParseForce(p) },
			tokens.INSTALL: func(p *Parser) *exp.Expression {
				return duckdbParseInstall(p, false)
			},
			tokens.SHOW: func(p *Parser) *exp.Expression { return duckdbParseShow(p) },
		},

		SetParsers: map[string]func(p *Parser) *exp.Expression{
			"VARIABLE": func(p *Parser) *exp.Expression {
				return p.parseSetItemAssignment("VARIABLE")
			},
		},

		ShowParsers: map[string]func(p *Parser) *exp.Expression{
			"TABLES":     func(p *Parser) *exp.Expression { return duckdbParseShowDuckdb(p, "TABLES") },
			"ALL TABLES": func(p *Parser) *exp.Expression { return duckdbParseShowDuckdb(p, "ALL TABLES") },
		},

		// Dialect.to_json_path (dialects/duckdb.py)
		ToJSONPath: func(p *Parser, path *exp.Expression) *exp.Expression {
			if path.Is(exp.Literal) {
				// DuckDB also supports the JSON pointer syntax, where every path starts with a `/`.
				// Additionally, it allows accessing the back of lists using the `[#-i]` syntax.
				// This check ensures we'll avoid trying to parse these as JSON paths, which can
				// either result in a noisy warning or in an invalid representation of the path.
				pathText := path.Name()
				if strings.HasPrefix(pathText, "/") || strings.Contains(pathText, "[#") {
					return path
				}
			}

			return p.toJSONPathBase(path)
		},

		// _parse_function_properties
		ParseFunctionProperties: func(p *Parser) *exp.Expression {
			if p.match(tokens.TABLE) {
				return p.expr(exp.New(exp.Properties,
					"expressions", []any{
						p.expr(exp.New(exp.ReturnsProperty,
							"this", exp.New(exp.Schema, "this", exp.NewVar("TABLE")),
							"is_table", true,
						)),
					},
				))
			}
			return p.parseFunctionPropertiesBase()
		},

		// _parse_lambda
		ParseLambda: func(p *Parser, alias bool) *exp.Expression {
			index := p.index
			if !p.matchTextSeq("LAMBDA") {
				return p.parseLambdaBase(alias)
			}

			expressions := p.parseCSV((*Parser).parseLambdaArg)
			if !p.match(tokens.COLON) {
				p.retreat(index)
				return nil
			}

			this := p.replaceLambda(p.parseAssignment(), expressions)
			return p.expr(exp.New(exp.Lambda, "this", this, "expressions", exp.ToList(expressions), "colon", true))
		},

		// _parse_expression
		ParseExpression: func(p *Parser) *exp.Expression {
			// DuckDB supports prefix aliases, e.g. foo: 1
			if p.next.Type == tokens.COLON {
				alias := p.parseIdVar(true, p.settings.AliasTokens)
				p.match(tokens.COLON)
				comments := p.prevComments

				this := p.parseAssignment()
				if this != nil {
					// Moves the comment next to the alias in `alias: expr /* comment */`
					comments = append(comments, this.PopComments()...)
				}

				return p.expression(exp.New(exp.Alias, "this", this, "alias", alias), nil, comments)
			}

			return p.parseExpressionBase()
		},

		// _parse_table
		ParseTable: func(p *Parser, schema, joins bool, aliasTokens map[tokens.TokenType]bool, parseBracket, isDBReference, parsePartition, consumePipe bool) *exp.Expression {
			// DuckDB supports prefix aliases, e.g. FROM foo: bar
			var alias *exp.Expression
			var comments []string
			if p.next.Type == tokens.COLON {
				tableAliasTokens := aliasTokens
				if tableAliasTokens == nil {
					tableAliasTokens = p.settings.TableAliasTokens
				}
				alias = p.parseTableAlias(tableAliasTokens)
				p.match(tokens.COLON)
				comments = p.prevComments
			}

			table := p.parseTableBase(schema, joins, aliasTokens, parseBracket, isDBReference, parsePartition, false)
			if table != nil && alias.Is(exp.TableAlias) {
				// Moves the comment next to the alias in `alias: table /* comment */`
				comments = append(comments, table.PopComments()...)
				aliasComments := alias.PopComments()
				alias.AddComments(append(aliasComments, comments...), false)
				table.Set("alias", alias)
			}

			return table
		},

		// _parse_table_sample
		ParseTableSample: func(p *Parser, asModifier bool) *exp.Expression {
			// https://duckdb.org/docs/sql/samples.html
			sample := p.parseTableSampleBase(asModifier)
			if sample != nil && !truthy(sample.Get("method")) {
				if truthy(sample.Get("size")) {
					sample.Set("method", exp.NewVar("RESERVOIR"))
				} else {
					sample.Set("method", exp.NewVar("SYSTEM"))
				}
			}

			return sample
		},

		// _parse_bracket: Python sets returns_list_for_maps when
		// dialect.version < (1, 2); dialect version settings are not supported
		// in the Go port (the default version compares >= (1, 2)), so this
		// reduces to the base behavior.
		ParseBracket: func(p *Parser, this *exp.Expression) *exp.Expression {
			return p.parseBracketBase(this)
		},

		// _parse_struct_types
		ParseStructTypes: func(p *Parser, typeRequired bool) *exp.Expression {
			return p.parseFieldDef()
		},

		// _pivot_column_names
		PivotColumnNames: func(p *Parser, aggregations []*exp.Expression) []string {
			if len(aggregations) == 1 {
				return p.pivotColumnNamesBase(aggregations)
			}
			return duckdbPivotColumnNames(aggregations, "duckdb")
		},

		// _parse_primary
		ParsePrimary: func(p *Parser) *exp.Expression {
			if p.matchPair(tokens.HASH, tokens.NUMBER) {
				return exp.New(exp.PositionalColumn, "this", literalNumber(p.prev.Text))
			}

			return p.parsePrimaryBase()
		},
	})
}

// _parse_map
func duckdbParseMap(p *Parser) *exp.Expression {
	if p.matchNA(tokens.L_BRACE) {
		return p.expr(exp.New(exp.ToMap, "this", p.parseBracket(nil)))
	}

	args := p.parseWrappedCSV((*Parser).parseAssignment, tokens.COMMA, false)
	return p.expr(exp.New(exp.Map, "keys", seqGet(args, 0), "values", seqGet(args, 1)))
}

// _parse_attach_detach
func duckdbParseAttachDetach(p *Parser, isAttach bool) *exp.Expression {
	parseAttachOption := func(pp *Parser) *exp.Expression {
		return pp.expr(exp.New(exp.AttachOption,
			"this", pp.parseVar(true, nil, false),
			"expression", pp.parseField(true, nil, false),
		))
	}

	p.match(tokens.DATABASE)
	exists := p.parseExists(isAttach)
	this := p.parseAliasInternal(p.parsePrimaryOrVar(), true)

	var expressions any
	if p.matchNA(tokens.L_PAREN) {
		expressions = exp.ToList(p.parseWrappedCSV(parseAttachOption, tokens.COMMA, false))
	}

	if isAttach {
		return p.expr(exp.New(exp.Attach, "this", this, "exists", exists, "expressions", expressions))
	}
	return p.expr(exp.New(exp.Detach, "this", this, "exists", exists))
}

// _parse_show (base parser method; dispatches SHOW_PARSERS or falls back to
// a command, like parser.py's _find_parser-based _parse_show)
func duckdbParseShow(p *Parser) *exp.Expression {
	key := p.findParserKey(newWordTrie(p.settings.ShowParsersKeys))
	if key != "" {
		if p.over != nil && p.over.ShowParsers != nil {
			if f, ok := p.over.ShowParsers[key]; ok {
				return f(p)
			}
		}
	}
	return p.parseAsCommand(p.prev)
}

// _parse_show_duckdb
func duckdbParseShowDuckdb(p *Parser, this string) *exp.Expression {
	var from any
	if p.match(tokens.FROM) {
		from = anyOrNil(p.parseTable(true, false, nil, false, false, false, false))
	}
	return p.expr(exp.New(exp.Show, "this", this, "from_", from))
}

// _parse_force
func duckdbParseForce(p *Parser) *exp.Expression {
	// FORCE can only be followed by INSTALL or CHECKPOINT
	// In the case of CHECKPOINT, we fallback
	if !p.match(tokens.INSTALL) {
		return p.parseAsCommand(p.prev)
	}

	return duckdbParseInstall(p, true)
}

// _parse_install
func duckdbParseInstall(p *Parser, force bool) *exp.Expression {
	var from any
	this := p.parseIdVar(true, nil)
	if p.match(tokens.FROM) {
		from = anyOrNil(p.parseVarOrString(false))
	}
	return p.expr(exp.New(exp.Install,
		"this", this,
		"from_", from,
		"force", force,
	))
}

// pivot_column_names (dialects/dialect.py) for the duckdb dialect: the names
// of unaliased aggregations are their generated SQL (function names
// lowercased, identifiers unquoted).
func duckdbPivotColumnNames(aggregations []*exp.Expression, dialectName string) []string {
	var names []string
	for _, agg := range aggregations {
		if agg.Is(exp.Alias) {
			names = append(names, agg.Alias())
		} else {
			// Aggregations without aliases are used as suffixes; unquote
			// identifiers because the base parser's _parse_pivot quotes them.
			aggAllUnquoted := agg.Transform(func(node *exp.Expression) *exp.Expression {
				if node.Is(exp.Identifier) {
					return exp.New(exp.Identifier, "this", node.Name(), "quoted", false)
				}
				return node
			}, true)

			name := ""
			if g, err := generator.New(dialectName, generator.Options{}); err == nil {
				g.NormalizeFunctions = "lower"
				name, _ = g.Generate(aggAllUnquoted, true)
			}
			names = append(names, name)
		}
	}
	return names
}
