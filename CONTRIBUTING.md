# Contributing

This project is a conformance-driven port of Python
[sqlglot](https://github.com/tobymao/sqlglot). Read `CLAUDE.md` for the porting rules —
they apply to humans too.

## Workflow

1. Check out Python sqlglot at the commit recorded in `UPSTREAM_VERSION`, as a sibling
   directory (`../sqlglot`).
2. `make golden` / `make codegen` if you need to (re)build test data or generated code.
3. Make your change; shrink the relevant `testdata/skip/*.txt` entries it fixes.
4. `make check` and `make conformance` must pass before you send a PR.

## What makes a good PR

- One parser/generator method family, dialect, or optimizer rule at a time.
- Conformance pass-rate goes up (or stays equal); skip lists never grow.
- Conventional commit messages (`feat(parser): ...`).
