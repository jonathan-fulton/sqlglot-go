package conformance

import (
	"fmt"

	sqlglot "github.com/jonathan-fulton/sqlglot-go"
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/parser"
)

// parseDump parses sql with the given dialect and returns its serde AST dump
// as JSON (the Go equivalent of serde.dump(parse_one(sql))).
func parseDump(sql, dialectName string) ([]byte, error) {
	toks, err := sqlglot.Tokenize(sql, sqlglot.Options{Read: dialectName})
	if err != nil {
		return nil, err
	}
	p, err := parser.New(dialectName)
	if err != nil {
		return nil, err
	}
	statements, err := p.Parse(toks, sql)
	if err != nil {
		return nil, err
	}
	if len(statements) == 0 || statements[0] == nil {
		return nil, fmt.Errorf("no statement parsed")
	}
	return exp.DumpJSON(statements[0])
}
