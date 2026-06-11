package parser

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// parseExpressionFor tokenizes sql with the base dialect and runs
// parseExpression directly (the statement spine still has unported families).
func parseExpressionFor(t *testing.T, sql string) *exp.Expression {
	t.Helper()

	p, err := New("")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	toks, err := tokens.NewTokenizer(tokens.SettingsFor("")).Tokenize(sql)
	if err != nil {
		t.Fatalf("tokenize %q: %v", sql, err)
	}

	p.reset()
	p.sql = sql
	p.chunks = [][]tokens.Token{toks}
	p.advanceChunk()

	defer func() {
		if r := recover(); r != nil {
			if perr, ok := r.(*ParseError); ok && strings.HasPrefix(perr.Message, "not ported: ") {
				// A cross-family stub was hit; the case activates once that
				// family is ported.
				t.Skipf("parse %q: %v", sql, perr)
			}
			t.Fatalf("parse %q panicked: %v", sql, r)
		}
	}()
	return p.parseExpression()
}

// canonicalJSON re-marshals JSON with sorted object keys so Python and Go
// encodings compare equal (mirrors internal/conformance).
func canonicalJSON(t *testing.T, raw []byte) string {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("decode: %v", err)
	}
	out, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(out)
}

// Expected serde dumps generated from the pinned Python checkout with:
//
//	json.dumps(serde.dump(sqlglot.parse_one(sql)), sort_keys=True)
var expressionGoldens = map[string]string{
	"1 + 2 * 3":            `[{"c":"sqlglot.expressions.core.Add"},{"c":"sqlglot.expressions.core.Literal","i":0,"k":"this","m":{"col":1,"end":0,"line":1,"start":0}},{"i":1,"k":"this","v":"1"},{"i":1,"k":"is_string","v":false},{"c":"sqlglot.expressions.core.Mul","i":0,"k":"expression"},{"c":"sqlglot.expressions.core.Literal","i":4,"k":"this","m":{"col":5,"end":4,"line":1,"start":4}},{"i":5,"k":"this","v":"2"},{"i":5,"k":"is_string","v":false},{"c":"sqlglot.expressions.core.Literal","i":4,"k":"expression","m":{"col":9,"end":8,"line":1,"start":8}},{"i":8,"k":"this","v":"3"},{"i":8,"k":"is_string","v":false}]`,
	"x AND y OR z":         `[{"c":"sqlglot.expressions.core.Or"},{"c":"sqlglot.expressions.core.And","i":0,"k":"this"},{"c":"sqlglot.expressions.core.Column","i":1,"k":"this"},{"c":"sqlglot.expressions.core.Identifier","i":2,"k":"this","m":{"col":1,"end":0,"line":1,"start":0}},{"i":3,"k":"this","v":"x"},{"i":3,"k":"quoted","v":false},{"c":"sqlglot.expressions.core.Column","i":1,"k":"expression"},{"c":"sqlglot.expressions.core.Identifier","i":6,"k":"this","m":{"col":7,"end":6,"line":1,"start":6}},{"i":7,"k":"this","v":"y"},{"i":7,"k":"quoted","v":false},{"c":"sqlglot.expressions.core.Column","i":0,"k":"expression"},{"c":"sqlglot.expressions.core.Identifier","i":10,"k":"this","m":{"col":12,"end":11,"line":1,"start":11}},{"i":11,"k":"this","v":"z"},{"i":11,"k":"quoted","v":false}]`,
	"a BETWEEN 1 AND 2":    `[{"c":"sqlglot.expressions.core.Between"},{"c":"sqlglot.expressions.core.Column","i":0,"k":"this"},{"c":"sqlglot.expressions.core.Identifier","i":1,"k":"this","m":{"col":1,"end":0,"line":1,"start":0}},{"i":2,"k":"this","v":"a"},{"i":2,"k":"quoted","v":false},{"c":"sqlglot.expressions.core.Literal","i":0,"k":"low","m":{"col":11,"end":10,"line":1,"start":10}},{"i":5,"k":"this","v":"1"},{"i":5,"k":"is_string","v":false},{"c":"sqlglot.expressions.core.Literal","i":0,"k":"high","m":{"col":17,"end":16,"line":1,"start":16}},{"i":8,"k":"this","v":"2"},{"i":8,"k":"is_string","v":false}]`,
	"c::INT":               `[{"c":"sqlglot.expressions.functions.Cast","t":[{"c":"sqlglot.expressions.datatypes.DataType"},{"c":"DataType.Type","i":0,"k":"this","v":"INT"},{"i":0,"k":"nested","v":false}]},{"c":"sqlglot.expressions.core.Column","i":0,"k":"this"},{"c":"sqlglot.expressions.core.Identifier","i":1,"k":"this","m":{"col":1,"end":0,"line":1,"start":0}},{"i":2,"k":"this","v":"c"},{"i":2,"k":"quoted","v":false},{"c":"sqlglot.expressions.datatypes.DataType","i":0,"k":"to"},{"c":"DataType.Type","i":5,"k":"this","v":"INT"},{"i":5,"k":"nested","v":false}]`,
	"x IS NULL":            `[{"c":"sqlglot.expressions.core.Is"},{"c":"sqlglot.expressions.core.Column","i":0,"k":"this"},{"c":"sqlglot.expressions.core.Identifier","i":1,"k":"this","m":{"col":1,"end":0,"line":1,"start":0}},{"i":2,"k":"this","v":"x"},{"i":2,"k":"quoted","v":false},{"c":"sqlglot.expressions.core.Null","i":0,"k":"expression"}]`,
	"a.b.c":                `[{"c":"sqlglot.expressions.core.Column"},{"c":"sqlglot.expressions.core.Identifier","i":0,"k":"this","m":{"col":5,"end":4,"line":1,"start":4}},{"i":1,"k":"this","v":"c"},{"i":1,"k":"quoted","v":false},{"c":"sqlglot.expressions.core.Identifier","i":0,"k":"table","m":{"col":3,"end":2,"line":1,"start":2}},{"i":4,"k":"this","v":"b"},{"i":4,"k":"quoted","v":false},{"c":"sqlglot.expressions.core.Identifier","i":0,"k":"db","m":{"col":1,"end":0,"line":1,"start":0}},{"i":7,"k":"this","v":"a"},{"i":7,"k":"quoted","v":false}]`,
	"INTERVAL '1' DAY":     `[{"c":"sqlglot.expressions.datatypes.Interval"},{"c":"sqlglot.expressions.core.Literal","i":0,"k":"this","m":{"col":12,"end":11,"line":1,"start":9}},{"i":1,"k":"this","v":"1"},{"i":1,"k":"is_string","v":true},{"c":"sqlglot.expressions.core.Var","i":0,"k":"unit"},{"i":4,"k":"this","v":"DAY"}]`,
	"-x":                   `[{"c":"sqlglot.expressions.core.Neg"},{"c":"sqlglot.expressions.core.Column","i":0,"k":"this"},{"c":"sqlglot.expressions.core.Identifier","i":1,"k":"this","m":{"col":2,"end":1,"line":1,"start":1}},{"i":2,"k":"this","v":"x"},{"i":2,"k":"quoted","v":false}]`,
	"x IN (1, 2)":          `[{"c":"sqlglot.expressions.core.In"},{"c":"sqlglot.expressions.core.Column","i":0,"k":"this"},{"c":"sqlglot.expressions.core.Identifier","i":1,"k":"this","m":{"col":1,"end":0,"line":1,"start":0}},{"i":2,"k":"this","v":"x"},{"i":2,"k":"quoted","v":false},{"a":true,"c":"sqlglot.expressions.core.Literal","i":0,"k":"expressions","m":{"col":7,"end":6,"line":1,"start":6}},{"i":5,"k":"this","v":"1"},{"i":5,"k":"is_string","v":false},{"a":true,"c":"sqlglot.expressions.core.Literal","i":0,"k":"expressions","m":{"col":10,"end":9,"line":1,"start":9}},{"i":8,"k":"this","v":"2"},{"i":8,"k":"is_string","v":false}]`,
	"x LIKE y ESCAPE 'z'":  `[{"c":"sqlglot.expressions.core.Escape"},{"c":"sqlglot.expressions.core.Like","i":0,"k":"this"},{"c":"sqlglot.expressions.core.Column","i":1,"k":"this"},{"c":"sqlglot.expressions.core.Identifier","i":2,"k":"this","m":{"col":1,"end":0,"line":1,"start":0}},{"i":3,"k":"this","v":"x"},{"i":3,"k":"quoted","v":false},{"c":"sqlglot.expressions.core.Column","i":1,"k":"expression"},{"c":"sqlglot.expressions.core.Identifier","i":6,"k":"this","m":{"col":8,"end":7,"line":1,"start":7}},{"i":7,"k":"this","v":"y"},{"i":7,"k":"quoted","v":false},{"c":"sqlglot.expressions.core.Literal","i":0,"k":"expression","m":{"col":19,"end":18,"line":1,"start":16}},{"i":10,"k":"this","v":"z"},{"i":10,"k":"is_string","v":true}]`,
	"c::DECIMAL(38, 0)":    `[{"c":"sqlglot.expressions.functions.Cast","t":[{"c":"sqlglot.expressions.datatypes.DataType"},{"c":"DataType.Type","i":0,"k":"this","v":"DECIMAL"},{"a":true,"c":"sqlglot.expressions.datatypes.DataTypeParam","i":0,"k":"expressions"},{"c":"sqlglot.expressions.core.Literal","i":2,"k":"this","m":{"col":13,"end":12,"line":1,"start":11}},{"i":3,"k":"this","v":"38"},{"i":3,"k":"is_string","v":false},{"a":true,"c":"sqlglot.expressions.datatypes.DataTypeParam","i":0,"k":"expressions"},{"c":"sqlglot.expressions.core.Literal","i":6,"k":"this","m":{"col":16,"end":15,"line":1,"start":15}},{"i":7,"k":"this","v":"0"},{"i":7,"k":"is_string","v":false},{"i":0,"k":"nested","v":false}]},{"c":"sqlglot.expressions.core.Column","i":0,"k":"this"},{"c":"sqlglot.expressions.core.Identifier","i":1,"k":"this","m":{"col":1,"end":0,"line":1,"start":0}},{"i":2,"k":"this","v":"c"},{"i":2,"k":"quoted","v":false},{"c":"sqlglot.expressions.datatypes.DataType","i":0,"k":"to"},{"c":"DataType.Type","i":5,"k":"this","v":"DECIMAL"},{"a":true,"c":"sqlglot.expressions.datatypes.DataTypeParam","i":5,"k":"expressions"},{"c":"sqlglot.expressions.core.Literal","i":7,"k":"this","m":{"col":13,"end":12,"line":1,"start":11}},{"i":8,"k":"this","v":"38"},{"i":8,"k":"is_string","v":false},{"a":true,"c":"sqlglot.expressions.datatypes.DataTypeParam","i":5,"k":"expressions"},{"c":"sqlglot.expressions.core.Literal","i":11,"k":"this","m":{"col":16,"end":15,"line":1,"start":15}},{"i":12,"k":"this","v":"0"},{"i":12,"k":"is_string","v":false},{"i":5,"k":"nested","v":false}]`,
	"x -> '$.id'":          `[{"c":"sqlglot.expressions.json.JSONExtract"},{"c":"sqlglot.expressions.core.Column","i":0,"k":"this"},{"c":"sqlglot.expressions.core.Identifier","i":1,"k":"this","m":{"col":1,"end":0,"line":1,"start":0}},{"i":2,"k":"this","v":"x"},{"i":2,"k":"quoted","v":false},{"c":"sqlglot.expressions.query.JSONPath","i":0,"k":"expression"},{"a":true,"c":"sqlglot.expressions.query.JSONPathRoot","i":5,"k":"expressions"},{"a":true,"c":"sqlglot.expressions.query.JSONPathKey","i":5,"k":"expressions"},{"i":7,"k":"this","v":"id"},{"i":0,"k":"only_json_types","v":false}]`,
	"x AT TIME ZONE 'UTC'": `[{"c":"sqlglot.expressions.core.AtTimeZone"},{"c":"sqlglot.expressions.core.Column","i":0,"k":"this"},{"c":"sqlglot.expressions.core.Identifier","i":1,"k":"this","m":{"col":1,"end":0,"line":1,"start":0}},{"i":2,"k":"this","v":"x"},{"i":2,"k":"quoted","v":false},{"c":"sqlglot.expressions.core.Literal","i":0,"k":"zone","m":{"col":20,"end":19,"line":1,"start":15}},{"i":5,"k":"this","v":"UTC"},{"i":5,"k":"is_string","v":true}]`,
	"NOT x = 1":            `[{"c":"sqlglot.expressions.core.Not"},{"c":"sqlglot.expressions.core.EQ","i":0,"k":"this"},{"c":"sqlglot.expressions.core.Column","i":1,"k":"this"},{"c":"sqlglot.expressions.core.Identifier","i":2,"k":"this","m":{"col":5,"end":4,"line":1,"start":4}},{"i":3,"k":"this","v":"x"},{"i":3,"k":"quoted","v":false},{"c":"sqlglot.expressions.core.Literal","i":1,"k":"expression","m":{"col":9,"end":8,"line":1,"start":8}},{"i":6,"k":"this","v":"1"},{"i":6,"k":"is_string","v":false}]`,
}

var expressionKinds = map[string]exp.Kind{
	"1 + 2 * 3":            exp.Add,
	"x AND y OR z":         exp.Or,
	"a BETWEEN 1 AND 2":    exp.Between,
	"c::INT":               exp.Cast,
	"x IS NULL":            exp.Is,
	"a.b.c":                exp.Column,
	"INTERVAL '1' DAY":     exp.Interval,
	"-x":                   exp.Neg,
	"x IN (1, 2)":          exp.In,
	"x LIKE y ESCAPE 'z'":  exp.Escape,
	"c::DECIMAL(38, 0)":    exp.Cast,
	"x -> '$.id'":          exp.JSONExtract,
	"x AT TIME ZONE 'UTC'": exp.AtTimeZone,
	"NOT x = 1":            exp.Not,
}

func TestParseExpressionChain(t *testing.T) {
	for sql, kind := range expressionKinds {
		t.Run(sql, func(t *testing.T) {
			node := parseExpressionFor(t, sql)
			if node == nil {
				t.Fatalf("parse %q returned nil", sql)
			}
			if !node.IsExactly(kind) {
				t.Fatalf("parse %q: kind = %s, want %s", sql, node.Kind(), kind)
			}

			raw, err := exp.DumpJSON(node)
			if err != nil {
				t.Fatalf("DumpJSON: %v", err)
			}
			if len(raw) == 0 {
				t.Fatalf("DumpJSON returned empty output")
			}

			expected, ok := expressionGoldens[sql]
			if !ok {
				return
			}
			got := canonicalJSON(t, raw)
			want := canonicalJSON(t, []byte(expected))
			if got != want {
				t.Errorf("serde dump mismatch for %q\n got: %s\nwant: %s", sql, got, want)
			}
		})
	}
}
