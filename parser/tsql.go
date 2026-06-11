// Port of sqlglot/parsers/tsql.py (TSQLParser). Only functions are ported;
// all class-level data lives in the generated settings.

package parser

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jonathan-fulton/sqlglot-go/dialect"
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/timefmt"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// FULL_FORMAT_TIME_MAPPING
var tsqlFullFormatTimeMapping = map[string]string{
	"weekday": "%A",
	"dw":      "%A",
	"w":       "%A",
	"month":   "%B",
	"mm":      "%B",
	"m":       "%B",
}

// DATE_DELTA_INTERVAL
var tsqlDateDeltaInterval = map[string]string{
	"year": "year", "yyyy": "year", "yy": "year",
	"quarter": "quarter", "qq": "quarter", "q": "quarter",
	"month": "month", "mm": "month", "m": "month",
	"week": "week", "ww": "week", "wk": "week",
	"day": "day", "dd": "day", "d": "day",
}

// DATE_FMT_RE
var tsqlDateFmtRe = regexp.MustCompile(`([dD]{1,2})|([mM]{1,2})|([yY]{1,4})|([hH]{1,2})|([sS]{1,2})`)

// TRANSPILE_SAFE_NUMBER_FMT (N = Numeric, C = Currency)
var tsqlTranspileSafeNumberFmt = map[string]bool{"N": true, "C": true}

// DEFAULT_START_DATE
var tsqlDefaultStartDate = time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)

// OPTIONS
//
// Unsupported options:
// - OPTIMIZE FOR ( @variable_name { UNKNOWN | = <literal_constant> } [ , ...n ] )
// - TABLE HINT
var tsqlOptions = map[string][][]string{
	"DISABLE_OPTIMIZED_PLAN_FORCING":        {},
	"FAST":                                  {},
	"IGNORE_NONCLUSTERED_COLUMNSTORE_INDEX": {},
	"LABEL":                                 {},
	"MAXDOP":                                {},
	"MAXRECURSION":                          {},
	"MAX_GRANT_PERCENT":                     {},
	"MIN_GRANT_PERCENT":                     {},
	"NO_PERFORMANCE_SPOOL":                  {},
	"QUERYTRACEON":                          {},
	"RECOMPILE":                             {},
	"CONCAT":                                {{"UNION"}},
	"DISABLE":                               {{"EXTERNALPUSHDOWN"}, {"SCALEOUTEXECUTION"}},
	"EXPAND":                                {{"VIEWS"}},
	"FORCE":                                 {{"EXTERNALPUSHDOWN"}, {"ORDER"}, {"SCALEOUTEXECUTION"}},
	"HASH":                                  {{"GROUP"}, {"JOIN"}, {"UNION"}},
	"KEEP":                                  {{"PLAN"}},
	"KEEPFIXED":                             {{"PLAN"}},
	"LOOP":                                  {{"JOIN"}},
	"MERGE":                                 {{"JOIN"}, {"UNION"}},
	"OPTIMIZE":                              {{"FOR", "UNKNOWN"}},
	"ORDER":                                 {{"GROUP"}},
	"PARAMETERIZATION":                      {{"FORCED"}, {"SIMPLE"}},
	"ROBUST":                                {{"PLAN"}},
	"USE":                                   {{"PLAN"}},
}

// FOR_XML_OPTIONS
var tsqlForXMLOptions = map[string][][]string{
	"AUTO":     {},
	"EXPLICIT": {},
	"TYPE":     {},
	"ELEMENTS": {{"XSINIL"}, {"ABSENT"}},
	"BINARY":   {{"BASE64"}},
}

// FOR_JSON_OPTIONS
//
// FOR JSON { AUTO | PATH } [, ROOT [ ( 'name' ) ] ] [, INCLUDE_NULL_VALUES ]
//
//	[, WITHOUT_ARRAY_WRAPPER ]
//
// https://learn.microsoft.com/en-us/sql/relational-databases/json/format-query-results-as-json-with-for-json-sql-server
var tsqlForJSONOptions = map[string][][]string{
	"AUTO":                  {},
	"PATH":                  {},
	"INCLUDE_NULL_VALUES":   {},
	"WITHOUT_ARRAY_WRAPPER": {},
}

// COLUMN_DEFINITION_MODES
var tsqlColumnDefinitionModes = map[string]bool{"OUT": true, "OUTPUT": true, "READONLY": true}

// _build_formatted_time (parsers/tsql.py module-level version)
func tsqlBuildFormattedTime(kind exp.Kind, fullFormatMapping bool) func(p *Parser, args []any) *exp.Expression {
	return func(p *Parser, args []any) *exp.Expression {
		var fmtVal any = seqGetA(args, 0)
		if fmtExpr := asExpr(fmtVal); fmtExpr != nil {
			mapping := dialect.FlagsFor("tsql").TimeMapping
			if fullFormatMapping {
				merged := make(map[string]string, len(mapping)+len(tsqlFullFormatTimeMapping))
				for k, v := range mapping {
					merged[k] = v
				}
				for k, v := range tsqlFullFormatTimeMapping {
					merged[k] = v
				}
				mapping = merged
			}
			out := timefmt.FormatTime(strings.ToLower(fmtExpr.Name()), mapping)
			if out == "" {
				out = "None"
			}
			fmtVal = literalString(out)
		}

		var this any = seqGetA(args, 1)
		if thisExpr := asExpr(this); thisExpr != nil {
			this = castExpr(thisExpr, exp.New(exp.DataType, "this", exp.DTypeDATETIME2))
		}

		return exp.New(kind, "this", this, "format", fmtVal)
	}
}

// _build_format
func tsqlBuildFormat(p *Parser, args []any) *exp.Expression {
	this := seqGetA(args, 0)
	fmt := asExpr(seqGetA(args, 1))
	culture := seqGetA(args, 2)

	numberFmt := fmt != nil &&
		(tsqlTranspileSafeNumberFmt[fmt.Name()] || !tsqlDateFmtRe.MatchString(fmt.Name()))

	if numberFmt {
		return exp.New(exp.NumberToStr, "this", this, "format", fmt, "culture", culture)
	}

	var fmtVal any = anyOrNil(fmt)
	if fmt != nil {
		var mapped string
		if len(fmt.Name()) == 1 {
			mapped = timefmt.FormatTime(fmt.Name(), tsqlFormatTimeMapping)
		} else {
			mapped = timefmt.FormatTime(fmt.Name(), dialect.FlagsFor("tsql").TimeMapping)
		}
		if mapped == "" {
			mapped = "None"
		}
		fmtVal = literalString(mapped)
	}

	return exp.New(exp.TimeToStr, "this", this, "format", fmtVal, "culture", culture)
}

// TSQL.FORMAT_TIME_MAPPING (dialects/tsql.py class attribute; not part of the
// generated dialect flags, so it is declared here).
var tsqlFormatTimeMapping = map[string]string{
	"y": "%B %Y",
	"d": "%m/%d/%Y",
	"H": "%-H",
	"h": "%-I",
	"s": "%Y-%m-%d %H:%M:%S",
	"D": "%A,%B,%Y",
	"f": "%A,%B,%Y %-I:%M %p",
	"F": "%A,%B,%Y %-I:%M:%S %p",
	"g": "%m/%d/%Y %-I:%M %p",
	"G": "%m/%d/%Y %-I:%M:%S %p",
	"M": "%B %-d",
	"m": "%B %-d",
	"O": "%Y-%m-%dT%H:%M:%S",
	"u": "%Y-%M-%D %H:%M:%S%z",
	"U": "%A, %B %D, %Y %H:%M:%S%z",
	"T": "%-I:%M:%S %p",
	"t": "%-I:%M",
	"Y": "%a %Y",
}

// _build_eomonth
func tsqlBuildEomonth(p *Parser, args []any) *exp.Expression {
	date := exp.New(exp.TsOrDsToDate, "this", seqGetA(args, 0))
	monthLag := asExpr(seqGetA(args, 1))

	var this *exp.Expression
	if monthLag == nil {
		this = date
	} else {
		unit := tsqlDateDeltaInterval["month"]
		this = exp.New(exp.DateAdd, "this", date, "expression", monthLag, "unit", exp.NewVar(unit))
	}

	return exp.New(exp.LastDay, "this", this)
}

// _build_hashbytes
func tsqlBuildHashbytes(p *Parser, args []any) *exp.Expression {
	kindExpr := asExpr(seqGetA(args, 0))
	data := seqGetA(args, 1)
	kind := ""
	if kindExpr != nil && kindExpr.IsString() {
		kind = strings.ToUpper(kindExpr.Name())
	}

	switch kind {
	case "MD5":
		p.funcValidationArgs = args[1:] // Python: args.pop(0)
		return exp.New(exp.MD5, "this", data)
	case "SHA", "SHA1":
		p.funcValidationArgs = args[1:] // Python: args.pop(0)
		return exp.New(exp.SHA, "this", data)
	case "SHA2_256":
		return exp.New(exp.SHA2, "this", data, "length", literalNumber("256"))
	case "SHA2_512":
		return exp.New(exp.SHA2, "this", data, "length", literalNumber("512"))
	}

	return exp.New(exp.Anonymous, "this", "HASHBYTES", "expressions", args)
}

// _build_date_delta (parsers/tsql.py module-level version)
func tsqlBuildDateDelta(kind exp.Kind, unitMapping map[string]string, bigInt bool) func(p *Parser, args []any) *exp.Expression {
	return func(p *Parser, args []any) *exp.Expression {
		var unit any = asExpr(seqGetA(args, 0))
		if u := asExpr(unit); u != nil && unitMapping != nil {
			mapped, ok := unitMapping[strings.ToLower(u.Name())]
			if !ok {
				mapped = u.Name()
			}
			unit = exp.NewVar(mapped)
		}

		startDate := asExpr(seqGetA(args, 1))
		if startDate != nil && startDate.IsNumber() {
			// str(literal.to_py()) including Neg-wrapped literals
			neg := false
			num := startDate
			for num.Is(exp.Neg) {
				neg = !neg
				num = num.This()
			}
			numText := num.Name()
			if neg {
				numText = "-" + numText
			}
			// Numeric types are valid DATETIME values
			if days, err := strconv.Atoi(numText); err == nil {
				adds := tsqlDefaultStartDate.AddDate(0, 0, days)
				startDate = literalString(adds.Format("2006-01-02"))
			} else {
				// We currently don't handle float values, i.e. they're not converted to equivalent DATETIMEs.
				// This is not a problem when generating T-SQL code, it is when transpiling to other dialects.
				return exp.New(kind,
					"this", seqGetA(args, 2),
					"expression", startDate,
					"unit", unit,
					"big_int", bigInt,
				)
			}
		}

		return exp.New(kind,
			"this", exp.New(exp.TimeStrToTime, "this", seqGetA(args, 2)),
			"expression", exp.New(exp.TimeStrToTime, "this", anyOrNil(startDate)),
			"unit", unit,
			"big_int", bigInt,
		)
	}
}

// _build_datetimefromparts
// https://learn.microsoft.com/en-us/sql/t-sql/functions/datetimefromparts-transact-sql?view=sql-server-ver16#syntax
func tsqlBuildDatetimefromparts(p *Parser, args []any) *exp.Expression {
	return exp.New(exp.TimestampFromParts,
		"year", seqGetA(args, 0),
		"month", seqGetA(args, 1),
		"day", seqGetA(args, 2),
		"hour", seqGetA(args, 3),
		"min", seqGetA(args, 4),
		"sec", seqGetA(args, 5),
		"milli", seqGetA(args, 6),
	)
}

// _build_timefromparts
// https://learn.microsoft.com/en-us/sql/t-sql/functions/timefromparts-transact-sql?view=sql-server-ver16#syntax
func tsqlBuildTimefromparts(p *Parser, args []any) *exp.Expression {
	return exp.New(exp.TimeFromParts,
		"hour", seqGetA(args, 0),
		"min", seqGetA(args, 1),
		"sec", seqGetA(args, 2),
		"fractions", seqGetA(args, 3),
		"precision", seqGetA(args, 4),
	)
}

// _build_with_arg_as_text
func tsqlBuildWithArgAsText(kind exp.Kind) func(p *Parser, args []any) *exp.Expression {
	return func(p *Parser, args []any) *exp.Expression {
		this := asExpr(seqGetA(args, 0))

		if this != nil && !this.IsString() {
			this = castExpr(this, exp.New(exp.DataType, "this", exp.DTypeTEXT))
		}

		expression := asExpr(seqGetA(args, 1))
		pairs := []any{"this", anyOrNil(this)}

		if expression != nil {
			pairs = append(pairs, "expression", expression)
		}

		return exp.New(kind, pairs...)
	}
}

// _build_parsename
// https://learn.microsoft.com/en-us/sql/t-sql/functions/parsename-transact-sql?view=sql-server-ver16
func tsqlBuildParsename(p *Parser, args []any) *exp.Expression {
	// PARSENAME(...) will be stored into exp.SplitPart if:
	// - All args are literals
	// - The part index (2nd arg) is <= 4 (max valid value, otherwise TSQL returns NULL)
	if len(args) == 2 {
		this := asExpr(args[0])
		partIndex := asExpr(args[1])
		if this != nil && this.IsExactly(exp.Literal) && partIndex != nil && partIndex.IsExactly(exp.Literal) {
			splitCount := len(strings.Split(this.Name(), "."))
			if splitCount <= 4 {
				if idx, err := strconv.Atoi(partIndex.Name()); err == nil {
					return exp.New(exp.SplitPart,
						"this", this,
						"delimiter", literalString("."),
						"part_index", literalNumber(strconv.Itoa(splitCount+1-idx)),
					)
				}
			}
		}
	}

	return exp.New(exp.Anonymous, "this", "PARSENAME", "expressions", args)
}

// _build_json_query
func tsqlBuildJSONQuery(p *Parser, args []any) *exp.Expression {
	if len(args) == 1 {
		// The default value for path is '$'. As a result, if you don't provide a
		// value for path, JSON_QUERY returns the input expression.
		args = append(args, literalString("$"))
	}

	return p.buildExtractJSONWithPath(exp.JSONExtract, args)
}

// _build_datetrunc
func tsqlBuildDatetrunc(p *Parser, args []any) *exp.Expression {
	unit := seqGetA(args, 0)
	this := asExpr(seqGetA(args, 1))

	if this != nil && this.IsString() {
		this = castExpr(this, exp.New(exp.DataType, "this", exp.DTypeDATETIME2))
	}

	return exp.New(exp.TimestampTrunc, "this", anyOrNil(this), "unit", unit)
}

// tsqlAlias mirrors exp.alias_(expression, alias, copy=False) for the
// non-table case (alias is an already-parsed identifier).
func tsqlAlias(expression *exp.Expression, alias any) *exp.Expression {
	ident := exp.ToIdentifierExpr(alias, nil, false)

	hasAliasArg := false
	for _, at := range expression.Kind().ArgTypes() {
		if at.Name == "alias" {
			hasAliasArg = true
			break
		}
	}
	if hasAliasArg && expression.Kind().String() != "Window" {
		expression.Set("alias", ident)
		return expression
	}
	return exp.New(exp.Alias, "this", expression, "alias", ident)
}

// _parse_declareitem (base parser method; DECLARE statements are only
// reachable through dialects with a DECLARE keyword, so it lives here).
func (p *Parser) tsqlParseDeclareItem() *exp.Expression {
	p.matchTexts(map[string]bool{"VAR": true, "VARIABLE": true})

	vars := p.parseCSV(func(pp *Parser) *exp.Expression { return pp.parseIdVar(true, nil) })
	if len(vars) == 0 {
		return nil
	}

	p.match(tokens.ALIAS)
	var kind *exp.Expression
	if p.match(tokens.TABLE) {
		kind = p.parseSchema(nil)
	} else {
		kind = p.parseTypes(false, false, true, false)
	}
	var deflt *exp.Expression
	if p.match(tokens.DEFAULT) || p.match(tokens.EQ) {
		deflt = p.parseBitwise()
	}

	return p.expr(exp.New(exp.DeclareItem,
		"this", exp.ToList(vars),
		"kind", anyOrNil(kind),
		"default", anyOrNil(deflt),
	))
}

// _parse_declare (base parser method, see tsqlParseDeclareItem).
func (p *Parser) tsqlParseDeclare() *exp.Expression {
	start := p.prev
	replace := p.matchTextSeq("OR", "REPLACE")

	var expressions []*exp.Expression
	p.tryParse(func() *exp.Expression {
		exprs := p.parseCSV((*Parser).tsqlParseDeclareItem)
		if len(exprs) == 0 {
			return nil // falsy result: tryParse retreats, like Python _try_parse
		}
		expressions = exprs
		return exprs[0]
	}, false)

	if len(expressions) == 0 || p.curr.Valid() {
		return p.parseAsCommand(start)
	}

	return p.expr(exp.New(exp.Declare, "expressions", exp.ToList(expressions), "replace", replace))
}

// _parse_next_value_for (base parser method; NEXT VALUE FOR is only reachable
// through dialects that register the "NEXT" no-paren parser, so it lives here).
func (p *Parser) tsqlParseNextValueFor() *exp.Expression {
	if !p.matchTextSeq("VALUE", "FOR") {
		p.retreat(p.index - 1)
		return nil
	}

	var order *exp.Expression
	this := p.parseColumn()
	if p.match(tokens.OVER) {
		order = p.parseWrapped(func(pp *Parser) *exp.Expression {
			return pp.parseOrder(nil, false)
		}, false)
	}
	return p.expr(exp.New(exp.NextValueFor, "this", anyOrNil(this), "order", anyOrNil(order)))
}

// _parse_execute
func tsqlParseExecute(p *Parser) *exp.Expression {
	execute := p.expr(exp.New(exp.Execute,
		"this", anyOrNil(p.parseTable(true, false, nil, false, false, false, false)),
		"expressions", exp.ToList(p.parseCSV((*Parser).parseExpression)),
	))

	if strings.ToLower(execute.Name()) == "sp_executesql" {
		pairs := make([]any, 0, 2*len(execute.ArgKeys()))
		for _, k := range execute.ArgKeys() {
			pairs = append(pairs, k, execute.Get(k))
		}
		execute = p.expr(exp.New(exp.ExecuteSql, pairs...))
	}

	return execute
}

// _parse_datepart
func tsqlParseDatepart(p *Parser) *exp.Expression {
	this := p.parseVar(false, map[tokens.TokenType]bool{tokens.IDENTIFIER: true}, false)
	var expression *exp.Expression
	if p.match(tokens.COMMA) {
		expression = p.parseBitwise()
	}
	name := dlhMapDatePart(this, p.flags)

	return p.expr(exp.New(exp.Extract, "this", anyOrNil(name), "expression", anyOrNil(expression)))
}

// _parse_options
func tsqlParseOptions(p *Parser) []*exp.Expression {
	if !p.match(tokens.OPTION) {
		return nil
	}

	parseOption := func(pp *Parser) *exp.Expression {
		option := pp.parseVarFromOptions(tsqlOptions, true)
		if option == nil {
			return nil
		}

		pp.match(tokens.EQ)
		return pp.expr(exp.New(exp.QueryOption, "this", option, "expression", anyOrNil(pp.parsePrimaryOrVar())))
	}

	return p.parseWrappedCSV(parseOption, tokens.COMMA, false)
}

// _parse_key_value_option
func tsqlParseKeyValueOption(p *Parser) *exp.Expression {
	this := p.parsePrimaryOrVar()
	var expression *exp.Expression
	if p.matchNA(tokens.L_PAREN) {
		expression = p.parseWrapped((*Parser).parseString, false)
	}

	return exp.New(exp.XMLKeyValueOption, "this", anyOrNil(this), "expression", anyOrNil(expression))
}

// _parse_for_clause_option
func tsqlParseForClauseOption(p *Parser, options map[string][][]string) *exp.Expression {
	this := p.parseVarFromOptions(options, false)
	if this == nil {
		this = tsqlParseKeyValueOption(p)
	}
	return p.expr(exp.New(exp.QueryOption, "this", anyOrNil(this)))
}

// _parse_for
func tsqlParseFor(p *Parser) *exp.Expression {
	if p.matchPair(tokens.FOR, tokens.XML) {
		return p.expr(exp.New(exp.ForClause,
			"kind", "XML",
			"expressions", exp.ToList(p.parseCSV(func(pp *Parser) *exp.Expression {
				return tsqlParseForClauseOption(pp, tsqlForXMLOptions)
			})),
		))
	}

	if p.matchPair(tokens.FOR, tokens.JSON) {
		return p.expr(exp.New(exp.ForClause,
			"kind", "JSON",
			"expressions", exp.ToList(p.parseCSV(func(pp *Parser) *exp.Expression {
				return tsqlParseForClauseOption(pp, tsqlForJSONOptions)
			})),
		))
	}

	// FOR BROWSE — bare keyword, no options. BROWSE has no dedicated TokenType.
	if p.matchTextSeq("FOR", "BROWSE") {
		return p.expr(exp.New(exp.ForClause, "kind", "BROWSE"))
	}

	return nil
}

// _parse_create (named so the fabric subclass can call it as super()).
func tsqlParseCreate(p *Parser) *exp.Expression {
	create := p.parseCreateBase()

	if create != nil && create.Is(exp.Create) {
		table := create.This()
		if table != nil && table.Is(exp.Schema) {
			table = table.This()
		}
		if table != nil && table.Is(exp.Table) && table.This() != nil &&
			truthy(table.This().Get("temporary")) {
			if !truthy(create.Get("properties")) {
				create.Set("properties", exp.New(exp.Properties, "expressions", []any{}))
			}

			create.GetExpr("properties").Append("expressions", exp.New(exp.TemporaryProperty))
		}
	}

	return create
}

func init() {
	RegisterDialect("tsql", &Overrides{
		// QUERY_MODIFIER_PARSERS
		QueryModifierParsers: map[tokens.TokenType]func(p *Parser) (string, any){
			tokens.OPTION: func(p *Parser) (string, any) {
				options := tsqlParseOptions(p)
				if options == nil {
					return "options", nil
				}
				return "options", exp.ToList(options)
			},
			tokens.FOR: func(p *Parser) (string, any) {
				return "for_", anyOrNil(tsqlParseFor(p))
			},
		},

		// FUNCTIONS
		Functions: map[string]func(p *Parser, args []any) *exp.Expression{
			"COUNT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Count, "this", seqGetA(args, 0), "expressions", sliceFrom(args, 1), "big_int", false)
			},
			"COUNT_BIG": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Count, "this", seqGetA(args, 0), "expressions", sliceFrom(args, 1), "big_int", true)
			},
			"DATEADD":           buildDateDelta(exp.DateAdd, tsqlDateDeltaInterval, "", false),
			"DATEDIFF":          tsqlBuildDateDelta(exp.DateDiff, tsqlDateDeltaInterval, false),
			"DATEDIFF_BIG":      tsqlBuildDateDelta(exp.DateDiff, tsqlDateDeltaInterval, true),
			"DATENAME":          tsqlBuildFormattedTime(exp.TimeToStr, true),
			"DATETIMEFROMPARTS": tsqlBuildDatetimefromparts,
			"EOMONTH":           tsqlBuildEomonth,
			"FORMAT":            tsqlBuildFormat,
			"HASHBYTES":         tsqlBuildHashbytes,
			"ISNULL": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Coalesce, "this", seqGetA(args, 0), "expressions", sliceFrom(args, 1), "is_null", true)
			},
			"JSON_QUERY": tsqlBuildJSONQuery,
			"JSON_VALUE": func(p *Parser, args []any) *exp.Expression {
				return p.buildExtractJSONWithPath(exp.JSONExtractScalar, args)
			},
			"LEN":       tsqlBuildWithArgAsText(exp.Length),
			"LEFT":      tsqlBuildWithArgAsText(exp.Left),
			"RIGHT":     tsqlBuildWithArgAsText(exp.Right),
			"PARSENAME": tsqlBuildParsename,
			"SQUARE": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Pow, "this", seqGetA(args, 0), "expression", literalNumber("2"))
			},
			"TIMEFROMPARTS": tsqlBuildTimefromparts,
			"DATETRUNC":     tsqlBuildDatetrunc,
		},

		// STATEMENT_PARSERS
		StatementParsers: map[tokens.TokenType]func(p *Parser) *exp.Expression{
			tokens.DECLARE: func(p *Parser) *exp.Expression { return p.tsqlParseDeclare() },
			tokens.EXECUTE: tsqlParseExecute,
		},

		// RANGE_PARSERS
		RangeParsers: map[tokens.TokenType]func(p *Parser, this *exp.Expression) *exp.Expression{
			tokens.DCOLON: func(p *Parser, this *exp.Expression) *exp.Expression {
				expression := p.parseFunction(false, true, false)
				if expression == nil {
					expression = p.parseVar(true, nil, false)
				}
				return p.expr(exp.New(exp.ScopeResolution, "this", this, "expression", anyOrNil(expression)))
			},
		},

		// NO_PAREN_FUNCTION_PARSERS
		NoParenFunctionParsers: map[string]func(p *Parser) *exp.Expression{
			"NEXT": func(p *Parser) *exp.Expression { return p.tsqlParseNextValueFor() },
		},

		// FUNCTION_PARSERS
		FunctionParsers: map[string]func(p *Parser) *exp.Expression{
			"JSON_ARRAYAGG": func(p *Parser) *exp.Expression {
				return p.expr(exp.New(exp.JSONArrayAgg,
					"this", anyOrNil(p.parseBitwise()),
					"order", anyOrNil(p.parseOrder(nil, false)),
					"null_handling", p.parseOnHandling("NULL", "NULL", "ABSENT"),
				))
			},
			"DATEPART": tsqlParseDatepart,
		},

		// COLUMN_OPERATORS: the DCOLON (::) operator serves as a scope
		// resolution (exp.ScopeResolution) operator in T-SQL
		ColumnOperators: map[tokens.TokenType]func(p *Parser, this, field *exp.Expression) *exp.Expression{
			tokens.DCOLON: func(p *Parser, this, to *exp.Expression) *exp.Expression {
				if to != nil && to.Is(exp.DataType) && to.Get("this") != exp.DTypeUSERDEFINED {
					return p.expr(exp.New(exp.Cast, "this", this, "to", to))
				}
				return p.expr(exp.New(exp.ScopeResolution, "this", this, "expression", to))
			},
		},

		// _parse_alter_table_set
		ParseAlterTableSet: func(p *Parser) *exp.Expression {
			return p.parseWrapped((*Parser).parseAlterTableSetBase, false)
		},

		// _parse_wrapped_select
		ParseWrappedSelect: func(p *Parser, table bool) *exp.Expression {
			if p.match(tokens.MERGE) {
				comments := p.prevComments
				merge := p.parseMerge()
				merge.AddComments(comments, true)
				return merge
			}

			return p.parseWrappedSelectBase(table)
		},

		// _parse_dcolon
		ParseDcolon: func(p *Parser) *exp.Expression {
			// We want to use _parse_types() if the first token after :: is a known type,
			// otherwise we could parse something like x::varchar(max) into a function
			if p.matchSetNA(p.settings.TypeTokens) {
				return p.parseTypes(false, false, true, false)
			}

			if function := p.parseFunction(false, true, false); function != nil {
				return function
			}
			return p.parseTypes(false, false, true, false)
		},

		// _parse_projections
		//
		// T-SQL supports the syntax alias = expression in the SELECT's projection list,
		// so we transform all parsed Selects to convert their EQ projections into Aliases.
		//
		// See: https://learn.microsoft.com/en-us/sql/t-sql/queries/select-clause-transact-sql?view=sql-server-ver16#syntax
		ParseProjections: func(p *Parser) ([]*exp.Expression, []*exp.Expression) {
			projections, _ := p.parseProjectionsBase()
			out := make([]*exp.Expression, 0, len(projections))
			for _, projection := range projections {
				if projection.IsExactly(exp.EQ) && projection.This().Is(exp.Column) {
					out = append(out, tsqlAlias(projection.Expr(), projection.This().ThisValue()))
				} else {
					out = append(out, projection)
				}
			}
			return out, nil
		},

		// _parse_commit_or_rollback
		//
		// Applies to SQL Server and Azure SQL Database:
		// COMMIT [ { TRAN | TRANSACTION } [ transaction_name | @tran_name_variable ] ]
		//     [ WITH ( DELAYED_DURABILITY = { OFF | ON } ) ]
		// ROLLBACK { TRAN | TRANSACTION }
		//     [ transaction_name | @tran_name_variable | savepoint_name | @savepoint_variable ]
		ParseCommitOrRollback: func(p *Parser) *exp.Expression {
			rollback := p.prev.Type == tokens.ROLLBACK

			p.matchTexts(map[string]bool{"TRAN": true, "TRANSACTION": true})
			this := p.parseIdVar(true, nil)

			if rollback {
				return p.expr(exp.New(exp.Rollback, "this", anyOrNil(this)))
			}

			var durability any
			if p.matchPair(tokens.WITH, tokens.L_PAREN) {
				p.matchTextSeq("DELAYED_DURABILITY")
				p.match(tokens.EQ)

				if p.matchTextSeq("OFF") {
					durability = false
				} else {
					p.match(tokens.ON)
					durability = true
				}

				p.matchRParen()
			}

			return p.expr(exp.New(exp.Commit, "this", anyOrNil(this), "durability", durability))
		},

		// _parse_transaction
		//
		// Applies to SQL Server and Azure SQL Database:
		// BEGIN { TRAN | TRANSACTION }
		// [ { transaction_name | @tran_name_variable } [ WITH MARK [ 'description' ] ] ]
		ParseTransaction: func(p *Parser) *exp.Expression {
			if p.matchTexts(map[string]bool{"TRAN": true, "TRANSACTION": true}) {
				transaction := p.expr(exp.New(exp.Transaction, "this", anyOrNil(p.parseIdVar(true, nil))))
				if p.matchTextSeq("WITH", "MARK") {
					transaction.Set("mark", anyOrNil(p.parseString()))
				}

				return transaction
			}

			return p.parseAsCommand(p.prev)
		},

		// _parse_returns
		ParseReturns: func(p *Parser) *exp.Expression {
			// RETURNS_TABLE_TOKENS = ID_VAR_TOKENS - {TABLE, *TYPE_TOKENS}
			returnsTableTokens := make(map[tokens.TokenType]bool, len(p.settings.IdVarTokens))
			for tt := range p.settings.IdVarTokens {
				if tt == tokens.TABLE || p.settings.TypeTokens[tt] {
					continue
				}
				returnsTableTokens[tt] = true
			}

			table := p.parseIdVar(false, returnsTableTokens)
			returns := p.parseReturnsBase()
			returns.Set("table", anyOrNil(table))
			return returns
		},

		// _parse_convert
		ParseConvert: func(p *Parser, strict bool, safe any) *exp.Expression {
			this := p.parseTypes(false, false, true, false)
			p.match(tokens.COMMA)
			args := []any{anyOrNil(this)}
			for _, arg := range p.parseCSV((*Parser).parseAssignment) {
				args = append(args, arg)
			}
			convert := exp.FromArgList(exp.Convert, args)
			convert.Set("safe", safe)
			return convert
		},

		// _parse_column_def
		ParseColumnDef: func(p *Parser, this *exp.Expression, computedColumn bool) *exp.Expression {
			this = p.parseColumnDefBase(this, computedColumn)
			if this == nil {
				return nil
			}
			if p.match(tokens.EQ) {
				this.Set("default", anyOrNil(p.parseDisjunction()))
			}
			if p.matchTexts(tsqlColumnDefinitionModes) {
				this.Set("output", p.prev.Text)
			}
			return this
		},

		// _parse_user_defined_function
		ParseUserDefinedFunction: func(p *Parser, kind tokens.TokenType) *exp.Expression {
			this := p.parseUserDefinedFunctionBase(kind)

			if kind == tokens.FUNCTION || (this != nil && this.Is(exp.UserDefinedFunction)) {
				return this
			}

			if kind == tokens.PROCEDURE && this != nil {
				expressions := exp.ToList(this.Expressions())
				if len(expressions) == 0 &&
					!p.matchSetNA(map[tokens.TokenType]bool{tokens.ALIAS: true, tokens.WITH: true}) {
					expressions = exp.ToList(p.parseCSV((*Parser).parseFunctionParameter))
				}

				procThis := this
				if !this.Is(exp.Table) {
					procThis = this.This()
				}
				return p.expr(exp.New(exp.StoredProcedure,
					"this", procThis,
					"expressions", expressions,
					"wrapped", this.Get("wrapped"),
				))
			}

			return p.expr(exp.New(exp.UserDefinedFunction, "this", anyOrNil(this)))
		},

		// _parse_into
		ParseInto: func(p *Parser) *exp.Expression {
			into := p.parseIntoBase()

			if into != nil && into.Is(exp.Into) {
				if table := into.Find(exp.Table); table != nil {
					tableIdentifier := table.This()
					if tableIdentifier != nil && truthy(tableIdentifier.Get("temporary")) {
						// Promote the temporary property from the Identifier to the Into expression
						into.Set("temporary", true)
					}
				}
			}

			return into
		},

		// _parse_id_var
		ParseIdVar: func(p *Parser, anyToken bool, tokenSet map[tokens.TokenType]bool) *exp.Expression {
			isTemporary := p.match(tokens.HASH)
			isGlobal := isTemporary && p.match(tokens.HASH)

			this := p.parseIdVarBase(anyToken, tokenSet)
			if this != nil {
				if isGlobal {
					this.Set("global_", true)
				} else if isTemporary {
					this.Set("temporary", true)
				}
			}

			return this
		},

		// _parse_table_parts
		ParseTableParts: func(p *Parser, schema, isDBReference, wildcard, fast bool) *exp.Expression {
			table := p.parseTablePartsBase(schema, isDBReference, wildcard, fast)
			if table != nil && table.Is(exp.Table) && table.This() != nil && table.This().Is(exp.Identifier) {
				tableName := table.Name()
				if strings.HasPrefix(tableName, "##") {
					table.This().Set("this", tableName[2:])
					table.This().Set("global_", true)
				} else if strings.HasPrefix(tableName, "#") {
					table.This().Set("this", tableName[1:])
					table.This().Set("temporary", true)
				}
			}

			return table
		},

		// _parse_create
		ParseCreate: tsqlParseCreate,

		// _parse_if
		ParseIf: func(p *Parser) *exp.Expression {
			this := p.parseCondition()
			true_ := p.parseBlock()

			var false_ *exp.Expression
			if p.match(tokens.ELSE) {
				false_ = p.parseBlock()
			}

			return p.expr(exp.New(exp.IfBlock, "this", anyOrNil(this), "true", anyOrNil(true_), "false", anyOrNil(false_)))
		},

		// _parse_unique
		ParseUnique: func(p *Parser) *exp.Expression {
			var this *exp.Expression
			if p.matchTexts(map[string]bool{"CLUSTERED": true, "NONCLUSTERED": true}) {
				this = p.constraintParser(strings.ToUpper(p.prev.Text))
			} else {
				this = p.parseSchema(p.parseIdVar(false, nil))
			}

			return p.expr(exp.New(exp.UniqueColumnConstraint, "this", anyOrNil(this)))
		},

		// _parse_update
		ParseUpdate: func(p *Parser) *exp.Expression {
			expression := p.parseUpdateBase()
			if options := tsqlParseOptions(p); options != nil {
				expression.Set("options", exp.ToList(options))
			}
			return expression
		},

		// _parse_partition
		ParsePartition: func(p *Parser) *exp.Expression {
			if !p.matchTextSeq("WITH", "(", "PARTITIONS") {
				return nil
			}

			parseRange := func(pp *Parser) *exp.Expression {
				low := pp.parseBitwise()
				var high *exp.Expression
				if pp.matchTextSeq("TO") {
					high = pp.parseBitwise()
				}

				if high != nil {
					return pp.expr(exp.New(exp.PartitionRange, "this", anyOrNil(low), "expression", high))
				}
				return low
			}

			partition := p.expr(exp.New(exp.Partition,
				"expressions", exp.ToList(p.parseWrappedCSV(parseRange, tokens.COMMA, false))))

			p.matchRParen()

			return partition
		},

		// _parse_alter_table_alter
		ParseAlterTableAlter: func(p *Parser) *exp.Expression {
			expression := p.parseAlterTableAlterBase()

			if expression != nil {
				collation := expression.GetExpr("collate")
				if collation != nil && collation.Is(exp.Column) && collation.This() != nil &&
					collation.This().Is(exp.Identifier) {
					identifier := collation.This()
					collation.Set("this", exp.New(exp.Var, "this", identifier.Name()))
				}
			}

			return expression
		},

		// _parse_primary_key_part
		ParsePrimaryKeyPart: func(p *Parser) *exp.Expression {
			return p.parseOrdered(nil)
		},
	})
}
