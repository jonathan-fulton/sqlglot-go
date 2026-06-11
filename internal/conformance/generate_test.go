package conformance

import (
	"fmt"
	"testing"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/generator"
)

// TestConformanceGenerateFromAST loads Python golden ASTs (no parser
// involved) and requires Generate to reproduce Python's generated SQL
// byte-for-byte. This isolates generator correctness from the parser.
func TestConformanceGenerateFromAST(t *testing.T) {
	asts, err := LoadASTGoldens("identity")
	if err != nil {
		t.Fatal(err)
	}
	sqls, err := LoadSQLGoldens("identity")
	if err != nil {
		t.Fatal(err)
	}
	generated := map[string]string{}
	for _, s := range sqls {
		generated[s.SQL] = s.Generated
	}

	var cases []Case
	for _, g := range asts {
		want, ok := generated[g.SQL]
		if !ok {
			continue
		}
		cases = append(cases, Case{Key: g.SQL, Run: func() error {
			loaded, err := exp.LoadJSON(g.AST)
			if err != nil {
				return err
			}
			expression, ok := loaded.(*exp.Expression)
			if !ok {
				return fmt.Errorf("loaded %T", loaded)
			}
			gen, err := generator.New("", generator.Options{})
			if err != nil {
				return err
			}
			got, err := gen.Generate(expression, true)
			if err != nil {
				return err
			}
			if got != want {
				return fmt.Errorf("got %q, want %q", got, want)
			}
			return nil
		}})
	}
	RunCategory(t, "gen/identity", cases)
}
