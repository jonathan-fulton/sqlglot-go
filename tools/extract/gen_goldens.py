"""Generate golden files from the pinned Python sqlglot.

For each corpus of SQL statements this emits, per statement:

- ``testdata/tokens/<corpus>.jsonl``  — token streams
- ``testdata/ast/<corpus>.jsonl``     — serde AST dumps
- ``testdata/sql/<corpus>.jsonl``     — generated SQL (base dialect)

and copies the raw fixture files Go loads directly into ``testdata/fixtures/``.

Run with the Python sqlglot checkout on PYTHONPATH (see ``make golden``).
"""

from __future__ import annotations

import json
import os
import shutil
import subprocess
import sys

REPO = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
UPSTREAM = os.environ.get("UPSTREAM", os.path.join(os.path.dirname(REPO), "sqlglot"))
sys.path.insert(0, UPSTREAM)

import sqlglot  # noqa: E402
from sqlglot import serde  # noqa: E402
from sqlglot.dialects.dialect import Dialect  # noqa: E402

FIXTURES = os.path.join(UPSTREAM, "tests", "fixtures")

# fixture files Go loads directly (relative to tests/fixtures)
COPIED = [
    "identity.sql",
    "pretty.sql",
    "partial.sql",
    "jsonpath/cts.json",
]

# whole fixture directories copied verbatim
COPIED_DIRS = ["optimizer"]


def filter_comments(s: str) -> list[str]:
    return [line for line in s.splitlines() if line and not line.startswith("--")]


def token_payload(sql: str, dialect: str) -> dict:
    tokens = []
    for tok in Dialect.get_or_raise(dialect).tokenize(sql):
        row = [tok.token_type.name, tok.text, tok.line, tok.col, tok.start, tok.end]
        if tok.comments:
            row.append(tok.comments)
        tokens.append(row)
    return {"sql": sql, "tokens": tokens}


def ast_payload(sql: str, dialect: str) -> dict:
    expression = sqlglot.parse_one(sql, read=dialect)
    return {"sql": sql, "ast": serde.dump(expression)}


def sql_payload(sql: str, dialect: str) -> dict:
    expression = sqlglot.parse_one(sql, read=dialect)
    return {"sql": sql, "generated": expression.sql(dialect=dialect)}


def write_jsonl(path: str, payloads) -> None:
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w", encoding="utf-8") as f:
        for payload in payloads:
            f.write(json.dumps(payload, ensure_ascii=False, separators=(",", ":")))
            f.write("\n")
    print(f"wrote {os.path.relpath(path, REPO)}")


def corpus_goldens(corpus: str, statements: list[str], dialect: str = "") -> None:
    write_jsonl(
        os.path.join(REPO, "testdata", "tokens", f"{corpus}.jsonl"),
        (token_payload(sql, dialect) for sql in statements),
    )
    asts, sqls = [], []
    for sql in statements:
        try:
            ast = ast_payload(sql, dialect)
            json.dumps(ast, ensure_ascii=False)  # some ASTs embed non-serializable objects
            asts.append(ast)
            sqls.append(sql_payload(sql, dialect))
        except Exception as e:  # pragma: no cover - corpus must parse upstream
            print(f"  SKIP (python failed): {sql[:80]!r}: {e}")
    write_jsonl(os.path.join(REPO, "testdata", "ast", f"{corpus}.jsonl"), asts)
    write_jsonl(os.path.join(REPO, "testdata", "sql", f"{corpus}.jsonl"), sqls)


def main() -> None:
    for rel in COPIED:
        src = os.path.join(FIXTURES, rel)
        dst = os.path.join(REPO, "testdata", "fixtures", rel)
        os.makedirs(os.path.dirname(dst), exist_ok=True)
        shutil.copyfile(src, dst)
        print(f"copied fixtures/{rel}")

    for rel in COPIED_DIRS:
        src = os.path.join(FIXTURES, rel)
        dst = os.path.join(REPO, "testdata", "fixtures", rel)
        shutil.copytree(src, dst, dirs_exist_ok=True)
        print(f"copied fixtures/{rel}/")

    with open(os.path.join(FIXTURES, "identity.sql"), encoding="utf-8") as f:
        identity = filter_comments(f.read())
    corpus_goldens("identity", identity)

    # Per-dialect token/AST/SQL goldens over each dialect's identity corpus.
    dialects_dir = os.path.join(REPO, "testdata", "dialects")
    if os.path.isdir(dialects_dir):
        for fname in sorted(os.listdir(dialects_dir)):
            if not fname.endswith(".json"):
                continue
            with open(os.path.join(dialects_dir, fname), encoding="utf-8") as f:
                corpus = json.load(f)
            dialect = corpus.get("dialect") or ""
            statements = [case["sql"] for case in corpus.get("identity", [])]
            if statements:
                name = fname[: -len(".json")]
                corpus_goldens(f"dialect_{name}", statements, dialect)

    version = {
        "commit": subprocess.run(
            ["git", "-C", UPSTREAM, "rev-parse", "HEAD"], capture_output=True, text=True
        ).stdout.strip(),
    }
    with open(os.path.join(REPO, "testdata", "version.json"), "w") as f:
        json.dump(version, f, indent=1)
        f.write("\n")


if __name__ == "__main__":
    main()
