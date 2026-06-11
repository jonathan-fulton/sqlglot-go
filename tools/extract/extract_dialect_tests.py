"""Extract the Python dialect test corpus into language-neutral JSON.

Monkeypatches ``Validator.validate_identity`` and ``Validator.validate_all``
to record every case instead of asserting, runs the dialect unittest suite,
and writes ``testdata/dialects/<dialect>.json``.

Run with the Python sqlglot checkout on PYTHONPATH (see ``make golden``).
"""

from __future__ import annotations

import json
import os
import sys
import unittest
from collections import defaultdict

REPO = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
UPSTREAM = os.environ.get("UPSTREAM", os.path.join(os.path.dirname(REPO), "sqlglot"))
sys.path.insert(0, UPSTREAM)

from sqlglot.errors import UnsupportedError  # noqa: E402

import tests.dialects.test_dialect as td  # noqa: E402

RECORDS: dict[str, dict[str, list]] = defaultdict(
    lambda: {"identity": [], "read": [], "write": []}
)


def _flags(case, pretty, identify):
    if pretty:
        case["pretty"] = True
    if identify:
        case["identify"] = True
    return case


def validate_identity(
    self, sql, write_sql=None, pretty=False, check_command_warning=False, identify=False
):
    case = _flags({"sql": sql}, pretty, identify)
    if write_sql is not None and write_sql != sql:
        case["write_sql"] = write_sql
    if check_command_warning:
        case["command_warning"] = True
    RECORDS[self.dialect]["identity"].append(case)
    return self.parse_one(sql)


def validate_all(self, sql, read=None, write=None, pretty=False, identify=False):
    rec = RECORDS[self.dialect]
    for read_dialect, read_sql in (read or {}).items():
        rec["read"].append(
            _flags(
                {"sql": sql, "input_dialect": read_dialect, "input_sql": read_sql},
                pretty,
                identify,
            )
        )
    for write_dialect, write_sql in (write or {}).items():
        case = _flags({"sql": sql, "output_dialect": write_dialect}, pretty, identify)
        if write_sql is UnsupportedError:
            case["unsupported"] = True
        else:
            case["output_sql"] = write_sql
        rec["write"].append(case)
    return self.parse_one(sql)


def main() -> None:
    td.Validator.validate_identity = validate_identity
    td.Validator.validate_all = validate_all

    loader = unittest.TestLoader()
    suite = loader.discover(os.path.join(UPSTREAM, "tests", "dialects"), top_level_dir=UPSTREAM)
    runner = unittest.TextTestRunner(stream=open(os.devnull, "w"), verbosity=0)
    result = runner.run(suite)
    print(f"ran {result.testsRun} tests, {len(result.errors)} errors, {len(result.failures)} failures")
    for test, _ in result.errors + result.failures:
        print(f"  NOT-RECORDED-FULLY: {test}")

    out_dir = os.path.join(REPO, "testdata", "dialects")
    os.makedirs(out_dir, exist_ok=True)
    for dialect, rec in sorted(RECORDS.items(), key=lambda kv: kv[0] or ""):
        name = dialect or "sqlglot"
        path = os.path.join(out_dir, f"{name.replace(',', '_')}.json")
        with open(path, "w", encoding="utf-8") as f:
            json.dump({"dialect": dialect, **rec}, f, ensure_ascii=False, indent=1)
            f.write("\n")
        total = sum(len(v) for v in rec.values())
        print(f"{name}: {total} cases -> {os.path.relpath(path, REPO)}")


if __name__ == "__main__":
    main()
