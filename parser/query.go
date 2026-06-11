package parser

// This file ports the "queries" family of parser.py: SELECT core, CTEs,
// tables, joins, query modifiers, set operations and pipe syntax
// (parser.py ~3746-5760 and ~9790-10107).

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/jonathanfulton/sqlglot-go/exp"
	"github.com/jonathanfulton/sqlglot-go/tokens"
)

// _parse_partition
func (p *Parser) parsePartition() *exp.Expression {
	if !p.matchTexts(p.settings.PartitionKeywords) {
		return nil
	}

	return p.expr(exp.New(exp.Partition,
		"subpartition", strings.ToUpper(p.prev.Text) == "SUBPARTITION",
		"expressions", p.parseWrappedCSV((*Parser).parseDisjunction, tokens.COMMA, false),
	))
}

// _parse_value
func (p *Parser) parseValue(values bool) *exp.Expression {
	parseValueExpression := func(pp *Parser) *exp.Expression {
		if pp.flags.SupportsValuesDefault && pp.match(tokens.DEFAULT) {
			return exp.NewVar(strings.ToUpper(pp.prev.Text))
		}
		return pp.parseExpression()
	}

	if p.match(tokens.L_PAREN) {
		expressions := p.parseCSV(parseValueExpression)
		p.matchRParen()
		return p.expr(exp.New(exp.Tuple, "expressions", expressions))
	}

	// In some dialects we can have VALUES 1, 2 which results in 1 column & 2 rows.
	expression := p.parseExpression()
	if expression != nil {
		return p.expr(exp.New(exp.Tuple, "expressions", exp.NewList(expression)))
	}
	return nil
}

// _parse_projections
func (p *Parser) parseProjections() ([]*exp.Expression, []*exp.Expression) {
	// _parse_expressions
	return p.parseCSV((*Parser).parseExpression), nil
}

// _parse_wrapped_select
func (p *Parser) parseWrappedSelect(table bool) *exp.Expression {
	var this *exp.Expression
	if p.matchSet(map[tokens.TokenType]bool{tokens.PIVOT: true, tokens.UNPIVOT: true}) {
		this = p.parseSimplifiedPivot(p.prev.Type == tokens.UNPIVOT)
	} else if p.match(tokens.FROM) {
		from := p.parseFrom(true, true, true)
		// Support parentheses for duckdb FROM-first syntax
		sel := p.parseSelectFull(false, false, true, true, true, from)
		if sel != nil {
			if !truthy(sel.Get("from_")) {
				sel.Set("from_", from)
			}
			this = sel
		} else {
			this = p.fromInto(p.expSelectStar(), from)
			this = p.parseQueryModifiers(p.parseSetOperations(this))
		}
	} else {
		if table {
			this = p.parseTable(false, false, nil, false, false, false, true)
		} else {
			this = p.parseSelectFull(true, false, true, false, true, nil)
		}

		// Transform exp.Values into a exp.Table to pass through parse_query_modifiers
		// in case a modifier (e.g. join) is following
		if table && this.Is(exp.Values) && this.Alias() != "" {
			alias := this.GetExpr("alias").Pop()
			this = exp.New(exp.Table, "this", this, "alias", alias)
		}

		this = p.parseQueryModifiers(p.parseSetOperations(this))
	}

	return this
}

// _parse_select (frozen wrapper with consume_pipe=True, from_=None)
func (p *Parser) parseSelect(nested, table, parseSubqueryAlias, parseSetOperation bool) *exp.Expression {
	return p.parseSelectFull(nested, table, parseSubqueryAlias, parseSetOperation, true, nil)
}

// _parse_select
func (p *Parser) parseSelectFull(nested, table, parseSubqueryAlias, parseSetOperation, consumePipe bool, from *exp.Expression) *exp.Expression {
	query := p.parseSelectQuery(nested, table, parseSubqueryAlias, parseSetOperation)

	if consumePipe && p.matchNA(tokens.PIPE_GT) {
		if query == nil && from != nil {
			query = p.fromInto(p.expSelectStar(), from)
		}
		if query.Is(exp.Query) {
			query = p.parsePipeSyntaxQuery(query)
			if query != nil && table {
				query = exp.New(exp.Subquery, "this", query, "alias", nil)
			}
		}
	}

	return query
}

// _parse_select_query
func (p *Parser) parseSelectQuery(nested, table, parseSubqueryAlias, parseSetOperation bool) *exp.Expression {
	cte := p.parseWith(false)

	if cte != nil {
		this := p.parseStatement()

		if this == nil {
			p.raiseError("Failed to parse any statement following CTE", nil)
			return cte
		}

		for this.Is(exp.Subquery) && isWrapper(this) {
			this = this.This()
		}

		if kindHasArg(this.Kind(), "with_") {
			if innerCte := this.GetExpr("with_"); innerCte != nil {
				cte.Set("expressions", append(append([]any{}, cte.GetList("expressions")...), innerCte.GetList("expressions")...))
				if truthy(innerCte.Get("recursive")) {
					cte.Set("recursive", true)
				}
			}
			this.Set("with_", cte)
		} else {
			p.raiseError(this.Kind().Key()+" does not support CTE", nil)
			this = cte
		}

		return this
	}

	// duckdb supports leading with FROM x
	var from *exp.Expression
	if p.matchNA(tokens.FROM) {
		from = p.parseFrom(true, false, true)
	}

	var this *exp.Expression
	if p.match(tokens.SELECT) {
		comments := p.prevComments

		hint := p.parseHint()

		var all any
		matchedDistinct := false
		if p.next.Valid() && p.next.Type != tokens.DOT {
			all = p.match(tokens.ALL)
			matchedDistinct = p.matchSet(p.settings.DistinctTokens)
		}

		var kind any
		if p.match(tokens.ALIAS) && p.matchTexts(map[string]bool{"STRUCT": true, "VALUE": true}) {
			kind = strings.ToUpper(p.prev.Text)
		}

		var distinct *exp.Expression
		if matchedDistinct {
			var on any
			if p.match(tokens.ON) {
				on = anyOrNil(p.parseValue(false))
			}
			distinct = p.expr(exp.New(exp.Distinct, "on", on))
		}

		var operationModifiers []*exp.Expression
		for p.curr.Valid() && p.matchTexts(p.settings.OperationModifiers) {
			operationModifiers = append(operationModifiers, exp.NewVar(strings.ToUpper(p.prev.Text)))
		}

		limit := p.parseLimit(nil, true, false)

		// Some dialects (e.g. Redshift, T-SQL) allow SELECT TOP N DISTINCT ...
		if limit != nil && !matchedDistinct && !truthy(all) {
			matchedDistinct = p.matchSet(p.settings.DistinctTokens)
			if matchedDistinct {
				var on any
				if p.match(tokens.ON) {
					on = anyOrNil(p.parseValue(false))
				}
				distinct = p.expr(exp.New(exp.Distinct, "on", on))
			} else {
				all = p.match(tokens.ALL)
			}
		}

		if truthy(all) && distinct != nil {
			p.raiseError("Cannot specify both ALL and DISTINCT after SELECT", nil)
		}

		projections, exclude := p.parseProjections()

		this = p.expr(exp.New(exp.Select,
			"kind", kind,
			"hint", anyOrNil(hint),
			"distinct", anyOrNil(distinct),
			"expressions", projections,
			"limit", anyOrNil(limit),
			"exclude", listOrNil(exclude),
			"operation_modifiers", listOrNil(operationModifiers),
		))
		this.SetComments(comments)

		into := p.parseInto()
		if into != nil {
			this.Set("into", into)
		}

		if from == nil {
			from = p.parseFrom(false, false, false)
		}

		if from != nil {
			this.Set("from_", from)
		}

		this = p.parseQueryModifiers(this)
	} else if (table || nested) && p.match(tokens.L_PAREN) {
		comments := p.prevComments
		this = p.parseWrappedSelect(table)

		if this != nil {
			this.AddComments(comments, true)
		}

		// We return early here so that the UNION isn't attached to the subquery by the
		// following call to _parse_set_operations, but instead becomes the parent node
		p.matchRParen()
		return p.parseSubquery(this, parseSubqueryAlias)
	} else if p.matchNA(tokens.VALUES) {
		this = p.parseDerivedTableValues()
	} else if from != nil {
		this = p.fromInto(p.expSelectStar(), from.This())
		this = p.parseQueryModifiers(this)
	} else if p.match(tokens.SUMMARIZE) {
		tableArg := p.match(tokens.TABLE)
		this = p.parseSelect(false, false, true, true)
		if this == nil {
			this = p.parseString()
		}
		if this == nil {
			this = p.parseTable(false, false, nil, false, false, false, false)
		}
		return p.expr(exp.New(exp.Summarize, "this", anyOrNil(this), "table", tableArg))
	} else if p.match(tokens.DESCRIBE) {
		this = p.parseDescribe()
	} else {
		this = nil
	}

	if parseSetOperation {
		return p.parseSetOperations(this)
	}
	return this
}

// _parse_recursive_with_search
func (p *Parser) parseRecursiveWithSearch() *exp.Expression {
	p.matchTextSeq("SEARCH")

	var kind string
	if p.matchTexts(p.settings.RecursiveCteSearchKind) {
		kind = strings.ToUpper(p.prev.Text)
	}

	if kind == "" {
		return nil
	}

	p.matchTextSeq("FIRST", "BY")

	return p.expr(exp.New(exp.RecursiveWithSearch,
		"kind", kind,
		"this", anyOrNil(p.parseIdVar(true, nil)),
		"expression", matchAnd(p.matchTextSeq("SET"), func() *exp.Expression { return p.parseIdVar(true, nil) }),
		"using", matchAnd(p.matchTextSeq("USING"), func() *exp.Expression { return p.parseIdVar(true, nil) }),
	))
}

// _parse_with
func (p *Parser) parseWith(skipWithToken bool) *exp.Expression {
	if !skipWithToken && !p.match(tokens.WITH) {
		return nil
	}

	comments := p.prevComments
	recursive := p.match(tokens.RECURSIVE)

	var lastComments []string
	var expressions []*exp.Expression
	for {
		cte := p.parseCTE()
		if cte.Is(exp.CTE) {
			expressions = append(expressions, cte)
			if len(lastComments) > 0 {
				cte.AddComments(lastComments, false)
			}
		}

		if !p.match(tokens.COMMA) && !p.match(tokens.WITH) {
			break
		}
		p.match(tokens.WITH)

		lastComments = p.prevComments
	}

	var recursiveArg any
	if recursive {
		recursiveArg = true
	}
	return p.expression(exp.New(exp.With,
		"expressions", expressions,
		"recursive", recursiveArg,
		"search", anyOrNil(p.parseRecursiveWithSearch()),
	), nil, comments)
}

// _parse_cte
func (p *Parser) parseCTE() *exp.Expression {
	index := p.index

	alias := p.parseTableAlias(p.settings.IdVarTokens)
	if alias == nil || alias.This() == nil {
		p.raiseError("Expected CTE to have alias", nil)
	}

	var keyExpressions any
	if p.matchTextSeq("USING", "KEY") {
		keyExpressions = exp.ToList(p.parseWrappedIdVars(false))
	}

	if !p.match(tokens.ALIAS) && !p.settings.OptionalAliasTokenCte {
		p.retreat(index)
		return nil
	}

	comments := p.prevComments

	var materialized any
	if p.matchTextSeq("NOT", "MATERIALIZED") {
		materialized = false
	} else if p.matchTextSeq("MATERIALIZED") {
		materialized = true
	}

	cte := p.expression(exp.New(exp.CTE,
		"this", anyOrNil(p.parseWrapped((*Parser).parseStatement, false)),
		"alias", anyOrNil(alias),
		"materialized", materialized,
		"key_expressions", keyExpressions,
	), nil, comments)

	values := cte.This()
	if values.Is(exp.Values) {
		if values.Alias() != "" {
			cte.Set("this", p.fromInto(p.expSelectStar(), values))
		} else {
			// exp.alias_(values, "_values", table=True)
			values.Set("alias", exp.New(exp.TableAlias, "this", exp.ToIdentifier("_values", nil)))
			cte.Set("this", p.fromInto(p.expSelectStar(), values))
		}
	}

	return cte
}

// _parse_table_alias
func (p *Parser) parseTableAlias(aliasTokens map[tokens.TokenType]bool) *exp.Expression {
	// In some dialects, LIMIT and OFFSET can act as both identifiers and keywords (clauses)
	// so this section tries to parse the clause version and if it fails, it treats the token
	// as an identifier (alias)
	if p.canParseLimitOrOffset() {
		return nil
	}

	anyToken := p.match(tokens.ALIAS)
	at := aliasTokens
	if at == nil {
		at = p.settings.TableAliasTokens
	}
	alias := p.parseIdVar(anyToken, at)
	if alias == nil {
		alias = p.parseStringAsIdentifier()
	}

	index := p.index
	var columns any
	if p.match(tokens.L_PAREN) {
		// _parse_function_parameter lives in the functions family (no frozen stub yet).
		cols := p.parseCSV(func(pp *Parser) *exp.Expression { return notPorted("parseFunctionParameter") })
		if len(cols) > 0 {
			p.matchRParen()
		} else {
			p.retreat(index)
		}
		columns = exp.ToList(cols)
	}

	if alias == nil && !truthy(columns) {
		return nil
	}

	tableAlias := p.expr(exp.New(exp.TableAlias, "this", anyOrNil(alias), "columns", columns))

	// We bubble up comments from the Identifier to the TableAlias
	if alias.Is(exp.Identifier) {
		tableAlias.AddComments(alias.PopComments(), false)
	}

	return tableAlias
}

// _parse_subquery
func (p *Parser) parseSubquery(this *exp.Expression, parseAlias bool) *exp.Expression {
	if this == nil {
		return nil
	}

	pivots := listOrNil(p.parsePivots())
	var alias any
	if parseAlias {
		alias = anyOrNil(p.parseTableAlias(nil))
	}
	return p.expr(exp.New(exp.Subquery,
		"this", this,
		"pivots", pivots,
		"alias", alias,
		"sample", anyOrNil(p.parseTableSample(false)),
	))
}

// _implicit_unnests_to_explicit
func (p *Parser) implicitUnnestsToExplicit(this *exp.Expression) *exp.Expression {
	refs := map[string]bool{}
	refs[p.normalizeIdentifiersLocal(this.GetExpr("from_").This().Copy()).AliasOrName()] = true

	for _, join := range exp.ExprList(this.GetList("joins")) {
		table := join.This()
		normalizedTable := table.Copy()
		normalizedTable.Meta()["maybe_column"] = true
		normalizedTable = p.normalizeIdentifiersLocal(normalizedTable)

		if table.Is(exp.Table) && !truthy(join.Get("on")) {
			parts := tableParts(normalizedTable)
			if len(parts) > 1 && refs[parts[0].Name()] {
				tableAsColumn := tableToColumn(table, true)
				unnest := exp.New(exp.Unnest, "expressions", exp.NewList(tableAsColumn))

				// Table.to_column creates a parent Alias node that we want to convert to
				// a TableAlias and attach to the Unnest, so it matches the parser's output
				if a := table.GetExpr("alias"); a.Is(exp.TableAlias) {
					tableAsColumn.Replace(tableAsColumn.This())
					// exp.alias_(unnest, None, table=[table.args["alias"].this], copy=False)
					tableAliasNode := exp.New(exp.TableAlias, "this", nil)
					tableAliasNode.Append("columns", exp.ToIdentifierExpr(a.This(), nil, true))
					unnest.Set("alias", tableAliasNode)
				}

				table.Replace(unnest)
			}
		}

		refs[normalizedTable.AliasOrName()] = true
	}

	return this
}

// _parse_query_modifiers
func (p *Parser) parseQueryModifiers(this *exp.Expression) *exp.Expression {
	if this.Is(p.settings.Modifiables...) {
		for _, join := range p.parseJoins(nil) {
			this.Append("joins", join)
		}
		for {
			lateral := p.parseLateral()
			if lateral == nil {
				break
			}
			this.Append("laterals", lateral)
		}

		for {
			if p.matchSetNA(p.settings.QueryModifierParsersKeys) {
				modifierToken := p.curr
				key, expression := p.queryModifierParser(modifierToken.Type)

				if truthy(expression) {
					if truthy(this.Get(key)) {
						p.raiseError(
							fmt.Sprintf("Found multiple '%s' clauses", strings.ToUpper(modifierToken.Text)),
							&modifierToken,
						)
					}

					this.Set(key, expression)
					if key == "limit" {
						limitExpr := expression.(*exp.Expression)
						offset := limitExpr.GetExpr("offset")
						limitExpr.Set("offset", nil)

						if offset != nil {
							offset = exp.New(exp.Offset, "expression", offset)
							this.Set("offset", offset)

							limitByExpressions := limitExpr.GetList("expressions")
							if limitByExpressions == nil {
								limitByExpressions = []any{}
							}
							limitExpr.Set("expressions", nil)
							offset.Set("expressions", limitByExpressions)
						}
					}
					continue
				}
			}
			break
		}
	}

	if p.settings.SupportsImplicitUnnest && this != nil && truthy(this.Get("from_")) {
		this = p.implicitUnnestsToExplicit(this)
	}

	return this
}

// QUERY_MODIFIER_PARSERS dispatch
func (p *Parser) queryModifierParser(tt tokens.TokenType) (string, any) {
	switch tt {
	case tokens.MATCH_RECOGNIZE:
		return "match", anyOrNil(p.parseMatchRecognize())
	case tokens.PREWHERE:
		return "prewhere", anyOrNil(p.parsePrewhere(false))
	case tokens.WHERE:
		return "where", anyOrNil(p.parseWhere(false))
	case tokens.GROUP_BY:
		return "group", anyOrNil(p.parseGroup(false))
	case tokens.HAVING:
		return "having", anyOrNil(p.parseHaving(false))
	case tokens.QUALIFY:
		return "qualify", anyOrNil(p.parseQualify())
	case tokens.WINDOW:
		return "windows", exp.ToList(p.parseWindowClause())
	case tokens.ORDER_BY:
		return "order", anyOrNil(p.parseOrder(nil, false))
	case tokens.LIMIT, tokens.FETCH:
		return "limit", anyOrNil(p.parseLimit(nil, false, false))
	case tokens.OFFSET:
		return "offset", anyOrNil(p.parseOffset(nil))
	case tokens.FOR, tokens.LOCK:
		return "locks", exp.ToList(p.parseLocks())
	case tokens.TABLE_SAMPLE, tokens.USING:
		return "sample", anyOrNil(p.parseTableSample(true))
	case tokens.CLUSTER_BY:
		// _parse_cluster lives in the DDL family (no frozen stub yet).
		return "cluster", anyOrNil(notPorted("parseCluster"))
	case tokens.DISTRIBUTE_BY:
		return "distribute", anyOrNil(p.parseSort(exp.Distribute, tokens.DISTRIBUTE_BY))
	case tokens.SORT_BY:
		return "sort", anyOrNil(p.parseSort(exp.Sort, tokens.SORT_BY))
	case tokens.CONNECT_BY:
		return "connect", anyOrNil(p.parseConnect(true))
	case tokens.START_WITH:
		return "connect", anyOrNil(p.parseConnect(false))
	}
	return "", nil
}

// _parse_hint_fallback_to_string
func (p *Parser) parseHintFallbackToString() *exp.Expression {
	start := p.curr
	for p.curr.Valid() {
		p.advance(1)
	}

	end := p.tokens[p.index-1]
	return exp.New(exp.Hint, "expressions", exp.NewList(p.findSQL(start, end)))
}

// _parse_hint_function_call
func (p *Parser) parseHintFunctionCall() *exp.Expression {
	// _parse_function_call lives in the functions family (no frozen stub yet).
	return notPorted("parseFunctionCall")
}

// _parse_hint_body
func (p *Parser) parseHintBody() *exp.Expression {
	startIndex := p.index
	shouldFallbackToString := false

	var hints []*exp.Expression
	func() {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(*ParseError); !ok {
					panic(r)
				}
				shouldFallbackToString = true
			}
		}()
		for {
			hint := p.parseCSV(func(pp *Parser) *exp.Expression {
				if call := pp.parseHintFunctionCall(); call != nil {
					return call
				}
				return pp.parseVar(false, nil, true)
			})
			if len(hint) == 0 {
				break
			}
			hints = append(hints, hint...)
		}
	}()

	if shouldFallbackToString || p.curr.Valid() {
		p.retreat(startIndex)
		return p.parseHintFallbackToString()
	}

	return p.expr(exp.New(exp.Hint, "expressions", hints))
}

// _parse_hint
func (p *Parser) parseHint() *exp.Expression {
	if p.match(tokens.HINT) && len(p.prevComments) > 0 {
		return p.maybeParseInto(p.prevComments[0], (*Parser).parseHintBody)
	}

	return nil
}

// _parse_into
func (p *Parser) parseInto() *exp.Expression {
	if !p.match(tokens.INTO) {
		return nil
	}

	temp := p.match(tokens.TEMPORARY)
	unlogged := p.matchTextSeq("UNLOGGED")
	p.match(tokens.TABLE)

	return p.expr(exp.New(exp.Into,
		"this", anyOrNil(p.parseTable(true, false, nil, false, false, false, false)),
		"temporary", temp,
		"unlogged", unlogged,
	))
}

// _parse_from
func (p *Parser) parseFrom(joins, skipFromToken, consumePipe bool) *exp.Expression {
	if !skipFromToken && !p.match(tokens.FROM) {
		return nil
	}

	comments := p.prevComments
	return p.expression(exp.New(exp.From,
		"this", anyOrNil(p.parseTable(false, joins, nil, false, false, false, consumePipe)),
	), nil, comments)
}

// _parse_match_recognize_measure
func (p *Parser) parseMatchRecognizeMeasure() *exp.Expression {
	return p.expr(exp.New(exp.MatchRecognizeMeasure,
		"window_frame", matchAndText(p.matchTexts(map[string]bool{"FINAL": true, "RUNNING": true}), func() string { return strings.ToUpper(p.prev.Text) }),
		"this", anyOrNil(p.parseExpression()),
	))
}

// _parse_match_recognize
func (p *Parser) parseMatchRecognize() *exp.Expression {
	if !p.match(tokens.MATCH_RECOGNIZE) {
		return nil
	}

	p.matchLParen()

	// _parse_partition_by lives in the DDL family (no frozen stub yet).
	notPorted("parsePartitionBy")
	var partition []*exp.Expression

	order := p.parseOrder(nil, false)

	var measures any
	if p.matchTextSeq("MEASURES") {
		measures = exp.ToList(p.parseCSV((*Parser).parseMatchRecognizeMeasure))
	}

	var rows *exp.Expression
	if p.matchTextSeq("ONE", "ROW", "PER", "MATCH") {
		rows = exp.NewVar("ONE ROW PER MATCH")
	} else if p.matchTextSeq("ALL", "ROWS", "PER", "MATCH") {
		text := "ALL ROWS PER MATCH"
		if p.matchTextSeq("SHOW", "EMPTY", "MATCHES") {
			text += " SHOW EMPTY MATCHES"
		} else if p.matchTextSeq("OMIT", "EMPTY", "MATCHES") {
			text += " OMIT EMPTY MATCHES"
		} else if p.matchTextSeq("WITH", "UNMATCHED", "ROWS") {
			text += " WITH UNMATCHED ROWS"
		}
		rows = exp.NewVar(text)
	}

	var after *exp.Expression
	if p.matchTextSeq("AFTER", "MATCH", "SKIP") {
		text := "AFTER MATCH SKIP"
		if p.matchTextSeq("PAST", "LAST", "ROW") {
			text += " PAST LAST ROW"
		} else if p.matchTextSeq("TO", "NEXT", "ROW") {
			text += " TO NEXT ROW"
		} else if p.matchTextSeq("TO", "FIRST") {
			text += " TO FIRST " + p.advanceAny(false).Text
		} else if p.matchTextSeq("TO", "LAST") {
			text += " TO LAST " + p.advanceAny(false).Text
		}
		after = exp.NewVar(text)
	}

	var pattern *exp.Expression
	if p.matchTextSeq("PATTERN") {
		p.matchLParen()

		if !p.curr.Valid() {
			p.raiseError("Expecting )", &p.curr)
		}

		paren := 1
		start := p.curr
		end := tokens.Sentinel

		for p.curr.Valid() && paren > 0 {
			if p.curr.Type == tokens.L_PAREN {
				paren++
			}
			if p.curr.Type == tokens.R_PAREN {
				paren--
			}

			end = p.prev
			p.advance(1)
		}

		if paren > 0 {
			p.raiseError("Expecting )", &p.curr)
		}

		pattern = exp.NewVar(p.findSQL(start, end))
	}

	var define any
	if p.matchTextSeq("DEFINE") {
		define = exp.ToList(p.parseCSV((*Parser).parseNameAsExpression))
	}

	p.matchRParen()

	return p.expr(exp.New(exp.MatchRecognize,
		"partition_by", listOrNil(partition),
		"order", anyOrNil(order),
		"measures", measures,
		"rows", anyOrNil(rows),
		"after", anyOrNil(after),
		"pattern", anyOrNil(pattern),
		"define", define,
		"alias", anyOrNil(p.parseTableAlias(nil)),
	))
}

// _parse_lateral
func (p *Parser) parseLateral() *exp.Expression {
	var crossApply any
	if p.matchPair(tokens.CROSS, tokens.APPLY) {
		crossApply = true
	} else if p.matchPair(tokens.OUTER, tokens.APPLY) {
		crossApply = false
	}

	var this *exp.Expression
	var view, outer any
	if crossApply != nil {
		this = p.parseSelectFull(false, true, true, true, true, nil)
		view = nil
		outer = nil
	} else if p.match(tokens.LATERAL) {
		this = p.parseSelectFull(false, true, true, true, true, nil)
		view = p.match(tokens.VIEW)
		outer = p.match(tokens.OUTER)
	} else {
		return nil
	}

	if this == nil {
		this = p.parseUnnest(true)
		if this == nil {
			this = p.parseFunction(false, true, false)
		}
		if this == nil {
			this = p.parseIdVar(false, nil)
		}

		for p.match(tokens.DOT) {
			e := p.parseFunction(false, true, false)
			if e == nil {
				e = p.parseIdVar(false, nil)
			}
			this = exp.New(exp.Dot, "this", anyOrNil(this), "expression", anyOrNil(e))
		}
	}

	var ordinality any

	var tableAlias *exp.Expression
	if truthy(view) {
		tableVar := p.parseIdVar(false, nil)
		var columns []*exp.Expression
		if p.match(tokens.ALIAS) {
			columns = p.parseCSV(func(pp *Parser) *exp.Expression { return pp.parseIdVar(true, nil) })
		}
		tableAlias = p.expr(exp.New(exp.TableAlias, "this", anyOrNil(tableVar), "columns", exp.ToList(columns)))
	} else if (this.Is(exp.Subquery) || this.Is(exp.Unnest)) && this.Alias() != "" {
		// We move the alias from the lateral's child node to the lateral itself
		tableAlias = this.GetExpr("alias").Pop()
	} else {
		ordinality = p.matchPair(tokens.WITH, tokens.ORDINALITY)
		tableAlias = p.parseTableAlias(nil)
	}

	return p.expr(exp.New(exp.Lateral,
		"this", anyOrNil(this),
		"view", view,
		"outer", outer,
		"alias", anyOrNil(tableAlias),
		"cross_apply", crossApply,
		"ordinality", ordinality,
	))
}

// _parse_stream
func (p *Parser) parseStream() *exp.Expression {
	index := p.index
	if p.match(tokens.STREAM) {
		this := p.tryParse(func() *exp.Expression {
			return p.parseTable(false, false, nil, false, false, false, false)
		}, false)
		if this != nil {
			return p.expr(exp.New(exp.Stream, "this", this))
		}
		p.retreat(index)
	}
	return nil
}

// _parse_join_parts
func (p *Parser) parseJoinParts() (tokens.Token, tokens.Token, tokens.Token) {
	method := tokens.Sentinel
	side := tokens.Sentinel
	kind := tokens.Sentinel
	if p.matchSet(p.settings.JoinMethods) {
		method = p.prev
	}
	if p.matchSet(p.settings.JoinSides) {
		side = p.prev
	}
	if p.matchSet(p.settings.JoinKinds) {
		kind = p.prev
	}
	return method, side, kind
}

// _parse_using_identifiers
func (p *Parser) parseUsingIdentifiers() []*exp.Expression {
	parseColumnAsIdentifier := func(pp *Parser) *exp.Expression {
		this := pp.parseColumn()
		if this.Is(exp.Column) {
			return this.This()
		}
		return this
	}

	return p.parseWrappedCSV(parseColumnAsIdentifier, tokens.COMMA, true)
}

// _parse_join
func (p *Parser) parseJoin(skipJoinToken, parseBracket bool, aliasTokens map[tokens.TokenType]bool) *exp.Expression {
	if p.match(tokens.COMMA) {
		table := p.tryParse(func() *exp.Expression {
			return p.parseTable(false, false, aliasTokens, false, false, false, false)
		}, false)
		var crossJoin *exp.Expression
		if table != nil {
			crossJoin = p.expr(exp.New(exp.Join, "this", table))
		}

		if crossJoin != nil && p.settings.JoinsHaveEqualPrecedence {
			crossJoin.Set("kind", "CROSS")
		}

		return crossJoin
	}

	index := p.index
	method, side, kind := p.parseJoinParts()
	directed := p.matchTextSeq("DIRECTED")
	var hint string
	if p.matchTexts(p.settings.JoinHints) {
		hint = p.prev.Text
	}
	join := p.match(tokens.JOIN) || (kind.Valid() && kind.Type == tokens.STRAIGHT_JOIN)
	joinComments := p.prevComments

	if !skipJoinToken && !join {
		p.retreat(index)
		kind = tokens.Sentinel
		method = tokens.Sentinel
		side = tokens.Sentinel
	}

	outerApply := p.matchPairNA(tokens.OUTER, tokens.APPLY)
	crossApply := p.matchPairNA(tokens.CROSS, tokens.APPLY)

	if !skipJoinToken && !join && !outerApply && !crossApply {
		return nil
	}

	kw := newKwargs()
	thisTable := p.parseTable(false, false, aliasTokens, parseBracket, false, false, false)
	kw.set("this", anyOrNil(thisTable))

	if kind.Valid() && kind.Type == tokens.ARRAY && p.match(tokens.COMMA) {
		kw.set("expressions", exp.ToList(p.parseCSV(func(pp *Parser) *exp.Expression {
			return pp.parseTable(false, false, aliasTokens, parseBracket, false, false, false)
		})))
	}

	if method.Valid() {
		kw.set("method", strings.ToUpper(method.Text))
	}
	if side.Valid() {
		kw.set("side", strings.ToUpper(side.Text))
	}
	if kind.Valid() {
		kw.set("kind", strings.ToUpper(kind.Text))
	}
	if hint != "" {
		kw.set("hint", hint)
	}

	if p.match(tokens.MATCH_CONDITION) {
		kw.set("match_condition", anyOrNil(p.parseWrapped((*Parser).parseComparison, false)))
	}

	if p.match(tokens.ON) {
		kw.set("on", anyOrNil(p.parseDisjunction()))
	} else if p.match(tokens.USING) {
		kw.set("using", exp.ToList(p.parseUsingIdentifiers()))
	} else if !method.Valid() &&
		!(outerApply || crossApply) &&
		!thisTable.Is(exp.Unnest) &&
		!(kind.Valid() && (kind.Type == tokens.CROSS || kind.Type == tokens.ARRAY)) {
		joinsIndex := p.index
		joins := p.parseJoins(aliasTokens)

		if len(joins) > 0 && p.match(tokens.ON) {
			kw.set("on", anyOrNil(p.parseDisjunction()))
		} else if len(joins) > 0 && p.match(tokens.USING) {
			kw.set("using", exp.ToList(p.parseUsingIdentifiers()))
		} else {
			joins = nil
			p.retreat(joinsIndex)
		}

		if len(joins) > 0 {
			thisTable.Set("joins", exp.ToList(joins))
		} else {
			thisTable.Set("joins", nil)
		}
	}

	kw.set("pivots", listOrNil(p.parsePivots()))

	var comments []string
	comments = append(comments, joinComments...)
	for _, token := range []tokens.Token{method, side, kind} {
		if token.Valid() {
			comments = append(comments, token.Comments...)
		}
	}

	if p.settings.AddJoinOnTrue &&
		!truthy(kw.get("on")) &&
		!truthy(kw.get("using")) &&
		!truthy(kw.get("method")) &&
		(kw.get("kind") == nil || kw.get("kind") == "INNER" || kw.get("kind") == "OUTER") {
		kw.set("on", exp.NewTrue())
	}

	if directed {
		kw.set("directed", directed)
	}

	return p.expression(exp.New(exp.Join, kw.pairs()...), nil, comments)
}

// _parse_opclass
func (p *Parser) parseOpclass() *exp.Expression {
	this := p.parseDisjunction()

	if p.matchTextsNA(p.settings.OpclassFollowKeywords) {
		return this
	}

	if !p.matchSetNA(p.settings.OptypeFollowTokens) {
		return p.expr(exp.New(exp.Opclass, "this", anyOrNil(this), "expression", anyOrNil(p.parseTableParts(false, false, false, false))))
	}

	return this
}

// _parse_table_hints
func (p *Parser) parseTableHints() []*exp.Expression {
	var hints []*exp.Expression
	if p.matchPair(tokens.WITH, tokens.L_PAREN) {
		// https://learn.microsoft.com/en-us/sql/t-sql/queries/hints-transact-sql-table?view=sql-server-ver16
		hints = append(hints, p.expr(exp.New(exp.WithTableHint,
			"expressions", p.parseCSV(func(pp *Parser) *exp.Expression {
				if f := pp.parseFunction(false, true, false); f != nil {
					return f
				}
				return pp.parseVar(true, nil, false)
			}),
		)))
		p.matchRParen()
	} else {
		// https://dev.mysql.com/doc/refman/8.0/en/index-hints.html
		for p.matchSet(p.settings.TableIndexHintTokens) {
			hint := exp.New(exp.IndexTableHint, "this", strings.ToUpper(p.prev.Text))

			p.matchSet(map[tokens.TokenType]bool{tokens.INDEX: true, tokens.KEY: true})
			if p.match(tokens.FOR) {
				if tok := p.advanceAny(false); tok.Valid() {
					hint.Set("target", strings.ToUpper(p.prev.Text))
				}
			}

			hint.Set("expressions", exp.ToList(p.parseWrappedIdVars(false)))
			hints = append(hints, hint)
		}
	}

	return hints
}

// _parse_table_part
func (p *Parser) parseTablePart(schema bool) *exp.Expression {
	if !schema {
		if f := p.parseFunction(false, false, false); f != nil {
			return f
		}
	}
	if v := p.parseIdVar(false, nil); v != nil {
		return v
	}
	if v := p.parseStringAsIdentifier(); v != nil {
		return v
	}
	return p.parsePlaceholder()
}

// _parse_table_parts_fast
func (p *Parser) parseTablePartsFast() *exp.Expression {
	index := p.index
	var parts []*exp.Expression
	var allComments []string

	for p.matchSet(p.settings.IdentifierTokens) {
		token := p.prev
		comments := p.prevComments

		hasDot := p.match(tokens.DOT)
		currTT := p.curr.Type

		if !hasDot {
			if p.settings.TablePostfixTokens[currTT] {
				p.retreat(index)
				return nil
			}
		} else if !p.settings.IdentifierTokens[currTT] {
			p.retreat(index)
			return nil
		}

		if parts == nil {
			parts = []*exp.Expression{}
		}

		if len(comments) > 0 {
			allComments = append(allComments, comments...)
			p.prevComments = nil
		}

		parts = append(parts, p.expression(
			exp.New(exp.Identifier, "this", token.Text, "quoted", token.Type == tokens.IDENTIFIER),
			&token, nil,
		))

		if !hasDot {
			break
		}
	}

	if parts == nil {
		return nil
	}

	n := len(parts)

	var table *exp.Expression
	if n == 1 {
		table = exp.New(exp.Table, "this", parts[0])
	} else if n == 2 {
		table = exp.New(exp.Table, "this", parts[1], "db", parts[0])
	} else if n >= 3 {
		this := parts[2]
		for i := 3; i < n; i++ {
			this = exp.New(exp.Dot, "this", this, "expression", parts[i])
		}

		table = exp.New(exp.Table, "this", this, "db", parts[1], "catalog", parts[0])
	}

	if table == nil {
		p.retreat(index)
	} else if len(allComments) > 0 {
		table.AddComments(allComments, false)
	}
	return table
}

// _parse_table_parts
func (p *Parser) parseTableParts(schema, isDBReference, wildcard, fast bool) *exp.Expression {
	if fast {
		return p.parseTablePartsFast()
	}

	var catalog, db, table any
	table = anyOrNil(p.parseTablePart(schema))

	for p.match(tokens.DOT) {
		if truthy(catalog) {
			// This allows nesting the table in arbitrarily many dot expressions if needed
			table = p.expr(exp.New(exp.Dot, "this", table, "expression", anyOrNil(p.parseTablePart(schema))))
		} else {
			catalog = db
			db = table
			// "" used for tsql FROM a..b case
			if part := p.parseTablePart(schema); part != nil {
				table = part
			} else {
				table = ""
			}
		}
	}

	if tableNode, _ := table.(*exp.Expression); wildcard &&
		p.isConnected() &&
		(tableNode.Is(exp.Identifier) || !truthy(table)) &&
		p.match(tokens.STAR) {
		if tableNode.Is(exp.Identifier) {
			tableNode.Set("this", tableNode.GetString("this")+"*")
		} else {
			table = exp.New(exp.Identifier, "this", "*")
		}
	}

	if isDBReference {
		catalog = db
		db = table
		table = nil
	}

	if !truthy(table) && !isDBReference {
		p.raiseError("Expected table name but got "+tokenRepr(p.curr), nil)
	}
	if !truthy(db) && isDBReference {
		p.raiseError("Expected database name but got "+tokenRepr(p.curr), nil)
	}

	tableExpr := p.expr(exp.New(exp.Table, "this", table, "db", db, "catalog", catalog))

	// Bubble up comments from identifier parts to the Table
	var comments []string
	for _, part := range tableParts(tableExpr) {
		if partComments := part.PopComments(); len(partComments) > 0 {
			comments = append(comments, partComments...)
		}
	}
	if len(comments) > 0 {
		tableExpr.AddComments(comments, false)
	}

	changes := p.parseChanges()
	if changes != nil {
		tableExpr.Set("changes", changes)
	}

	atBefore := p.parseHistoricalData()
	if atBefore != nil {
		tableExpr.Set("when", atBefore)
	}

	pivots := p.parsePivots()
	if pivots != nil {
		tableExpr.Set("pivots", exp.ToList(pivots))
	}

	return tableExpr
}

// _parse_table
func (p *Parser) parseTable(schema, joins bool, aliasTokens map[tokens.TokenType]bool, parseBracket, isDBReference, parsePartition, consumePipe bool) *exp.Expression {
	if !schema && !isDBReference && !consumePipe && !joins {
		index := p.index
		table := p.parseTableParts(false, false, false, true)

		if table != nil {
			currTT := p.curr.Type
			nextTT := p.next.Type

			fastTerminators := p.settings.TableTerminators

			// only return the table if we're sure there are no other operators
			// MATCH_CONDITION is a special case because it accepts any alias before it like LIMIT
			if fastTerminators[currTT] && nextTT != tokens.MATCH_CONDITION {
				return table
			}

			postfixTokens := p.settings.TablePostfixTokens

			if !postfixTokens[currTT] && !postfixTokens[nextTT] {
				at := aliasTokens
				if at == nil {
					at = p.settings.TableAliasTokens
				}
				if alias := p.parseTableAlias(at); alias != nil {
					table.Set("alias", alias)
				}

				if fastTerminators[p.curr.Type] {
					return table
				}
			}

			p.retreat(index)
		}
	}

	if stream := p.parseStream(); stream != nil {
		return stream
	}

	if lateral := p.parseLateral(); lateral != nil {
		return lateral
	}

	if unnest := p.parseUnnest(true); unnest != nil {
		return unnest
	}

	if values := p.parseDerivedTableValues(); values != nil {
		return values
	}

	if subquery := p.parseSelectFull(false, true, true, true, consumePipe, nil); subquery != nil {
		if !truthy(subquery.Get("pivots")) {
			subquery.Set("pivots", listOrNil(p.parsePivots()))
		}
		if joins {
			for _, join := range p.parseJoins(nil) {
				subquery.Append("joins", join)
			}
		}
		return subquery
	}

	var bracket *exp.Expression
	if parseBracket {
		bracket = p.parseBracket(nil)
	}
	if bracket != nil {
		bracket = p.expr(exp.New(exp.Table, "this", bracket))
	}

	var rowsFromTables []*exp.Expression
	if p.matchTextSeq("ROWS", "FROM") {
		rowsFromTables = p.parseWrappedCSV(func(pp *Parser) *exp.Expression {
			return pp.parseTable(false, false, nil, false, false, false, false)
		}, tokens.COMMA, false)
	}
	var rowsFrom *exp.Expression
	if len(rowsFromTables) > 0 {
		rowsFrom = p.expr(exp.New(exp.Table, "rows_from", rowsFromTables))
	}

	only := p.match(tokens.ONLY)

	this := bracket
	if this == nil {
		this = rowsFrom
	}
	if this == nil {
		this = p.parseBracket(p.parseTableParts(schema, isDBReference, false, false))
	}

	if only {
		this.Set("only", only)
	}

	// Postgres supports a wildcard (table) suffix operator, which is a no-op in this context
	p.match(tokens.STAR)

	parsePartition = parsePartition || p.settings.SupportsPartitionSelection
	if parsePartition && p.matchNA(tokens.PARTITION) {
		this.Set("partition", p.parsePartition())
	}

	if schema {
		return p.parseSchema(this)
	}

	if p.flags.AliasPostVersion {
		this.Set("version", p.parseVersion())
	}

	if p.flags.AliasPostTablesample {
		this.Set("sample", p.parseTableSample(false))
	}

	at := aliasTokens
	if at == nil {
		at = p.settings.TableAliasTokens
	}
	alias := p.parseTableAlias(at)
	if alias != nil {
		this.Set("alias", alias)
	}

	if p.match(tokens.INDEXED_BY) {
		this.Set("indexed", p.parseTableParts(false, false, false, false))
	} else if p.matchTextSeq("NOT", "INDEXED") {
		this.Set("indexed", false)
	}

	if this.Is(exp.Table) && p.matchTextSeq("AT") {
		return p.expr(exp.New(exp.AtIndex,
			"this", tableToColumn(this, false),
			"expression", anyOrNil(p.parseIdVar(true, nil)),
		))
	}

	this.Set("hints", listOrNil(p.parseTableHints()))

	if !truthy(this.Get("pivots")) {
		this.Set("pivots", listOrNil(p.parsePivots()))
	}

	if !p.flags.AliasPostTablesample {
		this.Set("sample", p.parseTableSample(false))
	}

	if !p.flags.AliasPostVersion {
		this.Set("version", p.parseVersion())
	}

	if joins {
		for _, join := range p.parseJoins(aliasTokens) {
			this.Append("joins", join)
		}
	}

	if p.matchPair(tokens.WITH, tokens.ORDINALITY) {
		this.Set("ordinality", true)
		this.Set("alias", p.parseTableAlias(nil))
	}

	return this
}

// _parse_version
func (p *Parser) parseVersion() *exp.Expression {
	var this string
	if p.match(tokens.TIMESTAMP_SNAPSHOT) {
		this = "TIMESTAMP"
	} else if p.match(tokens.VERSION_SNAPSHOT) {
		this = "VERSION"
	} else {
		return nil
	}

	var kind string
	var expression *exp.Expression
	if p.matchSet(map[tokens.TokenType]bool{tokens.FROM: true, tokens.BETWEEN: true}) {
		kind = strings.ToUpper(p.prev.Text)
		start := p.parseBitwise()
		p.matchTexts(map[string]bool{"TO": true, "AND": true})
		end := p.parseBitwise()
		expression = p.expr(exp.New(exp.Tuple, "expressions", exp.NewList(start, end)))
	} else if p.matchTextSeq("CONTAINED", "IN") {
		kind = "CONTAINED IN"
		expression = p.expr(exp.New(exp.Tuple,
			"expressions", p.parseWrappedCSV((*Parser).parseBitwise, tokens.COMMA, false),
		))
	} else if p.match(tokens.ALL) {
		kind = "ALL"
		expression = nil
	} else {
		p.matchTextSeq("AS", "OF")
		kind = "AS OF"
		expression = p.parseType(true, false)
	}

	return p.expr(exp.New(exp.Version, "this", this, "expression", anyOrNil(expression), "kind", kind))
}

// _parse_historical_data
func (p *Parser) parseHistoricalData() *exp.Expression {
	// https://docs.snowflake.com/en/sql-reference/constructs/at-before
	index := p.index
	var historicalData *exp.Expression
	if p.matchTexts(p.settings.HistoricalDataPrefix) {
		this := strings.ToUpper(p.prev.Text)
		var kind any = false
		if p.match(tokens.L_PAREN) && p.matchTexts(p.settings.HistoricalDataKind) {
			kind = strings.ToUpper(p.prev.Text)
		}
		var expression *exp.Expression
		if p.match(tokens.FARROW) {
			expression = p.parseBitwise()
		}

		if expression != nil {
			p.matchRParen()
			historicalData = p.expr(exp.New(exp.HistoricalData,
				"this", this, "kind", kind, "expression", expression,
			))
		} else {
			p.retreat(index)
		}
	}

	return historicalData
}

// _parse_changes
func (p *Parser) parseChanges() *exp.Expression {
	if !p.matchTextSeq("CHANGES", "(", "INFORMATION", "=>") {
		return nil
	}

	information := p.parseVar(true, nil, false)
	p.matchRParen()

	return p.expr(exp.New(exp.Changes,
		"information", anyOrNil(information),
		"at_before", anyOrNil(p.parseHistoricalData()),
		"end", anyOrNil(p.parseHistoricalData()),
	))
}

// _parse_unnest
func (p *Parser) parseUnnest(withAlias bool) *exp.Expression {
	if !p.matchPairNA(tokens.UNNEST, tokens.L_PAREN) {
		return nil
	}

	p.advance(1)

	expressions := p.parseWrappedCSV((*Parser).parseEquality, tokens.COMMA, false)
	var offset any = p.matchPair(tokens.WITH, tokens.ORDINALITY)

	var alias *exp.Expression
	if withAlias {
		alias = p.parseTableAlias(nil)
	}

	if alias != nil {
		if p.flags.UnnestColumnOnly {
			if truthy(alias.Get("columns")) {
				p.raiseError("Unexpected extra column alias in unnest.", nil)
			}

			alias.Set("columns", exp.NewList(alias.This()))
			alias.Set("this", nil)
		}

		columns := alias.GetList("columns")
		if truthy(offset) && len(expressions) < len(columns) {
			offset = columns[len(columns)-1]
			alias.Set("columns", append([]any{}, columns[:len(columns)-1]...))
		}
	}

	if !truthy(offset) && p.matchPair(tokens.WITH, tokens.OFFSET) {
		p.match(tokens.ALIAS)
		o := p.parseIdVar(false, p.settings.UnnestOffsetAliasTokens)
		if o == nil {
			o = exp.ToIdentifier("offset", nil)
		}
		offset = o
	}

	return p.expr(exp.New(exp.Unnest, "expressions", expressions, "alias", anyOrNil(alias), "offset", offset))
}

// _parse_derived_table_values
func (p *Parser) parseDerivedTableValues() *exp.Expression {
	isDerived := p.matchPair(tokens.L_PAREN, tokens.VALUES)
	if !isDerived && !(
	// ClickHouse's `FORMAT Values` is equivalent to `VALUES`
	p.matchTextSeq("VALUES") || p.matchTextSeq("FORMAT", "VALUES")) {
		return nil
	}

	expressions := p.parseCSV(func(pp *Parser) *exp.Expression { return pp.parseValue(true) })
	alias := p.parseTableAlias(nil)

	if isDerived {
		p.matchRParen()
	}

	if alias == nil {
		alias = p.parseTableAlias(nil)
	}
	return p.expr(exp.New(exp.Values, "expressions", expressions, "alias", anyOrNil(alias)))
}

// _parse_table_sample
func (p *Parser) parseTableSample(asModifier bool) *exp.Expression {
	if !p.match(tokens.TABLE_SAMPLE) && !(asModifier && p.matchTextSeq("USING", "SAMPLE")) {
		return nil
	}

	var bucketNumerator *exp.Expression
	var bucketDenominator *exp.Expression
	var bucketField *exp.Expression
	var percent *exp.Expression
	var size *exp.Expression
	var seed any

	method := p.parseVar(false, map[tokens.TokenType]bool{tokens.ROW: true}, true)
	matchedLParen := p.match(tokens.L_PAREN)

	var num *exp.Expression
	var expressions []*exp.Expression
	if p.settings.TablesampleCsv {
		num = nil
		expressions = p.parseCSV((*Parser).parsePrimary)
	} else {
		expressions = nil
		if p.matchNA(tokens.NUMBER) {
			num = p.parseFactor()
		} else {
			num = p.parsePrimary()
			if num == nil {
				num = p.parsePlaceholder()
			}
		}
	}

	if p.matchTextSeq("BUCKET") {
		bucketNumerator = p.parseNumber()
		p.matchTextSeq("OUT", "OF")
		bucketDenominator = p.parseNumber()
		p.match(tokens.ON)
		bucketField = p.parseField(false, nil, false)
	} else if p.matchSet(map[tokens.TokenType]bool{tokens.PERCENT: true, tokens.MOD: true}) {
		percent = num
	} else if p.match(tokens.ROWS) || !p.flags.TablesampleSizeIsPercent {
		size = num
	} else {
		percent = num
	}

	if matchedLParen {
		p.matchRParen()
	}

	if p.match(tokens.L_PAREN) {
		method = p.parseVar(false, nil, true)
		if p.match(tokens.COMMA) {
			seed = anyOrNil(p.parseNumber())
		} else {
			seed = false
		}
		p.matchRParen()
	} else if p.matchTexts(map[string]bool{"SEED": true, "REPEATABLE": true}) {
		seed = anyOrNil(p.parseWrapped((*Parser).parseNumber, false))
	}

	if method == nil && p.settings.DefaultSamplingMethod != nil {
		method = exp.NewVar(*p.settings.DefaultSamplingMethod)
	}

	return p.expr(exp.New(exp.TableSample,
		"expressions", listOrNil(expressions),
		"method", anyOrNil(method),
		"bucket_numerator", anyOrNil(bucketNumerator),
		"bucket_denominator", anyOrNil(bucketDenominator),
		"bucket_field", anyOrNil(bucketField),
		"percent", anyOrNil(percent),
		"size", anyOrNil(size),
		"seed", seed,
	))
}

// _parse_pivots
func (p *Parser) parsePivots() []*exp.Expression {
	if p.curr.Type != tokens.PIVOT && p.curr.Type != tokens.UNPIVOT {
		return nil
	}
	var pivots []*exp.Expression
	for {
		pivot := p.parsePivot()
		if pivot == nil {
			break
		}
		pivots = append(pivots, pivot)
	}
	return pivots
}

// _parse_joins
func (p *Parser) parseJoins(aliasTokens map[tokens.TokenType]bool) []*exp.Expression {
	var joins []*exp.Expression
	for {
		join := p.parseJoin(false, false, aliasTokens)
		if join == nil {
			break
		}
		joins = append(joins, join)
	}
	return joins
}

// _parse_unpivot_columns
func (p *Parser) parseUnpivotColumns() *exp.Expression {
	if !p.match(tokens.INTO) {
		return nil
	}

	return p.expr(exp.New(exp.UnpivotColumns,
		"this", matchAnd(p.matchTextSeq("NAME"), func() *exp.Expression { return p.parseColumn() }),
		"expressions", matchAndList(p.matchTextSeq("VALUE"), func() []*exp.Expression { return p.parseCSV((*Parser).parseColumn) }),
	))
}

// _parse_pivot_in
func (p *Parser) parsePivotIn() *exp.Expression {
	parseAliasedExpression := func(pp *Parser) *exp.Expression {
		this := pp.parseSelectOrExpression(false)

		pp.match(tokens.ALIAS)
		alias := pp.parseBitwise()
		if alias != nil {
			if alias.Is(exp.Column) && alias.Text("db") == "" {
				alias = alias.This()
			}
			return pp.expr(exp.New(exp.PivotAlias, "this", anyOrNil(this), "alias", alias))
		}

		return this
	}

	value := p.parseColumn()

	if !p.match(tokens.IN) {
		p.raiseError("Expecting IN", nil)
	}

	if p.match(tokens.L_PAREN) {
		var exprs []*exp.Expression
		if p.match(tokens.ANY) {
			exprs = []*exp.Expression{exp.New(exp.PivotAny, "this", anyOrNil(p.parseOrder(nil, false)))}
		} else {
			exprs = p.parseCSV(parseAliasedExpression)
		}
		p.matchRParen()
		return p.expr(exp.New(exp.In, "this", anyOrNil(value), "expressions", exprs))
	}

	return p.expr(exp.New(exp.In, "this", anyOrNil(value), "field", anyOrNil(p.parseIdVar(true, nil))))
}

// _parse_pivot_aggregation
func (p *Parser) parsePivotAggregation() *exp.Expression {
	fn := p.parseFunction(false, true, false)
	if fn == nil {
		if p.prev.Type == tokens.COMMA {
			return nil
		}
		p.raiseError("Expecting an aggregation function in PIVOT", nil)
	}

	return p.parseAlias(fn)
}

// _parse_pivot
func (p *Parser) parsePivot() *exp.Expression {
	index := p.index
	var includeNulls any

	var unpivot bool
	if p.match(tokens.PIVOT) {
		unpivot = false
	} else if p.match(tokens.UNPIVOT) {
		unpivot = true

		// https://docs.databricks.com/en/sql/language-manual/sql-ref-syntax-qry-select-unpivot.html#syntax
		if p.matchTextSeq("INCLUDE", "NULLS") {
			includeNulls = true
		} else if p.matchTextSeq("EXCLUDE", "NULLS") {
			includeNulls = false
		}
	} else {
		return nil
	}

	var expressions []*exp.Expression

	if !p.match(tokens.L_PAREN) {
		p.retreat(index)
		return nil
	}

	if unpivot {
		expressions = p.parseCSV((*Parser).parseColumn)
	} else {
		expressions = p.parseCSV((*Parser).parsePivotAggregation)
	}

	if len(expressions) == 0 {
		p.raiseError("Failed to parse PIVOT's aggregation list", nil)
	}

	if !p.match(tokens.FOR) {
		p.raiseError("Expecting FOR", nil)
	}

	fields := []*exp.Expression{}
	for {
		field := p.tryParse(p.parsePivotIn, false)
		if field == nil {
			break
		}
		fields = append(fields, field)
	}

	defaultOnNull := matchAnd(
		p.matchTextSeq("DEFAULT", "ON", "NULL"),
		func() *exp.Expression { return p.parseWrapped((*Parser).parseBitwise, false) },
	)

	group := p.parseGroup(false)

	p.matchRParen()

	pivot := p.expr(exp.New(exp.Pivot,
		"expressions", expressions,
		"fields", fields,
		"unpivot", unpivot,
		"include_nulls", includeNulls,
		"default_on_null", defaultOnNull,
		"group", anyOrNil(group),
	))

	if unpivot {
		pivotExpressions := pivot.Expressions()
		newExpressions := make([]any, 0, len(pivotExpressions))
		for _, e := range pivotExpressions {
			newExpressions = append(newExpressions, unpivotTarget(e))
		}
		pivot.Set("expressions", newExpressions)
		for _, pivotField := range exp.ExprList(pivot.GetList("fields")) {
			if pivotField.Is(exp.In) {
				pivotField.Set("this", unpivotTarget(pivotField.This()))
			}
		}
	}

	if !p.matchSetNA(map[tokens.TokenType]bool{tokens.PIVOT: true, tokens.UNPIVOT: true}) {
		pivot.Set("alias", p.parseTableAlias(nil))
	}

	if !unpivot {
		names := p.pivotColumnNames(expressions)

		columns := []any{}
		var allFields [][]string
		for _, pivotField := range exp.ExprList(pivot.GetList("fields")) {
			pivotFieldExpressions := pivotField.Expressions()

			// The `PivotAny` expression corresponds to `ANY ORDER BY <column>`; we can't infer in this case.
			if seqGet(pivotFieldExpressions, 0).Is(exp.PivotAny) {
				continue
			}

			row := make([]string, 0, len(pivotFieldExpressions))
			for _, fld := range pivotFieldExpressions {
				if p.settings.IdentifyPivotStrings {
					row = append(row, pivotFieldSQL(fld))
				} else {
					row = append(row, fld.AliasOrName())
				}
			}
			allFields = append(allFields, row)
		}

		if len(allFields) > 0 {
			if len(names) > 0 {
				allFields = append(allFields, names)
			}

			// Generate all possible combinations of the pivot columns
			// e.g PIVOT(sum(...) as total FOR year IN (2000, 2010) FOR country IN ('NL', 'US'))
			// generates the product between [[2000, 2010], ['NL', 'US'], ['total']]
			for _, fldPartsTuple := range cartesianProduct(allFields) {
				fldParts := append([]string{}, fldPartsTuple...)

				if len(names) > 0 && p.settings.PrefixedPivotColumns {
					// Move the "name" to the front of the list
					last := fldParts[len(fldParts)-1]
					fldParts = append([]string{last}, fldParts[:len(fldParts)-1]...)
				}

				columns = append(columns, exp.ToIdentifier(strings.Join(fldParts, "_"), nil))
			}
		}

		pivot.Set("columns", columns)
		pivot.Set("identify_pivot_strings", p.settings.IdentifyPivotStrings)
		pivot.Set("prefixed_pivot_columns", p.settings.PrefixedPivotColumns)
		pivot.Set("pivot_column_naming", p.settings.PivotColumnNaming)
	}

	return pivot
}

// _pivot_column_names
func (p *Parser) pivotColumnNames(aggregations []*exp.Expression) []string {
	var names []string
	for _, agg := range aggregations {
		if alias := agg.Alias(); alias != "" {
			names = append(names, alias)
		}
	}
	return names
}

// _parse_prewhere
func (p *Parser) parsePrewhere(skipWhereToken bool) *exp.Expression {
	if !skipWhereToken && !p.match(tokens.PREWHERE) {
		return nil
	}

	comments := p.prevComments
	return p.expression(exp.New(exp.PreWhere, "this", anyOrNil(p.parseDisjunction())), nil, comments)
}

// _parse_where
func (p *Parser) parseWhere(skipWhereToken bool) *exp.Expression {
	if !skipWhereToken && !p.match(tokens.WHERE) {
		return nil
	}

	comments := p.prevComments
	return p.expression(exp.New(exp.Where, "this", anyOrNil(p.parseDisjunction())), nil, comments)
}

// _parse_group
func (p *Parser) parseGroup(skipGroupByToken bool) *exp.Expression {
	if !skipGroupByToken && !p.match(tokens.GROUP_BY) {
		return nil
	}
	comments := p.prevComments

	elements := newKwargs()

	if p.match(tokens.ALL) {
		elements.set("all", true)
	} else if p.match(tokens.DISTINCT) {
		elements.set("all", false)
	}

	if p.matchSetNA(p.settings.QueryModifierTokens) {
		return p.expression(exp.New(exp.Group, elements.pairs()...), nil, comments)
	}

	for {
		index := p.index

		elements.extend("expressions", p.parseCSV(func(pp *Parser) *exp.Expression {
			if pp.matchSetNA(map[tokens.TokenType]bool{tokens.CUBE: true, tokens.ROLLUP: true}) {
				return nil
			}
			return pp.parseDisjunction()
		}))

		beforeWithIndex := p.index
		withPrefix := p.match(tokens.WITH)

		if cubeOrRollup := p.parseCubeOrRollup(withPrefix); cubeOrRollup != nil {
			key := "cube"
			if cubeOrRollup.Is(exp.Rollup) {
				key = "rollup"
			}
			elements.appendItem(key, cubeOrRollup)
		} else if groupingSets := p.parseGroupingSets(); groupingSets != nil {
			elements.appendItem("grouping_sets", groupingSets)
		} else if p.matchTextSeq("TOTALS") {
			elements.set("totals", true)
		}

		if beforeWithIndex <= p.index && p.index <= beforeWithIndex+1 {
			p.retreat(beforeWithIndex)
			break
		}

		if index == p.index {
			break
		}
	}

	return p.expression(exp.New(exp.Group, elements.pairs()...), nil, comments)
}

// _parse_cube_or_rollup
func (p *Parser) parseCubeOrRollup(withPrefix bool) *exp.Expression {
	var kind exp.Kind
	if p.match(tokens.CUBE) {
		kind = exp.Cube
	} else if p.match(tokens.ROLLUP) {
		kind = exp.Rollup
	} else {
		return nil
	}

	var expressions []*exp.Expression
	if !withPrefix {
		expressions = p.parseWrappedCSV((*Parser).parseBitwise, tokens.COMMA, false)
	}
	return p.expr(exp.New(kind, "expressions", expressions))
}

// _parse_grouping_sets
func (p *Parser) parseGroupingSets() *exp.Expression {
	if p.match(tokens.GROUPING_SETS) {
		return p.expr(exp.New(exp.GroupingSets,
			"expressions", p.parseWrappedCSV((*Parser).parseGroupingSet, tokens.COMMA, false),
		))
	}
	return nil
}

// _parse_grouping_set
func (p *Parser) parseGroupingSet() *exp.Expression {
	if gs := p.parseGroupingSets(); gs != nil {
		return gs
	}
	if cr := p.parseCubeOrRollup(false); cr != nil {
		return cr
	}
	return p.parseBitwise()
}

// _parse_having
func (p *Parser) parseHaving(skipHavingToken bool) *exp.Expression {
	if !skipHavingToken && !p.match(tokens.HAVING) {
		return nil
	}
	comments := p.prevComments
	return p.expression(exp.New(exp.Having, "this", anyOrNil(p.parseDisjunction())), nil, comments)
}

// _parse_qualify
func (p *Parser) parseQualify() *exp.Expression {
	if !p.match(tokens.QUALIFY) {
		return nil
	}
	return p.expr(exp.New(exp.Qualify, "this", anyOrNil(p.parseDisjunction())))
}

// _parse_connect_with_prior
func (p *Parser) parseConnectWithPrior() *exp.Expression {
	p.settings.NoParenFunctionParsersKeys["PRIOR"] = true
	connect := p.parseDisjunction()
	delete(p.settings.NoParenFunctionParsersKeys, "PRIOR")
	return connect
}

// _parse_connect
func (p *Parser) parseConnect(skipStartToken bool) *exp.Expression {
	var start *exp.Expression
	if skipStartToken {
		start = nil
	} else if p.match(tokens.START_WITH) {
		start = p.parseDisjunction()
	} else {
		return nil
	}

	p.match(tokens.CONNECT_BY)
	nocycle := p.matchTextSeq("NOCYCLE")
	connect := p.parseConnectWithPrior()

	if start == nil && p.match(tokens.START_WITH) {
		start = p.parseDisjunction()
	}

	return p.expr(exp.New(exp.Connect, "start", anyOrNil(start), "connect", anyOrNil(connect), "nocycle", nocycle))
}

// _parse_name_as_expression
func (p *Parser) parseNameAsExpression() *exp.Expression {
	this := p.parseIdVar(true, nil)
	if p.match(tokens.ALIAS) {
		this = p.expr(exp.New(exp.Alias, "alias", anyOrNil(this), "this", anyOrNil(p.parseDisjunction())))
	}
	return this
}

// _parse_interpolate
func (p *Parser) parseInterpolate() []*exp.Expression {
	if p.matchTextSeq("INTERPOLATE") {
		return p.parseWrappedCSV((*Parser).parseNameAsExpression, tokens.COMMA, false)
	}
	return nil
}

// _parse_order
func (p *Parser) parseOrder(this *exp.Expression, skipOrderToken bool) *exp.Expression {
	var siblings any
	if !skipOrderToken && !p.match(tokens.ORDER_BY) {
		if !p.match(tokens.ORDER_SIBLINGS_BY) {
			return this
		}

		siblings = true
	}

	comments := p.prevComments
	return p.expression(exp.New(exp.Order,
		"this", anyOrNil(this),
		"expressions", p.parseCSV(func(pp *Parser) *exp.Expression { return pp.parseOrdered(nil) }),
		"siblings", siblings,
	), nil, comments)
}

// _parse_sort
func (p *Parser) parseSort(kind exp.Kind, token tokens.TokenType) *exp.Expression {
	if !p.match(token) {
		return nil
	}
	return p.expr(exp.New(kind,
		"expressions", p.parseCSV(func(pp *Parser) *exp.Expression { return pp.parseOrdered(nil) }),
	))
}

// _parse_ordered
func (p *Parser) parseOrdered(parseMethod func() *exp.Expression) *exp.Expression {
	var this *exp.Expression
	if parseMethod != nil {
		this = parseMethod()
	} else {
		this = p.parseDisjunction()
	}
	if this == nil {
		return nil
	}

	if strings.ToUpper(this.Name()) == "ALL" && p.flags.SupportsOrderByAll {
		this = exp.NewVar("ALL")
	}

	asc := p.match(tokens.ASC)
	var desc any
	if p.match(tokens.DESC) {
		desc = true
	} else if asc {
		desc = false
	}

	isNullsFirst := p.matchTextSeq("NULLS", "FIRST")
	isNullsLast := p.matchTextSeq("NULLS", "LAST")

	nullsFirst := isNullsFirst
	explicitlyNullOrdered := isNullsFirst || isNullsLast

	if !explicitlyNullOrdered &&
		((!truthy(desc) && p.flags.NullOrdering == "nulls_are_small") ||
			(truthy(desc) && p.flags.NullOrdering != "nulls_are_small")) &&
		p.flags.NullOrdering != "nulls_are_last" {
		nullsFirst = true
	}

	var withFill *exp.Expression
	if p.matchTextSeq("WITH", "FILL") {
		withFill = p.expr(exp.New(exp.WithFill,
			"from_", matchAnd(p.match(tokens.FROM), func() *exp.Expression { return p.parseBitwise() }),
			"to", matchAnd(p.matchTextSeq("TO"), func() *exp.Expression { return p.parseBitwise() }),
			"step", matchAnd(p.matchTextSeq("STEP"), func() *exp.Expression { return p.parseBitwise() }),
			"interpolate", listOrNil(p.parseInterpolate()),
		))
	}

	return p.expr(exp.New(exp.Ordered,
		"this", this,
		"desc", desc,
		"nulls_first", nullsFirst,
		"with_fill", anyOrNil(withFill),
	))
}

// _parse_limit_options
func (p *Parser) parseLimitOptions() *exp.Expression {
	percent := p.matchSet(map[tokens.TokenType]bool{tokens.PERCENT: true, tokens.MOD: true})
	rows := p.matchSet(map[tokens.TokenType]bool{tokens.ROW: true, tokens.ROWS: true})
	p.matchTextSeq("ONLY")
	withTies := p.matchTextSeq("WITH", "TIES")

	if !(percent || rows || withTies) {
		return nil
	}

	return p.expr(exp.New(exp.LimitOptions, "percent", percent, "rows", rows, "with_ties", withTies))
}

// _parse_limit
func (p *Parser) parseLimit(this *exp.Expression, top, skipLimitToken bool) *exp.Expression {
	limitToken := tokens.LIMIT
	if top {
		limitToken = tokens.TOP
	}
	if skipLimitToken || p.match(limitToken) {
		comments := p.prevComments
		var expression *exp.Expression
		if top {
			limitParen := p.match(tokens.L_PAREN)
			if limitParen {
				expression = p.parseTerm()
				if expression == nil {
					expression = p.parseSelect(false, false, true, true)
				}
			} else {
				expression = p.parseNumber()
			}

			if limitParen {
				p.matchRParen()
			}
		} else {
			if p.flags.SupportsLimitAll && p.match(tokens.ALL) {
				return this
			}

			// Parsing LIMIT x% (i.e x PERCENT) as a term leads to an error, since
			// we try to build an exp.Mod expr. For that matter, we backtrack and instead
			// consume the factor plus parse the percentage separately
			index := p.index
			expression = p.tryParse(p.parseTerm, false)
			if expression.Is(exp.Mod) {
				p.retreat(index)
				expression = p.parseFactor()
			} else if expression == nil {
				expression = p.parseFactor()
			}
		}
		limitOptions := p.parseLimitOptions()

		var offset *exp.Expression
		if p.match(tokens.COMMA) {
			offset = expression
			expression = p.parseTerm()
		}

		limitExp := p.expression(exp.New(exp.Limit,
			"this", anyOrNil(this),
			"expression", anyOrNil(expression),
			"offset", anyOrNil(offset),
			"limit_options", anyOrNil(limitOptions),
			"expressions", listOrNil(p.parseLimitBy()),
		), nil, comments)

		return limitExp
	}

	if p.match(tokens.FETCH) {
		direction := "FIRST"
		if p.matchSet(map[tokens.TokenType]bool{tokens.FIRST: true, tokens.NEXT: true}) {
			direction = strings.ToUpper(p.prev.Text)
		}

		count := p.parseField(false, p.settings.FetchTokens, false)

		return p.expr(exp.New(exp.Fetch,
			"direction", direction,
			"count", anyOrNil(count),
			"limit_options", anyOrNil(p.parseLimitOptions()),
		))
	}

	return this
}

// _parse_offset
func (p *Parser) parseOffset(this *exp.Expression) *exp.Expression {
	if !p.match(tokens.OFFSET) {
		return this
	}

	count := p.parseTerm()
	p.matchSet(map[tokens.TokenType]bool{tokens.ROW: true, tokens.ROWS: true})

	return p.expr(exp.New(exp.Offset,
		"this", anyOrNil(this),
		"expression", anyOrNil(count),
		"expressions", listOrNil(p.parseLimitBy()),
	))
}

// _can_parse_limit_or_offset
func (p *Parser) canParseLimitOrOffset() bool {
	matched := false
	for _, tt := range p.settings.AmbiguousAliasTokens {
		if p.curr.Type == tt {
			matched = true
			break
		}
	}
	if !matched {
		return false
	}

	index := p.index
	result := p.tryParse(func() *exp.Expression { return p.parseLimit(nil, false, false) }, true) != nil
	if !result {
		result = p.tryParse(func() *exp.Expression { return p.parseOffset(nil) }, true) != nil
	}
	p.retreat(index)

	// MATCH_CONDITION (...) is a special construct that should not be consumed by limit/offset
	if p.next.Type == tokens.MATCH_CONDITION {
		result = false
	}

	return result
}

// _can_parse_named_window
func (p *Parser) canParseNamedWindow() bool {
	// `WINDOW` is in ID_VAR_TOKENS so it could be mistakenly consumed as an implicit alias.
	// Refuse only when the following tokens look like a named-window clause: `WINDOW <id> AS (`.
	if !p.matchNA(tokens.WINDOW) {
		return false
	}

	name := tokens.Sentinel
	if p.index+1 < len(p.tokens) {
		name = p.tokens[p.index+1]
	}
	if !name.Valid() || !p.settings.IdVarTokens[name.Type] {
		return false
	}

	aliasTok := tokens.Sentinel
	if p.index+2 < len(p.tokens) {
		aliasTok = p.tokens[p.index+2]
	}
	if !aliasTok.Valid() || aliasTok.Type != tokens.ALIAS {
		return false
	}

	body := tokens.Sentinel
	if p.index+3 < len(p.tokens) {
		body = p.tokens[p.index+3]
	}
	return body.Valid() && body.Type == tokens.L_PAREN
}

// _parse_limit_by
func (p *Parser) parseLimitBy() []*exp.Expression {
	if p.matchTextSeq("BY") {
		return p.parseCSV((*Parser).parseBitwise)
	}
	return nil
}

// _parse_locks
func (p *Parser) parseLocks() []*exp.Expression {
	var locks []*exp.Expression
	for {
		var update, key any
		if p.matchTextSeq("FOR", "UPDATE") {
			update = true
		} else if p.matchTextSeq("FOR", "SHARE") || p.matchTextSeq("LOCK", "IN", "SHARE", "MODE") {
			update = false
		} else if p.matchTextSeq("FOR", "KEY", "SHARE") {
			update, key = false, true
		} else if p.matchTextSeq("FOR", "NO", "KEY", "UPDATE") {
			update, key = true, true
		} else {
			break
		}

		var expressions any
		if p.matchTextSeq("OF") {
			expressions = exp.ToList(p.parseCSV(func(pp *Parser) *exp.Expression {
				return pp.parseTable(true, false, nil, false, false, false, false)
			}))
		}

		var wait any
		if p.matchTextSeq("NOWAIT") {
			wait = true
		} else if p.matchTextSeq("WAIT") {
			wait = anyOrNil(p.parsePrimary())
		} else if p.matchTextSeq("SKIP", "LOCKED") {
			wait = false
		}

		locks = append(locks, p.expr(exp.New(exp.Lock,
			"update", update,
			"expressions", expressions,
			"wait", wait,
			"key", key,
		)))
	}

	return locks
}

// parse_set_operation
func (p *Parser) parseSetOperation(this *exp.Expression, consumePipe bool) *exp.Expression {
	start := p.index
	_, sideToken, kindToken := p.parseJoinParts()

	var side, kind any
	if sideToken.Valid() {
		side = sideToken.Text
	}
	if kindToken.Valid() {
		kind = kindToken.Text
	}

	if !p.matchSet(p.settings.SetOperations) {
		p.retreat(start)
		return nil
	}

	tokenType := p.prev.Type

	var operation exp.Kind
	if tokenType == tokens.UNION {
		operation = exp.Union
	} else if tokenType == tokens.EXCEPT {
		operation = exp.Except
	} else {
		operation = exp.Intersect
	}

	comments := p.prev.Comments

	var distinct any
	if p.match(tokens.DISTINCT) {
		distinct = true
	} else if p.match(tokens.ALL) {
		distinct = false
	} else {
		distinct = p.setOpDistinctByDefault(operation)
		if distinct == nil {
			p.raiseError(fmt.Sprintf("Expected DISTINCT or ALL for %s", operation), nil)
		}
	}

	var byName any
	if p.matchTextSeq("BY", "NAME") || p.matchTextSeq("STRICT", "CORRESPONDING") {
		byName = true
	}
	if p.matchTextSeq("CORRESPONDING") {
		byName = true
		if !truthy(side) && !truthy(kind) {
			kind = "INNER"
		}
	}

	var onColumnList any
	if truthy(byName) && p.matchTexts(map[string]bool{"ON": true, "BY": true}) {
		onColumnList = exp.ToList(p.parseWrappedCSV((*Parser).parseColumn, tokens.COMMA, false))
	}

	expression := p.parseSelectFull(true, false, true, false, consumePipe, nil)

	return p.expression(exp.New(operation,
		"this", anyOrNil(this),
		"distinct", distinct,
		"by_name", byName,
		"expression", anyOrNil(expression),
		"side", side,
		"kind", kind,
		"on", onColumnList,
	), nil, comments)
}

// SET_OP_DISTINCT_BY_DEFAULT (dialect data missing from flags codegen; see report)
func (p *Parser) setOpDistinctByDefault(operation exp.Kind) any {
	switch p.DialectName {
	case "bigquery":
		return nil
	case "clickhouse":
		if operation == exp.Union {
			return nil
		}
		return false
	}
	return true
}

// _parse_set_operations
func (p *Parser) parseSetOperations(this *exp.Expression) *exp.Expression {
	for this != nil {
		setop := p.parseSetOperation(this, false)
		if setop == nil {
			break
		}
		this = setop
	}

	if this.Is(exp.SetOperation) && p.settings.ModifiersAttachedToSetOp {
		expression := this.Expr()

		if expression != nil {
			for _, arg := range setOpModifierArgs {
				if !p.settings.SetOpModifiers[arg] {
					continue
				}
				expr := expression.GetExpr(arg)
				if expr != nil {
					this.Set(arg, expr.Pop())
				}
			}
		}
	}

	return this
}

// SET_OP_MODIFIERS iteration order (Python iterates a set literal).
var setOpModifierArgs = []string{"order", "limit", "offset"}

// _parse_window_clause
func (p *Parser) parseWindowClause() []*exp.Expression {
	if p.match(tokens.WINDOW) {
		return p.parseCSV((*Parser).parseNamedWindow)
	}
	return nil
}

// _parse_named_window
func (p *Parser) parseNamedWindow() *exp.Expression {
	return p.parseWindow(p.parseIdVar(true, nil), true)
}

// _build_pipe_cte
func (p *Parser) buildPipeCte(query *exp.Expression, expressions []*exp.Expression, aliasCte *exp.Expression) *exp.Expression {
	var newCte any
	if aliasCte != nil {
		newCte = aliasCte
	} else {
		p.pipeCteCounter++
		newCte = fmt.Sprintf("__tmp%d", p.pipeCteCounter)
	}

	var ctes *exp.Expression
	if with := query.GetExpr("with_"); with != nil {
		ctes = with.Pop()
	}

	newSelect := p.fromInto(expSelect(expressions...), newCte)
	if ctes != nil {
		newSelect.Set("with_", ctes)
	}

	return p.withInto(newSelect, newCte, query)
}

// _parse_pipe_syntax_select
func (p *Parser) parsePipeSyntaxSelect(query *exp.Expression) *exp.Expression {
	sel := p.parseSelectFull(false, false, true, true, false, nil)
	if sel == nil {
		return query
	}

	return p.buildPipeCte(selectInto(query, sel.Expressions(), false), []*exp.Expression{exp.New(exp.Star)}, nil)
}

// _parse_pipe_syntax_limit
func (p *Parser) parsePipeSyntaxLimit(query *exp.Expression) *exp.Expression {
	limit := p.parseLimit(nil, false, false)
	offset := p.parseOffset(nil)
	if limit != nil {
		currLimit := limit
		if argsHas(query, "limit") {
			currLimit = query.GetExpr("limit")
		}
		if pyNumberCompareGE(toPyNumber(currLimit.Expr()), toPyNumber(limit.Expr())) {
			limitInto(query, limit)
		}
	}
	if offset != nil {
		currOffset := pyNumber{i: 0, isInt: true}
		if co := query.GetExpr("offset"); co != nil {
			currOffset = toPyNumber(co.Expr())
		}
		offsetInto(query, literalNumber(pyNumberAdd(currOffset, toPyNumber(offset.Expr()))))
	}

	return query
}

// _parse_pipe_syntax_aggregate_fields
func (p *Parser) parsePipeSyntaxAggregateFields() *exp.Expression {
	this := p.parseDisjunction()
	if p.matchTextSeqNA("GROUP", "AND") {
		return this
	}

	this = p.parseAlias(this)

	if p.matchSetNA(map[tokens.TokenType]bool{tokens.ASC: true, tokens.DESC: true}) {
		aliased := this
		return p.parseOrdered(func() *exp.Expression { return aliased })
	}

	return this
}

// _parse_pipe_syntax_aggregate_group_order_by
func (p *Parser) parsePipeSyntaxAggregateGroupOrderBy(query *exp.Expression, groupByExists bool) *exp.Expression {
	expr := p.parseCSV((*Parser).parsePipeSyntaxAggregateFields)
	var aggregatesOrGroups, orders []*exp.Expression
	for _, element := range expr {
		var this *exp.Expression
		if element.Is(exp.Ordered) {
			this = element.This()
			if this.Is(exp.Alias) {
				element.Set("this", this.Get("alias"))
			}
			orders = append(orders, element)
		} else {
			this = element
		}
		aggregatesOrGroups = append(aggregatesOrGroups, this)
	}

	if groupByExists {
		combined := append(append([]*exp.Expression{}, aggregatesOrGroups...), query.Expressions()...)
		selectInto(query, combined, false)
		var groupExprs []*exp.Expression
		for _, projection := range aggregatesOrGroups {
			if argsHas(projection, "alias") {
				aliasArg, _ := projection.Get("alias").(*exp.Expression)
				groupExprs = append(groupExprs, aliasArg)
			} else {
				groupExprs = append(groupExprs, projection)
			}
		}
		groupByInto(query, groupExprs)
	} else {
		selectInto(query, aggregatesOrGroups, false)
	}

	if len(orders) > 0 {
		return orderByInto(query, orders, false)
	}

	return query
}

// _parse_pipe_syntax_aggregate
func (p *Parser) parsePipeSyntaxAggregate(query *exp.Expression) *exp.Expression {
	p.matchTextSeq("AGGREGATE")
	query = p.parsePipeSyntaxAggregateGroupOrderBy(query, false)

	if p.match(tokens.GROUP_BY) || (p.matchTextSeq("GROUP", "AND") && p.match(tokens.ORDER_BY)) {
		query = p.parsePipeSyntaxAggregateGroupOrderBy(query, true)
	}

	return p.buildPipeCte(query, []*exp.Expression{exp.New(exp.Star)}, nil)
}

// _parse_pipe_syntax_set_operator
func (p *Parser) parsePipeSyntaxSetOperator(query *exp.Expression) *exp.Expression {
	firstSetop := p.parseSetOperation(query, false)
	if firstSetop == nil {
		return nil
	}

	parseAndUnwrapQuery := func(pp *Parser) *exp.Expression {
		expr := pp.parseParen()
		if expr == nil {
			return nil
		}
		pp.assertIs(expr, exp.Subquery)
		return subqueryUnnest(expr)
	}

	firstSetop.This().Pop()

	firstExpression := firstSetop.Expr().Pop()
	p.assertIs(firstExpression, exp.Subquery)
	setops := []*exp.Expression{subqueryUnnest(firstExpression)}
	setops = append(setops, p.parseCSV(parseAndUnwrapQuery)...)

	query = p.buildPipeCte(query, []*exp.Expression{exp.New(exp.Star)}, nil)
	var ctes *exp.Expression
	if with := query.GetExpr("with_"); with != nil {
		ctes = with.Pop()
	}

	var opKind exp.Kind
	if firstSetop.Is(exp.Union) {
		opKind = exp.Union
	} else if firstSetop.Is(exp.Except) {
		opKind = exp.Except
	} else {
		opKind = exp.Intersect
	}

	distinct, opts := setOperationArgs(firstSetop)
	operands := append([]*exp.Expression{query}, setops...)
	query = applySetOperation(opKind, operands, distinct, opts)

	query.Set("with_", ctes)

	return p.buildPipeCte(query, []*exp.Expression{exp.New(exp.Star)}, nil)
}

// _parse_pipe_syntax_join
func (p *Parser) parsePipeSyntaxJoin(query *exp.Expression) *exp.Expression {
	join := p.parseJoin(false, false, nil)
	if join == nil {
		return nil
	}

	if query.Is(exp.Select) {
		return joinInto(query, join)
	}

	return query
}

// _parse_pipe_syntax_pivot
func (p *Parser) parsePipeSyntaxPivot(query *exp.Expression) *exp.Expression {
	pivots := p.parsePivots()
	if len(pivots) == 0 {
		return query
	}

	if from := query.GetExpr("from_"); from != nil {
		from.This().Set("pivots", exp.ToList(pivots))
	}

	return p.buildPipeCte(query, []*exp.Expression{exp.New(exp.Star)}, nil)
}

// _parse_pipe_syntax_extend
func (p *Parser) parsePipeSyntaxExtend(query *exp.Expression) *exp.Expression {
	p.matchTextSeq("EXTEND")
	// _parse_expressions
	extended := append([]*exp.Expression{exp.New(exp.Star)}, p.parseCSV((*Parser).parseExpression)...)
	selectInto(query, extended, false)
	return p.buildPipeCte(query, []*exp.Expression{exp.New(exp.Star)}, nil)
}

// _parse_pipe_syntax_tablesample
func (p *Parser) parsePipeSyntaxTablesample(query *exp.Expression) *exp.Expression {
	sample := p.parseTableSample(false)

	if with := query.GetExpr("with_"); with != nil {
		withExpressions := with.Expressions()
		withExpressions[len(withExpressions)-1].This().Set("sample", sample)
	} else {
		query.Set("sample", sample)
	}

	return query
}

// _parse_pipe_syntax_query
func (p *Parser) parsePipeSyntaxQuery(query *exp.Expression) *exp.Expression {
	if query.Is(exp.Subquery) {
		query = p.fromInto(p.expSelectStar(), query)
	}

	if !truthy(query.Get("from_")) {
		query = p.fromInto(p.expSelectStar(), exp.New(exp.Subquery, "this", query, "alias", nil))
	}

	for p.match(tokens.PIPE_GT) {
		startIndex := p.index
		startText := strings.ToUpper(p.curr.Text)
		if p.settings.PipeSyntaxTransformParsersKeys[startText] {
			query = p.pipeSyntaxTransformParser(startText, query)
		} else {
			// The set operators (UNION, etc) and the JOIN operator have a few common starting
			// keywords, making it tricky to disambiguate them without lookahead. The approach
			// here is to try and parse a set operation and if that fails, then try to parse a
			// join operator. If that fails as well, then the operator is not supported.
			parsedQuery := p.parsePipeSyntaxSetOperator(query)
			if parsedQuery == nil {
				parsedQuery = p.parsePipeSyntaxJoin(query)
			}
			if parsedQuery == nil {
				p.retreat(startIndex)
				p.raiseError(fmt.Sprintf("Unsupported pipe syntax operator: '%s'.", startText), nil)
				break
			}
			query = parsedQuery
		}
	}

	return query
}

// PIPE_SYNTAX_TRANSFORM_PARSERS dispatch
func (p *Parser) pipeSyntaxTransformParser(name string, query *exp.Expression) *exp.Expression {
	switch name {
	case "AGGREGATE":
		return p.parsePipeSyntaxAggregate(query)
	case "AS":
		return p.buildPipeCte(query, []*exp.Expression{exp.New(exp.Star)}, p.parseTableAlias(nil))
	case "DISTINCT":
		p.advance(1)
		return distinctInto(query)
	case "EXTEND":
		return p.parsePipeSyntaxExtend(query)
	case "LIMIT":
		return p.parsePipeSyntaxLimit(query)
	case "ORDER BY":
		return orderByInto(query, []*exp.Expression{p.parseOrder(nil, false)}, false)
	case "PIVOT", "UNPIVOT":
		return p.parsePipeSyntaxPivot(query)
	case "SELECT":
		return p.parsePipeSyntaxSelect(query)
	case "TABLESAMPLE":
		return p.parsePipeSyntaxTablesample(query)
	case "WHERE":
		return whereInto(query, p.parseWhere(false))
	}
	return query
}

// ---- local helpers (ports of exp builders / Python-side utilities) ----

// kwargs mirrors Python's insertion-ordered kwargs dicts (and defaultdict
// usage in _parse_group).
type kwargs struct {
	keys []string
	vals map[string]any
}

func newKwargs() *kwargs { return &kwargs{vals: map[string]any{}} }

func (k *kwargs) set(key string, value any) {
	if _, ok := k.vals[key]; !ok {
		k.keys = append(k.keys, key)
	}
	k.vals[key] = value
}

func (k *kwargs) get(key string) any { return k.vals[key] }

// extend mirrors defaultdict(list)[key].extend(items): touching the key
// inserts it even when items is empty.
func (k *kwargs) extend(key string, items []*exp.Expression) {
	list, _ := k.vals[key].([]any)
	if _, ok := k.vals[key]; !ok {
		k.keys = append(k.keys, key)
		list = []any{}
	}
	for _, item := range items {
		list = append(list, anyOrNil(item))
	}
	k.vals[key] = list
}

// appendItem mirrors defaultdict(list)[key].append(item).
func (k *kwargs) appendItem(key string, item *exp.Expression) {
	list, _ := k.vals[key].([]any)
	if _, ok := k.vals[key]; !ok {
		k.keys = append(k.keys, key)
		list = []any{}
	}
	k.vals[key] = append(list, item)
}

func (k *kwargs) pairs() []any {
	out := make([]any, 0, len(k.keys)*2)
	for _, key := range k.keys {
		out = append(out, key, k.vals[key])
	}
	return out
}

// listOrNil mirrors Python's `list or None` for expression lists.
func listOrNil(list []*exp.Expression) any {
	if len(list) == 0 {
		return nil
	}
	return exp.ToList(list)
}

// matchAnd mirrors Python `cond and parse()`: False when cond is false,
// otherwise the parse result (possibly None).
func matchAnd(cond bool, f func() *exp.Expression) any {
	if !cond {
		return false
	}
	return anyOrNil(f())
}

// matchAndList mirrors Python `cond and parse_list()`.
func matchAndList(cond bool, f func() []*exp.Expression) any {
	if !cond {
		return false
	}
	return exp.ToList(f())
}

// matchAndText mirrors Python `cond and text`.
func matchAndText(cond bool, f func() string) any {
	if !cond {
		return false
	}
	return f()
}

// argsHas mirrors Python `key in expression.args`.
func argsHas(e *exp.Expression, key string) bool {
	if e == nil {
		return false
	}
	for _, k := range e.ArgKeys() {
		if k == key {
			return true
		}
	}
	return false
}

// kindHasArg mirrors Python `key in expression.arg_types`.
func kindHasArg(kind exp.Kind, key string) bool {
	for _, at := range kind.ArgTypes() {
		if at.Name == key {
			return true
		}
	}
	return false
}

// isWrapper mirrors Subquery.is_wrapper.
func isWrapper(e *exp.Expression) bool {
	for _, k := range e.ArgKeys() {
		if k != "this" && e.Get(k) != nil {
			return false
		}
	}
	return true
}

// subqueryUnnest mirrors Subquery.unnest (returns the first non subquery).
func subqueryUnnest(e *exp.Expression) *exp.Expression {
	for e.Is(exp.Subquery) {
		e = e.This()
	}
	return e
}

// assertIs mirrors Expression.assert_is (Python raises AssertionError; here
// we raise a ParseError so the panic is recoverable at entry points).
func (p *Parser) assertIs(e *exp.Expression, kind exp.Kind) {
	if !e.Is(kind) {
		raiseParseError(newParseError("%s is not %s", e.Kind(), kind))
	}
}

// tokenRepr renders a token for error messages.
func tokenRepr(t tokens.Token) string {
	if !t.Valid() {
		return "None"
	}
	return fmt.Sprintf("<Token token_type: TokenType.%s, text: %s, line: %d, col: %d, start: %d, end: %d, comments: %v>",
		t.Type, t.Text, t.Line, t.Col, t.Start, t.End, t.Comments)
}

// maybeParseInto mirrors exp.maybe_parse(sql, into=...) for SQL strings: it
// tokenizes sql with the current dialect and runs parseMethod over it with a
// fresh parser (Python parse_into spins up a new parser too).
func (p *Parser) maybeParseInto(sql string, parseMethod func(*Parser) *exp.Expression) *exp.Expression {
	settings := tokens.SettingsFor(p.DialectName)
	if settings == nil {
		raiseParseError(newParseError("unknown dialect %q", p.DialectName))
	}
	toks, err := tokens.NewTokenizer(settings).Tokenize(sql)
	if err != nil {
		raiseParseError(&ParseError{Message: err.Error()})
	}
	np, nerr := New(p.DialectName)
	if nerr != nil {
		raiseParseError(&ParseError{Message: nerr.Error()})
	}
	return seqGet(np.parseInternal(parseMethod, toks, sql), 0)
}

// expSelect mirrors exp.select(*expressions) for already-built expressions.
func expSelect(expressions ...*exp.Expression) *exp.Expression {
	return selectInto(exp.New(exp.Select), expressions, true)
}

// expSelectStar mirrors exp.select("*") (the "*" goes through a mini-parse,
// like Python's maybe_parse into exp.Expr).
func (p *Parser) expSelectStar() *exp.Expression {
	star := p.maybeParseInto("*", (*Parser).parseExpression)
	return expSelect(star)
}

// selectInto mirrors Select.select(..., append=...) via _apply_list_builder.
func selectInto(instance *exp.Expression, expressions []*exp.Expression, appendExisting bool) *exp.Expression {
	parsed := make([]any, 0, len(expressions))
	for _, e := range expressions {
		if e != nil {
			parsed = append(parsed, e)
		}
	}

	if appendExisting {
		if existing := instance.GetList("expressions"); len(existing) > 0 {
			parsed = append(append([]any{}, existing...), parsed...)
		}
	}

	instance.Set("expressions", parsed)
	return instance
}

// fromInto mirrors Select.from_ via _apply_builder (string sources go through
// a mini-parse with the "FROM" prefix, like Python's maybe_parse).
func (p *Parser) fromInto(instance *exp.Expression, expression any) *exp.Expression {
	var node *exp.Expression
	switch v := expression.(type) {
	case string:
		node = p.maybeParseInto("FROM "+v, func(pp *Parser) *exp.Expression { return pp.parseFrom(true, false, false) })
	case *exp.Expression:
		if v.Is(exp.From) {
			node = v
		} else {
			node = exp.New(exp.From, "this", v)
		}
	}
	instance.Set("from_", node)
	return instance
}

// withInto mirrors Query.with_(alias, as_=...) via _apply_cte_builder.
func (p *Parser) withInto(instance *exp.Expression, alias any, as_ *exp.Expression) *exp.Expression {
	var aliasExpression *exp.Expression
	switch v := alias.(type) {
	case string:
		aliasExpression = p.maybeParseInto(v, func(pp *Parser) *exp.Expression { return pp.parseTableAlias(nil) })
	case *exp.Expression:
		aliasExpression = v
	}

	cte := exp.New(exp.CTE, "this", as_, "alias", aliasExpression, "materialized", nil, "scalar", nil)

	// _apply_child_list_builder(cte, instance=instance, arg="with_", append=True, into=With)
	var parsed []any
	if existing := instance.GetExpr("with_"); existing != nil {
		parsed = append(parsed, existing.GetList("expressions")...)
	}
	parsed = append(parsed, cte)
	instance.Set("with_", exp.New(exp.With, "expressions", parsed))
	return instance
}

// childListInto mirrors _apply_child_list_builder for already-built
// expressions (used by the group_by/order_by builders).
func childListInto(instance *exp.Expression, arg string, into exp.Kind, expressions []*exp.Expression, appendExisting bool) *exp.Expression {
	var parsed []any
	type kv struct {
		k string
		v any
	}
	var properties []kv
	for _, expression := range expressions {
		if expression == nil {
			continue
		}
		node := expression
		if !node.Is(into) {
			node = exp.New(into, "expressions", exp.NewList(node))
		}
		for _, k := range node.ArgKeys() {
			if k == "expressions" {
				parsed = append(parsed, node.GetList(k)...)
			} else {
				properties = append(properties, kv{k, node.Get(k)})
			}
		}
	}

	if appendExisting {
		if existing := instance.GetExpr(arg); existing != nil {
			parsed = append(append([]any{}, existing.GetList("expressions")...), parsed...)
		}
	}

	child := exp.New(into, "expressions", parsed)
	for _, prop := range properties {
		child.Set(prop.k, prop.v)
	}
	instance.Set(arg, child)
	return instance
}

// groupByInto mirrors Select.group_by(...).
func groupByInto(instance *exp.Expression, expressions []*exp.Expression) *exp.Expression {
	if len(expressions) == 0 {
		return instance
	}
	return childListInto(instance, "group", exp.Group, expressions, true)
}

// orderByInto mirrors Query.order_by(..., append=...).
func orderByInto(instance *exp.Expression, expressions []*exp.Expression, appendExisting bool) *exp.Expression {
	return childListInto(instance, "order", exp.Order, expressions, appendExisting)
}

// whereInto mirrors Query.where(...) via _apply_conjunction_builder.
func whereInto(instance *exp.Expression, expression *exp.Expression) *exp.Expression {
	if expression == nil {
		return instance
	}
	node := expression
	if node.Is(exp.Where) {
		node = node.This()
	}
	if node == nil {
		return instance
	}

	filtered := []*exp.Expression{node}
	if existing := instance.GetExpr("where"); existing != nil {
		filtered = append([]*exp.Expression{existing.This()}, filtered...)
	}

	instance.Set("where", exp.New(exp.Where, "this", andCombine(filtered)))
	return instance
}

// andCombine mirrors exp.and_ (via _combine with wrap=True).
func andCombine(conditions []*exp.Expression) *exp.Expression {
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
		this = exp.New(exp.And, "this", this, "expression", wrapped)
	}
	return this
}

// limitInto mirrors Query.limit for already-built expressions.
func limitInto(instance, expression *exp.Expression) *exp.Expression {
	node := expression
	if !node.Is(exp.Limit) {
		node = exp.New(exp.Limit, "expression", node)
	}
	instance.Set("limit", node)
	return instance
}

// offsetInto mirrors Query.offset for already-built expressions.
func offsetInto(instance, expression *exp.Expression) *exp.Expression {
	node := expression
	if !node.Is(exp.Offset) {
		node = exp.New(exp.Offset, "expression", node)
	}
	instance.Set("offset", node)
	return instance
}

// distinctInto mirrors Select.distinct(copy=False).
func distinctInto(instance *exp.Expression) *exp.Expression {
	instance.Set("distinct", exp.New(exp.Distinct, "on", nil))
	return instance
}

// joinInto mirrors Select.join(join_expression, copy=False).
func joinInto(instance, join *exp.Expression) *exp.Expression {
	if join.This().Is(exp.Select) {
		inner := join.This()
		inner.Replace(exp.New(exp.Subquery, "this", inner.Copy(), "alias", nil))
	}
	joins := append(append([]any{}, instance.GetList("joins")...), join)
	instance.Set("joins", joins)
	return instance
}

// setOperationArgs extracts (distinct, remaining kwargs) from a parsed set
// operation, mirroring `**first_setop.args` after this/expression were popped.
func setOperationArgs(setop *exp.Expression) (any, [][2]any) {
	var distinct any = true
	var opts [][2]any
	for _, k := range append([]string{}, setop.ArgKeys()...) {
		switch k {
		case "this", "expression":
		case "distinct":
			distinct = setop.Get(k)
		default:
			opts = append(opts, [2]any{k, setop.Get(k)})
		}
	}
	return distinct, opts
}

// applySetOperation mirrors exp._apply_set_operation's reduce.
func applySetOperation(kind exp.Kind, operands []*exp.Expression, distinct any, opts [][2]any) *exp.Expression {
	this := operands[0]
	for _, y := range operands[1:] {
		pairs := []any{"this", this, "expression", y, "distinct", distinct}
		for _, o := range opts {
			pairs = append(pairs, o[0], o[1])
		}
		this = exp.New(kind, pairs...)
	}
	return this
}

// pyNumber mirrors the numeric results of Literal.to_py for the pipe-syntax
// LIMIT/OFFSET arithmetic.
type pyNumber struct {
	i     int64
	f     float64
	isInt bool
}

func toPyNumber(e *exp.Expression) pyNumber {
	if e == nil {
		raiseParseError(newParseError("cannot convert nil expression to a number"))
	}
	if e.Is(exp.Neg) {
		n := toPyNumber(e.This())
		return pyNumber{i: -n.i, f: -n.f, isInt: n.isInt}
	}
	s := e.GetString("this")
	if i, err := strconv.ParseInt(s, 10, 64); err == nil {
		return pyNumber{i: i, f: float64(i), isInt: true}
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		raiseParseError(newParseError("%q cannot be converted to a number", s))
	}
	return pyNumber{f: f}
}

func pyNumberCompareGE(a, b pyNumber) bool {
	if a.isInt && b.isInt {
		return a.i >= b.i
	}
	return a.f >= b.f
}

func pyNumberAdd(a, b pyNumber) pyNumber {
	if a.isInt && b.isInt {
		return pyNumber{i: a.i + b.i, f: float64(a.i + b.i), isInt: true}
	}
	return pyNumber{f: a.f + b.f}
}

// literalNumber mirrors exp.Literal.number.
func literalNumber(n pyNumber) *exp.Expression {
	var s string
	if n.isInt {
		s = strconv.FormatInt(n.i, 10)
	} else {
		s = strconv.FormatFloat(n.f, 'g', -1, 64)
	}
	return exp.New(exp.Literal, "this", s, "is_string", false)
}

// _unpivot_target (module-level helper in parser.py)
func unpivotTarget(expr *exp.Expression) *exp.Expression {
	// UNPIVOT's pre-FOR values and FOR field are new output names, not column references.
	if expr.Is(exp.Column) && expr.Text("table") == "" {
		return expr.This()
	}
	if expr.Is(exp.Tuple) {
		exprs := expr.Expressions()
		newList := make([]any, 0, len(exprs))
		for _, e := range exprs {
			newList = append(newList, unpivotTarget(e))
		}
		expr.Set("expressions", newList)
	}
	return expr
}

// cartesianProduct mirrors itertools.product(*fields).
func cartesianProduct(fields [][]string) [][]string {
	result := [][]string{{}}
	for _, field := range fields {
		var next [][]string
		for _, prefix := range result {
			for _, value := range field {
				next = append(next, append(append([]string{}, prefix...), value))
			}
		}
		result = next
		if len(result) == 0 {
			return nil
		}
	}
	return result
}

// pivotFieldSQL approximates Python's fld.sql() for IDENTIFY_PIVOT_STRINGS
// dialects (no generator is available yet; see report).
func pivotFieldSQL(fld *exp.Expression) string {
	if fld.IsString() {
		return "'" + strings.ReplaceAll(fld.GetString("this"), "'", "''") + "'"
	}
	if fld.IsNumber() {
		if fld.Is(exp.Neg) {
			return "-" + pivotFieldSQL(fld.This())
		}
		return fld.GetString("this")
	}
	return fld.AliasOrName()
}

// tableParts mirrors Table.parts (catalog, db, this order, flattening Dots).
func tableParts(table *exp.Expression) []*exp.Expression {
	var parts []*exp.Expression
	for _, arg := range []string{"catalog", "db", "this"} {
		part := table.GetExpr(arg)
		if part == nil {
			continue
		}
		if part.Is(exp.Dot) {
			parts = append(parts, part.Flatten(true)...)
		} else {
			parts = append(parts, part)
		}
	}
	return parts
}

// tableToColumn mirrors Table.to_column.
func tableToColumn(table *exp.Expression, copyParts bool) *exp.Expression {
	parts := tableParts(table)
	lastPart := parts[len(parts)-1]

	var col *exp.Expression
	if lastPart.Is(exp.Identifier) {
		head := parts
		if len(head) > 4 {
			head = parts[:4]
		}
		args := make([]any, 4)
		for i, part := range head {
			args[len(head)-1-i] = part
		}
		col = exp.NewColumn(args[0], args[1], args[2], args[3])
		if len(parts) > 4 {
			dotArgs := []*exp.Expression{col}
			for _, field := range parts[4:] {
				dotArgs = append(dotArgs, exp.ToIdentifierExpr(field, nil, true))
			}
			col = exp.DotBuild(dotArgs...)
		}
	} else {
		// This branch will be reached if a function or array is wrapped in a `Table`
		col = lastPart
	}

	if alias := table.GetExpr("alias"); alias != nil {
		// exp.alias_(col, alias.this, copy=copyParts)
		col = aliasExprBuild(col, exp.ToIdentifierExpr(alias.This(), nil, true))
	}

	return col
}

// aliasExprBuild mirrors exp.alias_(expression, alias) with table=False.
func aliasExprBuild(expression, alias *exp.Expression) *exp.Expression {
	if kindHasArg(expression.Kind(), "alias") && expression.Kind() != exp.Window {
		expression.Set("alias", alias)
		return expression
	}
	return exp.New(exp.Alias, "this", expression, "alias", alias)
}

// normalizeIdentifiersLocal is a minimal local port of
// optimizer.normalize_identifiers used by _implicit_unnests_to_explicit
// (the optimizer package is not ported yet; see report).
func (p *Parser) normalizeIdentifiersLocal(expression *exp.Expression) *exp.Expression {
	expression.BFS(func(n *exp.Expression) bool {
		return truthy(n.MetaGet("case_sensitive"))
	}, func(n *exp.Expression) bool {
		if !truthy(n.MetaGet("case_sensitive")) && n.Is(exp.Identifier) {
			p.normalizeIdentifierNode(n)
		}
		return true
	})
	return expression
}

func (p *Parser) normalizeIdentifierNode(ident *exp.Expression) {
	strategy := p.flags.NormalizationStrategy

	if p.DialectName == "bigquery" && strategy == "CASE_INSENSITIVE" {
		parent := ident.Parent()
		for parent.Is(exp.Dot) {
			parent = parent.Parent()
		}

		// In BigQuery, CTEs are case-insensitive, but UDF and table names are
		// case-sensitive by default (qualified tables are assumed to be tables).
		caseSensitive := parent.Is(exp.UserDefinedFunction) ||
			(parent.Is(exp.Table) && parent.Text("db") != "" &&
				(truthy(parent.MetaGet("quoted_table")) || !truthy(parent.MetaGet("maybe_column")))) ||
			truthy(ident.MetaGet("is_table"))
		if !caseSensitive {
			ident.Set("this", strings.ToLower(ident.GetString("this")))
		}
		return
	}

	if strategy == "CASE_SENSITIVE" {
		return
	}
	if ident.GetBool("quoted") && strategy != "CASE_INSENSITIVE" && strategy != "CASE_INSENSITIVE_UPPERCASE" {
		return
	}
	if strategy == "UPPERCASE" || strategy == "CASE_INSENSITIVE_UPPERCASE" {
		ident.Set("this", strings.ToUpper(ident.GetString("this")))
	} else {
		ident.Set("this", strings.ToLower(ident.GetString("this")))
	}
}
