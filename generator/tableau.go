// Port of sqlglot/generators/tableau.py (TableauGenerator overrides). Only
// functions/lambdas/method overrides are ported; all class-level data lives
// in the generated settings tables.

package generator

import (
	"slices"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/transforms"
)

// if_sql
func tableauIfSQL(g *Generator, e *exp.Expression) string {
	this := g.sql(e, "this")
	trueSQL := g.sql(e, "true")
	falseSQL := g.sql(e, "false")
	return "IF " + this + " THEN " + trueSQL + " ELSE " + falseSQL + " END"
}

// count_sql
func tableauCountSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	if this.Is(exp.Distinct) {
		return g.funcSQL("COUNTD", exp.ToList(this.Expressions())...)
	}
	return g.funcSQL("COUNT", this)
}

// strposition_sql
func tableauStrPositionSQL(g *Generator, e *exp.Expression) string {
	hasOccurrence := slices.Contains(e.ArgKeys(), "occurrence")
	funcName := "FIND"
	if hasOccurrence {
		funcName = "FINDNTH"
	}
	return strpositionSQL(g, e, funcName, false, hasOccurrence, true)
}

func init() {
	RegisterDialect("tableau", map[exp.Kind]handler{
		// TRANSFORMS
		exp.Coalesce: renameFunc("IFNULL"),
		exp.Select:   preprocessThen((*Generator).selectSQL, transforms.EliminateDistinctOn),

		// Method overrides
		exp.If:          tableauIfSQL,
		exp.Count:       tableauCountSQL,
		exp.StrPosition: tableauStrPositionSQL,
	}, GenVirtual{})
}
