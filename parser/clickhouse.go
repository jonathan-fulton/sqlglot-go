// Port of sqlglot/parsers/clickhouse.py (ClickHouseParser). Only functions are
// ported; all class-level data lives in the generated settings.

package parser

import (
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// _build_datetime_format
func clickhouseBuildDatetimeFormat(kind exp.Kind) func(p *Parser, args []any) *exp.Expression {
	return func(p *Parser, args []any) *exp.Expression {
		expr := buildFormattedTime(kind, "", nil)(p, args)

		if timezone := seqGetA(args, 2); timezone != nil {
			expr.Set("zone", timezone)
		}

		return expr
	}
}

// _build_count_if
func clickhouseBuildCountIf(p *Parser, args []any) *exp.Expression {
	if len(args) == 1 {
		return exp.New(exp.CountIf, "this", seqGetA(args, 0))
	}

	return exp.New(exp.CombinedAggFunc, "this", "countIf", "expressions", args)
}

// _build_str_to_date
func clickhouseBuildStrToDate(p *Parser, args []any) *exp.Expression {
	if len(args) == 3 {
		return exp.New(exp.Anonymous, "this", "STR_TO_DATE", "expressions", args)
	}

	strtodate := exp.FromArgList(exp.StrToDate, args)
	return exp.NewCast(strtodate, exp.New(exp.DataType, "this", exp.DTypeDATETIME))
}

// _build_timestamp_trunc
func clickhouseBuildTimestampTrunc(unit string) func(p *Parser, args []any) *exp.Expression {
	return func(p *Parser, args []any) *exp.Expression {
		return exp.New(exp.TimestampTrunc,
			"this", seqGetA(args, 0),
			"unit", exp.NewVar(unit),
			"zone", seqGetA(args, 1),
		)
	}
}

// _build_split_by_char
func clickhouseBuildSplitByChar(p *Parser, args []any) *exp.Expression {
	sep := asExpr(seqGetA(args, 0))
	if sep.IsExactly(exp.Literal) && sep.IsString() && len(sep.Name()) == 1 {
		return clickhouseBuildSplit(exp.Split)(p, args)
	}

	return exp.New(exp.Anonymous, "this", "splitByChar", "expressions", args)
}

// _build_split
func clickhouseBuildSplit(kind exp.Kind) func(p *Parser, args []any) *exp.Expression {
	return func(p *Parser, args []any) *exp.Expression {
		return exp.New(kind,
			"this", seqGetA(args, 1),
			"expression", seqGetA(args, 0),
			"limit", seqGetA(args, 2),
		)
	}
}

// TIMESTAMP_TRUNC_UNITS — skip the 'week' unit since ClickHouse's toStartOfWeek
// uses an extra mode argument to specify the first day of the week.
var clickhouseTimestampTruncUnits = []string{
	"MICROSECOND", "MILLISECOND", "SECOND", "MINUTE", "HOUR", "DAY", "MONTH",
	"QUARTER", "YEAR",
}

// AGG_FUNCTIONS
var clickhouseAggFunctions = map[string]bool{
	"count": true, "min": true, "max": true, "sum": true, "avg": true,
	"any": true, "stddevPop": true, "stddevSamp": true, "varPop": true,
	"varSamp": true, "corr": true, "covarPop": true, "covarSamp": true,
	"entropy": true, "exponentialMovingAverage": true,
	"intervalLengthSum": true, "kolmogorovSmirnovTest": true,
	"mannWhitneyUTest": true, "median": true, "rankCorr": true,
	"sumKahan": true, "studentTTest": true, "welchTTest": true,
	"anyHeavy": true, "anyLast": true, "boundingRatio": true,
	"first_value": true, "last_value": true, "argMin": true, "argMax": true,
	"avgWeighted": true, "topK": true, "approx_top_sum": true,
	"topKWeighted": true, "deltaSum": true, "deltaSumTimestamp": true,
	"groupArray": true, "groupArrayLast": true, "groupConcat": true,
	"groupUniqArray": true, "groupArrayInsertAt": true,
	"groupArrayMovingAvg": true, "groupArrayMovingSum": true,
	"groupArraySample": true, "groupBitAnd": true, "groupBitOr": true,
	"groupBitXor": true, "groupBitmap": true, "groupBitmapAnd": true,
	"groupBitmapOr": true, "groupBitmapXor": true, "sumWithOverflow": true,
	"sumMap": true, "minMap": true, "maxMap": true, "skewSamp": true,
	"skewPop": true, "kurtSamp": true, "kurtPop": true, "uniq": true,
	"uniqExact": true, "uniqCombined": true, "uniqCombined64": true,
	"uniqHLL12": true, "uniqTheta": true, "quantile": true,
	"quantiles": true, "quantileExact": true, "quantilesExact": true,
	"quantilesExactExclusive": true, "quantileExactLow": true,
	"quantilesExactLow": true, "quantileExactHigh": true,
	"quantilesExactHigh": true, "quantileExactWeighted": true,
	"quantilesExactWeighted": true, "quantileTiming": true,
	"quantilesTiming": true, "quantileTimingWeighted": true,
	"quantilesTimingWeighted": true, "quantileDeterministic": true,
	"quantilesDeterministic": true, "quantileTDigest": true,
	"quantilesTDigest": true, "quantileTDigestWeighted": true,
	"quantilesTDigestWeighted": true, "quantileBFloat16": true,
	"quantilesBFloat16": true, "quantileBFloat16Weighted": true,
	"quantilesBFloat16Weighted": true, "simpleLinearRegression": true,
	"stochasticLinearRegression": true, "stochasticLogisticRegression": true,
	"categoricalInformationValue": true, "contingency": true,
	"cramersV": true, "cramersVBiasCorrected": true, "theilsU": true,
	"maxIntersections": true, "maxIntersectionsPosition": true,
	"meanZTest": true, "quantileInterpolatedWeighted": true,
	"quantilesInterpolatedWeighted": true, "quantileGK": true,
	"quantilesGK": true, "sparkBar": true, "sumCount": true,
	"largestTriangleThreeBuckets": true, "histogram": true,
	"sequenceMatch": true, "sequenceCount": true, "windowFunnel": true,
	"retention": true, "uniqUpTo": true, "sequenceNextNode": true,
	"exponentialTimeDecayedAvg": true,
}

// AGG_FUNCTIONS_SUFFIXES — sorted longest-first so that compound suffixes
// (e.g. "SimpleState") are matched before their sub-suffixes (e.g. "State")
// when resolving multi-combinator functions.
var clickhouseAggFunctionsSuffixes = []string{
	"SimpleState", "MergeState", "OrDefault", "Resample", "ArrayIf", "Distinct",
	"ForEach", "ArgMin", "ArgMax", "OrNull", "State", "Merge", "Array", "Map",
	"If",
}

// AGG_FUNC_MAPPING — memoized examples of all 0- and 1-suffix aggregate
// function names. Value is (function name, suffix); suffix "" mirrors None.
var clickhouseAggFuncMapping = func() map[string][2]string {
	mapping := map[string][2]string{}
	for _, sfx := range clickhouseAggFunctionsSuffixes {
		for f := range clickhouseAggFunctions {
			mapping[f+sfx] = [2]string{f, sfx}
		}
	}
	for f := range clickhouseAggFunctions {
		mapping[f] = [2]string{f, ""}
	}
	return mapping
}()

// _resolve_clickhouse_agg — ClickHouse allows chaining multiple combinators on
// aggregate functions. See
// https://clickhouse.com/docs/sql-reference/aggregate-functions/combinators
func clickhouseResolveAgg(name string) (string, []string, bool) {
	// Until we are able to identify a 1- or 0-suffix aggregate function by
	// name, repeatedly strip and queue suffixes (checking longer suffixes
	// first).
	var accumulatedSuffixes []string
	parts, ok := clickhouseAggFuncMapping[name]
	for !ok {
		matched := false
		for _, suffix := range clickhouseAggFunctionsSuffixes {
			if strings.HasSuffix(name, suffix) && len(name) != len(suffix) {
				accumulatedSuffixes = append([]string{suffix}, accumulatedSuffixes...)
				name = name[:len(name)-len(suffix)]
				matched = true
				break
			}
		}
		if !matched {
			return "", nil, false
		}
		parts, ok = clickhouseAggFuncMapping[name]
	}

	// We now have a 0- or 1-suffix aggregate
	aggFuncName, innerSuffix := parts[0], parts[1]
	if innerSuffix != "" {
		// this is a 1-suffix aggregate (either naturally or via repeated
		// suffix stripping). prepend the innermost suffix.
		accumulatedSuffixes = append([]string{innerSuffix}, accumulatedSuffixes...)
	}

	return aggFuncName, accumulatedSuffixes, true
}

// clickhouseCombine mirrors exp.and_/or_/xor (_combine with wrap=True).
func clickhouseCombine(kind exp.Kind, conditions []*exp.Expression) *exp.Expression {
	if len(conditions) == 0 {
		return nil
	}
	this := conditions[0]
	rest := conditions[1:]
	if len(rest) > 0 && this.Is(exp.Connector) {
		this = exp.New(exp.Paren, "this", this)
	}
	for _, expression := range rest {
		wrapped := expression
		if wrapped.Is(exp.Connector) {
			wrapped = exp.New(exp.Paren, "this", wrapped)
		}
		this = exp.New(kind, "this", this, "expression", wrapped)
	}
	return this
}

func clickhouseParseLambdaArg(pp *Parser) *exp.Expression { return pp.parseLambda(false) }

func init() {
	functions := map[string]func(p *Parser, args []any) *exp.Expression{
		"COUNTIF":           clickhouseBuildCountIf,
		"DATE_ADD":          buildDateDelta(exp.DateAdd, nil, "", false),
		"DATEADD":           buildDateDelta(exp.DateAdd, nil, "", false),
		"DATE_DIFF":         buildDateDelta(exp.DateDiff, nil, "", true),
		"DATEDIFF":          buildDateDelta(exp.DateDiff, nil, "", true),
		"DATE_FORMAT":       clickhouseBuildDatetimeFormat(exp.TimeToStr),
		"DATE_SUB":          buildDateDelta(exp.DateSub, nil, "", false),
		"DATESUB":           buildDateDelta(exp.DateSub, nil, "", false),
		"FORMATDATETIME":    clickhouseBuildDatetimeFormat(exp.TimeToStr),
		"ILIKE":             buildLikeDlh(exp.ILike, false),
		"JSONEXTRACTSTRING": buildJSONExtractPath(exp.JSONExtractScalar, false, false, nil),
		"LENGTH": func(p *Parser, args []any) *exp.Expression {
			return exp.New(exp.Length, "this", seqGetA(args, 0), "binary", true)
		},
		"LIKE": buildLikeDlh(exp.Like, false),
		"MAP": func(p *Parser, args []any) *exp.Expression {
			return p.buildVarMap(args)
		},
		"NOTLIKE":       buildLikeDlh(exp.Like, true),
		"PARSEDATETIME": clickhouseBuildDatetimeFormat(exp.ParseDatetime),
		"STR_TO_DATE":   clickhouseBuildStrToDate,
		"TIMESTAMP_SUB": buildDateDelta(exp.TimestampSub, nil, "", false),
		"TIMESTAMPSUB":  buildDateDelta(exp.TimestampSub, nil, "", false),
		"TIMESTAMP_ADD": buildDateDelta(exp.TimestampAdd, nil, "", false),
		"TIMESTAMPADD":  buildDateDelta(exp.TimestampAdd, nil, "", false),
		"TOMONDAY":      clickhouseBuildTimestampTrunc("WEEK"),
		"SHA256": func(p *Parser, args []any) *exp.Expression {
			return exp.New(exp.SHA2, "this", seqGetA(args, 0), "length", literalNumber("256"))
		},
		"SHA512": func(p *Parser, args []any) *exp.Expression {
			return exp.New(exp.SHA2, "this", seqGetA(args, 0), "length", literalNumber("512"))
		},
		"SPLITBYCHAR":   clickhouseBuildSplitByChar,
		"SPLITBYREGEXP": clickhouseBuildSplit(exp.RegexpSplit),
		"SPLITBYSTRING": clickhouseBuildSplit(exp.Split),
	}
	for _, unit := range clickhouseTimestampTruncUnits {
		functions["TOSTARTOF"+unit] = clickhouseBuildTimestampTrunc(unit)
	}

	RegisterDialect("clickhouse", &Overrides{
		Functions: functions,

		FunctionParsers: map[string]func(p *Parser) *exp.Expression{
			"ARRAYJOIN": func(p *Parser) *exp.Expression {
				return p.expr(exp.New(exp.Explode, "this", anyOrNil(p.parseExpression())))
			},
			"GROUPCONCAT": func(p *Parser) *exp.Expression { return p.parseGroupConcat() },
			"QUANTILE":    func(p *Parser) *exp.Expression { return p.clickhouseParseQuantile() },
			"MEDIAN":      func(p *Parser) *exp.Expression { return p.clickhouseParseQuantile() },
			"COLUMNS":     func(p *Parser) *exp.Expression { return p.clickhouseParseColumns() },
			"TUPLE": func(p *Parser) *exp.Expression {
				return exp.FromArgList(exp.Struct, exp.ToList(p.parseFunctionArgs(true)))
			},
			"AND": func(p *Parser) *exp.Expression {
				return clickhouseCombine(exp.And, p.parseFunctionArgs(false))
			},
			"OR": func(p *Parser) *exp.Expression {
				return clickhouseCombine(exp.Or, p.parseFunctionArgs(false))
			},
			"XOR": func(p *Parser) *exp.Expression {
				return clickhouseCombine(exp.Xor, p.parseFunctionArgs(false))
			},
		},

		PropertyParsers: map[string]func(p *Parser) any{
			"ENGINE": func(p *Parser) any { return anyOrNil(p.clickhouseParseEngineProperty()) },
			"UUID": func(p *Parser) any {
				return anyOrNil(p.expr(exp.New(exp.UuidProperty, "this", anyOrNil(p.parseString()))))
			},
		},

		RangeParsers: map[tokens.TokenType]func(p *Parser, this *exp.Expression) *exp.Expression{
			tokens.GLOBAL: func(p *Parser, this *exp.Expression) *exp.Expression {
				return p.clickhouseParseGlobalIn(this)
			},
		},

		ColumnOperators: map[tokens.TokenType]func(p *Parser, this, field *exp.Expression) *exp.Expression{
			tokens.DOTCARET: func(p *Parser, this, field *exp.Expression) *exp.Expression {
				return p.expr(exp.New(exp.NestedJSONSelect, "this", anyOrNil(this), "expression", anyOrNil(field)))
			},
		},

		QueryModifierParsers: map[tokens.TokenType]func(p *Parser) (string, any){
			tokens.SETTINGS: func(p *Parser) (string, any) {
				p.advance(1)
				return "settings", exp.ToList(p.parseCSV((*Parser).parseAssignment))
			},
			tokens.FORMAT: func(p *Parser) (string, any) {
				p.advance(1)
				return "format", anyOrNil(p.parseIdVar(false, nil))
			},
		},

		ConstraintParsers: map[string]func(p *Parser) *exp.Expression{
			"INDEX":  func(p *Parser) *exp.Expression { return p.clickhouseParseIndexConstraint() },
			"CODEC":  func(p *Parser) *exp.Expression { return p.parseCompress() },
			"ASSUME": func(p *Parser) *exp.Expression { return p.clickhouseParseAssumeConstraint() },
		},

		AlterParsers: map[string]func(p *Parser) any{
			"MODIFY":  func(p *Parser) any { return anyOrNil(p.clickhouseParseAlterTableModify()) },
			"REPLACE": func(p *Parser) any { return anyOrNil(p.clickhouseParseAlterTableReplace()) },
		},

		PlaceholderParsers: map[tokens.TokenType]func(p *Parser) *exp.Expression{
			tokens.L_BRACE: func(p *Parser) *exp.Expression { return p.clickhouseParseQueryParameter() },
		},

		StatementParsers: map[tokens.TokenType]func(p *Parser) *exp.Expression{
			tokens.DETACH: func(p *Parser) *exp.Expression { return p.clickhouseParseDetach() },
		},

		// _parse_check_constraint
		ParseCheckConstraint: func(p *Parser) *exp.Expression {
			return p.expr(exp.New(exp.CheckColumnConstraint,
				"this", anyOrNil(p.clickhouseParseWrappedSelectOrAssignment())))
		},

		// _parse_user_defined_function_expression
		// https://clickhouse.com/docs/en/sql-reference/statements/create/function
		ParseUserDefinedFunctionExpression: func(p *Parser) *exp.Expression {
			return p.parseLambda(false)
		},

		// _parse_types
		ParseTypes: func(p *Parser, checkFunc, schema, allowIdentifiers, withCollation bool) *exp.Expression {
			dtype := p.parseTypesBase(checkFunc, schema, allowIdentifiers, withCollation)
			if dtype.Is(exp.DataType) {
				if nullable, _ := dtype.Get("nullable").(bool); !nullable {
					// Mark every type as non-nullable which is ClickHouse's
					// default, unless it's already marked as nullable. This
					// marker helps us transpile types from other dialects to
					// ClickHouse, so that we can e.g. produce
					// `CAST(x AS Nullable(String))` from `CAST(x AS TEXT)`.
					dtype.Set("nullable", false)
				}
			}
			return dtype
		},

		// _parse_extract
		ParseExtract: func(p *Parser) *exp.Expression {
			index := p.index
			this := p.parseBitwise()
			if p.match(tokens.FROM) {
				p.retreat(index)
				return p.parseExtractBase()
			}

			// We return Anonymous here because extract and regexpExtract have
			// different semantics, so parsing extract(foo, bar) into
			// RegexpExtract can potentially break queries.
			p.match(tokens.COMMA)
			return p.expr(exp.New(exp.Anonymous,
				"this", "extract",
				"expressions", []any{anyOrNil(this), anyOrNil(p.parseBitwise())},
			))
		},

		// _parse_assignment — the x ? y : z ternary
		ParseAssignment: func(p *Parser) *exp.Expression {
			this := p.parseAssignmentBase()

			if p.match(tokens.PLACEHOLDER) {
				trueE := p.parseAssignment()
				var falseE any
				if p.match(tokens.COLON) {
					falseE = anyOrNil(p.parseAssignment())
				}
				return p.expr(exp.New(exp.If,
					"this", anyOrNil(this),
					"true", anyOrNil(trueE),
					"false", falseE,
				))
			}

			return this
		},

		// _parse_bracket
		ParseBracket: func(p *Parser, this *exp.Expression) *exp.Expression {
			if this != nil {
				var bracketJSONType *exp.Expression

				for p.matchPair(tokens.L_BRACKET, tokens.R_BRACKET) {
					var inner any = bracketJSONType
					if bracketJSONType == nil {
						// exp.DType.JSON.into_expr(dialect, nullable=False)
						inner = exp.New(exp.DataType, "this", exp.DTypeJSON, "nullable", false)
					}
					bracketJSONType = exp.New(exp.DataType,
						"this", exp.DTypeARRAY,
						"expressions", []any{inner},
						"nested", true,
					)
				}

				if bracketJSONType != nil {
					return p.expr(exp.New(exp.JSONCast, "this", this, "to", bracketJSONType))
				}
			}

			lBrace := p.curr.Type == tokens.L_BRACE
			bracket := p.parseBracketBase(this)

			if lBrace && bracket.Is(exp.Struct) {
				keys := exp.New(exp.Array)
				values := exp.New(exp.Array)
				varmap := exp.New(exp.VarMap, "keys", keys, "values", values)
				for _, expression := range bracket.Expressions() {
					if !expression.Is(exp.PropertyEQ) {
						break
					}
					keys.Append("expressions", literalString(expression.Name()))
					values.Append("expressions", expression.Expr())
				}
				return varmap
			}

			return bracket
		},

		// _parse_table
		ParseTable: func(p *Parser, schema, joins bool, aliasTokens map[tokens.TokenType]bool, parseBracket, isDBReference, parsePartition, consumePipe bool) *exp.Expression {
			this := p.parseTableBase(schema, joins, aliasTokens, parseBracket, isDBReference, false, false)

			if this.Is(exp.Table) {
				inner := this.This()
				alias := this.GetExpr("alias")

				if inner.Is(exp.GenerateSeries) && alias != nil && len(alias.GetList("columns")) == 0 {
					alias.Set("columns", []any{exp.ToIdentifier("generate_series", nil)})
				}
			}

			if p.match(tokens.FINAL) {
				this = p.expr(exp.New(exp.Final, "this", anyOrNil(this)))
			}

			return this
		},

		// _parse_position
		ParsePosition: func(p *Parser, haystackFirst bool) *exp.Expression {
			return p.parsePositionBase(true)
		},

		// _parse_cte
		// https://clickhouse.com/docs/en/sql-reference/statements/select/with/
		ParseCTE: func(p *Parser) *exp.Expression {
			// WITH <identifier> AS <subquery expression>
			cte := p.tryParse(func() *exp.Expression { return p.parseCTEBase() }, false)

			if cte == nil {
				// WITH <expression> AS <identifier>
				cte = p.expr(exp.New(exp.CTE,
					"this", anyOrNil(p.parseAssignment()),
					"alias", anyOrNil(p.parseTableAlias(nil)),
					"scalar", true,
				))
			}

			return cte
		},

		// _parse_join_parts
		ParseJoinParts: func(p *Parser) (tokens.Token, tokens.Token, tokens.Token) {
			isGlobal := tokens.Sentinel
			if p.match(tokens.GLOBAL) {
				isGlobal = p.prev
			}
			kindPre := tokens.Sentinel
			if p.matchSet(p.settings.JoinKinds) {
				kindPre = p.prev
			}
			side := tokens.Sentinel
			if p.matchSet(p.settings.JoinSides) {
				side = p.prev
			}
			kind := tokens.Sentinel
			if p.matchSet(p.settings.JoinKinds) {
				kind = p.prev
			}

			sideOrKind := side
			if !sideOrKind.Valid() {
				sideOrKind = kind
			}
			kindPreOrKind := kindPre
			if !kindPreOrKind.Valid() {
				kindPreOrKind = kind
			}
			return isGlobal, sideOrKind, kindPreOrKind
		},

		// _parse_join
		ParseJoin: func(p *Parser, skipJoinToken, parseBracket bool, aliasTokens map[tokens.TokenType]bool) *exp.Expression {
			join := p.parseJoinBase(skipJoinToken, true, aliasTokens)
			if join != nil {
				method := join.Get("method")
				join.Set("method", nil)
				join.Set("global_", method)

				// tbl ARRAY JOIN arr <-- this should be a `Column` reference,
				// not a `Table`
				// https://clickhouse.com/docs/en/sql-reference/statements/select/array-join
				if strings.ToUpper(join.Text("kind")) == "ARRAY" {
					for _, table := range join.FindAll(exp.Table) {
						table.Replace(tableToColumn(table, true))
					}
				}
			}

			return join
		},

		// _parse_function
		ParseFunction: func(p *Parser, anonymous, optionalParens, anyToken bool) *exp.Expression {
			expr := p.parseFunctionBase(anonymous, optionalParens, anyToken)

			fn := expr
			if expr.Is(exp.Window) {
				fn = expr.This()
			}

			// Aggregate functions can be split in 2 parts: <func_name><suffix[es]>
			if fn == nil || !fn.IsExactly(exp.Anonymous) {
				return expr
			}
			name, _ := fn.Get("this").(string)
			_, suffixes, ok := clickhouseResolveAgg(name)
			if !ok {
				return expr
			}

			params := p.clickhouseParseFuncParams(fn)

			var kind exp.Kind
			if len(suffixes) > 0 {
				if len(params) > 0 {
					kind = exp.CombinedParameterizedAgg
				} else {
					kind = exp.CombinedAggFunc
				}
			} else {
				if len(params) > 0 {
					kind = exp.ParameterizedAgg
				} else {
					kind = exp.AnonymousAggFunc
				}
			}

			instance := exp.New(kind, "this", fn.Get("this"), "expressions", fn.GetList("expressions"))
			if len(params) > 0 {
				instance.Set("params", exp.ToList(params))
			}
			funcE := p.expr(instance)

			if expr.Is(exp.Window) {
				// The window's func was parsed as Anonymous in base parser,
				// fix its type to be ClickHouse style
				// CombinedAnonymousAggFunc / AnonymousAggFunc
				expr.Set("this", funcE)
			} else if len(params) > 0 {
				// Params have blocked super()._parse_function() from parsing
				// the following window (if that exists) as they're standing
				// between the function call and the window spec
				expr = p.parseWindow(funcE, false)
			} else {
				expr = funcE
			}

			return expr
		},

		// _parse_group_concat
		ParseGroupConcat: func(p *Parser) *exp.Expression {
			args := p.parseCSV(clickhouseParseLambdaArg)
			params := p.clickhouseParseFuncParams(nil)

			if len(params) > 0 {
				// groupConcat(sep [, limit])(expr)
				var separator, limit *exp.Expression
				if len(args) > 0 {
					separator = args[0]
				}
				if len(args) > 1 {
					limit = args[1]
				}
				this := params[0]
				if limit != nil {
					this = exp.New(exp.Limit, "this", anyOrNil(this), "expression", limit)
				}
				return p.expr(exp.New(exp.GroupConcat, "this", anyOrNil(this), "separator", anyOrNil(separator)))
			}

			// groupConcat(expr)
			var this *exp.Expression
			if len(args) > 0 {
				this = args[0]
			}
			return p.expr(exp.New(exp.GroupConcat, "this", anyOrNil(this)))
		},

		// _parse_wrapped_id_vars
		ParseWrappedIdVars: func(p *Parser, optional bool) []*exp.Expression {
			return p.parseWrappedIdVarsBase(true)
		},

		// _parse_column_def
		ParseColumnDef: func(p *Parser, this *exp.Expression, computedColumn bool) *exp.Expression {
			if p.match(tokens.DOT) {
				return exp.New(exp.Dot, "this", anyOrNil(this), "expression", anyOrNil(p.parseIdVar(false, nil)))
			}

			return p.parseColumnDefBase(this, computedColumn)
		},

		// _parse_primary_key
		ParsePrimaryKey: func(p *Parser, wrappedOptional, inProps, namedPrimaryKey bool) *exp.Expression {
			return p.parsePrimaryKeyBase(wrappedOptional || inProps, inProps, namedPrimaryKey)
		},

		// _parse_on_property
		ParseOnProperty: func(p *Parser) *exp.Expression {
			index := p.index
			if p.matchTextSeq("CLUSTER") {
				this := p.parseString()
				if this == nil {
					this = p.parseIdVar(false, nil)
				}
				if this != nil {
					return p.expr(exp.New(exp.OnCluster, "this", this))
				}
				p.retreat(index)
			}
			return nil
		},

		// _parse_partition
		// https://clickhouse.com/docs/en/sql-reference/statements/alter/partition#how-to-set-partition-expression
		ParsePartition: func(p *Parser) *exp.Expression {
			if !p.match(tokens.PARTITION) {
				return nil
			}

			var expressions []any
			if p.matchTextSeq("ID") {
				// Corresponds to the PARTITION ID <string_value> syntax
				expressions = []any{p.expr(exp.New(exp.PartitionId, "this", anyOrNil(p.parseString())))}
			} else {
				expressions = exp.ToList(p.parseCSV((*Parser).parseExpression))
			}

			return p.expr(exp.New(exp.Partition, "expressions", expressions))
		},

		// _parse_definer
		ParseDefiner: func(p *Parser) *exp.Expression {
			p.match(tokens.EQ)
			if p.match(tokens.CURRENT_USER) {
				return exp.New(exp.DefinerProperty, "this", exp.NewVar(strings.ToUpper(p.prev.Text)))
			}
			return exp.New(exp.DefinerProperty, "this", anyOrNil(p.parseString()))
		},

		// _parse_constraint
		ParseConstraint: func(p *Parser) *exp.Expression {
			if constraint := p.parseConstraintBase(); constraint != nil {
				return constraint
			}
			return p.clickhouseParseProjectionDef()
		},

		// _parse_alias — In clickhouse "SELECT <expr> APPLY(...)" is a query
		// modifier, so "APPLY" shouldn't be parsed as <expr>'s alias. However,
		// "SELECT <expr> apply" is a valid alias
		ParseAliasInternal: func(p *Parser, this *exp.Expression, explicit bool) *exp.Expression {
			if p.curr.Type == tokens.APPLY && p.next.Type == tokens.L_PAREN {
				return this
			}

			return p.parseAliasInternalBase(this, explicit)
		},

		// _parse_expression — Clickhouse allows
		// "SELECT <expr> [APPLY(func)] [...]]" modifier
		ParseExpression: func(p *Parser) *exp.Expression {
			this := p.parseExpressionBase()

			for p.matchPair(tokens.APPLY, tokens.L_PAREN) {
				this = exp.New(exp.Apply, "this", anyOrNil(this), "expression", anyOrNil(p.parseVar(true, nil, false)))
				p.match(tokens.R_PAREN)
			}

			return this
		},

		// _parse_value
		ParseValue: func(p *Parser, values bool) *exp.Expression {
			value := p.parseValueBase(values)
			if value == nil {
				return nil
			}

			// In Clickhouse "SELECT * FROM VALUES (1, 2, 3)" generates a table
			// with a single column, in contrast to other dialects. For this
			// case, we canonicalize the values into a tuple-of-tuples AST if
			// it's not already one.
			expressions := value.GetList("expressions")
			if values && len(expressions) > 0 && !asExpr(expressions[len(expressions)-1]).Is(exp.Tuple) {
				wrapped := make([]any, len(expressions))
				for i, expression := range expressions {
					wrapped[i] = p.expr(exp.New(exp.Tuple, "expressions", []any{expression}))
				}
				value.Set("expressions", wrapped)
			}

			return value
		},

		// _parse_partitioned_by — ClickHouse allows custom expressions as
		// partition key
		// https://clickhouse.com/docs/engines/table-engines/mergetree-family/custom-partitioning-key
		ParsePartitionedBy: func(p *Parser) *exp.Expression {
			return p.expr(exp.New(exp.PartitionedByProperty, "this", anyOrNil(p.parseAssignment())))
		},
	})
}

// _parse_wrapped_select_or_assignment
func (p *Parser) clickhouseParseWrappedSelectOrAssignment() *exp.Expression {
	return p.parseWrapped(func(pp *Parser) *exp.Expression {
		if sel := pp.parseSelect(false, false, true, true); sel != nil {
			return sel
		}
		return pp.parseAssignment()
	}, true)
}

// _parse_assume_constraint
func (p *Parser) clickhouseParseAssumeConstraint() *exp.Expression {
	return p.expr(exp.New(exp.AssumeColumnConstraint,
		"this", anyOrNil(p.clickhouseParseWrappedSelectOrAssignment())))
}

// _parse_engine_property
func (p *Parser) clickhouseParseEngineProperty() *exp.Expression {
	p.match(tokens.EQ)
	return p.expr(exp.New(exp.EngineProperty,
		"this", anyOrNil(p.parseField(true, nil, true))))
}

// _parse_query_parameter — parse a placeholder expression like
// SELECT {abc: UInt32} or FROM {table: Identifier}
// https://clickhouse.com/docs/en/sql-reference/syntax#defining-and-using-query-parameters
func (p *Parser) clickhouseParseQueryParameter() *exp.Expression {
	index := p.index

	this := p.parseIdVar(false, nil)
	p.match(tokens.COLON)
	var kind any
	if dtype := p.parseTypes(false, false, false, false); dtype != nil {
		kind = dtype
	} else if p.matchTextSeq("IDENTIFIER") {
		kind = "Identifier"
	}

	if kind == nil {
		p.retreat(index)
		return nil
	} else if !p.match(tokens.R_BRACE) {
		p.raiseError("Expecting }", nil)
	}

	if this.Is(exp.Identifier) && !this.GetBool("quoted") {
		this = exp.NewVar(this.Name())
	}

	return p.expr(exp.New(exp.Placeholder, "this", anyOrNil(this), "kind", kind))
}

// _parse_global_in
func (p *Parser) clickhouseParseGlobalIn(this *exp.Expression) *exp.Expression {
	isNegated := p.match(tokens.NOT)
	var inExpr *exp.Expression
	if p.match(tokens.IN) {
		inExpr = p.parseIn(this, false)
		inExpr.Set("is_global", true)
	}
	if isNegated {
		return p.expr(exp.New(exp.Not, "this", anyOrNil(inExpr)))
	}
	return inExpr
}

// _parse_func_params
func (p *Parser) clickhouseParseFuncParams(this *exp.Expression) []*exp.Expression {
	if p.matchPair(tokens.R_PAREN, tokens.L_PAREN) {
		return p.parseCSV(clickhouseParseLambdaArg)
	}

	if p.match(tokens.L_PAREN) {
		params := p.parseCSV(clickhouseParseLambdaArg)
		p.matchRParenExpr(this)
		return params
	}

	return nil
}

// _parse_quantile
func (p *Parser) clickhouseParseQuantile() *exp.Expression {
	this := p.parseLambda(false)
	params := p.clickhouseParseFuncParams(nil)
	if len(params) > 0 {
		return p.expr(exp.New(exp.Quantile, "this", params[0], "quantile", anyOrNil(this)))
	}
	return p.expr(exp.New(exp.Quantile, "this", anyOrNil(this), "quantile", literalNumber("0.5")))
}

// _parse_index_constraint — INDEX name1 expr TYPE type1(args) GRANULARITY value
func (p *Parser) clickhouseParseIndexConstraint() *exp.Expression {
	this := p.parseIdVar(false, nil)
	expression := p.parseAssignment()

	var indexType *exp.Expression
	if p.matchTextSeq("TYPE") {
		indexType = p.parseFunction(false, true, false)
		if indexType == nil {
			indexType = p.parseVar(false, nil, false)
		}
	}

	var granularity *exp.Expression
	if p.matchTextSeq("GRANULARITY") {
		granularity = p.parseTerm()
	}

	return p.expr(exp.New(exp.IndexColumnConstraint,
		"this", anyOrNil(this),
		"expression", anyOrNil(expression),
		"index_type", anyOrNil(indexType),
		"granularity", anyOrNil(granularity),
	))
}

// _parse_alter_table_replace
func (p *Parser) clickhouseParseAlterTableReplace() *exp.Expression {
	partition := p.parsePartition()

	if partition == nil || !p.match(tokens.FROM) {
		return nil
	}

	return p.expr(exp.New(exp.ReplacePartition,
		"expression", partition,
		"source", anyOrNil(p.parseTableParts(false, false, false, false)),
	))
}

// _parse_alter_table_modify
func (p *Parser) clickhouseParseAlterTableModify() *exp.Expression {
	if properties := p.parseProperties(nil); properties != nil {
		return p.expr(exp.New(exp.AlterModifySqlSecurity, "expressions", properties.GetList("expressions")))
	}
	return nil
}

// _parse_projection_def
func (p *Parser) clickhouseParseProjectionDef() *exp.Expression {
	if !p.matchTextSeq("PROJECTION") {
		return nil
	}

	return p.expr(exp.New(exp.ProjectionDef,
		"this", anyOrNil(p.parseIdVar(false, nil)),
		"expression", anyOrNil(p.parseWrapped((*Parser).parseStatement, false)),
	))
}

// _parse_columns
func (p *Parser) clickhouseParseColumns() *exp.Expression {
	this := p.expr(exp.New(exp.Columns, "this", anyOrNil(p.parseLambda(false))))

	for p.next.Valid() && p.matchTextSeq(")", "APPLY", "(") {
		p.match(tokens.R_PAREN)
		this = exp.New(exp.Apply, "this", this, "expression", anyOrNil(p.parseVar(true, nil, false)))
	}
	return this
}

// _parse_detach
func (p *Parser) clickhouseParseDetach() *exp.Expression {
	var kind any
	if p.matchSet(p.settings.DbCreatables) {
		kind = strings.ToUpper(p.prev.Text)
	}
	exists := p.parseExists(false)
	this := p.parseTableParts(false, false, false, false)

	var cluster any
	if p.match(tokens.ON) {
		cluster = anyOrNil(p.parseOnProperty())
	}

	return p.expr(exp.New(exp.Detach,
		"this", anyOrNil(this),
		"kind", kind,
		"exists", exists,
		"cluster", cluster,
		"permanent", p.matchTextSeq("PERMANENTLY"),
		"sync", p.matchTextSeq("SYNC"),
	))
}
