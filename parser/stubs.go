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

// ---- expressions family (parser/expressions.go) ----

// _parse_expression
func (p *Parser) parseExpression() *exp.Expression { return notPorted("parseExpression") }

// _parse_assignment
func (p *Parser) parseAssignment() *exp.Expression { return notPorted("parseAssignment") }

// _parse_disjunction
func (p *Parser) parseDisjunction() *exp.Expression { return notPorted("parseDisjunction") }

// _parse_conjunction
func (p *Parser) parseConjunction() *exp.Expression { return notPorted("parseConjunction") }

// _parse_equality
func (p *Parser) parseEquality() *exp.Expression { return notPorted("parseEquality") }

// _parse_comparison
func (p *Parser) parseComparison() *exp.Expression { return notPorted("parseComparison") }

// _parse_range(this=None)
func (p *Parser) parseRange(this *exp.Expression) *exp.Expression { return notPorted("parseRange") }

// _parse_bitwise
func (p *Parser) parseBitwise() *exp.Expression { return notPorted("parseBitwise") }

// _parse_term
func (p *Parser) parseTerm() *exp.Expression { return notPorted("parseTerm") }

// _parse_factor
func (p *Parser) parseFactor() *exp.Expression { return notPorted("parseFactor") }

// _parse_unary
func (p *Parser) parseUnary() *exp.Expression { return notPorted("parseUnary") }

// _parse_type(parse_interval=True, fallback_to_identifier=False)
func (p *Parser) parseType(parseInterval, fallbackToIdentifier bool) *exp.Expression {
	return notPorted("parseType")
}

// _parse_types(check_func=False, schema=False, allow_identifiers=True, with_collation=False)
func (p *Parser) parseTypes(checkFunc, schema, allowIdentifiers, withCollation bool) *exp.Expression {
	return notPorted("parseTypes")
}

// _parse_primary
func (p *Parser) parsePrimary() *exp.Expression { return notPorted("parsePrimary") }

// _parse_column
func (p *Parser) parseColumn() *exp.Expression { return notPorted("parseColumn") }

// _parse_column_reference
func (p *Parser) parseColumnReference() *exp.Expression { return notPorted("parseColumnReference") }

// _parse_column_ops(this)
func (p *Parser) parseColumnOps(this *exp.Expression) *exp.Expression {
	return notPorted("parseColumnOps")
}

// _parse_field(any_token=False, tokens=None, anonymous_func=False)
func (p *Parser) parseField(anyToken bool, tokenSet map[tokens.TokenType]bool, anonymousFunc bool) *exp.Expression {
	return notPorted("parseField")
}

// _parse_function(functions=None, anonymous=False, optional_parens=True, any_token=False)
func (p *Parser) parseFunction(anonymous, optionalParens, anyToken bool) *exp.Expression {
	return notPorted("parseFunction")
}

// _parse_lambda(alias=False)
func (p *Parser) parseLambda(alias bool) *exp.Expression { return notPorted("parseLambda") }

// _parse_bracket(this=None)
func (p *Parser) parseBracket(this *exp.Expression) *exp.Expression {
	return notPorted("parseBracket")
}

// _parse_between(this)
func (p *Parser) parseBetween(this *exp.Expression) *exp.Expression {
	return notPorted("parseBetween")
}

// _parse_in(this, alias=False)
func (p *Parser) parseIn(this *exp.Expression, alias bool) *exp.Expression {
	return notPorted("parseIn")
}

// _parse_is(this)
func (p *Parser) parseIs(this *exp.Expression) *exp.Expression { return notPorted("parseIs") }

// _parse_interval(require_interval=True)  [signature uses match semantics]
func (p *Parser) parseInterval(requireInterval bool) *exp.Expression {
	return notPorted("parseInterval")
}

// _parse_star_ops
func (p *Parser) parseStarOps() *exp.Expression { return notPorted("parseStarOps") }

// _parse_session_parameter
func (p *Parser) parseSessionParameter() *exp.Expression {
	return notPorted("parseSessionParameter")
}

// _parse_introducer(token)
func (p *Parser) parseIntroducer(token tokens.Token) *exp.Expression {
	return notPorted("parseIntroducer")
}

// _parse_alias(this, explicit=False)
func (p *Parser) parseAlias(this *exp.Expression) *exp.Expression { return notPorted("parseAlias") }

// _parse_alias(this, explicit=True)
func (p *Parser) parseAliasExplicit(this *exp.Expression) *exp.Expression {
	return notPorted("parseAliasExplicit")
}

// _parse_window(this, alias=False)
func (p *Parser) parseWindow(this *exp.Expression, alias bool) *exp.Expression {
	return notPorted("parseWindow")
}

// _parse_paren
func (p *Parser) parseParen() *exp.Expression { return notPorted("parseParen") }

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

// ---- DML/statement family (parser/dml.go) ----

// _parse_insert
func (p *Parser) parseInsert() *exp.Expression { return notPorted("parseInsert") }

// _parse_update
func (p *Parser) parseUpdate() *exp.Expression { return notPorted("parseUpdate") }

// _parse_delete
func (p *Parser) parseDelete() *exp.Expression { return notPorted("parseDelete") }

// _parse_merge
func (p *Parser) parseMerge() *exp.Expression { return notPorted("parseMerge") }

// _parse_when_matched
func (p *Parser) parseWhenMatched() *exp.Expression { return notPorted("parseWhenMatched") }

// _parse_set
func (p *Parser) parseSet() *exp.Expression { return notPorted("parseSet") }

// _parse_use
func (p *Parser) parseUse() *exp.Expression { return notPorted("parseUse") }

// _parse_describe
func (p *Parser) parseDescribe() *exp.Expression { return notPorted("parseDescribe") }

// _parse_transaction
func (p *Parser) parseTransaction() *exp.Expression { return notPorted("parseTransaction") }

// _parse_commit_or_rollback
func (p *Parser) parseCommitOrRollback() *exp.Expression {
	return notPorted("parseCommitOrRollback")
}

// _parse_analyze
func (p *Parser) parseAnalyze() *exp.Expression { return notPorted("parseAnalyze") }

// _parse_comment(allow_exists=True)
func (p *Parser) parseComment(allowExists bool) *exp.Expression { return notPorted("parseComment") }

// _parse_grant
func (p *Parser) parseGrant() *exp.Expression { return notPorted("parseGrant") }

// _parse_revoke
func (p *Parser) parseRevoke() *exp.Expression { return notPorted("parseRevoke") }

// _parse_cache
func (p *Parser) parseCache() *exp.Expression { return notPorted("parseCache") }

// _parse_uncache
func (p *Parser) parseUncache() *exp.Expression { return notPorted("parseUncache") }

// _parse_load
func (p *Parser) parseLoad() *exp.Expression { return notPorted("parseLoad") }

// _parse_kill
func (p *Parser) parseKill() *exp.Expression { return notPorted("parseKill") }

// _parse_refresh
func (p *Parser) parseRefresh() *exp.Expression { return notPorted("parseRefresh") }

// _parse_truncate_table
func (p *Parser) parseTruncateTable() *exp.Expression { return notPorted("parseTruncateTable") }

// _parse_simplified_pivot(is_unpivot=False)
func (p *Parser) parseSimplifiedPivot(isUnpivot bool) *exp.Expression {
	return notPorted("parseSimplifiedPivot")
}

// _parse_copy
func (p *Parser) parseCopy() *exp.Expression { return notPorted("parseCopy") }

// _parse_whileblock
func (p *Parser) parseWhileblock() *exp.Expression { return notPorted("parseWhileblock") }

// seqGet mirrors helper.seq_get.
func seqGet(list []*exp.Expression, i int) *exp.Expression {
	if i >= 0 && i < len(list) {
		return list[i]
	}
	return nil
}
