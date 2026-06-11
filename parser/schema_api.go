package parser

// Public thin wrappers around the parser internals for callers (notably the
// schema package) that need to parse small fragments — data type strings,
// table paths and identifiers — without going through the full statement
// entry points. They mirror Python's exp.DataType.build(...) and
// maybe_parse(..., into=exp.Table / exp.Identifier).

import (
	"fmt"

	"github.com/jonathan-fulton/sqlglot-go/dialect"
	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// ParseDataType parses a type string (e.g. "STRUCT<x INT>") for a dialect,
// mirroring exp.DataType.build(dtype, dialect=...) with
// udt=dialect.SUPPORTS_USER_DEFINED_TYPES (as used by schema.py). Unknown
// types fall back to a USER-DEFINED data type when the dialect supports
// user-defined types; otherwise the parse error is returned.
func ParseDataType(typeText, dialectName string) (result *exp.Expression, err error) {
	p, err := New(dialectName)
	if err != nil {
		return nil, err
	}
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(error); ok {
				result, err = nil, e
				return
			}
			panic(r)
		}
	}()
	flags := dialect.FlagsFor(dialectName)
	return p.dataTypeFromStr(typeText, flags.SupportsUserDefinedTypes), nil
}

// ParseTable parses a (possibly qualified) table path like "catalog.db.tbl",
// mirroring maybe_parse(sql, into=exp.Table) which routes to
// _parse_table_parts().
func ParseTable(sql, dialectName string) (*exp.Expression, error) {
	return parseOneIntoWith(sql, dialectName, "Table", func(pp *Parser) *exp.Expression {
		return pp.parseTableParts(false, false, false, false)
	})
}

// ParseIdentifier parses a single identifier, mirroring
// maybe_parse(name, into=exp.Identifier) which routes to _parse_id_var().
func ParseIdentifier(name, dialectName string) (*exp.Expression, error) {
	return parseOneIntoWith(name, dialectName, "Identifier", func(pp *Parser) *exp.Expression {
		return pp.parseIdVar(true, nil)
	})
}

// parseOneIntoWith mirrors parse_one(sql, read=dialectName, into=...): it
// tokenizes sql and runs a single expression parser over it, converting the
// panic-based parse errors into Go errors.
func parseOneIntoWith(sql, dialectName, into string, parseMethod func(*Parser) *exp.Expression) (result *exp.Expression, err error) {
	p, err := New(dialectName)
	if err != nil {
		return nil, err
	}
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(error); ok {
				result, err = nil, e
				return
			}
			panic(r)
		}
	}()
	rawTokens, terr := p.dialectTokenize(sql)
	if terr != nil {
		return nil, terr
	}
	expressions := p.parseInternal(parseMethod, rawTokens, sql)
	if len(expressions) == 0 || expressions[0] == nil {
		return nil, fmt.Errorf("parser: failed to parse %q into %s", sql, into)
	}
	return expressions[0], nil
}
