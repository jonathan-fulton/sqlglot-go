# Upstream sync playbook

How to move this port to a newer Python sqlglot commit.

1. **Update the pin.** Check out the new commit in `../sqlglot` and write its
   hash to `UPSTREAM_VERSION`.
2. **Regenerate everything generated.**
   ```sh
   make codegen   # token types, tokenizer/parser/generator settings, kinds,
                  # dialect flags — all introspected from Python
   make golden    # dialect test corpus, token/AST/SQL goldens, fixtures
   ```
   Both require `.venv` (python3 -m venv .venv && .venv/bin/pip install pytz)
   and the upstream checkout at `../sqlglot`.
3. **Run the conformance suite.**
   ```sh
   make conformance
   ```
   Three kinds of fallout:
   - *Generated-data drift* (new keywords, new expression kinds, changed
     TYPE_MAPPINGs): usually absorbed by step 2 automatically.
   - *New/changed Python code* (a new `_parse_*` branch, a changed
     `<kind>_sql`, a new transform): port it by hand. `git -C ../sqlglot diff
     <old-pin>..<new-pin> -- sqlglot/parser.py ...` scopes the work. Keep the
     method-for-method structure so these diffs map 1:1 onto the Go files.
   - *New fixture cases that need unported behavior*: record them with
     `CONFORMANCE_UPDATE_SKIP=1 go test ./internal/conformance/ -run <cat>`
     and burn them down. Skip lists must only shrink in unrelated PRs.
4. **`make check`** (fmt + vet + test) before committing. Commit the pin, the
   regenerated files, and the hand-ports separately for reviewability.

## Where things live

| Upstream file | Go home |
|---|---|
| tokenizer_core.py / tokens.py | tokens/ (state machine hand-ported; settings generated) |
| expressions/ | exp/ (kind catalog generated; node model hand-ported) |
| parser.py / parsers/*.py | parser/ (one file per dialect; data tables generated) |
| generator.py / generators/*.py | generator/ (same layout) |
| dialects/dialect.py helpers | parser/dialect_helpers.go, generator/dialect_helpers.go |
| optimizer/*.py | optimizer/ (one file per rule) |
| transforms.py, schema.py, jsonpath.py, time.py | transforms/, schema/, jsonpath/, timefmt/ |
| lineage.py, diff.py | lineage/, diff/ |
