package parser

// Cross-family method stubs with FROZEN signatures. Implement each in your
// assigned family file with exactly this signature and delete the stub here.
// Parameters mirror the Python defaults noted in the comments; every call
// site passes all values explicitly.

import (
	"github.com/jonathan-fulton/sqlglot-go/exp"
)

func notPorted(name string) *exp.Expression {
	raiseParseError(&ParseError{Message: "not ported: " + name})
	return nil
}

// ---- queries family (parser/query.go) ----

// ---- DDL family (parser/ddl.go) ----

// seqGet mirrors helper.seq_get.
func seqGet(list []*exp.Expression, i int) *exp.Expression {
	if i >= 0 && i < len(list) {
		return list[i]
	}
	return nil
}
