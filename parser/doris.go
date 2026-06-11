// Port of sqlglot/parsers/doris.py (DorisParser, extending MySQLParser). Only
// functions are ported; all class-level data lives in the generated settings.

package parser

import (
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// _build_date_trunc — accept both DATE_TRUNC(datetime, unit) and
// DATE_TRUNC(unit, datetime).
func dorisBuildDateTrunc(p *Parser, args []any) *exp.Expression {
	a0, a1 := asExpr(seqGetA(args, 0)), asExpr(seqGetA(args, 1))

	isUnitLike := func(e *exp.Expression) bool {
		if !(e.IsExactly(exp.Literal) && e.IsString()) {
			return false
		}
		return !strings.ContainsAny(e.GetString("this"), "0123456789")
	}

	// Determine which argument is the unit
	unit, this := a1, a0
	if isUnitLike(a0) {
		unit, this = a0, a1
	}

	return exp.New(exp.TimestampTrunc, "this", anyOrNil(this), "unit", anyOrNil(unit))
}

func init() {
	RegisterDialectExtending("doris", "mysql", &Overrides{
		Functions: map[string]func(p *Parser, args []any) *exp.Expression{
			"ADDDATE":    buildDateDeltaWithInterval(exp.DateAdd, "DAY"),
			"DATE_ADD":   buildDateDeltaWithInterval(exp.DateAdd, "DAY"),
			"DATE_SUB":   buildDateDeltaWithInterval(exp.DateSub, "DAY"),
			"DATE_TRUNC": dorisBuildDateTrunc,
			"SUBDATE":    buildDateDeltaWithInterval(exp.DateSub, "DAY"),
		},

		PropertyParsers: map[string]func(p *Parser) any{
			"PROPERTIES": func(p *Parser) any { return p.parseWrappedProperties() },
			"UNIQUE": func(p *Parser) any {
				return anyOrNil(p.parseCompositeKeyProperty(exp.UniqueKeyProperty))
			},
			// Plain KEY without UNIQUE/DUPLICATE/AGGREGATE prefixes should be
			// treated as UniqueKeyProperty with unique=False
			"KEY": func(p *Parser) any {
				return anyOrNil(p.parseCompositeKeyProperty(exp.UniqueKeyProperty))
			},
			"BUILD":   func(p *Parser) any { return anyOrNil(p.dorisParseBuildProperty()) },
			"REFRESH": func(p *Parser) any { return anyOrNil(p.dorisParseRefreshProperty()) },
			// _parse_partition_property
			"PARTITION BY": func(p *Parser) any { return p.dorisParsePartitionProperty() },
		},

		// _parse_partition_range_value
		ParsePartitionRangeValue: func(p *Parser) *exp.Expression {
			expr := p.mysqlParsePartitionRangeValue() // super()

			if expr.Is(exp.Partition) {
				return expr
			}

			p.matchTextSeq("VALUES")
			name := expr

			// Doris-specific bracket syntax: VALUES [(...), (...))
			p.match(tokens.L_BRACKET)
			values := p.parseCSVAny(func(pp *Parser) any {
				return exp.ToList(pp.parseWrappedCSV((*Parser).parseExpression, tokens.COMMA, false))
			})

			p.match(tokens.R_BRACKET)
			p.match(tokens.R_PAREN)

			partRange := p.expr(exp.New(exp.PartitionRange, "this", anyOrNil(name), "expressions", values))
			return p.expr(exp.New(exp.Partition, "expressions", []any{partRange}))
		},
	})
}

// _parse_partition_property
func (p *Parser) dorisParsePartitionProperty() any {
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
	if p.matchTextSeqNA("FROM") {
		createExpressions = exp.ToList(p.parseCSV((*Parser).dorisParsePartitioningGranularityDynamic))
	}

	p.matchRParen()

	return p.expr(exp.New(exp.PartitionByRangeProperty,
		"partition_expressions", expr,
		"create_expressions", createExpressions,
	))
}

// _parse_partitioning_granularity_dynamic
func (p *Parser) dorisParsePartitioningGranularityDynamic() *exp.Expression {
	p.matchTextSeq("FROM")
	start := p.parseWrapped((*Parser).parseString, false)
	p.matchTextSeq("TO")
	end := p.parseWrapped((*Parser).parseString, false)
	p.matchTextSeq("INTERVAL")
	number := p.parseNumber()
	unit := p.parseVar(true, nil, false)
	every := p.expr(exp.New(exp.Interval, "this", anyOrNil(number), "unit", anyOrNil(unit)))
	return p.expr(exp.New(exp.PartitionByRangePropertyDynamic,
		"start", anyOrNil(start), "end", anyOrNil(end), "every", every))
}

// _parse_build_property
func (p *Parser) dorisParseBuildProperty() *exp.Expression {
	return p.expr(exp.New(exp.BuildProperty, "this", anyOrNil(p.parseVar(false, nil, true))))
}

// _parse_refresh_property
func (p *Parser) dorisParseRefreshProperty() *exp.Expression {
	method := p.parseVar(false, nil, true)

	p.match(tokens.ON)

	var kind any
	if p.matchTexts(map[string]bool{"MANUAL": true, "COMMIT": true, "SCHEDULE": true}) {
		kind = strings.ToUpper(p.prev.Text)
	}
	var every, unit, starts *exp.Expression
	if p.matchTextSeq("EVERY") {
		every = p.parseNumber()
	}
	if every != nil {
		unit = p.parseVar(true, nil, false)
	}
	if p.matchTextSeq("STARTS") {
		starts = p.parseString()
	}

	return p.expr(exp.New(exp.RefreshTriggerProperty,
		"method", anyOrNil(method),
		"kind", kind,
		"every", anyOrNil(every),
		"unit", anyOrNil(unit),
		"starts", anyOrNil(starts),
	))
}
