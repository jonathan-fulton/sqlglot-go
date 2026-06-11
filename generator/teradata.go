// Port of sqlglot/generators/teradata.py (TeradataGenerator overrides). Only
// functions/lambdas/method overrides are ported; all class-level data lives
// in the generated settings tables.

package generator

import (
	"strconv"
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/transforms"
)

// _date_add_sql
func teradataDateAddSQL(kind string) handler {
	return func(g *Generator, e *exp.Expression) string {
		this := g.sql(e, "this")
		unit := e.Get("unit")
		value := g.simplifyUnlessLiteral(e.Expr())

		if !value.Is(exp.Literal) {
			g.unsupported("Cannot add non literal")
		}

		op := kind
		if value.Is(exp.Neg) {
			if kind == "+" {
				op = "-"
			} else {
				op = "+"
			}
			value = dlhStr(value.This().Name())
		} else {
			value.Set("is_string", true)
		}

		return this + " " + op + " " + g.sql(exp.New(exp.Interval, "this", value, "unit", unit))
	}
}

// currenttimestamp_sql
func teradataCurrentTimestampSQL(g *Generator, e *exp.Expression) string {
	if e.This() != nil {
		return g.funcSQLOpts("CURRENT_TIMESTAMP", "(", ")", true, e.This())
	}
	return g.funcSQLOpts("CURRENT_TIMESTAMP", "", "", true)
}

// cast_sql
func teradataCastSQL(g *Generator, e *exp.Expression, safePrefix string) string {
	to := e.GetExpr("to")
	if to != nil && to.Get("this") == exp.DTypeUNKNOWN && truthyValue(e.Get("format")) {
		// We don't actually want to print the unknown type in CAST(<value> AS FORMAT <format>)
		to.Pop()
	}

	return g.castSQLPrefix(e, safePrefix)
}

// tablesample_sql
func teradataTablesampleSQL(g *Generator, e *exp.Expression) string {
	return g.sql(e, "this") + " SAMPLE " + g.expressions(e, exprsOpts{})
}

// partitionedbyproperty_sql
func teradataPartitionedByPropertySQL(g *Generator, e *exp.Expression) string {
	return "PARTITION BY " + g.sql(e, "this")
}

// update_sql
//
// FROM before SET in Teradata UPDATE syntax
// https://docs.teradata.com/r/Enterprise_IntelliFlex_VMware/Teradata-VantageTM-SQL-Data-Manipulation-Language-17.20/Statement-Syntax/UPDATE/UPDATE-Syntax-Basic-Form-FROM-Clause
func teradataUpdateSQL(g *Generator, e *exp.Expression) string {
	this := g.sql(e, "this")
	fromSQL := g.sql(e, "from_")
	setSQL := g.expressions(e, exprsOpts{Flat: true})
	whereSQL := g.sql(e, "where")
	sql := "UPDATE " + this + fromSQL + " SET " + setSQL + whereSQL
	return g.prependCTEs(e, sql)
}

// mod_sql
func teradataModSQL(g *Generator, e *exp.Expression) string {
	return g.binary(e, "MOD")
}

// rangen_sql
func teradataRangeNSQL(g *Generator, e *exp.Expression) string {
	this := g.sql(e, "this")
	expressionsSQL := g.expressions(e, exprsOpts{})
	eachSQL := g.sql(e, "each")
	if eachSQL != "" {
		eachSQL = " EACH " + eachSQL
	}

	return "RANGE_N(" + this + " BETWEEN " + expressionsSQL + eachSQL + ")"
}

// lockingstatement_sql
func teradataLockingStatementSQL(g *Generator, e *exp.Expression) string {
	lockingClause := g.sql(e, "this")
	querySQL := g.sql(e, "expression")

	return lockingClause + " " + querySQL
}

// createable_sql
func teradataCreateableSQL(g *Generator, e *exp.Expression, locations map[string][]*exp.Expression) string {
	kind := strings.ToUpper(g.sql(e, "kind"))
	if kind == "TABLE" && len(locations["POST_NAME"]) > 0 {
		thisName := g.sql(e.This(), "this")
		postName := make([]any, 0, len(locations["POST_NAME"]))
		for _, p := range locations["POST_NAME"] {
			postName = append(postName, p)
		}
		thisProperties := g.propertiesOpts(exp.New(exp.Properties, "expressions", postName), ",", ", ", "", false)
		thisSchema := g.schemaColumnsSQL(e.This())
		return thisName + thisProperties + g.sep(" ") + thisSchema
	}

	return g.createableSQLBase(e, locations)
}

// extract_sql
func teradataExtractSQL(g *Generator, e *exp.Expression) string {
	this := g.sql(e, "this")
	if strings.ToUpper(this) != "QUARTER" {
		return g.extractSQL(e)
	}

	toChar := exp.New(exp.ToChar, "this", e.Get("expression"), "format", dlhStr("Q"))
	return g.sql(dlhCastType(toChar, exp.DTypeINT, g.settings.TypeMapping, true))
}

// interval_sql
func teradataIntervalSQL(g *Generator, e *exp.Expression) string {
	multiplier := 0
	unit := e.Text("unit")

	if strings.HasPrefix(unit, "WEEK") {
		multiplier = 7
	} else if strings.HasPrefix(unit, "QUARTER") {
		multiplier = 90
	}

	if multiplier != 0 {
		day := exp.New(exp.Interval, "this", e.This(), "unit", exp.NewVar("DAY"))
		return "(" + strconv.Itoa(multiplier) + " * " + g.intervalSQL(day) + ")"
	}

	return g.intervalSQL(e)
}

func init() {
	RegisterDialect("teradata", map[exp.Kind]handler{
		// TRANSFORMS
		exp.ArgMax: renameFunc("MAX_BY"),
		exp.ArgMin: renameFunc("MIN_BY"),
		exp.Max:    maxOrGreatest,
		exp.Min:    minOrLeast,
		exp.Pow: func(g *Generator, e *exp.Expression) string {
			return g.binary(e, "**")
		},
		exp.Rand: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("RANDOM", e.Get("lower"), e.Get("upper"))
		},
		exp.Select: preprocessThen((*Generator).selectSQL,
			transforms.EliminateDistinctOn,
			transforms.EliminateSemiAndAntiJoins,
		),
		exp.StrPosition: func(g *Generator, e *exp.Expression) string {
			return strpositionSQL(g, e, "INSTR", true, true, false)
		},
		exp.StrToDate: func(g *Generator, e *exp.Expression) string {
			return "CAST(" + g.sql(e, "this") + " AS DATE FORMAT " + g.formatTime(e) + ")"
		},
		exp.ToChar: func(g *Generator, e *exp.Expression) string {
			return g.functionFallbackSQL(e)
		},
		exp.ToNumber: toNumberWithNlsParam,
		exp.Use: func(g *Generator, e *exp.Expression) string {
			return "DATABASE " + g.sql(e, "this")
		},
		exp.DateAdd: teradataDateAddSQL("+"),
		exp.DateSub: teradataDateAddSQL("-"),
		exp.Quarter: func(g *Generator, e *exp.Expression) string {
			return g.sql(exp.New(exp.Extract, "this", "QUARTER", "expression", e.This()))
		},

		// Method overrides
		exp.CurrentTimestamp: teradataCurrentTimestampSQL,
		exp.Cast: func(g *Generator, e *exp.Expression) string {
			return teradataCastSQL(g, e, "")
		},
		exp.TryCast: func(g *Generator, e *exp.Expression) string {
			return teradataCastSQL(g, e, "TRY")
		},
		exp.TableSample:           teradataTablesampleSQL,
		exp.PartitionedByProperty: teradataPartitionedByPropertySQL,
		exp.Update:                teradataUpdateSQL,
		exp.Mod:                   teradataModSQL,
		exp.RangeN:                teradataRangeNSQL,
		exp.LockingStatement:      teradataLockingStatementSQL,
		exp.Extract:               teradataExtractSQL,
		exp.Interval:              teradataIntervalSQL,
	}, GenVirtual{
		CreateableSQL: teradataCreateableSQL,
	})
}
