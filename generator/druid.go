// Port of sqlglot/generators/druid.py (DruidGenerator overrides). Only
// functions/lambdas are ported; all class-level data lives in the generated
// settings tables.

package generator

import (
	"github.com/jonathan-fulton/sqlglot-go/exp"
)

func init() {
	RegisterDialect("druid", map[exp.Kind]handler{
		// TRANSFORMS
		exp.CurrentTimestamp: func(g *Generator, e *exp.Expression) string {
			return "CURRENT_TIMESTAMP"
		},
		exp.Mod: renameFunc("MOD"),
		exp.Array: func(g *Generator, e *exp.Expression) string {
			return "ARRAY[" + g.expressions(e, exprsOpts{}) + "]"
		},
	}, GenVirtual{})
}
