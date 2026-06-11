# Changelog

## v0.4.0

- TPC-H transpile benchmarks (`go test -bench .`): ~1.6ms per corpus pass vs
  CPython's ~10.6ms on the same machine (~6.5x).
- Upstream sync playbook (docs/UPSTREAM_SYNC.md).
- lineage and diff packages; JSONPath compliance suite at 100% (526/526).

## v0.3.0

- Complete optimizer: every rule fixture at 100% with zero skips; full
  optimize() pipeline 82/82; TPC-H 22/22 and TPC-DS 99/99 end-to-end.

## v0.2.0

- All 33 dialects ported (14,600+ extracted dialect cases passing, 99.5%).
- Dialect framework: generated per-dialect data tables + lazily-composed
  inheritance chains for parser/generator function overrides.

## v0.1.0

- Tokenizer, expression core (serde-identical ASTs), base parser and
  generator: identity.sql at 100% for tokens, ASTs, generated SQL, and
  pretty printing.
