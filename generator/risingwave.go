// Port of sqlglot/generators/risingwave.py (RisingWaveGenerator overrides).
// Only functions/lambdas/method overrides are ported; all class-level data
// lives in the generated settings tables.

package generator

import (
	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// datatype_sql
func risingwaveDatatypeSQL(g *Generator, e *exp.Expression) string {
	if f3IsType(e, exp.DTypeMAP) && len(e.Expressions()) == 2 {
		exprs := e.Expressions()
		return "MAP(" + g.sql(exprs[0]) + ", " + g.sql(exprs[1]) + ")"
	}

	return postgresDatatypeSQL(g, e)
}

func init() {
	RegisterDialectExtending("risingwave", "postgres", map[exp.Kind]handler{
		// TRANSFORMS
		exp.FileFormatProperty: func(g *Generator, e *exp.Expression) string {
			return "FORMAT " + g.sql(e, "this")
		},

		// Method overrides
		exp.ComputedColumnConstraint: (*Generator).computedcolumnconstraintSQL,
		exp.DataType:                 risingwaveDatatypeSQL,
	}, GenVirtual{})
}
