// Port of sqlglot/generators/doris.py (DorisGenerator, extending
// MySQLGenerator). Only functions are ported; the class-level data lives in
// the generated settings.

package generator

import (
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// _lag_lead_sql
func dorisLagLeadSQL(g *Generator, e *exp.Expression) string {
	name := "LEAD"
	if e.Is(exp.Lag) {
		name = "LAG"
	}
	var offset any = e.GetExpr("offset")
	if offset == (*exp.Expression)(nil) {
		offset = dlhNum("1")
	}
	var deflt any = e.GetExpr("default")
	if deflt == (*exp.Expression)(nil) {
		deflt = exp.NewNull()
	}
	return g.funcSQL(name, e.Get("this"), offset, deflt)
}

// datatype_sql — MySQL's handler minus VARCHAR_REQUIRES_SIZE (False for Doris
// and StarRocks), keeping the UNSIGNED suffix behavior.
func dorisDatatypeSQL(g *Generator, e *exp.Expression) string {
	result := g.datatypeSQL(e)
	if dt, ok := e.Get("this").(exp.DType); ok {
		if _, found := mysqlUnsignedTypeMapping[dt]; found {
			result += " UNSIGNED"
		}
	}
	return result
}

// cast_sql — CAST_MAPPING and TIMESTAMP_FUNC_TYPES are empty for Doris and
// StarRocks, so MySQL's cast_sql reduces to the base implementation.
func dorisCastSQL(g *Generator, e *exp.Expression) string {
	return g.castSQL(e)
}

func init() {
	RegisterDialectExtending("doris", "mysql", map[exp.Kind]handler{
		// TRANSFORMS
		exp.AddMonths:      renameFunc("MONTHS_ADD"),
		exp.ApproxDistinct: approxCountDistinctSQL,
		exp.ArgMax:         renameFunc("MAX_BY"),
		exp.ArgMin:         renameFunc("MIN_BY"),
		exp.ArrayAgg:       renameFunc("COLLECT_LIST"),
		exp.ArrayToString:  renameFunc("ARRAY_JOIN"),
		exp.ArrayUniqueAgg: renameFunc("COLLECT_SET"),
		exp.CurrentDate: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("CURRENT_DATE")
		},
		exp.CurrentTimestamp: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("NOW")
		},
		exp.DateTrunc: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("DATE_TRUNC", e.Get("this"), unitToStr(e, ""))
		},
		exp.EuclideanDistance: renameFunc("L2_DISTANCE"),
		exp.GroupConcat: func(g *Generator, e *exp.Expression) string {
			var separator any = e.GetExpr("separator")
			if separator == (*exp.Expression)(nil) {
				separator = dlhStr(",")
			}
			return g.funcSQL("GROUP_CONCAT", e.Get("this"), separator)
		},
		exp.JSONExtractScalar: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("JSON_EXTRACT", e.Get("this"), e.Get("expression"))
		},
		exp.Lag:                   dorisLagLeadSQL,
		exp.Lead:                  dorisLagLeadSQL,
		exp.Map:                   renameFunc("ARRAY_MAP"),
		exp.Property:              propertySQLDlh,
		exp.RegexpLike:            renameFunc("REGEXP"),
		exp.RegexpSplit:           renameFunc("SPLIT_BY_STRING"),
		exp.SchemaCommentProperty: (*Generator).nakedProperty,
		exp.Split:                 renameFunc("SPLIT_BY_STRING"),
		exp.StringToArray:         renameFunc("SPLIT_BY_STRING"),
		exp.StrToUnix: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("UNIX_TIMESTAMP", e.Get("this"), mysqlFormatTimeArg(g, e))
		},
		exp.TimeStrToDate: renameFunc("TO_DATE"),
		exp.TsOrDsAdd: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("DATE_ADD", e.Get("this"), e.Get("expression"))
		},
		exp.TsOrDsToDate: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TO_DATE", e.Get("this"))
		},
		exp.TimeToUnix: renameFunc("UNIX_TIMESTAMP"),
		exp.TimestampTrunc: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("DATE_TRUNC", e.Get("this"), unitToStr(e, ""))
		},
		exp.UnixToStr: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("FROM_UNIXTIME", e.Get("this"), timeFormat("doris")(g, e))
		},
		exp.UnixToTime: renameFunc("FROM_UNIXTIME"),

		// VARCHAR_REQUIRES_SIZE = False / CAST_MAPPING = {} /
		// TIMESTAMP_FUNC_TYPES = set()
		exp.DataType: dorisDatatypeSQL,
		exp.Cast:     dorisCastSQL,
		exp.TryCast:  dorisCastSQL,

		// Method overrides
		exp.UniqueKeyProperty:               dorisUniqueKeyPropertySQL,
		exp.PartitionRange:                  dorisPartitionRangeSQL,
		exp.PartitionByRangePropertyDynamic: dorisPartitionByRangePropertyDynamicSQL,
		exp.PartitionedByProperty:           dorisPartitionedByPropertySQL,
		exp.Table:                           dorisTableSQL,
	}, GenVirtual{})
}

// uniquekeyproperty_sql
func dorisUniqueKeyPropertySQL(g *Generator, e *exp.Expression) string {
	createStmt := e.FindAncestor(exp.Create)
	if createStmt != nil {
		if props := createStmt.GetExpr("properties"); props.Find(exp.MaterializedProperty) != nil {
			return g.uniqueKeyPropertySQL(e, "KEY")
		}
	}

	return g.uniqueKeyPropertySQL(e, "UNIQUE KEY")
}

// partitionrange_sql
func dorisPartitionRangeSQL(g *Generator, e *exp.Expression) string {
	name := g.sql(e, "this")
	values := e.GetList("expressions")

	if len(values) != 1 {
		// Multiple values: use VALUES [ ... )
		var parts []string
		for _, value := range values {
			if inner, ok := value.([]any); ok {
				var innerParts []string
				for _, v := range inner {
					innerParts = append(innerParts, g.sql(v))
				}
				parts = append(parts, "("+strings.Join(innerParts, ", ")+")")
			} else {
				parts = append(parts, "("+g.sql(value)+")")
			}
		}

		return "PARTITION " + name + " VALUES [" + strings.Join(parts, ", ") + ")"
	}

	return "PARTITION " + name + " VALUES LESS THAN (" + g.sql(values[0]) + ")"
}

// partitionbyrangepropertydynamic_sql — generates:
// FROM ("start") TO ("end") INTERVAL N UNIT
func dorisPartitionByRangePropertyDynamicSQL(g *Generator, e *exp.Expression) string {
	start := g.sql(e, "start")
	end := g.sql(e, "end")
	every := e.GetExpr("every")

	interval := ""
	if every != nil {
		number := g.sql(every, "this")
		interval = "INTERVAL " + number + " " + g.sql(every, "unit")
	}

	return "FROM (" + start + ") TO (" + end + ") " + interval
}

// partitionedbyproperty_sql
func dorisPartitionedByPropertySQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	if this.Is(exp.Schema) {
		return "PARTITION BY (" + g.expressions(this, exprsOpts{Flat: true}) + ")"
	}
	return "PARTITION BY (" + g.sql(this) + ")"
}

// table_sql — avoid the AS keyword in UPDATE and DELETE statements.
func dorisTableSQL(g *Generator, e *exp.Expression) string {
	sep := " AS "
	ancestor := e.FindAncestor(exp.Update, exp.Delete, exp.Select)
	if !ancestor.Is(exp.Select) {
		sep = " "
	}
	return g.tableSQLSep(e, sep)
}
