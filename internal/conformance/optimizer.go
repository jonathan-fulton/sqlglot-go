package conformance

import (
	"fmt"
	"strings"
	"testing"

	sqlglot "github.com/jonathan-fulton/sqlglot-go"
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/generator"
	"github.com/jonathan-fulton/sqlglot-go/parser"
)

// OptimizerRuleFunc applies one optimizer rule for a fixture case. meta holds
// the fixture's "# key: value" lines (dialect, validate_qualify_columns,
// leave_tables_isolated, ...).
type OptimizerRuleFunc func(e *exp.Expression, meta map[string]string, dialectName string) (*exp.Expression, error)

// RunOptimizerFixture checks one optimizer fixture file against a rule,
// mirroring Python tests/test_optimizer.py check_file: parse each pair's
// input with the meta dialect, run the rule, generate with the same dialect,
// compare strings. The category is "optimizer/<fixture>".
func RunOptimizerFixture(t *testing.T, fixture string, pretty bool, rule OptimizerRuleFunc) {
	t.Helper()
	RunOptimizerFixtureCategory(t, fixture, "optimizer/"+fixture, pretty, rule)
}

// RunOptimizerFixtureCategory is RunOptimizerFixture with an explicit
// category name (used by the TPC suites, whose fixture files live in
// subdirectories: fixture "tpc-h/tpc-h" reports as category "optimizer/tpc-h").
func RunOptimizerFixtureCategory(t *testing.T, fixture, category string, pretty bool, rule OptimizerRuleFunc) {
	t.Helper()
	pairs, err := LoadSQLFixturePairs("optimizer/" + fixture + ".sql")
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
			optimized, err := rule(expression, p.Meta, dialectName)
			if err != nil {
				return err
			}
			g, err := generator.New(dialectName, generator.Options{Pretty: pretty})
			if err != nil {
				return err
			}
			actual, err := g.Generate(optimized, true)
			if err != nil {
				return err
			}
			if actual != p.Expected {
				return fmt.Errorf("got %q, want %q", actual, p.Expected)
			}
			return validateParentLinks(optimized)
		}})
	}
	RunCategory(t, category, cases)
}

func parseOneWithDialect(sql, dialectName string) (*exp.Expression, error) {
	// Strip Python's "name, key=value" dialect settings for the tokenizer and
	// parser (the generator and optimizer rules handle them on their own).
	baseDialect, _, _ := strings.Cut(dialectName, ",")
	baseDialect = strings.TrimSpace(baseDialect)
	toks, err := sqlglot.Tokenize(sql, sqlglot.Options{Read: baseDialect})
	if err != nil {
		return nil, err
	}
	p, err := parser.New(baseDialect)
	if err != nil {
		return nil, err
	}
	statements, err := p.Parse(toks, sql)
	if err != nil {
		return nil, err
	}
	if len(statements) == 0 || statements[0] == nil {
		return nil, fmt.Errorf("no statement parsed")
	}
	return statements[0], nil
}

// validateParentLinks mirrors the Python harness's arg_key/parent integrity
// walk over the optimized tree.
func validateParentLinks(e *exp.Expression) error {
	var problem error
	e.BFS(nil, func(node *exp.Expression) bool {
		for _, key := range node.ArgKeys() {
			switch v := node.Get(key).(type) {
			case *exp.Expression:
				if v.ArgKey() != key || v.Parent() != node {
					problem = fmt.Errorf("broken parent link at %s.%s", node.Kind(), key)
					return false
				}
			case []any:
				for _, item := range v {
					if x, ok := item.(*exp.Expression); ok {
						if x.ArgKey() != key || x.Parent() != node {
							problem = fmt.Errorf("broken parent link at %s.%s[]", node.Kind(), key)
							return false
						}
					}
				}
			}
		}
		return true
	})
	return problem
}

// MetaBool mirrors tests/helpers.py string_to_bool for fixture meta values.
func MetaBool(value string, missing bool) bool {
	if value == "" {
		return missing
	}
	lower := strings.ToLower(value)
	return lower == "true" || lower == "1"
}
