// Port of sqlglot/generators/spark2.py (Spark2Generator; extends hive):
// module-level helpers, TRANSFORMS lambdas and method overrides. All
// class-level data tables are generated in settings_gen.go.

package generator

import (
	"fmt"
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/transforms"
)

// TS_OR_DS_EXPRESSIONS (= HIVE_TS_OR_DS_EXPRESSIONS + day-of/week-of funcs)
var spark2TsOrDsExpressions = []exp.Kind{
	exp.DateDiff, exp.Day, exp.Month, exp.Year,
	exp.DayOfMonth, exp.DayOfWeek, exp.DayOfYear, exp.WeekOfYear,
}

// _map_sql
func spark2MapSQL(g *Generator, e *exp.Expression) string {
	keys := e.GetExpr("keys")
	values := e.GetExpr("values")

	if keys == nil || values == nil {
		return g.funcSQL("MAP")
	}

	return g.funcSQL("MAP_FROM_ARRAYS", keys, values)
}

// _str_to_date
func spark2StrToDateSQL(g *Generator, e *exp.Expression) string {
	timeFormatSQL := g.formatTime(e)
	if timeFormatSQL == hiveDateFormat {
		return g.funcSQL("TO_DATE", e.Get("this"))
	}
	return g.funcSQL("TO_DATE", e.Get("this"), timeFormatSQL)
}

// _unix_to_time_sql
func spark2UnixToTimeSQL(g *Generator, e *exp.Expression) string {
	scale := e.GetExpr("scale")
	timestamp := e.This()

	if scale == nil {
		fromUnixtime := exp.New(exp.Anonymous, "this", "from_unixtime", "expressions", []any{timestamp})
		return g.sql(dlhCastType(fromUnixtime, exp.DTypeTIMESTAMP, f3BaseTypeMapping, true))
	}
	if scale.IsExactly(exp.Literal) && !scale.IsString() {
		switch scale.Name() {
		case "0": // exp.UnixToTime.SECONDS
			return g.funcSQL("TIMESTAMP_SECONDS", timestamp)
		case "3": // exp.UnixToTime.MILLIS
			return g.funcSQL("TIMESTAMP_MILLIS", timestamp)
		case "6": // exp.UnixToTime.MICROS
			return g.funcSQL("TIMESTAMP_MICROS", timestamp)
		}
	}

	unixSeconds := exp.New(exp.Div,
		"this", timestamp,
		"expression", exp.New(exp.Anonymous, "this", "POW", "expressions", []any{dlhNum("10"), scale}),
	)
	return g.funcSQL("TIMESTAMP_SECONDS", unixSeconds)
}

// _unalias_pivot: Spark doesn't allow PIVOT aliases, so we need to remove
// them and possibly wrap a pivoted source in a subquery with the same alias
// to preserve the query's semantics.
func spark2UnaliasPivot(expression *exp.Expression) *exp.Expression {
	if expression.Is(exp.From) && len(expression.This().GetList("pivots")) > 0 {
		pivot, _ := expression.This().GetList("pivots")[0].(*exp.Expression)
		if pivot != nil && pivot.Alias() != "" {
			alias := pivot.GetExpr("alias").Pop()

			// exp.select("*").from_(expression.this.copy(), copy=False)
			sel := exp.New(exp.Select, "expressions", []any{exp.New(exp.Star)})
			sel.Set("from_", exp.New(exp.From, "this", expression.This().Copy()))
			// .subquery(alias=alias, copy=False)
			subquery := exp.New(exp.Subquery, "this", sel, "alias", alias)

			return exp.New(exp.From, "this", expression.This().Replace(subquery))
		}
	}

	return expression
}

// _unqualify_pivot_columns: Spark doesn't allow the column referenced in the
// PIVOT's field to be qualified, so we need to unqualify it.
func spark2UnqualifyPivotColumns(expression *exp.Expression) *exp.Expression {
	if expression.Is(exp.Pivot) {
		var fields []any
		for _, field := range expression.GetList("fields") {
			if fieldExpr, ok := field.(*exp.Expression); ok && fieldExpr != nil {
				fields = append(fields, transforms.UnqualifyColumns(fieldExpr))
			} else {
				fields = append(fields, field)
			}
		}
		expression.Set("fields", fields)
	}

	return expression
}

// temporary_storage_provider: spark2, spark, Databricks require a storage
// provider for temporary tables.
func spark2TemporaryStorageProvider(expression *exp.Expression) *exp.Expression {
	provider := exp.New(exp.FileFormatProperty, "this", dlhStr("parquet"))
	expression.GetExpr("properties").Append("expressions", provider)
	return expression
}

// struct_sql: bypass the hive override (super(HiveGenerator) → base).
func spark2StructSQL(g *Generator, e *exp.Expression) string {
	return g.structSQL(e)
}

// cast_sql
func spark2CastSQLPrefix(g *Generator, e *exp.Expression, safePrefix string) string {
	arg := e.This()
	isJSONExtract := arg.Is(exp.JSONExtract, exp.JSONExtractScalar) && !truthyValue(arg.Get("variant_extract"))

	// We can't use a non-nested type (eg. STRING) as a schema
	if truthyValue(e.GetExpr("to").Get("nested")) && (isParseJSON(arg) || isJSONExtract) {
		schema := "'" + g.sql(e, "to") + "'"
		if isJSONExtract {
			return g.funcSQL("FROM_JSON", arg, schema)
		}
		return g.funcSQL("FROM_JSON", arg.Get("this"), schema)
	}

	if isParseJSON(e) {
		return g.funcSQL("TO_JSON", arg)
	}

	return g.castSQLPrefix(e, safePrefix)
}

func spark2CastSQL(g *Generator, e *exp.Expression) string {
	return spark2CastSQLPrefix(g, e, "")
}

// fileformatproperty_sql
func spark2FileformatpropertySQL(g *Generator, e *exp.Expression) string {
	if truthyValue(e.Get("hive_format")) {
		return hiveFileformatpropertySQL(g, e)
	}

	return "USING " + strings.ToUpper(e.Name())
}

// altercolumn_sql
func spark2AltercolumnSQL(g *Generator, e *exp.Expression) string {
	this := g.sql(e, "this")
	newName := g.sql(e, "rename_to")
	if newName == "" {
		newName = this
	}
	comment := g.sql(e, "comment")
	if newName == this {
		if comment != "" {
			return "ALTER COLUMN " + this + " COMMENT " + comment
		}
		return g.alterColumnSQL(e) // super(HiveGenerator, self)
	}
	return "RENAME COLUMN " + this + " TO " + newName
}

// renamecolumn_sql: bypass the hive override (super(HiveGenerator) → base).
func spark2RenamecolumnSQL(g *Generator, e *exp.Expression) string {
	return g.renameColumnSQL(e)
}

// bracket_sql
func spark2BracketSQL(g *Generator, e *exp.Expression) string {
	if safe, ok := e.Get("safe").(bool); ok && !safe {
		return bracketToElementAtSQL(g, e)
	}

	return g.bracketSQL(e)
}

func init() {
	RegisterDialectExtending("spark2", "hive", map[exp.Kind]handler{
		exp.ApproxDistinct: renameFunc("APPROX_COUNT_DISTINCT"),
		exp.ArraySum: func(g *Generator, e *exp.Expression) string {
			return fmt.Sprintf("AGGREGATE(%s, 0, (acc, x) -> acc + x, acc -> acc)", g.sql(e, "this"))
		},
		exp.ArrayToString: renameFunc("ARRAY_JOIN"),
		exp.ArraySlice:    renameFunc("SLICE"),
		exp.AtTimeZone: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("FROM_UTC_TIMESTAMP", e.Get("this"), e.Get("zone"))
		},
		exp.BitwiseLeftShift:  renameFunc("SHIFTLEFT"),
		exp.BitwiseRightShift: renameFunc("SHIFTRIGHT"),
		exp.Create: preprocessThen((*Generator).createSQL,
			transforms.RemoveUniqueConstraints,
			func(e *exp.Expression) *exp.Expression {
				return transforms.CtasWithTmpTablesToCreateTmpView(e, spark2TemporaryStorageProvider)
			},
			transforms.MoveSchemaColumnsToPartitionedBy,
		),
		exp.DateFromParts: renameFunc("MAKE_DATE"),
		exp.DateTrunc: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TRUNC", e.Get("this"), unitToStr(e, "DAY"))
		},
		exp.DayOfMonth: renameFunc("DAYOFMONTH"),
		exp.DayOfWeek:  renameFunc("DAYOFWEEK"),
		// (DAY_OF_WEEK(datetime) % 7) + 1 is equivalent to DAYOFWEEK_ISO(datetime)
		exp.DayOfWeekIso: func(g *Generator, e *exp.Expression) string {
			return fmt.Sprintf("((%s %% 7) + 1)", g.funcSQL("DAYOFWEEK", e.Get("this")))
		},
		exp.DayOfYear: renameFunc("DAYOFYEAR"),
		exp.Format:    renameFunc("FORMAT_STRING"),
		exp.From: preprocessThen((*Generator).fromSQL,
			spark2UnaliasPivot),
		exp.FromTimeZone: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TO_UTC_TIMESTAMP", e.Get("this"), e.Get("zone"))
		},
		exp.LogicalAnd: renameFunc("BOOL_AND"),
		exp.LogicalOr:  renameFunc("BOOL_OR"),
		exp.Map:        spark2MapSQL,
		exp.Pivot: preprocessThen((*Generator).pivotSQL,
			spark2UnqualifyPivotColumns),
		exp.Reduce: renameFunc("AGGREGATE"),
		exp.RegexpReplace: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("REGEXP_REPLACE",
				e.Get("this"), e.Get("expression"), e.Get("replacement"), e.Get("position"))
		},
		exp.Select: preprocessThen((*Generator).selectSQL,
			transforms.EliminateQualify,
			transforms.EliminateDistinctOn,
			transforms.UnnestToExplode,
			transforms.AnyToExists,
		),
		exp.SHA2Digest: func(g *Generator, e *exp.Expression) string {
			var length any = e.GetExpr("length")
			if e.GetExpr("length") == nil {
				length = dlhNum("256")
			}
			return g.funcSQL("SHA2", e.Get("this"), length)
		},
		exp.StrToDate: spark2StrToDateSQL,
		exp.StrToTime: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TO_TIMESTAMP", e.Get("this"), g.formatTime(e))
		},
		exp.TimestampTrunc: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("DATE_TRUNC", unitToStr(e, "DAY"), e.Get("this"))
		},
		exp.UnixToTime:  spark2UnixToTimeSQL,
		exp.VariancePop: renameFunc("VAR_POP"),
		exp.WeekOfYear:  renameFunc("WEEKOFYEAR"),
		exp.WithinGroup: preprocessThen((*Generator).withingroupSQL,
			transforms.RemoveWithinGroupForPercentiles),

		// Python deletes these inherited TRANSFORMS entries (value None);
		// restore the base generator behavior.
		exp.ArraySort:     (*Generator).functionFallbackSQL,
		exp.ILike:         (*Generator).ilikeSQL,
		exp.Left:          (*Generator).functionFallbackSQL,
		exp.MonthsBetween: (*Generator).functionFallbackSQL,
		exp.Right:         (*Generator).functionFallbackSQL,

		// Method overrides.
		exp.Struct:             spark2StructSQL,
		exp.Cast:               spark2CastSQL,
		exp.FileFormatProperty: spark2FileformatpropertySQL,
		exp.AlterColumn:        spark2AltercolumnSQL,
		exp.RenameColumn:       spark2RenamecolumnSQL,
		exp.Bracket:            spark2BracketSQL,
	}, GenVirtual{
		// Target-dialect parser class attribute consulted during pivot
		// generation (Spark2Parser.PIVOT_COLUMN_NAMING).
		PivotColumnNaming: "agg_name_if_multiple",
	})
}
