# Porting a dialect

A Python dialect file (`sqlglot/dialects/<name>.py` + `sqlglot/parsers/<name>.py`
+ `sqlglot/generators/<name>.py`) becomes two Go files:

- `parser/<name>.go` — parser overrides, registered in `init()`
- `generator/<name>.go` — generator overrides, registered in `init()`

All *data* (keyword maps, token sets, feature flags, TYPE_MAPPING,
key-set membership for function tables) is **already generated** per dialect —
do not re-declare it. Only *functions* are ported by hand.

## Parser overrides

```go
func init() {
	RegisterDialect("duckdb", &Overrides{
		// Python: class-level dict entries with lambdas
		Functions: map[string]func(p *Parser, args []any) *exp.Expression{
			"ARRAY_SORT": func(p *Parser, args []any) *exp.Expression { ... },
		},
		// Python: def _parse_types(self, ...) overrides
		ParseTypes: func(p *Parser, checkFunc, schema, allowIdentifiers, withCollation bool) *exp.Expression {
			this := p.parseTypesBase(checkFunc, schema, allowIdentifiers, withCollation) // super()
			...
			return this
		},
	})
}
```

- Method override fields exist for every method any Python dialect overrides
  (see the `Overrides` struct in dispatch.go). `p.<method>Base(...)` is
  Python's `super()._parse_x(...)`; `p.<method>(...)` re-dispatches (like a
  Python `self._parse_x()` call).
- `_parse_alias` overrides hook `ParseAliasInternal(this, explicit)`;
  `_parse_set` hooks `ParseSetFull(unset, tag)`.
- Function-table additions need no key registration: the generated
  `settings_gen.go` key sets already contain the dialect's keys; the
  override map supplies the implementation. If a base key's behavior is
  *replaced*, just put the key in the override map — it is consulted first.
- Module-level helpers in the Python dialect file become unexported funcs in
  your file, prefixed with the dialect name (e.g. `duckdbBuildDateSql`) to
  avoid collisions.

## Generator overrides

```go
func init() {
	RegisterDialect("duckdb", map[exp.Kind]handler{
		// TRANSFORMS entries and <kind>_sql method overrides both go here
		exp.ArraySort: func(g *Generator, e *exp.Expression) string { ... },
	}, GenVirtual{
		// Python: def with_properties(self, ...) override
		WithProperties: func(g *Generator, properties *exp.Expression) string { ... },
	})
}
```

- The per-dialect handler map is merged over the base handlers.
- Python `super().foo_sql(e)` = call the base method directly
  (`g.fooSQL(e)`); Python `self.sql(e)` stays `g.sql(e)`.
- `transforms.preprocess([...])` entries: the `transforms` package has the
  ports; compose with `transforms.Preprocess(...)` inside the handler before
  delegating.
- Dialect-module helper functions (`rename_func`, `arrow_json_extract_sql`,
  `datestrtodate_sql`, ... from `dialects/dialect.py`): port the ones you
  need into `generator/dialect_helpers.go` as **shared** helpers if absent;
  check that file first — another dialect may have added them. Keep their
  Python names camelCased (`renameFunc(name)` returns a handler, etc.).

## Workflow

1. `rm testdata/skip/dialects_<name>.txt`, run
   `go test ./internal/conformance/ -run TestConformanceDialects -v 2>&1 | grep <name>`
   to see the true pass rate.
2. Port overrides; re-run; investigate every `got X want Y`.
3. Cross-dialect cases (`read`/`write` against other dialects) may stay red
   until those dialects port — focus on identity cases plus read/write pairs
   whose counterpart dialect is already ported.
4. When done: `CONFORMANCE_UPDATE_SKIP=1 go test ./internal/conformance/ -run
   TestConformanceDialects` regenerates the skip lists (they must SHRINK —
   verify with `git diff --stat testdata/skip/`).
