// Port of Python tests/test_diff.py. Expected edit sets are taken verbatim
// from the upstream test file (pinned commit in UPSTREAM_VERSION); edits are
// compared as sets, using the structural expression equality from exp.Hasher
// (the Go port of Expression.__eq__), exactly like Python's dataclass set
// comparison.
package diff

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	sqlglot "github.com/jonathan-fulton/sqlglot-go"
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/generator"
)

func parse(t *testing.T, sql string, dialect string) *exp.Expression {
	t.Helper()
	e, err := sqlglot.ParseOne(sql, sqlglot.Options{Read: dialect})
	if err != nil {
		t.Fatalf("parse %q: %v", sql, err)
	}
	return e
}

func diffDeltaOnly(t *testing.T, source, target *exp.Expression, matchings []Matching, dialect string) []Edit {
	t.Helper()
	edits, err := Diff(source, target, Options{Matchings: matchings, DeltaOnly: true, Dialect: dialect})
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	return edits
}

// editKey canonicalizes an edit for set comparison: edit type, expression
// kinds and structural hashes (plus generated SQL for readable failures).
func editKey(t *testing.T, e Edit) string {
	t.Helper()
	h := exp.NewHasher()
	g, err := generator.New("", generator.Options{})
	if err != nil {
		t.Fatal(err)
	}
	str := func(x *exp.Expression) string {
		sql, _ := g.Generate(x, true)
		return fmt.Sprintf("%s#%d{%s}", x.Kind(), h.Hash(x), sql)
	}
	switch x := e.(type) {
	case Insert:
		return "Insert(" + str(x.Expression) + ")"
	case Remove:
		return "Remove(" + str(x.Expression) + ")"
	case Move:
		return "Move(" + str(x.Source) + ", " + str(x.Target) + ")"
	case Update:
		return "Update(" + str(x.Source) + ", " + str(x.Target) + ")"
	case Keep:
		return "Keep(" + str(x.Source) + ", " + str(x.Target) + ")"
	}
	t.Fatalf("unknown edit %T", e)
	return ""
}

// validateDeltaOnly mirrors TestDiff._validate_delta_only: set equality.
func validateDeltaOnly(t *testing.T, actual, expected []Edit) {
	t.Helper()
	actualSet := map[string]bool{}
	for _, e := range actual {
		actualSet[editKey(t, e)] = true
	}
	expectedSet := map[string]bool{}
	for _, e := range expected {
		expectedSet[editKey(t, e)] = true
	}
	var missing, extra []string
	for k := range expectedSet {
		if !actualSet[k] {
			missing = append(missing, k)
		}
	}
	for k := range actualSet {
		if !expectedSet[k] {
			extra = append(extra, k)
		}
	}
	if len(missing) > 0 || len(extra) > 0 {
		sort.Strings(missing)
		sort.Strings(extra)
		t.Errorf("edit sets differ:\n  missing:\n    %s\n  extra:\n    %s",
			strings.Join(missing, "\n    "), strings.Join(extra, "\n    "))
	}
}

func literalNumber(n int) *exp.Expression {
	return exp.New(exp.Literal, "this", fmt.Sprint(n), "is_string", false)
}

func toTable(name string) *exp.Expression {
	return exp.New(exp.Table, "this", exp.ToIdentifier(name, nil))
}

func alias(e *exp.Expression, name string) *exp.Expression {
	return exp.New(exp.Alias, "this", e, "alias", exp.ToIdentifier(name, nil))
}

func TestDiffSimple(t *testing.T) {
	validateDeltaOnly(t,
		diffDeltaOnly(t, parse(t, "SELECT a + b", ""), parse(t, "SELECT a - b", ""), nil, ""),
		[]Edit{
			Remove{Expression: parse(t, "a + b", "")},                  // the Add node
			Insert{Expression: parse(t, "a - b", "")},                  // the Sub node
			Move{Source: parse(t, "a", ""), Target: parse(t, "a", "")}, // the `a` Column node
			Move{Source: parse(t, "b", ""), Target: parse(t, "b", "")}, // the `b` Column node
		})

	validateDeltaOnly(t,
		diffDeltaOnly(t, parse(t, "SELECT a, b, c", ""), parse(t, "SELECT a, c", ""), nil, ""),
		[]Edit{
			Remove{Expression: parse(t, "b", "")}, // the Column node
		})

	validateDeltaOnly(t,
		diffDeltaOnly(t, parse(t, "SELECT a, b", ""), parse(t, "SELECT a, b, c", ""), nil, ""),
		[]Edit{
			Insert{Expression: parse(t, "c", "")}, // the Column node
		})

	validateDeltaOnly(t,
		diffDeltaOnly(t,
			parse(t, "SELECT a FROM table_one", ""),
			parse(t, "SELECT a FROM table_two", ""), nil, ""),
		[]Edit{
			Update{Source: toTable("table_one"), Target: toTable("table_two")}, // the Table node
		})
}

func TestDiffLambda(t *testing.T) {
	validateDeltaOnly(t,
		diffDeltaOnly(t,
			parse(t, "SELECT a, b, c, x(a -> a)", ""),
			parse(t, "SELECT a, b, c, x(b -> b)", ""), nil, ""),
		[]Edit{
			Update{
				Source: exp.New(exp.Lambda,
					"this", exp.ToIdentifier("a", nil),
					"expressions", exp.NewList(exp.ToIdentifier("a", nil))),
				Target: exp.New(exp.Lambda,
					"this", exp.ToIdentifier("b", nil),
					"expressions", exp.NewList(exp.ToIdentifier("b", nil))),
			},
		})
}

func TestDiffUDF(t *testing.T) {
	validateDeltaOnly(t,
		diffDeltaOnly(t,
			parse(t, `SELECT a, b, "my.udf1"()`, ""),
			parse(t, `SELECT a, b, "my.udf2"()`, ""), nil, ""),
		[]Edit{
			Insert{Expression: parse(t, `"my.udf2"()`, "")},
			Remove{Expression: parse(t, `"my.udf1"()`, "")},
		})

	validateDeltaOnly(t,
		diffDeltaOnly(t,
			parse(t, `SELECT a, b, "my.udf"(x, y, z)`, ""),
			parse(t, `SELECT a, b, "my.udf"(x, y, w)`, ""), nil, ""),
		[]Edit{
			Insert{Expression: exp.NewColumn("w", nil, nil, nil)},
			Remove{Expression: exp.NewColumn("z", nil, nil, nil)},
		})
}

func TestDiffNodePositionChanged(t *testing.T) {
	exprSrc := parse(t, "SELECT a, b, c", "")
	exprTgt := parse(t, "SELECT c, a, b", "")
	validateDeltaOnly(t,
		diffDeltaOnly(t, exprSrc, exprTgt, nil, ""),
		[]Edit{
			Move{Source: exprSrc.Expressions()[2], Target: exprTgt.Expressions()[0]},
		})

	exprSrc = parse(t, "SELECT a + b", "")
	exprTgt = parse(t, "SELECT b + a", "")
	validateDeltaOnly(t,
		diffDeltaOnly(t, exprSrc, exprTgt, nil, ""),
		[]Edit{
			Move{Source: exprSrc.Expressions()[0].This(), Target: exprTgt.Expressions()[0].Expr()},
		})

	exprSrc = parse(t, "SELECT aaaa AND bbbb", "")
	exprTgt = parse(t, "SELECT bbbb AND aaaa", "")
	validateDeltaOnly(t,
		diffDeltaOnly(t, exprSrc, exprTgt, nil, ""),
		[]Edit{
			Move{Source: exprSrc.Expressions()[0].This(), Target: exprTgt.Expressions()[0].Expr()},
		})

	exprSrc = parse(t, "SELECT aaaa OR bbbb OR cccc", "")
	exprTgt = parse(t, "SELECT cccc OR bbbb OR aaaa", "")
	validateDeltaOnly(t,
		diffDeltaOnly(t, exprSrc, exprTgt, nil, ""),
		[]Edit{
			Move{Source: exprSrc.Expressions()[0].This().This(), Target: exprTgt.Expressions()[0].Expr()},
			Move{Source: exprSrc.Expressions()[0].Expr(), Target: exprTgt.Expressions()[0].This().This()},
		})

	exprSrc = parse(t, "SELECT a, b FROM t WHERE CONCAT('a', 'b') = 'ab'", "")
	exprTgt = parse(t, "SELECT a FROM t WHERE CONCAT('a', 'b', b) = 'ab'", "")
	tgtConcat := exprTgt.Find(exp.Concat)
	validateDeltaOnly(t,
		diffDeltaOnly(t, exprSrc, exprTgt, nil, ""),
		[]Edit{
			Move{
				Source: exprSrc.Expressions()[1],
				Target: tgtConcat.Expressions()[len(tgtConcat.Expressions())-1],
			},
		})

	exprSrc = parse(t, "SELECT a as a, b as b FROM t WHERE CONCAT('a', 'b') = 'ab'", "")
	exprTgt = parse(t, "SELECT a as a FROM t WHERE CONCAT('a', 'b', b) = 'ab'", "")
	bAlias := exprSrc.Expressions()[1]
	tgtConcat = exprTgt.Find(exp.Concat)
	validateDeltaOnly(t,
		diffDeltaOnly(t, exprSrc, exprTgt, nil, ""),
		[]Edit{
			Remove{Expression: bAlias},
			Move{
				Source: bAlias.This(),
				Target: tgtConcat.Expressions()[len(tgtConcat.Expressions())-1],
			},
		})
}

func TestDiffCTE(t *testing.T) {
	exprSrc := `
            WITH
                cte1 AS (SELECT a, b, LOWER(c) AS c FROM table_one WHERE d = 'filter'),
                cte2 AS (SELECT d, e, f FROM table_two)
            SELECT a, b, d, e FROM cte1 JOIN cte2 ON f = c
        `
	exprTgt := `
            WITH
                cte1 AS (SELECT a, b, c FROM table_one WHERE d = 'different_filter'),
                cte2 AS (SELECT d, e, f FROM table_two)
            SELECT a, b, d, e FROM cte1 JOIN cte2 ON f = c
        `

	validateDeltaOnly(t,
		diffDeltaOnly(t, parse(t, exprSrc, ""), parse(t, exprTgt, ""), nil, ""),
		[]Edit{
			Remove{Expression: parse(t, "LOWER(c) AS c", "")},          // the Alias node
			Remove{Expression: parse(t, "LOWER(c)", "")},               // the Lower node
			Remove{Expression: parse(t, "'filter'", "")},               // the Literal node
			Insert{Expression: parse(t, "'different_filter'", "")},     // the Literal node
			Move{Source: parse(t, "c", ""), Target: parse(t, "c", "")}, // the new Column c
		})
}

func TestDiffJoin(t *testing.T) {
	exprSrc := parse(t, "SELECT a, b FROM t1 LEFT JOIN t2 ON t1.key = t2.key", "")
	exprTgt := parse(t, "SELECT a, b FROM t1 RIGHT JOIN t2 ON t1.key = t2.key", "")

	srcJoin := exprSrc.Find(exp.Join)
	tgtJoin := exprTgt.Find(exp.Join)

	validateDeltaOnly(t,
		diffDeltaOnly(t, exprSrc, exprTgt, nil, ""),
		[]Edit{
			Remove{Expression: srcJoin},
			Insert{Expression: tgtJoin},
			Move{Source: toTable("t2"), Target: toTable("t2")},
			Move{Source: srcJoin.GetExpr("on"), Target: tgtJoin.GetExpr("on")},
		})

	exprSrc = parse(t, "SELECT a.x FROM a INNER JOIN b ON a.x = b.y LEFT JOIN c ON a.p = c.q", "")
	exprTgt = parse(t, "SELECT a.x FROM a inner JOIN b ON a.x = b.y left JOIN c ON a.p = c.q", "")
	validateDeltaOnly(t, diffDeltaOnly(t, exprSrc, exprTgt, nil, ""), nil)
}

func TestDiffWindowFunctions(t *testing.T) {
	exprSrc := parse(t, "SELECT ROW_NUMBER() OVER (PARTITION BY a ORDER BY b)", "")
	exprTgt := parse(t, "SELECT RANK() OVER (PARTITION BY a ORDER BY b)", "")

	validateDeltaOnly(t, diffDeltaOnly(t, exprSrc, exprSrc, nil, ""), nil)

	validateDeltaOnly(t,
		diffDeltaOnly(t, exprSrc, exprTgt, nil, ""),
		[]Edit{
			Remove{Expression: parse(t, "ROW_NUMBER()", "")},
			Insert{Expression: parse(t, "RANK()", "")},
			Update{Source: exprSrc.Expressions()[0], Target: exprTgt.Expressions()[0]},
		})

	exprSrc = parse(t, "SELECT MAX(x) OVER (ORDER BY y) FROM z", "oracle")
	exprTgt = parse(t, "SELECT MAX(x) KEEP (DENSE_RANK LAST ORDER BY y) FROM z", "oracle")
	validateDeltaOnly(t,
		diffDeltaOnly(t, exprSrc, exprTgt, nil, ""),
		[]Edit{
			Update{Source: exprSrc.Expressions()[0], Target: exprTgt.Expressions()[0]},
		})
}

func TestDiffPreMatchings(t *testing.T) {
	exprSrc := parse(t, "SELECT 1", "")
	exprTgt := parse(t, "SELECT 1, 2, 3, 4", "")

	validateDeltaOnly(t,
		diffDeltaOnly(t, exprSrc, exprTgt, nil, ""),
		[]Edit{
			Remove{Expression: exprSrc},
			Insert{Expression: exprTgt},
			Insert{Expression: literalNumber(2)},
			Insert{Expression: literalNumber(3)},
			Insert{Expression: literalNumber(4)},
			Move{Source: literalNumber(1), Target: literalNumber(1)},
		})

	validateDeltaOnly(t,
		diffDeltaOnly(t, exprSrc, exprTgt, []Matching{{exprSrc, exprTgt}}, ""),
		[]Edit{
			Insert{Expression: literalNumber(2)},
			Insert{Expression: literalNumber(3)},
			Insert{Expression: literalNumber(4)},
		})

	validateDeltaOnly(t,
		diffDeltaOnly(t, exprSrc, exprTgt, []Matching{{exprSrc, exprTgt}, {exprSrc, exprTgt}}, ""),
		[]Edit{
			Insert{Expression: literalNumber(2)},
			Insert{Expression: literalNumber(3)},
			Insert{Expression: literalNumber(4)},
		})

	// Replacing the target's first projection with the source's makes the
	// trees share a node, which forces the copying path.
	exprTgt.Expressions()[0].Replace(exprSrc.Expressions()[0])

	validateDeltaOnly(t,
		diffDeltaOnly(t, exprSrc, exprTgt, []Matching{{exprSrc, exprTgt}}, ""),
		[]Edit{
			Insert{Expression: literalNumber(2)},
			Insert{Expression: literalNumber(3)},
			Insert{Expression: literalNumber(4)},
		})
}

func TestDiffIdentifier(t *testing.T) {
	exprSrc := parse(t, "SELECT a FROM tbl", "")
	exprTgt := parse(t, "SELECT a, tbl.b from tbl", "")

	validateDeltaOnly(t,
		diffDeltaOnly(t, exprSrc, exprTgt, nil, ""),
		[]Edit{
			Insert{Expression: exp.NewColumn("b", "tbl", nil, nil)},
		})

	exprSrc = parse(t, "SELECT 1 AS c1, 2 AS c2", "")
	exprTgt = parse(t, "SELECT 2 AS c1, 3 AS c2", "")

	validateDeltaOnly(t,
		diffDeltaOnly(t, exprSrc, exprTgt, nil, ""),
		[]Edit{
			Remove{Expression: alias(literalNumber(1), "c1")},
			Remove{Expression: literalNumber(1)},
			Insert{Expression: alias(literalNumber(3), "c2")},
			Insert{Expression: literalNumber(3)},
			Update{Source: alias(literalNumber(2), "c2"), Target: alias(literalNumber(2), "c1")},
		})
}

// TestDiffDialectAware ports test_dialect_aware_diff (minus the logger
// assertions): a dialect-only construct diffed against its own copy is empty.
func TestDiffDialectAware(t *testing.T) {
	expression := parse(t, "SELECT foo FROM bar FOR UPDATE", "oracle")
	validateDeltaOnly(t, diffDeltaOnly(t, expression, expression.Copy(), nil, "oracle"), nil)
}

func TestDiffNonExpressionLeafDelta(t *testing.T) {
	exprSrc := parse(t, "SELECT a UNION SELECT b", "")
	exprTgt := parse(t, "SELECT a UNION ALL SELECT b", "")
	validateDeltaOnly(t,
		diffDeltaOnly(t, exprSrc, exprTgt, nil, ""),
		[]Edit{
			Update{Source: exprSrc, Target: exprTgt},
		})

	exprSrc = parse(t, "SELECT a FROM t ORDER BY b ASC", "")
	exprTgt = parse(t, "SELECT a FROM t ORDER BY b DESC", "")
	validateDeltaOnly(t,
		diffDeltaOnly(t, exprSrc, exprTgt, nil, ""),
		[]Edit{
			Update{
				Source: exprSrc.Find(exp.Order).Expressions()[0],
				Target: exprTgt.Find(exp.Order).Expressions()[0],
			},
		})

	exprSrc = parse(t, "SELECT a, b FROM t ORDER BY c ASC", "")
	exprTgt = parse(t, "SELECT b, a FROM t ORDER BY c DESC", "")
	validateDeltaOnly(t,
		diffDeltaOnly(t, exprSrc, exprTgt, nil, ""),
		[]Edit{
			Update{
				Source: exprSrc.Find(exp.Order).Expressions()[0],
				Target: exprTgt.Find(exp.Order).Expressions()[0],
			},
			Move{Source: exprSrc.Expressions()[0], Target: exprTgt.Expressions()[1]},
		})
}

func TestDiffNoneArgsAreNotTreatedAsLeaves(t *testing.T) {
	exprSrc := exp.New(exp.Column,
		"this", exp.ToIdentifier("b", nil),
		"table", exp.ToIdentifier("a", nil),
		"db", nil,
		"catalog", nil,
	)
	exprTgt := exp.New(exp.Column,
		"this", exp.ToIdentifier("b", nil),
		"table", exp.ToIdentifier("a", nil),
	)

	if got := len(exprSrc.ArgKeys()); got != 4 {
		t.Fatalf("expected 4 args on source, got %d", got)
	}
	if got := len(exprTgt.ArgKeys()); got != 2 {
		t.Fatalf("expected 2 args on target, got %d", got)
	}

	validateDeltaOnly(t, diffDeltaOnly(t, exprSrc, exprTgt, nil, ""), nil)
}

func TestDiffCommentsDoNotAffectDiff(t *testing.T) {
	exprSrc := parse(t, "select a from tbl", "")
	exprTgt := parse(t, "select a from tbl -- this is comment", "")

	from := exprTgt.GetExpr("from_").This()
	if got := from.Comments(); len(got) != 1 || got[0] != " this is comment" {
		t.Fatalf("unexpected comments: %#v", got)
	}
	validateDeltaOnly(t, diffDeltaOnly(t, exprSrc, exprTgt, nil, ""), nil)
}

// TestDiffKeep covers the non-delta path: identical trees produce only Keep
// edits. (Python's diff() default is delta_only=False.)
func TestDiffKeep(t *testing.T) {
	src := parse(t, "SELECT a, b FROM t", "")
	tgt := parse(t, "SELECT a, b FROM t", "")
	edits, err := Diff(src, tgt, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(edits) == 0 {
		t.Fatal("expected Keep edits")
	}
	for _, e := range edits {
		if _, ok := e.(Keep); !ok {
			t.Fatalf("expected only Keep edits, got %s", editKey(t, e))
		}
	}
}
