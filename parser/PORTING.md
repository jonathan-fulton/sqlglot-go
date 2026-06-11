# Parser porting conventions

This package is a method-for-method port of Python `sqlglot/parser.py`
(checkout at `../sqlglot`, pinned commit in `UPSTREAM_VERSION`). Read this
whole file before porting anything.

## Naming

- `_parse_foo_bar` → `(p *Parser) parseFooBar`
- `self._match(...)` → `p.match(...)`; `advance=False` variants are `matchNA`,
  `matchSetNA`, `matchTextSeqNA`, `matchPairNA`.
- `self._match_texts({...})` → `p.matchTexts(map[string]bool{...})`; single
  text → `p.matchText("X")`. `self._match_text_seq("A", "B")` →
  `p.matchTextSeq("A", "B")`.
- `self._prev`, `self._curr`, `self._next`, `self._index` → `p.prev`,
  `p.curr`, `p.next`, `p.index` (tokens are values; "no token" is
  `tokens.Sentinel`; check with `.Valid()`).
- `self._retreat(index)` → `p.retreat(index)`; `self._advance()` →
  `p.advance(1)`.
- Class-level data tables → `p.settings.<CamelCase>` (see `settings_gen.go`;
  e.g. `ID_VAR_TOKENS` → `p.settings.IdVarTokens`). Function tables have
  `...Keys` sets (e.g. `p.settings.RangeParsersKeys`) plus a hand-written
  `switch` dispatch in the owning file.
- Dialect flags → `p.flags.<CamelCase>` (see `dialect/flags_gen.go`, e.g.
  `self.dialect.DPIPE_IS_STRING_CONCAT` → `p.flags.DpipeIsStringConcat`).

## Expressions

- `exp.Select(...)` the *class* → `exp.Select` the Kind constant. The class
  named `Expression` is `exp.Expression_`; private classes like
  `_ExplodeOuter` are `exp.X_ExplodeOuter`.
- Construction: `exp.Foo(this=x, expression=y)` →
  `exp.New(exp.Foo, "this", x, "expression", y)`. **Keep the exact kwarg
  order and keep keys whose value is None** — arg insertion order is
  serialized and conformance-compared. A `nil` value is stored (like
  Python's explicit `key=None`); `e.Set(key, nil)` *deletes* (like Python
  `.set(key, None)`).
- List args are `[]any`: build with `exp.NewList(...)`, or convert with
  `exp.ToList([]*exp.Expression)`. `e.Append(key, v)` appends.
- `isinstance(x, exp.Foo)` → `x.Is(exp.Foo)` (nil-safe, walks Python MRO).
  `type(x) is exp.Foo` → `x.IsExactly(exp.Foo)`.
- `x.args.get("k")` → `x.Get("k")` (or `GetExpr/GetList/GetBool/GetString`);
  `x.this` → `x.This()` (expr) or `x.ThisValue()` (raw); `x.expression` →
  `x.Expr()`; `x.expressions` → `x.Expressions()` (exprs) or
  `x.GetList("expressions")` (raw); `x.text("k")` → `x.Text("k")`; `x.name`
  → `x.Name()`; `x.alias_or_name` → `x.AliasOrName()`.
- `self.expression(exp.Foo(...))` → `p.expr(exp.New(...))`. With a token or
  comments: `p.expression(node, &token, comments)`.
- Python truthiness: `if not this` on an Expr → `this == nil`; on a list →
  `len(...) == 0`; on a str → `== ""`. For raw arg values use
  `truthy(v any)` from utils.go.

## Control flow

- Errors: `self.raise_error("msg")` → `p.raiseError("msg", nil)` (panics at
  ErrorLevelImmediate; recovered at entry points). Never return Go errors
  from parse methods.
- `self._try_parse(m)` → `p.tryParse(func() *exp.Expression { ... }, false)`.
- Python default-arg methods become Go methods with *all* params explicit;
  every call site passes the defaults. Cross-family signatures are frozen in
  `stubs.go` — implement them with **exactly** those signatures and delete
  the stub from stubs.go.
- Helpers like `seq_get(args, i)` → `seqGet(list, i)` (utils); write small
  local helpers in your own file if needed (don't touch other files except
  stubs.go).

## Faithfulness rules

- Port line-by-line; keep the same method order as parser.py and a
  `// _parse_foo` comment naming the Python method above each.
- Do not "improve" logic, reorder kwargs, or skip weird branches — identity
  with Python's AST (validated by serde dumps) is the only success metric.
- Position metadata: where Python passes a token to `self.expression(...)`
  or calls `update_positions`, do the same (`p.expression(e, &tok, nil)`,
  `updatePositions(e, tok)`).
- When Python checks `self.FUNCTIONS`/`FUNCTION_PARSERS`/... membership, use
  the generated key sets; when it *calls* a table lambda, write the
  equivalent `switch` in your file.

## Compile loop

`go build ./parser` must pass when you finish. Run
`go test ./internal/conformance/ -run 'TestConformanceAST'` to see real
progress (it parses identity.sql and diffs serde dumps against Python).
