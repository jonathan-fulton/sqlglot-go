// Partial port of Python sqlglot/generators/oracle.py: only the overrides
// the qualification conformance fixtures exercise are ported so far (table
// aliases without AS). Extend this file when porting the rest of the Oracle
// generator.
package generator

import (
	"github.com/jonathanfulton/sqlglot-go/exp"
)

func init() {
	RegisterDialect("oracle", map[exp.Kind]handler{
		// exp.Table: lambda self, e: self.table_sql(e, sep=" ")
		exp.Table: func(g *Generator, e *exp.Expression) string {
			return g.tableSQLSep(e, " ")
		},
	}, GenVirtual{})
}
