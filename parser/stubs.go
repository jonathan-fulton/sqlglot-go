package parser

// Cross-family method stubs with FROZEN signatures. Implement each in your
// assigned family file with exactly this signature and delete the stub here.
// Parameters mirror the Python defaults noted in the comments; every call
// site passes all values explicitly.

import (
	"github.com/jonathanfulton/sqlglot-go/exp"
	"github.com/jonathanfulton/sqlglot-go/tokens"
)

func notPorted(name string) *exp.Expression {
	raiseParseError(&ParseError{Message: "not ported: " + name})
	return nil
}

// ---- queries family (parser/query.go) ----

// ---- DDL family (parser/ddl.go) ----

// _parse_create
func (p *Parser) parseCreate() *exp.Expression { return notPorted("parseCreate") }

// _parse_drop(exists=False)
func (p *Parser) parseDrop(exists bool) *exp.Expression { return notPorted("parseDrop") }

// _parse_alter
func (p *Parser) parseAlter() *exp.Expression { return notPorted("parseAlter") }

// _parse_properties(before=None) — beforeSet/beforeVal encode None/True/False
func (p *Parser) parseProperties(before *bool) *exp.Expression {
	return notPorted("parseProperties")
}

// _parse_property
func (p *Parser) parseProperty() *exp.Expression { return notPorted("parseProperty") }

// _parse_schema(this=None)
func (p *Parser) parseSchema(this *exp.Expression) *exp.Expression { return notPorted("parseSchema") }

// _parse_field_def
func (p *Parser) parseFieldDef() *exp.Expression { return notPorted("parseFieldDef") }

// _parse_column_def(this, computed_column=True)
func (p *Parser) parseColumnDef(this *exp.Expression, computedColumn bool) *exp.Expression {
	return notPorted("parseColumnDef")
}

// _parse_constraint
func (p *Parser) parseConstraint() *exp.Expression { return notPorted("parseConstraint") }

// _parse_unnamed_constraints
func (p *Parser) parseUnnamedConstraints() []*exp.Expression {
	notPorted("parseUnnamedConstraints")
	return nil
}

// _parse_foreign_key
func (p *Parser) parseForeignKey() *exp.Expression { return notPorted("parseForeignKey") }

// _parse_primary_key(wrapped_optional=False, in_props=False, named_primary_key=False)
func (p *Parser) parsePrimaryKey(wrappedOptional, inProps, namedPrimaryKey bool) *exp.Expression {
	return notPorted("parsePrimaryKey")
}

// seqGet mirrors helper.seq_get.
func seqGet(list []*exp.Expression, i int) *exp.Expression {
	if i >= 0 && i < len(list) {
		return list[i]
	}
	return nil
}
