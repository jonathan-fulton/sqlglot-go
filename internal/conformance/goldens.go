package conformance

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// GoldenToken is one token from a Python-generated token stream golden.
type GoldenToken struct {
	Type     string
	Text     string
	Line     int
	Col      int
	Start    int
	End      int
	Comments []string
}

// UnmarshalJSON decodes the compact array form
// [type, text, line, col, start, end, comments?].
func (g *GoldenToken) UnmarshalJSON(data []byte) error {
	var row []json.RawMessage
	if err := json.Unmarshal(data, &row); err != nil {
		return err
	}
	if len(row) < 6 {
		return fmt.Errorf("token row too short: %s", data)
	}
	fields := []any{&g.Type, &g.Text, &g.Line, &g.Col, &g.Start, &g.End}
	for i, dst := range fields {
		if err := json.Unmarshal(row[i], dst); err != nil {
			return err
		}
	}
	if len(row) > 6 {
		return json.Unmarshal(row[6], &g.Comments)
	}
	return nil
}

// TokenCase is one statement's golden token stream.
type TokenCase struct {
	SQL    string        `json:"sql"`
	Tokens []GoldenToken `json:"tokens"`
}

// ASTCase is one statement's golden serde AST dump.
type ASTCase struct {
	SQL string          `json:"sql"`
	AST json.RawMessage `json:"ast"`
}

// SQLCase is one statement's golden generated SQL.
type SQLCase struct {
	SQL       string `json:"sql"`
	Generated string `json:"generated"`
}

func loadJSONL[T any](path string) ([]T, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []T
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 1024*1024), 16*1024*1024)
	for scanner.Scan() {
		var v T
		if err := json.Unmarshal(scanner.Bytes(), &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, scanner.Err()
}

// LoadTokenGoldens loads testdata/tokens/<corpus>.jsonl.
func LoadTokenGoldens(corpus string) ([]TokenCase, error) {
	return loadJSONL[TokenCase](TestdataPath("tokens", corpus+".jsonl"))
}

// LoadASTGoldens loads testdata/ast/<corpus>.jsonl.
func LoadASTGoldens(corpus string) ([]ASTCase, error) {
	return loadJSONL[ASTCase](TestdataPath("ast", corpus+".jsonl"))
}

// LoadSQLGoldens loads testdata/sql/<corpus>.jsonl.
func LoadSQLGoldens(corpus string) ([]SQLCase, error) {
	return loadJSONL[SQLCase](TestdataPath("sql", corpus+".jsonl"))
}

// DialectCase is one extracted dialect test case (identity, read, or write).
type DialectCase struct {
	SQL            string `json:"sql"`
	WriteSQL       string `json:"write_sql"`
	InputDialect   string `json:"input_dialect"`
	InputSQL       string `json:"input_sql"`
	OutputDialect  string `json:"output_dialect"`
	OutputSQL      string `json:"output_sql"`
	Pretty         bool   `json:"pretty"`
	Identify       bool   `json:"identify"`
	Unsupported    bool   `json:"unsupported"`
	CommandWarning bool   `json:"command_warning"`
}

// DialectCorpus is the extracted test corpus for one dialect.
type DialectCorpus struct {
	Dialect  string        `json:"dialect"`
	Identity []DialectCase `json:"identity"`
	Read     []DialectCase `json:"read"`
	Write    []DialectCase `json:"write"`
}

// LoadDialectCorpus loads testdata/dialects/<name>.json.
func LoadDialectCorpus(name string) (*DialectCorpus, error) {
	data, err := os.ReadFile(TestdataPath("dialects", name+".json"))
	if err != nil {
		return nil, err
	}
	var corpus DialectCorpus
	if err := json.Unmarshal(data, &corpus); err != nil {
		return nil, err
	}
	return &corpus, nil
}

// DialectCorpora lists the dialect names with extracted corpora.
func DialectCorpora() ([]string, error) {
	matches, err := filepath.Glob(TestdataPath("dialects", "*.json"))
	if err != nil {
		return nil, err
	}
	var names []string
	for _, m := range matches {
		names = append(names, filepath.Base(m[:len(m)-len(".json")]))
	}
	return names, nil
}
