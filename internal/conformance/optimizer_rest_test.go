package conformance

import (
	"testing"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/optimizer"
)

// TestOptimizerEliminateCTEs mirrors tests/test_optimizer.py test_eliminate_ctes.
func TestOptimizerEliminateCTEs(t *testing.T) {
	RunOptimizerFixture(t, "eliminate_ctes", true,
		func(e *exp.Expression, meta map[string]string, dialectName string) (*exp.Expression, error) {
			return optimizer.EliminateCTEs(e)
		})
}

// TestOptimizerEliminateJoins mirrors test_eliminate_joins.
func TestOptimizerEliminateJoins(t *testing.T) {
	RunOptimizerFixture(t, "eliminate_joins", true,
		func(e *exp.Expression, meta map[string]string, dialectName string) (*exp.Expression, error) {
			return optimizer.EliminateJoins(e)
		})
}

// TestOptimizerEliminateSubqueries mirrors test_eliminate_subqueries.
func TestOptimizerEliminateSubqueries(t *testing.T) {
	RunOptimizerFixture(t, "eliminate_subqueries", false,
		func(e *exp.Expression, meta map[string]string, dialectName string) (*exp.Expression, error) {
			return optimizer.EliminateSubqueries(e)
		})
}

// TestOptimizerOptimizeJoins mirrors test_optimize_joins.
func TestOptimizerOptimizeJoins(t *testing.T) {
	RunOptimizerFixture(t, "optimize_joins", false,
		func(e *exp.Expression, meta map[string]string, dialectName string) (*exp.Expression, error) {
			return optimizer.OptimizeJoins(e)
		})
}

// TestOptimizerPushdownPredicates mirrors test_pushdown_predicates.
func TestOptimizerPushdownPredicates(t *testing.T) {
	RunOptimizerFixture(t, "pushdown_predicates", false,
		func(e *exp.Expression, meta map[string]string, dialectName string) (*exp.Expression, error) {
			return optimizer.PushdownPredicates(e, dialectName)
		})
}

// TestOptimizerPushdownProjections mirrors test_pushdown_projection: the
// fixture wrapper runs qualify_tables, qualify_columns(infer_schema=True)
// then pushdown_projections with the class schema.
func TestOptimizerPushdownProjections(t *testing.T) {
	RunOptimizerFixture(t, "pushdown_projections", false,
		func(e *exp.Expression, meta map[string]string, dialectName string) (*exp.Expression, error) {
			// The Python wrapper calls qualify_tables without a dialect.
			e, err := optimizer.QualifyTables(e, "", "", nil, "", false)
			if err != nil {
				return nil, err
			}
			e, err = optimizer.QualifyColumns(e, optimizerTestSchema(), true, true, boolPtr(true), false, dialectName)
			if err != nil {
				return nil, err
			}
			return optimizer.PushdownProjections(e, optimizerTestSchema(), true, dialectName)
		})
}

// TestOptimizerPushdownCTEAliasColumns mirrors test_pushdown_cte_alias_columns.
func TestOptimizerPushdownCTEAliasColumns(t *testing.T) {
	RunOptimizerFixture(t, "pushdown_cte_alias_columns", false,
		func(e *exp.Expression, meta map[string]string, dialectName string) (*exp.Expression, error) {
			optimizer.PushdownCTEAliasColumns(optimizer.BuildScope(e))
			return e, nil
		})
}

// TestOptimizerMergeSubqueries mirrors test_merge_subqueries (the SQL
// comparison side; the duckdb execution checks are Python-only). The fixture
// wrapper is optimize with rules [qualify_tables, qualify_columns,
// merge_subqueries] and the class schema.
func TestOptimizerMergeSubqueries(t *testing.T) {
	RunOptimizerFixture(t, "merge_subqueries", false,
		func(e *exp.Expression, meta map[string]string, dialectName string) (*exp.Expression, error) {
			opts := optimizer.OptimizeOptions{
				Schema:  optimizerTestSchema(),
				Dialect: dialectName,
				Rules: []optimizer.Rule{
					optimizer.RuleQualifyTables,
					optimizer.RuleQualifyColumns,
					optimizer.RuleMergeSubqueries,
				},
			}
			if v := meta["leave_tables_isolated"]; v != "" {
				opts.LeaveTablesIsolated = boolPtr(MetaBool(v, false))
			}
			return optimizer.Optimize(e, opts)
		})
}

// TestOptimizerUnnestSubqueries mirrors test_unnest_subqueries.
func TestOptimizerUnnestSubqueries(t *testing.T) {
	RunOptimizerFixture(t, "unnest_subqueries", false,
		func(e *exp.Expression, meta map[string]string, dialectName string) (*exp.Expression, error) {
			return optimizer.UnnestSubqueries(e)
		})
}

// TestOptimizerCanonicalize mirrors test_canonicalize: optimize with rules
// [qualify, quote_identifiers, annotate_types, canonicalize] and the class
// schema.
func TestOptimizerCanonicalize(t *testing.T) {
	RunOptimizerFixture(t, "canonicalize", false,
		func(e *exp.Expression, meta map[string]string, dialectName string) (*exp.Expression, error) {
			return optimizer.Optimize(e, optimizer.OptimizeOptions{
				Schema:  optimizerTestSchema(),
				Dialect: dialectName,
				Rules: []optimizer.Rule{
					optimizer.RuleQualify,
					optimizer.RuleQuoteIdentifiers,
					optimizer.RuleAnnotateTypes,
					optimizer.RuleCanonicalize,
				},
			})
		})
}

// TestOptimizerCanonicalizeInternalNames mirrors
// test_canonicalize_internal_names: qualify (with catalog "c", db "db" and an
// extended schema) then canonicalize_internal_names.
func TestOptimizerCanonicalizeInternalNames(t *testing.T) {
	sch := optimizerTestSchema()
	sch["jtbl"] = map[string]any{"j": "JSON"}
	sch["pvt"] = map[string]any{"c": "TEXT", "v": "INT"}

	RunOptimizerFixture(t, "canonicalize_internal_names", false,
		func(e *exp.Expression, meta map[string]string, dialectName string) (*exp.Expression, error) {
			opts := optimizer.QualifyOptions{
				Dialect: dialectName,
				Schema:  sch,
				Catalog: "c",
				DB:      "db",
			}
			if v := meta["validate_qualify_columns"]; v != "" {
				opts.ValidateQualifyColumns = boolPtr(MetaBool(v, true))
			}
			qualified, err := optimizer.Qualify(e, opts)
			if err != nil {
				return nil, err
			}
			return optimizer.CanonicalizeInternalNames(qualified)
		})
}

// optimizeRule builds the full default-pipeline optimize() invocation used by
// the "optimizer" fixture and the TPC suites.
func optimizeRule(sch any, inferSchema *bool) OptimizerRuleFunc {
	return func(e *exp.Expression, meta map[string]string, dialectName string) (*exp.Expression, error) {
		opts := optimizer.OptimizeOptions{
			Schema:      sch,
			Dialect:     dialectName,
			InferSchema: inferSchema,
		}
		if v := meta["leave_tables_isolated"]; v != "" {
			opts.LeaveTablesIsolated = boolPtr(MetaBool(v, false))
		}
		if v := meta["validate_qualify_columns"]; v != "" {
			opts.ValidateQualifyColumns = boolPtr(MetaBool(v, true))
		}
		return optimizer.Optimize(e, opts)
	}
}

// TestOptimizerOptimize mirrors test_optimize: the full RULES pipeline with
// pretty output and the schema defined in the test.
func TestOptimizerOptimize(t *testing.T) {
	schema := map[string]any{
		"x": map[string]any{"a": "INT", "b": "INT"},
		"y": map[string]any{"b": "INT", "c": "INT"},
		"z": map[string]any{"a": "INT", "c": "INT"},
		"u": map[string]any{"f": "INT", "g": "INT", "h": "TEXT"},
	}
	RunOptimizerFixture(t, "optimizer", true, optimizeRule(schema, boolPtr(true)))
}

// TestOptimizerTPCH mirrors test_tpch: optimize each TPC-H query with the
// TPC-H schema and compare pretty output pairs.
func TestOptimizerTPCH(t *testing.T) {
	RunOptimizerFixtureCategory(t, "tpc-h/tpc-h", "optimizer/tpc-h", true, optimizeRule(tpchSchema, nil))
}

// TestOptimizerTPCDS mirrors test_tpcds: optimize each TPC-DS query with the
// TPC-DS schema and compare pretty output pairs.
func TestOptimizerTPCDS(t *testing.T) {
	RunOptimizerFixtureCategory(t, "tpc-ds/tpc-ds", "optimizer/tpc-ds", true, optimizeRule(tpcdsSchema, nil))
}
