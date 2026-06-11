// Partial port of Python sqlglot/generators/snowflake.py: only the
// overrides the qualification conformance fixtures exercise are ported so
// far (PIVOT/UNPIVOT column unqualification). Extend this file when porting
// the rest of the Snowflake generator.
package generator

import (
	"github.com/jonathanfulton/sqlglot-go/exp"
	"github.com/jonathanfulton/sqlglot-go/transforms"
)

func init() {
	RegisterDialect("snowflake", map[exp.Kind]handler{
		// exp.Pivot: transforms.preprocess([_unqualify_pivot_columns])
		exp.Pivot: func(g *Generator, e *exp.Expression) string {
			e = applyDialectTransforms(g, e, snowflakeUnqualifyPivotColumns)
			return g.pivotSQL(e)
		},
	}, GenVirtual{})
}

// _unqualify_pivot_columns: Snowflake doesn't allow columns referenced in
// UNPIVOT to be qualified, so we need to unqualify them. Same goes for
// ANY ORDER BY <column>.
func snowflakeUnqualifyPivotColumns(expression *exp.Expression) *exp.Expression {
	if expression.Is(exp.Pivot) {
		if truthyValue(expression.Get("unpivot")) {
			expression = transforms.UnqualifyColumns(expression)
		} else {
			for _, field := range exp.ExprList(expression.GetList("fields")) {
				fieldExprs := field.Expressions()
				if len(fieldExprs) > 0 && fieldExprs[0].Is(exp.PivotAny) {
					unqualifiedFieldExpr := transforms.UnqualifyColumns(fieldExprs[0])
					field.SetIndex("expressions", unqualifiedFieldExpr, 0)
				}
			}
		}
	}

	return expression
}
