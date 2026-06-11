// The dialect-dispatch layer: Python subclass method overrides become
// function fields consulted before the *Base implementations.

package parser

import (
	"reflect"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// Overrides holds a dialect's parser overrides: virtual-method replacements
// (Python subclass method overrides) and function-table additions. Nil
// fields/maps fall through to the base dialect. Override implementations
// call p.<method>Base(...) for Python's super() semantics.
type Overrides struct {
	// Function tables (Python class-level dict overrides). Keys must also
	// appear in the generated per-dialect Settings key sets for membership
	// checks to pass.
	Functions          map[string]func(p *Parser, args []any) *exp.Expression
	FunctionParsers    map[string]func(p *Parser) *exp.Expression
	StatementParsers   map[tokens.TokenType]func(p *Parser) *exp.Expression
	RangeParsers       map[tokens.TokenType]func(p *Parser, this *exp.Expression) *exp.Expression
	ColumnOperators    map[tokens.TokenType]func(p *Parser, this, field *exp.Expression) *exp.Expression
	PlaceholderParsers map[tokens.TokenType]func(p *Parser) *exp.Expression
	PrimaryParsers     map[tokens.TokenType]func(p *Parser, token tokens.Token) *exp.Expression
	UnaryParsers       map[tokens.TokenType]func(p *Parser) *exp.Expression
	// PropertyParsers values may return an *exp.Expression or a []any of
	// expressions (Python property parsers can return lists).
	PropertyParsers        map[string]func(p *Parser) any
	ConstraintParsers      map[string]func(p *Parser) *exp.Expression
	AlterParsers           map[string]func(p *Parser) any
	SetParsers             map[string]func(p *Parser) *exp.Expression
	ShowParsers            map[string]func(p *Parser) *exp.Expression
	NoParenFunctionParsers map[string]func(p *Parser) *exp.Expression

	// Dialect-level method overrides (Python Dialect subclass methods).
	ToJSONPath                 func(p *Parser, path *exp.Expression) *exp.Expression
	AlterAlterParsers          map[string]func(p *Parser) *exp.Expression
	AnalyzeExpressionParsers   map[string]func(p *Parser) *exp.Expression
	QueryModifierParsers       map[tokens.TokenType]func(p *Parser) (string, any)
	PipeSyntaxTransformParsers map[string]func(p *Parser, query *exp.Expression) *exp.Expression
	Lambdas                    map[tokens.TokenType]func(p *Parser, expressions []*exp.Expression) *exp.Expression
	TypeLiteralParsers         map[exp.DType]func(p *Parser, this *exp.Expression, dataType *exp.Expression) *exp.Expression
	TypeConverters             map[exp.DType]func(p *Parser, dataType *exp.Expression) *exp.Expression
	StringParsers              map[tokens.TokenType]func(p *Parser, token tokens.Token) *exp.Expression
	NumericParsers             map[tokens.TokenType]func(p *Parser, token tokens.Token) *exp.Expression

	// Parse mirrors a Python dialect parser overriding parse() itself
	// (Athena routes whole token streams to other dialects' parsers).
	// Implementations panic with *ParseError like the internal parse path.
	Parse func(p *Parser, rawTokens []tokens.Token, sql string) []*exp.Expression

	NegateRange                        func(p *Parser, this *exp.Expression) *exp.Expression
	ParseAliasInternal                 func(p *Parser, this *exp.Expression, explicit bool) *exp.Expression
	ParseAlterDropAction               func(p *Parser) *exp.Expression
	ParseAlterTableAlter               func(p *Parser) *exp.Expression
	ParseAlterTableRename              func(p *Parser) *exp.Expression
	ParseAlterTableSet                 func(p *Parser) *exp.Expression
	ParseAssignment                    func(p *Parser) *exp.Expression
	ParseBracket                       func(p *Parser, this *exp.Expression) *exp.Expression
	ParseBracketKeyValue               func(p *Parser, isMap bool) *exp.Expression
	ParseCTE                           func(p *Parser) *exp.Expression
	ParseCharsetName                   func(p *Parser) *exp.Expression
	ParseCheckConstraint               func(p *Parser) *exp.Expression
	ParseClusterProperty               func(p *Parser) *exp.Expression
	ParseColumn                        func(p *Parser) *exp.Expression
	ParseColumnDef                     func(p *Parser, this *exp.Expression, computedColumn bool) *exp.Expression
	ParseColumnOps                     func(p *Parser, this *exp.Expression) *exp.Expression
	ParseCommitOrRollback              func(p *Parser) *exp.Expression
	ParseConnectWithPrior              func(p *Parser) *exp.Expression
	ParseConstraint                    func(p *Parser) *exp.Expression
	ParseConvert                       func(p *Parser, strict bool, safe any) *exp.Expression
	ParseCreate                        func(p *Parser) *exp.Expression
	ParseDcolon                        func(p *Parser) *exp.Expression
	ParseDefiner                       func(p *Parser) *exp.Expression
	ParseDescribe                      func(p *Parser) *exp.Expression
	ParseDropColumn                    func(p *Parser) *exp.Expression
	ParseEquality                      func(p *Parser) *exp.Expression
	ParseExpression                    func(p *Parser) *exp.Expression
	ParseExtract                       func(p *Parser) *exp.Expression
	ParseFileLocation                  func(p *Parser) *exp.Expression
	ParseForeignKey                    func(p *Parser) *exp.Expression
	ParseFrom                          func(p *Parser, joins, skipFromToken, consumePipe bool) *exp.Expression
	ParseFunction                      func(p *Parser, anonymous, optionalParens, anyToken bool) *exp.Expression
	ParseFunctionParameter             func(p *Parser) *exp.Expression
	ParseFunctionProperties            func(p *Parser) *exp.Expression
	ParseGeneratedAsIdentity           func(p *Parser) *exp.Expression
	ParseGroupConcat                   func(p *Parser) *exp.Expression
	ParseHintFunctionCall              func(p *Parser) *exp.Expression
	ParseIdVar                         func(p *Parser, anyToken bool, tokenSet map[tokens.TokenType]bool) *exp.Expression
	ParseIf                            func(p *Parser) *exp.Expression
	ParseIndexParams                   func(p *Parser) *exp.Expression
	ParseInsertTable                   func(p *Parser) *exp.Expression
	ParseInto                          func(p *Parser) *exp.Expression
	ParseJSONObject                    func(p *Parser, agg bool) *exp.Expression
	ParseJoin                          func(p *Parser, skipJoinToken, parseBracket bool, aliasTokens map[tokens.TokenType]bool) *exp.Expression
	ParseJoinParts                     func(p *Parser) (tokens.Token, tokens.Token, tokens.Token)
	ParseLambda                        func(p *Parser, alias bool) *exp.Expression
	ParseLambdaArg                     func(p *Parser) *exp.Expression
	ParseLateral                       func(p *Parser) *exp.Expression
	ParseOnProperty                    func(p *Parser) *exp.Expression
	ParseOrdered                       func(p *Parser, parseMethod func() *exp.Expression) *exp.Expression
	ParseParameter                     func(p *Parser) *exp.Expression
	ParsePartition                     func(p *Parser) *exp.Expression
	ParsePartitionAndOrder             func(p *Parser) ([]*exp.Expression, *exp.Expression)
	ParsePartitionRangeValue           func(p *Parser) *exp.Expression
	ParsePartitionedBy                 func(p *Parser) *exp.Expression
	ParsePivotAggregation              func(p *Parser) *exp.Expression
	ParsePosition                      func(p *Parser, haystackFirst bool) *exp.Expression
	ParsePrimary                       func(p *Parser) *exp.Expression
	ParsePrimaryKey                    func(p *Parser, wrappedOptional, inProps, namedPrimaryKey bool) *exp.Expression
	ParsePrimaryKeyPart                func(p *Parser) *exp.Expression
	ParseProjections                   func(p *Parser) ([]*exp.Expression, []*exp.Expression)
	ParseReturns                       func(p *Parser) *exp.Expression
	ParseSetFull                       func(p *Parser, unset, tag bool) *exp.Expression
	ParseStatement                     func(p *Parser) *exp.Expression
	ParseStructTypes                   func(p *Parser, typeRequired bool) *exp.Expression
	ParseSubstring                     func(p *Parser) *exp.Expression
	ParseTable                         func(p *Parser, schema, joins bool, aliasTokens map[tokens.TokenType]bool, parseBracket, isDBReference, parsePartition, consumePipe bool) *exp.Expression
	ParseTableHints                    func(p *Parser) []*exp.Expression
	ParseTablePart                     func(p *Parser, schema bool) *exp.Expression
	ParseTableParts                    func(p *Parser, schema, isDBReference, wildcard, fast bool) *exp.Expression
	ParseTableSample                   func(p *Parser, asModifier bool) *exp.Expression
	ParseTransaction                   func(p *Parser) *exp.Expression
	ParseType                          func(p *Parser, parseInterval, fallbackToIdentifier bool) *exp.Expression
	ParseTypes                         func(p *Parser, checkFunc, schema, allowIdentifiers, withCollation bool) *exp.Expression
	ParseUnique                        func(p *Parser) *exp.Expression
	ParseUniqueKey                     func(p *Parser) *exp.Expression
	ParseUnnest                        func(p *Parser, withAlias bool) *exp.Expression
	ParseUpdate                        func(p *Parser) *exp.Expression
	ParseUse                           func(p *Parser) *exp.Expression
	ParseUserDefinedFunction           func(p *Parser, kind tokens.TokenType) *exp.Expression
	ParseUserDefinedFunctionExpression func(p *Parser) *exp.Expression
	ParseUserDefinedType               func(p *Parser, identifier *exp.Expression) *exp.Expression
	ParseValue                         func(p *Parser, values bool) *exp.Expression
	ParseVectorExpressions             func(p *Parser, expressions []*exp.Expression) []*exp.Expression
	ParseWindow                        func(p *Parser, this *exp.Expression, alias bool) *exp.Expression
	ParseWithProperty                  func(p *Parser) any
	ParseWrappedIdVars                 func(p *Parser, optional bool) []*exp.Expression
	ParseWrappedSelect                 func(p *Parser, table bool) *exp.Expression
	PivotColumnNames                   func(p *Parser, aggregations []*exp.Expression) []string
	ToPropEq                           func(p *Parser, expression *exp.Expression, index int) *exp.Expression
	BuildCast                          func(p *Parser, strict bool, pairs ...any) *exp.Expression
}

// dialectOverrides is the per-dialect override registry, populated by
// per-dialect init() functions. Parents resolve lazily (init order across
// files is alphabetical, so eager composition would break e.g.
// databricks(spark)).
var (
	dialectOverrides       = map[string]*Overrides{}
	dialectOverrideParents = map[string]string{}
	resolvedOverrides      = map[string]*Overrides{}
)

// RegisterDialect wires a dialect's parser overrides.
func RegisterDialect(name string, over *Overrides) {
	if _, exists := dialectOverrides[name]; exists {
		panic("parser: dialect already registered: " + name)
	}
	dialectOverrides[name] = over
}

// RegisterDialectExtending wires a dialect whose Python parser subclasses
// another dialect's parser; the parent chain composes lazily via
// ExtendOverrides on first use.
func RegisterDialectExtending(name, parent string, over *Overrides) {
	RegisterDialect(name, over)
	dialectOverrideParents[name] = parent
}

// overridesFor resolves a dialect's override chain (memoized).
func overridesFor(name string) *Overrides {
	if resolved, ok := resolvedOverrides[name]; ok {
		return resolved
	}
	over := dialectOverrides[name]
	if parent, ok := dialectOverrideParents[name]; ok {
		over = ExtendOverrides(overridesFor(parent), over)
	}
	resolvedOverrides[name] = over
	return over
}

// negateRange dispatches to a dialect override or the base implementation.
func (p *Parser) negateRange(this *exp.Expression) *exp.Expression {
	if p.over != nil && p.over.NegateRange != nil {
		return p.over.NegateRange(p, this)
	}
	return p.negateRangeBase(this)
}

// parseAliasInternal dispatches to a dialect override or the base implementation.
func (p *Parser) parseAliasInternal(this *exp.Expression, explicit bool) *exp.Expression {
	if p.over != nil && p.over.ParseAliasInternal != nil {
		return p.over.ParseAliasInternal(p, this, explicit)
	}
	return p.parseAliasInternalBase(this, explicit)
}

// parseAlterDropAction dispatches to a dialect override or the base implementation.
func (p *Parser) parseAlterDropAction() *exp.Expression {
	if p.over != nil && p.over.ParseAlterDropAction != nil {
		return p.over.ParseAlterDropAction(p)
	}
	return p.parseAlterDropActionBase()
}

// parseAlterTableAlter dispatches to a dialect override or the base implementation.
func (p *Parser) parseAlterTableAlter() *exp.Expression {
	if p.over != nil && p.over.ParseAlterTableAlter != nil {
		return p.over.ParseAlterTableAlter(p)
	}
	return p.parseAlterTableAlterBase()
}

// parseAlterTableRename dispatches to a dialect override or the base implementation.
func (p *Parser) parseAlterTableRename() *exp.Expression {
	if p.over != nil && p.over.ParseAlterTableRename != nil {
		return p.over.ParseAlterTableRename(p)
	}
	return p.parseAlterTableRenameBase()
}

// parseAlterTableSet dispatches to a dialect override or the base implementation.
func (p *Parser) parseAlterTableSet() *exp.Expression {
	if p.over != nil && p.over.ParseAlterTableSet != nil {
		return p.over.ParseAlterTableSet(p)
	}
	return p.parseAlterTableSetBase()
}

// parseAssignment dispatches to a dialect override or the base implementation.
func (p *Parser) parseAssignment() *exp.Expression {
	if p.over != nil && p.over.ParseAssignment != nil {
		return p.over.ParseAssignment(p)
	}
	return p.parseAssignmentBase()
}

// parseBracket dispatches to a dialect override or the base implementation.
func (p *Parser) parseBracket(this *exp.Expression) *exp.Expression {
	if p.over != nil && p.over.ParseBracket != nil {
		return p.over.ParseBracket(p, this)
	}
	return p.parseBracketBase(this)
}

// parseBracketKeyValue dispatches to a dialect override or the base implementation.
func (p *Parser) parseBracketKeyValue(isMap bool) *exp.Expression {
	if p.over != nil && p.over.ParseBracketKeyValue != nil {
		return p.over.ParseBracketKeyValue(p, isMap)
	}
	return p.parseBracketKeyValueBase(isMap)
}

// parseCTE dispatches to a dialect override or the base implementation.
func (p *Parser) parseCTE() *exp.Expression {
	if p.over != nil && p.over.ParseCTE != nil {
		return p.over.ParseCTE(p)
	}
	return p.parseCTEBase()
}

// parseCharsetName dispatches to a dialect override or the base implementation.
func (p *Parser) parseCharsetName() *exp.Expression {
	if p.over != nil && p.over.ParseCharsetName != nil {
		return p.over.ParseCharsetName(p)
	}
	return p.parseCharsetNameBase()
}

// parseCheckConstraint dispatches to a dialect override or the base implementation.
func (p *Parser) parseCheckConstraint() *exp.Expression {
	if p.over != nil && p.over.ParseCheckConstraint != nil {
		return p.over.ParseCheckConstraint(p)
	}
	return p.parseCheckConstraintBase()
}

// parseClusterProperty dispatches to a dialect override or the base implementation.
func (p *Parser) parseClusterProperty() *exp.Expression {
	if p.over != nil && p.over.ParseClusterProperty != nil {
		return p.over.ParseClusterProperty(p)
	}
	return p.parseClusterPropertyBase()
}

// parseColumn dispatches to a dialect override or the base implementation.
func (p *Parser) parseColumn() *exp.Expression {
	if p.over != nil && p.over.ParseColumn != nil {
		return p.over.ParseColumn(p)
	}
	return p.parseColumnBase()
}

// parseColumnDef dispatches to a dialect override or the base implementation.
func (p *Parser) parseColumnDef(this *exp.Expression, computedColumn bool) *exp.Expression {
	if p.over != nil && p.over.ParseColumnDef != nil {
		return p.over.ParseColumnDef(p, this, computedColumn)
	}
	return p.parseColumnDefBase(this, computedColumn)
}

// parseColumnOps dispatches to a dialect override or the base implementation.
func (p *Parser) parseColumnOps(this *exp.Expression) *exp.Expression {
	if p.over != nil && p.over.ParseColumnOps != nil {
		return p.over.ParseColumnOps(p, this)
	}
	return p.parseColumnOpsBase(this)
}

// parseCommitOrRollback dispatches to a dialect override or the base implementation.
func (p *Parser) parseCommitOrRollback() *exp.Expression {
	if p.over != nil && p.over.ParseCommitOrRollback != nil {
		return p.over.ParseCommitOrRollback(p)
	}
	return p.parseCommitOrRollbackBase()
}

// parseConnectWithPrior dispatches to a dialect override or the base implementation.
func (p *Parser) parseConnectWithPrior() *exp.Expression {
	if p.over != nil && p.over.ParseConnectWithPrior != nil {
		return p.over.ParseConnectWithPrior(p)
	}
	return p.parseConnectWithPriorBase()
}

// parseConstraint dispatches to a dialect override or the base implementation.
func (p *Parser) parseConstraint() *exp.Expression {
	if p.over != nil && p.over.ParseConstraint != nil {
		return p.over.ParseConstraint(p)
	}
	return p.parseConstraintBase()
}

// parseConvert dispatches to a dialect override or the base implementation.
func (p *Parser) parseConvert(strict bool, safe any) *exp.Expression {
	if p.over != nil && p.over.ParseConvert != nil {
		return p.over.ParseConvert(p, strict, safe)
	}
	return p.parseConvertBase(strict, safe)
}

// parseCreate dispatches to a dialect override or the base implementation.
func (p *Parser) parseCreate() *exp.Expression {
	if p.over != nil && p.over.ParseCreate != nil {
		return p.over.ParseCreate(p)
	}
	return p.parseCreateBase()
}

// parseDcolon dispatches to a dialect override or the base implementation.
func (p *Parser) parseDcolon() *exp.Expression {
	if p.over != nil && p.over.ParseDcolon != nil {
		return p.over.ParseDcolon(p)
	}
	return p.parseDcolonBase()
}

// parseDefiner dispatches to a dialect override or the base implementation.
func (p *Parser) parseDefiner() *exp.Expression {
	if p.over != nil && p.over.ParseDefiner != nil {
		return p.over.ParseDefiner(p)
	}
	return p.parseDefinerBase()
}

// parseDescribe dispatches to a dialect override or the base implementation.
func (p *Parser) parseDescribe() *exp.Expression {
	if p.over != nil && p.over.ParseDescribe != nil {
		return p.over.ParseDescribe(p)
	}
	return p.parseDescribeBase()
}

// parseDropColumn dispatches to a dialect override or the base implementation.
func (p *Parser) parseDropColumn() *exp.Expression {
	if p.over != nil && p.over.ParseDropColumn != nil {
		return p.over.ParseDropColumn(p)
	}
	return p.parseDropColumnBase()
}

// parseEquality dispatches to a dialect override or the base implementation.
func (p *Parser) parseEquality() *exp.Expression {
	if p.over != nil && p.over.ParseEquality != nil {
		return p.over.ParseEquality(p)
	}
	return p.parseEqualityBase()
}

// parseExpression dispatches to a dialect override or the base implementation.
func (p *Parser) parseExpression() *exp.Expression {
	if p.over != nil && p.over.ParseExpression != nil {
		return p.over.ParseExpression(p)
	}
	return p.parseExpressionBase()
}

// parseExtract dispatches to a dialect override or the base implementation.
func (p *Parser) parseExtract() *exp.Expression {
	if p.over != nil && p.over.ParseExtract != nil {
		return p.over.ParseExtract(p)
	}
	return p.parseExtractBase()
}

// parseFileLocation dispatches to a dialect override or the base implementation.
func (p *Parser) parseFileLocation() *exp.Expression {
	if p.over != nil && p.over.ParseFileLocation != nil {
		return p.over.ParseFileLocation(p)
	}
	return p.parseFileLocationBase()
}

// parseForeignKey dispatches to a dialect override or the base implementation.
func (p *Parser) parseForeignKey() *exp.Expression {
	if p.over != nil && p.over.ParseForeignKey != nil {
		return p.over.ParseForeignKey(p)
	}
	return p.parseForeignKeyBase()
}

// parseFrom dispatches to a dialect override or the base implementation.
func (p *Parser) parseFrom(joins, skipFromToken, consumePipe bool) *exp.Expression {
	if p.over != nil && p.over.ParseFrom != nil {
		return p.over.ParseFrom(p, joins, skipFromToken, consumePipe)
	}
	return p.parseFromBase(joins, skipFromToken, consumePipe)
}

// parseFunction dispatches to a dialect override or the base implementation.
func (p *Parser) parseFunction(anonymous, optionalParens, anyToken bool) *exp.Expression {
	if p.over != nil && p.over.ParseFunction != nil {
		return p.over.ParseFunction(p, anonymous, optionalParens, anyToken)
	}
	return p.parseFunctionBase(anonymous, optionalParens, anyToken)
}

// parseFunctionParameter dispatches to a dialect override or the base implementation.
func (p *Parser) parseFunctionParameter() *exp.Expression {
	if p.over != nil && p.over.ParseFunctionParameter != nil {
		return p.over.ParseFunctionParameter(p)
	}
	return p.parseFunctionParameterBase()
}

// parseFunctionProperties dispatches to a dialect override or the base implementation.
func (p *Parser) parseFunctionProperties() *exp.Expression {
	if p.over != nil && p.over.ParseFunctionProperties != nil {
		return p.over.ParseFunctionProperties(p)
	}
	return p.parseFunctionPropertiesBase()
}

// parseGeneratedAsIdentity dispatches to a dialect override or the base implementation.
func (p *Parser) parseGeneratedAsIdentity() *exp.Expression {
	if p.over != nil && p.over.ParseGeneratedAsIdentity != nil {
		return p.over.ParseGeneratedAsIdentity(p)
	}
	return p.parseGeneratedAsIdentityBase()
}

// parseGroupConcat dispatches to a dialect override or the base implementation.
func (p *Parser) parseGroupConcat() *exp.Expression {
	if p.over != nil && p.over.ParseGroupConcat != nil {
		return p.over.ParseGroupConcat(p)
	}
	return p.parseGroupConcatBase()
}

// parseHintFunctionCall dispatches to a dialect override or the base implementation.
func (p *Parser) parseHintFunctionCall() *exp.Expression {
	if p.over != nil && p.over.ParseHintFunctionCall != nil {
		return p.over.ParseHintFunctionCall(p)
	}
	return p.parseHintFunctionCallBase()
}

// parseIdVar dispatches to a dialect override or the base implementation.
func (p *Parser) parseIdVar(anyToken bool, tokenSet map[tokens.TokenType]bool) *exp.Expression {
	if p.over != nil && p.over.ParseIdVar != nil {
		return p.over.ParseIdVar(p, anyToken, tokenSet)
	}
	return p.parseIdVarBase(anyToken, tokenSet)
}

// parseIf dispatches to a dialect override or the base implementation.
func (p *Parser) parseIf() *exp.Expression {
	if p.over != nil && p.over.ParseIf != nil {
		return p.over.ParseIf(p)
	}
	return p.parseIfBase()
}

// parseIndexParams dispatches to a dialect override or the base implementation.
func (p *Parser) parseIndexParams() *exp.Expression {
	if p.over != nil && p.over.ParseIndexParams != nil {
		return p.over.ParseIndexParams(p)
	}
	return p.parseIndexParamsBase()
}

// parseInsertTable dispatches to a dialect override or the base implementation.
func (p *Parser) parseInsertTable() *exp.Expression {
	if p.over != nil && p.over.ParseInsertTable != nil {
		return p.over.ParseInsertTable(p)
	}
	return p.parseInsertTableBase()
}

// parseInto dispatches to a dialect override or the base implementation.
func (p *Parser) parseInto() *exp.Expression {
	if p.over != nil && p.over.ParseInto != nil {
		return p.over.ParseInto(p)
	}
	return p.parseIntoBase()
}

// parseJSONObject dispatches to a dialect override or the base implementation.
func (p *Parser) parseJSONObject(agg bool) *exp.Expression {
	if p.over != nil && p.over.ParseJSONObject != nil {
		return p.over.ParseJSONObject(p, agg)
	}
	return p.parseJSONObjectBase(agg)
}

// parseJoin dispatches to a dialect override or the base implementation.
func (p *Parser) parseJoin(skipJoinToken, parseBracket bool, aliasTokens map[tokens.TokenType]bool) *exp.Expression {
	if p.over != nil && p.over.ParseJoin != nil {
		return p.over.ParseJoin(p, skipJoinToken, parseBracket, aliasTokens)
	}
	return p.parseJoinBase(skipJoinToken, parseBracket, aliasTokens)
}

// parseJoinParts dispatches to a dialect override or the base implementation.
func (p *Parser) parseJoinParts() (tokens.Token, tokens.Token, tokens.Token) {
	if p.over != nil && p.over.ParseJoinParts != nil {
		return p.over.ParseJoinParts(p)
	}
	return p.parseJoinPartsBase()
}

// parseLambda dispatches to a dialect override or the base implementation.
func (p *Parser) parseLambda(alias bool) *exp.Expression {
	if p.over != nil && p.over.ParseLambda != nil {
		return p.over.ParseLambda(p, alias)
	}
	return p.parseLambdaBase(alias)
}

// parseLambdaArg dispatches to a dialect override or the base implementation.
func (p *Parser) parseLambdaArg() *exp.Expression {
	if p.over != nil && p.over.ParseLambdaArg != nil {
		return p.over.ParseLambdaArg(p)
	}
	return p.parseLambdaArgBase()
}

// parseLateral dispatches to a dialect override or the base implementation.
func (p *Parser) parseLateral() *exp.Expression {
	if p.over != nil && p.over.ParseLateral != nil {
		return p.over.ParseLateral(p)
	}
	return p.parseLateralBase()
}

// parseOnProperty dispatches to a dialect override or the base implementation.
func (p *Parser) parseOnProperty() *exp.Expression {
	if p.over != nil && p.over.ParseOnProperty != nil {
		return p.over.ParseOnProperty(p)
	}
	return p.parseOnPropertyBase()
}

// parseOrdered dispatches to a dialect override or the base implementation.
func (p *Parser) parseOrdered(parseMethod func() *exp.Expression) *exp.Expression {
	if p.over != nil && p.over.ParseOrdered != nil {
		return p.over.ParseOrdered(p, parseMethod)
	}
	return p.parseOrderedBase(parseMethod)
}

// parseParameter dispatches to a dialect override or the base implementation.
func (p *Parser) parseParameter() *exp.Expression {
	if p.over != nil && p.over.ParseParameter != nil {
		return p.over.ParseParameter(p)
	}
	return p.parseParameterBase()
}

// parsePartition dispatches to a dialect override or the base implementation.
func (p *Parser) parsePartition() *exp.Expression {
	if p.over != nil && p.over.ParsePartition != nil {
		return p.over.ParsePartition(p)
	}
	return p.parsePartitionBase()
}

// parsePartitionAndOrder dispatches to a dialect override or the base implementation.
func (p *Parser) parsePartitionAndOrder() ([]*exp.Expression, *exp.Expression) {
	if p.over != nil && p.over.ParsePartitionAndOrder != nil {
		return p.over.ParsePartitionAndOrder(p)
	}
	return p.parsePartitionAndOrderBase()
}

// parsePartitionedBy dispatches to a dialect override or the base implementation.
func (p *Parser) parsePartitionedBy() *exp.Expression {
	if p.over != nil && p.over.ParsePartitionedBy != nil {
		return p.over.ParsePartitionedBy(p)
	}
	return p.parsePartitionedByBase()
}

// parsePivotAggregation dispatches to a dialect override or the base implementation.
func (p *Parser) parsePivotAggregation() *exp.Expression {
	if p.over != nil && p.over.ParsePivotAggregation != nil {
		return p.over.ParsePivotAggregation(p)
	}
	return p.parsePivotAggregationBase()
}

// parsePosition dispatches to a dialect override or the base implementation.
func (p *Parser) parsePosition(haystackFirst bool) *exp.Expression {
	if p.over != nil && p.over.ParsePosition != nil {
		return p.over.ParsePosition(p, haystackFirst)
	}
	return p.parsePositionBase(haystackFirst)
}

// parsePrimary dispatches to a dialect override or the base implementation.
func (p *Parser) parsePrimary() *exp.Expression {
	if p.over != nil && p.over.ParsePrimary != nil {
		return p.over.ParsePrimary(p)
	}
	return p.parsePrimaryBase()
}

// parsePrimaryKey dispatches to a dialect override or the base implementation.
func (p *Parser) parsePrimaryKey(wrappedOptional, inProps, namedPrimaryKey bool) *exp.Expression {
	if p.over != nil && p.over.ParsePrimaryKey != nil {
		return p.over.ParsePrimaryKey(p, wrappedOptional, inProps, namedPrimaryKey)
	}
	return p.parsePrimaryKeyBase(wrappedOptional, inProps, namedPrimaryKey)
}

// parsePrimaryKeyPart dispatches to a dialect override or the base implementation.
func (p *Parser) parsePrimaryKeyPart() *exp.Expression {
	if p.over != nil && p.over.ParsePrimaryKeyPart != nil {
		return p.over.ParsePrimaryKeyPart(p)
	}
	return p.parsePrimaryKeyPartBase()
}

// parseProjections dispatches to a dialect override or the base implementation.
func (p *Parser) parseProjections() ([]*exp.Expression, []*exp.Expression) {
	if p.over != nil && p.over.ParseProjections != nil {
		return p.over.ParseProjections(p)
	}
	return p.parseProjectionsBase()
}

// parseReturns dispatches to a dialect override or the base implementation.
func (p *Parser) parseReturns() *exp.Expression {
	if p.over != nil && p.over.ParseReturns != nil {
		return p.over.ParseReturns(p)
	}
	return p.parseReturnsBase()
}

// parseSetFull dispatches to a dialect override or the base implementation.
func (p *Parser) parseSetFull(unset, tag bool) *exp.Expression {
	if p.over != nil && p.over.ParseSetFull != nil {
		return p.over.ParseSetFull(p, unset, tag)
	}
	return p.parseSetFullBase(unset, tag)
}

// parseStatement dispatches to a dialect override or the base implementation.
func (p *Parser) parseStatement() *exp.Expression {
	if p.over != nil && p.over.ParseStatement != nil {
		return p.over.ParseStatement(p)
	}
	return p.parseStatementBase()
}

// parseStructTypes dispatches to a dialect override or the base implementation.
func (p *Parser) parseStructTypes(typeRequired bool) *exp.Expression {
	if p.over != nil && p.over.ParseStructTypes != nil {
		return p.over.ParseStructTypes(p, typeRequired)
	}
	return p.parseStructTypesBase(typeRequired)
}

// parseSubstring dispatches to a dialect override or the base implementation.
func (p *Parser) parseSubstring() *exp.Expression {
	if p.over != nil && p.over.ParseSubstring != nil {
		return p.over.ParseSubstring(p)
	}
	return p.parseSubstringBase()
}

// parseTable dispatches to a dialect override or the base implementation.
func (p *Parser) parseTable(schema, joins bool, aliasTokens map[tokens.TokenType]bool, parseBracket, isDBReference, parsePartition, consumePipe bool) *exp.Expression {
	if p.over != nil && p.over.ParseTable != nil {
		return p.over.ParseTable(p, schema, joins, aliasTokens, parseBracket, isDBReference, parsePartition, consumePipe)
	}
	return p.parseTableBase(schema, joins, aliasTokens, parseBracket, isDBReference, parsePartition, consumePipe)
}

// parseTableHints dispatches to a dialect override or the base implementation.
func (p *Parser) parseTableHints() []*exp.Expression {
	if p.over != nil && p.over.ParseTableHints != nil {
		return p.over.ParseTableHints(p)
	}
	return p.parseTableHintsBase()
}

// parseTablePart dispatches to a dialect override or the base implementation.
func (p *Parser) parseTablePart(schema bool) *exp.Expression {
	if p.over != nil && p.over.ParseTablePart != nil {
		return p.over.ParseTablePart(p, schema)
	}
	return p.parseTablePartBase(schema)
}

// parseTableParts dispatches to a dialect override or the base implementation.
func (p *Parser) parseTableParts(schema, isDBReference, wildcard, fast bool) *exp.Expression {
	if p.over != nil && p.over.ParseTableParts != nil {
		return p.over.ParseTableParts(p, schema, isDBReference, wildcard, fast)
	}
	return p.parseTablePartsBase(schema, isDBReference, wildcard, fast)
}

// parseTableSample dispatches to a dialect override or the base implementation.
func (p *Parser) parseTableSample(asModifier bool) *exp.Expression {
	if p.over != nil && p.over.ParseTableSample != nil {
		return p.over.ParseTableSample(p, asModifier)
	}
	return p.parseTableSampleBase(asModifier)
}

// parseTransaction dispatches to a dialect override or the base implementation.
func (p *Parser) parseTransaction() *exp.Expression {
	if p.over != nil && p.over.ParseTransaction != nil {
		return p.over.ParseTransaction(p)
	}
	return p.parseTransactionBase()
}

// parseType dispatches to a dialect override or the base implementation.
func (p *Parser) parseType(parseInterval, fallbackToIdentifier bool) *exp.Expression {
	if p.over != nil && p.over.ParseType != nil {
		return p.over.ParseType(p, parseInterval, fallbackToIdentifier)
	}
	return p.parseTypeBase(parseInterval, fallbackToIdentifier)
}

// parseTypes dispatches to a dialect override or the base implementation.
func (p *Parser) parseTypes(checkFunc, schema, allowIdentifiers, withCollation bool) *exp.Expression {
	if p.over != nil && p.over.ParseTypes != nil {
		return p.over.ParseTypes(p, checkFunc, schema, allowIdentifiers, withCollation)
	}
	return p.parseTypesBase(checkFunc, schema, allowIdentifiers, withCollation)
}

// parseUnique dispatches to a dialect override or the base implementation.
func (p *Parser) parseUnique() *exp.Expression {
	if p.over != nil && p.over.ParseUnique != nil {
		return p.over.ParseUnique(p)
	}
	return p.parseUniqueBase()
}

// parseUniqueKey dispatches to a dialect override or the base implementation.
func (p *Parser) parseUniqueKey() *exp.Expression {
	if p.over != nil && p.over.ParseUniqueKey != nil {
		return p.over.ParseUniqueKey(p)
	}
	return p.parseUniqueKeyBase()
}

// parseUnnest dispatches to a dialect override or the base implementation.
func (p *Parser) parseUnnest(withAlias bool) *exp.Expression {
	if p.over != nil && p.over.ParseUnnest != nil {
		return p.over.ParseUnnest(p, withAlias)
	}
	return p.parseUnnestBase(withAlias)
}

// parseUpdate dispatches to a dialect override or the base implementation.
func (p *Parser) parseUpdate() *exp.Expression {
	if p.over != nil && p.over.ParseUpdate != nil {
		return p.over.ParseUpdate(p)
	}
	return p.parseUpdateBase()
}

// parseUse dispatches to a dialect override or the base implementation.
func (p *Parser) parseUse() *exp.Expression {
	if p.over != nil && p.over.ParseUse != nil {
		return p.over.ParseUse(p)
	}
	return p.parseUseBase()
}

// parseUserDefinedFunction dispatches to a dialect override or the base implementation.
func (p *Parser) parseUserDefinedFunction(kind tokens.TokenType) *exp.Expression {
	if p.over != nil && p.over.ParseUserDefinedFunction != nil {
		return p.over.ParseUserDefinedFunction(p, kind)
	}
	return p.parseUserDefinedFunctionBase(kind)
}

// parseUserDefinedFunctionExpression dispatches to a dialect override or the base implementation.
func (p *Parser) parseUserDefinedFunctionExpression() *exp.Expression {
	if p.over != nil && p.over.ParseUserDefinedFunctionExpression != nil {
		return p.over.ParseUserDefinedFunctionExpression(p)
	}
	return p.parseUserDefinedFunctionExpressionBase()
}

// parseUserDefinedType dispatches to a dialect override or the base implementation.
func (p *Parser) parseUserDefinedType(identifier *exp.Expression) *exp.Expression {
	if p.over != nil && p.over.ParseUserDefinedType != nil {
		return p.over.ParseUserDefinedType(p, identifier)
	}
	return p.parseUserDefinedTypeBase(identifier)
}

// parseValue dispatches to a dialect override or the base implementation.
func (p *Parser) parseValue(values bool) *exp.Expression {
	if p.over != nil && p.over.ParseValue != nil {
		return p.over.ParseValue(p, values)
	}
	return p.parseValueBase(values)
}

// parseVectorExpressions dispatches to a dialect override or the base implementation.
func (p *Parser) parseVectorExpressions(expressions []*exp.Expression) []*exp.Expression {
	if p.over != nil && p.over.ParseVectorExpressions != nil {
		return p.over.ParseVectorExpressions(p, expressions)
	}
	return p.parseVectorExpressionsBase(expressions)
}

// parseWindow dispatches to a dialect override or the base implementation.
func (p *Parser) parseWindow(this *exp.Expression, alias bool) *exp.Expression {
	if p.over != nil && p.over.ParseWindow != nil {
		return p.over.ParseWindow(p, this, alias)
	}
	return p.parseWindowBase(this, alias)
}

// parseWithProperty dispatches to a dialect override or the base implementation.
func (p *Parser) parseWithProperty() any {
	if p.over != nil && p.over.ParseWithProperty != nil {
		return p.over.ParseWithProperty(p)
	}
	return p.parseWithPropertyBase()
}

// parseWrappedIdVars dispatches to a dialect override or the base implementation.
func (p *Parser) parseWrappedIdVars(optional bool) []*exp.Expression {
	if p.over != nil && p.over.ParseWrappedIdVars != nil {
		return p.over.ParseWrappedIdVars(p, optional)
	}
	return p.parseWrappedIdVarsBase(optional)
}

// parseWrappedSelect dispatches to a dialect override or the base implementation.
func (p *Parser) parseWrappedSelect(table bool) *exp.Expression {
	if p.over != nil && p.over.ParseWrappedSelect != nil {
		return p.over.ParseWrappedSelect(p, table)
	}
	return p.parseWrappedSelectBase(table)
}

// pivotColumnNames dispatches to a dialect override or the base implementation.
func (p *Parser) pivotColumnNames(aggregations []*exp.Expression) []string {
	if p.over != nil && p.over.PivotColumnNames != nil {
		return p.over.PivotColumnNames(p, aggregations)
	}
	return p.pivotColumnNamesBase(aggregations)
}

// toPropEq dispatches to a dialect override or the base implementation.
func (p *Parser) toPropEq(expression *exp.Expression, index int) *exp.Expression {
	if p.over != nil && p.over.ToPropEq != nil {
		return p.over.ToPropEq(p, expression, index)
	}
	return p.toPropEqBase(expression, index)
}

// buildCast dispatches to a dialect override or the base implementation.
func (p *Parser) buildCast(strict bool, pairs ...any) *exp.Expression {
	if p.over != nil && p.over.BuildCast != nil {
		return p.over.BuildCast(p, strict, pairs...)
	}
	return p.buildCastBase(strict, pairs...)
}

// ExtendOverrides composes a child dialect's overrides over a parent's,
// mirroring Python dialect class inheritance (TrinoParser(PrestoParser)):
// function-table maps are unioned with the child winning; scalar function
// fields fall back to the parent's. A child override's "super()" must invoke
// the parent dialect's function directly (not <name>Base, which is the root
// implementation).
func ExtendOverrides(parent, child *Overrides) *Overrides {
	if parent == nil {
		return child
	}
	out := *parent
	if child == nil {
		return &out
	}

	ov := reflect.ValueOf(&out).Elem()
	cv := reflect.ValueOf(child).Elem()
	for i := 0; i < ov.NumField(); i++ {
		pf, cf := ov.Field(i), cv.Field(i)
		if cf.IsZero() {
			continue
		}
		if pf.Kind() == reflect.Map && !pf.IsZero() {
			merged := reflect.MakeMap(pf.Type())
			for _, src := range []reflect.Value{pf, cf} {
				iter := src.MapRange()
				for iter.Next() {
					merged.SetMapIndex(iter.Key(), iter.Value())
				}
			}
			pf.Set(merged)
			continue
		}
		pf.Set(cf)
	}
	return &out
}
