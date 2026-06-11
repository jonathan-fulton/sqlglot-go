package generator

// Spot tests for the dialect.py module-level helper ports. Each expected
// string was computed with the pinned Python upstream
// (sys.path = /Users/jonathanfulton/projects/sqlglot-parent/sqlglot):
//
//	from sqlglot import exp, parse_one
//	import sqlglot.dialects.dialect as D
//	from sqlglot.dialects.dialect import Dialect
//	g = Dialect.get_or_raise('').generator()
//
// followed by the invocation quoted above each test.

import (
	"testing"

	"github.com/jonathan-fulton/sqlglot-go/exp"
)

func dlhTestGen(t *testing.T) *Generator {
	t.Helper()
	g, err := New("", Options{})
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func col(name string) *exp.Expression {
	return exp.New(exp.Column, "this", exp.ToIdentifier(name, nil))
}

// D.if_sql('IIF')(g, exp.If(this=parse_one('x > 1'), true=exp.Literal.number(1),
// false=exp.Literal.string('no'))) == "IIF(x > 1, 1, 'no')"
func TestDlhIfSQL(t *testing.T) {
	g := dlhTestGen(t)
	e := exp.New(exp.If,
		"this", exp.New(exp.GT, "this", col("x"), "expression", dlhNum("1")),
		"true", dlhNum("1"),
		"false", dlhStr("no"),
	)
	got := ifSQL("IIF", nil)(g, e)
	want := "IIF(x > 1, 1, 'no')"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// D.strposition_sql(g, exp.StrPosition(this=exp.column('h'),
// substr=exp.column('n'), position=exp.Literal.number(5))) ==
// "CASE WHEN STRPOS(SUBSTRING(h, 5), n) = 0 THEN 0 ELSE STRPOS(SUBSTRING(h, 5), n) + 5 - 1 END"
func TestDlhStrpositionSQLTranspilePosition(t *testing.T) {
	g := dlhTestGen(t)
	e := exp.New(exp.StrPosition, "this", col("h"), "substr", col("n"), "position", dlhNum("5"))
	got := strpositionSQL(g, e, "STRPOS", false, false, true)
	want := "CASE WHEN STRPOS(SUBSTRING(h, 5), n) = 0 THEN 0 ELSE STRPOS(SUBSTRING(h, 5), n) + 5 - 1 END"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// D.right_to_substring_sql(g, exp.Right(this=exp.column('s'),
// expression=exp.Literal.number(3))) == "SUBSTRING(s, LENGTH(s) - (3 - 1))"
func TestDlhRightToSubstringSQL(t *testing.T) {
	g := dlhTestGen(t)
	e := exp.New(exp.Right, "this", col("s"), "expression", dlhNum("3"))
	got := rightToSubstringSQL(g, e)
	want := "SUBSTRING(s, LENGTH(s) - (3 - 1))"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// D.months_between_sql(g, exp.MonthsBetween(this=exp.column('d1'),
// expression=exp.column('d2')))
func TestDlhMonthsBetweenSQL(t *testing.T) {
	g := dlhTestGen(t)
	e := exp.New(exp.MonthsBetween, "this", col("d1"), "expression", col("d2"))
	got := monthsBetweenSQL(g, e)
	want := "DATEDIFF(CAST(d1 AS DATE), CAST(d2 AS DATE), MONTH) + " +
		"CASE WHEN DAY(CAST(d1 AS DATE)) = DAY(LAST_DAY(CAST(d1 AS DATE))) " +
		"AND DAY(CAST(d2 AS DATE)) = DAY(LAST_DAY(CAST(d2 AS DATE))) " +
		"THEN 0 ELSE (DAY(CAST(d1 AS DATE)) - DAY(CAST(d2 AS DATE))) / 31.0 END"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// D.no_last_day_sql(g, exp.LastDay(this=exp.column('d'))) ==
// "CAST(DATE_SUB(DATE_ADD(DATE_TRUNC('MONTH', d), 1, 'MONTH'), 1, DAY) AS DATE)"
func TestDlhNoLastDaySQL(t *testing.T) {
	g := dlhTestGen(t)
	e := exp.New(exp.LastDay, "this", col("d"))
	got := noLastDaySQL(g, e)
	want := "CAST(DATE_SUB(DATE_ADD(DATE_TRUNC('MONTH', d), 1, 'MONTH'), 1, DAY) AS DATE)"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// e = parse_one("SELECT TRIM(BOTH 'x' FROM y)").selects[0]
// D.trim_sql(g, e) == "TRIM(BOTH 'x' FROM y)"
func TestDlhTrimSQL(t *testing.T) {
	g := dlhTestGen(t)
	e := exp.New(exp.Trim, "this", col("y"), "position", "BOTH", "expression", dlhStr("x"))
	got := trimSQLDlh(g, e, "")
	want := "TRIM(BOTH 'x' FROM y)"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// e = parse_one("SELECT GROUP_CONCAT(x ORDER BY y SEPARATOR '-')", read='mysql').selects[0]
// D.groupconcat_sql(g, e) == "LISTAGG(x, '-') WITHIN GROUP (ORDER BY y)"
func TestDlhGroupconcatSQL(t *testing.T) {
	g := dlhTestGen(t)
	e := exp.New(exp.GroupConcat,
		"this", exp.New(exp.Order,
			"this", col("x"),
			"expressions", []any{exp.New(exp.Ordered, "this", col("y"), "nulls_first", true)},
		),
		"separator", dlhStr("-"),
	)
	got := groupconcatSQL(g, e, "LISTAGG", ",", true, false)
	want := "LISTAGG(x, '-') WITHIN GROUP (ORDER BY y)"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// D.filter_array_using_unnest(g, exp.ArrayRemove(this=exp.column('a'),
// expression=exp.Literal.number(5))) ==
// "ARRAY(SELECT _u FROM UNNEST(a) AS _t0(_u) WHERE _u <> 5)"
// (_t0 comes from the generator's name sequence; a fresh generator starts at 0)
func TestDlhFilterArrayUsingUnnest(t *testing.T) {
	g := dlhTestGen(t)
	e := exp.New(exp.ArrayRemove, "this", col("a"), "expression", dlhNum("5"))
	got := filterArrayUsingUnnest(g, e)
	want := "ARRAY(SELECT _u FROM UNNEST(a) AS _t0(_u) WHERE _u <> 5)"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// start = exp.cast(exp.column('s'), 'date'); end = exp.column('e')
// e = exp.GenerateSeries(start=start, end=end,
//
//	step=exp.Interval(this=exp.Literal.number(1), unit=exp.var('DAY')))
//
// D.sequence_sql(g, e) == "SEQUENCE(CAST(s AS DATE), CAST(e AS DATE), INTERVAL 1 DAY)"
func TestDlhSequenceSQL(t *testing.T) {
	g := dlhTestGen(t)
	e := exp.New(exp.GenerateSeries,
		"start", exp.New(exp.Cast, "this", col("s"), "to", dlhDataType(exp.DTypeDATE)),
		"end", col("e"),
		"step", exp.New(exp.Interval, "this", dlhNum("1"), "unit", exp.NewVar("DAY")),
	)
	got := sequenceSQL(g, e)
	want := "SEQUENCE(CAST(s AS DATE), CAST(e AS DATE), INTERVAL 1 DAY)"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// lat = parse_one('SELECT * FROM t LATERAL VIEW POSEXPLODE(arr) tt AS pos, col1',
// read='spark').find(exp.Lateral)
// D.explode_to_unnest_sql(g, lat) ==
// " CROSS JOIN LATERAL (SELECT pos - 1 AS pos, col1 FROM UNNEST(arr) WITH ORDINALITY AS tt(col1, pos))"
func TestDlhExplodeToUnnestSQLPosexplode(t *testing.T) {
	g := dlhTestGen(t)
	e := exp.New(exp.Lateral,
		"this", exp.New(exp.Posexplode, "this", col("arr")),
		"view", true,
		"outer", false,
		"alias", exp.New(exp.TableAlias,
			"this", exp.ToIdentifier("tt", nil),
			"columns", []any{exp.ToIdentifier("pos", nil), exp.ToIdentifier("col1", nil)},
		),
	)
	got := explodeToUnnestSQL(g, e)
	want := " CROSS JOIN LATERAL (SELECT pos - 1 AS pos, col1 FROM UNNEST(arr) WITH ORDINALITY AS tt(col1, pos))"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// js = D.build_json_extract_path(exp.JSONExtract)([exp.column('j'),
// exp.Literal.string('k1'), exp.Literal.number(0)])
// D.json_extract_segments('JSON_EXTRACT')(g, js) == "JSON_EXTRACT(j, '$', '.k1', '[0]')"
// D.json_extract_segments('X', op='->')(g, js) == "j -> '$' -> '.k1' -> '[0]'"
func TestDlhJSONExtractSegments(t *testing.T) {
	g := dlhTestGen(t)
	e := exp.New(exp.JSONExtract,
		"this", col("j"),
		"expression", exp.New(exp.JSONPath, "expressions", []any{
			exp.New(exp.JSONPathRoot),
			exp.New(exp.JSONPathKey, "this", "k1"),
			exp.New(exp.JSONPathSubscript, "this", 0),
		}),
		"only_json_types", false,
	)
	got := jsonExtractSegments("JSON_EXTRACT", true, "")(g, e)
	want := "JSON_EXTRACT(j, '$', '.k1', '[0]')"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	got = jsonExtractSegments("X", true, "->")(g, e)
	want = "j -> '$' -> '.k1' -> '[0]'"
	if got != want {
		t.Fatalf("op variant: got %q, want %q", got, want)
	}
}

// D.bool_xor_sql(g, exp.Xor(this=exp.column('a'), expression=exp.column('b')))
// == "(a AND (NOT b)) OR ((NOT a) AND b)"
func TestDlhBoolXorSQL(t *testing.T) {
	g := dlhTestGen(t)
	e := exp.New(exp.Xor, "this", col("a"), "expression", col("b"))
	got := boolXorSQL(g, e)
	want := "(a AND (NOT b)) OR ((NOT a) AND b)"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
