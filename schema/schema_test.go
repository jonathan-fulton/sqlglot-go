package schema

// Ports the essence of Python tests/test_schema.py. Where Python relies on
// dict insertion order, tests either build ordered *Mapping values directly
// or assert against the sorted-key ingestion order of map[string]any inputs.

import (
	"errors"
	"reflect"
	"testing"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/parser"
)

func mustNew(t *testing.T, mapping map[string]any, dialectName string) *MappingSchema {
	t.Helper()
	s, err := New(mapping, dialectName)
	if err != nil {
		t.Fatalf("New(%v, %q): %v", mapping, dialectName, err)
	}
	return s
}

func assertColumns(t *testing.T, s *MappingSchema, table string, want ...string) {
	t.Helper()
	got, err := s.ColumnNames(table, false, "", nil)
	if err != nil {
		t.Fatalf("ColumnNames(%q): %v", table, err)
	}
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ColumnNames(%q) = %v, want %v", table, got, want)
	}
}

func assertColumnsRaise(t *testing.T, s *MappingSchema, tables ...string) {
	t.Helper()
	for _, table := range tables {
		_, err := s.ColumnNames(table, false, "", nil)
		var schemaErr *SchemaError
		if !errors.As(err, &schemaErr) {
			t.Errorf("ColumnNames(%q) err = %v, want SchemaError", table, err)
		}
	}
}

func columnType(t *testing.T, s *MappingSchema, table, column any) *exp.Expression {
	t.Helper()
	dt, err := s.GetColumnType(table, column, "", nil)
	if err != nil {
		t.Fatalf("GetColumnType(%v, %v): %v", table, column, err)
	}
	return dt
}

func assertColumnType(t *testing.T, s *MappingSchema, table, column any, want exp.DType) {
	t.Helper()
	if got := columnType(t, s, table, column).Get("this"); got != any(want) {
		t.Errorf("GetColumnType(%v, %v).this = %v, want %v", table, column, got, want)
	}
}

func TestSchema(t *testing.T) {
	s := mustNew(t, map[string]any{
		"x": map[string]any{"a": "uint64"},
		"y": map[string]any{"b": "uint64", "c": "uint64"},
	}, "")

	assertColumns(t, s, "x", "a")
	assertColumns(t, s, "y", "b", "c")
	assertColumns(t, s, "z.x", "a")
	assertColumns(t, s, "z.x.y", "b", "c")

	assertColumns(t, s, "z")
	assertColumns(t, s, "z.z")
	assertColumns(t, s, "z.z.z")
}

func TestSchemaDB(t *testing.T) {
	s := mustNew(t, map[string]any{
		"d1": map[string]any{
			"x": map[string]any{"a": "uint64"},
			"y": map[string]any{"b": "uint64"},
		},
		"d2": map[string]any{
			"x": map[string]any{"c": "uint64"},
		},
	}, "")

	assertColumns(t, s, "d1.x", "a")
	assertColumns(t, s, "d2.x", "c")
	assertColumns(t, s, "y", "b")
	assertColumns(t, s, "d1.y", "b")
	assertColumns(t, s, "z.d1.y", "b")

	assertColumnsRaise(t, s, "x")

	assertColumns(t, s, "z.x")
	assertColumns(t, s, "z.y")
}

func TestSchemaCatalog(t *testing.T) {
	s := mustNew(t, map[string]any{
		"c1": map[string]any{
			"d1": map[string]any{
				"x": map[string]any{"a": "uint64"},
				"y": map[string]any{"b": "uint64"},
				"z": map[string]any{"c": "uint64"},
			},
		},
		"c2": map[string]any{
			"d1": map[string]any{
				"y": map[string]any{"d": "uint64"},
				"z": map[string]any{"e": "uint64"},
			},
			"d2": map[string]any{
				"z": map[string]any{"f": "uint64"},
			},
		},
	}, "")

	assertColumns(t, s, "x", "a")
	assertColumns(t, s, "d1.x", "a")
	assertColumns(t, s, "c1.d1.x", "a")
	assertColumns(t, s, "c1.d1.y", "b")
	assertColumns(t, s, "c1.d1.z", "c")
	assertColumns(t, s, "c2.d1.y", "d")
	assertColumns(t, s, "c2.d1.z", "e")
	assertColumns(t, s, "d2.z", "f")
	assertColumns(t, s, "c2.d2.z", "f")

	assertColumnsRaise(t, s, "y", "z", "d1.y", "d1.z")

	assertColumns(t, s, "q")
	assertColumns(t, s, "d2.x")
	assertColumns(t, s, "a.b.c")
}

func TestSchemaAddTableWithAndWithoutMapping(t *testing.T) {
	s, err := NewMappingSchema(nil, nil, "", true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddTable("test", nil, "", nil, true); err != nil {
		t.Fatal(err)
	}
	assertColumns(t, s, "test")
	// The string column-mapping form preserves order, like Python dicts.
	if err := s.AddTable("test", "x: string", "", nil, true); err != nil {
		t.Fatal(err)
	}
	assertColumns(t, s, "test", "x")
	if err := s.AddTable("test", "x: string, y: int", "", nil, true); err != nil {
		t.Fatal(err)
	}
	assertColumns(t, s, "test", "x", "y")
	if err := s.AddTable("test", nil, "", nil, true); err != nil {
		t.Fatal(err)
	}
	assertColumns(t, s, "test", "x", "y")
}

func TestSchemaGetColumnType(t *testing.T) {
	s := mustNew(t, map[string]any{"A": map[string]any{"b": "varchar"}}, "")
	assertColumnType(t, s, "a", "B", exp.DTypeVARCHAR)
	tableA, err := parser.ParseTable("a", "")
	if err != nil {
		t.Fatal(err)
	}
	colB := exp.NewColumn("b", nil, nil, nil)
	assertColumnType(t, s, tableA, colB, exp.DTypeVARCHAR)
	assertColumnType(t, s, "a", colB, exp.DTypeVARCHAR)
	assertColumnType(t, s, tableA, "b", exp.DTypeVARCHAR)

	s = mustNew(t, map[string]any{"a": map[string]any{"b": map[string]any{"c": "varchar"}}}, "")
	assertColumnType(t, s, "a.b", exp.NewColumn("c", nil, nil, nil), exp.DTypeVARCHAR)
	assertColumnType(t, s, "a.b", "c", exp.DTypeVARCHAR)

	s = mustNew(t, map[string]any{
		"a": map[string]any{"b": map[string]any{"c": map[string]any{"d": "varchar"}}},
	}, "")
	assertColumnType(t, s, "a.b.c", exp.NewColumn("d", nil, nil, nil), exp.DTypeVARCHAR)
	assertColumnType(t, s, "a.b.c", "d", exp.DTypeVARCHAR)

	// Missing columns resolve to UNKNOWN.
	assertColumnType(t, s, "a.b.c", "missing", exp.DTypeUNKNOWN)

	// A leaf can be a pre-built DataType expression instead of a string.
	intType, err := parser.ParseDataType("INT", "")
	if err != nil {
		t.Fatal(err)
	}
	s = mustNew(t, map[string]any{"foo": map[string]any{"bar": intType}}, "")
	assertColumnType(t, s, "foo", "bar", exp.DTypeINT)
}

func TestSchemaNormalization(t *testing.T) {
	// ClickHouse is case-sensitive: quoted and unquoted identifiers keep
	// their casing.
	cols := NewMapping()
	cols.Set("a", "INT")
	cols.Set("`B`", "VARCHAR")
	w := NewMapping()
	w.Set("C", "INT")
	y := NewMapping()
	y.Set("Z", cols)
	y.Set("w", w)
	x := NewMapping()
	x.Set("`y`", y)
	root := NewMapping()
	root.Set("x", x)

	s, err := NewMappingSchema(root, nil, "clickhouse", true, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertColumns(t, s, "x.y.Z", "a", "B")
	assertColumns(t, s, "x.y.w", "C")

	// Quoted table keys are normalized too.
	s = mustNew(t, map[string]any{"x": map[string]any{"`y`": "INT"}}, "clickhouse")
	assertColumns(t, s, "x", "y")

	// add_table normalizes both the table and the column names.
	s, err = NewMappingSchema(nil, nil, "", true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddTable("Foo", `SomeColumn: INT, "SomeColumn": DOUBLE`, "", nil, true); err != nil {
		t.Fatal(err)
	}
	assertColumns(t, s, "fOO", "somecolumn", "SomeColumn")

	// Snowflake normalizes unquoted names to uppercase.
	sfCols := NewMapping()
	sfCols.Set("foo", "int")
	sfCols.Set(`"bLa"`, "int")
	sfRoot := NewMapping()
	sfRoot.Set("x", sfCols)
	s, err = NewMappingSchema(sfRoot, nil, "snowflake", true, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertColumns(t, s, "x", "FOO", "bLa")

	// Switching off normalization keeps names as-is.
	s, err = NewMappingSchema(FromMap(map[string]any{"x": map[string]any{"foo": "int"}}), nil, "snowflake", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertColumns(t, s, "x", "foo")

	// The per-call dialect is used to parse string tables: T-SQL is
	// case-insensitive, so `fo` in clickhouse matches the normalized name.
	s = mustNew(t, map[string]any{"[Fo]": map[string]any{"x": "int"}}, "tsql")
	got1, err := s.ColumnNames("[Fo]", false, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	got2, err := s.ColumnNames("`fo`", false, "clickhouse", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got1, got2) || !reflect.DeepEqual(got1, []string{"x"}) {
		t.Errorf("tsql vs clickhouse column names = %v vs %v, want [x]", got1, got2)
	}

	// The schema's normalization setting can be overridden per call.
	s, err = NewMappingSchema(FromMap(map[string]any{"X": map[string]any{"y": "int"}}), nil, "snowflake", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.ColumnNames("x", false, "", Bool(true))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{"y"}) {
		t.Errorf("ColumnNames with normalize override = %v, want [y]", got)
	}
}

func TestNestedTypeNormalization(t *testing.T) {
	// Snowflake: STRUCT field names are uppercased.
	s := mustNew(t, map[string]any{"t": map[string]any{"col": "STRUCT<FooBar INT>"}}, "snowflake")
	colType := columnType(t, s, "T", "COL")
	if got := colType.Expressions()[0].Name(); got != "FOOBAR" {
		t.Errorf("snowflake struct field = %q, want FOOBAR", got)
	}

	// ClickHouse: STRUCT field names preserve case (case-sensitive).
	s = mustNew(t, map[string]any{"t": map[string]any{"col": "STRUCT<FooBar INT>"}}, "clickhouse")
	colType = columnType(t, s, "t", "col")
	if got := colType.Expressions()[0].Name(); got != "FooBar" {
		t.Errorf("clickhouse struct field = %q, want FooBar", got)
	}

	// Default dialect: lowercased, including nested and array-wrapped
	// struct fields.
	s = mustNew(t, map[string]any{"t": map[string]any{"col": "STRUCT<Outer STRUCT<Inner INT>>"}}, "")
	colType = columnType(t, s, "t", "col")
	outer := colType.Expressions()[0]
	if got := outer.Name(); got != "outer" {
		t.Errorf("outer struct field = %q, want outer", got)
	}
	if got := outer.GetExpr("kind").Expressions()[0].Name(); got != "inner" {
		t.Errorf("inner struct field = %q, want inner", got)
	}

	s = mustNew(t, map[string]any{"t": map[string]any{"col": "ARRAY<STRUCT<FooBar INT>>"}}, "")
	colType = columnType(t, s, "t", "col")
	structType := colType.Expressions()[0]
	if got := structType.Expressions()[0].Name(); got != "foobar" {
		t.Errorf("array struct field = %q, want foobar", got)
	}
}

func assertSchemaError(t *testing.T, err error, want string) {
	t.Helper()
	var schemaErr *SchemaError
	if !errors.As(err, &schemaErr) {
		t.Fatalf("err = %v, want SchemaError", err)
	}
	if schemaErr.Message != want {
		t.Errorf("error = %q, want %q", schemaErr.Message, want)
	}
}

func TestSameNumberOfQualifiers(t *testing.T) {
	s := mustNew(t, map[string]any{"x": map[string]any{"y": map[string]any{"c1": "int"}}}, "")
	err := s.AddTable("z", map[string]any{"c2": "int"}, "", nil, true)
	assertSchemaError(t, err, "Table z must match the schema's nesting level: 2.")

	s, err = NewMappingSchema(nil, nil, "", true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddTable("x.y", map[string]any{"c1": "int"}, "", nil, true); err != nil {
		t.Fatal(err)
	}
	err = s.AddTable("z", map[string]any{"c2": "int"}, "", nil, true)
	assertSchemaError(t, err, "Table z must match the schema's nesting level: 2.")

	_, err = New(map[string]any{
		"x": map[string]any{"y": map[string]any{"c1": "int"}},
		"z": map[string]any{"c2": "int"},
	}, "")
	assertSchemaError(t, err, "Table z must match the schema's nesting level: 2.")

	// map[string]any keys are ingested sorted, so "catalog" precedes "tbl2"
	// and defines the expected nesting level.
	_, err = New(map[string]any{
		"catalog": map[string]any{"db": map[string]any{"tbl": map[string]any{"col": "a"}}},
		"tbl2":    map[string]any{"col": "b"},
	}, "")
	assertSchemaError(t, err, "Table tbl2 must match the schema's nesting level: 3.")

	// With an ordered Mapping, the shallow table can come first instead
	// (mirroring Python's insertion-order behavior).
	tbl2 := NewMapping()
	tbl2.Set("col", "b")
	tbl := NewMapping()
	tbl.Set("col", "a")
	db := NewMapping()
	db.Set("tbl", tbl)
	catalog := NewMapping()
	catalog.Set("db", db)
	root := NewMapping()
	root.Set("tbl2", tbl2)
	root.Set("catalog", catalog)
	_, err = NewMappingSchema(root, nil, "", true, nil)
	assertSchemaError(t, err, "Table catalog.db.tbl must match the schema's nesting level: 1.")
}

func TestHasColumn(t *testing.T) {
	s := mustNew(t, map[string]any{"x": map[string]any{"c": "int"}}, "")
	has, err := s.HasColumn("x", exp.NewColumn("c", nil, nil, nil), "", nil)
	if err != nil || !has {
		t.Errorf("HasColumn(x, c) = (%v, %v), want true", has, err)
	}
	has, err = s.HasColumn("x", exp.NewColumn("k", nil, nil, nil), "", nil)
	if err != nil || has {
		t.Errorf("HasColumn(x, k) = (%v, %v), want false", has, err)
	}
}

func TestFind(t *testing.T) {
	s := mustNew(t, map[string]any{"x": map[string]any{"c": "int"}}, "")
	table, err := parser.ParseTable("x", "")
	if err != nil {
		t.Fatal(err)
	}

	found, err := s.Find(table, true, false)
	if err != nil {
		t.Fatal(err)
	}
	m, ok := found.(*Mapping)
	if !ok || m.Len() != 1 {
		t.Fatalf("Find(x) = %v, want a single-column mapping", found)
	}
	if v, _ := m.Get("c"); v != "int" {
		t.Errorf("Find(x)[c] = %v, want int", v)
	}

	found, err = s.Find(table, true, true)
	if err != nil {
		t.Fatal(err)
	}
	m = found.(*Mapping)
	v, _ := m.Get("c")
	dt, ok := v.(*exp.Expression)
	if !ok {
		t.Fatalf("Find(x, ensureDataTypes)[c] = %T, want *exp.Expression", v)
	}
	want, err := parser.ParseDataType("int", "")
	if err != nil {
		t.Fatal(err)
	}
	gotJSON, _ := exp.DumpJSON(dt)
	wantJSON, _ := exp.DumpJSON(want)
	if string(gotJSON) != string(wantJSON) {
		t.Errorf("Find(x, ensureDataTypes)[c] = %s, want %s", gotJSON, wantJSON)
	}
}

func TestSupportedTableArgs(t *testing.T) {
	s := mustNew(t, map[string]any{
		"d": map[string]any{"t": map[string]any{"c": "int"}},
	}, "")
	args, err := s.SupportedTableArgs()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(args, []string{"this", "db"}) {
		t.Errorf("SupportedTableArgs = %v, want [this db]", args)
	}

	empty, err := NewMappingSchema(nil, nil, "", true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !empty.Empty() {
		t.Error("Empty() = false for empty schema")
	}
	args, err = empty.SupportedTableArgs()
	if err != nil || len(args) != 0 {
		t.Errorf("SupportedTableArgs (empty) = (%v, %v), want ([], nil)", args, err)
	}
}

func TestEnsureSchemaAndColumnMapping(t *testing.T) {
	s, err := EnsureSchema(map[string]any{"x": map[string]any{"a": "uint64"}}, "")
	if err != nil {
		t.Fatal(err)
	}
	cols, err := s.ColumnNames("x", false, "", nil)
	if err != nil || !reflect.DeepEqual(cols, []string{"a"}) {
		t.Errorf("EnsureSchema column names = (%v, %v), want [a]", cols, err)
	}
	same, err := EnsureSchema(s, "")
	if err != nil || same != s {
		t.Errorf("EnsureSchema(Schema) = (%v, %v), want pass-through", same, err)
	}

	m, err := EnsureColumnMapping("a: int, b: text")
	if err != nil || !reflect.DeepEqual(m.Keys(), []string{"a", "b"}) {
		t.Errorf("EnsureColumnMapping(string) keys = %v, want [a b]", m.Keys())
	}
	if v, _ := m.Get("b"); v != "text" {
		t.Errorf("EnsureColumnMapping(string)[b] = %v, want text", v)
	}

	m, err = EnsureColumnMapping([]string{"c1", "c2"})
	if err != nil || !reflect.DeepEqual(m.Keys(), []string{"c1", "c2"}) {
		t.Errorf("EnsureColumnMapping([]string) keys = %v, want [c1 c2]", m.Keys())
	}

	if _, err = EnsureColumnMapping(42); err == nil {
		t.Error("EnsureColumnMapping(42) succeeded, want error")
	}
}

func TestGetUDFType(t *testing.T) {
	f := NewMapping()
	f.Set("f", "bigint")
	udfs := NewMapping()
	udfs.Set("db", f)
	s, err := NewMappingSchema(nil, nil, "", true, udfs)
	if err != nil {
		t.Fatal(err)
	}

	dt, err := s.GetUDFType("db.f()", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := dt.Get("this"); got != any(exp.DTypeBIGINT) {
		t.Errorf("GetUDFType(db.f()).this = %v, want BIGINT", got)
	}

	dt, err = s.GetUDFType("db.unknown_func()", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := dt.Get("this"); got != any(exp.DTypeUNKNOWN) {
		t.Errorf("GetUDFType(db.unknown_func()).this = %v, want UNKNOWN", got)
	}
}

func TestNormalizeName(t *testing.T) {
	for _, tc := range []struct {
		name      string
		dialect   string
		normalize bool
		want      string
	}{
		{"FoO", "", true, "foo"},
		{"FoO", "snowflake", true, "FOO"},
		{`"FoO"`, "snowflake", true, "FoO"},
		{"FoO", "clickhouse", true, "FoO"},
		{"FoO", "", false, "FoO"},
		{"FoO", "duckdb", true, "foo"}, // case-insensitive even when quoted
		{`"FoO"`, "duckdb", true, "foo"},
	} {
		ident, err := NormalizeName(tc.name, tc.dialect, false, tc.normalize)
		if err != nil {
			t.Fatalf("NormalizeName(%q, %q): %v", tc.name, tc.dialect, err)
		}
		if got := ident.Name(); got != tc.want {
			t.Errorf("NormalizeName(%q, %q, normalize=%v) = %q, want %q",
				tc.name, tc.dialect, tc.normalize, got, tc.want)
		}
	}
}
