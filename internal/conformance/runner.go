package conformance

import (
	"bufio"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
)

// SkipList is the set of known-failing case keys for one category, loaded
// from testdata/skip/<category>.txt. A line containing just "*" skips the
// whole category. Lines are "key" or "key # reason"; '#'-prefixed lines and
// blank lines are ignored.
type SkipList struct {
	All  bool
	Keys map[string]bool
}

// LoadSkipList loads the skip list for a category; a missing file means
// nothing is skipped.
func LoadSkipList(category string) (*SkipList, error) {
	s := &SkipList{Keys: map[string]bool{}}
	path := TestdataPath("skip", strings.ReplaceAll(category, "/", "_")+".txt")
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return s, nil
	} else if err != nil {
		return nil, err
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		// Comments need "# " so SQL keys like "#x" stay representable.
		if line == "#" || strings.HasPrefix(line, "# ") {
			continue
		}
		line = strings.TrimRight(line, " \t")
		if line == "" {
			continue
		}
		if line == "*" {
			s.All = true
			continue
		}
		s.Keys[line] = true
	}
	return s, scanner.Err()
}

// skipKey escapes a case key for the line-based skip file format (trailing
// whitespace is not representable and is trimmed on both sides).
func skipKey(key string) string {
	return strings.TrimRight(strings.ReplaceAll(key, "\n", "\\n"), " \t")
}

// Case is a single conformance check. Key must be stable across runs (it is
// what skip lists match on). Run returns nil on pass.
type Case struct {
	Key string
	Run func() error
}

const maxReportedFailures = 25

// runSafely converts panics from not-yet-ported code paths into failures so
// one bad case doesn't kill the whole category.
func runSafely(run func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return run()
}

// RunCategory executes all cases in a category against its skip list,
// prints a PASSRATE summary line, and fails t if any non-skipped case fails.
func RunCategory(t *testing.T, category string, cases []Case) {
	t.Helper()
	skip, err := LoadSkipList(category)
	if err != nil {
		t.Fatalf("loading skip list for %s: %v", category, err)
	}

	updateSkip := os.Getenv("CONFORMANCE_UPDATE_SKIP") != ""

	var pass, fail, skipped int
	var failures []string
	var failingKeys []string
	for _, c := range cases {
		if !updateSkip && (skip.All || skip.Keys[skipKey(c.Key)]) {
			skipped++
			continue
		}
		if err := runSafely(c.Run); err != nil {
			fail++
			failingKeys = append(failingKeys, skipKey(c.Key))
			if len(failures) < maxReportedFailures {
				failures = append(failures, fmt.Sprintf("  %s: %v", c.Key, err))
			}
		} else {
			pass++
		}
	}

	if updateSkip {
		path := TestdataPath("skip", strings.ReplaceAll(category, "/", "_")+".txt")
		if fail == 0 {
			os.Remove(path)
		} else {
			sort.Strings(failingKeys)
			var b strings.Builder
			b.WriteString("# pending: known-failing cases for " + category + " (one key per line; shrink only)\n")
			for _, k := range failingKeys {
				b.WriteString(k)
				b.WriteString("\n")
			}
			if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		fmt.Printf("PASSRATE %-40s %5d/%-5d (updated skip list: %d entries)\n", category, pass, pass+fail, fail)
		return
	}

	total := len(cases)
	run := pass + fail
	rate := 100.0
	if run > 0 {
		rate = 100 * float64(pass) / float64(run)
	}
	fmt.Printf("PASSRATE %-40s %5d/%-5d (%.1f%%) skipped=%d total=%d\n",
		category, pass, run, rate, skipped, total)

	if fail > 0 {
		more := ""
		if fail > len(failures) {
			more = fmt.Sprintf("\n  ... and %d more", fail-len(failures))
		}
		t.Errorf("%s: %d failing cases:\n%s%s", category, fail, strings.Join(failures, "\n"), more)
	}
}
