// Port of sqlglot/generators/trino.py (TrinoGenerator overrides). Only
// functions/lambdas/method overrides are ported; all class-level data lives
// in the generated settings tables.

package generator

import (
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/transforms"
)

// jsonextract_sql
func trinoJSONExtractSQL(g *Generator, e *exp.Expression) string {
	if !truthyValue(e.Get("json_query")) {
		return prestoJSONExtractSQL(g, e) // super().jsonextract_sql
	}

	jsonPath := g.sql(e, "expression")
	option := g.sql(e, "option")
	if option != "" {
		option = " " + option
	}

	quote := g.sql(e, "quote")
	if quote != "" {
		quote = " " + quote
	}

	onCondition := g.sql(e, "on_condition")
	if onCondition != "" {
		onCondition = " " + onCondition
	}

	return g.funcSQL("JSON_QUERY",
		e.Get("this"),
		jsonPath+option+quote+onCondition,
	)
}

func init() {
	RegisterDialectExtending("trino", "presto", map[exp.Kind]handler{
		// TRANSFORMS
		exp.ArraySum: func(g *Generator, e *exp.Expression) string {
			return "REDUCE(" + g.sql(e, "this") + ", 0, (acc, x) -> acc + x, acc -> acc)"
		},
		exp.ArrayUniqueAgg: func(g *Generator, e *exp.Expression) string {
			return "ARRAY_AGG(DISTINCT " + g.sql(e, "this") + ")"
		},
		exp.CurrentVersion: renameFunc("VERSION"),
		exp.GroupConcat: func(g *Generator, e *exp.Expression) string {
			return groupconcatSQL(g, e, "LISTAGG", ",", true, true)
		},
		exp.LocationProperty: func(g *Generator, e *exp.Expression) string {
			return g.propertySQL(e)
		},
		exp.Merge: mergeWithoutTargetSQL,
		exp.Select: preprocessThen((*Generator).selectSQL,
			transforms.EliminateQualify,
			transforms.EliminateDistinctOn,
			transforms.ExplodeProjectionToUnnest(1),
			transforms.EliminateSemiAndAntiJoins,
			prestoAmendExplodedColumnTable,
		),
		exp.TimeStrToTime: func(g *Generator, e *exp.Expression) string {
			return timestrtotimeSQL(g, e, true)
		},
		exp.Trim: func(g *Generator, e *exp.Expression) string {
			return trimSQLDlh(g, e, "")
		},

		// method overrides
		exp.JSONExtract: trinoJSONExtractSQL,
	}, GenVirtual{})
}
