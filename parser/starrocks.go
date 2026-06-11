// Port of sqlglot/parsers/starrocks.py (StarRocksParser, extending
// MySQLParser). Only functions are ported; all class-level data lives in the
// generated settings.

package parser

import (
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

func init() {
	RegisterDialectExtending("starrocks", "mysql", &Overrides{
		Functions: map[string]func(p *Parser, args []any) *exp.Expression{
			"ADDDATE":    buildDateDeltaWithInterval(exp.DateAdd, "DAY"),
			"DATE_ADD":   buildDateDeltaWithInterval(exp.DateAdd, "DAY"),
			"DATE_SUB":   buildDateDeltaWithInterval(exp.DateSub, "DAY"),
			"SUBDATE":    buildDateDeltaWithInterval(exp.DateSub, "DAY"),
			"DATE_TRUNC": buildTimestampTrunc,
			"DATEDIFF": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.DateDiff,
					"this", seqGetA(args, 0),
					"expression", seqGetA(args, 1),
					"unit", literalString("DAY"),
				)
			},
			"DATE_DIFF": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.DateDiff,
					"this", seqGetA(args, 1),
					"expression", seqGetA(args, 2),
					"unit", seqGetA(args, 0),
				)
			},
		},

		PropertyParsers: map[string]func(p *Parser) any{
			"PROPERTIES": func(p *Parser) any { return p.parseWrappedProperties() },
			"UNIQUE": func(p *Parser) any {
				return anyOrNil(p.parseCompositeKeyProperty(exp.UniqueKeyProperty))
			},
			"ROLLUP":  func(p *Parser) any { return anyOrNil(p.starrocksParseRollupProperty()) },
			"REFRESH": func(p *Parser) any { return anyOrNil(p.starrocksParseRefreshProperty()) },
			// _parse_partition_property
			"PARTITION BY": func(p *Parser) any { return p.starrocksParsePartitionProperty() },
		},

		// _parse_create — Starrocks' primary key is defined outside of the
		// schema, so we need to move it there
		// https://docs.starrocks.io/docs/table_design/table_types/primary_key_table/#usage
		ParseCreate: func(p *Parser) *exp.Expression {
			create := p.parseCreateBase()

			if create.Is(exp.Create) && create.This().Is(exp.Schema) {
				props := create.GetExpr("properties")
				if props != nil {
					primaryKey := props.Find(exp.PrimaryKey)
					if primaryKey != nil {
						create.This().Append("expressions", primaryKey.Pop())
					}
				}
			}

			return create
		},

		// _parse_unnest
		ParseUnnest: func(p *Parser, withAlias bool) *exp.Expression {
			unnest := p.parseUnnestBase(withAlias)

			if unnest != nil {
				alias := unnest.GetExpr("alias")

				if alias == nil {
					// Starrocks defaults to naming the table alias as "unnest"
					alias = p.expr(exp.New(exp.TableAlias,
						"this", exp.ToIdentifier("unnest", nil),
						"columns", []any{exp.ToIdentifier("unnest", nil)},
					))
					unnest.Set("alias", alias)
				} else if len(alias.GetList("columns")) == 0 {
					// Starrocks defaults to naming the UNNEST column as
					// "unnest" if it's not otherwise specified
					alias.Set("columns", []any{exp.ToIdentifier("unnest", nil)})
				}
			}

			return unnest
		},

		// _parse_partitioned_by
		ParsePartitionedBy: func(p *Parser) *exp.Expression {
			return p.expr(exp.New(exp.PartitionedByProperty,
				"this", exp.New(exp.Schema,
					"expressions", exp.ToList(p.parseWrappedCSV((*Parser).parseAssignment, tokens.COMMA, true)),
				),
			))
		},
	})
}

// _parse_rollup_property — ROLLUP (rollup_name (col1, col2) [FROM from_index]
// [PROPERTIES (...)], ...)
func (p *Parser) starrocksParseRollupProperty() *exp.Expression {
	parseRollupIndex := func(pp *Parser) *exp.Expression {
		this := pp.parseIdVar(false, nil)
		expressions := pp.parseWrappedIdVars(false)
		var fromIndex *exp.Expression
		if pp.matchTextSeq("FROM") {
			fromIndex = pp.parseIdVar(false, nil)
		}
		var properties *exp.Expression
		if pp.matchTextSeq("PROPERTIES") {
			properties = pp.expr(exp.New(exp.Properties, "expressions", pp.parseWrappedProperties()))
		}
		return pp.expr(exp.New(exp.RollupIndex,
			"this", anyOrNil(this),
			"expressions", exp.ToList(expressions),
			"from_index", anyOrNil(fromIndex),
			"properties", anyOrNil(properties),
		))
	}

	return p.expr(exp.New(exp.RollupProperty,
		"expressions", exp.ToList(p.parseWrappedCSV(parseRollupIndex, tokens.COMMA, false))))
}

// _parse_partition_property
func (p *Parser) starrocksParsePartitionProperty() any {
	expr := p.mysqlParsePartitionProperty() // super()

	if !truthy(expr) {
		return anyOrNil(p.parsePartitionedBy())
	}

	if e, ok := expr.(*exp.Expression); ok {
		// isinstance(expr, exp.Property)
		return e
	}

	p.matchLParen()

	var createExpressions []any
	if p.matchTextSeqNA("START") {
		createExpressions = exp.ToList(p.parseCSV((*Parser).starrocksParsePartitioningGranularityDynamic))
	}

	p.matchRParen()

	return p.expr(exp.New(exp.PartitionByRangeProperty,
		"partition_expressions", expr,
		"create_expressions", createExpressions,
	))
}

// _parse_partitioning_granularity_dynamic
func (p *Parser) starrocksParsePartitioningGranularityDynamic() *exp.Expression {
	p.matchTextSeq("START")
	start := p.parseWrapped((*Parser).parseString, false)
	p.matchTextSeq("END")
	end := p.parseWrapped((*Parser).parseString, false)
	p.matchTextSeq("EVERY")
	every := p.parseWrapped(func(pp *Parser) *exp.Expression {
		if interval := pp.parseInterval(true); interval != nil {
			return interval
		}
		return pp.parseNumber()
	}, false)
	return p.expr(exp.New(exp.PartitionByRangePropertyDynamic,
		"start", anyOrNil(start), "end", anyOrNil(end), "every", anyOrNil(every)))
}

// _parse_refresh_property — REFRESH [DEFERRED | IMMEDIATE]
// [ASYNC | ASYNC [START (<start_time>)] EVERY (INTERVAL <refresh_interval>) | MANUAL]
func (p *Parser) starrocksParseRefreshProperty() *exp.Expression {
	var method any
	if p.matchTexts(map[string]bool{"DEFERRED": true, "IMMEDIATE": true}) {
		method = strings.ToUpper(p.prev.Text)
	}
	var kind any
	if p.matchTexts(map[string]bool{"ASYNC": true, "MANUAL": true}) {
		kind = strings.ToUpper(p.prev.Text)
	}
	var start *exp.Expression
	if p.matchTextSeq("START") {
		start = p.parseWrapped((*Parser).parseString, false)
	}

	var every, unit *exp.Expression
	if p.matchTextSeq("EVERY") {
		p.matchLParen()
		p.matchTextSeq("INTERVAL")
		every = p.parseNumber()
		unit = p.parseVar(true, nil, false)
		p.matchRParen()
	}

	return p.expr(exp.New(exp.RefreshTriggerProperty,
		"method", method,
		"kind", kind,
		"starts", anyOrNil(start),
		"every", anyOrNil(every),
		"unit", anyOrNil(unit),
	))
}
