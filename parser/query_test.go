package parser

// White-box tests for the queries family. Full SELECT statements still hit
// stubbed cross-family methods (parseExpression, parsePrimary, ...), so these
// tests exercise the paths that this family fully owns: the table fast path,
// joins without ON, locks, GROUP BY ALL early-return, hint fallback, the
// pipe-syntax CTE builder and small pure helpers.

import (
	"testing"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

func newTestParser(t *testing.T, sql string) *Parser {
	t.Helper()
	toks, err := tokens.NewTokenizer(tokens.SettingsFor("")).Tokenize(sql)
	if err != nil {
		t.Fatalf("tokenize %q: %v", sql, err)
	}
	p, err := New("")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	p.sql = sql
	p.chunks = [][]tokens.Token{toks}
	p.advanceChunk()
	return p
}

func TestParseTableFastPath(t *testing.T) {
	p := newTestParser(t, "my_table")
	table := p.parseTable(false, false, nil, false, false, false, false)
	if table == nil || !table.Is(exp.Table) {
		t.Fatalf("expected Table, got %v", table)
	}
	if name := table.This().Name(); name != "my_table" {
		t.Fatalf("expected table name my_table, got %q", name)
	}
	if p.curr.Valid() {
		t.Fatalf("expected all tokens consumed, at %v", p.curr)
	}
}

func TestParseTablePartsFast(t *testing.T) {
	p := newTestParser(t, "a.b.c")
	table := p.parseTableParts(false, false, false, true)
	if table == nil || !table.Is(exp.Table) {
		t.Fatalf("expected Table, got %v", table)
	}
	if got := table.This().Name(); got != "c" {
		t.Fatalf("expected this=c, got %q", got)
	}
	if got := table.GetExpr("db").Name(); got != "b" {
		t.Fatalf("expected db=b, got %q", got)
	}
	if got := table.GetExpr("catalog").Name(); got != "a" {
		t.Fatalf("expected catalog=a, got %q", got)
	}
}

func TestParseTableWithAlias(t *testing.T) {
	p := newTestParser(t, "t AS x")
	table := p.parseTable(false, false, nil, false, false, false, false)
	if table == nil || !table.Is(exp.Table) {
		t.Fatalf("expected Table, got %v", table)
	}
	alias := table.GetExpr("alias")
	if !alias.Is(exp.TableAlias) || alias.This().Name() != "x" {
		t.Fatalf("expected alias x, got %v", alias)
	}
}

func TestParseTableAlias(t *testing.T) {
	p := newTestParser(t, "AS foo")
	alias := p.parseTableAlias(nil)
	if !alias.Is(exp.TableAlias) {
		t.Fatalf("expected TableAlias, got %v", alias)
	}
	if alias.This().Name() != "foo" {
		t.Fatalf("expected foo, got %q", alias.This().Name())
	}
	// Python keeps the columns=None kwarg on TableAlias.
	if !argsHas(alias, "columns") || alias.Get("columns") != nil {
		t.Fatalf("expected columns arg key with nil value, got %v", alias.Get("columns"))
	}
}

func TestParseJoinCross(t *testing.T) {
	p := newTestParser(t, "CROSS JOIN t")
	join := p.parseJoin(false, false, nil)
	if !join.Is(exp.Join) {
		t.Fatalf("expected Join, got %v", join)
	}
	if kind := join.GetString("kind"); kind != "CROSS" {
		t.Fatalf("expected kind=CROSS, got %q", kind)
	}
	if join.This().This().Name() != "t" {
		t.Fatalf("expected join target t, got %v", join.This())
	}
	// The pivots kwarg is always present (None in Python).
	if !argsHas(join, "pivots") || join.Get("pivots") != nil {
		t.Fatalf("expected pivots arg key with nil value, got %v", join.Get("pivots"))
	}
}

func TestParseLocks(t *testing.T) {
	p := newTestParser(t, "FOR UPDATE NOWAIT")
	locks := p.parseLocks()
	if len(locks) != 1 {
		t.Fatalf("expected 1 lock, got %d", len(locks))
	}
	lock := locks[0]
	if lock.Get("update") != true {
		t.Fatalf("expected update=true, got %v", lock.Get("update"))
	}
	if lock.Get("wait") != true {
		t.Fatalf("expected wait=true, got %v", lock.Get("wait"))
	}
	if lock.Get("key") != nil {
		t.Fatalf("expected key=nil, got %v", lock.Get("key"))
	}
}

func TestParseGroupAllEarlyReturn(t *testing.T) {
	p := newTestParser(t, "GROUP BY ALL LIMIT 1")
	group := p.parseGroup(false)
	if !group.Is(exp.Group) {
		t.Fatalf("expected Group, got %v", group)
	}
	if group.Get("all") != true {
		t.Fatalf("expected all=true, got %v", group.Get("all"))
	}
	// Early return: the LIMIT clause must not be consumed and no
	// "expressions" key is created.
	if argsHas(group, "expressions") {
		t.Fatalf("expected no expressions key, got %v", group.Get("expressions"))
	}
	if p.curr.Type != tokens.LIMIT {
		t.Fatalf("expected cursor at LIMIT, got %v", p.curr)
	}
}

func TestParseWhereNoMatch(t *testing.T) {
	p := newTestParser(t, "GROUP BY x")
	if where := p.parseWhere(false); where != nil {
		t.Fatalf("expected nil, got %v", where)
	}
	if p.index != 0 {
		t.Fatalf("expected no tokens consumed, index=%d", p.index)
	}
}

func TestParseSetOperationsNil(t *testing.T) {
	p := newTestParser(t, "UNION ALL")
	if got := p.parseSetOperations(nil); got != nil {
		t.Fatalf("expected nil, got %v", got)
	}
}

func TestParseHintFallbackToString(t *testing.T) {
	// The HINT token carries the hint text as a comment; parsing the comment
	// body hits the stubbed _parse_function_call and falls back to a raw
	// string hint, mirroring Python's ParseError fallback.
	hintTok := tokens.Token{Type: tokens.HINT, Text: "/*+ BROADCAST(a) */", Line: 1, Col: 19, Start: 0, End: 18, Comments: []string{"+ BROADCAST(a)"}}
	p, err := New("")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	p.chunks = [][]tokens.Token{{hintTok}}
	p.advanceChunk()

	hint := p.parseHint()
	if !hint.Is(exp.Hint) {
		t.Fatalf("expected Hint, got %v", hint)
	}
	exprs := hint.GetList("expressions")
	if len(exprs) != 1 {
		t.Fatalf("expected 1 hint expression, got %d", len(exprs))
	}
	if s, ok := exprs[0].(string); !ok || s != "+ BROADCAST(a)" {
		t.Fatalf("expected raw string hint, got %#v", exprs[0])
	}
}

func TestBuildPipeCte(t *testing.T) {
	p := newTestParser(t, "")

	// SELECT * FROM t, hand-built (projections require the stubbed
	// parseExpression, so we cannot parse it end to end yet).
	query := exp.New(exp.Select,
		"expressions", exp.NewList(exp.New(exp.Star)),
		"from_", exp.New(exp.From, "this", exp.New(exp.Table, "this", exp.New(exp.Identifier, "this", "t", "quoted", false))),
	)

	// The auto-generated "__tmpN" alias path mini-parses "FROM __tmp1",
	// which still hits the stubbed parseFunction; use the AS-alias path,
	// which this family fully owns.
	aliasCte := exp.New(exp.TableAlias, "this", exp.New(exp.Identifier, "this", "named", "quoted", false))
	result := p.buildPipeCte(query, []*exp.Expression{exp.New(exp.Star)}, aliasCte)

	if !result.Is(exp.Select) {
		t.Fatalf("expected Select, got %v", result)
	}
	with := result.GetExpr("with_")
	if with == nil || !with.Is(exp.With) {
		t.Fatalf("expected with_, got %v", with)
	}
	ctes := with.Expressions()
	if len(ctes) != 1 || !ctes[0].Is(exp.CTE) {
		t.Fatalf("expected 1 CTE, got %v", ctes)
	}
	if ctes[0].This() != query {
		t.Fatalf("expected CTE body to be the original query")
	}
	if alias := ctes[0].GetExpr("alias"); alias != aliasCte {
		t.Fatalf("expected CTE alias to be the given TableAlias, got %v", alias)
	}
	// Like Python's Select.from_(TableAlias), the alias is wrapped in From.
	from := result.GetExpr("from_")
	if from == nil || !from.Is(exp.From) || from.This() != aliasCte {
		t.Fatalf("expected FROM wrapping the alias, got %v", from)
	}
	exprs := result.Expressions()
	if len(exprs) != 1 || !exprs[0].Is(exp.Star) {
		t.Fatalf("expected SELECT *, got %v", exprs)
	}
	if p.pipeCteCounter != 0 {
		t.Fatalf("expected pipeCteCounter=0, got %d", p.pipeCteCounter)
	}
}

func TestPipeSyntaxDistinct(t *testing.T) {
	p := newTestParser(t, "|> DISTINCT")

	query := exp.New(exp.Select,
		"expressions", exp.NewList(exp.New(exp.Star)),
		"from_", exp.New(exp.From, "this", exp.New(exp.Table, "this", exp.New(exp.Identifier, "this", "t", "quoted", false))),
	)

	result := p.parsePipeSyntaxQuery(query)
	if result != query {
		t.Fatalf("expected the same query back")
	}
	distinct := result.GetExpr("distinct")
	if !distinct.Is(exp.Distinct) {
		t.Fatalf("expected distinct to be set, got %v", result.Get("distinct"))
	}
	if !argsHas(distinct, "on") || distinct.Get("on") != nil {
		t.Fatalf("expected Distinct(on=nil), got %v", distinct.Get("on"))
	}
}

func TestUnpivotTarget(t *testing.T) {
	col := exp.NewColumn("a", nil, nil, nil)
	got := unpivotTarget(col)
	if !got.Is(exp.Identifier) || got.Name() != "a" {
		t.Fatalf("expected identifier a, got %v", got)
	}

	qualified := exp.NewColumn("a", "t", nil, nil)
	if got := unpivotTarget(qualified); got != qualified {
		t.Fatalf("expected qualified column to be unchanged")
	}
}

func TestCartesianProduct(t *testing.T) {
	got := cartesianProduct([][]string{{"2000", "2010"}, {"NL", "US"}})
	want := [][]string{{"2000", "NL"}, {"2000", "US"}, {"2010", "NL"}, {"2010", "US"}}
	if len(got) != len(want) {
		t.Fatalf("expected %d rows, got %d", len(want), len(got))
	}
	for i := range want {
		for j := range want[i] {
			if got[i][j] != want[i][j] {
				t.Fatalf("row %d: expected %v, got %v", i, want[i], got[i])
			}
		}
	}
}

func TestAndCombine(t *testing.T) {
	a := exp.New(exp.Boolean, "this", true)
	if got := andCombine([]*exp.Expression{a}); got != a {
		t.Fatalf("single condition should be returned as-is")
	}

	b := exp.New(exp.Boolean, "this", false)
	combined := andCombine([]*exp.Expression{a, b})
	if !combined.Is(exp.And) {
		t.Fatalf("expected And, got %v", combined)
	}
	if combined.This() != a || combined.Expr() != b {
		t.Fatalf("unexpected operands")
	}
}

func TestParseVersionNoMatch(t *testing.T) {
	p := newTestParser(t, "WHERE x")
	if v := p.parseVersion(); v != nil {
		t.Fatalf("expected nil, got %v", v)
	}
}

func TestParsePivotsNoMatch(t *testing.T) {
	p := newTestParser(t, "WHERE x")
	if pivots := p.parsePivots(); pivots != nil {
		t.Fatalf("expected nil, got %v", pivots)
	}
}
