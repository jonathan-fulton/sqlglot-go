// Port of sqlglot/generators/dune.py (DuneGenerator overrides). Only
// functions/lambdas are ported; all class-level data lives in the generated
// settings tables.

package generator

import (
	"github.com/jonathan-fulton/sqlglot-go/exp"
)

func init() {
	RegisterDialectExtending("dune", "trino", map[exp.Kind]handler{
		// TRANSFORMS
		exp.HexString: func(g *Generator, e *exp.Expression) string {
			return "0x" + e.Name()
		},
	}, GenVirtual{})
}
