// Port of sqlglot/parsers/bigquery.py (BigQueryParser): module-level builders
// and method overrides. All class-level data tables are generated in
// settings_gen.go; only functions are ported here.

package parser

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// _build_contains_substring
func bigqueryBuildContainsSubstring(p *Parser, args []any) *exp.Expression {
	this := exp.New(exp.Lower, "this", seqGetA(args, 0))
	expr := exp.New(exp.Lower, "this", seqGetA(args, 1))
	return exp.New(exp.Contains, "this", this, "expression", expr, "json_scope", seqGetA(args, 2))
}

// _build_date
func bigqueryBuildDate(p *Parser, args []any) *exp.Expression {
	if len(args) == 3 {
		return exp.FromArgList(exp.DateFromParts, args)
	}
	return exp.FromArgList(exp.Date, args)
}

// build_date_diff
func bigqueryBuildDateDiff(p *Parser, args []any) *exp.Expression {
	expr := exp.New(exp.DateDiff,
		"this", seqGetA(args, 0),
		"expression", seqGetA(args, 1),
		"unit", seqGetA(args, 2),
		"date_part_boundary", true,
	)

	unit := expr.GetExpr("unit")
	if unit.Is(exp.Var) && strings.ToUpper(unit.Name()) == "WEEK" {
		expr.Set("unit", exp.New(exp.WeekStart, "this", exp.NewVar("SUNDAY")))
	}

	return expr
}

// _build_datetime
func bigqueryBuildDatetime(p *Parser, args []any) *exp.Expression {
	if len(args) == 1 {
		return exp.FromArgList(exp.TsOrDsToDatetime, args)
	}
	if len(args) == 2 {
		return exp.FromArgList(exp.Datetime, args)
	}
	return exp.FromArgList(exp.TimestampFromParts, args)
}

// _build_extract_json_with_default_path
func bigqueryBuildExtractJSONWithDefaultPath(kind exp.Kind) func(p *Parser, args []any) *exp.Expression {
	return func(p *Parser, args []any) *exp.Expression {
		if len(args) == 1 {
			args = append(args, literalString("$"))
		}
		return p.buildExtractJSONWithPath(kind, args)
	}
}

// _build_format_time
func bigqueryBuildFormatTime(kind exp.Kind) func(p *Parser, args []any) *exp.Expression {
	return func(p *Parser, args []any) *exp.Expression {
		formattedTime := buildFormattedTime(exp.TimeToStr, "", nil)(p, []any{
			exp.New(kind, "this", seqGetA(args, 1)), seqGetA(args, 0),
		})
		formattedTime.Set("zone", seqGetA(args, 2))
		return formattedTime
	}
}

// _build_json_strip_nulls
func bigqueryBuildJSONStripNulls(p *Parser, args []any) *exp.Expression {
	expression := exp.New(exp.JSONStripNulls, "this", seqGetA(args, 0))
	for _, arg := range sliceFrom(args, 1) {
		if e := asExpr(arg); e.Is(exp.Kwarg) {
			expression.Set(strings.ToLower(e.This().Name()), arg)
		} else {
			expression.Set("expression", arg)
		}
	}
	return expression
}

// _build_levenshtein
func bigqueryBuildLevenshtein(p *Parser, args []any) *exp.Expression {
	maxDist := asExpr(seqGetA(args, 2))
	var maxDistArg any
	if maxDist != nil {
		maxDistArg = anyOrNil(maxDist.Expr())
	}
	return exp.New(exp.Levenshtein,
		"this", seqGetA(args, 0),
		"expression", seqGetA(args, 1),
		"max_dist", maxDistArg,
	)
}

// _build_parse_timestamp
func bigqueryBuildParseTimestamp(p *Parser, args []any) *exp.Expression {
	this := buildFormattedTime(exp.StrToTime, "", nil)(p, []any{seqGetA(args, 1), seqGetA(args, 0)})
	this.Set("zone", seqGetA(args, 2))
	return this
}

// _build_regexp_extract (defaultGroup nil mirrors Python None)
func bigqueryBuildRegexpExtract(kind exp.Kind, defaultGroup func() *exp.Expression) func(p *Parser, args []any) *exp.Expression {
	return func(p *Parser, args []any) *exp.Expression {
		group := false
		if pattern := asExpr(seqGetA(args, 1)); pattern != nil {
			// Python: re.compile(args[1].name).groups == 1 (re.error -> False)
			if re, err := regexp.Compile(pattern.Name()); err == nil {
				group = re.NumSubexp() == 1
			}
		}

		var groupArg any
		if group {
			groupArg = literalNumber("1")
		} else if defaultGroup != nil {
			groupArg = defaultGroup()
		}

		pairs := []any{
			"this", seqGetA(args, 0),
			"expression", seqGetA(args, 1),
			"position", seqGetA(args, 2),
			"occurrence", seqGetA(args, 3),
			"group", groupArg,
		}
		if kind == exp.RegexpExtract {
			pairs = append(pairs, "null_if_pos_overflow", p.flags.RegexpExtractPositionOverflowReturnsNull)
		}
		return exp.New(kind, pairs...)
	}
}

// _build_time
func bigqueryBuildTime(p *Parser, args []any) *exp.Expression {
	if len(args) == 1 {
		return exp.New(exp.TsOrDsToTime, "this", args[0])
	}
	if len(args) == 2 {
		return exp.FromArgList(exp.Time, args)
	}
	return exp.FromArgList(exp.TimeFromParts, args)
}

// _build_timestamp
func bigqueryBuildTimestamp(p *Parser, args []any) *exp.Expression {
	timestamp := exp.FromArgList(exp.Timestamp, args)
	timestamp.Set("with_tz", true)
	return timestamp
}

// _build_to_hex
func bigqueryBuildToHex(p *Parser, args []any) *exp.Expression {
	arg := asExpr(seqGetA(args, 0))
	if arg.Is(exp.MD5Digest) {
		return exp.New(exp.MD5, "this", arg.ThisValue())
	}
	return exp.New(exp.LowerHex, "this", anyOrNil(arg))
}

// _DOMAIN_DOT: placeholder; cannot occur in a SQL identifier
const bigqueryDomainDot = "\x00"

// split_num_words (helper.py): split and left-pad with nils to minNumWords.
func bigquerySplitNumWords(value, sep string, minNumWords int) []*string {
	words := strings.Split(value, sep)
	result := make([]*string, 0, len(words))
	if len(words) < minNumWords {
		result = append(result, make([]*string, minNumWords-len(words))...)
	}
	for _, w := range words {
		w := w
		result = append(result, &w)
	}
	return result
}

// _split_qualified_name
func bigquerySplitQualifiedName(name string, minNumWords int) []*string {
	// A dotted reference (e.g. `project.dataset.table`) is split into a fixed
	// number of parts, the first of which is the project. Domain-scoped
	// (legacy) project IDs have the form `domain.com:project-id`, where the
	// dots belong to the domain, not the path - and a project ID itself can't
	// contain dots, so every such dot precedes the colon. Mask those, then let
	// split_num_words split and pad as usual, to avoid corrupting the project
	// ID.
	colon := strings.Index(name, ":")
	if colon != -1 && strings.Contains(name[:colon], ".") {
		masked := strings.ReplaceAll(name[:colon], ".", bigqueryDomainDot) + name[colon:]
		parts := bigquerySplitNumWords(masked, ".", minNumWords)
		for _, p := range parts {
			if p != nil {
				*p = strings.ReplaceAll(*p, bigqueryDomainDot, ".")
			}
		}
		return parts
	}

	return bigquerySplitNumWords(name, ".", minNumWords)
}

// MAKE_INTERVAL_KWARGS
var bigqueryMakeIntervalKwargs = []string{"year", "month", "day", "hour", "minute", "second"}

// DASHED_TABLE_PART_FOLLOW_TOKENS
var bigqueryDashedTablePartFollowTokens = map[tokens.TokenType]bool{
	tokens.DOT:     true,
	tokens.L_PAREN: true,
	tokens.R_PAREN: true,
}

// BRACKET_OFFSETS
var bigqueryBracketOffsets = map[string]struct {
	offset int
	safe   bool
}{
	"OFFSET":       {0, false},
	"ORDINAL":      {1, false},
	"SAFE_OFFSET":  {0, true},
	"SAFE_ORDINAL": {1, true},
}

// _parse_for_in
func bigqueryParseForIn(p *Parser) *exp.Expression {
	index := p.index
	this := p.parseRange(nil)
	p.matchTextSeq("DO")
	if p.match(tokens.COMMAND) {
		p.retreat(index)
		return p.parseAsCommand(p.prev)
	}
	return p.expr(exp.New(exp.ForIn, "this", this, "expression", p.parseStatement()))
}

// _parse_table_part
func bigqueryParseTablePart(p *Parser, schema bool) *exp.Expression {
	this := p.parseTablePartBase(schema)
	if this == nil {
		this = p.parseNumber()
	}

	// https://cloud.google.com/bigquery/docs/reference/standard-sql/lexical#table_names
	if this.Is(exp.Identifier) {
		tableName := this.Name()
		for p.matchNA(tokens.DASH) && p.next.Valid() {
			start := p.curr
			startIndex := p.index
			for p.isConnected() && !p.matchSetNA(bigqueryDashedTablePartFollowTokens) {
				p.advance(1)
			}

			if startIndex == p.index {
				break
			}

			tableName += p.findSQL(start, p.prev)
		}

		this = exp.New(exp.Identifier, "this", tableName, "quoted", this.Get("quoted")).
			UpdatePositionsFrom(this)
	} else if this.Is(exp.Literal) {
		tableName := this.Name()

		if p.isConnected() && p.parseVar(true, nil, false) != nil {
			tableName += p.prev.Text
		}

		this = exp.New(exp.Identifier, "this", tableName, "quoted", true).
			UpdatePositionsFrom(this)
	}

	return this
}

// _parse_table_parts
func bigqueryParseTableParts(p *Parser, schema, isDBReference, wildcard, fast bool) *exp.Expression {
	table := p.parseTablePartsBase(schema, isDBReference, true, fast)

	if !table.Is(exp.Table) {
		return table
	}

	// proj-1.db.tbl -- `1.` is tokenized as a float so we need to unravel it here
	if table.Text("catalog") == "" {
		if table.Text("db") != "" {
			previousDB := table.GetExpr("db")
			parts := strings.Split(table.Text("db"), ".")
			if len(parts) == 2 && !previousDB.GetBool("quoted") {
				table.Set("catalog", exp.New(exp.Identifier, "this", parts[0]).UpdatePositionsFrom(previousDB))
				table.Set("db", exp.New(exp.Identifier, "this", parts[1]).UpdatePositionsFrom(previousDB))
			}
		} else {
			previousThis := table.This()
			parts := strings.Split(table.Name(), ".")
			if len(parts) == 2 && !table.This().GetBool("quoted") {
				table.Set("db", exp.New(exp.Identifier, "this", parts[0]).UpdatePositionsFrom(previousThis))
				table.Set("this", exp.New(exp.Identifier, "this", parts[1]).UpdatePositionsFrom(previousThis))
			}
		}
	}

	var alias *exp.Expression
	if table.This().Is(exp.Identifier) && bigqueryAnyPartHasDot(tableParts(table)) {
		alias = table.This()

		var names []string
		for _, part := range tableParts(table) {
			names = append(names, part.Name())
		}
		split := bigquerySplitQualifiedName(strings.Join(names, "."), 3)
		idents := make([]*exp.Expression, len(split))
		quoted := true
		for i, s := range split {
			if s != nil {
				idents[i] = exp.ToIdentifier(*s, &quoted)
			}
		}
		catalog, db, thisID := idents[0], idents[1], idents[2]
		rest := idents[3:]

		for _, part := range []*exp.Expression{catalog, db, thisID} {
			if part != nil {
				part.UpdatePositionsFrom(table.This())
			}
		}

		this := thisID
		if len(rest) > 0 && this != nil {
			this = exp.DotBuild(append([]*exp.Expression{this}, rest...)...)
		}

		table = exp.New(exp.Table,
			"this", anyOrNil(this),
			"db", anyOrNil(db),
			"catalog", anyOrNil(catalog),
			"pivots", table.Get("pivots"),
		)
		table.Meta()["quoted_table"] = true
	}

	// The `INFORMATION_SCHEMA` views in BigQuery need to be qualified by a region or
	// dataset, so if the project identifier is omitted we need to fix the ast so that
	// the `INFORMATION_SCHEMA.X` bit is represented as a single (quoted) Identifier.
	// Otherwise, we wouldn't correctly qualify a `Table` node that references these
	// views, because it would seem like the "catalog" part is set, when it'd actually
	// be the region/dataset. Merging the two identifiers into a single one is done to
	// avoid producing a 4-part Table reference, which would cause issues in the schema
	// module, when there are 3-part table names mixed with information schema views.
	//
	// See: https://cloud.google.com/bigquery/docs/information-schema-intro#syntax
	parts := tableParts(table)
	if len(parts) > 1 && strings.ToUpper(parts[len(parts)-2].Name()) == "INFORMATION_SCHEMA" {
		// We need to alias the table here to avoid breaking existing qualified columns.
		// This is expected to be safe, because if there's an actual alias coming up in
		// the token stream, it will overwrite this one. If there isn't one, we are only
		// exposing the name that can be used to reference the view explicitly (a no-op).
		aliasIdent := alias
		if aliasIdent == nil {
			aliasIdent = parts[len(parts)-1]
		}
		table.Set("alias", exp.New(exp.TableAlias, "this", aliasIdent))

		infoSchemaView := parts[len(parts)-2].Name() + "." + parts[len(parts)-1].Name()
		newThis := exp.New(exp.Identifier, "this", infoSchemaView, "quoted", true)
		meta := newThis.Meta()
		meta["line"] = parts[len(parts)-2].MetaGet("line")
		meta["col"] = parts[len(parts)-1].MetaGet("col")
		meta["start"] = parts[len(parts)-2].MetaGet("start")
		meta["end"] = parts[len(parts)-1].MetaGet("end")
		table.Set("this", newThis)
		table.Set("db", anyOrNil(bigquerySeqGetNeg(parts, -3)))
		table.Set("catalog", anyOrNil(bigquerySeqGetNeg(parts, -4)))
	}

	return table
}

// bigquerySeqGetNeg mirrors helper.seq_get with Python negative indexing.
func bigquerySeqGetNeg(list []*exp.Expression, index int) *exp.Expression {
	if index < 0 {
		index += len(list)
	}
	if index >= 0 && index < len(list) {
		return list[index]
	}
	return nil
}

func bigqueryAnyPartHasDot(parts []*exp.Expression) bool {
	for _, p := range parts {
		if strings.Contains(p.Name(), ".") {
			return true
		}
	}
	return false
}

// _parse_column
func bigqueryParseColumn(p *Parser) *exp.Expression {
	column := p.parseColumnBase()
	if column.Is(exp.Column) {
		parts := columnParts(column)
		if bigqueryAnyPartHasDot(parts) {
			var names []string
			for _, part := range parts {
				names = append(names, part.Name())
			}
			split := bigquerySplitQualifiedName(strings.Join(names, "."), 4)
			idents := make([]*exp.Expression, len(split))
			quoted := true
			for i, s := range split {
				if s != nil {
					idents[i] = exp.ToIdentifier(*s, &quoted)
				}
			}
			catalog, db, table, this := idents[0], idents[1], idents[2], idents[3]
			rest := idents[4:]

			if len(rest) > 0 && this != nil {
				this = exp.DotBuild(append([]*exp.Expression{this}, rest...)...)
			}

			column = exp.New(exp.Column,
				"this", anyOrNil(this),
				"table", anyOrNil(table),
				"db", anyOrNil(db),
				"catalog", anyOrNil(catalog),
			)
			column.Meta()["quoted_column"] = true
		}
	}

	return column
}

// _parse_cluster_property
func bigqueryParseClusterProperty(p *Parser) *exp.Expression {
	return p.expr(exp.New(exp.ClusterProperty,
		"expressions", p.parseCSV((*Parser).parseColumn),
	))
}

// _parse_json_object
func bigqueryParseJSONObject(p *Parser, agg bool) *exp.Expression {
	jsonObject := p.parseJSONObjectBase(false)
	arrayKvPair := seqGet(jsonObject.Expressions(), 0)

	// Converts BQ's "signature 2" of JSON_OBJECT into SQLGlot's canonical representation
	// https://cloud.google.com/bigquery/docs/reference/standard-sql/json_functions#json_object_signature2
	if arrayKvPair != nil && arrayKvPair.This().Is(exp.Array) && arrayKvPair.Expr().Is(exp.Array) {
		keys := arrayKvPair.This().Expressions()
		values := arrayKvPair.Expr().Expressions()

		var pairs []any
		for i := 0; i < len(keys) && i < len(values); i++ {
			pairs = append(pairs, exp.New(exp.JSONKeyValue, "this", keys[i], "expression", values[i]))
		}
		jsonObject.Set("expressions", pairs)
	}

	return jsonObject
}

// _parse_bracket
func bigqueryParseBracket(p *Parser, this *exp.Expression) *exp.Expression {
	bracket := p.parseBracketBase(this)

	if bracket.Is(exp.Array) {
		bracket.Set("struct_name_inheritance", true)
	}

	if this == bracket {
		return bracket
	}

	if bracket.Is(exp.Bracket) {
		for _, expression := range bracket.Expressions() {
			name := strings.ToUpper(expression.Name())

			expressions := expression.Expressions()

			offsets, known := bigqueryBracketOffsets[name]
			if !known || len(expressions) == 0 {
				break
			}

			bracket.Set("offset", offsets.offset)
			bracket.Set("safe", offsets.safe)
			expression.Replace(expressions[0])
		}
	}

	return bracket
}

// _parse_unnest
func bigqueryParseUnnest(p *Parser, withAlias bool) *exp.Expression {
	unnest := p.parseUnnestBase(withAlias)

	if unnest == nil {
		return nil
	}

	unnestExpr := seqGet(unnest.Expressions(), 0)
	if unnestExpr != nil {
		// Python annotates unnest_expr with optimizer.annotate_types (not
		// ported); cast/array-literal-only behavior below.
		//
		// Unnesting a nested array (i.e array of structs) explodes the
		// top-level struct fields, in contrast to other dialects such as
		// DuckDB which flattens only the array by default.
		if bigqueryIsArrayOfStructs(unnestExpr) {
			unnest.Set("explode_array", true)
		}
	}

	return unnest
}

// bigqueryIsArrayOfStructs approximates annotate_types for the unnest check.
func bigqueryIsArrayOfStructs(e *exp.Expression) bool {
	if t := e.Type(); t != nil {
		if dt, _ := t.Get("this").(exp.DType); dt == exp.DTypeARRAY {
			for _, el := range t.Expressions() {
				if eldt, _ := el.Get("this").(exp.DType); eldt == exp.DTypeSTRUCT {
					return true
				}
			}
		}
		return false
	}
	if e.IsExactly(exp.Array) {
		for _, el := range e.Expressions() {
			if el.Is(exp.Struct) {
				return true
			}
			if elt := el.Type(); elt != nil {
				if dt, _ := elt.Get("this").(exp.DType); dt == exp.DTypeSTRUCT {
					return true
				}
			}
		}
	}
	return false
}

// _parse_make_interval
func bigqueryParseMakeInterval(p *Parser) *exp.Expression {
	expr := exp.New(exp.MakeInterval)

	for _, argKey := range bigqueryMakeIntervalKwargs {
		value := p.parseLambda(false)

		if value == nil {
			break
		}

		// Non-named arguments are filled sequentially, (optionally) followed by named arguments
		// that can appear in any order e.g MAKE_INTERVAL(1, minute => 5, day => 2)
		key := argKey
		if value.Is(exp.Kwarg) {
			key = value.This().Name()
		}

		expr.Set(key, value)

		p.match(tokens.COMMA)
	}

	return expr
}

// _parse_ml (extra kwarg pairs mirror Python **kwargs)
func bigqueryParseML(p *Parser, kind exp.Kind, kwargs ...any) *exp.Expression {
	p.matchTextSeq("MODEL")
	this := p.parseTable(false, false, nil, false, false, false, false)

	p.match(tokens.COMMA)
	p.matchTextSeq("TABLE")

	// Certain functions like ML.FORECAST require a STRUCT argument but not a TABLE/SELECT one
	var expression *exp.Expression
	if !p.matchNA(tokens.STRUCT) {
		expression = p.parseTable(false, false, nil, false, false, false, false)
	}

	p.match(tokens.COMMA)

	pairs := []any{
		"this", anyOrNil(this),
		"expression", anyOrNil(expression),
		"params_struct", anyOrNil(p.parseBitwise()),
	}
	pairs = append(pairs, kwargs...)
	return p.expr(exp.New(kind, pairs...))
}

// _parse_generate
func bigqueryParseGenerate(p *Parser, kind exp.Kind, kwargs ...any) *exp.Expression {
	p.matchTextSeq("MODEL")
	this := p.parseTable(false, false, nil, false, false, false, false)

	p.match(tokens.COMMA)

	var expression *exp.Expression
	if p.matchTextSeq("TABLE") {
		expression = p.parseTable(false, false, nil, false, false, false, false)
	} else if p.matchNA(tokens.L_PAREN) {
		expression = p.parseTable(false, false, nil, false, false, false, false)
	} else {
		expression = p.parseBitwise()
	}

	var paramsStruct any = false
	if p.match(tokens.COMMA) {
		paramsStruct = anyOrNil(p.parseBitwise())
	}

	pairs := []any{
		"this", anyOrNil(this),
		"expression", anyOrNil(expression),
		"params_struct", paramsStruct,
	}
	pairs = append(pairs, kwargs...)
	return p.expr(exp.New(kind, pairs...))
}

// _parse_translate
func bigqueryParseTranslate(p *Parser) *exp.Expression {
	// Check if this is ML.TRANSLATE by looking at previous tokens
	if token := bigqueryTokenAt(p, p.index-4); token.Valid() && strings.ToUpper(token.Text) == "ML" {
		return bigqueryParseML(p, exp.MLTranslate)
	}

	return exp.FromArgList(exp.Translate, exp.ToList(p.parseFunctionArgs(false)))
}

// _parse_forecast
func bigqueryParseForecast(p *Parser) *exp.Expression {
	// Check if this is ML.FORECAST by looking at previous tokens.
	if token := bigqueryTokenAt(p, p.index-4); token.Valid() && strings.ToUpper(token.Text) == "ML" {
		return bigqueryParseML(p, exp.MLForecast)
	}

	// AI.FORECAST is a TVF, where the first argument is either TABLE <table>
	// or a parenthesized query statement, followed by named arguments.
	p.match(tokens.TABLE)
	this := p.parseTable(false, false, nil, false, false, false, false)
	if this == nil {
		p.raiseError("Expected table or query statement", nil)
	}

	expr := p.expr(exp.New(exp.AIForecast, "this", this))
	for p.match(tokens.COMMA) {
		arg := p.parseLambda(false)
		if arg.Is(exp.Kwarg) {
			expr.Set(arg.This().Name(), arg)
		} else {
			p.raiseError(fmt.Sprintf("Expected key => value syntax for AI.FORECAST, got %s", pyExprStr(arg)), nil)
			break
		}
	}

	return expr
}

// bigqueryTokenAt mirrors seq_get(self._tokens, i) with Python indexing.
func bigqueryTokenAt(p *Parser, index int) tokens.Token {
	if index < 0 {
		index += len(p.tokens)
	}
	if index >= 0 && index < len(p.tokens) {
		return p.tokens[index]
	}
	return tokens.Sentinel
}

// _parse_features_at_time
func bigqueryParseFeaturesAtTime(p *Parser) *exp.Expression {
	p.match(tokens.TABLE)
	this := p.parseTable(false, false, nil, false, false, false, false)

	expr := p.expr(exp.New(exp.FeaturesAtTime, "this", this))

	for p.match(tokens.COMMA) {
		arg := p.parseLambda(false)

		// Get the LHS of the Kwarg and set the arg to that value, e.g
		// "num_rows => 1" sets the expr's `num_rows` arg
		if arg != nil {
			expr.Set(arg.This().Name(), arg)
		}
	}

	return expr
}

// _parse_vector_search
func bigqueryParseVectorSearch(p *Parser) *exp.Expression {
	p.match(tokens.TABLE)
	baseTable := p.parseTable(false, false, nil, false, false, false, false)

	p.match(tokens.COMMA)

	columnToSearch := p.parseBitwise()
	p.match(tokens.COMMA)

	p.match(tokens.TABLE)
	queryTable := p.parseTable(false, false, nil, false, false, false, false)

	expr := p.expr(exp.New(exp.VectorSearch,
		"this", anyOrNil(baseTable),
		"column_to_search", anyOrNil(columnToSearch),
		"query_table", anyOrNil(queryTable),
	))

	for p.match(tokens.COMMA) {
		// query_column_to_search can be named argument or positional
		if p.matchNA(tokens.STRING) {
			expr.Set("query_column_to_search", p.parseString())
		} else {
			arg := p.parseLambda(false)
			if arg != nil {
				expr.Set(arg.This().Name(), arg)
			}
		}
	}

	return expr
}

// _parse_export_data
func bigqueryParseExportData(p *Parser) *exp.Expression {
	p.matchTextSeq("DATA")

	var connection any = false
	if p.matchTextSeq("WITH", "CONNECTION") {
		connection = anyOrNil(p.parseTableParts(false, false, false, false))
	}
	options := p.parseProperties(nil)
	var this any = false
	if p.matchTextSeq("AS") {
		this = anyOrNil(p.parseSelect(true, false, true, true))
	}

	return p.expr(exp.New(exp.Export,
		"connection", connection,
		"options", anyOrNil(options),
		"this", this,
	))
}

// _parse_declareitem (base parser.py method; the Go base parser has no
// DECLARE statement support yet, so it lives here)
func bigqueryParseDeclareItem(p *Parser) *exp.Expression {
	p.matchTexts(map[string]bool{"VAR": true, "VARIABLE": true})

	vars := p.parseCSV(func(pp *Parser) *exp.Expression { return pp.parseIdVar(false, nil) })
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
	var deflt any = false
	if p.match(tokens.DEFAULT) || p.match(tokens.EQ) {
		deflt = anyOrNil(p.parseBitwise())
	}

	return p.expr(exp.New(exp.DeclareItem, "this", exp.ToList(vars), "kind", anyOrNil(kind), "default", deflt))
}

// _parse_declare (base parser.py method, see above)
func bigqueryParseDeclare(p *Parser) *exp.Expression {
	start := p.prev
	replace := p.matchTextSeq("OR", "REPLACE")
	expressions := bigqueryTryParseCSV(p, bigqueryParseDeclareItem)

	if len(expressions) == 0 || p.curr.Valid() {
		return p.parseAsCommand(start)
	}

	return p.expr(exp.New(exp.Declare, "expressions", exp.ToList(expressions), "replace", replace))
}

// bigqueryTryParseCSV mirrors _try_parse(lambda: self._parse_csv(m)).
func bigqueryTryParseCSV(p *Parser, parseMethod func(*Parser) *exp.Expression) (result []*exp.Expression) {
	index := p.index
	errorLevel := p.ErrorLevel
	p.ErrorLevel = ErrorLevelImmediate

	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(*ParseError); !ok {
				panic(r)
			}
			result = nil
		}
		if result == nil {
			p.retreat(index)
		}
		p.ErrorLevel = errorLevel
	}()

	return p.parseCSV(parseMethod)
}

// _parse_column_ops
func bigqueryParseColumnOps(p *Parser, this *exp.Expression) *exp.Expression {
	funcIndex := p.index + 1
	this = p.parseColumnOpsBase(this)

	if this.Is(exp.Dot) && this.Expr().Is(exp.Func) {
		prefix := strings.ToUpper(this.This().Name())

		var funcKind exp.Kind
		hasFunc := false
		if prefix == "NET" {
			funcKind, hasFunc = exp.NetFunc, true
		} else if prefix == "SAFE" {
			funcKind, hasFunc = exp.SafeFunc, true
		}

		if hasFunc {
			// Retreat to try and parse a known function instead of an anonymous one,
			// which is parsed by the base column ops parser due to anonymous_func=true
			p.retreat(funcIndex)
			this = exp.New(funcKind, "this", anyOrNil(p.parseFunction(false, true, true)))
		} else if prefix == "AI" || prefix == "ML" {
			// AI.* and ML.* function calls can use custom BigQuery signatures that rely on
			// function parsers, so re-parse the function in non-anonymous mode.
			p.retreat(funcIndex)
			parsed := p.parseFunction(false, true, true)
			if parsed != nil {
				this = p.expr(exp.New(exp.Dot, "this", this.This(), "expression", parsed))
			}
		}
	}

	return this
}

func init() {
	RegisterDialect("bigquery", &Overrides{
		Functions: map[string]func(p *Parser, args []any) *exp.Expression{
			"CONTAINS_SUBSTR": bigqueryBuildContainsSubstring,
			"DATE":            bigqueryBuildDate,
			"DATE_ADD":        buildDateDeltaWithInterval(exp.DateAdd, ""),
			"DATE_DIFF":       bigqueryBuildDateDiff,
			"DATE_SUB":        buildDateDeltaWithInterval(exp.DateSub, ""),
			"DATE_TRUNC": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.DateTrunc,
					"unit", seqGetA(args, 1),
					"this", seqGetA(args, 0),
					"zone", seqGetA(args, 2),
				)
			},
			"DATETIME":                  bigqueryBuildDatetime,
			"DATETIME_ADD":              buildDateDeltaWithInterval(exp.DatetimeAdd, ""),
			"DATETIME_SUB":              buildDateDeltaWithInterval(exp.DatetimeSub, ""),
			"DIV":                       binaryFromFunction(exp.IntDiv),
			"EDIT_DISTANCE":             bigqueryBuildLevenshtein,
			"FORMAT_DATE":               bigqueryBuildFormatTime(exp.TsOrDsToDate),
			"JSON_EXTRACT_SCALAR":       bigqueryBuildExtractJSONWithDefaultPath(exp.JSONExtractScalar),
			"JSON_EXTRACT_ARRAY":        bigqueryBuildExtractJSONWithDefaultPath(exp.JSONExtractArray),
			"JSON_EXTRACT_STRING_ARRAY": bigqueryBuildExtractJSONWithDefaultPath(exp.JSONValueArray),
			"JSON_QUERY": func(p *Parser, args []any) *exp.Expression {
				return p.buildExtractJSONWithPath(exp.JSONExtract, args)
			},
			"JSON_QUERY_ARRAY": bigqueryBuildExtractJSONWithDefaultPath(exp.JSONExtractArray),
			"JSON_STRIP_NULLS": bigqueryBuildJSONStripNulls,
			"JSON_VALUE":       bigqueryBuildExtractJSONWithDefaultPath(exp.JSONExtractScalar),
			"JSON_VALUE_ARRAY": bigqueryBuildExtractJSONWithDefaultPath(exp.JSONValueArray),
			"LENGTH": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Length, "this", seqGetA(args, 0), "binary", true)
			},
			"NORMALIZE_AND_CASEFOLD": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Normalize,
					"this", seqGetA(args, 0), "form", seqGetA(args, 1), "is_casefold", true)
			},
			"TO_HEX": bigqueryBuildToHex,
			"PARSE_DATE": func(p *Parser, args []any) *exp.Expression {
				return buildFormattedTime(exp.StrToDate, "", nil)(p, []any{seqGetA(args, 1), seqGetA(args, 0)})
			},
			"PARSE_TIME": func(p *Parser, args []any) *exp.Expression {
				return buildFormattedTime(exp.ParseTime, "", nil)(p, []any{seqGetA(args, 1), seqGetA(args, 0)})
			},
			"PARSE_TIMESTAMP": bigqueryBuildParseTimestamp,
			"PARSE_DATETIME": func(p *Parser, args []any) *exp.Expression {
				return buildFormattedTime(exp.ParseDatetime, "", nil)(p, []any{seqGetA(args, 1), seqGetA(args, 0)})
			},
			"REGEXP_EXTRACT": bigqueryBuildRegexpExtract(exp.RegexpExtract, nil),
			"REGEXP_SUBSTR":  bigqueryBuildRegexpExtract(exp.RegexpExtract, nil),
			"REGEXP_EXTRACT_ALL": bigqueryBuildRegexpExtract(exp.RegexpExtractAll,
				func() *exp.Expression { return literalNumber("0") }),
			"SHA256": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.SHA2Digest, "this", seqGetA(args, 0), "length", literalNumber("256"))
			},
			"SHA512": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.SHA2, "this", seqGetA(args, 0), "length", literalNumber("512"))
			},
			"SPLIT": func(p *Parser, args []any) *exp.Expression {
				// https://cloud.google.com/bigquery/docs/reference/standard-sql/string_functions#split
				var expression any = asExpr(seqGetA(args, 1))
				if asExpr(expression) == nil {
					expression = literalString(",")
				}
				return exp.New(exp.Split, "this", seqGetA(args, 0), "expression", expression)
			},
			"TIME":          bigqueryBuildTime,
			"TIME_ADD":      buildDateDeltaWithInterval(exp.TimeAdd, ""),
			"TIME_SUB":      buildDateDeltaWithInterval(exp.TimeSub, ""),
			"TIMESTAMP":     bigqueryBuildTimestamp,
			"TIMESTAMP_ADD": buildDateDeltaWithInterval(exp.TimestampAdd, ""),
			"TIMESTAMP_SUB": buildDateDeltaWithInterval(exp.TimestampSub, ""),
			"TIMESTAMP_MICROS": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.UnixToTime, "this", seqGetA(args, 0), "scale", literalNumber("6"))
			},
			"TIMESTAMP_MILLIS": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.UnixToTime, "this", seqGetA(args, 0), "scale", literalNumber("3"))
			},
			"TIMESTAMP_SECONDS": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.UnixToTime, "this", seqGetA(args, 0))
			},
			"TO_JSON": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.JSONFormat,
					"this", seqGetA(args, 0), "options", seqGetA(args, 1), "to_json", true)
			},
			"FORMAT_DATETIME":  bigqueryBuildFormatTime(exp.TsOrDsToDatetime),
			"FORMAT_TIMESTAMP": bigqueryBuildFormatTime(exp.TsOrDsToTimestamp),
			"FORMAT_TIME":      bigqueryBuildFormatTime(exp.TsOrDsToTime),
			"WEEK": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.WeekStart, "this", exp.NewVar(asExpr(seqGetA(args, 0)).Name()))
			},
		},

		FunctionParsers: map[string]func(p *Parser) *exp.Expression{
			"ARRAY": func(p *Parser) *exp.Expression {
				return p.expr(exp.New(exp.Array,
					"expressions", []any{anyOrNil(p.parseStatement())},
					"struct_name_inheritance", true,
				))
			},
			"JSON_ARRAY": func(p *Parser) *exp.Expression {
				return p.expr(exp.New(exp.JSONArray,
					"expressions", p.parseCSV((*Parser).parseBitwise)))
			},
			"MAKE_INTERVAL": bigqueryParseMakeInterval,
			"PREDICT": func(p *Parser) *exp.Expression {
				return bigqueryParseML(p, exp.Predict)
			},
			"TRANSLATE":        bigqueryParseTranslate,
			"FEATURES_AT_TIME": bigqueryParseFeaturesAtTime,
			"GENERATE_EMBEDDING": func(p *Parser) *exp.Expression {
				return bigqueryParseML(p, exp.GenerateEmbedding)
			},
			"GENERATE_TEXT_EMBEDDING": func(p *Parser) *exp.Expression {
				return bigqueryParseML(p, exp.GenerateEmbedding, "is_text", true)
			},
			"GENERATE_TEXT": func(p *Parser) *exp.Expression {
				return bigqueryParseGenerate(p, exp.GenerateText)
			},
			"GENERATE_TABLE": func(p *Parser) *exp.Expression {
				return bigqueryParseGenerate(p, exp.GenerateTable)
			},
			"GENERATE_BOOL": func(p *Parser) *exp.Expression {
				return bigqueryParseGenerate(p, exp.GenerateBool)
			},
			"GENERATE_INT": func(p *Parser) *exp.Expression {
				return bigqueryParseGenerate(p, exp.GenerateInt)
			},
			"GENERATE_DOUBLE": func(p *Parser) *exp.Expression {
				return bigqueryParseGenerate(p, exp.GenerateDouble)
			},
			"VECTOR_SEARCH": bigqueryParseVectorSearch,
			"FORECAST":      bigqueryParseForecast,
		},

		PropertyParsers: map[string]func(p *Parser) any{
			"NOT DETERMINISTIC": func(p *Parser) any {
				return p.expr(exp.New(exp.StabilityProperty, "this", literalString("VOLATILE")))
			},
			"OPTIONS": func(p *Parser) any {
				return p.parseWithProperty()
			},
		},

		ConstraintParsers: map[string]func(p *Parser) *exp.Expression{
			"OPTIONS": func(p *Parser) *exp.Expression {
				return exp.New(exp.Properties, "expressions", ensureList(p.parseWithProperty()))
			},
		},

		StatementParsers: map[tokens.TokenType]func(p *Parser) *exp.Expression{
			tokens.ELSE:    func(p *Parser) *exp.Expression { return p.parseAsCommand(p.prev) },
			tokens.END:     func(p *Parser) *exp.Expression { return p.parseAsCommand(p.prev) },
			tokens.FOR:     bigqueryParseForIn,
			tokens.EXPORT:  bigqueryParseExportData,
			tokens.DECLARE: bigqueryParseDeclare,
		},

		ParseTablePart:       bigqueryParseTablePart,
		ParseTableParts:      bigqueryParseTableParts,
		ParseColumn:          bigqueryParseColumn,
		ParseClusterProperty: bigqueryParseClusterProperty,
		ParseJSONObject:      bigqueryParseJSONObject,
		ParseBracket:         bigqueryParseBracket,
		ParseUnnest:          bigqueryParseUnnest,
		ParseColumnOps:       bigqueryParseColumnOps,
	})
}
