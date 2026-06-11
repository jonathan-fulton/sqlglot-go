package conformance

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/generator"
	"github.com/jonathan-fulton/sqlglot-go/optimizer"
	"github.com/jonathan-fulton/sqlglot-go/parser"
)

// typeSQL renders a DataType expression in a dialect (Python's
// `dtype.sql(dialect)`).
func typeSQL(dtype *exp.Expression, dialectName string) (string, error) {
	if dtype == nil {
		return "", fmt.Errorf("expression has no type")
	}
	g, err := generator.New(dialectName, generator.Options{})
	if err != nil {
		return "", err
	}
	return g.Generate(dtype, true)
}

// checkAnnotatedType compares an annotated expression's type against the
// expected type string, mirroring the assertions of test_annotate_types /
// test_annotate_funcs:
//
//	result.type.sql(dialect) == exp.DataType.build(expected, dialect).sql(dialect)
func checkAnnotatedType(result *exp.Expression, expected, dialectName string) error {
	actualSQL, err := typeSQL(result.Type(), dialectName)
	if err != nil {
		return err
	}
	expectedType, err := parser.ParseDataType(expected, dialectName)
	if err != nil {
		return err
	}
	expectedSQL, err := typeSQL(expectedType, dialectName)
	if err != nil {
		return err
	}
	if actualSQL != expectedSQL {
		return fmt.Errorf("got %q, want %q", actualSQL, expectedSQL)
	}
	return nil
}

// TestOptimizerAnnotateTypes mirrors tests/test_optimizer.py
// test_annotate_types: the fixture's expected side is the TYPE of the
// annotated root expression, not generated SQL.
func TestOptimizerAnnotateTypes(t *testing.T) {
	pairs, err := LoadSQLFixturePairs("optimizer/annotate_types.sql")
	if err != nil {
		t.Fatal(err)
	}

	var cases []Case
	for i, p := range pairs {
		title := p.Meta["title"]
		if title == "" {
			title = fmt.Sprintf("%d, %s", i+1, p.SQL)
		}
		cases = append(cases, Case{Key: title, Run: func() error {
			dialectName := p.Meta["dialect"]
			expression, err := parseOneWithDialect(p.SQL, dialectName)
			if err != nil {
				return err
			}
			result, err := optimizer.AnnotateTypes(expression, nil, dialectName)
			if err != nil {
				return err
			}
			return checkAnnotatedType(result, p.Expected, dialectName)
		}})
	}
	RunCategory(t, "optimizer/annotate_types", cases)
}

// TestOptimizerAnnotateFunctions mirrors tests/test_optimizer.py
// test_annotate_funcs: each fixture's SQL is a projection that gets wrapped
// in "SELECT ... FROM tbl" and annotated against a fixed schema; the
// expected side is the type of the first projection. A fixture's dialect
// meta may be a comma-separated list; all dialects run within one case.
func TestOptimizerAnnotateFunctions(t *testing.T) {
	testSchema := map[string]any{
		"tbl": map[string]any{
			"bin_col":       "BINARY",
			"str_col":       "STRING",
			"bignum_col":    "BIGNUMERIC",
			"date_col":      "DATE",
			"decfloat_col":  "DECFLOAT",
			"float_col":     "FLOAT",
			"timestamp_col": "TIMESTAMP",
			"double_col":    "DOUBLE",
			"bigint_col":    "BIGINT",
			"obj_col":       "OBJECT",
			"int_col":       "INT",
			"bool_col":      "BOOLEAN",
			"bytes_col":     "BYTES",
			"interval_col":  "INTERVAL",
			"array_col":     "ARRAY<STRING>",
		},
	}

	pairs, err := LoadSQLFixturePairs("optimizer/annotate_functions.sql")
	if err != nil {
		t.Fatal(err)
	}

	var cases []Case
	for i, p := range pairs {
		title := p.Meta["title"]
		if title == "" {
			title = fmt.Sprintf("%d, %s", i+1, p.SQL)
		}
		cases = append(cases, Case{Key: title, Run: func() error {
			sql := "SELECT " + p.SQL + " FROM tbl"

			for _, dialectName := range strings.Split(p.Meta["dialect"], ", ") {
				expression, err := parseOneWithDialect(sql, dialectName)
				if err != nil {
					return fmt.Errorf("[%s] %w", dialectName, err)
				}
				annotated, err := optimizer.AnnotateTypes(expression, testSchema, dialectName)
				if err != nil {
					return fmt.Errorf("[%s] %w", dialectName, err)
				}
				selects := annotated.Expressions()
				if len(selects) == 0 {
					return fmt.Errorf("[%s] no projections", dialectName)
				}
				if err := checkAnnotatedType(selects[0], p.Expected, dialectName); err != nil {
					return fmt.Errorf("[%s] %w", dialectName, err)
				}
			}
			return nil
		}})
	}
	RunCategory(t, "optimizer/annotate_functions", cases)
}
