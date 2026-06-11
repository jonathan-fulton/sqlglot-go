package conformance

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/jonathan-fulton/sqlglot-go/generator"
	"github.com/jonathan-fulton/sqlglot-go/jsonpath"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// ctsOverrides mirrors tests/test_jsonpath.py test_cts_file's overrides: the
// sqlglot json path generator rewrites paths to a normal form.
var ctsOverrides = map[string]string{
	"$.\u263A":            "$[\"\u263A\"]",
	`$['a',1]`:            `$["a",1]`,
	`$[*,'a']`:            `$[*,"a"]`,
	`$..['a','d']`:        `$..["a","d"]`,
	`$[1, ?@.a=='b', 1:]`: `$[1,?@.a=='b', 1:]`,
	`$["a"]`:              `$.a`,
	`$["c"]`:              `$.c`,
	`$['a']`:              `$.a`,
	`$['c']`:              `$.c`,
	`$[' ']`:              `$[" "]`,
	`$['\'']`:             `$["'"]`,
	`$['\\']`:             `$["\\"]`,
	`$['\/']`:             `$["\/"]`,
	`$['\b']`:             `$["\b"]`,
	`$['\f']`:             `$["\f"]`,
	`$['\n']`:             `$["\n"]`,
	`$['\r']`:             `$["\r"]`,
	`$['\t']`:             `$["\t"]`,
	`$['\u263A']`:         `$["\u263A"]`,
	`$['\u263a']`:         `$["\u263a"]`,
	`$['\uD834\uDD1E']`:   `$["\uD834\uDD1E"]`,
	`$['\uD83D\uDE00']`:   `$["\uD83D\uDE00"]`,
	`$['']`:               `$[""]`,
	`$[? @.a]`:            `$[?@.a]`,
	"$[?\n@.a]":           `$[?@.a]`,
	"$[?\t@.a]":           `$[?@.a]`,
	"$[?\r@.a]":           `$[?@.a]`,
	`$[? (@.a)]`:          `$[?(@.a)]`,
	"$[?\n(@.a)]":         `$[?(@.a)]`,
	"$[?\t(@.a)]":         `$[?(@.a)]`,
	"$[?\r(@.a)]":         `$[?(@.a)]`,
	`$[ ?@.a]`:            `$[?@.a]`,
	"$[\n?@.a]":           `$[?@.a]`,
	"$[\t?@.a]":           `$[?@.a]`,
	"$[\r?@.a]":           `$[?@.a]`,
	`$ ['a']`:             `$.a`,
	"$\n['a']":            `$.a`,
	"$\t['a']":            `$.a`,
	"$\r['a']":            `$.a`,
	`$['a'] ['b']`:        `$.a.b`,
	"$['a'] \n['b']":      `$.a.b`,
	"$['a'] \t['b']":      `$.a.b`,
	"$['a'] \r['b']":      `$.a.b`,
	`$ .a`:                `$.a`,
	"$\n.a":               `$.a`,
	"$\t.a":               `$.a`,
	"$\r.a":               `$.a`,
	`$[ 'a']`:             `$.a`,
	"$[\n'a']":            `$.a`,
	"$[\t'a']":            `$.a`,
	"$[\r'a']":            `$.a`,
	`$['a' ]`:             `$.a`,
	"$['a'\n]":            `$.a`,
	"$['a'\t]":            `$.a`,
	"$['a'\r]":            `$.a`,
	`$['a' ,'b']`:         `$["a","b"]`,
	"$['a'\n,'b']":        `$["a","b"]`,
	"$['a'\t,'b']":        `$["a","b"]`,
	"$['a'\r,'b']":        `$["a","b"]`,
	`$['a', 'b']`:         `$["a","b"]`,
	"$['a',\n'b']":        `$["a","b"]`,
	"$['a',\t'b']":        `$["a","b"]`,
	"$['a',\r'b']":        `$["a","b"]`,
	`$[1 :5:2]`:           `$[1:5:2]`,
	"$[1\n:5:2]":          `$[1:5:2]`,
	"$[1\t:5:2]":          `$[1:5:2]`,
	"$[1\r:5:2]":          `$[1:5:2]`,
	`$[1: 5:2]`:           `$[1:5:2]`,
	"$[1:\n5:2]":          `$[1:5:2]`,
	"$[1:\t5:2]":          `$[1:5:2]`,
	"$[1:\r5:2]":          `$[1:5:2]`,
	`$[1:5 :2]`:           `$[1:5:2]`,
	"$[1:5\n:2]":          `$[1:5:2]`,
	"$[1:5\t:2]":          `$[1:5:2]`,
	"$[1:5\r:2]":          `$[1:5:2]`,
	`$[1:5: 2]`:           `$[1:5:2]`,
	"$[1:5:\n2]":          `$[1:5:2]`,
	"$[1:5:\t2]":          `$[1:5:2]`,
	"$[1:5:\r2]":          `$[1:5:2]`,
}

type ctsTest struct {
	Name            string `json:"name"`
	Selector        string `json:"selector"`
	InvalidSelector bool   `json:"invalid_selector"`
}

// TestJSONPathCTS ports tests/test_jsonpath.py test_cts_file: every selector
// in the JSONPath Compliance Test Suite either parses and generates the
// expected normal form, or (for invalid selectors) fails with a
// ParseError/TokenError rather than an unexpected panic.
func TestJSONPathCTS(t *testing.T) {
	data, err := os.ReadFile(TestdataPath("fixtures", "jsonpath", "cts.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Tests []ctsTest `json:"tests"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}

	g, err := generator.New("", generator.Options{})
	if err != nil {
		t.Fatal(err)
	}

	var cases []Case
	for _, test := range doc.Tests {
		test := test
		// Python's subTest id: f"{selector.strip()} /* {name} */"
		key := fmt.Sprintf("%s /* %s */", strings.TrimSpace(test.Selector), test.Name)
		cases = append(cases, Case{
			Key: key,
			Run: func() error {
				path, err := jsonpath.Parse(test.Selector, "")
				if test.InvalidSelector {
					// Python wraps parse() in try/except (ParseError,
					// TokenError): both outcomes pass, any other error fails.
					var parseErr *jsonpath.ParseError
					var tokenErr *tokens.TokenError
					if err == nil || errors.As(err, &parseErr) || errors.As(err, &tokenErr) {
						return nil
					}
					return fmt.Errorf("unexpected error type %T: %v", err, err)
				}
				if err != nil {
					return err
				}
				sql, err := g.Generate(path, true)
				if err != nil {
					return err
				}
				expected := test.Selector
				if override, ok := ctsOverrides[test.Selector]; ok {
					expected = override
				}
				if sql != "'"+expected+"'" {
					return fmt.Errorf("got %s, want '%s'", sql, expected)
				}
				return nil
			},
		})
	}

	RunCategory(t, "jsonpath/cts", cases)
}
