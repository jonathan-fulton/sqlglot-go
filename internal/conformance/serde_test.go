package conformance

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// TestConformanceSerde round-trips every Python golden AST dump through
// exp.Load -> exp.Dump and requires the result to be identical. This proves
// the node model (kind catalog, ordered args, meta/comments/type handling)
// independently of the parser.
func TestConformanceSerde(t *testing.T) {
	matches, err := filepath.Glob(TestdataPath("ast", "*.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range matches {
		corpus := strings.TrimSuffix(filepath.Base(m), ".jsonl")
		goldens, err := LoadASTGoldens(corpus)
		if err != nil {
			t.Fatal(err)
		}
		var cases []Case
		for _, g := range goldens {
			cases = append(cases, Case{Key: g.SQL, Run: func() error {
				loaded, err := exp.LoadJSON(g.AST)
				if err != nil {
					return err
				}
				expression, ok := loaded.(*exp.Expression)
				if !ok {
					return fmt.Errorf("loaded %T, want *exp.Expression", loaded)
				}
				dumped, err := json.Marshal(exp.Dump(expression))
				if err != nil {
					return err
				}
				got, err := canonicalJSON(dumped)
				if err != nil {
					return err
				}
				want, err := canonicalJSON(g.AST)
				if err != nil {
					return err
				}
				if got != want {
					return fmt.Errorf("serde roundtrip mismatch\n got: %.400s\nwant: %.400s", got, want)
				}
				return nil
			}})
		}
		RunCategory(t, "serde/"+corpus, cases)
	}
}
