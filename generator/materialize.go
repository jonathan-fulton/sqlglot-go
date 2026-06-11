// Port of sqlglot/generators/materialize.py (MaterializeGenerator
// overrides). Only functions/lambdas/method overrides are ported; all
// class-level data lives in the generated settings tables.

package generator

import (
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/transforms"
)

// datatype_sql
func materializeDatatypeSQL(g *Generator, e *exp.Expression) string {
	if f3IsType(e, exp.DTypeLIST) {
		if len(e.GetList("expressions")) > 0 {
			return g.expressions(e, exprsOpts{Flat: true}) + " LIST"
		}
		return "LIST"
	}

	if f3IsType(e, exp.DTypeMAP) && len(e.Expressions()) == 2 {
		exprs := e.Expressions()
		return "MAP[" + g.sql(exprs[0]) + " => " + g.sql(exprs[1]) + "]"
	}

	return postgresDatatypeSQL(g, e)
}

// list_sql
func materializeListSQL(g *Generator, e *exp.Expression) string {
	if first := seqGetE(e.Expressions(), 0); first.Is(exp.Select) {
		return g.funcSQL("LIST", first)
	}

	return g.normalizeFunc("LIST") + "[" + g.expressions(e, exprsOpts{Flat: true}) + "]"
}

// tomap_sql
func materializeToMapSQL(g *Generator, e *exp.Expression) string {
	if e.This().Is(exp.Select) {
		return g.funcSQL("MAP", e.This())
	}
	return g.normalizeFunc("MAP") + "[" + g.expressions(e.This(), exprsOpts{}) + "]"
}

func init() {
	RegisterDialectExtending("materialize", "postgres", map[exp.Kind]handler{
		// TRANSFORMS
		exp.AutoIncrementColumnConstraint: func(g *Generator, e *exp.Expression) string {
			return ""
		},
		exp.Create: preprocessThen((*Generator).createSQL,
			transforms.RemoveUniqueConstraints,
			func(e *exp.Expression) *exp.Expression {
				return transforms.CtasWithTmpTablesToCreateTmpView(e, nil)
			},
		),
		exp.GeneratedAsIdentityColumnConstraint: func(g *Generator, e *exp.Expression) string {
			return ""
		},
		exp.OnConflict: func(g *Generator, e *exp.Expression) string {
			return ""
		},
		exp.PrimaryKeyColumnConstraint: func(g *Generator, e *exp.Expression) string {
			return ""
		},

		// Method overrides
		exp.PropertyEQ: func(g *Generator, e *exp.Expression) string {
			return g.binary(e, "=>")
		},
		exp.DataType: materializeDatatypeSQL,
		exp.List:     materializeListSQL,
		exp.ToMap:    materializeToMapSQL,
	}, GenVirtual{})
}
