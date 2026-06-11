package conformance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	sqlglot "github.com/jonathan-fulton/sqlglot-go"
)

// canonicalJSON re-marshals raw JSON with sorted object keys and verbatim
// numbers so Python and Go encodings compare equal.
func canonicalJSON(raw []byte) (string, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return "", err
	}
	out, err := json.Marshal(v)
	return string(out), err
}

// tokenCorpora returns corpus name -> tokenizer dialect for every token
// golden file on disk.
func tokenCorpora(t *testing.T) map[string]string {
	t.Helper()
	matches, err := filepath.Glob(TestdataPath("tokens", "*.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	corpora := map[string]string{}
	for _, m := range matches {
		corpus := strings.TrimSuffix(filepath.Base(m), ".jsonl")
		dialect := ""
		if name, ok := strings.CutPrefix(corpus, "dialect_"); ok && name != "sqlglot" {
			dialect = name
		}
		corpora[corpus] = dialect
	}
	return corpora
}

func TestConformanceTokens(t *testing.T) {
	for corpus, dialect := range tokenCorpora(t) {
		goldens, err := LoadTokenGoldens(corpus)
		if err != nil {
			t.Fatal(err)
		}
		var cases []Case
		for _, g := range goldens {
			cases = append(cases, tokenCase(g, dialect))
		}
		RunCategory(t, "tokens/"+corpus, cases)
	}
}

func tokenCase(g TokenCase, dialect string) Case {
	return Case{Key: g.SQL, Run: func() error {
		toks, err := sqlglot.Tokenize(g.SQL, sqlglot.Options{Read: dialect})
		if err != nil {
			return err
		}
		if len(toks) != len(g.Tokens) {
			return fmt.Errorf("got %d tokens, want %d", len(toks), len(g.Tokens))
		}
		for i, want := range g.Tokens {
			got := toks[i]
			if got.Type.String() != want.Type || got.Text != want.Text ||
				got.Line != want.Line || got.Col != want.Col ||
				got.Start != want.Start || got.End != want.End {
				return fmt.Errorf("token %d: got %s %q @%d:%d[%d-%d], want %s %q @%d:%d[%d-%d]",
					i, got.Type, got.Text, got.Line, got.Col, got.Start, got.End,
					want.Type, want.Text, want.Line, want.Col, want.Start, want.End)
			}
			if len(got.Comments) != len(want.Comments) {
				return fmt.Errorf("token %d: got %d comments, want %d", i, len(got.Comments), len(want.Comments))
			}
			for j := range want.Comments {
				if got.Comments[j] != want.Comments[j] {
					return fmt.Errorf("token %d comment %d: got %q, want %q", i, j, got.Comments[j], want.Comments[j])
				}
			}
		}
		return nil
	}}
}

func TestConformanceAST(t *testing.T) {
	goldens, err := LoadASTGoldens("identity")
	if err != nil {
		t.Fatal(err)
	}
	var cases []Case
	for _, g := range goldens {
		cases = append(cases, Case{Key: g.SQL, Run: func() error {
			gotRaw, err := parseDump(g.SQL, "")
			if err != nil {
				return err
			}
			got, err := canonicalJSON(gotRaw)
			if err != nil {
				return err
			}
			want, err := canonicalJSON(g.AST)
			if err != nil {
				return err
			}
			if got != want {
				return fmt.Errorf("AST mismatch\n got: %s\nwant: %s", got, want)
			}
			return nil
		}})
	}
	RunCategory(t, "ast/identity", cases)
}

func TestConformanceGeneratedSQL(t *testing.T) {
	goldens, err := LoadSQLGoldens("identity")
	if err != nil {
		t.Fatal(err)
	}
	var cases []Case
	for _, g := range goldens {
		cases = append(cases, Case{Key: g.SQL, Run: func() error {
			out, err := sqlglot.Transpile(g.SQL, sqlglot.Options{})
			if err != nil {
				return err
			}
			if len(out) != 1 {
				return fmt.Errorf("got %d statements, want 1", len(out))
			}
			if out[0] != g.Generated {
				return fmt.Errorf("got %q, want %q", out[0], g.Generated)
			}
			return nil
		}})
	}
	RunCategory(t, "sql/identity", cases)
}

func TestConformancePretty(t *testing.T) {
	pairs, err := LoadSQLFixturePairs("pretty.sql")
	if err != nil {
		t.Fatal(err)
	}
	var cases []Case
	for _, p := range pairs {
		cases = append(cases, Case{Key: p.SQL, Run: func() error {
			out, err := sqlglot.Transpile(p.SQL, sqlglot.Options{Pretty: true})
			if err != nil {
				return err
			}
			if len(out) != 1 {
				return fmt.Errorf("got %d statements, want 1", len(out))
			}
			if out[0] != p.Expected {
				return fmt.Errorf("pretty mismatch\n got: %q\nwant: %q", out[0], p.Expected)
			}
			return nil
		}})
	}
	RunCategory(t, "pretty", cases)
}

func dialectCaseKey(kind string, c DialectCase) string {
	switch kind {
	case "read":
		return c.InputDialect + " -> " + c.SQL
	case "write":
		return c.SQL + " -> " + c.OutputDialect
	default:
		return c.SQL
	}
}

func TestConformanceDialects(t *testing.T) {
	names, err := DialectCorpora()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		corpus, err := LoadDialectCorpus(name)
		if err != nil {
			t.Fatal(err)
		}
		dialect := corpus.Dialect
		var cases []Case
		for _, c := range corpus.Identity {
			want := c.WriteSQL
			if want == "" {
				want = c.SQL
			}
			cases = append(cases, Case{Key: dialectCaseKey("identity", c), Run: func() error {
				return checkTranspile(c.SQL, want, sqlglot.Options{
					Read: dialect, Write: dialect, Pretty: c.Pretty, Identify: c.Identify,
				})
			}})
		}
		for _, c := range corpus.Read {
			cases = append(cases, Case{Key: dialectCaseKey("read", c), Run: func() error {
				return checkTranspile(c.InputSQL, c.SQL, sqlglot.Options{
					Read: c.InputDialect, Write: dialect, Pretty: c.Pretty, Identify: c.Identify,
				})
			}})
		}
		for _, c := range corpus.Write {
			if c.Unsupported {
				continue // requires ErrorLevel.RAISE semantics; revisit later
			}
			cases = append(cases, Case{Key: dialectCaseKey("write", c), Run: func() error {
				return checkTranspile(c.SQL, c.OutputSQL, sqlglot.Options{
					Read: dialect, Write: c.OutputDialect, Pretty: c.Pretty, Identify: c.Identify,
				})
			}})
		}
		RunCategory(t, "dialects/"+name, cases)
	}
}

func checkTranspile(sql, want string, opts sqlglot.Options) error {
	out, err := sqlglot.Transpile(sql, opts)
	if err != nil {
		return err
	}
	if len(out) != 1 {
		return fmt.Errorf("got %d statements, want 1", len(out))
	}
	if out[0] != want {
		return fmt.Errorf("got %q, want %q", out[0], want)
	}
	return nil
}
