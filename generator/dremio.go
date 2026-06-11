// Port of sqlglot/generators/dremio.py (DremioGenerator overrides). Only
// functions/lambdas/method overrides are ported; all class-level data lives
// in the generated settings tables.

package generator

import (
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// dremioFormatTimeArg mirrors passing self.format_time(e) to self.func
// (Python returns None for a missing format; func drops None args).
func dremioFormatTimeArg(g *Generator, e *exp.Expression) any {
	if s := g.formatTime(e); s != "" {
		return s
	}
	return nil
}

// _date_delta_sql
func dremioDateDeltaSQL(name string) handler {
	return func(g *Generator, e *exp.Expression) string {
		unit := strings.ToUpper(e.Text("unit"))

		// Fallback to default behavior if unit is missing or 'DAY'
		if unit == "" || unit == "DAY" {
			return g.funcSQL(name, e.Get("this"), e.Get("expression"))
		}

		thisSQL := g.sql(e, "this")
		exprSQL := g.sql(e, "expression")

		intervalSQL := "CAST(" + exprSQL + " AS INTERVAL " + unit + ")"
		return name + "(" + thisSQL + ", " + intervalSQL + ")"
	}
}

// datatype_sql: reject time-zone-aware TIMESTAMPs, which Dremio does not accept
func dremioDatatypeSQL(g *Generator, e *exp.Expression) string {
	if f3IsType(e, exp.DTypeTIMESTAMPTZ, exp.DTypeTIMESTAMPLTZ) {
		g.unsupported("Dremio does not support time-zone-aware TIMESTAMP")
	}

	return g.datatypeSQL(e)
}

// cast_sql
func dremioCastSQL(g *Generator, e *exp.Expression) string {
	// Match: CAST(CURRENT_TIMESTAMP AT TIME ZONE 'UTC' AS DATE)
	if f3IsType(e, exp.DTypeDATE) {
		atTimeZone := e.This()

		if atTimeZone.Is(exp.AtTimeZone) &&
			atTimeZone.This().Is(exp.CurrentTimestamp) &&
			atTimeZone.GetExpr("zone").Is(exp.Literal) &&
			strings.ToUpper(atTimeZone.Text("zone")) == "UTC" {
			return "CURRENT_DATE_UTC"
		}
	}

	return g.castSQL(e)
}

func init() {
	RegisterDialect("dremio", map[exp.Kind]handler{
		// TRANSFORMS
		exp.BitwiseAndAgg: renameFunc("BIT_AND"),
		exp.BitwiseOrAgg:  renameFunc("BIT_OR"),
		exp.ToChar:        renameFunc("TO_CHAR"),
		exp.TimeToStr: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TO_CHAR", e.Get("this"), dremioFormatTimeArg(g, e))
		},
		// no_trycast_sql: self.cast_sql(expression) dispatches to the
		// dremio cast_sql override.
		exp.TryCast:        dremioCastSQL,
		exp.DateAdd:        dremioDateDeltaSQL("DATE_ADD"),
		exp.DateSub:        dremioDateDeltaSQL("DATE_SUB"),
		exp.GenerateSeries: renameFunc("ARRAY_GENERATE_RANGE"),

		// Method overrides
		exp.DataType: dremioDatatypeSQL,
		exp.Cast:     dremioCastSQL,
	}, GenVirtual{})
}
