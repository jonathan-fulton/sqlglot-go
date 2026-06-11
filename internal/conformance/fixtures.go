package conformance

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Root returns the repository root (the directory containing testdata/).
func Root() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Dir(filepath.Dir(filepath.Dir(file)))
}

// TestdataPath joins parts under <repo>/testdata.
func TestdataPath(parts ...string) string {
	return filepath.Join(append([]string{Root(), "testdata"}, parts...)...)
}

// filterComments mirrors tests/helpers.py _filter_comments: drops empty lines
// and lines starting with "--".
func filterComments(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if line != "" && !strings.HasPrefix(line, "--") {
			out = append(out, line)
		}
	}
	return out
}

// extractMeta mirrors tests/helpers.py _extract_meta: leading "# key: value"
// lines are stripped from sql and returned as a map.
func extractMeta(sql string) (string, map[string]string) {
	meta := map[string]string{}
	lines := strings.Split(sql, "\n")
	i := 0
	for i < len(lines) && strings.HasPrefix(lines[i], "#") {
		key, val, _ := strings.Cut(lines[i], ":")
		meta[strings.TrimSpace(strings.TrimLeft(key, "#"))] = strings.TrimSpace(val)
		i++
	}
	return strings.Join(lines[i:], "\n"), meta
}

// LoadSQLFixtures yields one SQL statement per non-comment line
// (tests/helpers.py load_sql_fixtures).
func LoadSQLFixtures(filename string) ([]string, error) {
	data, err := os.ReadFile(TestdataPath("fixtures", filename))
	if err != nil {
		return nil, err
	}
	return filterComments(string(data)), nil
}

// Pair is one input/expected pair from a ";"-separated fixture file.
type Pair struct {
	Meta     map[string]string
	SQL      string
	Expected string
}

// LoadSQLFixturePairs mirrors tests/helpers.py load_sql_fixture_pairs.
func LoadSQLFixturePairs(filename string) ([]Pair, error) {
	data, err := os.ReadFile(TestdataPath("fixtures", filename))
	if err != nil {
		return nil, err
	}
	statements := strings.Split(strings.Join(filterComments(string(data)), "\n"), ";")
	var pairs []Pair
	for i := 0; i+1 < len(statements); i += 2 {
		sql, meta := extractMeta(strings.TrimSpace(statements[i]))
		pairs = append(pairs, Pair{
			Meta:     meta,
			SQL:      sql,
			Expected: strings.TrimSpace(statements[i+1]),
		})
	}
	return pairs, nil
}
