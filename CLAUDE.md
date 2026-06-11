# sqlglot-go

Go port of Python sqlglot (checkout expected at `../sqlglot`, pinned commit in
`UPSTREAM_VERSION`).

## Rules

- **Port method-for-method.** Parser/generator code mirrors the Python structure so
  diffs against upstream stay reviewable. No Pratt parsing — recursive descent, same
  method names (`parseSelect` ↔ `_parse_select`).
- **Generated code is never edited by hand.** Files with `// Code generated` headers
  come from `make codegen` (Python introspection in `tools/codegen/`). Fix the
  generator, not the output.
- **Goldens come from Python.** `make golden` regenerates `testdata/` from the pinned
  upstream. Go tests never shell out to Python.
- **Skip lists only shrink.** `testdata/skip/*.txt` holds known-failing conformance
  cases, one per line with a `# reason`. New work removes entries; never add one to
  hide a regression.
- One `Expression` node type (kind enum + ordered args), not 870 structs.

## Commands

- `make check` — fmt + vet + test (run before any commit)
- `make conformance` — per-category pass-rates
- `make codegen` / `make golden` — regenerate from `../sqlglot`

## Commit style

Conventional commits: `feat(tokens): ...`, `test(parser): ...`, `chore: ...`.
