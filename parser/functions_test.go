package parser

// White-box tests for the function machinery family. Only cases whose
// argument parsing stays inside this family (the _parse_lambda atom fast
// path) can run end-to-end today: anything needing _parse_assignment,
// _parse_disjunction, _parse_bitwise or _parse_column (e.g. CASE, TRIM,
// EXTRACT ... FROM x, COALESCE(a, b)) still hits a frozen stub and is
// covered by conformance once the expressions family lands.
//
// Expected ASTs are Python serde dumps from the pinned upstream commit
// (testdata/ast/identity.jsonl where available, otherwise generated with
// sqlglot.serde.dump at the same commit).

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// canonJSON re-marshals JSON with sorted keys and verbatim numbers so Python
// and Go encodings compare equal.
func canonJSON(t *testing.T, raw []byte) string {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("invalid JSON %s: %v", raw, err)
	}
	out, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// parseFunctionSQL tokenizes sql and runs parseFunction with the Python
// defaults (anonymous=False, optional_parens=True, any_token=False).
func parseFunctionSQL(t *testing.T, sql string) *exp.Expression {
	t.Helper()

	tokenizer := tokens.NewTokenizer(tokens.SettingsFor(""))
	toks, err := tokenizer.Tokenize(sql)
	if err != nil {
		t.Fatalf("tokenize %q: %v", sql, err)
	}

	p, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	p.sql = sql
	p.chunks = [][]tokens.Token{toks}
	p.advanceChunk()

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("parse %q panicked: %v", sql, r)
		}
	}()
	return p.parseFunction(false, true, false)
}

func TestParseFunctionGoldens(t *testing.T) {
	cases := []struct {
		sql string
		ast string
	}{
		{
			// from testdata/ast/identity.jsonl
			sql: "SUM(1)",
			ast: `[{"c":"sqlglot.expressions.aggregate.Sum","m":{"line":1,"col":3,"start":0,"end":2}},{"i":0,"k":"this","c":"sqlglot.expressions.core.Literal","m":{"line":1,"col":5,"start":4,"end":4}},{"i":1,"k":"this","v":"1"},{"i":1,"k":"is_string","v":false}]`,
		},
		{
			// {fn ...} escape syntax goes through _parse_function itself
			sql: "{fn SUM(1)}",
			ast: `[{"c":"sqlglot.expressions.aggregate.Sum","m":{"line":1,"col":7,"start":4,"end":6}},{"i":0,"k":"this","c":"sqlglot.expressions.core.Literal","m":{"line":1,"col":9,"start":8,"end":8}},{"i":1,"k":"this","v":"1"},{"i":1,"k":"is_string","v":false}]`,
		},
		{
			// custom builder: COUNT (big_int=True, empty expressions elided)
			sql: "COUNT(1)",
			ast: `[{"c":"sqlglot.expressions.aggregate.Count","m":{"line":1,"col":5,"start":0,"end":4}},{"i":0,"k":"this","c":"sqlglot.expressions.core.Literal","m":{"line":1,"col":7,"start":6,"end":6}},{"i":1,"k":"this","v":"1"},{"i":1,"k":"is_string","v":false},{"i":0,"k":"big_int","v":true}]`,
		},
		{
			// custom builder: build_coalesce (is_nvl/is_null stored as None)
			sql: "COALESCE(1, 2)",
			ast: `[{"c":"sqlglot.expressions.functions.Coalesce","m":{"line":1,"col":8,"start":0,"end":7}},{"i":0,"k":"this","c":"sqlglot.expressions.core.Literal","m":{"line":1,"col":10,"start":9,"end":9}},{"i":1,"k":"this","v":"1"},{"i":1,"k":"is_string","v":false},{"i":0,"k":"expressions","a":true,"c":"sqlglot.expressions.core.Literal","m":{"line":1,"col":13,"start":12,"end":12}},{"i":4,"k":"this","v":"2"},{"i":4,"k":"is_string","v":false}]`,
		},
		{
			// IFNULL shares the build_coalesce entry
			sql: "IFNULL(1, 2)",
			ast: `[{"c":"sqlglot.expressions.functions.Coalesce","m":{"line":1,"col":6,"start":0,"end":5}},{"i":0,"k":"this","c":"sqlglot.expressions.core.Literal","m":{"line":1,"col":8,"start":7,"end":7}},{"i":1,"k":"this","v":"1"},{"i":1,"k":"is_string","v":false},{"i":0,"k":"expressions","a":true,"c":"sqlglot.expressions.core.Literal","m":{"line":1,"col":11,"start":10,"end":10}},{"i":4,"k":"this","v":"2"},{"i":4,"k":"is_string","v":false}]`,
		},
		{
			// custom builder with dialect flags: safe=True, coalesce=False
			sql: "CONCAT('a', 'b')",
			ast: `[{"c":"sqlglot.expressions.string.Concat","m":{"line":1,"col":6,"start":0,"end":5}},{"i":0,"k":"expressions","a":true,"c":"sqlglot.expressions.core.Literal","m":{"line":1,"col":10,"start":7,"end":9}},{"i":1,"k":"this","v":"a"},{"i":1,"k":"is_string","v":true},{"i":0,"k":"expressions","a":true,"c":"sqlglot.expressions.core.Literal","m":{"line":1,"col":15,"start":12,"end":14}},{"i":4,"k":"this","v":"b"},{"i":4,"k":"is_string","v":true},{"i":0,"k":"safe","v":true},{"i":0,"k":"coalesce","v":false}]`,
		},
		{
			// custom builder with ignore_nulls flag
			sql: "GREATEST(1, 2)",
			ast: `[{"c":"sqlglot.expressions.functions.Greatest","m":{"line":1,"col":8,"start":0,"end":7}},{"i":0,"k":"this","c":"sqlglot.expressions.core.Literal","m":{"line":1,"col":10,"start":9,"end":9}},{"i":1,"k":"this","v":"1"},{"i":1,"k":"is_string","v":false},{"i":0,"k":"expressions","a":true,"c":"sqlglot.expressions.core.Literal","m":{"line":1,"col":13,"start":12,"end":12}},{"i":4,"k":"this","v":"2"},{"i":4,"k":"is_string","v":false},{"i":0,"k":"ignore_nulls","v":true}]`,
		},
		{
			// build_mod with non-binary operands (no Paren wrapping)
			sql: "MOD(7, 2)",
			ast: `[{"c":"sqlglot.expressions.core.Mod","m":{"line":1,"col":3,"start":0,"end":2}},{"i":0,"k":"this","c":"sqlglot.expressions.core.Literal","m":{"line":1,"col":5,"start":4,"end":4}},{"i":1,"k":"this","v":"7"},{"i":1,"k":"is_string","v":false},{"i":0,"k":"expression","c":"sqlglot.expressions.core.Literal","m":{"line":1,"col":8,"start":7,"end":7}},{"i":4,"k":"this","v":"2"},{"i":4,"k":"is_string","v":false}]`,
		},
		{
			// build_pad (is_left=True)
			sql: "LPAD('x', 5, ' ')",
			ast: `[{"c":"sqlglot.expressions.string.Pad","m":{"line":1,"col":4,"start":0,"end":3}},{"i":0,"k":"this","c":"sqlglot.expressions.core.Literal","m":{"line":1,"col":8,"start":5,"end":7}},{"i":1,"k":"this","v":"x"},{"i":1,"k":"is_string","v":true},{"i":0,"k":"expression","c":"sqlglot.expressions.core.Literal","m":{"line":1,"col":11,"start":10,"end":10}},{"i":4,"k":"this","v":"5"},{"i":4,"k":"is_string","v":false},{"i":0,"k":"fill_pattern","c":"sqlglot.expressions.core.Literal","m":{"line":1,"col":16,"start":13,"end":15}},{"i":7,"k":"this","v":" "},{"i":7,"k":"is_string","v":true},{"i":0,"k":"is_left","v":true}]`,
		},
		{
			// build_upper
			sql: "UPPER('a')",
			ast: `[{"c":"sqlglot.expressions.string.Upper","m":{"line":1,"col":5,"start":0,"end":4}},{"i":0,"k":"this","c":"sqlglot.expressions.core.Literal","m":{"line":1,"col":9,"start":6,"end":8}},{"i":1,"k":"this","v":"a"},{"i":1,"k":"is_string","v":true}]`,
		},
		{
			// build_logarithm with two args (LOG_BASE_FIRST in base)
			sql: "LOG(2, 8)",
			ast: `[{"c":"sqlglot.expressions.math.Log","m":{"line":1,"col":3,"start":0,"end":2}},{"i":0,"k":"this","c":"sqlglot.expressions.core.Literal","m":{"line":1,"col":5,"start":4,"end":4}},{"i":1,"k":"this","v":"2"},{"i":1,"k":"is_string","v":false},{"i":0,"k":"expression","c":"sqlglot.expressions.core.Literal","m":{"line":1,"col":8,"start":7,"end":7}},{"i":4,"k":"this","v":"8"},{"i":4,"k":"is_string","v":false}]`,
		},
		{
			// build_var_map: keys/values Arrays carry no positions
			sql: "VAR_MAP('a', 1)",
			ast: `[{"c":"sqlglot.expressions.array.VarMap","m":{"line":1,"col":7,"start":0,"end":6}},{"i":0,"k":"keys","c":"sqlglot.expressions.array.Array"},{"i":1,"k":"expressions","a":true,"c":"sqlglot.expressions.core.Literal","m":{"line":1,"col":11,"start":8,"end":10}},{"i":2,"k":"this","v":"a"},{"i":2,"k":"is_string","v":true},{"i":0,"k":"values","c":"sqlglot.expressions.array.Array"},{"i":5,"k":"expressions","a":true,"c":"sqlglot.expressions.core.Literal","m":{"line":1,"col":14,"start":13,"end":13}},{"i":6,"k":"this","v":"1"},{"i":6,"k":"is_string","v":false}]`,
		},
		{
			// FUNCTION_PARSERS dispatch (_parse_ceil_floor); no meta on the
			// Ceil node because parser-branch results skip update_positions
			sql: "CEIL(1)",
			ast: `[{"c":"sqlglot.expressions.math.Ceil"},{"i":0,"k":"this","c":"sqlglot.expressions.core.Literal","m":{"line":1,"col":6,"start":5,"end":5}},{"i":1,"k":"this","v":"1"},{"i":1,"k":"is_string","v":false}]`,
		},
		{
			// unknown function falls back to exp.Anonymous, name case kept
			sql: "MyFunc(1, 2)",
			ast: `[{"c":"sqlglot.expressions.core.Anonymous","m":{"line":1,"col":6,"start":0,"end":5}},{"i":0,"k":"this","v":"MyFunc"},{"i":0,"k":"expressions","a":true,"c":"sqlglot.expressions.core.Literal","m":{"line":1,"col":8,"start":7,"end":7}},{"i":2,"k":"this","v":"1"},{"i":2,"k":"is_string","v":false},{"i":0,"k":"expressions","a":true,"c":"sqlglot.expressions.core.Literal","m":{"line":1,"col":11,"start":10,"end":10}},{"i":5,"k":"this","v":"2"},{"i":5,"k":"is_string","v":false}]`,
		},
		{
			// NO_PAREN_FUNCTIONS (no token passed, so no position meta)
			sql: "CURRENT_DATE",
			ast: `[{"c":"sqlglot.expressions.temporal.CurrentDate"}]`,
		},
		{
			// from testdata/ast/identity.jsonl: parenthesized no-paren
			// function resolves through FUNCTIONS instead
			sql: "CURRENT_DATE('UTC')",
			ast: `[{"c":"sqlglot.expressions.temporal.CurrentDate","m":{"line":1,"col":12,"start":0,"end":11}},{"i":0,"k":"this","c":"sqlglot.expressions.core.Literal","m":{"line":1,"col":18,"start":13,"end":17}},{"i":1,"k":"this","v":"UTC"},{"i":1,"k":"is_string","v":true}]`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.sql, func(t *testing.T) {
			result := parseFunctionSQL(t, tc.sql)
			if result == nil {
				t.Fatalf("parse %q returned nil", tc.sql)
			}
			got, err := exp.DumpJSON(result)
			if err != nil {
				t.Fatal(err)
			}
			if canonJSON(t, got) != canonJSON(t, []byte(tc.ast)) {
				t.Errorf("AST mismatch for %q\n got: %s\nwant: %s", tc.sql, got, tc.ast)
			}
		})
	}
}

// TestParseFunctionNonFunction checks the early-return paths.
func TestParseFunctionNonFunction(t *testing.T) {
	for _, sql := range []string{"foo", "123"} {
		if result := parseFunctionSQL(t, sql); result != nil {
			t.Errorf("parse %q: expected nil, got %s", sql, result.Kind())
		}
	}
}
