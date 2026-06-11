// Port of Python sqlglot/optimizer/optimizer.py: the RULES pipeline and
// optimize() entry point.
package optimizer

import (
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/schema"
)

// OptimizeOptions mirrors the keyword arguments of optimizer.optimize. The
// *bool fields stand in for Python kwargs that override a rule's default
// (nil means "use the rule's default").
type OptimizeOptions struct {
	Schema  any // schema.Schema or a nested map (see schema.EnsureSchema)
	DB      string
	Catalog string
	Dialect string
	// Rules to run; nil means the default Rules() pipeline (Python RULES).
	Rules []Rule
	// InferSchema mirrors the infer_schema kwarg forwarded to qualify.
	InferSchema *bool
	// LeaveTablesIsolated mirrors merge_subqueries' kwarg.
	LeaveTablesIsolated *bool
	// Identify mirrors quote_identifiers' kwarg (default true).
	Identify *bool
	// ValidateQualifyColumns mirrors qualify's kwarg (default true).
	ValidateQualifyColumns *bool
	// SQL is the original SQL string for error highlighting.
	SQL string
}

// optimizeContext carries the resolved "possible kwargs" of optimize() to
// each rule.
type optimizeContext struct {
	schema  schema.Schema
	db      string
	catalog string
	dialect string
	opts    OptimizeOptions
}

// Rule mirrors one entry of optimizer.RULES.
type Rule struct {
	Name string
	Fn   func(e *exp.Expression, ctx *optimizeContext) (*exp.Expression, error)
}

// Rules returns the default rule pipeline in Python's RULES order.
func Rules() []Rule {
	return []Rule{
		RuleQualify,
		RulePushdownProjections,
		RuleNormalize,
		RuleUnnestSubqueries,
		RulePushdownPredicates,
		RuleOptimizeJoins,
		RuleEliminateSubqueries,
		RuleMergeSubqueries,
		RuleEliminateJoins,
		RuleEliminateCTEs,
		RuleQuoteIdentifiers,
		RuleAnnotateTypes,
		RuleCanonicalize,
		RuleSimplify,
	}
}

// The individual pipeline rules, mirroring how optimize() forwards its
// possible_kwargs to each Python rule based on the rule's signature.
var (
	RuleQualify = Rule{Name: "qualify", Fn: func(e *exp.Expression, ctx *optimizeContext) (*exp.Expression, error) {
		return Qualify(e, QualifyOptions{
			Dialect: ctx.dialect,
			DB:      ctx.db,
			Catalog: ctx.catalog,
			Schema:  ctx.schema,
			// optimize() passes isolate_tables=True and quote_identifiers=False.
			IsolateTables:          true,
			QuoteIdentifiers:       boolPtrOf(false),
			InferSchema:            ctx.opts.InferSchema,
			ValidateQualifyColumns: ctx.opts.ValidateQualifyColumns,
			SQL:                    ctx.opts.SQL,
		})
	}}

	RulePushdownProjections = Rule{Name: "pushdown_projections", Fn: func(e *exp.Expression, ctx *optimizeContext) (*exp.Expression, error) {
		return PushdownProjections(e, ctx.schema, true, ctx.dialect)
	}}

	RuleNormalize = Rule{Name: "normalize", Fn: func(e *exp.Expression, ctx *optimizeContext) (*exp.Expression, error) {
		return Normalize(e, false, 128), nil
	}}

	RuleUnnestSubqueries = Rule{Name: "unnest_subqueries", Fn: func(e *exp.Expression, ctx *optimizeContext) (*exp.Expression, error) {
		return UnnestSubqueries(e)
	}}

	RulePushdownPredicates = Rule{Name: "pushdown_predicates", Fn: func(e *exp.Expression, ctx *optimizeContext) (*exp.Expression, error) {
		return PushdownPredicates(e, ctx.dialect)
	}}

	RuleOptimizeJoins = Rule{Name: "optimize_joins", Fn: func(e *exp.Expression, ctx *optimizeContext) (*exp.Expression, error) {
		return OptimizeJoins(e)
	}}

	RuleEliminateSubqueries = Rule{Name: "eliminate_subqueries", Fn: func(e *exp.Expression, ctx *optimizeContext) (*exp.Expression, error) {
		return EliminateSubqueries(e)
	}}

	RuleMergeSubqueries = Rule{Name: "merge_subqueries", Fn: func(e *exp.Expression, ctx *optimizeContext) (*exp.Expression, error) {
		leaveTablesIsolated := false
		if ctx.opts.LeaveTablesIsolated != nil {
			leaveTablesIsolated = *ctx.opts.LeaveTablesIsolated
		}
		return MergeSubqueries(e, leaveTablesIsolated)
	}}

	RuleEliminateJoins = Rule{Name: "eliminate_joins", Fn: func(e *exp.Expression, ctx *optimizeContext) (*exp.Expression, error) {
		return EliminateJoins(e)
	}}

	RuleEliminateCTEs = Rule{Name: "eliminate_ctes", Fn: func(e *exp.Expression, ctx *optimizeContext) (*exp.Expression, error) {
		return EliminateCTEs(e)
	}}

	RuleQuoteIdentifiers = Rule{Name: "quote_identifiers", Fn: func(e *exp.Expression, ctx *optimizeContext) (*exp.Expression, error) {
		identify := true
		if ctx.opts.Identify != nil {
			identify = *ctx.opts.Identify
		}
		return QuoteIdentifiers(e, ctx.dialect, identify)
	}}

	RuleAnnotateTypes = Rule{Name: "annotate_types", Fn: func(e *exp.Expression, ctx *optimizeContext) (*exp.Expression, error) {
		return AnnotateTypes(e, ctx.schema, ctx.dialect)
	}}

	RuleCanonicalize = Rule{Name: "canonicalize", Fn: func(e *exp.Expression, ctx *optimizeContext) (*exp.Expression, error) {
		return Canonicalize(e, ctx.dialect)
	}}

	RuleSimplify = Rule{Name: "simplify", Fn: func(e *exp.Expression, ctx *optimizeContext) (*exp.Expression, error) {
		return Simplify(e, false, false, ctx.dialect)
	}}

	// RuleQualifyTables / RuleQualifyColumns are not part of the default
	// pipeline but mirror Python tests that pass custom rule lists.
	RuleQualifyTables = Rule{Name: "qualify_tables", Fn: func(e *exp.Expression, ctx *optimizeContext) (*exp.Expression, error) {
		return QualifyTables(e, ctx.db, ctx.catalog, nil, ctx.dialect, false)
	}}

	RuleQualifyColumns = Rule{Name: "qualify_columns", Fn: func(e *exp.Expression, ctx *optimizeContext) (*exp.Expression, error) {
		return QualifyColumns(e, ctx.schema, true, true, ctx.opts.InferSchema, false, ctx.dialect)
	}}
)

func boolPtrOf(b bool) *bool { return &b }

// Optimize mirrors optimizer.optimize: rewrite a sqlglot AST into an
// optimized form by running each rule in sequence. The expression is copied
// first, like Python's maybe_parse(expression, copy=True).
func Optimize(expression *exp.Expression, opts OptimizeOptions) (*exp.Expression, error) {
	sch, err := schema.EnsureSchema(opts.Schema, opts.Dialect)
	if err != nil {
		return nil, err
	}

	ctx := &optimizeContext{
		schema:  sch,
		db:      opts.DB,
		catalog: opts.Catalog,
		dialect: opts.Dialect,
		opts:    opts,
	}

	rules := opts.Rules
	if rules == nil {
		rules = Rules()
	}

	optimized := expression.Copy()
	for _, rule := range rules {
		optimized, err = rule.Fn(optimized, ctx)
		if err != nil {
			return nil, err
		}
	}

	return optimized, nil
}
