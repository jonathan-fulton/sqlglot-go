// Port of sqlglot/generators/drill.py (DrillGenerator overrides). Only
// functions/lambdas/method overrides are ported; all class-level data lives
// in the generated settings tables.

package generator

import (
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/transforms"
)

// Drill.DATE_FORMAT / Drill.DATEINT_FORMAT (dialects/drill.py)
const (
	drillDateFormat    = "'yyyy-MM-dd'"
	drillDateintFormat = "'yyyyMMdd'"
)

// drillFormatTimeArg mirrors passing self.format_time(e) to self.func
// (Python returns None for a missing format; func drops None args).
func drillFormatTimeArg(g *Generator, e *exp.Expression) any {
	if s := g.formatTime(e); s != "" {
		return s
	}
	return nil
}

// _str_to_date
func drillStrToDate(g *Generator, e *exp.Expression) string {
	this := g.sql(e, "this")
	timeFormat := g.formatTime(e)
	if timeFormat == drillDateFormat {
		return g.sql(exp.New(exp.Cast, "this", this, "to", dlhDataType(exp.DTypeDATE)))
	}
	return g.funcSQL("TO_DATE", this, timeFormat)
}

func init() {
	RegisterDialect("drill", map[exp.Kind]handler{
		// TRANSFORMS
		exp.CurrentTimestamp: func(g *Generator, e *exp.Expression) string {
			return "CURRENT_TIMESTAMP"
		},
		exp.ArrayContains: renameFunc("REPEATED_CONTAINS"),
		exp.Create:        preprocessThen((*Generator).createSQL, transforms.MoveSchemaColumnsToPartitionedBy),
		exp.DateAdd:       mysqlDateAddSQL("ADD"),
		exp.DateStrToDate: datestrtodateSQL,
		exp.DateSub:       mysqlDateAddSQL("SUB"),
		exp.DateToDi: func(g *Generator, e *exp.Expression) string {
			return "CAST(TO_DATE(" + g.sql(e, "this") + ", " + drillDateintFormat + ") AS INT)"
		},
		exp.DiToDate: func(g *Generator, e *exp.Expression) string {
			return "TO_DATE(CAST(" + g.sql(e, "this") + " AS VARCHAR), " + drillDateintFormat + ")"
		},
		exp.If: func(g *Generator, e *exp.Expression) string {
			return "`IF`(" + g.formatArgs(e.Get("this"), e.Get("true"), e.Get("false")) + ")"
		},
		exp.ILike: func(g *Generator, e *exp.Expression) string {
			return g.binary(e, "`ILIKE`")
		},
		// unsupported_args("ins_cost", "del_cost", "sub_cost", "max_dist")
		exp.Levenshtein: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "ins_cost", "del_cost", "sub_cost", "max_dist")
			return renameFunc("LEVENSHTEIN_DISTANCE")(g, e)
		},
		exp.PartitionedByProperty: func(g *Generator, e *exp.Expression) string {
			return "PARTITION BY " + g.sql(e, "this")
		},
		exp.RegexpLike: renameFunc("REGEXP_MATCHES"),
		exp.StrToDate:  drillStrToDate,
		exp.Pow:        renameFunc("POW"),
		exp.Select: preprocessThen((*Generator).selectSQL,
			transforms.EliminateDistinctOn, transforms.EliminateSemiAndAntiJoins),
		exp.StrPosition: func(g *Generator, e *exp.Expression) string {
			return strpositionSQL(g, e, "STRPOS", false, false, true)
		},
		exp.StrToTime: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TO_TIMESTAMP", e.Get("this"), drillFormatTimeArg(g, e))
		},
		exp.TimeStrToDate: func(g *Generator, e *exp.Expression) string {
			return g.sql(dlhCastType(e.This(), exp.DTypeDATE, f3BaseTypeMapping, true))
		},
		exp.TimeStrToTime: func(g *Generator, e *exp.Expression) string {
			return timestrtotimeSQL(g, e, false)
		},
		exp.TimeStrToUnix: renameFunc("UNIX_TIMESTAMP"),
		exp.TimeToStr: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TO_CHAR", e.Get("this"), drillFormatTimeArg(g, e))
		},
		exp.TimeToUnix: renameFunc("UNIX_TIMESTAMP"),
		exp.ToChar: func(g *Generator, e *exp.Expression) string {
			return g.functionFallbackSQL(e)
		},
		exp.TryCast: noTryCastSQL,
		exp.TsOrDsAdd: func(g *Generator, e *exp.Expression) string {
			interval := exp.New(exp.Interval, "this", e.Expr(), "unit", exp.NewVar("DAY"))
			return "DATE_ADD(CAST(" + g.sql(e, "this") + " AS DATE), " + g.sql(interval) + ")"
		},
		exp.TsOrDiToDi: func(g *Generator, e *exp.Expression) string {
			return "CAST(SUBSTR(REPLACE(CAST(" + g.sql(e, "this") + " AS VARCHAR), '-', ''), 1, 8) AS INT)"
		},
	}, GenVirtual{})
}
