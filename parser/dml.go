package parser

import (
	"strings"

	"github.com/jonathanfulton/sqlglot-go/exp"
	"github.com/jonathanfulton/sqlglot-go/tokens"
)

// This file ports Parser's DML/statement family: COMMENT, blocks, DESCRIBE,
// INSERT (+ helpers), KILL, LOAD, DELETE, UPDATE, USE, UNCACHE, CACHE, the
// simplified PIVOT statement, transactions, ANALYZE, MERGE, SET, TRUNCATE,
// COPY, GRANT and REVOKE.

// ---- Cross-family helpers MISSING from stubs.go (declared here so the
// package compiles; see the porting report). Implement each in its owning
// family file and delete the local stub. ----

// _parse_user_defined_function(kind=None) — DDL family.
func (p *Parser) parseUserDefinedFunction(kind tokens.TokenType) *exp.Expression {
	return notPorted("parseUserDefinedFunction")
}

// _parse_wrapped_properties — DDL family.
func (p *Parser) parseWrappedProperties() []*exp.Expression {
	notPorted("parseWrappedProperties")
	return nil
}

// _parse_stored — DDL family.
func (p *Parser) parseStored() *exp.Expression { return notPorted("parseStored") }

// _parse_settings_property — DDL family.
func (p *Parser) parseSettingsProperty() *exp.Expression {
	return notPorted("parseSettingsProperty")
}

// _parse_partitioned_by — DDL family.
func (p *Parser) parsePartitionedBy() *exp.Expression { return notPorted("parsePartitionedBy") }

// _parse_on_property — DDL family.
func (p *Parser) parseOnProperty() *exp.Expression { return notPorted("parseOnProperty") }

// _parse_from(joins=False, skip_from_token=False, consume_pipe=False) — queries family.
func (p *Parser) parseFrom(joins, skipFromToken, consumePipe bool) *exp.Expression {
	return notPorted("parseFrom")
}

// _parse_joins(alias_tokens=None) — queries family.
func (p *Parser) parseJoins(aliasTokens map[tokens.TokenType]bool) []*exp.Expression {
	notPorted("parseJoins")
	return nil
}

// _parse_table_part(schema=False) — queries family.
func (p *Parser) parseTablePart(schema bool) *exp.Expression { return notPorted("parseTablePart") }

// _parse_value(values=True) — queries family.
func (p *Parser) parseValue(values bool) *exp.Expression { return notPorted("parseValue") }

// _parse_using_identifiers — queries family.
func (p *Parser) parseUsingIdentifiers() []*exp.Expression {
	notPorted("parseUsingIdentifiers")
	return nil
}

// _parse_into — queries family.
func (p *Parser) parseInto() *exp.Expression { return notPorted("parseInto") }

// _parse_hint — queries family. Minimal local port: the comment-hint branch
// requires exp.maybe_parse (full re-parse pipeline) and stays unported; the
// common no-hint path is faithful.
func (p *Parser) parseHint() *exp.Expression {
	if p.match(tokens.HINT) && len(p.prevComments) > 0 {
		return notPorted("parseHint")
	}
	return nil
}

// ---- Local helpers ----

// stringsToAny converts a string slice into a list arg value.
func stringsToAny(items []string) []any {
	out := make([]any, 0, len(items))
	for _, item := range items {
		out = append(out, item)
	}
	return out
}

// stringOrNil mirrors Python str|None args where "" encodes None.
func stringOrNil(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// exprToStr mirrors Python f"{expr}" interpolation for the simple literal
// expressions produced by _parse_number (None renders as "None").
func exprToStr(e *exp.Expression) string {
	if e == nil {
		return "None"
	}
	return e.Name()
}

// matchTextsSubstr mirrors Python's accidental substring semantics when
// _match_texts is passed a plain string (e.g. _match_texts("COLUMNS")).
func (p *Parser) matchTextsSubstr(text string) bool {
	if p.curr.Valid() && p.curr.Type != tokens.STRING && strings.Contains(text, strings.ToUpper(p.curr.Text)) {
		p.advance(1)
		return true
	}
	return false
}

// ---- Ported methods (Python parser.py order) ----

// _parse_comment(allow_exists=True)
func (p *Parser) parseComment(allowExists bool) *exp.Expression {
	start := p.prev
	var exists any
	if allowExists {
		exists = p.parseExists(false)
	}

	p.match(tokens.ON)

	materialized := p.matchTextSeq("MATERIALIZED")
	if !p.matchSet(p.settings.Creatables) {
		return p.parseAsCommand(start)
	}
	kind := p.prev

	var this *exp.Expression
	if kind.Type == tokens.FUNCTION || kind.Type == tokens.PROCEDURE {
		this = p.parseUserDefinedFunction(kind.Type)
	} else if kind.Type == tokens.TABLE {
		this = p.parseTable(false, false, p.settings.CommentTableAliasTokens, false, false, false, false)
	} else if kind.Type == tokens.COLUMN {
		this = p.parseColumn()
	} else {
		this = p.parseTableParts(true, false, false, false)
	}

	p.match(tokens.IS)

	return p.expr(exp.New(exp.Comment,
		"this", this,
		"kind", kind.Text,
		"expression", p.parseString(),
		"exists", exists,
		"materialized", materialized,
	))
}

// _parse_condition
func (p *Parser) parseCondition() *exp.Expression {
	return p.parseWrapped((*Parser).parseExpression, true)
}

// _parse_block
func (p *Parser) parseBlock() *exp.Expression {
	return p.expr(exp.New(exp.Block,
		"expressions", exp.ToList(p.parseBatchStatements((*Parser).parseStatement, true)),
	))
}

// _parse_whileblock
func (p *Parser) parseWhileblock() *exp.Expression {
	return p.expr(exp.New(exp.WhileBlock,
		"this", p.parseCondition(),
		"body", p.parseBlock(),
	))
}

// _parse_exists(not_=False) — generic helper (parser.py 2344) needed across
// families but missing from stubs.go; ported here. Returns true/false/nil
// like Python (False when "IF" is absent, None when a later match fails).
func (p *Parser) parseExists(not_ bool) any {
	if !p.matchTextSeq("IF") {
		return false
	}
	if not_ && !p.match(tokens.NOT) {
		return nil
	}
	if !p.match(tokens.EXISTS) {
		return nil
	}
	return true
}

// _parse_unquoted_field — generic helper (parser.py 2866) needed by the COPY
// parameter parser but missing from stubs.go; ported here.
func (p *Parser) parseUnquotedField() *exp.Expression {
	field := p.parseField(false, nil, false)
	if field.Is(exp.Identifier) && !field.GetBool("quoted") {
		field = exp.NewVar(field.Name())
	}
	return field
}

// _parse_describe
func (p *Parser) parseDescribe() *exp.Expression {
	var kind any
	if p.matchSet(p.settings.Creatables) {
		kind = p.prev.Text
	}
	var style any
	if p.matchTexts(p.settings.DescribeStyles) {
		style = strings.ToUpper(p.prev.Text)
	}
	if p.match(tokens.DOT) {
		style = nil
		p.retreat(p.index - 2)
	}

	var format any
	if p.matchNA(tokens.FORMAT) {
		format = anyOrNil(p.parseProperty())
	}

	var this *exp.Expression
	if p.matchSetNA(p.settings.StatementParsersKeys) {
		this = p.parseStatement()
	} else {
		this = p.parseTable(true, false, nil, false, false, false, false)
	}

	properties := p.parseProperties(nil)
	var expressions any
	if properties != nil {
		expressions = properties.GetList("expressions")
	}
	partition := p.parsePartition()
	return p.expr(exp.New(exp.Describe,
		"this", this,
		"style", style,
		"kind", kind,
		"expressions", expressions,
		"partition", partition,
		"format", format,
		"as_json", p.matchTextSeq("AS", "JSON"),
	))
}

// _parse_multitable_inserts
func (p *Parser) parseMultitableInserts(comments []string) *exp.Expression {
	kind := strings.ToUpper(p.prev.Text)
	expressions := []any{}

	parseConditionalInsert := func() *exp.Expression {
		var expression *exp.Expression
		if p.match(tokens.WHEN) {
			expression = p.parseDisjunction()
			p.match(tokens.THEN)
		}

		else_ := p.match(tokens.ELSE)

		if !p.match(tokens.INTO) {
			return nil
		}

		return p.expr(exp.New(exp.ConditionalInsert,
			"this", p.expr(exp.New(exp.Insert,
				"this", p.parseTable(true, false, nil, false, false, false, false),
				"expression", p.parseDerivedTableValues(),
			)),
			"expression", expression,
			"else_", else_,
		))
	}

	expression := parseConditionalInsert()
	for expression != nil {
		expressions = append(expressions, expression)
		expression = parseConditionalInsert()
	}

	return p.expression(exp.New(exp.MultitableInserts,
		"kind", kind,
		"expressions", expressions,
		"source", p.parseTable(false, false, nil, false, false, false, false),
	), nil, comments)
}

// _parse_insert
func (p *Parser) parseInsert() *exp.Expression {
	var comments []string
	hint := p.parseHint()
	overwrite := p.match(tokens.OVERWRITE)
	ignore := p.match(tokens.IGNORE)
	local := p.matchTextSeq("LOCAL")
	var alternative any
	var isFunction any

	var this *exp.Expression
	if p.matchTextSeq("DIRECTORY") {
		this = p.expr(exp.New(exp.Directory,
			"this", p.parseVarOrString(false),
			"local", local,
			"row_format", p.parseRowFormat(true),
		))
	} else {
		if p.matchSet(map[tokens.TokenType]bool{tokens.FIRST: true, tokens.ALL: true}) {
			comments = append(comments, p.prevComments...)
			return p.parseMultitableInserts(comments)
		}

		if p.match(tokens.OR) {
			if p.matchTexts(p.settings.InsertAlternatives) {
				alternative = p.prev.Text
			} else {
				alternative = false
			}
		}

		p.match(tokens.INTO)
		comments = append(comments, p.prevComments...)
		p.match(tokens.TABLE)
		isFunctionMatched := p.match(tokens.FUNCTION)
		isFunction = isFunctionMatched

		if isFunctionMatched {
			this = p.parseFunction(false, true, false)
		} else {
			this = p.parseInsertTable()
		}
	}

	returning := p.parseReturning() // TSQL allows RETURNING before source

	var stored any = false
	if p.matchTextSeq("STORED") {
		stored = anyOrNil(p.parseStored())
	}
	byName := p.matchTextSeq("BY", "NAME")
	exists := p.parseExists(false)
	var where any = false
	if p.matchPair(tokens.REPLACE, tokens.WHERE) {
		where = anyOrNil(p.parseDisjunction())
	}
	var partition any = false
	if p.match(tokens.PARTITION_BY) {
		partition = anyOrNil(p.parsePartitionedBy())
	}
	var settings any = false
	if p.matchTextSeq("SETTINGS") {
		settings = anyOrNil(p.parseSettingsProperty())
	}
	default_ := p.matchTextSeq("DEFAULT", "VALUES")
	expression := p.parseDerivedTableValues()
	if expression == nil {
		expression = p.parseDDLSelect()
	}
	conflict := p.parseOnConflict()
	returningVal := returning
	if returningVal == nil {
		returningVal = p.parseReturning()
	}
	var source any = false
	if p.match(tokens.TABLE) {
		source = anyOrNil(p.parseTable(false, false, nil, false, false, false, false))
	}

	return p.expression(exp.New(exp.Insert,
		"hint", hint,
		"is_function", isFunction,
		"this", this,
		"stored", stored,
		"by_name", byName,
		"exists", exists,
		"where", where,
		"partition", partition,
		"settings", settings,
		"default", default_,
		"expression", expression,
		"conflict", conflict,
		"returning", returningVal,
		"overwrite", overwrite,
		"alternative", alternative,
		"ignore", ignore,
		"source", source,
	), nil, comments)
}

// _parse_insert_table
func (p *Parser) parseInsertTable() *exp.Expression {
	this := p.parseTable(true, false, nil, false, false, true, false)
	if this.Is(exp.Table) && p.matchNA(tokens.ALIAS) {
		this.Set("alias", p.parseTableAlias(nil))
	}
	return this
}

// _parse_kill
func (p *Parser) parseKill() *exp.Expression {
	var kind any
	if p.matchTexts(map[string]bool{"CONNECTION": true, "QUERY": true}) {
		kind = exp.NewVar(p.prev.Text)
	}

	return p.expr(exp.New(exp.Kill,
		"this", p.parsePrimary(),
		"kind", kind,
	))
}

// _parse_on_conflict
func (p *Parser) parseOnConflict() *exp.Expression {
	conflict := p.matchTextSeq("ON", "CONFLICT")
	duplicate := p.matchTextSeq("ON", "DUPLICATE", "KEY")

	if !conflict && !duplicate {
		return nil
	}

	var conflictKeys any
	var constraint any

	if conflict {
		if p.matchTextSeq("ON", "CONSTRAINT") {
			constraint = anyOrNil(p.parseIdVar(true, nil))
		} else if p.match(tokens.L_PAREN) {
			conflictKeys = exp.ToList(p.parseCSV(func(pp *Parser) *exp.Expression {
				return pp.parseIdVar(true, nil)
			}))
			p.matchRParen()
		}
	}

	indexPredicate := p.parseWhere(false)

	action := p.parseVarFromOptions(p.settings.ConflictActions, true)
	var expressions any
	if p.prev.Type == tokens.UPDATE {
		p.match(tokens.SET)
		expressions = exp.ToList(p.parseCSV((*Parser).parseEquality))
	}

	return p.expr(exp.New(exp.OnConflict,
		"duplicate", duplicate,
		"expressions", expressions,
		"action", action,
		"conflict_keys", conflictKeys,
		"index_predicate", indexPredicate,
		"constraint", constraint,
		"where", p.parseWhere(false),
	))
}

// _parse_returning
func (p *Parser) parseReturning() *exp.Expression {
	if !p.match(tokens.RETURNING) {
		return nil
	}
	expressions := exp.ToList(p.parseCSV((*Parser).parseExpression))
	var into any = false
	if p.match(tokens.INTO) {
		into = anyOrNil(p.parseTablePart(false))
	}
	return p.expr(exp.New(exp.Returning,
		"expressions", expressions,
		"into", into,
	))
}

// _parse_row
func (p *Parser) parseRow() *exp.Expression {
	if !p.match(tokens.FORMAT) {
		return nil
	}
	return p.parseRowFormat(false)
}

// _parse_serde_properties(with_=False)
func (p *Parser) parseSerdeProperties(with_ bool) *exp.Expression {
	index := p.index
	with_ = with_ || p.matchTextSeq("WITH")

	if !p.match(tokens.SERDE_PROPERTIES) {
		p.retreat(index)
		return nil
	}
	return p.expr(exp.New(exp.SerdeProperties,
		"expressions", exp.ToList(p.parseWrappedProperties()),
		"with_", with_,
	))
}

// _parse_row_format(match_row=False)
func (p *Parser) parseRowFormat(matchRow bool) *exp.Expression {
	if matchRow && !p.matchPair(tokens.ROW, tokens.FORMAT) {
		return nil
	}

	if p.matchTextSeq("SERDE") {
		this := p.parseString()

		serdeProperties := p.parseSerdeProperties(false)

		return p.expr(exp.New(exp.RowFormatSerdeProperty,
			"this", this,
			"serde_properties", serdeProperties,
		))
	}

	p.matchTextSeq("DELIMITED")

	var pairs []any

	if p.matchTextSeq("FIELDS", "TERMINATED", "BY") {
		pairs = append(pairs, "fields", anyOrNil(p.parseString()))
		if p.matchTextSeq("ESCAPED", "BY") {
			pairs = append(pairs, "escaped", anyOrNil(p.parseString()))
		}
	}
	if p.matchTextSeq("COLLECTION", "ITEMS", "TERMINATED", "BY") {
		pairs = append(pairs, "collection_items", anyOrNil(p.parseString()))
	}
	if p.matchTextSeq("MAP", "KEYS", "TERMINATED", "BY") {
		pairs = append(pairs, "map_keys", anyOrNil(p.parseString()))
	}
	if p.matchTextSeq("LINES", "TERMINATED", "BY") {
		pairs = append(pairs, "lines", anyOrNil(p.parseString()))
	}
	if p.matchTextSeq("NULL", "DEFINED", "AS") {
		pairs = append(pairs, "null", anyOrNil(p.parseString()))
	}

	return p.expr(exp.New(exp.RowFormatDelimitedProperty, pairs...))
}

// _parse_load
func (p *Parser) parseLoad() *exp.Expression {
	if p.matchTextSeq("DATA") {
		local := p.matchTextSeq("LOCAL")
		p.matchTextSeq("INPATH")
		inpath := p.parseString()
		overwrite := p.match(tokens.OVERWRITE)
		var temp any
		if p.match(tokens.INTO) {
			temp = p.match(tokens.TEMPORARY)
			p.match(tokens.TABLE)
		}

		this := p.parseTable(true, false, nil, false, false, false, false)
		var files any = false
		if p.matchTextSeq("FROM", "FILES") {
			files = exp.New(exp.Properties, "expressions", exp.ToList(p.parseWrappedProperties()))
		}
		partition := p.parsePartition()
		var inputFormat any = false
		if p.matchTextSeq("INPUTFORMAT") {
			inputFormat = anyOrNil(p.parseString())
		}
		var serde any = false
		if p.matchTextSeq("SERDE") {
			serde = anyOrNil(p.parseString())
		}

		return p.expr(exp.New(exp.LoadData,
			"this", this,
			"local", local,
			"overwrite", overwrite,
			"temp", temp,
			"inpath", inpath,
			"files", files,
			"partition", partition,
			"input_format", inputFormat,
			"serde", serde,
		))
	}
	return p.parseAsCommand(p.prev)
}

// _parse_delete
func (p *Parser) parseDelete() *exp.Expression {
	hint := p.parseHint()

	// This handles MySQL's "Multiple-Table Syntax"
	// https://dev.mysql.com/doc/refman/8.0/en/delete.html
	var tables any
	if !p.matchNA(tokens.FROM) {
		if parsed := p.parseCSV(func(pp *Parser) *exp.Expression {
			return pp.parseTable(false, false, nil, false, false, false, false)
		}); len(parsed) > 0 {
			tables = exp.ToList(parsed)
		}
	}

	returning := p.parseReturning()

	var this any = false
	if p.match(tokens.FROM) {
		this = anyOrNil(p.parseTable(false, true, nil, false, false, false, false))
	}
	var using any = false
	if p.match(tokens.USING) {
		using = exp.ToList(p.parseCSV(func(pp *Parser) *exp.Expression {
			return pp.parseTable(false, true, nil, false, false, false, false)
		}))
	}
	var cluster any = false
	if p.match(tokens.ON) {
		cluster = anyOrNil(p.parseOnProperty())
	}
	where := p.parseWhere(false)
	returningVal := returning
	if returningVal == nil {
		returningVal = p.parseReturning()
	}

	return p.expr(exp.New(exp.Delete,
		"hint", hint,
		"tables", tables,
		"this", this,
		"using", using,
		"cluster", cluster,
		"where", where,
		"returning", returningVal,
		"order", p.parseOrder(nil, false),
		"limit", p.parseLimit(nil, false, false),
	))
}

// _parse_update
func (p *Parser) parseUpdate() *exp.Expression {
	hint := p.parseHint()
	pairs := []any{
		"hint", hint,
		"this", p.parseTable(false, true, p.settings.UpdateAliasTokens, false, false, false, false),
	}
	for p.curr.Valid() {
		if p.match(tokens.SET) {
			pairs = append(pairs, "expressions", exp.ToList(p.parseCSV((*Parser).parseEquality)))
		} else if p.matchNA(tokens.RETURNING) {
			pairs = append(pairs, "returning", p.parseReturning())
		} else if p.matchNA(tokens.FROM) {
			from := p.parseFrom(true, false, false)
			var table *exp.Expression
			if from != nil {
				table = from.This()
			}
			if table.Is(exp.Subquery) && p.matchNA(tokens.JOIN) {
				var joins any
				if parsed := p.parseJoins(nil); len(parsed) > 0 {
					joins = exp.ToList(parsed)
				}
				table.Set("joins", joins)
			}

			pairs = append(pairs, "from_", from)
		} else if p.matchNA(tokens.WHERE) {
			pairs = append(pairs, "where", p.parseWhere(false))
		} else if p.matchNA(tokens.ORDER_BY) {
			pairs = append(pairs, "order", p.parseOrder(nil, false))
		} else if p.matchNA(tokens.LIMIT) {
			pairs = append(pairs, "limit", p.parseLimit(nil, false, false))
		} else {
			break
		}
	}

	return p.expr(exp.New(exp.Update, pairs...))
}

// _parse_use
func (p *Parser) parseUse() *exp.Expression {
	return p.expr(exp.New(exp.Use,
		"kind", p.parseVarFromOptions(p.settings.Usables, false),
		"this", p.parseTable(false, false, nil, false, false, false, false),
	))
}

// _parse_uncache
func (p *Parser) parseUncache() *exp.Expression {
	if !p.match(tokens.TABLE) {
		p.raiseError("Expecting TABLE after UNCACHE", nil)
	}

	return p.expr(exp.New(exp.Uncache,
		"exists", p.parseExists(false),
		"this", p.parseTable(true, false, nil, false, false, false, false),
	))
}

// _parse_cache
func (p *Parser) parseCache() *exp.Expression {
	lazy := p.matchTextSeq("LAZY")
	p.match(tokens.TABLE)
	table := p.parseTable(true, false, nil, false, false, false, false)

	options := []any{}
	if p.matchTextSeq("OPTIONS") {
		p.matchLParen()
		k := p.parseString()
		p.match(tokens.EQ)
		v := p.parseString()
		options = exp.NewList(k, v)
		p.matchRParen()
	}

	p.match(tokens.ALIAS)
	return p.expr(exp.New(exp.Cache,
		"this", table,
		"lazy", lazy,
		"options", options,
		"expression", p.parseSelect(true, false, true, true),
	))
}

// _parse_unpivot_columns — queries-family helper needed by
// _parse_simplified_pivot; ported as a local copy (not in stubs.go).
func (p *Parser) parseUnpivotColumns() *exp.Expression {
	if !p.match(tokens.INTO) {
		return nil
	}

	var this any = false
	if p.matchTextSeq("NAME") {
		this = anyOrNil(p.parseColumn())
	}
	var expressions any = false
	if p.matchTextSeq("VALUE") {
		expressions = exp.ToList(p.parseCSV((*Parser).parseColumn))
	}
	return p.expr(exp.New(exp.UnpivotColumns,
		"this", this,
		"expressions", expressions,
	))
}

// _parse_simplified_pivot(is_unpivot=None)
// https://duckdb.org/docs/sql/statements/pivot
func (p *Parser) parseSimplifiedPivot(isUnpivot bool) *exp.Expression {
	parseOn := func(pp *Parser) *exp.Expression {
		this := pp.parseBitwise()

		if pp.match(tokens.IN) {
			// PIVOT ... ON col IN (row_val1, row_val2)
			return pp.parseIn(this, false)
		}
		if pp.matchNA(tokens.ALIAS) {
			// UNPIVOT ... ON (col1, col2, col3) AS row_val
			return pp.parseAlias(this)
		}

		return this
	}

	this := p.parseTable(false, false, nil, false, false, false, false)
	var expressions any = false
	if p.match(tokens.ON) {
		expressions = exp.ToList(p.parseCSV(parseOn))
	}
	into := p.parseUnpivotColumns()
	var using any = false
	if p.match(tokens.USING) {
		using = exp.ToList(p.parseCSV(func(pp *Parser) *exp.Expression {
			return pp.parseAlias(pp.parseColumn())
		}))
	}
	group := p.parseGroup(false)

	// The frozen statement-parser signature passes isUnpivot=false where
	// Python passes is_unpivot=None, so false maps to a kept-but-None arg.
	var unpivot any
	if isUnpivot {
		unpivot = true
	}

	return p.expr(exp.New(exp.Pivot,
		"this", this,
		"expressions", expressions,
		"using", using,
		"group", group,
		"unpivot", unpivot,
		"into", into,
	))
}

// _parse_transaction
func (p *Parser) parseTransaction() *exp.Expression {
	var this any
	if p.matchTexts(p.settings.TransactionKind) {
		this = p.prev.Text
	}

	p.matchTexts(map[string]bool{"TRANSACTION": true, "WORK": true})

	modes := []any{}
	for {
		var mode []string
		for p.match(tokens.VAR) || p.match(tokens.NOT) {
			mode = append(mode, p.prev.Text)
		}

		if len(mode) > 0 {
			modes = append(modes, strings.Join(mode, " "))
		}
		if !p.match(tokens.COMMA) {
			break
		}
	}

	return p.expr(exp.New(exp.Transaction, "this", this, "modes", modes))
}

// _parse_commit_or_rollback
func (p *Parser) parseCommitOrRollback() *exp.Expression {
	var chain any
	var savepoint *exp.Expression
	isRollback := p.prev.Type == tokens.ROLLBACK

	p.matchTexts(map[string]bool{"TRANSACTION": true, "WORK": true})

	if p.matchTextSeq("TO") {
		p.matchTextSeq("SAVEPOINT")
		savepoint = p.parseIdVar(true, nil)
	}

	if p.match(tokens.AND) {
		chain = !p.matchTextSeq("NO")
		p.matchTextSeq("CHAIN")
	}

	if isRollback {
		return p.expr(exp.New(exp.Rollback, "savepoint", savepoint))
	}

	return p.expr(exp.New(exp.Commit, "chain", chain))
}

// _parse_refresh
func (p *Parser) parseRefresh() *exp.Expression {
	var kind string
	if p.match(tokens.TABLE) {
		kind = "TABLE"
	} else if p.matchTextSeq("MATERIALIZED", "VIEW") {
		kind = "MATERIALIZED VIEW"
	} else {
		kind = ""
	}

	this := p.parseString()
	if this == nil {
		this = p.parseTable(false, false, nil, false, false, false, false)
	}
	if kind == "" && !this.Is(exp.Literal) {
		return p.parseAsCommand(p.prev)
	}

	return p.expr(exp.New(exp.Refresh, "this", this, "kind", kind))
}

// _parse_analyze
func (p *Parser) parseAnalyze() *exp.Expression {
	start := p.prev
	// https://duckdb.org/docs/sql/statements/analyze
	if !p.curr.Valid() {
		return p.expr(exp.New(exp.Analyze))
	}

	options := []any{}
	for p.matchTexts(p.settings.AnalyzeStyles) {
		if strings.ToUpper(p.prev.Text) == "BUFFER_USAGE_LIMIT" {
			options = append(options, "BUFFER_USAGE_LIMIT "+exprToStr(p.parseNumber()))
		} else {
			options = append(options, strings.ToUpper(p.prev.Text))
		}
	}

	var this *exp.Expression
	var innerExpression *exp.Expression

	var kind any
	if p.curr.Valid() {
		kind = strings.ToUpper(p.curr.Text)
	}

	if p.match(tokens.TABLE) || p.match(tokens.INDEX) {
		this = p.parseTableParts(false, false, false, false)
	} else if p.matchTextSeq("TABLES") {
		if p.matchSet(map[tokens.TokenType]bool{tokens.FROM: true, tokens.IN: true}) {
			kind = kind.(string) + " " + strings.ToUpper(p.prev.Text)
			this = p.parseTable(true, false, nil, false, true, false, false)
		}
	} else if p.matchTextSeq("DATABASE") {
		this = p.parseTable(true, false, nil, false, true, false, false)
	} else if p.matchTextSeq("CLUSTER") {
		this = p.parseTable(false, false, nil, false, false, false, false)
	} else if p.matchTexts(p.settings.AnalyzeExpressionParsersKeys) {
		// Try matching inner expr keywords before fallback to parse table.
		kind = nil
		innerExpression = p.analyzeExpressionParser(strings.ToUpper(p.prev.Text))
	} else {
		// Empty kind  https://prestodb.io/docs/current/sql/analyze.html
		kind = nil
		this = p.parseTableParts(false, false, false, false)
	}

	partition := p.tryParse(func() *exp.Expression { return p.parsePartition() }, false)
	if partition == nil && p.matchTexts(p.settings.PartitionKeywords) {
		return p.parseAsCommand(start)
	}

	// https://docs.starrocks.io/docs/sql-reference/sql-statements/cbo_stats/ANALYZE_TABLE/
	var mode any
	if p.matchTextSeq("WITH", "SYNC", "MODE") || p.matchTextSeq("WITH", "ASYNC", "MODE") {
		mode = "WITH " + strings.ToUpper(p.tokens[p.index-2].Text) + " MODE"
	}

	if p.matchTexts(p.settings.AnalyzeExpressionParsersKeys) {
		innerExpression = p.analyzeExpressionParser(strings.ToUpper(p.prev.Text))
	}

	properties := p.parseProperties(nil)
	return p.expr(exp.New(exp.Analyze,
		"kind", kind,
		"this", this,
		"mode", mode,
		"partition", partition,
		"properties", properties,
		"expression", innerExpression,
		"options", options,
	))
}

// analyzeExpressionParser dispatches ANALYZE_EXPRESSION_PARSERS after the
// keyword was matched.
func (p *Parser) analyzeExpressionParser(name string) *exp.Expression {
	switch name {
	case "ALL":
		return p.parseAnalyzeColumns()
	case "COMPUTE":
		return p.parseAnalyzeStatistics()
	case "DELETE":
		return p.parseAnalyzeDelete()
	case "DROP":
		return p.parseAnalyzeHistogram()
	case "ESTIMATE":
		return p.parseAnalyzeStatistics()
	case "LIST":
		return p.parseAnalyzeList()
	case "PREDICATE":
		return p.parseAnalyzeColumns()
	case "UPDATE":
		return p.parseAnalyzeHistogram()
	case "VALIDATE":
		return p.parseAnalyzeValidate()
	}
	p.raiseError("No analyze expression parser for "+name, nil)
	return nil
}

// _parse_analyze_statistics
// https://spark.apache.org/docs/3.5.1/sql-ref-syntax-aux-analyze-table.html
func (p *Parser) parseAnalyzeStatistics() *exp.Expression {
	var this any
	kind := strings.ToUpper(p.prev.Text)
	var option any
	if p.matchTextSeq("DELTA") {
		option = strings.ToUpper(p.prev.Text)
	}
	expressions := []any{}

	if !p.matchTextSeq("STATISTICS") {
		p.raiseError("Expecting token STATISTICS", nil)
	}

	if p.matchTextSeq("NOSCAN") {
		this = "NOSCAN"
	} else if p.match(tokens.FOR) {
		if p.matchTextSeq("ALL", "COLUMNS") {
			this = "FOR ALL COLUMNS"
		}
		if p.matchTextsSubstr("COLUMNS") {
			this = "FOR COLUMNS"
			expressions = exp.ToList(p.parseCSV((*Parser).parseColumnReference))
		}
	} else if p.matchTextSeq("SAMPLE") {
		sample := p.parseNumber()
		var sampleKind any
		if p.match(tokens.PERCENT) {
			sampleKind = strings.ToUpper(p.prev.Text)
		}
		expressions = []any{
			p.expr(exp.New(exp.AnalyzeSample,
				"sample", sample,
				"kind", sampleKind,
			)),
		}
	}

	return p.expr(exp.New(exp.AnalyzeStatistics,
		"kind", kind,
		"option", option,
		"this", this,
		"expressions", expressions,
	))
}

// _parse_analyze_validate
// https://docs.oracle.com/en/database/oracle/oracle-database/21/sqlrf/ANALYZE.html
func (p *Parser) parseAnalyzeValidate() *exp.Expression {
	var kind any
	var this any
	var expression *exp.Expression
	if p.matchTextSeq("REF", "UPDATE") {
		kind = "REF"
		this = "UPDATE"
		if p.matchTextSeq("SET", "DANGLING", "TO", "NULL") {
			this = "UPDATE SET DANGLING TO NULL"
		}
	} else if p.matchTextSeq("STRUCTURE") {
		kind = "STRUCTURE"
		if p.matchTextSeq("CASCADE", "FAST") {
			this = "CASCADE FAST"
		} else if p.matchTextSeq("CASCADE", "COMPLETE") &&
			p.matchTexts(map[string]bool{"ONLINE": true, "OFFLINE": true}) {
			this = "CASCADE COMPLETE " + strings.ToUpper(p.prev.Text)
			expression = p.parseInto()
		}
	}

	return p.expr(exp.New(exp.AnalyzeValidate,
		"kind", kind,
		"this", this,
		"expression", expression,
	))
}

// _parse_analyze_columns
func (p *Parser) parseAnalyzeColumns() *exp.Expression {
	this := strings.ToUpper(p.prev.Text)
	if p.matchTextSeq("COLUMNS") {
		return p.expr(exp.New(exp.AnalyzeColumns,
			"this", this+" "+strings.ToUpper(p.prev.Text)))
	}
	return nil
}

// _parse_analyze_delete
func (p *Parser) parseAnalyzeDelete() *exp.Expression {
	var kind any
	if p.matchTextSeq("SYSTEM") {
		kind = strings.ToUpper(p.prev.Text)
	}
	if p.matchTextSeq("STATISTICS") {
		return p.expr(exp.New(exp.AnalyzeDelete, "kind", kind))
	}
	return nil
}

// _parse_analyze_list
func (p *Parser) parseAnalyzeList() *exp.Expression {
	if p.matchTextSeq("CHAINED", "ROWS") {
		return p.expr(exp.New(exp.AnalyzeListChainedRows, "expression", p.parseInto()))
	}
	return nil
}

// _parse_analyze_histogram
// https://dev.mysql.com/doc/refman/8.4/en/analyze-table.html
func (p *Parser) parseAnalyzeHistogram() *exp.Expression {
	this := strings.ToUpper(p.prev.Text)
	var expression *exp.Expression
	expressions := []any{}
	var updateOptions any

	if p.matchTextSeq("HISTOGRAM", "ON") {
		expressions = exp.ToList(p.parseCSV((*Parser).parseColumnReference))
		var withExpressions []string
		for p.match(tokens.WITH) {
			// https://docs.starrocks.io/docs/sql-reference/sql-statements/cbo_stats/ANALYZE_TABLE/
			if p.matchTexts(map[string]bool{"SYNC": true, "ASYNC": true}) {
				if p.matchTextSeqNA("MODE") {
					withExpressions = append(withExpressions, strings.ToUpper(p.prev.Text)+" MODE")
					p.advance(1)
				}
			} else {
				buckets := p.parseNumber()
				if p.matchTextSeq("BUCKETS") {
					withExpressions = append(withExpressions, exprToStr(buckets)+" BUCKETS")
				}
			}
		}
		if len(withExpressions) > 0 {
			expression = p.expr(exp.New(exp.AnalyzeWith,
				"expressions", stringsToAny(withExpressions)))
		}

		if p.matchTexts(map[string]bool{"MANUAL": true, "AUTO": true}) && p.matchNA(tokens.UPDATE) {
			updateOptions = strings.ToUpper(p.prev.Text)
			p.advance(1)
		} else if p.matchTextSeq("USING", "DATA") {
			expression = p.expr(exp.New(exp.UsingData, "this", p.parseString()))
		}
	}

	return p.expr(exp.New(exp.AnalyzeHistogram,
		"this", this,
		"expressions", expressions,
		"expression", expression,
		"update_options", updateOptions,
	))
}

// _parse_merge
func (p *Parser) parseMerge() *exp.Expression {
	p.match(tokens.INTO)
	target := p.parseTable(false, false, nil, false, false, false, false)

	if target != nil && p.matchNA(tokens.ALIAS) {
		target.Set("alias", p.parseTableAlias(nil))
	}

	p.match(tokens.USING)
	using := p.parseTable(false, false, nil, false, false, false, false)

	var on any = false
	if p.match(tokens.ON) {
		on = anyOrNil(p.parseDisjunction())
	}
	var usingCond any = false
	if p.match(tokens.USING) {
		usingCond = exp.ToList(p.parseUsingIdentifiers())
	}

	return p.expr(exp.New(exp.Merge,
		"this", target,
		"using", using,
		"on", on,
		"using_cond", usingCond,
		"whens", p.parseWhenMatched(),
		"returning", p.parseReturning(),
	))
}

// _parse_when_matched
func (p *Parser) parseWhenMatched() *exp.Expression {
	whens := []any{}

	for p.match(tokens.WHEN) {
		matched := !p.match(tokens.NOT)
		p.matchTextSeq("MATCHED")
		var source bool
		if p.matchTextSeq("BY", "TARGET") {
			source = false
		} else {
			source = p.matchTextSeq("BY", "SOURCE")
		}
		var condition *exp.Expression
		if p.match(tokens.AND) {
			condition = p.parseDisjunction()
		}

		p.match(tokens.THEN)

		var then *exp.Expression
		if p.match(tokens.INSERT) {
			this := p.parseStar()
			if this != nil {
				then = p.expr(exp.New(exp.Insert, "this", this))
			} else {
				var insertThis *exp.Expression
				if p.matchTextSeq("ROW") {
					insertThis = exp.NewVar("ROW")
				} else {
					insertThis = p.parseValue(false)
				}
				var expression any = false
				if p.matchTextSeq("VALUES") {
					expression = anyOrNil(p.parseValue(true))
				}
				then = p.expr(exp.New(exp.Insert,
					"this", insertThis,
					"expression", expression,
					"where", p.parseWhere(false),
				))
			}
		} else if p.match(tokens.UPDATE) {
			expressions := p.parseStar()
			if expressions != nil {
				then = p.expr(exp.New(exp.Update, "expressions", expressions))
			} else {
				var exprsVal any = false
				if p.match(tokens.SET) {
					exprsVal = exp.ToList(p.parseCSV((*Parser).parseEquality))
				}
				then = p.expr(exp.New(exp.Update,
					"expressions", exprsVal,
					"where", p.parseWhere(false),
				))
			}
		} else if p.match(tokens.DELETE) {
			then = p.expr(exp.New(exp.Var, "this", p.prev.Text))
		} else {
			then = p.parseVarFromOptions(p.settings.ConflictActions, true)
		}

		whens = append(whens, p.expr(exp.New(exp.When,
			"matched", matched,
			"source", source,
			"condition", condition,
			"then", then,
		)))
	}
	return p.expr(exp.New(exp.Whens, "expressions", whens))
}

// _parse_set_item_assignment(kind=None) — "" encodes Python None.
func (p *Parser) parseSetItemAssignment(kind string) *exp.Expression {
	index := p.index

	if (kind == "GLOBAL" || kind == "SESSION") && p.matchTextSeq("TRANSACTION") {
		return p.parseSetTransaction(kind == "GLOBAL")
	}

	left := p.parsePrimary()
	if left == nil {
		left = p.parseColumn()
	}
	assignmentDelimiter := p.matchTexts(p.settings.SetAssignmentDelimiters)

	if left == nil || (p.settings.SetRequiresAssignmentDelimiter && !assignmentDelimiter) {
		p.retreat(index)
		return nil
	}

	right := p.parseStatement()
	if right == nil {
		right = p.parseIdVar(true, nil)
	}
	if right.Is(exp.Column, exp.Identifier) {
		right = exp.NewVar(right.Name())
	}

	this := p.expr(exp.New(exp.EQ, "this", left, "expression", right))
	return p.expr(exp.New(exp.SetItem, "this", this, "kind", stringOrNil(kind)))
}

// _parse_set_transaction(global_=False)
func (p *Parser) parseSetTransaction(global_ bool) *exp.Expression {
	p.matchTextSeq("TRANSACTION")
	characteristics := p.parseCSV(func(pp *Parser) *exp.Expression {
		return pp.parseVarFromOptions(pp.settings.TransactionCharacteristics, true)
	})
	return p.expr(exp.New(exp.SetItem,
		"expressions", exp.ToList(characteristics),
		"kind", "TRANSACTION",
		"global_", global_,
	))
}

// _parse_set_item
func (p *Parser) parseSetItem() *exp.Expression {
	key := p.findParserKey(newWordTrie(p.settings.SetParsersKeys))
	if key != "" {
		return p.setParser(key)
	}
	return p.parseSetItemAssignment("")
}

// setParser dispatches SET_PARSERS after _find_parser matched a key.
func (p *Parser) setParser(name string) *exp.Expression {
	switch name {
	case "GLOBAL":
		return p.parseSetItemAssignment("GLOBAL")
	case "LOCAL":
		return p.parseSetItemAssignment("LOCAL")
	case "SESSION":
		return p.parseSetItemAssignment("SESSION")
	case "TRANSACTION":
		return p.parseSetTransaction(false)
	}
	p.raiseError("No set parser for "+name, nil)
	return nil
}

// _parse_set(unset=False, tag=False)
func (p *Parser) parseSetFull(unset, tag bool) *exp.Expression {
	index := p.index
	set := p.expr(exp.New(exp.Set,
		"expressions", exp.ToList(p.parseCSV((*Parser).parseSetItem)),
		"unset", unset,
		"tag", tag,
	))

	if p.curr.Valid() {
		p.retreat(index)
		return p.parseAsCommand(p.prev)
	}

	return set
}

// _parse_set (frozen-signature wrapper)
func (p *Parser) parseSet() *exp.Expression { return p.parseSetFull(false, false) }

// wordTrie mirrors Python's new_trie over word sequences (SET_TRIE is built
// from SET_PARSERS keys split on spaces).
type wordTrie struct {
	children map[string]*wordTrie
	isWord   bool
}

func newWordTrie(keys map[string]bool) *wordTrie {
	root := &wordTrie{}
	for key := range keys {
		current := root
		for _, part := range strings.Split(key, " ") {
			if current.children == nil {
				current.children = map[string]*wordTrie{}
			}
			next := current.children[part]
			if next == nil {
				next = &wordTrie{}
				current.children[part] = next
			}
			current = next
		}
		current.isWord = true
	}
	return root
}

// in mirrors Python in_trie over a sequence of words.
func (t *wordTrie) in(key []string) (tokens.TrieResult, *wordTrie) {
	if len(key) == 0 {
		return tokens.TrieFailed, t
	}
	current := t
	for _, part := range key {
		next := current.children[part]
		if next == nil {
			return tokens.TrieFailed, current
		}
		current = next
	}
	if current.isWord {
		return tokens.TrieExists, current
	}
	return tokens.TriePrefix, current
}

// _find_parser — returns the matched parser-table key ("" when no match);
// the caller dispatches on it.
func (p *Parser) findParserKey(trie *wordTrie) string {
	if !p.curr.Valid() {
		return ""
	}

	index := p.index
	var this []string
	current := trie
	for {
		// The current token might be multiple words
		curr := strings.ToUpper(p.curr.Text)
		key := strings.Split(curr, " ")
		this = append(this, curr)

		p.advance(1)
		var result tokens.TrieResult
		result, current = current.in(key)
		if result == tokens.TrieFailed {
			break
		}

		if result == tokens.TrieExists {
			return strings.Join(this, " ")
		}
	}

	p.retreat(index)
	return ""
}

// _parse_truncate_table
func (p *Parser) parseTruncateTable() *exp.Expression {
	start := p.prev

	// Not to be confused with TRUNCATE(number, decimals) function call
	if p.match(tokens.L_PAREN) {
		p.retreat(p.index - 2)
		return p.parseFunction(false, true, false)
	}

	// Clickhouse supports TRUNCATE DATABASE as well
	isDatabase := p.match(tokens.DATABASE)

	p.match(tokens.TABLE)

	exists := p.parseExists(false)

	expressions := p.parseCSV(func(pp *Parser) *exp.Expression {
		return pp.parseTable(true, false, nil, false, isDatabase, false, false)
	})

	var cluster *exp.Expression
	if p.match(tokens.ON) {
		cluster = p.parseOnProperty()
	}

	var identity any
	if p.matchTextSeq("RESTART", "IDENTITY") {
		identity = "RESTART"
	} else if p.matchTextSeq("CONTINUE", "IDENTITY") {
		identity = "CONTINUE"
	}

	var option any
	if p.matchTextSeq("CASCADE") || p.matchTextSeq("RESTRICT") {
		option = p.prev.Text
	}

	partition := p.parsePartition()

	// Fallback case
	if p.curr.Valid() {
		return p.parseAsCommand(start)
	}

	return p.expr(exp.New(exp.TruncateTable,
		"expressions", exp.ToList(expressions),
		"is_database", isDatabase,
		"exists", exists,
		"cluster", cluster,
		"identity", identity,
		"option", option,
		"partition", partition,
	))
}

// _parse_wrapped_options
func (p *Parser) parseWrappedOptions() []*exp.Expression {
	p.match(tokens.EQ)
	p.match(tokens.L_PAREN)

	var opts []*exp.Expression
	for p.curr.Valid() && !p.match(tokens.R_PAREN) {
		var option *exp.Expression
		if p.matchTextSeq("FORMAT_NAME", "=") {
			// The FORMAT_NAME can be set to an identifier for Snowflake and T-SQL
			option = p.parseFormatName()
		} else {
			option = p.parseProperty()
		}

		if option == nil {
			p.raiseError("Unable to parse option", nil)
			break
		}

		opts = append(opts, option)
	}

	return opts
}

// _parse_copy_parameters
func (p *Parser) parseCopyParameters() []*exp.Expression {
	sep := p.flags.CopyParamsAreCsv

	var options []*exp.Expression
	for p.curr.Valid() && !p.matchNA(tokens.R_PAREN) {
		option := p.parseVar(true, nil, false)
		prev := strings.ToUpper(p.prev.Text)

		// Different dialects might separate options and values by white space, "=" and "AS"
		p.match(tokens.EQ)
		p.match(tokens.ALIAS)

		param := p.expr(exp.New(exp.CopyParameter, "this", option))

		if p.settings.CopyIntoVarlenOptions[prev] && p.matchNA(tokens.L_PAREN) {
			// Snowflake FILE_FORMAT case, Databricks COPY & FORMAT options
			param.Set("expressions", exp.ToList(p.parseWrappedOptions()))
		} else if prev == "FILE_FORMAT" {
			// T-SQL's external file format case
			param.Set("expression", p.parseField(false, nil, false))
		} else if prev == "FORMAT" && p.prev.Type == tokens.ALIAS &&
			p.matchTexts(map[string]bool{"AVRO": true, "JSON": true}) {
			param.Set("this", exp.NewVar("FORMAT AS "+strings.ToUpper(p.prev.Text)))
			param.Set("expression", p.parseField(false, nil, false))
		} else {
			expression := p.parseUnquotedField()
			if expression == nil {
				expression = p.parseBracket(nil)
			}
			param.Set("expression", expression)
		}

		options = append(options, param)

		if sep {
			p.match(tokens.COMMA)
		}
	}

	return options
}

// _parse_credentials
func (p *Parser) parseCredentials() *exp.Expression {
	expression := p.expr(exp.New(exp.Credentials))

	if p.matchTextSeq("STORAGE_INTEGRATION", "=") {
		expression.Set("storage", p.parseField(false, nil, false))
	}
	if p.matchTextSeq("CREDENTIALS") {
		// Snowflake case: CREDENTIALS = (...), Redshift case: CREDENTIALS <string>
		var creds any
		if p.match(tokens.EQ) {
			creds = exp.ToList(p.parseWrappedOptions())
		} else {
			creds = anyOrNil(p.parseField(false, nil, false))
		}
		expression.Set("credentials", creds)
	}
	if p.matchTextSeq("ENCRYPTION") {
		expression.Set("encryption", exp.ToList(p.parseWrappedOptions()))
	}
	if p.matchTextSeq("IAM_ROLE") {
		var iamRole any
		if p.match(tokens.DEFAULT) {
			iamRole = exp.NewVar(p.prev.Text)
		} else {
			iamRole = anyOrNil(p.parseField(false, nil, false))
		}
		expression.Set("iam_role", iamRole)
	}
	if p.matchTextSeq("REGION") {
		expression.Set("region", p.parseField(false, nil, false))
	}

	return expression
}

// _parse_file_location
func (p *Parser) parseFileLocation() *exp.Expression {
	return p.parseField(false, nil, false)
}

// _parse_copy
func (p *Parser) parseCopy() *exp.Expression {
	start := p.prev

	p.match(tokens.INTO)

	var this *exp.Expression
	if p.matchNA(tokens.L_PAREN) {
		this = p.parseSelect(true, false, false, true)
	} else {
		this = p.parseTable(true, false, nil, false, false, false, false)
	}

	kind := p.match(tokens.FROM) || !p.matchTextSeq("TO")

	files := p.parseCSV((*Parser).parseFileLocation)
	if p.matchNA(tokens.EQ) {
		// Backtrack one token since we've consumed the lhs of a parameter assignment here.
		// This can happen for Snowflake dialect. Instead, we'd like to parse the parameter
		// list via `_parse_wrapped(..)` below.
		p.advance(-1)
		files = nil
	}

	credentials := p.parseCredentials()

	p.matchTextSeq("WITH")

	// _parse_wrapped(self._parse_copy_parameters, optional=True)
	wrapped := p.match(tokens.L_PAREN)
	params := p.parseCopyParameters()
	if wrapped {
		p.matchRParen()
	}

	// Fallback case
	if p.curr.Valid() {
		return p.parseAsCommand(start)
	}

	return p.expr(exp.New(exp.Copy,
		"this", this,
		"kind", kind,
		"credentials", credentials,
		"files", exp.ToList(files),
		"params", exp.ToList(params),
	))
}

// _parse_grant_privilege
func (p *Parser) parseGrantPrivilege() *exp.Expression {
	var privilegeParts []string

	// Keep consuming consecutive keywords until comma (end of this privilege) or ON
	// (end of privilege list) or L_PAREN (start of column list) are met
	for p.curr.Valid() && !p.matchSetNA(p.settings.PrivilegeFollowTokens) {
		privilegeParts = append(privilegeParts, strings.ToUpper(p.curr.Text))
		p.advance(1)
	}

	this := exp.NewVar(strings.Join(privilegeParts, " "))
	var expressions any
	if p.matchNA(tokens.L_PAREN) {
		expressions = exp.ToList(p.parseWrappedCSV((*Parser).parseColumn, tokens.COMMA, false))
	}

	return p.expr(exp.New(exp.GrantPrivilege, "this", this, "expressions", expressions))
}

// _parse_grant_principal
func (p *Parser) parseGrantPrincipal() *exp.Expression {
	var kind any = false
	if p.matchTexts(map[string]bool{"ROLE": true, "GROUP": true}) {
		kind = strings.ToUpper(p.prev.Text)
	}
	principal := p.parseIdVar(true, nil)

	if principal == nil {
		return nil
	}

	return p.expr(exp.New(exp.GrantPrincipal, "this", principal, "kind", kind))
}

// _parse_grant_revoke_common
func (p *Parser) parseGrantRevokeCommon() ([]*exp.Expression, any, *exp.Expression) {
	privileges := p.parseCSV((*Parser).parseGrantPrivilege)

	p.match(tokens.ON)
	var kind any
	if p.matchSet(p.settings.Creatables) {
		kind = strings.ToUpper(p.prev.Text)
	}

	// Attempt to parse the securable e.g. MySQL allows names
	// such as "foo.*", "*.*" which are not easily parseable yet
	securable := p.tryParse(func() *exp.Expression {
		return p.parseTableParts(false, false, false, false)
	}, false)

	return privileges, kind, securable
}

// _parse_grant
func (p *Parser) parseGrant() *exp.Expression {
	start := p.prev

	privileges, kind, securable := p.parseGrantRevokeCommon()

	if securable == nil || !p.matchTextSeq("TO") {
		return p.parseAsCommand(start)
	}

	principals := p.parseCSV((*Parser).parseGrantPrincipal)

	grantOption := p.matchTextSeq("WITH", "GRANT", "OPTION")

	if p.curr.Valid() {
		return p.parseAsCommand(start)
	}

	return p.expr(exp.New(exp.Grant,
		"privileges", exp.ToList(privileges),
		"kind", kind,
		"securable", securable,
		"principals", exp.ToList(principals),
		"grant_option", grantOption,
	))
}

// _parse_revoke
func (p *Parser) parseRevoke() *exp.Expression {
	start := p.prev

	grantOption := p.matchTextSeq("GRANT", "OPTION", "FOR")

	privileges, kind, securable := p.parseGrantRevokeCommon()

	if securable == nil || !p.matchTextSeq("FROM") {
		return p.parseAsCommand(start)
	}

	principals := p.parseCSV((*Parser).parseGrantPrincipal)

	var cascade any
	if p.matchTexts(map[string]bool{"CASCADE": true, "RESTRICT": true}) {
		cascade = strings.ToUpper(p.prev.Text)
	}

	if p.curr.Valid() {
		return p.parseAsCommand(start)
	}

	return p.expr(exp.New(exp.Revoke,
		"privileges", exp.ToList(privileges),
		"kind", kind,
		"securable", securable,
		"principals", exp.ToList(principals),
		"grant_option", grantOption,
		"cascade", cascade,
	))
}

// _parse_format_name — copy-options helper (parser.py 9769); lives with its
// only in-family caller _parse_wrapped_options.
func (p *Parser) parseFormatName() *exp.Expression {
	// Note: Although not specified in the docs, Snowflake does accept a string/identifier
	// for FILE_FORMAT = <format_name>
	value := p.parseString()
	if value == nil {
		value = p.parseTableParts(false, false, false, false)
	}
	return p.expr(exp.New(exp.Property,
		"this", exp.NewVar("FORMAT_NAME"),
		"value", value,
	))
}
