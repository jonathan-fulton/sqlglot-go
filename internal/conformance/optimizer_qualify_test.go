package conformance

import (
	"testing"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/optimizer"
	"github.com/jonathan-fulton/sqlglot-go/schema"
)

// optimizerTestSchema ports TestOptimizer.setUp's self.schema from Python
// tests/test_optimizer.py.
func optimizerTestSchema() map[string]any {
	return map[string]any{
		"x": map[string]any{
			"a": "INT",
			"b": "INT",
		},
		"y": map[string]any{
			"b": "INT",
			"c": "INT",
		},
		"z": map[string]any{
			"b": "INT",
			"c": "INT",
		},
		"w": map[string]any{
			"d": "TEXT",
			"e": "TEXT",
		},
		"temporal": map[string]any{
			"d": "DATE",
			"t": "DATETIME",
		},
		"structs": map[string]any{
			"one":      "STRUCT<a_1 INT, b_1 VARCHAR>",
			"nested_0": "STRUCT<a_1 INT, nested_1 STRUCT<a_2 INT, nested_2 STRUCT<a_3 INT>>>",
			"quoted":   `STRUCT<"foo bar" INT>`,
		},
		"t_bool": map[string]any{
			"a": "BOOLEAN",
		},
	}
}

func boolPtr(b bool) *bool { return &b }

// qualifyColumnsRule mirrors tests/test_optimizer.py's qualify_columns
// wrapper: the full qualify pipeline with infer_schema=True and
// identify=False.
func qualifyColumnsRule(sch any) OptimizerRuleFunc {
	return func(e *exp.Expression, meta map[string]string, dialectName string) (*exp.Expression, error) {
		return optimizer.Qualify(e, optimizer.QualifyOptions{
			Dialect:                dialectName,
			Schema:                 sch,
			InferSchema:            boolPtr(true),
			ValidateQualifyColumns: boolPtr(MetaBool(meta["validate_qualify_columns"], true)),
			Identify:               boolPtr(false),
		})
	}
}

func TestOptimizerNormalizeIdentifiers(t *testing.T) {
	RunOptimizerFixture(t, "normalize_identifiers", false,
		func(e *exp.Expression, meta map[string]string, dialectName string) (*exp.Expression, error) {
			return optimizer.NormalizeIdentifiers(e, dialectName)
		})
}

func TestOptimizerQuoteIdentifiers(t *testing.T) {
	RunOptimizerFixture(t, "quote_identifiers", false,
		func(e *exp.Expression, meta map[string]string, dialectName string) (*exp.Expression, error) {
			return optimizer.QuoteIdentifiers(e, dialectName, true)
		})
}

func TestOptimizerQualifyTables(t *testing.T) {
	RunOptimizerFixture(t, "qualify_tables", false,
		func(e *exp.Expression, meta map[string]string, dialectName string) (*exp.Expression, error) {
			return optimizer.QualifyTables(
				e,
				"db",
				"c",
				nil,
				dialectName,
				MetaBool(meta["canonicalize_table_aliases"], false),
			)
		})
}

func TestOptimizerIsolateTableSelects(t *testing.T) {
	RunOptimizerFixture(t, "isolate_table_selects", false,
		func(e *exp.Expression, meta map[string]string, dialectName string) (*exp.Expression, error) {
			return optimizer.IsolateTableSelects(e, optimizerTestSchema(), dialectName)
		})
}

func TestOptimizerQualifyColumns(t *testing.T) {
	RunOptimizerFixture(t, "qualify_columns", false, qualifyColumnsRule(optimizerTestSchema()))
}

func TestOptimizerQualifyColumnsDDL(t *testing.T) {
	RunOptimizerFixture(t, "qualify_columns_ddl", false, qualifyColumnsRule(optimizerTestSchema()))
}

func TestOptimizerQualifyColumnsWithInvisible(t *testing.T) {
	// Python: MappingSchema(self.schema, visible={"x": {"a"}, "y": {"b"}, "z": {"b"}})
	visible := schema.NewMapping()
	visible.Set("x", []string{"a"})
	visible.Set("y", []string{"b"})
	visible.Set("z", []string{"b"})
	sch, err := schema.NewMappingSchema(schema.FromMap(optimizerTestSchema()), visible, "", true, nil)
	if err != nil {
		t.Fatal(err)
	}
	RunOptimizerFixture(t, "qualify_columns__with_invisible", false, qualifyColumnsRule(sch))
}

// TestOptimizerQualifyColumnsInvalid ports test_qualify_columns__invalid:
// each fixture must raise an OptimizeError/SchemaError during qualification
// or validation.
func TestOptimizerQualifyColumnsInvalid(t *testing.T) {
	fixtures, err := LoadSQLFixtures("optimizer/qualify_columns__invalid.sql")
	if err != nil {
		t.Fatal(err)
	}

	for _, sql := range fixtures {
		expression, err := parseOneWithDialect(sql, "")
		if err != nil {
			t.Errorf("parse error for %q: %v", sql, err)
			continue
		}

		qualified, err := optimizer.QualifyColumns(expression, optimizerTestSchema(), true, true, nil, false, "")
		if err == nil {
			_, err = optimizer.ValidateQualifyColumns(qualified, sql)
		}
		if err == nil {
			t.Errorf("expected an optimize error for %q", sql)
		}
	}
}
