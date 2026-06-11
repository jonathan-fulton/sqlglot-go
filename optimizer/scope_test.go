// Port of the scope assertions in Python tests/test_optimizer.py
// (TestOptimizer.test_scope and test_scope_warning).
package optimizer_test

import (
	"sort"
	"strings"
	"testing"

	sqlglot "github.com/jonathan-fulton/sqlglot-go"
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/generator"
	"github.com/jonathan-fulton/sqlglot-go/optimizer"
)

func parseOne(t *testing.T, sql, dialect string) *exp.Expression {
	t.Helper()
	e, err := sqlglot.ParseOne(sql, sqlglot.Options{Read: dialect})
	if err != nil {
		t.Fatalf("parse %q (dialect %q): %v", sql, dialect, err)
	}
	return e
}

// sqlOf mirrors Python's expression.sql() with the base dialect.
func sqlOf(t *testing.T, e *exp.Expression) string {
	t.Helper()
	g, err := generator.New("", generator.Options{})
	if err != nil {
		t.Fatal(err)
	}
	out, err := g.Generate(e, true)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	return out
}

func sortedSourceNames(sm *optimizer.SourceMap) []string {
	names := append([]string(nil), sm.Names()...)
	sort.Strings(names)
	return names
}

func sortedNames[V any](m map[string]V) []string {
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func assertStrings(t *testing.T, got, want []string, msg string) {
	t.Helper()
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("%s: got %q, want %q", msg, got, want)
	}
}

func sortedSQLSet(t *testing.T, nodes []*exp.Expression) []string {
	t.Helper()
	set := map[string]bool{}
	for _, n := range nodes {
		set[sqlOf(t, n)] = true
	}
	return sortedNames(set)
}

func TestScope(t *testing.T) {
	ast := parseOne(t, "SELECT IF(a IN UNNEST(b), 1, 0) AS c FROM t", "bigquery")
	// Python: build_scope(ast).columns == [exp.column("a"), exp.column("b")]
	columns := optimizer.BuildScope(ast).Columns()
	if len(columns) != 2 || sqlOf(t, columns[0]) != "a" || sqlOf(t, columns[1]) != "b" {
		t.Errorf("bigquery IN UNNEST columns: got %v", sortedSQLSet(t, columns))
	}

	manyUnions := parseOne(t, strings.Join(repeated("SELECT x FROM t", 10000), " UNION ALL "), "")
	scopesUsingTraverse := optimizer.BuildScope(manyUnions).Traverse()
	scopesUsingTraverseScope := optimizer.TraverseScope(manyUnions)
	if len(scopesUsingTraverse) != len(scopesUsingTraverseScope) {
		t.Errorf("many unions: traverse len %d != traverse_scope len %d",
			len(scopesUsingTraverse), len(scopesUsingTraverseScope))
	}
	for i := range scopesUsingTraverse {
		if scopesUsingTraverse[i].Expression != scopesUsingTraverseScope[i].Expression {
			t.Fatalf("many unions: expression mismatch at %d", i)
		}
	}

	sql := `
        WITH q AS (
          SELECT x.b FROM x
        ), r AS (
          SELECT y.b FROM y
        ), z as (
          SELECT cola, colb FROM (VALUES(1, 'test')) AS tab(cola, colb)
        )
        SELECT
          r.b,
          s.b
        FROM r
        JOIN (
          SELECT y.c AS b FROM y
        ) s
        ON s.b = r.b
        WHERE s.b > (SELECT MAX(x.a) FROM x WHERE x.b = s.b)
        `
	expression := parseOne(t, sql, "")
	for run, scopes := range [][]*optimizer.Scope{optimizer.TraverseScope(expression), optimizer.BuildScope(expression).Traverse()} {
		if len(scopes) != 7 {
			t.Fatalf("run %d: got %d scopes, want 7", run, len(scopes))
		}
		wantSQLs := []string{
			"SELECT x.b FROM x",
			"SELECT y.b FROM y",
			"(VALUES (1, 'test')) AS tab(cola, colb)",
			"SELECT cola, colb FROM (VALUES (1, 'test')) AS tab(cola, colb)",
			"SELECT y.c AS b FROM y",
			"SELECT MAX(x.a) FROM x WHERE x.b = s.b",
			sqlOf(t, parseOne(t, sql, "")),
		}
		for i, want := range wantSQLs {
			if got := sqlOf(t, scopes[i].Expression); got != want {
				t.Errorf("run %d: scopes[%d].expression.sql() = %q, want %q", run, i, got, want)
			}
		}

		// Scope types, from the equivalent Python run:
		//   [s.scope_type for s in traverse_scope(parse_one(sql))]
		wantTypes := []optimizer.ScopeType{
			optimizer.ScopeTypeCTE, optimizer.ScopeTypeCTE, optimizer.ScopeTypeUDTF, optimizer.ScopeTypeCTE,
			optimizer.ScopeTypeDerivedTable, optimizer.ScopeTypeSubquery, optimizer.ScopeTypeRoot,
		}
		for i, want := range wantTypes {
			if scopes[i].ScopeType != want {
				t.Errorf("run %d: scopes[%d].scope_type = %v, want %v", run, i, scopes[i].ScopeType, want)
			}
		}

		assertStrings(t, sortedSourceNames(scopes[6].Sources), []string{"q", "r", "s", "z"},
			"scopes[6].sources")
		if len(scopes[6].Columns()) != 6 {
			t.Errorf("run %d: len(scopes[6].columns) = %d, want 6", run, len(scopes[6].Columns()))
		}
		tables := map[string]bool{}
		for _, c := range scopes[6].Columns() {
			tables[c.Text("table")] = true
		}
		assertStrings(t, sortedNames(tables), []string{"r", "s"}, "scopes[6] column tables")
		if got := scopes[6].SourceColumns("q"); len(got) != 0 {
			t.Errorf("run %d: source_columns(q) = %v, want []", run, got)
		}
		if got := scopes[6].SourceColumns("r"); len(got) != 2 {
			t.Errorf("run %d: len(source_columns(r)) = %d, want 2", run, len(got))
		}
		rTables := map[string]bool{}
		for _, c := range scopes[6].SourceColumns("r") {
			rTables[c.Text("table")] = true
		}
		assertStrings(t, sortedNames(rTables), []string{"r"}, "source_columns(r) tables")

		assertStrings(t, sortedSQLSet(t, scopes[6].FindAll(exp.Column)), []string{"r.b", "s.b"},
			"scopes[-1].find_all(exp.Column)")
		if got := sqlOf(t, scopes[6].Find(exp.Column)); got != "r.b" {
			t.Errorf("run %d: scopes[-1].find(exp.Column) = %q, want r.b", run, got)
		}
		assertStrings(t, sortedSQLSet(t, scopes[0].FindAll(exp.Column)), []string{"x.b"},
			"scopes[0].find_all(exp.Column)")

		// Selected sources per scope, from running Python:
		//   [sorted(s.selected_sources) for s in traverse_scope(parse_one(sql))]
		//   -> [['x'], ['y'], [], ['tab'], ['y'], ['x'], ['r', 's']]
		wantSelected := [][]string{{"x"}, {"y"}, {}, {"tab"}, {"y"}, {"x"}, {"r", "s"}}
		for i, want := range wantSelected {
			assertStrings(t, sortedNames(scopes[i].SelectedSources()), want, "selected_sources")
		}

		// External/unqualified columns, from running Python:
		//   [[c.sql() for c in s.external_columns] for s in scopes]
		//   -> [[], [], [], ['cola', 'colb'], [], ['s.b'], []]
		wantExternal := [][]string{{}, {}, {}, {"cola", "colb"}, {}, {"s.b"}, {}}
		for i, want := range wantExternal {
			var got []string
			for _, c := range scopes[i].ExternalColumns() {
				got = append(got, sqlOf(t, c))
			}
			assertStrings(t, got, want, "external_columns")
		}
		var unqualified []string
		for _, c := range scopes[3].UnqualifiedColumns() {
			unqualified = append(unqualified, sqlOf(t, c))
		}
		assertStrings(t, unqualified, []string{"cola", "colb"}, "scopes[3].unqualified_columns")

		// ref_count, from running Python (rc = scopes[-1].ref_count()):
		//   rc[id(scopes[6].sources['q'])] == 0, ['r'] == 1, ['s'] == 1, ['z'] == 0
		//   rc[id(scopes[5].sources['x'])] == 1, rc[id(scopes[3].sources['tab'])] == 1
		refCount := scopes[6].RefCount()
		for _, c := range []struct {
			scope int
			name  string
			want  int
		}{
			{6, "q", 0}, {6, "r", 1}, {6, "s", 1}, {6, "z", 0},
			{5, "x", 1}, {3, "tab", 1}, {0, "x", 1}, {4, "y", 1},
		} {
			source, ok := scopes[c.scope].Sources.Get(c.name)
			if !ok {
				t.Errorf("run %d: scopes[%d] has no source %q", run, c.scope, c.name)
				continue
			}
			if got := refCount[source.Key()]; got != c.want {
				t.Errorf("run %d: ref_count[scopes[%d].sources[%q]] = %d, want %d",
					run, c.scope, c.name, got, c.want)
			}
		}
	}

	// Check that we can walk in scope from an arbitrary node
	whereColumns := map[string]bool{}
	optimizer.WalkInScope(expression.Find(exp.Where), nil, func(node *exp.Expression) bool {
		if node.Is(exp.Column) {
			whereColumns[sqlOf(t, node)] = true
		}
		return true
	})
	assertStrings(t, sortedNames(whereColumns), []string{"s.b"}, "walk_in_scope(find(Where))")

	// Check that parentheses don't introduce a new scope unless an alias is attached
	sql = "SELECT * FROM (((SELECT * FROM (t1 JOIN t2) AS t3) JOIN (SELECT * FROM t4)))"
	expression = parseOne(t, sql, "")
	for run, scopes := range [][]*optimizer.Scope{optimizer.TraverseScope(expression), optimizer.BuildScope(expression).Traverse()} {
		if len(scopes) != 4 {
			t.Fatalf("parens run %d: got %d scopes, want 4", run, len(scopes))
		}

		if got := sqlOf(t, scopes[0].Expression); got != "t1, t2" {
			t.Errorf("parens run %d: scopes[0].sql() = %q, want %q", run, got, "t1, t2")
		}
		assertStrings(t, sortedSourceNames(scopes[0].Sources), []string{"t1", "t2"}, "parens scopes[0].sources")

		if got := sqlOf(t, scopes[1].Expression); got != "SELECT * FROM (t1, t2) AS t3" {
			t.Errorf("parens run %d: scopes[1].sql() = %q", run, got)
		}
		assertStrings(t, sortedSourceNames(scopes[1].Sources), []string{"t3"}, "parens scopes[1].sources")

		if got := sqlOf(t, scopes[2].Expression); got != "SELECT * FROM t4" {
			t.Errorf("parens run %d: scopes[2].sql() = %q", run, got)
		}
		assertStrings(t, sortedSourceNames(scopes[2].Sources), []string{"t4"}, "parens scopes[2].sources")

		want := "SELECT * FROM (((SELECT * FROM (t1, t2) AS t3), (SELECT * FROM t4)))"
		if got := sqlOf(t, scopes[3].Expression); got != want {
			t.Errorf("parens run %d: scopes[3].sql() = %q, want %q", run, got, want)
		}
		assertStrings(t, sortedSourceNames(scopes[3].Sources), []string{""}, "parens scopes[3].sources")
	}

	innerQuery := "SELECT bar FROM baz"
	for _, udtf := range []string{"UNNEST((" + innerQuery + "))", "LATERAL (" + innerQuery + ")"} {
		sql := "SELECT a FROM foo CROSS JOIN " + udtf
		expression := parseOne(t, sql, "")

		for run, scopes := range [][]*optimizer.Scope{optimizer.TraverseScope(expression), optimizer.BuildScope(expression).Traverse()} {
			if len(scopes) != 3 {
				t.Fatalf("udtf %q run %d: got %d scopes, want 3", udtf, run, len(scopes))
			}

			if got := sqlOf(t, scopes[0].Expression); got != innerQuery {
				t.Errorf("udtf %q run %d: scopes[0].sql() = %q, want %q", udtf, run, got, innerQuery)
			}
			assertStrings(t, sortedSourceNames(scopes[0].Sources), []string{"baz"}, "udtf scopes[0].sources")

			if got := sqlOf(t, scopes[1].Expression); got != udtf {
				t.Errorf("udtf %q run %d: scopes[1].sql() = %q, want %q", udtf, run, got, udtf)
			}
			// foo is a lateral source
			assertStrings(t, sortedSourceNames(scopes[1].Sources), []string{"", "foo"}, "udtf scopes[1].sources")

			if got := sqlOf(t, scopes[2].Expression); got != sql {
				t.Errorf("udtf %q run %d: scopes[2].sql() = %q, want %q", udtf, run, got, sql)
			}
			assertStrings(t, sortedSourceNames(scopes[2].Sources), []string{"", "foo"}, "udtf scopes[2].sources")
		}
	}

	// Check DML statement scopes
	for _, c := range []struct {
		sql  string
		want int
	}{
		{"UPDATE customers SET total_spent = (SELECT 1 FROM t1) WHERE EXISTS (SELECT 1 FROM t2)", 3},
		{"UPDATE tbl1 SET col = 1 WHERE EXISTS (SELECT 1 FROM tbl2 WHERE tbl1.id = tbl2.id)", 1},
		{"UPDATE tbl1 SET col = 0", 0},
	} {
		if got := len(optimizer.TraverseScope(parseOne(t, c.sql, ""))); got != c.want {
			t.Errorf("DML %q: got %d scopes, want %d", c.sql, got, c.want)
		}
	}

	scope := optimizer.BuildScope(parseOne(t, "SELECT * FROM t LEFT JOIN UNNEST(a) AS a1 LEFT JOIN UNNEST(a1.a) AS a2", "bigquery"))
	assertStrings(t, sortedNames(scope.SelectedSources()), []string{"a1", "a2", "t"},
		"bigquery unnest joins selected_sources")

	// Correlated subquery must be detected even when the outer table name collides
	// with a CTE name
	correlated := []string{
		"WITH x AS (SELECT 1 AS id) SELECT x.id, (SELECT MAX(x2.id) FROM x AS x2 WHERE x2.id = x.id) AS mx FROM x",
		// Correlated subquery referencing a CTE defined in the same WITH clause as
		// another CTE used in the outer query
		"WITH x AS (SELECT 1 AS id), y AS (SELECT 2 AS id) SELECT (SELECT y.id FROM y WHERE y.id = x.id) FROM x",
		// Correlated subquery referencing outer CTE through a derived table
		"WITH x AS (SELECT 1 AS id) SELECT (SELECT x.id FROM (SELECT * FROM x) AS sub) FROM x",
	}
	for _, sql := range correlated {
		scopes := optimizer.TraverseScope(parseOne(t, sql, ""))
		var subqueryScope *optimizer.Scope
		for _, s := range scopes {
			if s.IsSubquery() {
				subqueryScope = s
				break
			}
		}
		if subqueryScope == nil {
			t.Errorf("correlated %q: no subquery scope found", sql)
			continue
		}
		if !subqueryScope.IsCorrelatedSubquery() {
			t.Errorf("correlated %q: is_correlated_subquery is false", sql)
		}
		found := false
		for _, c := range subqueryScope.ExternalColumns() {
			if sqlOf(t, c) == "x.id" {
				found = true
			}
		}
		if !found {
			t.Errorf("correlated %q: x.id not in external_columns %v",
				sql, sortedSQLSet(t, subqueryScope.ExternalColumns()))
		}
	}
}

// Port of TestOptimizer.test_scope_warning (the Go port doesn't log, but the
// untraversable CTE body must still be skipped without yielding a scope).
func TestScopeWarning(t *testing.T) {
	if got := len(optimizer.TraverseScope(parseOne(t, "WITH q AS (@y) SELECT * FROM q", ""))); got != 1 {
		t.Errorf("got %d scopes, want 1", got)
	}
}

func TestFindInScope(t *testing.T) {
	expression := parseOne(t, "SELECT a FROM x WHERE b IN (SELECT c FROM y)", "")
	// find_in_scope does not traverse into the IN subquery's scope.
	assertStrings(t, sortedSQLSet(t, optimizer.FindAllInScope(expression, exp.Column)),
		[]string{"a", "b"}, "find_all_in_scope columns")
	if got := optimizer.FindInScope(expression, exp.Table); got == nil || sqlOf(t, got) != "x" {
		t.Errorf("find_in_scope(Table) = %v, want x", got)
	}
	if got := optimizer.FindInScope(expression, exp.Lateral); got != nil {
		t.Errorf("find_in_scope(Lateral) = %v, want nil", got)
	}
}

func repeated(s string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = s
	}
	return out
}
