package conformance

import (
	sqlglot "github.com/jonathanfulton/sqlglot-go"
)

// parseDump parses sql with the given dialect and returns its serde AST dump
// as JSON. Wired up once exp serde and the parser exist.
func parseDump(sql, dialect string) ([]byte, error) {
	_ = sql
	_ = dialect
	return nil, sqlglot.ErrNotImplemented
}
