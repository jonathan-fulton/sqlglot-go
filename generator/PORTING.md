# Generator porting conventions

This package is a method-for-method port of Python `sqlglot/generator.py`
(checkout at `../sqlglot`, pinned commit in `UPSTREAM_VERSION`). Read this
whole file before porting anything.

## Structure

Python dispatches `expression.__class__` → `<key>_sql` method or a
`TRANSFORMS` lambda. The Go equivalent is one flat `map[exp.Kind]handler`:
each family file declares

```go
func init() {
	registerHandlers(map[exp.Kind]handler{
		exp.Select: (*Generator).selectSQL,
		exp.Alias:  (*Generator).aliasSQL,
		// TRANSFORMS lambdas become small named methods too:
		exp.LogicalOr: func(g *Generator, e *exp.Expression) string {
			return g.aggMaxOrMin(e, "MAX", "BOOL_OR") // whatever the lambda did
		},
	})
}
```

Registering the same kind twice panics at init — kinds are assigned to
exactly one family below.

## Naming and idioms

- `def select_sql(self, expression)` → `func (g *Generator) selectSQL(e *exp.Expression) string`.
- `self.sql(e, "this")` → `g.sql(e, "this")`; `self.sql(x)` → `g.sql(x)`
  (accepts nil/string/*Expression); `self.sql(e, comment=False)` →
  `g.sqlNoComment(e)`.
- `self.expressions(e, key="k", flat=True)` →
  `g.expressions(e, exprsOpts{Key: "k", Flat: true})` — see exprsOpts in
  generator.go; `indent=False` → `NoIndent: true`; explicit `sep=""` →
  `SepEmpty: true`; sqls=... → `SQLs: []any{...}` with expression nil.
- `self.func("NAME", a, b)` → `g.funcSQL("NAME", a, b)`;
  `self.format_args(...)` → `g.formatArgs(...)`.
- `self.seg(x)` → `g.seg(x, " ")`; `self.sep()` → `g.sep(" ")`;
  `self.indent(sql, ...)` → `g.indentSQL(sql, level, padPtr, skipFirst, skipLast)`
  (`pad=None` → nil).
- `self.maybe_comment(sql, e)` → `g.maybeComment(sql, e, nil, false)`.
- Class attrs (`self.QUERY_HINTS`, `self.TYPE_MAPPING`...) →
  `g.settings.<CamelCase>` (see the Settings struct in settings_gen.go).
  Dialect attrs (`self.dialect.FOO`) → `g.flags.<CamelCase>`
  (dialect/flags_gen.go).
- `expression.args.get("k")` → `e.Get("k")` / `e.GetExpr` / `e.GetString` /
  `e.GetBool` / `e.GetList`; truthiness of raw values → `truthyValue(v)`.
- `isinstance(e, exp.Foo)` → `e.Is(exp.Foo)`; `type(e) is exp.Foo` →
  `e.IsExactly(exp.Foo)`. The class named `Expression` is `exp.Expression_`;
  `_Private` classes are `exp.X_Private`.
- `self.unsupported("msg")` → `g.unsupported("msg")`.
- `@unsupported_args("a", ("b", "msg"))` decorators → call
  `g.unsupportedArgs(e, "ExprName", "a", "b=msg")`-style inline checks at
  the top of the method (write a small shared helper in your own file if
  needed, or inline `if truthyValue(e.Get("a")) { g.unsupported(...) }` —
  match the Python message format exactly:
  "Argument 'x' is not supported for expression 'Y' when targeting Z."
  where Z is the Python generator class name ("Generator" for base).
- `exp.Literal.number(x)` / `.string(x)` → exp.New(exp.Literal, "this", fmt.Sprint(x), "is_string", false/true).
- Time format helpers: `self.format_time(e)` uses
  `timefmt.FormatTime(g.sql(e, "format"), g.flags.InverseTimeMapping)` —
  import "github.com/jonathanfulton/sqlglot-go/timefmt".

## Faithfulness rules

- Port line-by-line in Python method order; put `// <python_method>_sql`
  comments above each. f-strings translate to fmt.Sprintf or string
  concatenation — keep the exact spacing/keywords.
- The success metric: `go test ./internal/conformance/ -run
  TestConformanceGenerateFromAST -v` — it loads Python golden ASTs and
  diffs your generated SQL against Python's byte-for-byte (no parser
  involved). Remove testdata/skip/gen_identity.txt in your worktree to see
  real numbers. Numbers only improve when whole expression trees are
  covered, so don't despair early; check specific failures.
- NUMBER FORMATTING: Python renders number literals via the Literal's
  string `this` — never reformat numbers.
- `go build ./...` and `gofmt -w generator` must be clean when you finish.
