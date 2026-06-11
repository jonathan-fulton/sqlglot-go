// Port of the core cases of Python tests/test_lineage.py. Expected node
// names, source SQLs and attribution fields are taken from the upstream test
// file (pinned commit in UPSTREAM_VERSION), i.e. the values asserted by
// running tests/test_lineage.py with python3 against
// /Users/jonathanfulton/projects/sqlglot-parent/sqlglot.
package lineage

import (
	"sort"
	"testing"

	sqlglot "github.com/jonathan-fulton/sqlglot-go"
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/generator"
)

func mustLineage(t *testing.T, column string, sql any, opts Options) *Node {
	t.Helper()
	node, err := Lineage(column, sql, opts)
	if err != nil {
		t.Fatalf("lineage(%q): %v", column, err)
	}
	return node
}

func nodeSQL(t *testing.T, e *exp.Expression, dialect string) string {
	t.Helper()
	g, err := generator.New(dialect, generator.Options{})
	if err != nil {
		t.Fatal(err)
	}
	sql, err := g.Generate(e, true)
	if err != nil {
		t.Fatal(err)
	}
	return sql
}

func assertEq[T comparable](t *testing.T, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("got %v, want %v", got, want)
	}
}

// python: lineage("a", "SELECT a FROM z", schema={"x": {"a": "int"}},
// sources={"y": "SELECT * FROM x", "z": "SELECT a FROM y"})
func TestLineage(t *testing.T) {
	node := mustLineage(t, "a", "SELECT a FROM z", Options{
		Schema:  map[string]any{"x": map[string]any{"a": "int"}},
		Sources: map[string]any{"y": "SELECT * FROM x", "z": "SELECT a FROM y"},
	})
	assertEq(t, nodeSQL(t, node.Source, ""),
		"SELECT z.a AS a FROM (SELECT y.a AS a FROM (SELECT x.a AS a FROM x AS x) AS y /* source: y */) AS z /* source: z */")
	assertEq(t, node.SourceName, "")

	downstream := node.Downstream[0]
	assertEq(t, nodeSQL(t, downstream.Source, ""),
		"SELECT y.a AS a FROM (SELECT x.a AS a FROM x AS x) AS y /* source: y */")
	assertEq(t, downstream.SourceName, "z")

	downstream = downstream.Downstream[0]
	assertEq(t, nodeSQL(t, downstream.Source, ""), "SELECT x.a AS a FROM x AS x")
	assertEq(t, downstream.SourceName, "y")

	// test that sql is not modified
	sql := "SELECT a FROM x"
	ast := mustParse(t, sql, "")
	mustLineage(t, "a", ast, Options{})
	assertEq(t, nodeSQL(t, ast, ""), sql)

	// test that sources are not modified
	ast = mustParse(t, sql, "")
	sourceSQL := "SELECT a FROM y"
	source := mustParse(t, sourceSQL, "")
	mustLineage(t, "a", ast, Options{Sources: map[string]any{"x": source}})
	assertEq(t, nodeSQL(t, source, ""), sourceSQL)
}

func mustParse(t *testing.T, sql, dialect string) *exp.Expression {
	t.Helper()
	e, err := sqlglot.ParseOne(sql, sqlglot.Options{Read: dialect})
	if err != nil {
		t.Fatalf("parse %q: %v", sql, err)
	}
	return e
}

// python: lineage("a", "WITH z AS (SELECT a FROM y) SELECT a FROM z",
// schema={"x": {"a": "int"}}, sources={"y": "SELECT * FROM x"})
func TestLineageSQLWithCTE(t *testing.T) {
	node := mustLineage(t, "a", "WITH z AS (SELECT a FROM y) SELECT a FROM z", Options{
		Schema:  map[string]any{"x": map[string]any{"a": "int"}},
		Sources: map[string]any{"y": "SELECT * FROM x"},
	})
	assertEq(t, nodeSQL(t, node.Source, ""),
		"WITH z AS (SELECT y.a AS a FROM (SELECT x.a AS a FROM x AS x) AS y /* source: y */) SELECT z.a AS a FROM z AS z")
	assertEq(t, node.SourceName, "")
	assertEq(t, node.ReferenceNodeName, "")

	// Node containing expanded CTE expression
	downstream := node.Downstream[0]
	assertEq(t, nodeSQL(t, downstream.Source, ""),
		"SELECT y.a AS a FROM (SELECT x.a AS a FROM x AS x) AS y /* source: y */")
	assertEq(t, downstream.SourceName, "")
	assertEq(t, downstream.ReferenceNodeName, "z")

	downstream = downstream.Downstream[0]
	assertEq(t, nodeSQL(t, downstream.Source, ""), "SELECT x.a AS a FROM x AS x")
	assertEq(t, downstream.SourceName, "y")
	assertEq(t, downstream.ReferenceNodeName, "")
}

// python: lineage("a", "SELECT a FROM z", schema={"x": {"a": "int"}},
// sources={"z": "WITH y AS (SELECT * FROM x) SELECT a FROM y"})
func TestLineageSourceWithCTE(t *testing.T) {
	node := mustLineage(t, "a", "SELECT a FROM z", Options{
		Schema:  map[string]any{"x": map[string]any{"a": "int"}},
		Sources: map[string]any{"z": "WITH y AS (SELECT * FROM x) SELECT a FROM y"},
	})
	assertEq(t, nodeSQL(t, node.Source, ""),
		"SELECT z.a AS a FROM (WITH y AS (SELECT x.a AS a FROM x AS x) SELECT y.a AS a FROM y AS y) AS z /* source: z */")
	assertEq(t, node.SourceName, "")
	assertEq(t, node.ReferenceNodeName, "")

	downstream := node.Downstream[0]
	assertEq(t, nodeSQL(t, downstream.Source, ""),
		"WITH y AS (SELECT x.a AS a FROM x AS x) SELECT y.a AS a FROM y AS y")
	assertEq(t, downstream.SourceName, "z")
	assertEq(t, downstream.ReferenceNodeName, "")

	downstream = downstream.Downstream[0]
	assertEq(t, nodeSQL(t, downstream.Source, ""), "SELECT x.a AS a FROM x AS x")
	assertEq(t, downstream.SourceName, "z")
	assertEq(t, downstream.ReferenceNodeName, "y")
}

// python: lineage("a", "WITH y AS (SELECT * FROM x) SELECT a FROM y")
func TestLineageSourceWithStar(t *testing.T) {
	node := mustLineage(t, "a", "WITH y AS (SELECT * FROM x) SELECT a FROM y", Options{})
	assertEq(t, nodeSQL(t, node.Source, ""),
		"WITH y AS (SELECT * FROM x AS x) SELECT y.a AS a FROM y AS y")
	assertEq(t, node.SourceName, "")
	assertEq(t, node.ReferenceNodeName, "")

	downstream := node.Downstream[0]
	assertEq(t, nodeSQL(t, downstream.Source, ""), "SELECT * FROM x AS x")
	assertEq(t, downstream.SourceName, "")
	assertEq(t, downstream.ReferenceNodeName, "y")
}

// python: lineage("*", "SELECT * from x JOIN y USING (uid)")
func TestLineageJoinWithStar(t *testing.T) {
	node := mustLineage(t, "*", "SELECT * from x JOIN y USING (uid)", Options{})
	assertEq(t, nodeSQL(t, node.Source, ""),
		"SELECT * FROM x AS x JOIN y AS y ON x.uid = y.uid")
	assertEq(t, node.SourceName, "")
	assertEq(t, node.ReferenceNodeName, "")
	assertEq(t, len(node.Downstream), 2)

	downstream := node.Downstream[0]
	assertEq(t, nodeSQL(t, downstream.Expression, ""), "x AS x")
	assertEq(t, downstream.Name, "*")

	downstream = node.Downstream[1]
	assertEq(t, nodeSQL(t, downstream.Expression, ""), "y AS y")
	assertEq(t, downstream.Name, "*")
}

// python: lineage("*", "SELECT x.* from x JOIN y USING (uid)")
func TestLineageJoinWithQualifiedStar(t *testing.T) {
	node := mustLineage(t, "*", "SELECT x.* from x JOIN y USING (uid)", Options{})
	assertEq(t, nodeSQL(t, node.Source, ""),
		"SELECT x.* FROM x AS x JOIN y AS y ON x.uid = y.uid")
	assertEq(t, node.SourceName, "")
	assertEq(t, node.ReferenceNodeName, "")
	assertEq(t, len(node.Downstream), 1)

	downstream := node.Downstream[0]
	assertEq(t, nodeSQL(t, downstream.Expression, ""), "x AS x")
	assertEq(t, downstream.Name, "x.*")
}

// python: lineage("a", "WITH y AS (SELECT * FROM x) SELECT a FROM y JOIN z USING (uid)")
func TestLineageExternalCol(t *testing.T) {
	node := mustLineage(t, "a", "WITH y AS (SELECT * FROM x) SELECT a FROM y JOIN z USING (uid)", Options{})
	assertEq(t, nodeSQL(t, node.Source, ""),
		"WITH y AS (SELECT * FROM x AS x) SELECT a AS a FROM y AS y JOIN z AS z ON y.uid = z.uid")
	assertEq(t, node.SourceName, "")
	assertEq(t, node.ReferenceNodeName, "")

	downstream := node.Downstream[0]
	assertEq(t, nodeSQL(t, downstream.Source, ""), "?")
	assertEq(t, downstream.SourceName, "")
	assertEq(t, downstream.ReferenceNodeName, "")
}

// python: lineage("a", "SELECT a FROM y", sources={"y": "SELECT a FROM
// (VALUES (1), (2)) AS t (a)"})
func TestLineageValues(t *testing.T) {
	node := mustLineage(t, "a", "SELECT a FROM y", Options{
		Sources: map[string]any{"y": "SELECT a FROM (VALUES (1), (2)) AS t (a)"},
	})
	assertEq(t, nodeSQL(t, node.Source, ""),
		"SELECT y.a AS a FROM (SELECT t.a AS a FROM (VALUES (1), (2)) AS t(a)) AS y /* source: y */")
	assertEq(t, node.SourceName, "")

	downstream := node.Downstream[0]
	assertEq(t, nodeSQL(t, downstream.Source, ""), "SELECT t.a AS a FROM (VALUES (1), (2)) AS t(a)")
	assertEq(t, nodeSQL(t, downstream.Expression, ""), "t.a AS a")
	assertEq(t, downstream.SourceName, "y")

	downstream = downstream.Downstream[0]
	assertEq(t, nodeSQL(t, downstream.Source, ""), "(VALUES (1), (2)) AS t(a)")
	assertEq(t, nodeSQL(t, downstream.Expression, ""), "a")
	assertEq(t, downstream.SourceName, "y")
}

// python: lineage("c2", "WITH t1 AS (SELECT * FROM a.b.t2), inter AS (SELECT
// * FROM t1) SELECT * FROM inter", schema={"a": {"b": {"t1": {"c1": "int"},
// "t2": {"c2": "int"}}}})
func TestLineageCTENameAppearsInSchema(t *testing.T) {
	schema := map[string]any{"a": map[string]any{"b": map[string]any{
		"t1": map[string]any{"c1": "int"},
		"t2": map[string]any{"c2": "int"},
	}}}

	node := mustLineage(t, "c2",
		"WITH t1 AS (SELECT * FROM a.b.t2), inter AS (SELECT * FROM t1) SELECT * FROM inter",
		Options{Schema: schema})

	assertEq(t, nodeSQL(t, node.Source, ""),
		"WITH t1 AS (SELECT t2.c2 AS c2 FROM a.b.t2 AS t2), inter AS (SELECT t1.c2 AS c2 FROM t1 AS t1) SELECT inter.c2 AS c2 FROM inter AS inter")
	assertEq(t, node.SourceName, "")

	downstream := node.Downstream[0]
	assertEq(t, nodeSQL(t, downstream.Source, ""), "SELECT t1.c2 AS c2 FROM t1 AS t1")
	assertEq(t, nodeSQL(t, downstream.Expression, ""), "t1.c2 AS c2")
	assertEq(t, downstream.SourceName, "")

	downstream = downstream.Downstream[0]
	assertEq(t, nodeSQL(t, downstream.Source, ""), "SELECT t2.c2 AS c2 FROM a.b.t2 AS t2")
	assertEq(t, nodeSQL(t, downstream.Expression, ""), "t2.c2 AS c2")
	assertEq(t, downstream.SourceName, "")

	downstream = downstream.Downstream[0]
	assertEq(t, nodeSQL(t, downstream.Source, ""), "a.b.t2 AS t2")
	assertEq(t, nodeSQL(t, downstream.Expression, ""), "a.b.t2 AS t2")
	assertEq(t, downstream.SourceName, "")

	assertEq(t, len(downstream.Downstream), 0)
}

// python: lineage("x", "SELECT ax AS x FROM a UNION SELECT bx FROM b UNION
// SELECT cx FROM c") and the subquery-wrapped variant
func TestLineageUnion(t *testing.T) {
	node := mustLineage(t, "x",
		"SELECT ax AS x FROM a UNION SELECT bx FROM b UNION SELECT cx FROM c", Options{})
	assertEq(t, len(node.Downstream), 3)

	node = mustLineage(t, "x",
		"SELECT x FROM (SELECT ax AS x FROM a UNION SELECT bx FROM b UNION SELECT cx FROM c)", Options{})
	assertEq(t, len(node.Downstream), 3)
}

// python: lineage("VALUE", "SELECT FLATTENED.VALUE FROM TEST_TABLE, LATERAL
// FLATTEN(INPUT => RESULT, OUTER => TRUE) FLATTENED", dialect="snowflake")
// and the MODEL_ALIAS variant
func TestLineageLateralFlatten(t *testing.T) {
	node := mustLineage(t, "VALUE",
		"SELECT FLATTENED.VALUE FROM TEST_TABLE, LATERAL FLATTEN(INPUT => RESULT, OUTER => TRUE) FLATTENED",
		Options{Dialect: "snowflake"})
	assertEq(t, node.Name, "VALUE")

	downstream := node.Downstream[0]
	assertEq(t, downstream.Name, "FLATTENED.VALUE")
	assertEq(t, nodeSQL(t, downstream.Source, "snowflake"),
		"LATERAL FLATTEN(INPUT => TEST_TABLE.RESULT, OUTER => TRUE) AS FLATTENED(SEQ, KEY, PATH, INDEX, VALUE, THIS)")
	assertEq(t, nodeSQL(t, downstream.Expression, "snowflake"), "VALUE")
	assertEq(t, len(downstream.Downstream), 1)

	downstream = downstream.Downstream[0]
	assertEq(t, downstream.Name, "TEST_TABLE.RESULT")
	assertEq(t, nodeSQL(t, downstream.Source, "snowflake"), "TEST_TABLE AS TEST_TABLE")

	node = mustLineage(t, "FIELD",
		"SELECT FLATTENED.VALUE:field::text AS FIELD FROM SNOWFLAKE.SCHEMA.MODEL AS MODEL_ALIAS, LATERAL FLATTEN(INPUT => MODEL_ALIAS.A) AS FLATTENED",
		Options{
			Schema: map[string]any{"SNOWFLAKE": map[string]any{"SCHEMA": map[string]any{
				"TABLE": map[string]any{"A": "integer"},
			}}},
			Sources: map[string]any{"SNOWFLAKE.SCHEMA.MODEL": "SELECT A FROM SNOWFLAKE.SCHEMA.TABLE"},
			Dialect: "snowflake",
		})
	assertEq(t, node.Name, "FIELD")

	downstream = node.Downstream[0]
	assertEq(t, downstream.Name, "FLATTENED.VALUE")
	assertEq(t, nodeSQL(t, downstream.Source, "snowflake"),
		"LATERAL FLATTEN(INPUT => MODEL_ALIAS.A) AS FLATTENED(SEQ, KEY, PATH, INDEX, VALUE, THIS)")
	assertEq(t, nodeSQL(t, downstream.Expression, "snowflake"), "VALUE")
	assertEq(t, len(downstream.Downstream), 1)

	downstream = downstream.Downstream[0]
	assertEq(t, downstream.Name, "MODEL_ALIAS.A")
	assertEq(t, downstream.SourceName, "SNOWFLAKE.SCHEMA.MODEL")
	assertEq(t, nodeSQL(t, downstream.Source, "snowflake"),
		"SELECT TABLE.A AS A FROM SNOWFLAKE.SCHEMA.TABLE AS TABLE")
	assertEq(t, nodeSQL(t, downstream.Expression, "snowflake"), "TABLE.A AS A")
	assertEq(t, len(downstream.Downstream), 1)

	downstream = downstream.Downstream[0]
	assertEq(t, downstream.Name, "TABLE.A")
	assertEq(t, nodeSQL(t, downstream.Source, "snowflake"), "SNOWFLAKE.SCHEMA.TABLE AS TABLE")
	assertEq(t, nodeSQL(t, downstream.Expression, "snowflake"), "SNOWFLAKE.SCHEMA.TABLE AS TABLE")
}

// python: the four lineage() calls of TestLineage.test_subquery
func TestSubquery(t *testing.T) {
	node := mustLineage(t, "output",
		"SELECT (SELECT max(t3.my_column) my_column FROM foo t3) AS output FROM table3", Options{})
	assertEq(t, node.Name, "output")
	node = node.Downstream[0]
	assertEq(t, node.Name, "my_column")
	node = node.Downstream[0]
	assertEq(t, node.Name, "t3.my_column")
	assertEq(t, nodeSQL(t, node.Source, ""), "foo AS t3")

	node = mustLineage(t, "y",
		"SELECT SUM((SELECT max(a) a from x) + (SELECT min(b) b from x) + c) AS y FROM x", Options{})
	assertEq(t, node.Name, "y")
	assertEq(t, len(node.Downstream), 3)
	assertEq(t, node.Downstream[0].Name, "a")
	assertEq(t, node.Downstream[1].Name, "b")
	assertEq(t, node.Downstream[2].Name, "x.c")

	node = mustLineage(t, "x",
		"WITH cte AS (SELECT a, b FROM z) SELECT sum(SELECT a FROM cte) AS x, (SELECT b FROM cte) as y FROM cte", Options{})
	assertEq(t, node.Name, "x")
	assertEq(t, len(node.Downstream), 1)
	node = node.Downstream[0]
	assertEq(t, node.Name, "a")
	node = node.Downstream[0]
	assertEq(t, node.Name, "cte.a")
	assertEq(t, node.ReferenceNodeName, "cte")
	node = node.Downstream[0]
	assertEq(t, node.Name, "z.a")

	node = mustLineage(t, "a", `
            WITH foo AS (
              SELECT
                1 AS a
            ), bar AS (
              (
                SELECT
                  a + 1 AS a
                FROM foo
              )
            )
            (
              SELECT
                a + b AS a
              FROM bar
              CROSS JOIN (
                SELECT
                  2 AS b
              ) AS baz
            )
            `, Options{})
	assertEq(t, node.Name, "a")
	assertEq(t, len(node.Downstream), 2)
	sorted := append([]*Node(nil), node.Downstream...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	a, b := sorted[0], sorted[1]
	assertEq(t, a.Name, "bar.a")
	assertEq(t, len(a.Downstream), 1)
	assertEq(t, b.Name, "baz.b")
	assertEq(t, len(b.Downstream), 0)

	node = a.Downstream[0]
	assertEq(t, node.Name, "foo.a")

	// Select from derived table
	node = mustLineage(t, "a", "SELECT a FROM (SELECT a FROM x) subquery", Options{})
	assertEq(t, node.Name, "a")
	assertEq(t, len(node.Downstream), 1)
	node = node.Downstream[0]
	assertEq(t, node.Name, "subquery.a")
	assertEq(t, node.ReferenceNodeName, "subquery")

	node = mustLineage(t, "a", "SELECT a FROM (SELECT a FROM x)", Options{})
	assertEq(t, node.Name, "a")
	assertEq(t, len(node.Downstream), 1)
	node = node.Downstream[0]
	assertEq(t, node.Name, "_0.a")
	assertEq(t, node.ReferenceNodeName, "_0")
}

// python: TestLineage.test_lineage_cte_union
func TestLineageCTEUnion(t *testing.T) {
	query := `
        WITH dataset AS (
            SELECT *
            FROM catalog.db.table_a

            UNION

            SELECT *
            FROM catalog.db.table_b
        )

        SELECT x, created_at FROM dataset;
        `
	node := mustLineage(t, "x", query, Options{})

	assertEq(t, node.Name, "x")

	downstreamA := node.Downstream[0]
	assertEq(t, downstreamA.Name, "0")
	assertEq(t, nodeSQL(t, downstreamA.Source, ""), "SELECT * FROM catalog.db.table_a AS table_a")
	assertEq(t, downstreamA.ReferenceNodeName, "dataset")
	downstreamB := node.Downstream[1]
	assertEq(t, downstreamB.Name, "0")
	assertEq(t, nodeSQL(t, downstreamB.Source, ""), "SELECT * FROM catalog.db.table_b AS table_b")
	assertEq(t, downstreamB.ReferenceNodeName, "dataset")
}

// python: TestLineage.test_lineage_no_self_loops_with_multi_aliased_union_cte
func TestLineageNoSelfLoopsWithMultiAliasedUnionCTE(t *testing.T) {
	query := `
        WITH three_way AS (
            SELECT a FROM t1
            UNION ALL
            SELECT a FROM t2
            UNION ALL
            SELECT a FROM t3
        ),
        attached AS (
            SELECT COALESCE(r1.a, r2.a) AS a
            FROM three_way AS r1
            LEFT JOIN three_way AS r2 ON r1.a = r2.a
        )
        SELECT a FROM attached
        `
	node := mustLineage(t, "a", query, Options{})

	visited := map[*Node]bool{}
	type frame struct {
		node *Node
		path map[*Node]bool
	}
	stack := []frame{{node, map[*Node]bool{node: true}}}
	for len(stack) > 0 {
		current := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if visited[current.node] {
			continue
		}
		visited[current.node] = true
		for _, child := range current.node.Downstream {
			if current.path[child] {
				t.Fatalf("cycle detected at node %q", child.Name)
			}
			path := map[*Node]bool{child: true}
			for k := range current.path {
				path[k] = true
			}
			stack = append(stack, frame{child, path})
		}
	}
}

// python: TestLineage.test_lineage_source_union
func TestLineageSourceUnion(t *testing.T) {
	node := mustLineage(t, "x", "SELECT x, created_at FROM dataset;", Options{
		Sources: map[string]any{
			"dataset": `
                SELECT *
                FROM catalog.db.table_a

                UNION

                SELECT *
                FROM catalog.db.table_b
                `,
		},
	})

	assertEq(t, node.Name, "x")

	downstreamA := node.Downstream[0]
	assertEq(t, downstreamA.Name, "0")
	assertEq(t, downstreamA.SourceName, "dataset")
	assertEq(t, nodeSQL(t, downstreamA.Source, ""), "SELECT * FROM catalog.db.table_a AS table_a")
	assertEq(t, downstreamA.ReferenceNodeName, "")
	downstreamB := node.Downstream[1]
	assertEq(t, downstreamB.Name, "0")
	assertEq(t, downstreamB.SourceName, "dataset")
	assertEq(t, nodeSQL(t, downstreamB.Source, ""), "SELECT * FROM catalog.db.table_b AS table_b")
	assertEq(t, downstreamB.ReferenceNodeName, "")
}

// python: lineage("x", "SELECT x from (SELECT * from table_a)")
func TestSelectStar(t *testing.T) {
	node := mustLineage(t, "x", "SELECT x from (SELECT * from table_a)", Options{})

	assertEq(t, node.Name, "x")

	downstream := node.Downstream[0]
	assertEq(t, downstream.Name, "_0.x")
	assertEq(t, nodeSQL(t, downstream.Source, ""), "SELECT * FROM table_a AS table_a")

	downstream = downstream.Downstream[0]
	assertEq(t, downstream.Name, "*")
	assertEq(t, nodeSQL(t, downstream.Source, ""), "table_a AS table_a")
}

// python: TestLineage.test_unnest
func TestUnnest(t *testing.T) {
	node := mustLineage(t, "b",
		"with _data as (select [struct(1 as a, 2 as b)] as col) select b from _data cross join unnest(col)",
		Options{})
	assertEq(t, node.Name, "b")
}

// python: TestLineage.test_lineage_normalize
func TestLineageNormalize(t *testing.T) {
	node := mustLineage(t, "a", "WITH x AS (SELECT 1 a) SELECT a FROM x", Options{Dialect: "snowflake"})
	assertEq(t, node.Name, "A")

	if _, err := Lineage(`"a"`, "WITH x AS (SELECT 1 a) SELECT a FROM x", Options{Dialect: "snowflake"}); err == nil {
		t.Error("expected an error for quoted lowercase column")
	}

	if _, err := Lineage("b", "SELECT a,b FROM table1 UNION ALL BY NAME SELECT a FROM table2",
		Options{Dialect: "duckdb"}); err == nil {
		t.Error("expected an error for mismatched union projections")
	}
}

// python: TestLineage.test_ddl_lineage (oracle INSERT with hints). The
// upstream test uses TO_DATE, which the Go oracle parser doesn't support yet;
// UPPER is used instead, with the expected values recomputed via
//
//	python3 -c "from sqlglot.lineage import lineage; \
//	  n = lineage('y', <sql>, dialect='oracle'); \
//	  print(n.name, n.expression.sql(dialect='oracle')); \
//	  d = n.downstream[0]; print(d.name, d.expression.sql(dialect='oracle'))"
func TestDDLLineage(t *testing.T) {
	sql := `
        INSERT /*+ HINT1 */
        INTO target (x, y)
        SELECT subq.x, subq.y
        FROM (
          SELECT /*+ HINT2 */
            t.x AS x,
            UPPER('2023-12-19') AS y
          FROM s.t t
          WHERE 1 = 1 AND y = UPPER('2023-12-19')
        ) subq
        `
	node := mustLineage(t, "y", sql, Options{Dialect: "oracle"})

	assertEq(t, node.Name, "Y")
	assertEq(t, nodeSQL(t, node.Expression, "oracle"), "SUBQ.Y AS Y")

	downstream := node.Downstream[0]
	assertEq(t, downstream.Name, "SUBQ.Y")
	assertEq(t, nodeSQL(t, downstream.Expression, "oracle"), "UPPER('2023-12-19') AS Y")
}

// python: TestLineage.test_trim (trim_selects=False)
func TestTrim(t *testing.T) {
	sql := `
            SELECT a, b, c
            FROM (select a, b, c from y) z
        `
	node := mustLineage(t, "a", sql, Options{TrimSelects: boolPtr(false)})

	assertEq(t, node.Name, "a")
	assertEq(t, nodeSQL(t, node.Source, ""),
		"SELECT z.a AS a, z.b AS b, z.c AS c FROM (SELECT y.a AS a, y.b AS b, y.c AS c FROM y AS y) AS z")

	downstream := node.Downstream[0]
	assertEq(t, downstream.Name, "z.a")
	assertEq(t, nodeSQL(t, downstream.Source, ""), "SELECT y.a AS a, y.b AS b, y.c AS c FROM y AS y")
}

// python: TestLineage.test_node_name_doesnt_contain_comment
func TestNodeNameDoesntContainComment(t *testing.T) {
	node := mustLineage(t, "x", "SELECT * FROM (SELECT x /* c */ FROM t1) AS t2", Options{})

	assertEq(t, len(node.Downstream), 1)
	assertEq(t, len(node.Downstream[0].Downstream), 1)
	assertEq(t, node.Downstream[0].Downstream[0].Name, "t1.x")
}

// python: TestLineage.test_pivot_without_alias
func TestPivotWithoutAlias(t *testing.T) {
	sql := `
        SELECT
            a as other_a
        FROM (select value,category from sample_data)
        PIVOT (
            sum(value)
            FOR category IN ('a', 'b')
        );
        `
	node := mustLineage(t, "other_a", sql, Options{})

	assertEq(t, node.Downstream[0].Name, "_0.value")
	assertEq(t, node.Downstream[0].Downstream[0].Name, "sample_data.value")
}

// python: TestLineage.test_pivot_with_alias
func TestPivotWithAlias(t *testing.T) {
	sql := `
            SELECT
                cat_a_s as other_as
            FROM sample_data
            PIVOT (
                sum(value) as s, max(price)
                FOR category IN ('a' as cat_a, 'b')
            )
        `
	node := mustLineage(t, "other_as", sql, Options{})

	assertEq(t, len(node.Downstream), 1)
	assertEq(t, node.Downstream[0].Name, "sample_data.value")
}

// python: TestLineage.test_pivot_with_cte
func TestPivotWithCTE(t *testing.T) {
	sql := `
        WITH t as (
            SELECT
                a as other_a
            FROM sample_data
            PIVOT (
                sum(value)
                FOR category IN ('a', 'b')
            )
        )
        select other_a from t
        `
	node := mustLineage(t, "other_a", sql, Options{})

	assertEq(t, node.Downstream[0].Name, "t.other_a")
	assertEq(t, node.Downstream[0].ReferenceNodeName, "t")
	assertEq(t, node.Downstream[0].Downstream[0].Name, "sample_data.value")
}

// python: TestLineage.test_pivot_with_implicit_column_of_pivoted_source
func TestPivotWithImplicitColumnOfPivotedSource(t *testing.T) {
	sql := `
        SELECT empid
        FROM quarterly_sales
            PIVOT(SUM(amount) FOR quarter IN (
            '2023_Q1',
            '2023_Q2',
            '2023_Q3'))
        ORDER BY empid;
        `
	node := mustLineage(t, "empid", sql, Options{})

	assertEq(t, node.Downstream[0].Name, "quarterly_sales.empid")
}

// python: TestLineage.test_unpivot (snowflake)
func TestUnpivot(t *testing.T) {
	sql := `
        SELECT id, metric_name, score
        FROM sales UNPIVOT (score FOR metric_name IN (jan, feb))
        `
	schema := map[string]any{"sales": map[string]any{"id": "int", "jan": "int", "feb": "int"}}

	downstreamNames := func(node *Node) []string {
		var names []string
		for _, d := range node.Downstream {
			names = append(names, d.Name)
		}
		return names
	}

	node := mustLineage(t, "score", sql, Options{Schema: schema, Dialect: "snowflake"})
	assertEq(t, len(node.Downstream), 2)
	assertEq(t, downstreamNames(node)[0], "SALES.JAN")
	assertEq(t, downstreamNames(node)[1], "SALES.FEB")

	node = mustLineage(t, "metric_name", sql, Options{Schema: schema, Dialect: "snowflake"})
	assertEq(t, len(node.Downstream), 2)
	assertEq(t, downstreamNames(node)[0], "SALES.JAN")
	assertEq(t, downstreamNames(node)[1], "SALES.FEB")

	node = mustLineage(t, "id", sql, Options{Schema: schema, Dialect: "snowflake"})
	assertEq(t, len(node.Downstream), 1)
	assertEq(t, downstreamNames(node)[0], "SALES.ID")
}

// python: TestLineage.test_table_udtf_snowflake
func TestTableUDTFSnowflake(t *testing.T) {
	lateralFlatten := `
        SELECT f.value:external_id::string AS external_id
        FROM database_name.schema_name.table_name AS raw,
        LATERAL FLATTEN(events) AS f
        `
	tableFlatten := `
        SELECT f.value:external_id::string AS external_id
        FROM database_name.schema_name.table_name AS raw
        JOIN TABLE(FLATTEN(events)) AS f
        `

	lateralNode := mustLineage(t, "external_id", lateralFlatten, Options{Dialect: "snowflake"})
	tableNode := mustLineage(t, "external_id", tableFlatten, Options{Dialect: "snowflake"})

	assertEq(t, lateralNode.Name, "EXTERNAL_ID")
	assertEq(t, tableNode.Name, "EXTERNAL_ID")

	lateralNode = lateralNode.Downstream[0]
	tableNode = tableNode.Downstream[0]

	assertEq(t, lateralNode.Name, "F.VALUE")
	assertEq(t, nodeSQL(t, lateralNode.Source, "snowflake"),
		"LATERAL FLATTEN(RAW.EVENTS) AS F(SEQ, KEY, PATH, INDEX, VALUE, THIS)")

	assertEq(t, tableNode.Name, "F.VALUE")
	assertEq(t, nodeSQL(t, tableNode.Source, "snowflake"), "TABLE(FLATTEN(RAW.EVENTS)) AS F")

	lateralNode = lateralNode.Downstream[0]
	tableNode = tableNode.Downstream[0]

	assertEq(t, lateralNode.Name, "RAW.EVENTS")
	assertEq(t, nodeSQL(t, lateralNode.Source, "snowflake"), "DATABASE_NAME.SCHEMA_NAME.TABLE_NAME AS RAW")

	assertEq(t, tableNode.Name, "RAW.EVENTS")
	assertEq(t, nodeSQL(t, tableNode.Source, "snowflake"), "DATABASE_NAME.SCHEMA_NAME.TABLE_NAME AS RAW")
}

// python: TestLineage.test_copy_flag
func TestCopyFlag(t *testing.T) {
	schema := map[string]any{"x": map[string]any{"a": "int"}}

	query := mustParse(t, "SELECT a FROM z", "")
	sources := map[string]any{
		"y": mustParse(t, "SELECT * FROM x", ""),
		"z": mustParse(t, "SELECT * FROM y", ""),
	}
	mustLineage(t, "a", query, Options{Schema: schema, Sources: sources, Copy: boolPtr(false)})
	assertEq(t, nodeSQL(t, sources["y"].(*exp.Expression), ""), "SELECT * FROM x")
	assertEq(t, nodeSQL(t, sources["z"].(*exp.Expression), ""), "SELECT * FROM y")
	assertEq(t, nodeSQL(t, query, ""),
		"SELECT z.a AS a FROM (SELECT y.a AS a FROM (SELECT x.a AS a FROM x AS x) AS y /* source: y */) AS z /* source: z */")

	query = mustParse(t, "SELECT a FROM z", "")
	sources = map[string]any{
		"y": mustParse(t, "SELECT * FROM x", ""),
		"z": mustParse(t, "SELECT * FROM y", ""),
	}
	mustLineage(t, "a", query, Options{Schema: schema, Sources: sources, Copy: boolPtr(true)})
	assertEq(t, nodeSQL(t, sources["y"].(*exp.Expression), ""), "SELECT * FROM x")
	assertEq(t, nodeSQL(t, sources["z"].(*exp.Expression), ""), "SELECT * FROM y")
	assertEq(t, nodeSQL(t, query, ""), "SELECT a FROM z")

	query = mustParse(t, "SELECT a FROM x", "")
	mustLineage(t, "a", query, Options{Schema: schema, Copy: boolPtr(false)})
	assertEq(t, nodeSQL(t, query, ""), "SELECT x.a AS a FROM x AS x")

	query = mustParse(t, "SELECT a FROM x", "")
	mustLineage(t, "a", query, Options{Schema: schema, Copy: boolPtr(true)})
	assertEq(t, nodeSQL(t, query, ""), "SELECT a FROM x")
}

// python: TestLineage.test_lineage_cte_self_join_distinct_aliases
func TestLineageCTESelfJoinDistinctAliases(t *testing.T) {
	node := mustLineage(t, "combined",
		"WITH shared AS (SELECT a FROM x) SELECT s1.a + s2.a AS combined FROM shared s1, shared s2",
		Options{Schema: map[string]any{"x": map[string]any{"a": "int"}}})
	var names []string
	for _, d := range node.Downstream {
		names = append(names, d.Name)
	}
	sort.Strings(names)
	assertEq(t, len(names), 2)
	assertEq(t, names[0], "s1.a")
	assertEq(t, names[1], "s2.a")
}

// python: TestLineage.test_lineage_all_columns (column=None)
func TestLineageAllColumns(t *testing.T) {
	result, err := LineageAll("SELECT a, b + 1 AS bp FROM x", Options{
		Schema: map[string]any{"x": map[string]any{"a": "int", "b": "int"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 2 {
		t.Fatalf("expected 2 columns, got %d", len(result))
	}
	if result["a"] == nil || result["bp"] == nil {
		t.Fatalf("expected keys a, bp; got %v", result)
	}

	single := mustLineage(t, "a", "SELECT a, b + 1 AS bp FROM x", Options{
		Schema: map[string]any{"x": map[string]any{"a": "int", "b": "int"}},
	})
	assertEq(t, result["a"].Name, single.Name)
	assertEq(t, len(result["a"].Downstream), len(single.Downstream))
	for i := range single.Downstream {
		assertEq(t, result["a"].Downstream[i].Name, single.Downstream[i].Name)
	}
}

// python: TestLineage.test_lineage_on_node_hook
func TestLineageOnNodeHook(t *testing.T) {
	var nodesVisited []string
	hook := func(node *Node) {
		nodesVisited = append(nodesVisited, node.Name)
		if node.Payload == nil {
			node.Payload = map[string]any{}
		}
		node.Payload["seen"] = true
	}

	result, err := LineageAll("WITH t AS (SELECT a + 1 AS v FROM x) SELECT v FROM t", Options{
		Schema: map[string]any{"x": map[string]any{"a": "int"}},
		OnNode: hook,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(nodesVisited) < 3 {
		t.Fatalf("expected >= 3 on_node calls, got %d", len(nodesVisited))
	}
	for _, n := range result["v"].Walk() {
		if n.Payload == nil || n.Payload["seen"] != true {
			t.Fatalf("node %q missing payload", n.Name)
		}
	}
}

// python: TestLineage.test_lineage_all_columns_shares_nodes_across_outputs
func TestLineageAllColumnsSharesNodes(t *testing.T) {
	result, err := LineageAll("WITH t AS (SELECT a, b FROM x) SELECT a, a + b AS ab FROM t", Options{
		Schema: map[string]any{"x": map[string]any{"a": "int", "b": "int"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	aViaA := result["a"].Downstream[0]
	var aViaAB *Node
	for _, d := range result["ab"].Downstream {
		if d.Name == "t.a" {
			aViaAB = d
			break
		}
	}
	if aViaAB == nil {
		t.Fatal("expected ab to reference t.a")
	}
	if aViaA != aViaAB {
		t.Error("expected t.a node to be shared between outputs")
	}
	if aViaA.Downstream[0] != aViaAB.Downstream[0] {
		t.Error("expected x.a leaf to be shared")
	}
}
