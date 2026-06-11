// Port of sqlglot/parsers/prql.py (PRQLParser overrides). PRQL is a
// read-only non-SQL language: its parser overrides _parse_statement to build
// SQL expression trees from PRQL pipelines. Only functions/lambdas are
// ported; all class-level data lives in the generated settings tables.

package parser

import (
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// _select_all
func prqlSelectAll(table *exp.Expression) *exp.Expression {
	if table == nil {
		return nil
	}
	// exp.select("*").from_(table)
	sel := exp.New(exp.Select, "expressions", []any{exp.New(exp.Star)})
	sel.Set("from_", exp.New(exp.From, "this", table))
	return sel
}

// prqlWrapConnector mirrors expressions._wrap(expression, Connector).
func prqlWrapConnector(e *exp.Expression) *exp.Expression {
	if e.Is(exp.Connector) {
		return exp.New(exp.Paren, "this", e)
	}
	return e
}

// TRANSFORM_PARSERS
var prqlTransformParsers = map[string]func(p *Parser, query *exp.Expression) *exp.Expression{
	"DERIVE": func(p *Parser, query *exp.Expression) *exp.Expression {
		return prqlParseSelection(p, query, nil, true)
	},
	"SELECT": func(p *Parser, query *exp.Expression) *exp.Expression {
		return prqlParseSelection(p, query, nil, false)
	},
	"TAKE": func(p *Parser, query *exp.Expression) *exp.Expression {
		return prqlParseTake(p, query)
	},
	"FILTER": func(p *Parser, query *exp.Expression) *exp.Expression {
		// query.where(self._parse_disjunction())
		return prqlWhere(p, query, p.parseDisjunction())
	},
	"APPEND": func(p *Parser, query *exp.Expression) *exp.Expression {
		// query.union(_select_all(self._parse_table()), distinct=False)
		return exp.New(exp.Union, "this", query,
			"expression", prqlSelectAll(prqlParseTablePart(p)), "distinct", false)
	},
	"REMOVE": func(p *Parser, query *exp.Expression) *exp.Expression {
		return exp.New(exp.Except, "this", query,
			"expression", prqlSelectAll(prqlParseTablePart(p)), "distinct", false)
	},
	"INTERSECT": func(p *Parser, query *exp.Expression) *exp.Expression {
		return exp.New(exp.Intersect, "this", query,
			"expression", prqlSelectAll(prqlParseTablePart(p)), "distinct", false)
	},
	"SORT": func(p *Parser, query *exp.Expression) *exp.Expression {
		return prqlParseOrderBy(p, query)
	},
	"AGGREGATE": func(p *Parser, query *exp.Expression) *exp.Expression {
		return prqlParseSelection(p, query, func() *exp.Expression { return prqlParseAggregate(p) }, false)
	},
}

var prqlTransformKeys = func() map[string]bool {
	keys := make(map[string]bool, len(prqlTransformParsers))
	for k := range prqlTransformParsers {
		keys[k] = true
	}
	return keys
}()

// prqlParseTablePart routes self._parse_table() through the dialect override.
func prqlParseTablePart(p *Parser) *exp.Expression {
	return p.parseTable(false, false, nil, false, false, false, false)
}

// _parse_query
func prqlParseQuery(p *Parser) *exp.Expression {
	from := p.parseFrom(false, false, false)

	if from == nil {
		return nil
	}

	// exp.select("*").from_(from_, copy=False)
	query := exp.New(exp.Select, "expressions", []any{exp.New(exp.Star)})
	query.Set("from_", from)

	for p.matchTexts(prqlTransformKeys) {
		query = prqlTransformParsers[strings.ToUpper(p.prev.Text)](p, query)
	}

	return query
}

// _parse_selection
func prqlParseSelection(p *Parser, query *exp.Expression, parseMethod func() *exp.Expression, appendSelects bool) *exp.Expression {
	if parseMethod == nil {
		parseMethod = func() *exp.Expression { return p.parseExpression() }
	}

	var selects []*exp.Expression
	if p.match(tokens.L_BRACE) {
		selects = p.parseCSV(func(pp *Parser) *exp.Expression { return parseMethod() })

		if !p.matchExpr(tokens.R_BRACE, query) {
			p.raiseError("Expecting }", nil)
		}
	} else {
		if expression := parseMethod(); expression != nil {
			selects = []*exp.Expression{expression}
		}
	}

	projections := map[string]*exp.Expression{}
	for _, sel := range query.Expressions() {
		value := sel
		if sel.Is(exp.Alias) {
			value = sel.This()
		}
		projections[sel.AliasOrName()] = value
	}

	resolved := make([]any, 0, len(selects))
	for _, sel := range selects {
		resolved = append(resolved, sel.Transform(func(n *exp.Expression) *exp.Expression {
			// _resolve_projection
			if n.Is(exp.Column) {
				if projection, ok := projections[n.Name()]; ok {
					return projection.Copy()
				}
			}
			return n
		}, false))
	}

	// query.select(*resolved, append=append, copy=False)
	if appendSelects {
		query.Set("expressions", append(query.GetList("expressions"), resolved...))
	} else {
		query.Set("expressions", resolved)
	}
	return query
}

// _parse_take
func prqlParseTake(p *Parser, query *exp.Expression) *exp.Expression {
	num := p.parseNumber() // TODO: TAKE for ranges a..b
	if num == nil {
		return nil
	}
	// query.limit(num)
	query.Set("limit", p.expr(exp.New(exp.Limit, "expression", num)))
	return query
}

// Select.where(condition, append=True): and_ the new condition with the
// existing one, wrapping Connector operands in parens.
func prqlWhere(p *Parser, query, condition *exp.Expression) *exp.Expression {
	if condition == nil {
		return query
	}
	this := condition
	if where := query.GetExpr("where"); where != nil {
		this = exp.New(exp.And,
			"this", prqlWrapConnector(where.This()),
			"expression", prqlWrapConnector(condition),
		)
	}
	query.Set("where", p.expr(exp.New(exp.Where, "this", this)))
	return query
}

// _parse_order_by
func prqlParseOrderBy(p *Parser, query *exp.Expression) *exp.Expression {
	lBrace := p.match(tokens.L_BRACE)
	expressions := p.parseCSV(func(pp *Parser) *exp.Expression { return pp.parseOrdered(nil) })
	if lBrace && !p.match(tokens.R_BRACE) {
		p.raiseError("Expecting }", nil)
	}

	// query.order_by(self.expression(exp.Order, expressions=expressions))
	parsed := exp.ToList(expressions)
	if order := query.GetExpr("order"); order != nil {
		parsed = append(order.GetList("expressions"), parsed...)
	}
	query.Set("order", p.expr(exp.New(exp.Order, "expressions", parsed)))
	return query
}

// _parse_aggregate
func prqlParseAggregate(p *Parser) *exp.Expression {
	// TokenType.ALIAS is the "=" single token in the PRQL tokenizer.
	var alias *exp.Expression
	if p.next.Type == tokens.ALIAS {
		alias = p.parseIdVar(true, nil)
		p.match(tokens.ALIAS)
	}

	name := strings.ToUpper(p.curr.Text)
	kind, isKind := p.settings.FunctionKinds[name]
	isCustom := p.settings.CustomFunctions[name]

	var fn *exp.Expression
	if isKind || isCustom {
		p.advance(1)
		args := []any{anyOrNil(p.parseColumn())}
		if isCustom {
			fn = p.customFunctionBuilder(name, args)
		} else {
			fn = exp.FromArgList(kind, args)
		}
	} else {
		p.raiseError("Unsupported aggregation function "+name, nil)
	}

	if alias != nil {
		return p.expr(exp.New(exp.Alias, "this", fn, "alias", alias))
	}
	return fn
}

func init() {
	RegisterDialect("prql", &Overrides{
		// FUNCTIONS (AVERAGE resolves through the generated FunctionKinds table)
		Functions: map[string]func(p *Parser, args []any) *exp.Expression{
			"SUM": func(p *Parser, args []any) *exp.Expression {
				// exp.func("COALESCE", exp.Sum(this=seq_get(args, 0)), 0)
				return buildCoalesce([]any{
					exp.New(exp.Sum, "this", seqGetA(args, 0)),
					literalNumber("0"),
				})
			},
		},

		// _parse_equality
		ParseEquality: func(p *Parser) *exp.Expression {
			eq := p.parseComparison()
			for {
				kind, ok := p.matchKindTable(p.settings.Equality)
				if !ok {
					break
				}
				comments := p.prevComments
				eq = p.expression(
					exp.New(kind, "this", eq, "expression", p.parseComparison()),
					nil,
					comments,
				)
			}
			if !eq.Is(exp.EQ, exp.NEQ) {
				return eq
			}

			// https://prql-lang.org/book/reference/spec/null.html
			if eq.Expr().Is(exp.Null) {
				isExp := exp.New(exp.Is, "this", eq.This(), "expression", eq.Expr())
				if eq.Is(exp.EQ) {
					return isExp
				}
				return exp.New(exp.Not, "this", isExp)
			}
			if eq.This().Is(exp.Null) {
				isExp := exp.New(exp.Is, "this", eq.Expr(), "expression", eq.This())
				if eq.Is(exp.EQ) {
					return isExp
				}
				return exp.New(exp.Not, "this", isExp)
			}
			return eq
		},

		// _parse_statement
		ParseStatement: func(p *Parser) *exp.Expression {
			expression := p.parseExpression()
			if expression == nil {
				expression = prqlParseQuery(p)
			}
			return expression
		},

		// _parse_ordered
		ParseOrdered: func(p *Parser, parseMethod func() *exp.Expression) *exp.Expression {
			p.match(tokens.PLUS)
			desc := p.match(tokens.DASH)
			term := p.parseOrderedBase(parseMethod)
			if term != nil && desc {
				term.Set("desc", true)
				term.Set("nulls_first", false)
			}
			return term
		},

		// _parse_expression
		ParseExpression: func(p *Parser) *exp.Expression {
			if p.next.Type == tokens.ALIAS {
				alias := p.parseIdVar(true, nil)
				p.match(tokens.ALIAS)
				return p.expr(exp.New(exp.Alias, "this", p.parseAssignment(), "alias", alias))
			}
			return p.parseAssignment()
		},

		// _parse_table
		ParseTable: func(p *Parser, schema, joins bool, aliasTokens map[tokens.TokenType]bool, parseBracket, isDBReference, parsePartition, consumePipe bool) *exp.Expression {
			return p.parseTableParts(false, false, false, false)
		},

		// _parse_from
		ParseFrom: func(p *Parser, joins, skipFromToken, consumePipe bool) *exp.Expression {
			if !skipFromToken && !p.match(tokens.FROM) {
				return nil
			}

			comments := p.prevComments
			return p.expression(
				exp.New(exp.From, "this", p.parseTable(false, joins, nil, false, false, false, false)),
				nil,
				comments,
			)
		},
	})
}
