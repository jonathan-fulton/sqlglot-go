package sqlglot

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// loadTPCH returns the TPC-H query inputs from the optimizer fixtures.
func loadTPCH(b *testing.B) []string {
	_, file, _, _ := runtime.Caller(0)
	data, err := os.ReadFile(filepath.Join(filepath.Dir(file), "testdata", "fixtures", "optimizer", "tpc-h", "tpc-h.sql"))
	if err != nil {
		b.Fatal(err)
	}
	// The fixture is "input; expected;" pairs with leading "--" comment lines.
	var kept []string
	for _, line := range strings.Split(string(data), "\n") {
		if line != "" && !strings.HasPrefix(line, "--") {
			kept = append(kept, line)
		}
	}
	statements := strings.Split(strings.Join(kept, "\n"), ";")
	var inputs []string
	for i := 0; i+1 < len(statements); i += 2 {
		sql := strings.TrimSpace(statements[i])
		// strip "# meta" lines
		for strings.HasPrefix(sql, "#") {
			_, rest, _ := strings.Cut(sql, "\n")
			sql = strings.TrimSpace(rest)
		}
		if sql != "" {
			inputs = append(inputs, sql)
		}
	}
	if len(inputs) != 22 {
		b.Fatalf("expected 22 TPC-H inputs, got %d", len(inputs))
	}
	return inputs
}

func BenchmarkTokenizeTPCH(b *testing.B) {
	queries := loadTPCH(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, q := range queries {
			if _, err := Tokenize(q, Options{}); err != nil {
				b.Fatal(err)
			}
		}
	}
}

func BenchmarkParseTPCH(b *testing.B) {
	queries := loadTPCH(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, q := range queries {
			if _, err := Parse(q, Options{}); err != nil {
				b.Fatal(err)
			}
		}
	}
}

func BenchmarkTranspileTPCH(b *testing.B) {
	queries := loadTPCH(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, q := range queries {
			if _, err := Transpile(q, Options{}); err != nil {
				b.Fatal(err)
			}
		}
	}
}
