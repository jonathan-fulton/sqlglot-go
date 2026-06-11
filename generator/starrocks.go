// Port of sqlglot/generators/starrocks.py (StarRocksGenerator, extending
// MySQLGenerator). Only functions are ported; the class-level data lives in
// the generated settings.

package generator

import (
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/transforms"
)

// _eliminate_between_in_delete — StarRocks doesn't support BETWEEN in DELETE
// statements, so we convert BETWEEN expressions to explicit comparisons.
// https://docs.starrocks.io/docs/sql-reference/sql-statements/table_bucket_part_index/DELETE/#parameters
func starrocksEliminateBetweenInDelete(expression *exp.Expression) *exp.Expression {
	if where := expression.GetExpr("where"); where != nil {
		for _, between := range where.FindAll(exp.Between) {
			gte := exp.New(exp.GTE, "this", between.This().Copy(), "expression", between.Get("low"))
			lte := exp.New(exp.LTE, "this", between.This().Copy(), "expression", between.Get("high"))
			between.Replace(f4Combine(exp.And, false, gte, lte))
		}
	}
	return expression
}

// st_distance_sphere
// https://docs.starrocks.io/docs/sql-reference/sql-functions/spatial-functions/st_distance_sphere/
func starrocksStDistanceSphere(g *Generator, e *exp.Expression) string {
	point1 := e.This()
	point2 := e.Expr()

	point1X := g.funcSQL("ST_X", point1)
	point1Y := g.funcSQL("ST_Y", point1)
	point2X := g.funcSQL("ST_X", point2)
	point2Y := g.funcSQL("ST_Y", point2)

	return g.funcSQL("ST_Distance_Sphere", point1X, point1Y, point2X, point2Y)
}

// SQL_SECURITY_VIEW_LOCATION
const starrocksSQLSecurityViewLocation = "POST_SCHEMA"

// locate_properties — MySQL's override with StarRocks'
// SQL_SECURITY_VIEW_LOCATION.
func starrocksLocateProperties(g *Generator, properties *exp.Expression) map[string][]*exp.Expression {
	locations := g.locatePropertiesBase(properties)

	create := properties.Parent()
	if create.Is(exp.Create) && strings.ToUpper(create.Text("kind")) == "VIEW" {
		postSchema := locations["POST_SCHEMA"]
		for i, prop := range postSchema {
			if prop.Is(exp.SqlSecurityProperty) {
				locations["POST_SCHEMA"] = append(postSchema[:i], postSchema[i+1:]...)
				locations[starrocksSQLSecurityViewLocation] = append(locations[starrocksSQLSecurityViewLocation], prop)
				break
			}
		}
	}

	return locations
}

func init() {
	RegisterDialectExtending("starrocks", "mysql", map[exp.Kind]handler{
		// TRANSFORMS (DateTrunc is removed from MySQL's TRANSFORMS, falling
		// back to the base function fallback)
		exp.DateTrunc: func(g *Generator, e *exp.Expression) string {
			return g.functionFallbackSQL(e)
		},
		exp.Array:          inlineArraySQL,
		exp.ArrayAgg:       renameFunc("ARRAY_AGG"),
		exp.ArrayFilter:    renameFunc("ARRAY_FILTER"),
		exp.ArrayToString:  renameFunc("ARRAY_JOIN"),
		exp.ApproxDistinct: approxCountDistinctSQL,
		exp.CurrentVersion: func(g *Generator, e *exp.Expression) string {
			return "CURRENT_VERSION()"
		},
		exp.DateDiff: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("DATE_DIFF", unitToStr(e, ""), e.Get("this"), e.Get("expression"))
		},
		exp.Delete: func(g *Generator, e *exp.Expression) string {
			e = mysqlApplyTransforms(g, e, starrocksEliminateBetweenInDelete)
			return g.deleteSQL(e)
		},
		exp.Flatten:           renameFunc("ARRAY_FLATTEN"),
		exp.JSONExtractScalar: arrowJSONExtractSQL,
		exp.JSONExtract:       arrowJSONExtractSQL,
		exp.Property:          propertySQLDlh,
		exp.RegexpLike:        renameFunc("REGEXP"),
		// Inherited from MySQL, minus operations StarRocks supports natively
		// (QUALIFY, FULL OUTER JOIN, SEMI/ANTI JOIN)
		exp.Select: func(g *Generator, e *exp.Expression) string {
			e = mysqlApplyTransforms(g, e,
				transforms.EliminateDistinctOn,
				transforms.UnnestGenerateDateArrayUsingRecursiveCte,
			)
			return g.selectSQL(e)
		},
		exp.SchemaCommentProperty: (*Generator).nakedProperty,
		exp.SqlSecurityProperty: func(g *Generator, e *exp.Expression) string {
			return "SECURITY " + g.sql(e.Get("this"))
		},
		exp.StDistance: starrocksStDistanceSphere,
		exp.StrToUnix: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("UNIX_TIMESTAMP", e.Get("this"), mysqlFormatTimeArg(g, e))
		},
		exp.TimestampTrunc: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("DATE_TRUNC", unitToStr(e, ""), e.Get("this"))
		},
		exp.TimeStrToDate: renameFunc("TO_DATE"),
		exp.UnixToStr: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("FROM_UNIXTIME", e.Get("this"), mysqlFormatTimeArg(g, e))
		},
		exp.UnixToTime: renameFunc("FROM_UNIXTIME"),

		// VARCHAR_REQUIRES_SIZE = False / CAST_MAPPING = {}
		exp.DataType: dorisDatatypeSQL,
		exp.Cast:     dorisCastSQL,
		exp.TryCast:  dorisCastSQL,

		// Method overrides
		exp.Create:                 starrocksCreateSQL,
		exp.PartitionedByProperty:  starrocksPartitionedByPropertySQL,
		exp.ClusterProperty:        starrocksClusterPropertySQL,
		exp.RefreshTriggerProperty: starrocksRefreshTriggerPropertySQL,
	}, GenVirtual{
		LocateProperties: starrocksLocateProperties,
	})
}

// create_sql — Starrocks' primary key is defined outside of the schema, so we
// need to move it there.
func starrocksCreateSQL(g *Generator, e *exp.Expression) string {
	schema := e.This()
	if schema.Is(exp.Schema) {
		primaryKey := schema.Find(exp.PrimaryKey)

		if primaryKey != nil {
			props := e.GetExpr("properties")

			if props == nil {
				props = exp.New(exp.Properties, "expressions", []any{})
				e.Set("properties", props)
			}

			// Verify if the first one is an engine property. Is true then
			// insert it after the engine, otherwise insert it at the beginning
			engine := props.Find(exp.EngineProperty)
			engineIndex := -1
			if engine != nil {
				engineIndex = engine.Index()
			}

			popped := primaryKey.Pop()
			expressions := props.GetList("expressions")
			inserted := make([]any, 0, len(expressions)+1)
			inserted = append(inserted, expressions[:engineIndex+1]...)
			inserted = append(inserted, popped)
			inserted = append(inserted, expressions[engineIndex+1:]...)
			props.Set("expressions", inserted)
		}
	}

	return g.createSQL(e)
}

// partitionedbyproperty_sql
func starrocksPartitionedByPropertySQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	if this.Is(exp.Schema) {
		// For MVs, StarRocks needs outer parentheses.
		create := e.FindAncestor(exp.Create)

		sql := g.expressions(this, exprsOpts{Flat: true})
		allSimple := true
		for _, col := range this.Expressions() {
			if !col.Is(exp.Column, exp.Identifier) {
				allSimple = false
				break
			}
		}
		if (create != nil && strings.ToUpper(create.Text("kind")) == "VIEW") || allSimple {
			sql = "(" + sql + ")"
		}

		return "PARTITION BY " + sql
	}

	return "PARTITION BY " + g.sql(this)
}

// clusterproperty_sql — generate StarRocks ORDER BY clause for clustering.
func starrocksClusterPropertySQL(g *Generator, e *exp.Expression) string {
	if e.This() != nil {
		g.unsupported("Unsupported CLUSTER BY " + g.sql(e, "this"))
		return ""
	}
	expressions := g.expressions(e, exprsOpts{Flat: true})
	return "ORDER BY (" + expressions + ")"
}

// refreshtriggerproperty_sql — generate StarRocks REFRESH clause for
// materialized views. There is a little difference of the syntax between
// StarRocks and Doris.
func starrocksRefreshTriggerPropertySQL(g *Generator, e *exp.Expression) string {
	method := g.sql(e, "method")
	if method != "" {
		method = " " + method
	}
	kind := g.sql(e, "kind")
	if kind != "" {
		kind = " " + kind
	}
	starts := g.sql(e, "starts")
	if starts != "" {
		starts = " START (" + starts + ")"
	}
	every := g.sql(e, "every")
	unit := g.sql(e, "unit")
	if every != "" && unit != "" {
		every = " EVERY (INTERVAL " + every + " " + unit + ")"
	} else {
		every = ""
	}

	return "REFRESH" + method + kind + starts + every
}
