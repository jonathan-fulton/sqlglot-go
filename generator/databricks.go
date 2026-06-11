// Port of sqlglot/generators/databricks.py (DatabricksGenerator; extends
// spark): TRANSFORMS lambdas and method overrides. All class-level data
// tables are generated in settings_gen.go.

package generator

import (
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/transforms"
)

// create_sql
func databricksCreateSQL(g *Generator, e *exp.Expression) string {
	body := e.Expr()
	if body != nil && !body.Is(exp.Return) && e.Text("kind") == "FUNCTION" {
		isTable := false
		for _, prop := range e.FindAll(exp.ReturnsProperty) {
			if truthyValue(prop.Get("is_table")) {
				isTable = true
				break
			}
		}
		if isTable {
			e.Set("expression", exp.New(exp.Return, "this", body))
		}
	}
	return g.createSQL(e)
}

// databricksIntegerTypes mirrors exp.DataType.INTEGER_TYPES.
var databricksIntegerTypes = map[exp.DType]bool{
	exp.DTypeBIGINT: true, exp.DTypeINT: true, exp.DTypeINT128: true,
	exp.DTypeINT256: true, exp.DTypeMEDIUMINT: true, exp.DTypeSMALLINT: true,
	exp.DTypeTINYINT: true, exp.DTypeUBIGINT: true, exp.DTypeUINT: true,
	exp.DTypeUINT128: true, exp.DTypeUINT256: true, exp.DTypeUMEDIUMINT: true,
	exp.DTypeUSMALLINT: true, exp.DTypeUTINYINT: true, exp.DTypeBIT: true,
}

// columndef_sql
func databricksColumndefSQL(g *Generator, e *exp.Expression) string {
	constraint := e.Find(exp.GeneratedAsIdentityColumnConstraint)
	kind := e.GetExpr("kind")
	if constraint != nil && kind.Is(exp.DataType) {
		if dt, ok := kind.Get("this").(exp.DType); ok && databricksIntegerTypes[dt] {
			// only BIGINT generated identity constraints are supported
			e.Set("kind", dlhDataType(exp.DTypeBIGINT))
		}
	}

	return hiveColumndefSQL(g, e)
}

// jsonpath_sql
func databricksJsonpathSQL(g *Generator, e *exp.Expression) string {
	e.Set("escape", nil)
	path := g.jsonpathSQL(e)

	if e.Parent().Is(exp.JSONExtractScalar) {
		return g.flags.QuoteStart + path + g.flags.QuoteEnd
	}

	return path
}

// uniform_sql
func databricksUniformSQL(g *Generator, e *exp.Expression) string {
	var seed any = e.Get("seed")

	// From Snowflake UNIFORM(min, max, gen) as RANDOM(), RANDOM(seed), or
	// constant value -> Extract seed
	if gen := e.GetExpr("gen"); gen != nil {
		seed = gen.Get("this")
	}

	return g.funcSQL("UNIFORM", e.Get("this"), e.Get("expression"), seed)
}

// clusterproperty_sql
func databricksClusterpropertySQL(g *Generator, e *exp.Expression) string {
	this := g.sql(e, "this")
	if this == "" {
		this = "(" + g.expressions(e, exprsOpts{Flat: true}) + ")"
	}
	return "CLUSTER BY " + this
}

func init() {
	RegisterDialectExtending("databricks", "spark", map[exp.Kind]handler{
		exp.CurrentVersion: func(*Generator, *exp.Expression) string { return "CURRENT_VERSION()" },
		exp.DateAdd:        dateDeltaSQL("DATEADD", false),
		exp.DateDiff:       dateDeltaSQL("DATEDIFF", false),
		exp.DatetimeAdd: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TIMESTAMPADD", e.Get("unit"), e.Get("expression"), e.Get("this"))
		},
		exp.DatetimeSub: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TIMESTAMPADD",
				e.Get("unit"),
				exp.New(exp.Mul, "this", e.Get("expression"), "expression", dlhNum("-1")),
				e.Get("this"),
			)
		},
		exp.DatetimeTrunc: timestamptruncSQL("DATE_TRUNC", false),
		exp.GroupConcat: func(g *Generator, e *exp.Expression) string {
			return groupconcatSQL(g, e, "LISTAGG", ",", true, false)
		},
		exp.Select: preprocessThen((*Generator).selectSQL,
			transforms.EliminateDistinctOn,
			transforms.UnnestToExplode,
			transforms.AnyToExists,
		),
		exp.JSONExtract: func(g *Generator, e *exp.Expression) string {
			return g.sql(e, "this") + ":" + g.sql(e, "expression")
		},
		exp.JSONPathRoot: func(g *Generator, e *exp.Expression) string {
			if e.Parent() != nil && e.Parent().Parent().Is(exp.JSONExtractScalar) {
				return "$"
			}
			return ""
		},
		exp.ToChar: func(g *Generator, e *exp.Expression) string {
			if truthyValue(e.Get("is_numeric")) {
				return spark2CastSQL(g, exp.New(exp.Cast,
					"this", e.Get("this"),
					"to", exp.New(exp.DataType, "this", exp.DTypeTEXT),
				))
			}
			return g.functionFallbackSQL(e)
		},
		exp.CurrentCatalog: func(*Generator, *exp.Expression) string { return "CURRENT_CATALOG()" },

		// Python deletes these inherited TRANSFORMS entries (value None);
		// restore the base generator behavior.
		exp.RegexpLike: (*Generator).functionFallbackSQL,
		exp.TryCast:    (*Generator).tryCastSQL,

		// Method overrides.
		exp.Create: preprocessThen(databricksCreateSQL,
			transforms.RemoveUniqueConstraints,
			func(e *exp.Expression) *exp.Expression {
				return transforms.CtasWithTmpTablesToCreateTmpView(e, spark2TemporaryStorageProvider)
			},
			transforms.MovePartitionedByToSchemaColumns,
		),
		exp.ColumnDef:       databricksColumndefSQL,
		exp.JSONPath:        databricksJsonpathSQL,
		exp.Uniform:         databricksUniformSQL,
		exp.ClusterProperty: databricksClusterpropertySQL,
	}, GenVirtual{
		// SAFE_JSON_PATH_KEY_RE = exp.SAFE_IDENTIFIER_RE (reset hive's
		// extended pattern back to the base behavior).
		SafeJSONPathKey: f4SafeJSONPathKey,
	})
}
