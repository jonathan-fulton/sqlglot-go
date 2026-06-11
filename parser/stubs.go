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

// _parse_select(nested=False, table=False, parse_subquery_alias=True,
// parse_set_operation=True, consume_pipe=True, from_=None) — fromArg is the
// trailing from_ kwarg (usually nil).
func (p *Parser) parseSelect(nested, table, parseSubqueryAlias, parseSetOperation bool) *exp.Expression {
	return notPorted("parseSelect")
}

// _parse_query_modifiers(this)
func (p *Parser) parseQueryModifiers(this *exp.Expression) *exp.Expression {
	return notPorted("parseQueryModifiers")
}

// _parse_set_operations(this)
func (p *Parser) parseSetOperations(this *exp.Expression) *exp.Expression {
	return notPorted("parseSetOperations")
}

// _parse_with(skip_with_token=False)
func (p *Parser) parseWith(skipWithToken bool) *exp.Expression { return notPorted("parseWith") }

// _parse_cte
func (p *Parser) parseCTE() *exp.Expression { return notPorted("parseCTE") }

// _parse_table(schema=False, joins=False, alias_tokens=None, parse_bracket=False,
// is_db_reference=False, parse_partition=False, consume_pipe=False)
func (p *Parser) parseTable(schema, joins bool, aliasTokens map[tokens.TokenType]bool, parseBracket, isDBReference, parsePartition, consumePipe bool) *exp.Expression {
	return notPorted("parseTable")
}

// _parse_table_parts(schema=False, is_db_reference=False, wildcard=False, fast=False)
func (p *Parser) parseTableParts(schema, isDBReference, wildcard, fast bool) *exp.Expression {
	return notPorted("parseTableParts")
}

// _parse_table_alias(alias_tokens=None)
func (p *Parser) parseTableAlias(aliasTokens map[tokens.TokenType]bool) *exp.Expression {
	return notPorted("parseTableAlias")
}

// _parse_subquery(this, parse_alias=True)
func (p *Parser) parseSubquery(this *exp.Expression, parseAlias bool) *exp.Expression {
	return notPorted("parseSubquery")
}

// _parse_join(skip_join_token=False, parse_bracket=False, alias_tokens=None)
func (p *Parser) parseJoin(skipJoinToken, parseBracket bool, aliasTokens map[tokens.TokenType]bool) *exp.Expression {
	return notPorted("parseJoin")
}

// _parse_unnest(with_alias=True)
func (p *Parser) parseUnnest(withAlias bool) *exp.Expression { return notPorted("parseUnnest") }

// _parse_where(skip_where_token=False)
func (p *Parser) parseWhere(skipWhereToken bool) *exp.Expression { return notPorted("parseWhere") }

// _parse_group(skip_group_by_token=False)
func (p *Parser) parseGroup(skipGroupByToken bool) *exp.Expression { return notPorted("parseGroup") }

// _parse_order(this=None, skip_order_token=False)
func (p *Parser) parseOrder(this *exp.Expression, skipOrderToken bool) *exp.Expression {
	return notPorted("parseOrder")
}

// _parse_limit(this=None, top=False, skip_limit_token=False)
func (p *Parser) parseLimit(this *exp.Expression, top, skipLimitToken bool) *exp.Expression {
	return notPorted("parseLimit")
}

// _parse_offset(this=None)
func (p *Parser) parseOffset(this *exp.Expression) *exp.Expression { return notPorted("parseOffset") }

// _parse_pivot
func (p *Parser) parsePivot() *exp.Expression { return notPorted("parsePivot") }

// _parse_values / _parse_derived_table_values
func (p *Parser) parseDerivedTableValues() *exp.Expression {
	return notPorted("parseDerivedTableValues")
}

// _parse_pipe_syntax_query(query)
func (p *Parser) parsePipeSyntaxQuery(query *exp.Expression) *exp.Expression {
	return notPorted("parsePipeSyntaxQuery")
}

// _parse_partition
func (p *Parser) parsePartition() *exp.Expression { return notPorted("parsePartition") }

// _parse_version (FOR SYSTEM_TIME / VERSION AS OF)
func (p *Parser) parseVersion() *exp.Expression { return notPorted("parseVersion") }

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
