# sqlglot-go

A Go port of [sqlglot](https://github.com/tobymao/sqlglot) — a no-dependency SQL parser,
transpiler, and optimizer.

**Status: feature-complete port — tokenizer, parser, generator, all 33 dialects,
the full optimizer, lineage, and diff.** This port is driven by
the Python project's test fixtures through a conformance harness; run
`make conformance` for the live report.

## Conformance (vs. pinned Python sqlglot)

| Category | What it checks | Status |
|---|---|---|
| `tokens/*` | token streams byte-identical to Python, all 31 corpora | **100%** (5,400+ cases) |
| `serde/*` | golden AST dumps load/dump byte-identically | **100%** (6,000+ cases) |
| `ast/identity` | tokenize→parse, serde dump == Python's AST | **100%** (954/954) |
| `gen/identity` | golden AST → generate == Python's SQL | **100%** (954/954) |
| `sql/identity` | full tokenize→parse→generate roundtrip | **100%** (954/954) |
| `pretty` | pretty-printer output | **100%** (29/29) |
| `dialects/*` | 14.7k extracted dialect test cases, all 33 dialects | **99.5%** (71 pending cases recorded in `testdata/skip/`) |
| `optimizer/*` | every rule's fixture file + the full optimize() pipeline | **100%** (2,900+ cases, zero skips) |
| `optimizer/tpc-h`, `tpc-ds` | end-to-end optimize of all TPC-H/TPC-DS queries | **100%** (121/121) |
| `jsonpath/cts` | JSONPath compliance test suite | **100%** (526/526) |

## Goals

- Faithful port of the Python tokenizer → parser → generator → optimizer pipeline.
- Structural parity with upstream: ASTs serialize to the same JSON (`serde`) format,
  generated SQL matches Python's output byte-for-byte on the shared corpus.
- Zero runtime dependencies.

## Non-goals

- The Python `executor/` and `planner.py` (a Python SQL engine — use a native Go engine).
- CLI (`__main__.py`).
- HTML lineage rendering.

## Relationship to upstream

The pinned upstream commit lives in `UPSTREAM_VERSION`. Generated Go sources
(`// Code generated` headers) and golden test data under `testdata/` are produced from
that commit by the Python tools in `tools/`:

- `tools/codegen/` — introspects the Python package and emits Go sources
  (token types, expression kinds, keyword maps, dialect settings).
- `tools/extract/` — converts the Python dialect test suite and fixtures into
  language-neutral JSON golden files.

Regenerate with `make codegen` / `make golden` (requires a Python checkout of sqlglot at
the pinned commit next to this repo, i.e. `../sqlglot`).

## Layout

```
sqlglot.go            // top-level API: Parse, ParseOne, Transpile
tokens/               // TokenType, Token, trie, tokenizer
exp/                  // Expression, generated kinds, builders, serde
parser/               // base parser + dialect parser overrides
generator/            // base generator + dialect generator overrides
dialect/              // Dialect registry & per-dialect wiring
optimizer/            // rules, scope, schema-aware passes
internal/conformance/ // fixture loaders, golden runners, skip lists
testdata/             // copied/generated golden files
```

## License

MIT, same as upstream. See `LICENSE`.
