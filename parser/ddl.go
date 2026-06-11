package parser

import (
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// This file ports the DDL family of parser.py: CREATE/DROP/ALTER, the
// PROPERTY_PARSERS / CONSTRAINT_PARSERS / ALTER_PARSERS dispatch tables and
// every method they reference, plus schema/column-def/constraint machinery.

// ---- small local helpers ----

// ensureList mirrors helper.ensure_list for arg values.
func ensureList(value any) []any {
	switch v := value.(type) {
	case nil:
		return []any{}
	case []any:
		return v
	case []*exp.Expression:
		return exp.ToList(v)
	default:
		return []any{v}
	}
}

// optionKeys returns the key set of a *_OPTIONS table for _match_texts.
func optionKeys(options map[string][][]string) map[string]bool {
	keys := make(map[string]bool, len(options))
	for k := range options {
		keys[k] = true
	}
	return keys
}

// pyExprStr approximates Python str(expr) (default-dialect SQL) for the
// Identifier nodes that reach _parse_definer.
func pyExprStr(e *exp.Expression) string {
	if e.Is(exp.Identifier) && e.GetBool("quoted") {
		return "\"" + e.Name() + "\""
	}
	return e.Name()
}

// creatableKindMapping mirrors self.dialect.CREATABLE_KIND_MAPPING.get(kind)
// or kind. The mapping is empty for every dialect except ClickHouse and is
// not generated into dialect.Flags, so the override is hand-written here.
func (p *Parser) creatableKindMapping(kind string) string {
	if p.DialectName == "clickhouse" && kind == "DATABASE" {
		return "SCHEMA"
	}
	return kind
}

// parseCSVAny mirrors _parse_csv for parse methods that can return an
// expression *or* a list (e.g. _parse_property).
func (p *Parser) parseCSVAny(parseMethod func(*Parser) any) []any {
	parseResult := parseMethod(p)
	items := []any{}
	if parseResult != nil {
		items = append(items, parseResult)
	}

	for p.match(tokens.COMMA) {
		if e, ok := parseResult.(*exp.Expression); ok {
			p.addComments(e)
		}
		parseResult = parseMethod(p)
		if parseResult != nil {
			items = append(items, parseResult)
		}
	}

	return items
}

// kwOnly reports whether every keyword in kw is in allowed (mirrors Python's
// TypeError on unexpected keyword arguments when false).
func kwOnly(kw []any, allowed ...string) bool {
	for i := 0; i < len(kw); i += 2 {
		name, _ := kw[i].(string)
		ok := false
		for _, a := range allowed {
			if name == a {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

func kwBool(kw []any, name string) bool {
	for i := 0; i < len(kw); i += 2 {
		if kw[i] == name {
			b, _ := kw[i+1].(bool)
			return b
		}
	}
	return false
}

func kwAny(kw []any, name string) any {
	for i := 0; i < len(kw); i += 2 {
		if kw[i] == name {
			return kw[i+1]
		}
	}
	return nil
}

// _parse_partitioned_by_bucket_or_truncate
func (p *Parser) parsePartitionedByBucketOrTruncate() *exp.Expression {
	if !p.matchNA(tokens.L_PAREN) {
		// Partitioning by bucket or truncate follows the syntax:
		// PARTITION BY (BUCKET(..) | TRUNCATE(..))
		// If we don't have parenthesis after each keyword, we should instead parse this as an identifier
		p.retreat(p.index - 1)
		return nil
	}

	klass := exp.PartitionByTruncate
	if strings.ToUpper(p.prev.Text) == "BUCKET" {
		klass = exp.PartitionedByBucket
	}

	args := p.parseWrappedCSV(func(pp *Parser) *exp.Expression {
		if primary := pp.parsePrimary(); primary != nil {
			return primary
		}
		return pp.parseColumn()
	}, tokens.COMMA, false)
	this, expression := seqGet(args, 0), seqGet(args, 1)

	if this.Is(exp.Literal) {
		// Check for Iceberg partition transforms (bucket / truncate) and ensure their arguments are in the right order
		//  - For Hive, it's `bucket(<num buckets>, <col name>)` or `truncate(<num_chars>, <col_name>)`
		//  - For Trino, it's reversed - `bucket(<col name>, <num buckets>)` or `truncate(<col_name>, <num_chars>)`
		// Both variants are canonicalized in the latter i.e `bucket(<col name>, <num buckets>)`
		//
		// Hive ref: https://docs.aws.amazon.com/athena/latest/ug/querying-iceberg-creating-tables.html#querying-iceberg-partitioning
		// Trino ref: https://docs.aws.amazon.com/athena/latest/ug/create-table-as.html#ctas-table-properties
		this, expression = expression, this
	}

	return p.expr(exp.New(klass, "this", anyOrNil(this), "expression", anyOrNil(expression)))
}

// _parse_to_table
func (p *Parser) parseToTable() *exp.Expression {
	table := p.parseTableParts(true, false, false, false)
	return p.expr(exp.New(exp.ToTableProperty, "this", anyOrNil(table)))
}

// _parse_ttl
// https://clickhouse.com/docs/en/engines/table-engines/mergetree-family/mergetree#mergetree-table-ttl
func (p *Parser) parseTTL() *exp.Expression {
	parseTTLAction := func(pp *Parser) *exp.Expression {
		this := pp.parseBitwise()

		if pp.matchTextSeq("DELETE") {
			return pp.expr(exp.New(exp.MergeTreeTTLAction, "this", anyOrNil(this), "delete", true))
		}
		if pp.matchTextSeq("RECOMPRESS") {
			return pp.expr(exp.New(exp.MergeTreeTTLAction, "this", anyOrNil(this), "recompress", anyOrNil(pp.parseBitwise())))
		}
		if pp.matchTextSeq("TO", "DISK") {
			return pp.expr(exp.New(exp.MergeTreeTTLAction, "this", anyOrNil(this), "to_disk", anyOrNil(pp.parseString())))
		}
		if pp.matchTextSeq("TO", "VOLUME") {
			return pp.expr(exp.New(exp.MergeTreeTTLAction, "this", anyOrNil(this), "to_volume", anyOrNil(pp.parseString())))
		}

		return this
	}

	expressions := p.parseCSV(parseTTLAction)
	where := p.parseWhere(false)
	group := p.parseGroup(false)

	var aggregates any
	if group != nil && p.match(tokens.SET) {
		aggregates = exp.ToList(p.parseCSV((*Parser).parseSetItem))
	}

	return p.expr(exp.New(exp.MergeTreeTTL,
		"expressions", expressions,
		"where", anyOrNil(where),
		"group", anyOrNil(group),
		"aggregates", aggregates,
	))
}

// _parse_drop
func (p *Parser) parseDrop(exists bool) *exp.Expression {
	start := p.prev
	temporary := p.match(tokens.TEMPORARY)
	materialized := p.matchTextSeq("MATERIALIZED")
	iceberg := p.matchTextSeq("ICEBERG")

	kind := ""
	if p.matchSet(p.settings.Creatables) {
		kind = strings.ToUpper(p.prev.Text)
	}
	if kind == "" || (iceberg && kind != "" && kind != "TABLE") {
		return p.parseAsCommand(start)
	}

	concurrently := p.matchTextSeq("CONCURRENTLY")
	var ifExists any = true
	if !exists {
		ifExists = p.parseExists(false)
	}

	var this *exp.Expression
	if kind == "COLUMN" {
		this = p.parseColumn()
	} else {
		this = p.parseTableParts(true, kind == "SCHEMA", false, false)
	}

	var cluster *exp.Expression
	if p.match(tokens.ON) {
		cluster = p.parseOnProperty()
	}

	var expressions any
	if p.matchNA(tokens.L_PAREN) {
		expressions = exp.ToList(p.parseWrappedCSV(func(pp *Parser) *exp.Expression {
			return pp.parseTypes(false, false, true, false)
		}, tokens.COMMA, false))
	}

	cascadeOrRestrict := ""
	if p.matchTexts(map[string]bool{"CASCADE": true, "RESTRICT": true}) {
		cascadeOrRestrict = strings.ToUpper(p.prev.Text)
	}

	return p.expr(exp.New(exp.Drop,
		"exists", ifExists,
		"this", anyOrNil(this),
		"expressions", expressions,
		"kind", p.creatableKindMapping(kind),
		"temporary", temporary,
		"materialized", materialized,
		"cascade", cascadeOrRestrict == "CASCADE",
		"restrict", cascadeOrRestrict == "RESTRICT",
		"constraints", p.matchTextSeq("CONSTRAINTS"),
		"purge", p.matchTextSeq("PURGE"),
		"cluster", anyOrNil(cluster),
		"concurrently", concurrently,
		"sync", p.matchTextSeq("SYNC"),
		"iceberg", iceberg,
	))
}

// _parse_create
func (p *Parser) parseCreateBase() *exp.Expression {
	// Note: this can't be None because we've matched a statement parser
	start := p.prev

	replace := start.Type == tokens.REPLACE ||
		p.matchPair(tokens.OR, tokens.REPLACE) ||
		p.matchPair(tokens.OR, tokens.ALTER)
	refresh := p.matchPair(tokens.OR, tokens.REFRESH)

	unique := p.match(tokens.UNIQUE)

	var clustered any
	if p.matchTextSeq("CLUSTERED", "COLUMNSTORE") {
		clustered = true
	} else if p.matchTextSeq("NONCLUSTERED", "COLUMNSTORE") || p.matchTextSeq("COLUMNSTORE") {
		clustered = false
	}

	if p.matchPairNA(tokens.TABLE, tokens.FUNCTION) {
		p.advance(1)
	}

	var properties *exp.Expression
	createToken := tokens.Sentinel
	if p.matchSet(p.settings.Creatables) {
		createToken = p.prev
	}

	if !createToken.Valid() {
		// exp.Properties.Location.POST_CREATE
		properties = p.parseProperties(nil)
		if p.matchSet(p.settings.Creatables) {
			createToken = p.prev
		}

		if properties == nil || !createToken.Valid() {
			return p.parseAsCommand(start)
		}
	}

	createTokenType := createToken.Type

	concurrently := p.matchTextSeq("CONCURRENTLY")
	exists := p.parseExists(true)
	var this *exp.Expression
	var expression *exp.Expression
	var indexes any
	var noSchemaBinding any
	var begin any
	var clone any

	extendProps := func(tempProps *exp.Expression) {
		if properties != nil && tempProps != nil {
			for _, e := range tempProps.GetList("expressions") {
				properties.Append("expressions", e)
			}
		} else if tempProps != nil {
			properties = tempProps
		}
	}

	if createTokenType == tokens.FUNCTION || createTokenType == tokens.PROCEDURE {
		this = p.parseUserDefinedFunction(createTokenType)

		// exp.Properties.Location.POST_SCHEMA ("schema" here is the UDF's type signature)
		extendProps(p.parseProperties(nil))

		if p.match(tokens.ALIAS) {
			expression = p.parseHeredoc()
		}

		var isTable bool
		var overloadMode bool
		if expression == nil &&
			createTokenType == tokens.FUNCTION &&
			this.Is(exp.UserDefinedFunction) &&
			truthy(this.Get("wrapped")) {
			preTableIndex := p.index
			isTable = p.match(tokens.TABLE)

			expression = p.parseExpression()
			overloadMode = expression != nil &&
				p.curr.Type == tokens.COMMA &&
				p.next.Type == tokens.L_PAREN
			if !overloadMode {
				p.retreat(preTableIndex)
				isTable = false
				expression = nil
			}
		}

		extendProps(p.parseFunctionProperties())

		if expression == nil {
			if p.match(tokens.COMMAND) {
				expression = p.parseAsCommand(p.prev)
			} else {
				begin = p.match(tokens.BEGIN)
				return_ := p.matchTextSeq("RETURN")

				if p.matchNA(tokens.STRING) {
					// Takes care of BigQuery's JavaScript UDF definitions that end in an OPTIONS property
					// # https://cloud.google.com/bigquery/docs/reference/standard-sql/data-definition-language#create_function_statement
					expression = p.parseString()
					extendProps(p.parseProperties(nil))
				} else {
					if createTokenType == tokens.FUNCTION {
						expression = p.parseUserDefinedFunctionExpression()
					} else {
						expression = p.parseBlock()
					}
				}

				if return_ {
					expression = p.expr(exp.New(exp.Return, "this", anyOrNil(expression)))
				}
			}
		}

		if overloadMode && expression != nil {
			expression = p.parseMacroOverloads(this, expression, isTable)
		}
	} else if createTokenType == tokens.INDEX {
		// Postgres allows anonymous indexes, eg. CREATE INDEX IF NOT EXISTS ON t(c)
		var index *exp.Expression
		var anonymous bool
		if !p.match(tokens.ON) {
			index = p.parseIdVar(true, nil)
			anonymous = false
		} else {
			index = nil
			anonymous = true
		}

		this = p.parseIndex(index, anonymous)
	} else if (createTokenType == tokens.CONSTRAINT && p.match(tokens.TRIGGER)) ||
		createTokenType == tokens.TRIGGER {
		isConstraint := createTokenType == tokens.CONSTRAINT
		if isConstraint {
			createToken = p.prev
		}

		triggerName := p.parseIdVar(true, nil)
		if triggerName == nil {
			return p.parseAsCommand(start)
		}

		timingVar := p.parseVarFromOptions(p.settings.TriggerTiming, false)
		var timing any
		if timingVar != nil {
			timing = timingVar.ThisValue()
		}
		if !truthy(timing) {
			return p.parseAsCommand(start)
		}

		events := p.parseTriggerEvents()
		if !p.match(tokens.ON) {
			p.raiseError("Expected ON in trigger definition", nil)
		}

		table := p.parseTableParts(false, false, false, false)
		var referencedTable any
		if p.match(tokens.FROM) {
			referencedTable = anyOrNil(p.parseTableParts(false, false, false, false))
		}
		deferrable, initially := p.parseTriggerDeferrable()
		referencing := p.parseTriggerReferencing()
		forEach := p.parseTriggerForEach()
		var when any = false
		if p.matchTextSeq("WHEN") {
			when = anyOrNil(p.parseWrapped((*Parser).parseDisjunction, true))
		}
		execute := p.parseTriggerExecute()

		if execute == nil {
			return p.parseAsCommand(start)
		}

		triggerProps := p.expr(exp.New(exp.TriggerProperties,
			"table", anyOrNil(table),
			"timing", timing,
			"events", events,
			"execute", execute,
			"constraint", isConstraint,
			"referenced_table", referencedTable,
			"deferrable", deferrable,
			"initially", initially,
			"referencing", anyOrNil(referencing),
			"for_each", forEach,
			"when", when,
		))

		this = triggerName
		extendProps(exp.New(exp.Properties, "expressions", exp.NewList(triggerProps)))
	} else if createTokenType == tokens.TYPE {
		this = p.parseTableParts(true, false, false, false)
		if this == nil || !p.match(tokens.ALIAS) {
			return p.parseAsCommand(start)
		}

		if p.match(tokens.ENUM) {
			expression = exp.New(exp.DataType,
				"this", exp.DTypeENUM,
				"expressions", p.parseWrappedCSV((*Parser).parseString, tokens.COMMA, false),
			)
		} else if p.matchNA(tokens.L_PAREN) {
			expression = p.parseSchema(nil)
		} else {
			return p.parseAsCommand(start)
		}
	} else if p.settings.DbCreatables[createTokenType] {
		tableParts := p.parseTableParts(true, createTokenType == tokens.SCHEMA, false, false)

		// exp.Properties.Location.POST_NAME
		p.match(tokens.COMMA)
		extendProps(p.parseProperties(boolPtr(true)))

		this = p.parseSchema(tableParts)

		// exp.Properties.Location.POST_SCHEMA and POST_WITH
		extendProps(p.parseProperties(nil))

		hasAlias := p.match(tokens.ALIAS)
		if !p.matchSetNA(p.settings.DdlSelectTokens) {
			// exp.Properties.Location.POST_ALIAS
			extendProps(p.parseProperties(nil))
		}

		if createTokenType == tokens.SEQUENCE {
			expression = p.parseTypes(false, false, true, false)
			props := p.parseProperties(nil)
			if props != nil {
				sequenceProps := exp.New(exp.SequenceProperties)
				var options []any
				// Mirrors Python's iteration over the live expressions list
				// while popping SequenceProperties nodes out of it.
				for i := 0; ; i++ {
					list := props.GetList("expressions")
					if i >= len(list) {
						break
					}
					prop, _ := list[i].(*exp.Expression)
					if prop.Is(exp.SequenceProperties) {
						for _, arg := range append([]string(nil), prop.ArgKeys()...) {
							value := prop.Get(arg)
							if arg == "options" {
								options = append(options, ensureList(value)...)
							} else {
								sequenceProps.Set(arg, value)
							}
						}
						prop.Pop()
					}
				}

				if len(options) > 0 {
					sequenceProps.Set("options", options)
				}

				props.Append("expressions", sequenceProps)
				extendProps(props)
			}
		} else {
			expression = p.parseDDLSelect()

			// Some dialects also support using a table as an alias instead of a SELECT.
			// Here we fallback to this as an alternative.
			if expression == nil && hasAlias {
				expression = p.tryParse(func() *exp.Expression {
					return p.parseTableParts(false, false, false, false)
				}, false)
			}
		}

		if createTokenType == tokens.TABLE {
			// exp.Properties.Location.POST_EXPRESSION
			extendProps(p.parseProperties(nil))

			idxList := []any{}
			for {
				index := p.parseIndex(nil, false)

				// exp.Properties.Location.POST_INDEX
				extendProps(p.parseProperties(nil))
				if index == nil {
					break
				}
				p.match(tokens.COMMA)
				idxList = append(idxList, index)
			}
			indexes = idxList
		} else if createTokenType == tokens.VIEW {
			if p.matchTextSeq("WITH", "NO", "SCHEMA", "BINDING") {
				noSchemaBinding = true
			}
		} else if createTokenType == tokens.SINK || createTokenType == tokens.SOURCE {
			extendProps(p.parseProperties(nil))
		}

		shallow := p.matchTextSeq("SHALLOW")

		if p.matchTexts(p.settings.CloneKeywords) {
			copyFlag := strings.ToLower(p.prev.Text) == "copy"
			clone = p.expr(exp.New(exp.Clone,
				"this", anyOrNil(p.parseTable(true, false, nil, false, false, false, false)),
				"shallow", shallow,
				"copy", copyFlag,
			))
		}
	}

	if p.curr.Valid() && !p.matchSetNA(map[tokens.TokenType]bool{tokens.R_PAREN: true, tokens.COMMA: true}) {
		return p.parseAsCommand(start)
	}

	createKindText := strings.ToUpper(createToken.Text)
	return p.expr(exp.New(exp.Create,
		"this", anyOrNil(this),
		"kind", p.creatableKindMapping(createKindText),
		"replace", replace,
		"refresh", refresh,
		"unique", unique,
		"expression", anyOrNil(expression),
		"exists", exists,
		"properties", anyOrNil(properties),
		"indexes", indexes,
		"no_schema_binding", noSchemaBinding,
		"begin", begin,
		"clone", clone,
		"concurrently", concurrently,
		"clustered", clustered,
	))
}

// _parse_sequence_properties
func (p *Parser) parseSequenceProperties() *exp.Expression {
	seq := exp.New(exp.SequenceProperties)

	options := []any{}
	index := p.index

	for p.curr.Valid() {
		p.match(tokens.COMMA)
		if p.matchTextSeq("INCREMENT") {
			p.matchTextSeq("BY")
			p.matchTextSeq("=")
			seq.Set("increment", p.parseTerm())
		} else if p.matchTextSeq("MINVALUE") {
			seq.Set("minvalue", p.parseTerm())
		} else if p.matchTextSeq("MAXVALUE") {
			seq.Set("maxvalue", p.parseTerm())
		} else if p.match(tokens.START_WITH) || p.matchTextSeq("START") {
			p.matchTextSeq("=")
			seq.Set("start", p.parseTerm())
		} else if p.matchTextSeq("CACHE") {
			// T-SQL allows empty CACHE which is initialized dynamically
			var cache any = true
			if number := p.parseNumber(); number != nil {
				cache = number
			}
			seq.Set("cache", cache)
		} else if p.matchTextSeq("OWNED", "BY") {
			// "OWNED BY NONE" is the default
			if p.matchTextSeq("NONE") {
				seq.Set("owned", nil)
			} else {
				seq.Set("owned", p.parseColumn())
			}
		} else {
			opt := p.parseVarFromOptions(p.settings.CreateSequence, false)
			if opt != nil {
				options = append(options, opt)
			} else {
				break
			}
		}
	}

	if len(options) > 0 {
		seq.Set("options", options)
	} else {
		seq.Set("options", nil)
	}
	if p.index == index {
		return nil
	}
	return seq
}

// _parse_trigger_events
func (p *Parser) parseTriggerEvents() []*exp.Expression {
	var events []*exp.Expression

	for {
		var eventType any = false
		if p.matchSet(p.settings.TriggerEvents) {
			eventType = strings.ToUpper(p.prev.Text)
		}

		if !truthy(eventType) {
			p.raiseError("Expected trigger event (INSERT, UPDATE, DELETE, TRUNCATE)", nil)
		}

		var columns any
		if eventType == "UPDATE" && p.matchTextSeq("OF") {
			columns = exp.ToList(p.parseCSV((*Parser).parseColumn))
		}

		events = append(events, p.expr(exp.New(exp.TriggerEvent, "this", eventType, "columns", columns)))

		if !p.match(tokens.OR) {
			break
		}
	}

	return events
}

// _parse_trigger_deferrable
func (p *Parser) parseTriggerDeferrable() (any, any) {
	deferrableVar := p.parseVarFromOptions(p.settings.TriggerDeferrable, false)
	var deferrable any
	if deferrableVar != nil {
		deferrable = deferrableVar.ThisValue()
	}

	var initially any
	if truthy(deferrable) && p.matchTextSeq("INITIALLY") {
		if p.matchTexts(map[string]bool{"IMMEDIATE": true, "DEFERRED": true}) {
			initially = strings.ToUpper(p.prev.Text)
		}
	}

	return deferrable, initially
}

// _parse_trigger_referencing_clause
func (p *Parser) parseTriggerReferencingClause(keyword string) *exp.Expression {
	if !p.matchTextSeq(keyword) {
		return nil
	}
	if !p.matchTextSeq("TABLE") {
		p.raiseError("Expected TABLE after "+keyword+" in REFERENCING clause", nil)
	}
	p.matchTextSeq("AS")
	return p.parseIdVar(true, nil)
}

// _parse_trigger_referencing
func (p *Parser) parseTriggerReferencing() *exp.Expression {
	if !p.matchTextSeq("REFERENCING") {
		return nil
	}

	var oldAlias *exp.Expression
	var newAlias *exp.Expression

	for {
		if alias := p.parseTriggerReferencingClause("OLD"); alias != nil {
			if oldAlias != nil {
				p.raiseError("Duplicate OLD clause in REFERENCING", nil)
			}
			oldAlias = alias
		} else if alias := p.parseTriggerReferencingClause("NEW"); alias != nil {
			if newAlias != nil {
				p.raiseError("Duplicate NEW clause in REFERENCING", nil)
			}
			newAlias = alias
		} else {
			break
		}
	}

	if oldAlias == nil && newAlias == nil {
		p.raiseError("REFERENCING clause requires at least OLD TABLE or NEW TABLE", nil)
	}

	return p.expr(exp.New(exp.TriggerReferencing, "old", anyOrNil(oldAlias), "new", anyOrNil(newAlias)))
}

// _parse_trigger_for_each
func (p *Parser) parseTriggerForEach() any {
	if !p.matchTextSeq("FOR", "EACH") {
		return nil
	}

	if p.matchTexts(map[string]bool{"ROW": true, "STATEMENT": true}) {
		return strings.ToUpper(p.prev.Text)
	}
	return nil
}

// _parse_trigger_execute
func (p *Parser) parseTriggerExecute() *exp.Expression {
	if !p.match(tokens.EXECUTE) {
		return nil
	}

	if !p.matchSet(map[tokens.TokenType]bool{tokens.FUNCTION: true, tokens.PROCEDURE: true}) {
		p.raiseError("Expected FUNCTION or PROCEDURE after EXECUTE", nil)
	}

	funcCall := p.parseColumn()
	return p.expr(exp.New(exp.TriggerExecute, "this", anyOrNil(funcCall)))
}

// _parse_property_before
func (p *Parser) parsePropertyBefore() any {
	// only used for teradata currently
	p.match(tokens.COMMA)

	var kwargs []any
	addKw := func(key string, value any) {
		if truthy(value) {
			kwargs = append(kwargs, key, value)
		}
	}
	addKw("no", p.matchTextSeq("NO"))
	addKw("dual", p.matchTextSeq("DUAL"))
	addKw("before", p.matchTextSeq("BEFORE"))
	addKw("default", p.matchTextSeq("DEFAULT"))
	var local any = false
	if p.matchTextSeq("LOCAL") {
		local = "LOCAL"
	} else if p.matchTextSeq("NOT", "LOCAL") {
		local = "NOT LOCAL"
	}
	addKw("local", local)
	addKw("after", p.matchTextSeq("AFTER"))
	addKw("minimum", p.matchTexts(map[string]bool{"MIN": true, "MINIMUM": true}))
	addKw("maximum", p.matchTexts(map[string]bool{"MAX": true, "MAXIMUM": true}))

	if p.matchTexts(p.settings.PropertyParsersKeys) {
		prevText := p.prev.Text
		result, ok := p.propertyParser(strings.ToUpper(prevText), kwargs)
		if !ok {
			// Python: TypeError from the parser lambda not accepting kwargs.
			p.raiseError("Cannot parse property '"+prevText+"'", nil)
		}
		return result
	}

	return nil
}

// _parse_wrapped_properties
func (p *Parser) parseWrappedProperties() []any {
	wrapped := p.match(tokens.L_PAREN)
	if !wrapped {
		p.raiseError("Expecting (", nil)
	}
	result := p.parseCSVAny((*Parser).parsePropertyAny)
	if wrapped {
		p.matchRParen()
	}
	return result
}

// _parse_property — faithful form: returns an expression, a list, or nil.
func (p *Parser) parsePropertyAny() any {
	if p.matchTexts(p.settings.PropertyParsersKeys) {
		result, _ := p.propertyParser(strings.ToUpper(p.prev.Text), nil)
		return result
	}

	if p.match(tokens.DEFAULT) && p.matchTexts(p.settings.PropertyParsersKeys) {
		result, ok := p.propertyParser(strings.ToUpper(p.prev.Text), []any{"default", true})
		if !ok {
			// Python raises an uncaught TypeError here; surface a parse error.
			p.raiseError("Cannot parse property '"+p.prev.Text+"'", nil)
		}
		return result
	}

	if p.matchTextSeq("COMPOUND", "SORTKEY") {
		return anyOrNil(p.parseSortkey(true))
	}

	if p.matchTextSeq("PARAMETER", "STYLE", "PANDAS") {
		return anyOrNil(p.expr(exp.New(exp.ParameterStyleProperty, "this", "PANDAS")))
	}

	index := p.index

	seqProps := p.parseSequenceProperties()
	if seqProps != nil {
		return seqProps
	}

	p.retreat(index)
	key := p.parseColumn()

	if !p.match(tokens.EQ) {
		p.retreat(index)
		return nil
	}

	// Transform the key to exp.Dot if it's dotted identifiers wrapped in exp.Column or to exp.Var otherwise
	if key.Is(exp.Column) {
		if len(columnParts(key)) > 1 {
			key = columnToDot(key)
		} else {
			key = exp.NewVar(key.Name())
		}
	}

	value := p.parseBitwise()
	if value == nil {
		value = p.parseVar(true, nil, false)
	}

	// Transform the value to exp.Var if it was parsed as exp.Column(exp.Identifier())
	if value.Is(exp.Column) {
		value = exp.NewVar(value.Name())
	}

	return anyOrNil(p.expr(exp.New(exp.Property, "this", anyOrNil(key), "value", anyOrNil(value))))
}

// _parse_property — frozen single-expression wrapper (Python can also return
// a list; internal callers use parsePropertyAny for that).
func (p *Parser) parseProperty() *exp.Expression {
	result, _ := p.parsePropertyAny().(*exp.Expression)
	return result
}

// propertyParser dispatches PROPERTY_PARSERS[key](self, **kwargs); ok=false
// mirrors Python's TypeError when the parser doesn't accept the kwargs.
func (p *Parser) propertyParser(key string, kw []any) (any, bool) {
	if p.over != nil && p.over.PropertyParsers != nil {
		if f, ok := p.over.PropertyParsers[key]; ok {
			// a typed-nil expression must become an untyped nil so the
			// callers' truthiness checks behave like Python None.
			result := f(p)
			if e, ok := result.(*exp.Expression); ok && e == nil {
				return nil, true
			}
			return result, true
		}
	}

	switch key {
	case "CHARSET", "CHARACTER SET":
		if !kwOnly(kw, "default") {
			return nil, false
		}
		return anyOrNil(p.parseCharacterSet(kwBool(kw, "default"))), true
	case "COLLATE":
		return anyOrNil(p.propertyAssignment(exp.CollateProperty, kw...)), true
	case "DATABLOCKSIZE":
		if !kwOnly(kw, "default", "minimum", "maximum") {
			return nil, false
		}
		return anyOrNil(p.parseDatablocksize(kwAny(kw, "default"), kwAny(kw, "minimum"), kwAny(kw, "maximum"))), true
	case "FALLBACK":
		if !kwOnly(kw, "no") {
			return nil, false
		}
		return anyOrNil(p.parseFallback(kwBool(kw, "no"))), true
	case "JOURNAL":
		return anyOrNil(p.parseJournal(kw...)), true
	case "LOG":
		if !kwOnly(kw, "no") {
			return nil, false
		}
		return anyOrNil(p.parseLog(kwBool(kw, "no"))), true
	case "MERGEBLOCKRATIO":
		if !kwOnly(kw, "no", "default") {
			return nil, false
		}
		return anyOrNil(p.parseMergeblockratio(kwBool(kw, "no"), kwBool(kw, "default"))), true
	}

	if len(kw) > 0 {
		// Python: TypeError from unexpected keyword arguments.
		return nil, false
	}

	switch key {
	case "ALLOWED_VALUES":
		return anyOrNil(p.expr(exp.New(exp.AllowedValuesProperty,
			"expressions", p.parseCSV((*Parser).parsePrimary)))), true
	case "ALGORITHM":
		return anyOrNil(p.propertyAssignment(exp.AlgorithmProperty)), true
	case "AUTO":
		return anyOrNil(p.parseAutoProperty()), true
	case "AUTO_INCREMENT":
		return anyOrNil(p.propertyAssignment(exp.AutoIncrementProperty)), true
	case "BACKUP":
		return anyOrNil(p.expr(exp.New(exp.BackupProperty, "this", anyOrNil(p.parseVar(true, nil, false))))), true
	case "BLOCKCOMPRESSION":
		return anyOrNil(p.parseBlockcompression()), true
	case "CHECKSUM":
		return anyOrNil(p.parseChecksum()), true
	case "CLUSTER BY":
		return anyOrNil(p.parseClusterProperty()), true
	case "CLUSTERED":
		return anyOrNil(p.parseClusteredBy()), true
	case "COMMENT":
		return anyOrNil(p.propertyAssignment(exp.SchemaCommentProperty)), true
	case "CONTAINS":
		return anyOrNil(p.parseContainsProperty()), true
	case "COPY":
		return anyOrNil(p.parseCopyProperty()), true
	case "DATA_DELETION":
		return anyOrNil(p.parseDataDeletionProperty()), true
	case "DEFINER":
		return anyOrNil(p.parseDefiner()), true
	case "DETERMINISTIC":
		return anyOrNil(p.expr(exp.New(exp.StabilityProperty, "this", literalString("IMMUTABLE")))), true
	case "DISTRIBUTED":
		return anyOrNil(p.parseDistributedProperty()), true
	case "DUPLICATE":
		return anyOrNil(p.parseCompositeKeyProperty(exp.DuplicateKeyProperty)), true
	case "DYNAMIC":
		return anyOrNil(p.expr(exp.New(exp.DynamicProperty))), true
	case "DISTKEY":
		return anyOrNil(p.parseDistkey()), true
	case "DISTSTYLE":
		return anyOrNil(p.propertyAssignment(exp.DistStyleProperty)), true
	case "EMPTY":
		return anyOrNil(p.expr(exp.New(exp.EmptyProperty))), true
	case "ENGINE":
		return anyOrNil(p.propertyAssignment(exp.EngineProperty)), true
	case "ENVIRONMENT":
		return anyOrNil(p.expr(exp.New(exp.EnviromentProperty,
			"expressions", p.parseWrappedCSV((*Parser).parseAssignment, tokens.COMMA, false)))), true
	case "HANDLER":
		return anyOrNil(p.propertyAssignment(exp.HandlerProperty)), true
	case "EXECUTE":
		return anyOrNil(p.propertyAssignment(exp.ExecuteAsProperty)), true
	case "EXTERNAL":
		return anyOrNil(p.expr(exp.New(exp.ExternalProperty))), true
	case "FORMAT":
		return anyOrNil(p.propertyAssignment(exp.FileFormatProperty)), true
	case "FREESPACE":
		return anyOrNil(p.parseFreespace()), true
	case "GLOBAL":
		return anyOrNil(p.expr(exp.New(exp.GlobalProperty))), true
	case "HEAP":
		return anyOrNil(p.expr(exp.New(exp.HeapProperty))), true
	case "ICEBERG":
		return anyOrNil(p.expr(exp.New(exp.IcebergProperty))), true
	case "IMMUTABLE":
		return anyOrNil(p.expr(exp.New(exp.StabilityProperty, "this", literalString("IMMUTABLE")))), true
	case "INHERITS":
		return anyOrNil(p.expr(exp.New(exp.InheritsProperty,
			"expressions", p.parseWrappedCSV(func(pp *Parser) *exp.Expression {
				return pp.parseTable(false, false, nil, false, false, false, false)
			}, tokens.COMMA, false)))), true
	case "INPUT":
		return anyOrNil(p.expr(exp.New(exp.InputModelProperty, "this", anyOrNil(p.parseSchema(nil))))), true
	case "LANGUAGE":
		return anyOrNil(p.propertyAssignment(exp.LanguageProperty)), true
	case "LAYOUT":
		return anyOrNil(p.parseDictProperty("LAYOUT")), true
	case "LIFETIME":
		return anyOrNil(p.parseDictRange("LIFETIME")), true
	case "LIKE":
		return anyOrNil(p.parseCreateLike()), true
	case "LOCATION":
		return anyOrNil(p.propertyAssignment(exp.LocationProperty)), true
	case "LOCK", "LOCKING":
		return anyOrNil(p.parseLocking()), true
	case "MATERIALIZED":
		return anyOrNil(p.expr(exp.New(exp.MaterializedProperty))), true
	case "MODIFIES":
		return anyOrNil(p.parseModifiesProperty()), true
	case "MULTISET":
		return anyOrNil(p.expr(exp.New(exp.SetProperty, "multi", true))), true
	case "NO":
		return anyOrNil(p.parseNoProperty()), true
	case "ON":
		return anyOrNil(p.parseOnProperty()), true
	case "ORDER BY":
		return anyOrNil(p.parseOrder(nil, true)), true
	case "OUTPUT":
		return anyOrNil(p.expr(exp.New(exp.OutputModelProperty, "this", anyOrNil(p.parseSchema(nil))))), true
	case "PARTITION":
		return anyOrNil(p.parsePartitionedOf()), true
	case "PARTITION BY", "PARTITIONED BY", "PARTITIONED_BY":
		return anyOrNil(p.parsePartitionedBy()), true
	case "PRIMARY KEY":
		return anyOrNil(p.parsePrimaryKey(false, true, false)), true
	case "RANGE":
		return anyOrNil(p.parseDictRange("RANGE")), true
	case "READS":
		return anyOrNil(p.parseReadsProperty()), true
	case "REMOTE":
		return anyOrNil(p.parseRemoteWithConnection()), true
	case "RETURNS":
		return anyOrNil(p.parseReturns()), true
	case "STRICT":
		return anyOrNil(p.expr(exp.New(exp.StrictProperty))), true
	case "STREAMING":
		return anyOrNil(p.expr(exp.New(exp.StreamingTableProperty))), true
	case "ROW":
		return anyOrNil(p.parseRow()), true
	case "ROW_FORMAT":
		return anyOrNil(p.propertyAssignment(exp.RowFormatProperty)), true
	case "SAMPLE":
		var this any = false
		if p.matchTextSeq("BY") {
			this = anyOrNil(p.parseBitwise())
		}
		return anyOrNil(p.expr(exp.New(exp.SampleProperty, "this", this))), true
	case "SECURE":
		return anyOrNil(p.expr(exp.New(exp.SecureProperty))), true
	case "SECURITY", "SQL SECURITY":
		return anyOrNil(p.parseSqlSecurity()), true
	case "SET":
		return anyOrNil(p.expr(exp.New(exp.SetProperty, "multi", false))), true
	case "SETTINGS":
		return anyOrNil(p.parseSettingsProperty()), true
	case "SHARING":
		return anyOrNil(p.propertyAssignment(exp.SharingProperty)), true
	case "SORTKEY":
		return anyOrNil(p.parseSortkey(false)), true
	case "SOURCE":
		return anyOrNil(p.parseDictProperty("SOURCE")), true
	case "STABLE":
		return anyOrNil(p.expr(exp.New(exp.StabilityProperty, "this", literalString("STABLE")))), true
	case "STORED":
		return anyOrNil(p.parseStored()), true
	case "SYSTEM_VERSIONING":
		return anyOrNil(p.parseSystemVersioningProperty(false)), true
	case "TBLPROPERTIES":
		return p.parseWrappedProperties(), true
	case "TEMP", "TEMPORARY":
		return anyOrNil(p.expr(exp.New(exp.TemporaryProperty))), true
	case "TO":
		return anyOrNil(p.parseToTable()), true
	case "TRANSIENT":
		return anyOrNil(p.expr(exp.New(exp.TransientProperty))), true
	case "TRANSFORM":
		return anyOrNil(p.expr(exp.New(exp.TransformModelProperty,
			"expressions", p.parseWrappedCSV((*Parser).parseExpression, tokens.COMMA, false)))), true
	case "TTL":
		return anyOrNil(p.parseTTL()), true
	case "USING":
		return anyOrNil(p.propertyAssignment(exp.FileFormatProperty)), true
	case "UNLOGGED":
		return anyOrNil(p.expr(exp.New(exp.UnloggedProperty))), true
	case "VOLATILE":
		return anyOrNil(p.parseVolatileProperty()), true
	case "WITH":
		return p.parseWithProperty(), true
	}

	notPorted("PROPERTY_PARSERS[" + key + "]")
	return nil, false
}

// _parse_stored
func (p *Parser) parseStored() *exp.Expression {
	if p.matchTextSeq("BY") {
		return p.expr(exp.New(exp.StorageHandlerProperty, "this", anyOrNil(p.parseVarOrString(false))))
	}

	p.match(tokens.ALIAS)
	var inputFormat *exp.Expression
	if p.matchTextSeq("INPUTFORMAT") {
		inputFormat = p.parseString()
	}
	var outputFormat *exp.Expression
	if p.matchTextSeq("OUTPUTFORMAT") {
		outputFormat = p.parseString()
	}

	var this any
	if inputFormat != nil || outputFormat != nil {
		this = p.expr(exp.New(exp.InputOutputFormat,
			"input_format", anyOrNil(inputFormat),
			"output_format", anyOrNil(outputFormat),
		))
	} else {
		value := p.parseVarOrString(false)
		if value == nil {
			value = p.parseNumber()
		}
		if value == nil {
			value = p.parseIdVar(true, nil)
		}
		this = anyOrNil(value)
	}

	return p.expr(exp.New(exp.FileFormatProperty, "this", this, "hive_format", true))
}

// _parse_property_assignment
func (p *Parser) propertyAssignment(kind exp.Kind, extraPairs ...any) *exp.Expression {
	p.match(tokens.EQ)
	p.match(tokens.ALIAS)

	pairs := append([]any{"this", anyOrNil(p.parseUnquotedField())}, extraPairs...)
	return p.expr(exp.New(kind, pairs...))
}

// _parse_properties
func (p *Parser) parseProperties(before *bool) *exp.Expression {
	var properties []any
	for {
		var prop any
		if before != nil && *before {
			prop = p.parsePropertyBefore()
		} else {
			prop = p.parsePropertyAny()
		}
		if !truthy(prop) {
			break
		}
		properties = append(properties, ensureList(prop)...)
	}

	if len(properties) > 0 {
		return p.expr(exp.New(exp.Properties, "expressions", properties))
	}

	return nil
}

// _parse_fallback
func (p *Parser) parseFallback(no bool) *exp.Expression {
	return p.expr(exp.New(exp.FallbackProperty, "no", no, "protection", p.matchTextSeq("PROTECTION")))
}

// _parse_sql_security
func (p *Parser) parseSqlSecurity() *exp.Expression {
	var this any = false
	if p.matchTexts(p.settings.SecurityPropertyKeywords) {
		this = strings.ToUpper(p.prev.Text)
	}
	return p.expr(exp.New(exp.SqlSecurityProperty, "this", this))
}

// _parse_settings_property
func (p *Parser) parseSettingsProperty() *exp.Expression {
	return p.expr(exp.New(exp.SettingsProperty,
		"expressions", p.parseCSV((*Parser).parseAssignment)))
}

// _parse_volatile_property
func (p *Parser) parseVolatileProperty() *exp.Expression {
	preVolatileToken := tokens.Sentinel
	if p.index >= 2 {
		preVolatileToken = p.tokens[p.index-2]
	}

	if preVolatileToken.Valid() && p.settings.PreVolatileTokens[preVolatileToken.Type] {
		return exp.New(exp.VolatileProperty)
	}

	return p.expr(exp.New(exp.StabilityProperty, "this", literalString("VOLATILE")))
}

// _parse_retention_period
func (p *Parser) parseRetentionPeriod() *exp.Expression {
	// Parse TSQL's HISTORY_RETENTION_PERIOD: {INFINITE | <number> DAY | DAYS | MONTH ...}
	number := p.parseNumber()
	numberStr := ""
	if number != nil {
		numberStr = number.Name() + " "
	}
	unit := p.parseVar(true, nil, false)
	unitStr := "None" // mirrors Python f"{None}" when no unit was parsed
	if unit != nil {
		unitStr = unit.Name()
	}
	return exp.NewVar(numberStr + unitStr)
}

// _parse_system_versioning_property
func (p *Parser) parseSystemVersioningProperty(with_ bool) *exp.Expression {
	p.match(tokens.EQ)
	prop := p.expr(exp.New(exp.WithSystemVersioningProperty, "on", true, "with_", with_))

	if p.matchTextSeq("OFF") {
		prop.Set("on", false)
		return prop
	}

	p.match(tokens.ON)
	if p.match(tokens.L_PAREN) {
		for p.curr.Valid() && !p.match(tokens.R_PAREN) {
			if p.matchTextSeq("HISTORY_TABLE", "=") {
				prop.Set("this", p.parseTableParts(false, false, false, false))
			} else if p.matchTextSeq("DATA_CONSISTENCY_CHECK", "=") {
				if p.advanceAny(false).Valid() {
					prop.Set("data_consistency", strings.ToUpper(p.prev.Text))
				} else {
					prop.Set("data_consistency", nil)
				}
			} else if p.matchTextSeq("HISTORY_RETENTION_PERIOD", "=") {
				prop.Set("retention_period", p.parseRetentionPeriod())
			}

			p.match(tokens.COMMA)
		}
	}

	return prop
}

// _parse_data_deletion_property
func (p *Parser) parseDataDeletionProperty() *exp.Expression {
	p.match(tokens.EQ)
	on := p.matchTextSeq("ON") || !p.matchTextSeq("OFF")
	prop := p.expr(exp.New(exp.DataDeletionProperty, "on", on))

	if p.match(tokens.L_PAREN) {
		for p.curr.Valid() && !p.match(tokens.R_PAREN) {
			if p.matchTextSeq("FILTER_COLUMN", "=") {
				prop.Set("filter_column", p.parseColumn())
			} else if p.matchTextSeq("RETENTION_PERIOD", "=") {
				prop.Set("retention_period", p.parseRetentionPeriod())
			}

			p.match(tokens.COMMA)
		}
	}

	return prop
}

// _parse_distributed_property
func (p *Parser) parseDistributedProperty() *exp.Expression {
	kind := "HASH"
	var expressions any
	if p.matchTextSeq("BY", "HASH") {
		expressions = exp.ToList(p.parseWrappedCSV(func(pp *Parser) *exp.Expression {
			return pp.parseIdVar(true, nil)
		}, tokens.COMMA, false))
	} else if p.matchTextSeq("BY", "RANDOM") {
		kind = "RANDOM"
	}

	// If the BUCKETS keyword is not present, the number of buckets is AUTO
	var buckets any
	if p.matchTextSeq("BUCKETS") && !p.matchTextSeq("AUTO") {
		buckets = anyOrNil(p.parseNumber())
	}

	return p.expr(exp.New(exp.DistributedByProperty,
		"expressions", expressions,
		"kind", kind,
		"buckets", buckets,
		"order", anyOrNil(p.parseOrder(nil, false)),
	))
}

// _parse_composite_key_property
func (p *Parser) parseCompositeKeyProperty(kind exp.Kind) *exp.Expression {
	p.matchTextSeq("KEY")
	expressions := p.parseWrappedIdVars(false)
	return p.expr(exp.New(kind, "expressions", expressions))
}

// _parse_with_property
func (p *Parser) parseWithPropertyBase() any {
	if p.matchTextSeq("(", "SYSTEM_VERSIONING") {
		prop := p.parseSystemVersioningProperty(true)
		p.matchRParen()
		return anyOrNil(prop)
	}

	if p.matchNA(tokens.L_PAREN) {
		result := []any{}
		for _, i := range p.parseWrappedProperties() {
			if list, ok := i.([]any); ok {
				result = append(result, list...)
			} else {
				result = append(result, i)
			}
		}
		return result
	}

	if p.matchTextSeq("JOURNAL") {
		return anyOrNil(p.parseWithjournaltable())
	}

	if p.matchTexts(p.settings.ViewAttributes) {
		return anyOrNil(p.expr(exp.New(exp.ViewAttributeProperty, "this", strings.ToUpper(p.prev.Text))))
	}

	if p.matchTextSeq("DATA") {
		return anyOrNil(p.parseWithdata(false))
	} else if p.matchTextSeq("NO", "DATA") {
		return anyOrNil(p.parseWithdata(true))
	}

	if p.matchNA(tokens.SERDE_PROPERTIES) {
		return anyOrNil(p.parseSerdeProperties(true))
	}

	if p.match(tokens.SCHEMA) {
		return anyOrNil(p.expr(exp.New(exp.WithSchemaBindingProperty,
			"this", anyOrNil(p.parseVarFromOptions(p.settings.SchemaBindingOptions, true)))))
	}

	if p.matchTextsNA(optionKeys(p.settings.ProcedureOptions)) {
		return anyOrNil(p.expr(exp.New(exp.WithProcedureOptions,
			"expressions", p.parseCSV((*Parser).parseProcedureOption))))
	}

	if !p.next.Valid() {
		return nil
	}

	return anyOrNil(p.parseWithisolatedloading())
}

// _parse_procedure_option
func (p *Parser) parseProcedureOption() *exp.Expression {
	if p.matchTextSeq("EXECUTE", "AS") {
		this := p.parseVarFromOptions(p.settings.ExecuteAsOptions, false)
		if this == nil {
			this = p.parseString()
		}
		return p.expr(exp.New(exp.ExecuteAsProperty, "this", anyOrNil(this)))
	}

	return p.parseVarFromOptions(p.settings.ProcedureOptions, true)
}

// _parse_definer
// https://dev.mysql.com/doc/refman/8.0/en/create-view.html
func (p *Parser) parseDefinerBase() *exp.Expression {
	p.match(tokens.EQ)

	user := p.parseIdVar(true, nil)
	p.match(tokens.PARAMETER)
	host := p.parseIdVar(true, nil)
	hostStr := ""
	if host != nil {
		hostStr = pyExprStr(host)
	} else if p.match(tokens.MOD) {
		hostStr = p.prev.Text
	}

	if user == nil || hostStr == "" {
		return nil
	}

	return exp.New(exp.DefinerProperty, "this", pyExprStr(user)+"@"+hostStr)
}

// _parse_withjournaltable
func (p *Parser) parseWithjournaltable() *exp.Expression {
	p.match(tokens.TABLE)
	p.match(tokens.EQ)
	return p.expr(exp.New(exp.WithJournalTableProperty, "this", anyOrNil(p.parseTableParts(false, false, false, false))))
}

// _parse_log
func (p *Parser) parseLog(no bool) *exp.Expression {
	return p.expr(exp.New(exp.LogProperty, "no", no))
}

// _parse_journal
func (p *Parser) parseJournal(kw ...any) *exp.Expression {
	return p.expr(exp.New(exp.JournalProperty, kw...))
}

// _parse_checksum
func (p *Parser) parseChecksum() *exp.Expression {
	p.match(tokens.EQ)

	var on any
	if p.match(tokens.ON) {
		on = true
	} else if p.matchTextSeq("OFF") {
		on = false
	}

	return p.expr(exp.New(exp.ChecksumProperty, "on", on, "default", p.match(tokens.DEFAULT)))
}

// _parse_cluster
func (p *Parser) parseCluster() *exp.Expression {
	p.match(tokens.CLUSTER_BY)
	return p.expr(exp.New(exp.Cluster,
		"expressions", p.parseCSV((*Parser).parseColumn),
	))
}

// _parse_cluster_property
func (p *Parser) parseClusterPropertyBase() *exp.Expression {
	return p.expr(exp.New(exp.ClusterProperty,
		"expressions", p.parseWrappedCSV((*Parser).parseColumn, tokens.COMMA, false),
	))
}

// _parse_clustered_by
func (p *Parser) parseClusteredBy() *exp.Expression {
	p.matchTextSeq("BY")

	p.matchLParen()
	expressions := p.parseCSV((*Parser).parseColumn)
	p.matchRParen()

	var sortedBy any
	if p.matchTextSeq("SORTED", "BY") {
		p.matchLParen()
		sortedBy = exp.ToList(p.parseCSV(func(pp *Parser) *exp.Expression {
			return pp.parseOrdered(nil)
		}))
		p.matchRParen()
	}

	p.match(tokens.INTO)
	buckets := p.parseNumber()
	p.matchTextSeq("BUCKETS")

	return p.expr(exp.New(exp.ClusteredByProperty,
		"expressions", expressions,
		"sorted_by", sortedBy,
		"buckets", anyOrNil(buckets),
	))
}

// _parse_copy_property
func (p *Parser) parseCopyProperty() *exp.Expression {
	if !p.matchTextSeq("GRANTS") {
		p.retreat(p.index - 1)
		return nil
	}

	return p.expr(exp.New(exp.CopyGrantsProperty))
}

// _parse_freespace
func (p *Parser) parseFreespace() *exp.Expression {
	p.match(tokens.EQ)
	return p.expr(exp.New(exp.FreespaceProperty,
		"this", anyOrNil(p.parseNumber()), "percent", p.match(tokens.PERCENT)))
}

// _parse_mergeblockratio
func (p *Parser) parseMergeblockratio(no, default_ bool) *exp.Expression {
	if p.match(tokens.EQ) {
		return p.expr(exp.New(exp.MergeBlockRatioProperty,
			"this", anyOrNil(p.parseNumber()), "percent", p.match(tokens.PERCENT)))
	}

	return p.expr(exp.New(exp.MergeBlockRatioProperty, "no", no, "default", default_))
}

// _parse_datablocksize
func (p *Parser) parseDatablocksize(default_, minimum, maximum any) *exp.Expression {
	p.match(tokens.EQ)
	size := p.parseNumber()

	var units any
	if p.matchTexts(map[string]bool{"BYTES": true, "KBYTES": true, "KILOBYTES": true}) {
		units = p.prev.Text
	}

	return p.expr(exp.New(exp.DataBlocksizeProperty,
		"size", anyOrNil(size),
		"units", units,
		"default", default_,
		"minimum", minimum,
		"maximum", maximum,
	))
}

// _parse_blockcompression
func (p *Parser) parseBlockcompression() *exp.Expression {
	p.match(tokens.EQ)
	always := p.matchTextSeq("ALWAYS")
	manual := p.matchTextSeq("MANUAL")
	never := p.matchTextSeq("NEVER")
	default_ := p.matchTextSeq("DEFAULT")

	var autotemp any
	if p.matchTextSeq("AUTOTEMP") {
		autotemp = anyOrNil(p.parseSchema(nil))
	}

	return p.expr(exp.New(exp.BlockCompressionProperty,
		"always", always,
		"manual", manual,
		"never", never,
		"default", default_,
		"autotemp", autotemp,
	))
}

// _parse_withisolatedloading
func (p *Parser) parseWithisolatedloading() *exp.Expression {
	index := p.index
	no := p.matchTextSeq("NO")
	concurrent := p.matchTextSeq("CONCURRENT")

	if !p.matchTextSeq("ISOLATED", "LOADING") {
		p.retreat(index)
		return nil
	}

	target := p.parseVarFromOptions(p.settings.IsolatedLoadingOptions, false)
	return p.expr(exp.New(exp.IsolatedLoadingProperty,
		"no", no, "concurrent", concurrent, "target", anyOrNil(target)))
}

// _parse_locking
func (p *Parser) parseLocking() *exp.Expression {
	var kind any
	if p.match(tokens.TABLE) {
		kind = "TABLE"
	} else if p.match(tokens.VIEW) {
		kind = "VIEW"
	} else if p.match(tokens.ROW) {
		kind = "ROW"
	} else if p.matchTextSeq("DATABASE") {
		kind = "DATABASE"
	}

	var this any
	if kind == "DATABASE" || kind == "TABLE" || kind == "VIEW" {
		this = anyOrNil(p.parseTableParts(false, false, false, false))
	}

	var forOrIn any
	if p.match(tokens.FOR) {
		forOrIn = "FOR"
	} else if p.match(tokens.IN) {
		forOrIn = "IN"
	}

	var lockType any
	if p.matchTextSeq("ACCESS") {
		lockType = "ACCESS"
	} else if p.matchTexts(map[string]bool{"EXCL": true, "EXCLUSIVE": true}) {
		lockType = "EXCLUSIVE"
	} else if p.matchTextSeq("SHARE") {
		lockType = "SHARE"
	} else if p.matchTextSeq("READ") {
		lockType = "READ"
	} else if p.matchTextSeq("WRITE") {
		lockType = "WRITE"
	} else if p.matchTextSeq("CHECKSUM") {
		lockType = "CHECKSUM"
	}

	override := p.matchTextSeq("OVERRIDE")

	return p.expr(exp.New(exp.LockingProperty,
		"this", this,
		"kind", kind,
		"for_or_in", forOrIn,
		"lock_type", lockType,
		"override", override,
	))
}

// _parse_partition_bound_spec
func (p *Parser) parsePartitionBoundSpec() *exp.Expression {
	parsePartitionBoundExpr := func(pp *Parser) *exp.Expression {
		if pp.matchTextSeq("MINVALUE") {
			return exp.NewVar("MINVALUE")
		}
		if pp.matchTextSeq("MAXVALUE") {
			return exp.NewVar("MAXVALUE")
		}
		return pp.parseBitwise()
	}

	var this any
	var expression any
	var fromExpressions any
	var toExpressions any

	if p.match(tokens.IN) {
		this = exp.ToList(p.parseWrappedCSV((*Parser).parseBitwise, tokens.COMMA, false))
	} else if p.match(tokens.FROM) {
		fromExpressions = exp.ToList(p.parseWrappedCSV(parsePartitionBoundExpr, tokens.COMMA, false))
		p.matchTextSeq("TO")
		toExpressions = exp.ToList(p.parseWrappedCSV(parsePartitionBoundExpr, tokens.COMMA, false))
	} else if p.matchTextSeq("WITH", "(", "MODULUS") {
		this = anyOrNil(p.parseNumber())
		p.matchTextSeq(",", "REMAINDER")
		expression = anyOrNil(p.parseNumber())
		p.matchRParen()
	} else {
		p.raiseError("Failed to parse partition bound spec.", nil)
	}

	return p.expr(exp.New(exp.PartitionBoundSpec,
		"this", this,
		"expression", expression,
		"from_expressions", fromExpressions,
		"to_expressions", toExpressions,
	))
}

// _parse_partitioned_of
// https://www.postgresql.org/docs/current/sql-createtable.html
func (p *Parser) parsePartitionedOf() *exp.Expression {
	if !p.matchTextSeq("OF") {
		p.retreat(p.index - 1)
		return nil
	}

	this := p.parseTable(true, false, nil, false, false, false, false)

	var expression *exp.Expression
	if p.match(tokens.DEFAULT) {
		expression = exp.NewVar("DEFAULT")
	} else if p.matchTextSeq("FOR", "VALUES") {
		expression = p.parsePartitionBoundSpec()
	} else {
		p.raiseError("Expecting either DEFAULT or FOR VALUES clause.", nil)
	}

	return p.expr(exp.New(exp.PartitionedOfProperty, "this", anyOrNil(this), "expression", anyOrNil(expression)))
}

// _parse_partitioned_by
func (p *Parser) parsePartitionedByBase() *exp.Expression {
	p.match(tokens.EQ)
	this := p.parseSchema(nil)
	if this == nil {
		this = p.parseBracket(p.parseField(false, nil, false))
	}
	return p.expr(exp.New(exp.PartitionedByProperty, "this", anyOrNil(this)))
}

// _parse_withdata
func (p *Parser) parseWithdata(no bool) *exp.Expression {
	var statistics any
	if p.matchTextSeq("AND", "STATISTICS") {
		statistics = true
	} else if p.matchTextSeq("AND", "NO", "STATISTICS") {
		statistics = false
	}

	return p.expr(exp.New(exp.WithDataProperty, "no", no, "statistics", statistics))
}

// _parse_contains_property
func (p *Parser) parseContainsProperty() *exp.Expression {
	if p.matchTextSeq("SQL") {
		return p.expr(exp.New(exp.SqlReadWriteProperty, "this", "CONTAINS SQL"))
	}
	return nil
}

// _parse_modifies_property
func (p *Parser) parseModifiesProperty() *exp.Expression {
	if p.matchTextSeq("SQL", "DATA") {
		return p.expr(exp.New(exp.SqlReadWriteProperty, "this", "MODIFIES SQL DATA"))
	}
	return nil
}

// _parse_no_property
func (p *Parser) parseNoProperty() *exp.Expression {
	if p.matchTextSeq("PRIMARY", "INDEX") {
		return exp.New(exp.NoPrimaryIndexProperty)
	}
	if p.matchTextSeq("SQL") {
		return p.expr(exp.New(exp.SqlReadWriteProperty, "this", "NO SQL"))
	}
	return nil
}

// _parse_on_property
func (p *Parser) parseOnPropertyBase() *exp.Expression {
	if p.matchTextSeq("COMMIT", "PRESERVE", "ROWS") {
		return exp.New(exp.OnCommitProperty)
	}
	if p.matchTextSeq("COMMIT", "DELETE", "ROWS") {
		return exp.New(exp.OnCommitProperty, "delete", true)
	}
	return p.expr(exp.New(exp.OnProperty, "this", anyOrNil(p.parseSchema(p.parseIdVar(true, nil)))))
}

// _parse_reads_property
func (p *Parser) parseReadsProperty() *exp.Expression {
	if p.matchTextSeq("SQL", "DATA") {
		return p.expr(exp.New(exp.SqlReadWriteProperty, "this", "READS SQL DATA"))
	}
	return nil
}

// _parse_distkey
func (p *Parser) parseDistkey() *exp.Expression {
	return p.expr(exp.New(exp.DistKeyProperty,
		"this", anyOrNil(p.parseWrapped(func(pp *Parser) *exp.Expression {
			return pp.parseIdVar(true, nil)
		}, false))))
}

// _parse_create_like
func (p *Parser) parseCreateLike() *exp.Expression {
	table := p.parseTable(true, false, nil, false, false, false, false)

	options := []any{}
	for p.matchTexts(map[string]bool{"INCLUDING": true, "EXCLUDING": true}) {
		this := strings.ToUpper(p.prev.Text)

		idVar := p.parseIdVar(true, nil)
		if idVar == nil {
			return nil
		}

		options = append(options, p.expr(exp.New(exp.Property,
			"this", this,
			"value", exp.NewVar(strings.ToUpper(idVar.GetString("this"))),
		)))
	}

	return p.expr(exp.New(exp.LikeProperty, "this", anyOrNil(table), "expressions", options))
}

// _parse_sortkey
func (p *Parser) parseSortkey(compound bool) *exp.Expression {
	return p.expr(exp.New(exp.SortKeyProperty,
		"this", p.parseWrappedIdVars(false), "compound", compound))
}

// _parse_character_set
func (p *Parser) parseCharacterSet(default_ bool) *exp.Expression {
	p.match(tokens.EQ)
	return p.expr(exp.New(exp.CharacterSetProperty,
		"this", anyOrNil(p.parseVarOrString(false)), "default", default_))
}

// _parse_remote_with_connection
func (p *Parser) parseRemoteWithConnection() *exp.Expression {
	p.matchTextSeq("WITH", "CONNECTION")
	return p.expr(exp.New(exp.RemoteWithConnectionModelProperty,
		"this", anyOrNil(p.parseTableParts(false, false, false, false))))
}

// _parse_returns
func (p *Parser) parseReturnsBase() *exp.Expression {
	var value any
	var null any
	isTable := p.match(tokens.TABLE)

	if isTable {
		if p.match(tokens.LT) {
			value = p.expr(exp.New(exp.Schema,
				"this", "TABLE",
				"expressions", p.parseCSV(func(pp *Parser) *exp.Expression {
					return pp.parseStructTypes(false)
				}),
			))
			if !p.match(tokens.GT) {
				p.raiseError("Expecting >", nil)
			}
		} else {
			value = anyOrNil(p.parseSchema(exp.NewVar("TABLE")))
		}
	} else if p.matchTextSeq("NULL", "ON", "NULL", "INPUT") {
		null = true
		value = nil
	} else {
		value = anyOrNil(p.parseTypes(false, false, true, false))
	}

	return p.expr(exp.New(exp.ReturnsProperty, "this", value, "is_table", isTable, "null", null))
}

// _parse_index_params
func (p *Parser) parseIndexParamsBase() *exp.Expression {
	var using any
	if p.match(tokens.USING) {
		using = anyOrNil(p.parseVar(true, nil, false))
	}

	var columns any
	if p.matchNA(tokens.L_PAREN) {
		columns = exp.ToList(p.parseWrappedCSV((*Parser).parseWithOperator, tokens.COMMA, false))
	}

	var include any
	if p.matchTextSeq("INCLUDE") {
		include = exp.ToList(p.parseWrappedIdVars(false))
	}
	partitionBy := p.parsePartitionBy()
	var withStorage any = false
	if p.match(tokens.WITH) {
		withStorage = p.parseWrappedProperties()
	}
	var tablespace any
	if p.matchTextSeq("USING", "INDEX", "TABLESPACE") {
		tablespace = anyOrNil(p.parseVar(true, nil, false))
	}
	where := p.parseWhere(false)

	var on any
	if p.match(tokens.ON) {
		on = anyOrNil(p.parseField(false, nil, false))
	}

	return p.expr(exp.New(exp.IndexParameters,
		"using", using,
		"columns", columns,
		"include", include,
		"partition_by", partitionBy,
		"where", anyOrNil(where),
		"with_storage", withStorage,
		"tablespace", tablespace,
		"on", on,
	))
}

// _parse_index
func (p *Parser) parseIndex(index *exp.Expression, anonymous bool) *exp.Expression {
	var unique any
	var primary any
	var amp any
	var table *exp.Expression

	if index != nil || anonymous {
		p.match(tokens.ON)
		p.match(tokens.TABLE) // hive
		table = p.parseTableParts(true, false, false, false)
	} else {
		unique = p.match(tokens.UNIQUE)
		primary = p.matchTextSeq("PRIMARY")
		amp = p.matchTextSeq("AMP")

		if !p.match(tokens.INDEX) {
			return nil
		}

		index = p.parseIdVar(true, nil)
		table = nil
	}

	params := p.parseIndexParams()

	return p.expr(exp.New(exp.Index,
		"this", anyOrNil(index),
		"table", anyOrNil(table),
		"unique", unique,
		"primary", primary,
		"amp", amp,
		"params", params,
	))
}

// _parse_schema
func (p *Parser) parseSchema(this *exp.Expression) *exp.Expression {
	index := p.index
	if !p.match(tokens.L_PAREN) {
		return this
	}

	// Disambiguate between schema and subquery/CTE, e.g. in INSERT INTO table (<expr>),
	// expr can be of both types
	if p.matchSet(p.settings.SelectStartTokens) {
		p.retreat(index)
		return this
	}
	args := p.parseCSV(func(pp *Parser) *exp.Expression {
		if constraint := pp.parseConstraint(); constraint != nil {
			return constraint
		}
		return pp.parseFieldDef()
	})
	p.matchRParen()
	return p.expr(exp.New(exp.Schema, "this", anyOrNil(this), "expressions", args))
}

// _parse_field_def
func (p *Parser) parseFieldDef() *exp.Expression {
	return p.parseColumnDef(p.parseField(true, nil, false), true)
}

// _parse_column_def
func (p *Parser) parseColumnDefBase(this *exp.Expression, computedColumn bool) *exp.Expression {
	// column defs are not really columns, they're identifiers
	if this.Is(exp.Column) {
		this = this.This()
	}

	if !computedColumn {
		p.match(tokens.ALIAS)
	}

	kind := p.parseTypes(false, true, true, false)

	if p.matchTextSeq("FOR", "ORDINALITY") {
		return p.expr(exp.New(exp.ColumnDef, "this", anyOrNil(this), "ordinality", true))
	}

	constraints := []any{}

	if (kind == nil && p.match(tokens.ALIAS)) ||
		p.matchTexts(map[string]bool{"ALIAS": true, "MATERIALIZED": true}) {
		persisted := strings.ToUpper(p.prev.Text) == "MATERIALIZED"
		cThis := p.parseDisjunction()
		persistedVal := persisted || p.matchTextSeq("PERSISTED")
		var dataType any
		if p.matchTextSeq("AUTO") {
			dataType = exp.New(exp.Var, "this", "AUTO")
		} else {
			dataType = anyOrNil(p.parseTypes(false, false, true, false))
		}
		constraintKind := exp.New(exp.ComputedColumnConstraint,
			"this", anyOrNil(cThis),
			"persisted", persistedVal,
			"data_type", dataType,
			"not_null", p.matchPair(tokens.NOT, tokens.NULL),
		)
		constraints = append(constraints, p.expr(exp.New(exp.ColumnConstraint, "kind", constraintKind)))
	} else if kind == nil && p.matchSetNA(map[tokens.TokenType]bool{tokens.IN: true, tokens.OUT: true}) {
		inOutConstraint := p.expr(exp.New(exp.InOutColumnConstraint,
			"input_", p.match(tokens.IN), "output", p.match(tokens.OUT)))
		constraints = append(constraints, inOutConstraint)
		kind = p.parseTypes(false, false, true, false)
	} else if kind != nil &&
		p.matchNA(tokens.ALIAS) &&
		(!p.settings.WrappedTransformColumnConstraint || p.next.Type == tokens.L_PAREN) {
		p.advance(1)
		cThis := p.parseDisjunction()
		persisted := p.matchTexts(map[string]bool{"STORED": true, "VIRTUAL": true}) &&
			strings.ToUpper(p.prev.Text) == "STORED"
		constraints = append(constraints, p.expr(exp.New(exp.ColumnConstraint,
			"kind", exp.New(exp.ComputedColumnConstraint,
				"this", anyOrNil(cThis),
				"persisted", persisted,
			),
		)))
	}

	for {
		constraint := p.parseColumnConstraint()
		if constraint == nil {
			break
		}
		constraints = append(constraints, constraint)
	}

	if kind == nil && len(constraints) == 0 {
		return this
	}

	var position any
	if p.matchTexts(map[string]bool{"FIRST": true, "AFTER": true}) {
		pos := p.prev.Text
		position = p.expr(exp.New(exp.ColumnPosition, "this", anyOrNil(p.parseColumn()), "position", pos))
	}

	return p.expr(exp.New(exp.ColumnDef,
		"this", anyOrNil(this), "kind", anyOrNil(kind), "constraints", constraints, "position", position))
}

// _parse_auto_increment
func (p *Parser) parseAutoIncrement() *exp.Expression {
	var start *exp.Expression
	var increment *exp.Expression
	var order any

	if p.matchNA(tokens.L_PAREN) {
		args := p.parseWrappedCSV((*Parser).parseBitwise, tokens.COMMA, false)
		start = seqGet(args, 0)
		increment = seqGet(args, 1)
	} else if p.matchTextSeq("START") {
		start = p.parseBitwise()
		p.matchTextSeq("INCREMENT")
		increment = p.parseBitwise()
		if p.matchTextSeq("ORDER") {
			order = true
		} else if p.matchTextSeq("NOORDER") {
			order = false
		}
	}

	if start != nil && increment != nil {
		return exp.New(exp.GeneratedAsIdentityColumnConstraint,
			"start", start, "increment", increment, "this", false, "order", order)
	}

	return exp.New(exp.AutoIncrementColumnConstraint)
}

// _parse_check_constraint
func (p *Parser) parseCheckConstraintBase() *exp.Expression {
	if !p.matchNA(tokens.L_PAREN) {
		return nil
	}

	return p.expr(exp.New(exp.CheckColumnConstraint,
		"this", anyOrNil(p.parseWrapped((*Parser).parseAssignment, false)),
		"enforced", p.matchTextSeq("ENFORCED"),
	))
}

// _parse_auto_property
func (p *Parser) parseAutoProperty() *exp.Expression {
	if !p.matchTextSeq("REFRESH") {
		p.retreat(p.index - 1)
		return nil
	}
	return p.expr(exp.New(exp.AutoRefreshProperty, "this", anyOrNil(p.parseVar(false, nil, true))))
}

// _parse_compress
func (p *Parser) parseCompress() *exp.Expression {
	if p.matchNA(tokens.L_PAREN) {
		return p.expr(exp.New(exp.CompressColumnConstraint,
			"this", p.parseWrappedCSV((*Parser).parseBitwise, tokens.COMMA, false)))
	}

	return p.expr(exp.New(exp.CompressColumnConstraint, "this", anyOrNil(p.parseBitwise())))
}

// _parse_generated_as_identity
func (p *Parser) parseGeneratedAsIdentityBase() *exp.Expression {
	var this *exp.Expression
	if p.matchTextSeq("BY", "DEFAULT") {
		onNull := p.matchPair(tokens.ON, tokens.NULL)
		this = p.expr(exp.New(exp.GeneratedAsIdentityColumnConstraint, "this", false, "on_null", onNull))
	} else {
		p.matchTextSeq("ALWAYS")
		this = p.expr(exp.New(exp.GeneratedAsIdentityColumnConstraint, "this", true))
	}

	p.match(tokens.ALIAS)

	if p.matchTextSeq("ROW") {
		start := p.matchTextSeq("START")
		if !start {
			p.match(tokens.END)
		}
		hidden := p.matchTextSeq("HIDDEN")
		return p.expr(exp.New(exp.GeneratedAsRowColumnConstraint, "start", start, "hidden", hidden))
	}

	identity := p.matchTextSeq("IDENTITY")

	if p.match(tokens.L_PAREN) {
		if p.match(tokens.START_WITH) {
			this.Set("start", p.parseBitwise())
		}
		if p.matchTextSeq("INCREMENT", "BY") {
			this.Set("increment", p.parseBitwise())
		}
		if p.matchTextSeq("MINVALUE") {
			this.Set("minvalue", p.parseBitwise())
		}
		if p.matchTextSeq("MAXVALUE") {
			this.Set("maxvalue", p.parseBitwise())
		}

		if p.matchTextSeq("CYCLE") {
			this.Set("cycle", true)
		} else if p.matchTextSeq("NO", "CYCLE") {
			this.Set("cycle", false)
		}

		if !identity {
			this.Set("expression", p.parseRange(nil))
		} else if !truthy(this.Get("start")) && p.matchNA(tokens.NUMBER) {
			args := p.parseCSV((*Parser).parseBitwise)
			this.Set("start", seqGet(args, 0))
			this.Set("increment", seqGet(args, 1))
		}

		p.matchRParen()
	}

	return this
}

// _parse_inline
func (p *Parser) parseInline() *exp.Expression {
	p.matchTextSeq("LENGTH")
	return p.expr(exp.New(exp.InlineLengthColumnConstraint, "this", anyOrNil(p.parseBitwise())))
}

// _parse_not_constraint
func (p *Parser) parseNotConstraint() *exp.Expression {
	if p.matchTextSeq("NULL") {
		return p.expr(exp.New(exp.NotNullColumnConstraint))
	}
	if p.matchTextSeq("CASESPECIFIC") {
		return p.expr(exp.New(exp.CaseSpecificColumnConstraint, "not_", true))
	}
	if p.matchTextSeq("FOR", "REPLICATION") {
		return p.expr(exp.New(exp.NotForReplicationColumnConstraint))
	}

	// Unconsume the `NOT` token
	p.retreat(p.index - 1)
	return nil
}

// _parse_column_constraint
func (p *Parser) parseColumnConstraint() *exp.Expression {
	var this *exp.Expression
	if p.match(tokens.CONSTRAINT) {
		this = p.parseIdVar(true, nil)
	}

	_, nextIsProcedureOption := p.settings.ProcedureOptions[strings.ToUpper(p.next.Text)]
	procedureOptionFollows := p.matchNA(tokens.WITH) &&
		p.next.Valid() &&
		nextIsProcedureOption

	if !procedureOptionFollows && p.matchTexts(p.settings.ConstraintParsersKeys) {
		constraint := p.constraintParser(strings.ToUpper(p.prev.Text))
		if constraint == nil {
			p.retreat(p.index - 1)
			return nil
		}

		return p.expr(exp.New(exp.ColumnConstraint, "this", anyOrNil(this), "kind", constraint))
	}

	return this
}

// constraintParser dispatches CONSTRAINT_PARSERS after the key was matched.
func (p *Parser) constraintParser(key string) *exp.Expression {
	if p.over != nil && p.over.ConstraintParsers != nil {
		if f, ok := p.over.ConstraintParsers[key]; ok {
			return f(p)
		}
	}

	switch key {
	case "AUTOINCREMENT", "AUTO_INCREMENT":
		return p.parseAutoIncrement()
	case "CASESPECIFIC":
		return p.expr(exp.New(exp.CaseSpecificColumnConstraint, "not_", false))
	case "CHARACTER SET":
		return p.expr(exp.New(exp.CharacterSetColumnConstraint, "this", anyOrNil(p.parseVarOrString(false))))
	case "CHECK":
		return p.parseCheckConstraint()
	case "COLLATE":
		this := p.parseIdentifier()
		if this == nil {
			this = p.parseColumn()
		}
		return p.expr(exp.New(exp.CollateColumnConstraint, "this", anyOrNil(this)))
	case "COMMENT":
		return p.expr(exp.New(exp.CommentColumnConstraint, "this", anyOrNil(p.parseString())))
	case "COMPRESS":
		return p.parseCompress()
	case "CLUSTERED":
		return p.expr(exp.New(exp.ClusteredColumnConstraint,
			"this", p.parseWrappedCSV(func(pp *Parser) *exp.Expression {
				return pp.parseOrdered(nil)
			}, tokens.COMMA, false)))
	case "NONCLUSTERED":
		return p.expr(exp.New(exp.NonClusteredColumnConstraint,
			"this", p.parseWrappedCSV(func(pp *Parser) *exp.Expression {
				return pp.parseOrdered(nil)
			}, tokens.COMMA, false)))
	case "DEFAULT":
		return p.expr(exp.New(exp.DefaultColumnConstraint, "this", anyOrNil(p.parseBitwise())))
	case "ENCODE":
		return p.expr(exp.New(exp.EncodeColumnConstraint, "this", anyOrNil(p.parseVar(false, nil, false))))
	case "EPHEMERAL":
		return p.expr(exp.New(exp.EphemeralColumnConstraint, "this", anyOrNil(p.parseBitwise())))
	case "EXCLUDE":
		return p.expr(exp.New(exp.ExcludeColumnConstraint, "this", p.parseIndexParams()))
	case "FOREIGN KEY":
		return p.parseForeignKey()
	case "FORMAT":
		return p.expr(exp.New(exp.DateFormatColumnConstraint, "this", anyOrNil(p.parseVarOrString(false))))
	case "GENERATED":
		return p.parseGeneratedAsIdentity()
	case "IDENTITY":
		return p.parseAutoIncrement()
	case "INLINE":
		return p.parseInline()
	case "LIKE":
		return p.parseCreateLike()
	case "NOT":
		return p.parseNotConstraint()
	case "NULL":
		return p.expr(exp.New(exp.NotNullColumnConstraint, "allow_null", true))
	case "ON":
		if p.match(tokens.UPDATE) {
			return p.expr(exp.New(exp.OnUpdateColumnConstraint, "this", anyOrNil(p.parseFunction(false, true, false))))
		}
		return p.expr(exp.New(exp.OnProperty, "this", anyOrNil(p.parseIdVar(true, nil))))
	case "PATH":
		return p.expr(exp.New(exp.PathColumnConstraint, "this", anyOrNil(p.parseString())))
	case "PERIOD":
		return p.parsePeriodForSystemTime()
	case "PRIMARY KEY":
		return p.parsePrimaryKey(false, false, false)
	case "REFERENCES":
		return p.parseReferences(false)
	case "TITLE":
		return p.expr(exp.New(exp.TitleColumnConstraint, "this", anyOrNil(p.parseVarOrString(false))))
	case "TTL":
		return p.expr(exp.New(exp.MergeTreeTTL, "expressions", exp.NewList(p.parseBitwise())))
	case "UNIQUE":
		return p.parseUnique()
	case "UPPERCASE":
		return p.expr(exp.New(exp.UppercaseColumnConstraint))
	case "WITH":
		return p.expr(exp.New(exp.Properties, "expressions", p.parseWrappedProperties()))
	case "BUCKET", "TRUNCATE":
		return p.parsePartitionedByBucketOrTruncate()
	}
	return notPorted("CONSTRAINT_PARSERS[" + key + "]")
}

// _parse_constraint
func (p *Parser) parseConstraintBase() *exp.Expression {
	if !p.match(tokens.CONSTRAINT) {
		return p.parseUnnamedConstraint(p.settings.SchemaUnnamedConstraints)
	}

	return p.expr(exp.New(exp.Constraint,
		"this", anyOrNil(p.parseIdVar(true, nil)), "expressions", p.parseUnnamedConstraints()))
}

// _parse_unnamed_constraints
func (p *Parser) parseUnnamedConstraints() []*exp.Expression {
	var constraints []*exp.Expression
	for {
		constraint := p.parseUnnamedConstraint(nil)
		if constraint == nil {
			constraint = p.parseFunction(false, true, false)
		}
		if constraint == nil {
			break
		}
		constraints = append(constraints, constraint)
	}

	return constraints
}

// _parse_unnamed_constraint
func (p *Parser) parseUnnamedConstraint(constraints map[string]bool) *exp.Expression {
	index := p.index

	if constraints == nil {
		constraints = p.settings.ConstraintParsersKeys
	}
	if p.matchNA(tokens.IDENTIFIER) || !p.matchTexts(constraints) {
		return nil
	}

	constraintKey := strings.ToUpper(p.prev.Text)
	if !p.settings.ConstraintParsersKeys[constraintKey] {
		p.raiseError("No parser found for schema constraint "+constraintKey+".", nil)
	}

	result := p.constraintParser(constraintKey)
	if result == nil {
		p.retreat(index)
	}

	return result
}

// _parse_unique_key
func (p *Parser) parseUniqueKeyBase() *exp.Expression {
	if p.curr.Valid() &&
		p.curr.Type != tokens.IDENTIFIER &&
		p.settings.ConstraintParsersKeys[strings.ToUpper(p.curr.Text)] {
		return nil
	}
	return p.parseIdVar(false, nil)
}

// _parse_unique
func (p *Parser) parseUniqueBase() *exp.Expression {
	p.matchTexts(map[string]bool{"KEY": true, "INDEX": true})
	nulls := p.matchTextSeq("NULLS", "NOT", "DISTINCT")
	this := p.parseSchema(p.parseUniqueKey())
	var indexType any = false
	if p.match(tokens.USING) {
		if p.advanceAny(false).Valid() {
			indexType = p.prev.Text
		} else {
			indexType = nil
		}
	}
	return p.expr(exp.New(exp.UniqueColumnConstraint,
		"nulls", nulls,
		"this", anyOrNil(this),
		"index_type", indexType,
		"on_conflict", anyOrNil(p.parseOnConflict()),
		"options", p.parseKeyConstraintOptions(),
	))
}

// _parse_key_constraint_options
func (p *Parser) parseKeyConstraintOptions() []any {
	options := []any{}
	for {
		if !p.curr.Valid() {
			break
		}

		if p.match(tokens.ON) {
			action := ""
			on := "None" // mirrors Python f"{None}" when advance_any fails
			if p.advanceAny(false).Valid() {
				on = p.prev.Text
			}

			if p.matchTextSeq("NO", "ACTION") {
				action = "NO ACTION"
			} else if p.matchTextSeq("CASCADE") {
				action = "CASCADE"
			} else if p.matchTextSeq("RESTRICT") {
				action = "RESTRICT"
			} else if p.matchPair(tokens.SET, tokens.NULL) {
				action = "SET NULL"
			} else if p.matchPair(tokens.SET, tokens.DEFAULT) {
				action = "SET DEFAULT"
			} else {
				p.raiseError("Invalid key constraint", nil)
			}

			options = append(options, "ON "+on+" "+action)
		} else {
			varOpt := p.parseVarFromOptions(p.settings.KeyConstraintOptions, false)
			if varOpt == nil {
				break
			}
			options = append(options, varOpt.Name())
		}
	}

	return options
}

// _parse_references
func (p *Parser) parseReferences(match bool) *exp.Expression {
	if match && !p.match(tokens.REFERENCES) {
		return nil
	}

	var expressions any
	this := p.parseTable(true, false, nil, false, false, false, false)
	options := p.parseKeyConstraintOptions()
	return p.expr(exp.New(exp.Reference, "this", anyOrNil(this), "expressions", expressions, "options", options))
}

// _parse_foreign_key
func (p *Parser) parseForeignKeyBase() *exp.Expression {
	var expressions any
	if !p.matchNA(tokens.REFERENCES) {
		expressions = exp.ToList(p.parseWrappedIdVars(false))
	}
	reference := p.parseReferences(true)

	// on_options mirrors a Python dict: insertion-ordered keys, last value wins.
	var onOptionKeys []string
	onOptionVals := map[string]string{}

	for p.match(tokens.ON) {
		if !p.matchSet(map[tokens.TokenType]bool{tokens.DELETE: true, tokens.UPDATE: true}) {
			p.raiseError("Expected DELETE or UPDATE", nil)
		}

		kind := strings.ToLower(p.prev.Text)

		var action string
		if p.matchTextSeq("NO", "ACTION") {
			action = "NO ACTION"
		} else if p.match(tokens.SET) {
			p.matchSet(map[tokens.TokenType]bool{tokens.NULL: true, tokens.DEFAULT: true})
			action = "SET " + strings.ToUpper(p.prev.Text)
		} else {
			p.advance(1)
			action = strings.ToUpper(p.prev.Text)
		}

		if _, seen := onOptionVals[kind]; !seen {
			onOptionKeys = append(onOptionKeys, kind)
		}
		onOptionVals[kind] = action
	}

	pairs := []any{
		"expressions", expressions,
		"reference", anyOrNil(reference),
		"options", p.parseKeyConstraintOptions(),
	}
	for _, k := range onOptionKeys {
		pairs = append(pairs, k, onOptionVals[k])
	}

	return p.expr(exp.New(exp.ForeignKey, pairs...))
}

// _parse_primary_key_part
func (p *Parser) parsePrimaryKeyPartBase() *exp.Expression {
	return p.parseField(false, nil, false)
}

// _parse_period_for_system_time
func (p *Parser) parsePeriodForSystemTime() *exp.Expression {
	if !p.match(tokens.TIMESTAMP_SNAPSHOT) {
		p.retreat(p.index - 1)
		return nil
	}

	idVars := p.parseWrappedIdVars(false)
	return p.expr(exp.New(exp.PeriodForSystemTimeConstraint,
		"this", anyOrNil(seqGet(idVars, 0)), "expression", anyOrNil(seqGet(idVars, 1))))
}

// _parse_primary_key
func (p *Parser) parsePrimaryKeyBase(wrappedOptional, inProps, namedPrimaryKey bool) *exp.Expression {
	var desc any
	if p.matchSet(map[tokens.TokenType]bool{tokens.ASC: true, tokens.DESC: true}) {
		desc = p.prev.Type == tokens.DESC
	}

	var this *exp.Expression
	if namedPrimaryKey &&
		!p.settings.ConstraintParsersKeys[strings.ToUpper(p.curr.Text)] &&
		p.next.Valid() &&
		p.next.Type == tokens.L_PAREN {
		this = p.parseIdVar(true, nil)
	}

	if !inProps && !p.matchNA(tokens.L_PAREN) {
		return p.expr(exp.New(exp.PrimaryKeyColumnConstraint,
			"desc", desc, "options", p.parseKeyConstraintOptions()))
	}

	expressions := p.parseWrappedCSV((*Parser).parsePrimaryKeyPart, tokens.COMMA, wrappedOptional)

	return p.expr(exp.New(exp.PrimaryKey,
		"this", anyOrNil(this),
		"expressions", expressions,
		"include", p.parseIndexParams(),
		"options", p.parseKeyConstraintOptions(),
	))
}

// _parse_column_def_with_exists
func (p *Parser) parseColumnDefWithExists() *exp.Expression {
	start := p.index
	p.match(tokens.COLUMN)

	existsColumn := p.parseExists(true)
	expression := p.parseFieldDef()

	if !expression.Is(exp.ColumnDef) {
		p.retreat(start)
		return nil
	}

	expression.Set("exists", existsColumn)

	return expression
}

// _parse_add_column
func (p *Parser) parseAddColumn() *exp.Expression {
	if strings.ToUpper(p.prev.Text) != "ADD" {
		return nil
	}

	return p.parseColumnDefWithExists()
}

// _parse_drop_column
func (p *Parser) parseDropColumnBase() *exp.Expression {
	var drop *exp.Expression
	if p.match(tokens.DROP) {
		drop = p.parseDrop(false)
	}
	if drop != nil && !drop.Is(exp.Command) {
		kind := drop.Get("kind")
		if kind == nil {
			kind = "COLUMN"
		}
		drop.Set("kind", kind)
	}
	return drop
}

// _parse_alter_drop_action
func (p *Parser) parseAlterDropActionBase() *exp.Expression {
	return p.parseDropColumn()
}

// _parse_drop_partition
// https://docs.aws.amazon.com/athena/latest/ug/alter-table-drop-partition.html
func (p *Parser) parseDropPartition(exists any) *exp.Expression {
	return p.expr(exp.New(exp.DropPartition,
		"expressions", p.parseCSV((*Parser).parsePartition), "exists", exists))
}

// _parse_alter_table_add
func (p *Parser) parseAlterTableAdd() []*exp.Expression {
	parseAddAlteration := func(pp *Parser) *exp.Expression {
		pp.matchTextSeq("ADD")
		if pp.matchSetNA(pp.settings.AddConstraintTokens) {
			return pp.expr(exp.New(exp.AddConstraint,
				"expressions", pp.parseCSV((*Parser).parseConstraint)))
		}

		columnDef := pp.parseAddColumn()
		if columnDef.Is(exp.ColumnDef) {
			return columnDef
		}

		exists := pp.parseExists(true)
		if pp.matchPairNA(tokens.PARTITION, tokens.L_PAREN) {
			this := pp.parseField(true, nil, false)
			var location any = false
			if pp.matchTextSeqNA("LOCATION") {
				location = anyOrNil(pp.parseProperty())
			}
			return pp.expr(exp.New(exp.AddPartition,
				"exists", exists,
				"this", anyOrNil(this),
				"location", location,
			))
		}

		return nil
	}

	if !p.matchSetNA(p.settings.AddConstraintTokens) &&
		(!p.flags.AlterTableAddRequiredForEachColumn || p.matchTextSeq("COLUMNS")) {
		schema := p.parseSchema(nil)

		if schema != nil {
			return []*exp.Expression{schema}
		}
		return p.parseCSV((*Parser).parseColumnDefWithExists)
	}

	return p.parseCSV(parseAddAlteration)
}

// _parse_alter_table_alter
func (p *Parser) parseAlterTableAlterBase() *exp.Expression {
	if p.matchTexts(p.settings.AlterAlterParsersKeys) {
		return p.alterAlterParser(strings.ToUpper(p.prev.Text))
	}

	// Many dialects support the ALTER [COLUMN] syntax, so if there is no
	// keyword after ALTER we default to parsing this statement
	p.match(tokens.COLUMN)
	column := p.parseField(true, nil, false)

	if p.matchPair(tokens.DROP, tokens.DEFAULT) {
		return p.expr(exp.New(exp.AlterColumn, "this", anyOrNil(column), "drop", true))
	}
	if p.matchPair(tokens.SET, tokens.DEFAULT) {
		return p.expr(exp.New(exp.AlterColumn, "this", anyOrNil(column), "default", anyOrNil(p.parseDisjunction())))
	}
	if p.match(tokens.COMMENT) {
		return p.expr(exp.New(exp.AlterColumn, "this", anyOrNil(column), "comment", anyOrNil(p.parseString())))
	}
	if p.matchTextSeq("DROP", "NOT", "NULL") {
		return p.expr(exp.New(exp.AlterColumn, "this", anyOrNil(column), "drop", true, "allow_null", true))
	}
	if p.matchTextSeq("SET", "NOT", "NULL") {
		return p.expr(exp.New(exp.AlterColumn, "this", anyOrNil(column), "allow_null", false))
	}

	if p.matchTextSeq("SET", "VISIBLE") {
		return p.expr(exp.New(exp.AlterColumn, "this", anyOrNil(column), "visible", "VISIBLE"))
	}
	if p.matchTextSeq("SET", "INVISIBLE") {
		return p.expr(exp.New(exp.AlterColumn, "this", anyOrNil(column), "visible", "INVISIBLE"))
	}

	p.matchTextSeq("SET", "DATA")
	p.matchTextSeq("TYPE")
	dtype := p.parseTypes(false, false, true, false)
	var collate any = false
	if p.match(tokens.COLLATE) {
		collate = anyOrNil(p.parseTerm())
	}
	var using any = false
	if p.match(tokens.USING) {
		using = anyOrNil(p.parseDisjunction())
	}
	return p.expr(exp.New(exp.AlterColumn,
		"this", anyOrNil(column),
		"dtype", anyOrNil(dtype),
		"collate", collate,
		"using", using,
	))
}

// alterAlterParser dispatches ALTER_ALTER_PARSERS after the key was matched.
func (p *Parser) alterAlterParser(key string) *exp.Expression {
	if p.over != nil && p.over.AlterAlterParsers != nil {
		if f, ok := p.over.AlterAlterParsers[key]; ok {
			return f(p)
		}
	}

	switch key {
	case "DISTKEY", "DISTSTYLE":
		return p.parseAlterDiststyle()
	case "SORTKEY":
		return p.parseAlterSortkey(nil)
	case "COMPOUND":
		return p.parseAlterSortkey(true)
	}
	return notPorted("ALTER_ALTER_PARSERS[" + key + "]")
}

// _parse_alter_diststyle
func (p *Parser) parseAlterDiststyle() *exp.Expression {
	if p.matchTexts(map[string]bool{"ALL": true, "EVEN": true, "AUTO": true}) {
		return p.expr(exp.New(exp.AlterDistStyle, "this", exp.NewVar(strings.ToUpper(p.prev.Text))))
	}

	p.matchTextSeq("KEY", "DISTKEY")
	return p.expr(exp.New(exp.AlterDistStyle, "this", anyOrNil(p.parseColumn())))
}

// _parse_alter_sortkey
func (p *Parser) parseAlterSortkey(compound any) *exp.Expression {
	if truthy(compound) {
		p.matchTextSeq("SORTKEY")
	}

	if p.matchNA(tokens.L_PAREN) {
		return p.expr(exp.New(exp.AlterSortKey,
			"expressions", p.parseWrappedIdVars(false), "compound", compound))
	}

	p.matchTexts(map[string]bool{"AUTO": true, "NONE": true})
	return p.expr(exp.New(exp.AlterSortKey,
		"this", exp.NewVar(strings.ToUpper(p.prev.Text)), "compound", compound))
}

// _parse_alter_table_drop
func (p *Parser) parseAlterTableDrop() []*exp.Expression {
	index := p.index - 1

	partitionExists := p.parseExists(false)
	if p.matchNA(tokens.PARTITION) {
		return p.parseCSV(func(pp *Parser) *exp.Expression {
			return pp.parseDropPartition(partitionExists)
		})
	}

	p.retreat(index)
	return p.parseCSV((*Parser).parseAlterDropAction)
}

// _parse_alter_table_rename
func (p *Parser) parseAlterTableRenameBase() *exp.Expression {
	if p.match(tokens.COLUMN) ||
		(!p.settings.AlterRenameRequiresColumn && !p.matchTextSeqNA("TO")) {
		exists := p.parseExists(false)
		oldColumn := p.parseColumn()
		to := p.matchTextSeq("TO")
		newColumn := p.parseColumn()

		if oldColumn == nil || !to || newColumn == nil {
			return nil
		}

		return p.expr(exp.New(exp.RenameColumn, "this", oldColumn, "to", newColumn, "exists", exists))
	}

	p.matchTextSeq("TO")
	return p.expr(exp.New(exp.AlterRename, "this", anyOrNil(p.parseTable(true, false, nil, false, false, false, false))))
}

// _parse_alter_table_set
func (p *Parser) parseAlterTableSetBase() *exp.Expression {
	alterSet := p.expr(exp.New(exp.AlterSet))

	if p.matchNA(tokens.L_PAREN) || p.matchTextSeq("TABLE", "PROPERTIES") {
		alterSet.Set("expressions", p.parseWrappedCSV((*Parser).parseAssignment, tokens.COMMA, false))
	} else if p.matchTextSeqNA("FILESTREAM_ON") {
		alterSet.Set("expressions", exp.NewList(p.parseAssignment()))
	} else if p.matchTexts(map[string]bool{"LOGGED": true, "UNLOGGED": true}) {
		alterSet.Set("option", exp.NewVar(strings.ToUpper(p.prev.Text)))
	} else if p.matchTextSeq("WITHOUT") && p.matchTexts(map[string]bool{"CLUSTER": true, "OIDS": true}) {
		alterSet.Set("option", exp.NewVar("WITHOUT "+strings.ToUpper(p.prev.Text)))
	} else if p.matchTextSeq("LOCATION") {
		alterSet.Set("location", p.parseField(false, nil, false))
	} else if p.matchTextSeq("ACCESS", "METHOD") {
		alterSet.Set("access_method", p.parseField(false, nil, false))
	} else if p.matchTextSeq("TABLESPACE") {
		alterSet.Set("tablespace", p.parseField(false, nil, false))
	} else if p.matchTextSeq("FILE", "FORMAT") || p.matchTextSeq("FILEFORMAT") {
		alterSet.Set("file_format", exp.NewList(p.parseField(false, nil, false)))
	} else if p.matchTextSeq("STAGE_FILE_FORMAT") {
		alterSet.Set("file_format", p.parseWrappedOptions())
	} else if p.matchTextSeq("STAGE_COPY_OPTIONS") {
		alterSet.Set("copy_options", p.parseWrappedOptions())
	} else if p.matchTextSeq("TAG") || p.matchTextSeq("TAGS") {
		alterSet.Set("tag", p.parseCSV((*Parser).parseAssignment))
	} else {
		if p.matchTextSeq("SERDE") {
			alterSet.Set("serde", p.parseField(false, nil, false))
		}

		properties := p.parseWrapped(func(pp *Parser) *exp.Expression {
			return pp.parseProperties(nil)
		}, true)
		alterSet.Set("expressions", exp.NewList(properties))
	}

	return alterSet
}

// _parse_alter
func (p *Parser) parseAlter() *exp.Expression {
	start := p.prev

	iceberg := p.matchTextSeq("ICEBERG")

	alterToken := tokens.Sentinel
	if p.matchSet(p.settings.Alterables) {
		alterToken = p.prev
	}
	if !alterToken.Valid() {
		return p.parseAsCommand(start)
	}
	if iceberg && alterToken.Type != tokens.TABLE {
		return p.parseAsCommand(start)
	}

	exists := p.parseExists(false)
	only := p.matchTextSeq("ONLY")

	var this *exp.Expression
	var check any
	var cluster any
	if alterToken.Type == tokens.SESSION {
		this = nil
		check = nil
		cluster = nil
	} else {
		this = p.parseTable(true, false, nil, false, false, p.settings.AlterTablePartitions, false)
		check = p.matchTextSeq("WITH", "CHECK")
		if p.match(tokens.ON) {
			cluster = anyOrNil(p.parseOnProperty())
		} else {
			cluster = nil
		}

		if p.next.Valid() {
			p.advance(1)
		}
	}

	if p.prev.Valid() {
		key := strings.ToUpper(p.prev.Text)
		if p.settings.AlterParsersKeys[key] {
			actions := ensureList(p.alterParser(key))
			notValid := p.matchTextSeq("NOT", "VALID")
			options := p.parseCSVAny((*Parser).parsePropertyAny)
			cascade := p.flags.AlterTableSupportsCascade && p.matchTextSeq("CASCADE")

			if !p.curr.Valid() && len(actions) > 0 {
				return p.expr(exp.New(exp.Alter,
					"this", anyOrNil(this),
					"kind", strings.ToUpper(alterToken.Text),
					"exists", exists,
					"actions", actions,
					"only", only,
					"options", options,
					"cluster", cluster,
					"not_valid", notValid,
					"check", check,
					"cascade", cascade,
					"iceberg", iceberg,
				))
			}
		}
	}

	return p.parseAsCommand(start)
}

// alterParser dispatches ALTER_PARSERS after the key was looked up.
func (p *Parser) alterParser(key string) any {
	if p.over != nil && p.over.AlterParsers != nil {
		if f, ok := p.over.AlterParsers[key]; ok {
			return f(p)
		}
	}

	switch key {
	case "ADD":
		return p.parseAlterTableAdd()
	case "AS":
		return anyOrNil(p.parseSelect(false, false, true, true))
	case "ALTER":
		return anyOrNil(p.parseAlterTableAlter())
	case "CLUSTER BY":
		return anyOrNil(p.parseClusterProperty())
	case "DELETE":
		return anyOrNil(p.expr(exp.New(exp.Delete, "where", anyOrNil(p.parseWhere(false)))))
	case "DROP":
		return p.parseAlterTableDrop()
	case "RENAME":
		return anyOrNil(p.parseAlterTableRename())
	case "SET":
		return anyOrNil(p.parseAlterTableSet())
	case "SWAP":
		var this any = false
		if p.match(tokens.WITH) {
			this = anyOrNil(p.parseTable(true, false, nil, false, false, false, false))
		}
		return anyOrNil(p.expr(exp.New(exp.SwapTable, "this", this)))
	}
	return anyOrNil(notPorted("ALTER_PARSERS[" + key + "]"))
}

// _parse_dict_property
func (p *Parser) parseDictProperty(this string) *exp.Expression {
	settings := []any{}

	p.matchLParen()
	kind := p.parseIdVar(true, nil)

	if p.match(tokens.L_PAREN) {
		for {
			key := p.parseIdVar(true, nil)
			value := p.parseFunction(false, true, false)
			if value == nil {
				value = p.parsePrimaryOrVar()
			}
			if key == nil && value == nil {
				break
			}
			settings = append(settings, p.expr(exp.New(exp.DictSubProperty, "this", anyOrNil(key), "value", anyOrNil(value))))
		}
		p.match(tokens.R_PAREN)
	}

	p.matchRParen()

	var kindVal any
	if kind != nil {
		kindVal = kind.ThisValue()
	}
	return p.expr(exp.New(exp.DictProperty, "this", this, "kind", kindVal, "settings", settings))
}

// _parse_dict_range
func (p *Parser) parseDictRange(this string) *exp.Expression {
	p.matchLParen()
	hasMin := p.matchTextSeq("MIN")
	var minVal *exp.Expression
	var maxVal *exp.Expression
	if hasMin {
		minVal = p.parseVar(false, nil, false)
		if minVal == nil {
			minVal = p.parsePrimary()
		}
		p.matchTextSeq("MAX")
		maxVal = p.parseVar(false, nil, false)
		if maxVal == nil {
			maxVal = p.parsePrimary()
		}
	} else {
		maxVal = p.parseVar(false, nil, false)
		if maxVal == nil {
			maxVal = p.parsePrimary()
		}
		minVal = literalNumber("0")
	}
	p.matchRParen()
	return p.expr(exp.New(exp.DictRange, "this", this, "min", anyOrNil(minVal), "max", anyOrNil(maxVal)))
}

// _parse_with_operator
func (p *Parser) parseWithOperator() *exp.Expression {
	this := p.parseOrdered(p.parseOpclass)

	if !p.match(tokens.WITH) {
		return this
	}

	op := p.parseVar(true, p.settings.ReservedTokens, false)

	return p.expr(exp.New(exp.WithOperator, "this", anyOrNil(this), "op", anyOrNil(op)))
}

// _parse_function_properties — CREATE FUNCTION/PROCEDURE property loop
// (parser.py 7063); only called by _parse_create, so it lives here.
func (p *Parser) parseFunctionPropertiesBase() *exp.Expression {
	// Skip the generic `key = value` fallback in _parse_property since this
	// runs post-AS where a function body like `name = expr` can be misread
	// as a property.
	var properties []any
	for {
		var prop any
		if p.matchTexts(p.settings.PropertyParsersKeys) {
			prop, _ = p.propertyParser(strings.ToUpper(p.prev.Text), nil)
		} else if p.match(tokens.DEFAULT) && p.matchTexts(p.settings.PropertyParsersKeys) {
			var ok bool
			prop, ok = p.propertyParser(strings.ToUpper(p.prev.Text), []any{"default", true})
			if !ok {
				// Python raises an uncaught TypeError here.
				p.raiseError("Cannot parse property '"+p.prev.Text+"'", nil)
			}
		} else {
			break
		}
		properties = append(properties, ensureList(prop)...)
	}

	if len(properties) > 0 {
		return p.expr(exp.New(exp.Properties, "expressions", properties))
	}
	return nil
}

// _parse_user_defined_function_expression
func (p *Parser) parseUserDefinedFunctionExpressionBase() *exp.Expression {
	return p.parseStatement()
}

// _parse_macro_overloads
func (p *Parser) parseMacroOverloads(this, firstBody *exp.Expression, firstIsTable bool) *exp.Expression {
	var thisExpressions any
	if exprs := this.GetList("expressions"); len(exprs) > 0 {
		thisExpressions = exprs
	}
	overloads := []any{p.expr(exp.New(exp.MacroOverload,
		"this", anyOrNil(firstBody),
		"expressions", thisExpressions,
		"is_table", firstIsTable,
	))}
	this.Set("expressions", nil)
	this.Set("wrapped", false)

	for p.match(tokens.COMMA) {
		if !p.match(tokens.L_PAREN) {
			break
		}

		params := p.parseCSV((*Parser).parseFunctionParameter)
		p.matchRParen()

		if !p.match(tokens.ALIAS) {
			break
		}

		isTable := p.match(tokens.TABLE)
		body := p.parseExpression()
		macro := exp.New(exp.MacroOverload,
			"this", anyOrNil(body), "expressions", params, "is_table", isTable)
		overloads = append(overloads, p.expr(macro))
	}

	return p.expr(exp.New(exp.MacroOverloads, "expressions", overloads))
}

// ---- Cross-family methods needed by the DDL family that have no frozen
// stub in stubs.go and no implementation yet. These placeholders mirror the
// Python signatures; the owning families should replace them.

// _parse_heredoc
func (p *Parser) parseHeredoc() *exp.Expression {
	if p.match(tokens.HEREDOC_STRING) {
		return p.expr(exp.New(exp.Heredoc, "this", p.prev.Text))
	}

	if !p.matchTextSeq("$") {
		return nil
	}

	tags := []string{"$"}
	var tagText any

	if p.isConnected() {
		p.advance(1)
		tags = append(tags, strings.ToUpper(p.prev.Text))
	} else {
		p.raiseError("No closing $ found", nil)
	}

	if tags[len(tags)-1] != "$" {
		if p.isConnected() && p.matchTextSeq("$") {
			tagText = tags[len(tags)-1]
			tags = append(tags, "$")
		} else {
			p.raiseError("No closing $ found", nil)
		}
	}

	heredocStart := p.curr

	for p.curr.Valid() {
		if p.matchTextSeqNA(tags...) {
			this := p.findSQL(heredocStart, p.prev)
			p.advance(len(tags))
			return p.expr(exp.New(exp.Heredoc, "this", this, "tag", tagText))
		}
		p.advance(1)
	}

	p.raiseError("No closing "+strings.Join(tags, "")+" found", nil)
	return nil
}
