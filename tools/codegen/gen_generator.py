"""Generator settings codegen: generator/settings_gen.go (per-dialect data)."""

from __future__ import annotations

import os

from main import (  # type: ignore
    HEADER,
    REPO,
    camel,
    go_kind_const,
    go_string,
    sorted_items,
)
from sqlglot.dialects.dialect import Dialect


def gen_generator_settings() -> None:
    import sqlglot.expressions as exp
    from sqlglot.generator import Generator
    from sqlglot.tokenizer_core import TokenType  # noqa: F401

    def kind_ref(cls) -> str:
        return "exp." + go_kind_const(cls.__qualname__)

    dialect_names = sorted(set(Dialect.classes) | {""})
    gen_classes = {n: Dialect.get_or_raise(n or None).generator_class for n in dialect_names}

    base = Generator
    bools, strs, ints = [], [], []
    opt_attrs = {}  # name -> "str" | "bool" | "int"
    str_tuples, str_sets, kind_sets, dtype_sets = [], [], [], []
    for name in sorted(dir(base)):
        if not name.isupper() or name in (
            "TRANSFORMS", "AFTER_HAVING_MODIFIER_TRANSFORMS", "SAFE_JSON_PATH_KEY_RE",
            "PROPERTIES_LOCATION", "TYPE_MAPPING", "TIME_PART_SINGULARS", "TOKEN_MAPPING",
            "TYPE_PARAM_SETTINGS", "PARAMETERIZABLE_TEXT_TYPES", "SENTINEL_LINE_BREAK",
        ):
            continue
        v = getattr(base, name)
        if isinstance(v, bool):
            bools.append(name)
        elif isinstance(v, str):
            strs.append(name)
        elif isinstance(v, int):
            ints.append(name)
        elif v is None:
            opt_attrs[name] = "str"
            for cls in gen_classes.values():
                dv = getattr(cls, name)
                if isinstance(dv, (str, bool, int)):
                    opt_attrs[name] = type(dv).__name__
                    break
        elif isinstance(v, (set, frozenset, tuple)):
            elems = None
            for cls in gen_classes.values():
                if getattr(cls, name):
                    elems = getattr(cls, name)
                    break
            if elems is None:
                str_sets.append(name)
            elif all(isinstance(x, type) and issubclass(x, exp.Expr) for x in elems):
                kind_sets.append(name)
            elif all(isinstance(x, exp.DType) for x in elems):
                dtype_sets.append(name)
            elif isinstance(v, tuple):
                str_tuples.append(name)
            else:
                str_sets.append(name)

    lines = [HEADER, "package generator\n"]
    lines.append("import (")
    lines.append('\t"github.com/jonathan-fulton/sqlglot-go/exp"')
    lines.append('\t"github.com/jonathan-fulton/sqlglot-go/tokens"')
    lines.append(")\n")
    lines.append("// Settings holds the per-dialect generator data tables.")
    lines.append("type Settings struct {")
    for n in bools:
        lines.append(f"\t{camel(n)} bool")
    for n in ints:
        lines.append(f"\t{camel(n)} int")
    for n in strs:
        lines.append(f"\t{camel(n)} string")
    for n, typ in sorted(opt_attrs.items()):
        go_type = {"str": "*string", "bool": "*bool", "int": "*int"}.get(typ, "*string")
        lines.append(f"\t{camel(n)} {go_type}")
    for n in str_tuples:
        lines.append(f"\t{camel(n)} []string")
    for n in str_sets:
        lines.append(f"\t{camel(n)} map[string]bool")
    for n in kind_sets:
        lines.append(f"\t{camel(n)} map[exp.Kind]bool")
    for n in dtype_sets:
        lines.append(f"\t{camel(n)} map[exp.DType]bool")
    lines.append("\tTypeMapping map[exp.DType]string")
    lines.append("\tTimePartSingulars map[string]string")
    lines.append("\tTokenMapping map[tokens.TokenType]string")
    lines.append("\tPropertiesLocation map[exp.Kind]string")
    lines.append("\tParameterizableTextTypes map[exp.DType]bool")
    lines.append("\tTransformsKeys map[exp.Kind]bool")
    lines.append("}\n")

    blocks = []
    for dialect_name in dialect_names:
        G = gen_classes[dialect_name]
        b = [f"\t{go_string(dialect_name)}: {{"]
        for n in bools:
            if getattr(G, n):
                b.append(f"\t\t{camel(n)}: true,")
        for n in ints:
            if getattr(G, n) != 0:
                b.append(f"\t\t{camel(n)}: {getattr(G, n)},")
        for n in strs:
            if getattr(G, n):
                b.append(f"\t\t{camel(n)}: {go_string(getattr(G, n))},")
        for n, typ in sorted(opt_attrs.items()):
            v = getattr(G, n)
            if v is None or not isinstance(v, (str, bool, int)):
                continue
            if isinstance(v, bool):
                b.append(f"\t\t{camel(n)}: ptrBool({str(v).lower()}),")
            elif isinstance(v, int):
                b.append(f"\t\t{camel(n)}: ptrInt({v}),")
            else:
                b.append(f"\t\t{camel(n)}: ptr({go_string(v)}),")
        for n in str_tuples:
            v = getattr(G, n)
            if v:
                b.append(f"\t\t{camel(n)}: []string{{{', '.join(go_string(x) for x in v)}}},")
        for n in str_sets:
            v = getattr(G, n)
            if v:
                rows = "".join(f"{go_string(x)}: true, " for x in sorted(v))
                b.append(f"\t\t{camel(n)}: map[string]bool{{{rows}}},")
        for n in kind_sets:
            v = getattr(G, n)
            if v:
                rows = "".join(
                    f"{kind_ref(c)}: true, " for c in sorted(v, key=lambda c: c.__qualname__)
                )
                b.append(f"\t\t{camel(n)}: map[exp.Kind]bool{{{rows}}},")
        for n in dtype_sets:
            v = getattr(G, n)
            if v:
                rows = "".join(
                    f"exp.DType{x.name}: true, " for x in sorted(v, key=lambda x: x.name)
                )
                b.append(f"\t\t{camel(n)}: map[exp.DType]bool{{{rows}}},")
        if G.TYPE_MAPPING:
            rows = "".join(
                f"exp.DType{k.name}: {go_string(v)}, "
                for k, v in sorted(G.TYPE_MAPPING.items(), key=lambda kv: kv[0].name)
            )
            b.append(f"\t\tTypeMapping: map[exp.DType]string{{{rows}}},")
        if G.TIME_PART_SINGULARS:
            rows = "".join(
                f"{go_string(k)}: {go_string(v)}, "
                for k, v in sorted_items(G.TIME_PART_SINGULARS)
            )
            b.append(f"\t\tTimePartSingulars: map[string]string{{{rows}}},")
        if G.TOKEN_MAPPING:
            rows = "".join(
                f"tokens.{k.name}: {go_string(v)}, "
                for k, v in sorted(G.TOKEN_MAPPING.items(), key=lambda kv: kv[0].value)
            )
            b.append(f"\t\tTokenMapping: map[tokens.TokenType]string{{{rows}}},")
        if G.PROPERTIES_LOCATION:
            rows = "".join(
                f"{kind_ref(k)}: {go_string(v.name)}, "
                for k, v in sorted(G.PROPERTIES_LOCATION.items(), key=lambda kv: kv[0].__qualname__)
            )
            b.append(f"\t\tPropertiesLocation: map[exp.Kind]string{{{rows}}},")
        if G.PARAMETERIZABLE_TEXT_TYPES:
            rows = "".join(
                f"exp.DType{x.name}: true, "
                for x in sorted(G.PARAMETERIZABLE_TEXT_TYPES, key=lambda x: x.name)
            )
            b.append(f"\t\tParameterizableTextTypes: map[exp.DType]bool{{{rows}}},")
        if G.TRANSFORMS:
            rows = "".join(
                f"{kind_ref(k)}: true, "
                for k in sorted(G.TRANSFORMS, key=lambda c: c.__qualname__)
            )
            b.append(f"\t\tTransformsKeys: map[exp.Kind]bool{{{rows}}},")
        b.append("\t},")
        blocks.append("\n".join(b))

    lines.append("// settingsByDialect holds the generator data tables per dialect name.")
    lines.append("var settingsByDialect = map[string]*Settings{")
    lines.extend(blocks)
    lines.append("}\n")
    lines.append("// SettingsFor returns the generator settings for a dialect name, or nil.")
    lines.append("func SettingsFor(dialect string) *Settings { return settingsByDialect[dialect] }\n")
    lines.append("func ptr(s string) *string { return &s }")
    lines.append("func ptrBool(b bool) *bool { return &b }")
    lines.append("func ptrInt(i int) *int { return &i }\n")

    with open(os.path.join(REPO, "generator", "settings_gen.go"), "w") as f:
        f.write("\n".join(lines))
    print("generator/settings_gen.go")
