package transforms_test

import (
	"strings"
	"testing"

	sqlglot "github.com/jonathan-fulton/sqlglot-go"
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/generator"
	"github.com/jonathan-fulton/sqlglot-go/transforms"
)

// parseOne parses sql with the base ("") dialect.
func parseOne(t *testing.T, sql string) *exp.Expression {
	t.Helper()
	e, err := sqlglot.ParseOne(sql, sqlglot.Options{})
	if err != nil {
		t.Fatalf("parse %q: %v", sql, err)
	}
	return e
}

// gen generates SQL with the base ("") dialect.
func gen(t *testing.T, e *exp.Expression) string {
	t.Helper()
	g, err := generator.New("", generator.Options{})
	if err != nil {
		t.Fatalf("generator.New: %v", err)
	}
	out, err := g.Generate(e, true)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	return out
}

// All expected strings below are the exact output of Python sqlglot at the
// pinned upstream commit, computed with:
//
//	python3 -c "import sys; sys.path.insert(0, '/Users/jonathanfulton/projects/sqlglot-parent/sqlglot'); \
//	  import sqlglot, sqlglot.transforms as T; \
//	  e = sqlglot.parse_one(SQL); print(FN(e).sql())"
//
// where FN is either the transform applied to the root (top) or
// e.transform(FN) for node-level transforms (transform).
func TestTransforms(t *testing.T) {
	tests := []struct {
		name string
		sql  string
		// top applies fn to the root; otherwise fn runs through Transform
		// (Python's expression.transform(fn)).
		top  bool
		fn   transforms.Transform
		want string
	}{
		{
			// python: T.eliminate_qualify(parse_one("SELECT a, b FROM t QUALIFY ROW_NUMBER() OVER (PARTITION BY a ORDER BY b) = 1")).sql()
			name: "eliminate_qualify",
			sql:  "SELECT a, b FROM t QUALIFY ROW_NUMBER() OVER (PARTITION BY a ORDER BY b) = 1",
			top:  true,
			fn:   transforms.EliminateQualify,
			want: "SELECT a, b FROM (SELECT a, b, ROW_NUMBER() OVER (PARTITION BY a ORDER BY b) AS _w FROM t) AS _t WHERE _w = 1",
		},
		{
			// python: T.eliminate_qualify(parse_one("SELECT * FROM t QUALIFY COUNT(*) OVER (PARTITION BY a) > 1")).sql()
			name: "eliminate_qualify_star",
			sql:  "SELECT * FROM t QUALIFY COUNT(*) OVER (PARTITION BY a) > 1",
			top:  true,
			fn:   transforms.EliminateQualify,
			want: "SELECT * FROM (SELECT *, COUNT(*) OVER (PARTITION BY a) AS _w FROM t) AS _t WHERE _w > 1",
		},
		{
			// python: T.eliminate_qualify(parse_one("SELECT a + 1 AS x FROM t QUALIFY ROW_NUMBER() OVER (PARTITION BY x) = 1")).sql()
			name: "eliminate_qualify_aliased_projection",
			sql:  "SELECT a + 1 AS x FROM t QUALIFY ROW_NUMBER() OVER (PARTITION BY x) = 1",
			top:  true,
			fn:   transforms.EliminateQualify,
			want: "SELECT x FROM (SELECT a + 1 AS x, ROW_NUMBER() OVER (PARTITION BY a + 1) AS _w FROM t) AS _t WHERE _w = 1",
		},
		{
			// python: T.eliminate_distinct_on(parse_one("SELECT DISTINCT ON (a) a, b FROM t ORDER BY a, c")).sql()
			name: "eliminate_distinct_on",
			sql:  "SELECT DISTINCT ON (a) a, b FROM t ORDER BY a, c",
			top:  true,
			fn:   transforms.EliminateDistinctOn,
			want: "SELECT a, b FROM (SELECT a AS a, b AS b, ROW_NUMBER() OVER (PARTITION BY a ORDER BY a, c) AS _row_number FROM t) AS _t WHERE _row_number = 1",
		},
		{
			// python: T.eliminate_distinct_on(parse_one("SELECT DISTINCT ON (a) * FROM t")).sql()
			name: "eliminate_distinct_on_star",
			sql:  "SELECT DISTINCT ON (a) * FROM t",
			top:  true,
			fn:   transforms.EliminateDistinctOn,
			want: "SELECT * FROM (SELECT *, ROW_NUMBER() OVER (PARTITION BY a ORDER BY a) AS _row_number FROM t) AS _t WHERE _row_number = 1",
		},
		{
			// python: T.eliminate_distinct_on(parse_one("SELECT DISTINCT ON (a, b) a, b, c FROM t")).sql()
			name: "eliminate_distinct_on_multi",
			sql:  "SELECT DISTINCT ON (a, b) a, b, c FROM t",
			top:  true,
			fn:   transforms.EliminateDistinctOn,
			want: "SELECT a, b, c FROM (SELECT a AS a, b AS b, c AS c, ROW_NUMBER() OVER (PARTITION BY a, b ORDER BY a, b) AS _row_number FROM t) AS _t WHERE _row_number = 1",
		},
		{
			// python: T.eliminate_semi_and_anti_joins(parse_one("SELECT * FROM t1 LEFT SEMI JOIN t2 ON t1.a = t2.a")).sql()
			name: "eliminate_semi_join",
			sql:  "SELECT * FROM t1 LEFT SEMI JOIN t2 ON t1.a = t2.a",
			top:  true,
			fn:   transforms.EliminateSemiAndAntiJoins,
			want: "SELECT * FROM t1 WHERE EXISTS(SELECT 1 FROM t2 WHERE t1.a = t2.a)",
		},
		{
			// python: T.eliminate_semi_and_anti_joins(parse_one("SELECT * FROM t1 LEFT ANTI JOIN t2 ON t1.a = t2.a WHERE t1.b > 0")).sql()
			name: "eliminate_anti_join",
			sql:  "SELECT * FROM t1 LEFT ANTI JOIN t2 ON t1.a = t2.a WHERE t1.b > 0",
			top:  true,
			fn:   transforms.EliminateSemiAndAntiJoins,
			want: "SELECT * FROM t1 WHERE t1.b > 0 AND NOT EXISTS(SELECT 1 FROM t2 WHERE t1.a = t2.a)",
		},
		{
			// python: T.eliminate_full_outer_join(parse_one("SELECT * FROM t1 FULL OUTER JOIN t2 ON t1.a = t2.a ORDER BY t1.a LIMIT 10")).sql()
			name: "eliminate_full_outer_join",
			sql:  "SELECT * FROM t1 FULL OUTER JOIN t2 ON t1.a = t2.a ORDER BY t1.a LIMIT 10",
			top:  true,
			fn:   transforms.EliminateFullOuterJoin,
			want: "SELECT * FROM t1 LEFT OUTER JOIN t2 ON t1.a = t2.a UNION ALL SELECT * FROM t1 RIGHT OUTER JOIN t2 ON t1.a = t2.a WHERE NOT EXISTS(SELECT 1 FROM t1 WHERE t1.a = t2.a) ORDER BY t1.a LIMIT 10",
		},
		{
			// python: T.move_ctes_to_top_level(parse_one("SELECT * FROM (WITH t(c) AS (SELECT 1) SELECT c FROM t) AS subq")).sql()
			name: "move_ctes_to_top_level",
			sql:  "SELECT * FROM (WITH t(c) AS (SELECT 1) SELECT c FROM t) AS subq",
			top:  true,
			fn:   transforms.MoveCtesToTopLevel,
			want: "WITH t(c) AS (SELECT 1) SELECT * FROM (SELECT c FROM t) AS subq",
		},
		{
			// python: T.ensure_bools(parse_one("SELECT a FROM t WHERE b AND 1")).sql()
			name: "ensure_bools",
			sql:  "SELECT a FROM t WHERE b AND 1",
			top:  true,
			fn:   transforms.EnsureBools,
			want: "SELECT a FROM t WHERE b <> 0 AND 1 <> 0",
		},
		{
			// python: T.unnest_to_explode(parse_one("SELECT a FROM x CROSS JOIN UNNEST(y) AS t(col)")).sql()
			name: "unnest_to_explode",
			sql:  "SELECT a FROM x CROSS JOIN UNNEST(y) AS t(col)",
			top:  true,
			fn:   transforms.UnnestToExplode,
			want: "SELECT a FROM x LATERAL VIEW EXPLODE(y) t AS col",
		},
		{
			// python: T.explode_projection_to_unnest(1)(parse_one("SELECT EXPLODE(x) FROM tbl")).sql()
			name: "explode_projection_to_unnest",
			sql:  "SELECT EXPLODE(x) FROM tbl",
			top:  true,
			fn:   transforms.ExplodeProjectionToUnnest(1),
			want: "SELECT CASE WHEN _u.pos = _u_2.pos_2 THEN _u_2.col END AS col FROM tbl CROSS JOIN UNNEST(GENERATE_SERIES(1, GREATEST(ARRAY_LENGTH(x)))) AS _u(pos) CROSS JOIN UNNEST(x) WITH ORDINALITY AS _u_2(col, pos_2) WHERE _u.pos = _u_2.pos_2 OR (_u.pos > ARRAY_LENGTH(x) AND _u_2.pos_2 = ARRAY_LENGTH(x))",
		},
		{
			// python: T.explode_projection_to_unnest(1)(parse_one("SELECT POSEXPLODE(x) FROM tbl")).sql()
			name: "explode_projection_to_unnest_posexplode",
			sql:  "SELECT POSEXPLODE(x) FROM tbl",
			top:  true,
			fn:   transforms.ExplodeProjectionToUnnest(1),
			want: "SELECT CASE WHEN _u.pos = _u_2.pos_2 THEN _u_2.col END AS col, CASE WHEN _u.pos = _u_2.pos_2 THEN _u_2.pos_2 END AS pos_2 FROM tbl CROSS JOIN UNNEST(GENERATE_SERIES(1, GREATEST(ARRAY_LENGTH(x)))) AS _u(pos) CROSS JOIN UNNEST(x) WITH ORDINALITY AS _u_2(col, pos_2) WHERE _u.pos = _u_2.pos_2 OR (_u.pos > ARRAY_LENGTH(x) AND _u_2.pos_2 = ARRAY_LENGTH(x))",
		},
		{
			// python: T.remove_precision_parameterized_types(parse_one("SELECT CAST(1 AS DECIMAL(10, 2))")).sql()
			name: "remove_precision_parameterized_types",
			sql:  "SELECT CAST(1 AS DECIMAL(10, 2))",
			top:  true,
			fn:   transforms.RemovePrecisionParameterizedTypes,
			want: "SELECT CAST(1 AS DECIMAL)",
		},
		{
			// python: parse_one("SELECT CAST('epoch' AS TIMESTAMP)").transform(T.epoch_cast_to_ts).sql()
			name: "epoch_cast_to_ts",
			sql:  "SELECT CAST('epoch' AS TIMESTAMP)",
			fn:   transforms.EpochCastToTs,
			want: "SELECT CAST('1970-01-01 00:00:00' AS TIMESTAMP)",
		},
		{
			// python: parse_one("SELECT PERCENTILE_CONT(x, 0.5) FROM t").transform(T.add_within_group_for_percentiles).sql()
			name: "add_within_group_for_percentiles",
			sql:  "SELECT PERCENTILE_CONT(x, 0.5) FROM t",
			fn:   transforms.AddWithinGroupForPercentiles,
			want: "SELECT PERCENTILE_CONT(0.5) WITHIN GROUP (ORDER BY x NULLS LAST) FROM t",
		},
		{
			// python: parse_one("SELECT PERCENTILE_CONT(0.5) WITHIN GROUP (ORDER BY x) FROM t").transform(T.remove_within_group_for_percentiles).sql()
			name: "remove_within_group_for_percentiles",
			sql:  "SELECT PERCENTILE_CONT(0.5) WITHIN GROUP (ORDER BY x) FROM t",
			fn:   transforms.RemoveWithinGroupForPercentiles,
			want: "SELECT APPROX_QUANTILE(x, 0.5) FROM t",
		},
		{
			// python: T.unqualify_columns(parse_one("SELECT cat.db.t.a, t.b FROM cat.db.t")).sql()
			name: "unqualify_columns",
			sql:  "SELECT cat.db.t.a, t.b FROM cat.db.t",
			top:  true,
			fn:   transforms.UnqualifyColumns,
			want: "SELECT a, b FROM cat.db.t",
		},
		{
			// python: T.any_to_exists(parse_one("SELECT * FROM tbl WHERE 5 > ANY(tbl.col)")).sql()
			name: "any_to_exists",
			sql:  "SELECT * FROM tbl WHERE 5 > ANY(tbl.col)",
			top:  true,
			fn:   transforms.AnyToExists,
			want: "SELECT * FROM tbl WHERE EXISTS(tbl.col)",
		},
		{
			// python: parse_one("SELECT * FROM GENERATE_SERIES(1, 5) AS g").transform(T.unnest_generate_series).sql()
			name: "unnest_generate_series",
			sql:  "SELECT * FROM GENERATE_SERIES(1, 5) AS g",
			fn:   transforms.UnnestGenerateSeries,
			want: "SELECT * FROM UNNEST(GENERATE_SERIES(1, 5)) AS _u(g)",
		},
		{
			// python: parse_one("WITH RECURSIVE t AS (SELECT 1 AS a, 2 UNION ALL SELECT a + 1, b FROM t) SELECT * FROM t").transform(T.add_recursive_cte_column_names).sql()
			name: "add_recursive_cte_column_names",
			sql:  "WITH RECURSIVE t AS (SELECT 1 AS a, 2 UNION ALL SELECT a + 1, b FROM t) SELECT * FROM t",
			fn:   transforms.AddRecursiveCteColumnNames,
			want: `WITH RECURSIVE t(a, "2") AS (SELECT 1 AS a, 2 UNION ALL SELECT a + 1, b FROM t) SELECT * FROM t`,
		},
		{
			// python: T.eliminate_window_clause(parse_one("SELECT SUM(x) OVER w FROM t WINDOW w AS (PARTITION BY a ORDER BY b)")).sql()
			name: "eliminate_window_clause",
			sql:  "SELECT SUM(x) OVER w FROM t WINDOW w AS (PARTITION BY a ORDER BY b)",
			top:  true,
			fn:   transforms.EliminateWindowClause,
			want: "SELECT SUM(x) OVER (PARTITION BY a ORDER BY b) FROM t",
		},
		{
			// python: T.unnest_generate_date_array_using_recursive_cte(parse_one("SELECT * FROM UNNEST(GENERATE_DATE_ARRAY(DATE '2020-01-01', DATE '2020-01-05', INTERVAL 1 DAY)) AS t(d)")).sql()
			name: "unnest_generate_date_array_using_recursive_cte",
			sql:  "SELECT * FROM UNNEST(GENERATE_DATE_ARRAY(DATE '2020-01-01', DATE '2020-01-05', INTERVAL 1 DAY)) AS t(d)",
			top:  true,
			fn:   transforms.UnnestGenerateDateArrayUsingRecursiveCte,
			want: "WITH RECURSIVE _generated_dates(d) AS (SELECT CAST('2020-01-01' AS DATE) AS d UNION ALL SELECT CAST(DATE_ADD(d, 1, 'DAY') AS DATE) FROM _generated_dates WHERE CAST(DATE_ADD(d, 1, 'DAY') AS DATE) <= CAST('2020-01-05' AS DATE)) SELECT * FROM (SELECT d FROM _generated_dates) AS _generated_dates",
		},
		{
			// python: T.unqualify_unnest(parse_one("SELECT u.x FROM UNNEST(arr) AS u(x)")).sql()
			name: "unqualify_unnest",
			sql:  "SELECT u.x FROM UNNEST(arr) AS u(x)",
			top:  true,
			fn:   transforms.UnqualifyUnnest,
			want: "SELECT x FROM UNNEST(arr) AS u(x)",
		},
		{
			// python: parse_one("SELECT STRUCT(y := 1, z := 2)").transform(T.struct_kv_to_alias).sql()
			name: "struct_kv_to_alias",
			sql:  "SELECT STRUCT(y := 1, z := 2)",
			fn:   transforms.StructKvToAlias,
			want: "SELECT STRUCT(1 AS y, 2 AS z)",
		},
		{
			// python: T.unnest_to_explode(parse_one("SELECT a FROM x CROSS JOIN UNNEST(y, z) AS t(c1, c2)")).sql()
			name: "unnest_to_explode_multi_expr",
			sql:  "SELECT a FROM x CROSS JOIN UNNEST(y, z) AS t(c1, c2)",
			top:  true,
			fn:   transforms.UnnestToExplode,
			want: "SELECT a FROM x LATERAL VIEW INLINE(ARRAYS_ZIP(y, z)) t AS c1, c2",
		},
		{
			// python: T.remove_unique_constraints(parse_one("CREATE TABLE t (a INT UNIQUE, b TEXT)")).sql()
			name: "remove_unique_constraints",
			sql:  "CREATE TABLE t (a INT UNIQUE, b TEXT)",
			top:  true,
			fn:   transforms.RemoveUniqueConstraints,
			want: "CREATE TABLE t (a INT, b TEXT)",
		},
		{
			// python: T.ctas_with_tmp_tables_to_create_tmp_view(parse_one("CREATE TEMPORARY TABLE t AS SELECT * FROM x")).sql()
			name: "ctas_with_tmp_tables_to_create_tmp_view",
			sql:  "CREATE TEMPORARY TABLE t AS SELECT * FROM x",
			top:  true,
			fn: func(e *exp.Expression) *exp.Expression {
				return transforms.CtasWithTmpTablesToCreateTmpView(e, nil)
			},
			want: "CREATE TEMPORARY VIEW t AS SELECT * FROM x",
		},
		{
			// python: T.move_schema_columns_to_partitioned_by(parse_one("CREATE TABLE t (a INT, b STRING, c INT) PARTITIONED BY (c)")).sql()
			name: "move_schema_columns_to_partitioned_by",
			sql:  "CREATE TABLE t (a INT, b STRING, c INT) PARTITIONED BY (c)",
			top:  true,
			fn:   transforms.MoveSchemaColumnsToPartitionedBy,
			want: "CREATE TABLE t (a INT, b TEXT, c INT) WITH (PARTITIONED_BY=(c))",
		},
		{
			// python: T.move_partitioned_by_to_schema_columns(parse_one("CREATE TABLE t (a INT) PARTITIONED BY (c INT)")).sql()
			name: "move_partitioned_by_to_schema_columns",
			sql:  "CREATE TABLE t (a INT) PARTITIONED BY (c INT)",
			top:  true,
			fn:   transforms.MovePartitionedByToSchemaColumns,
			want: "CREATE TABLE t (a INT, c INT) WITH (PARTITIONED_BY=(c))",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := parseOne(t, tt.sql)
			var out *exp.Expression
			if tt.top {
				out = tt.fn(e)
			} else {
				out = e.Transform(tt.fn, true)
			}
			if got := gen(t, out); got != tt.want {
				t.Errorf("\n sql: %s\n got: %s\nwant: %s", tt.sql, got, tt.want)
			}
		})
	}
}

func TestPreprocess(t *testing.T) {
	// Preprocess applies the transforms in order, like Python's
	// preprocess([...]) transform chain (sans the generator dispatch).
	chain := transforms.Preprocess(
		transforms.EliminateDistinctOn,
		transforms.EliminateQualify,
	)
	e := parseOne(t, "SELECT DISTINCT ON (a) a, b FROM t ORDER BY a, c")
	// python: T.eliminate_qualify(T.eliminate_distinct_on(parse_one("SELECT DISTINCT ON (a) a, b FROM t ORDER BY a, c"))).sql()
	want := "SELECT a, b FROM (SELECT a AS a, b AS b, ROW_NUMBER() OVER (PARTITION BY a ORDER BY a, c) AS _row_number FROM t) AS _t WHERE _row_number = 1"
	if got := gen(t, chain(e)); got != want {
		t.Errorf("\n got: %s\nwant: %s", got, want)
	}
}

func TestUnnestToExplodeUnsupported(t *testing.T) {
	// python: T.unnest_to_explode(parse_one("SELECT a FROM x CROSS JOIN UNNEST(y)")) raises
	// UnsupportedError("CROSS JOIN UNNEST to LATERAL VIEW EXPLODE transformation requires an alias")
	e := parseOne(t, "SELECT a FROM x CROSS JOIN UNNEST(y)")
	defer func() {
		r := recover()
		uerr, ok := r.(*transforms.UnsupportedError)
		if !ok {
			t.Fatalf("expected *UnsupportedError panic, got %v", r)
		}
		want := "CROSS JOIN UNNEST to LATERAL VIEW EXPLODE transformation requires an alias"
		if uerr.Message != want {
			t.Fatalf("message = %q, want %q", uerr.Message, want)
		}
	}()
	transforms.UnnestToExplode(e)
}

func TestEliminateJoinMarksPanics(t *testing.T) {
	e := parseOne(t, "SELECT * FROM t1, t2")
	defer func() {
		r := recover()
		msg, _ := r.(string)
		if !strings.Contains(msg, "not ported") {
			t.Fatalf("expected not-ported panic, got %v", r)
		}
	}()
	transforms.EliminateJoinMarks(e)
}
