// Partial port of Python sqlglot/generators/duckdb.py: only the overrides
// the qualification conformance fixtures exercise are ported so far (PIVOT
// column unqualification). Extend this file when porting the rest of the
// DuckDB generator.
package generator

import (
	"github.com/jonathanfulton/sqlglot-go/exp"
	"github.com/jonathanfulton/sqlglot-go/transforms"
)

func init() {
	RegisterDialect("duckdb", map[exp.Kind]handler{
		// exp.Pivot: transforms.preprocess([transforms.unqualify_columns])
		exp.Pivot: func(g *Generator, e *exp.Expression) string {
			e = applyDialectTransforms(g, e, transforms.UnqualifyColumns)
			return g.pivotSQL(e)
		},
	}, GenVirtual{})
}
