// Port of sqlglot/parsers/risingwave.py (RisingWaveParser overrides). Only
// functions/lambdas are ported; all class-level data lives in the generated
// settings tables.

package parser

import (
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// _parse_include_property
func risingwaveParseIncludeProperty(p *Parser) any {
	var header *exp.Expression
	var coldef *exp.Expression

	this := p.parseVarOrString(false)

	if !p.match(tokens.ALIAS) {
		header = p.parseField(false, nil, false)
		if header != nil {
			coldef = p.expr(exp.New(exp.ColumnDef, "this", header, "kind", anyOrNil(p.parseTypes(false, false, true, false))))
		}
	}

	p.match(tokens.ALIAS)
	alias := p.parseIdVar(true, p.settings.AliasTokens)

	return p.expr(exp.New(exp.IncludeProperty,
		"this", anyOrNil(this),
		"alias", anyOrNil(alias),
		"column_def", anyOrNil(coldef),
	))
}

// _parse_encode_property
func risingwaveParseEncodeProperty(p *Parser, key any) any {
	p.matchTextSeq("ENCODE")
	this := p.parseVarOrString(false)

	var properties any
	if p.matchNA(tokens.L_PAREN) {
		properties = p.expr(exp.New(exp.Properties, "expressions", p.parseWrappedProperties()))
	}

	return p.expr(exp.New(exp.EncodeProperty, "this", anyOrNil(this), "properties", properties, "key", key))
}

func init() {
	RegisterDialectExtending("risingwave", "postgres", &Overrides{
		// PROPERTY_PARSERS
		PropertyParsers: map[string]func(p *Parser) any{
			"ENCODE":  func(p *Parser) any { return risingwaveParseEncodeProperty(p, nil) },
			"INCLUDE": risingwaveParseIncludeProperty,
			"KEY":     func(p *Parser) any { return risingwaveParseEncodeProperty(p, true) },
		},

		// CONSTRAINT_PARSERS
		ConstraintParsers: map[string]func(p *Parser) *exp.Expression{
			"WATERMARK": func(p *Parser) *exp.Expression {
				var this any = false
				if p.match(tokens.FOR) {
					this = anyOrNil(p.parseColumn())
				}
				var expression any = false
				if p.match(tokens.ALIAS) {
					expression = anyOrNil(p.parseDisjunction())
				}
				return p.expr(exp.New(exp.WatermarkColumnConstraint, "this", this, "expression", expression))
			},
		},

		// _parse_table_hints: there is no hint in risingwave. Do nothing here
		// to avoid WITH keywords conflict in CREATE SINK statement.
		ParseTableHints: func(p *Parser) []*exp.Expression {
			return nil
		},
	})
}
