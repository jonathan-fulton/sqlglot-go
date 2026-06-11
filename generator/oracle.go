// Port of sqlglot/generators/oracle.py (OracleGenerator overrides). Only
// functions/lambdas/method overrides are ported; all class-level data lives
// in the generated settings tables.

package generator

import (
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/transforms"
)

// _trim_sql
func oracleTrimSQL(g *Generator, e *exp.Expression) string {
	position, _ := e.Get("position").(string)

	if position != "" && (strings.ToUpper(position) == "LEADING" || strings.ToUpper(position) == "TRAILING") {
		return g.trimSQL(e)
	}

	return trimSQLDlh(g, e, "")
}

// currenttimestamp_sql
func oracleCurrentTimestampSQL(g *Generator, e *exp.Expression) string {
	if truthyValue(e.Get("sysdate")) {
		return "SYSDATE"
	}

	if this := e.This(); this != nil {
		return g.funcSQL("CURRENT_TIMESTAMP", this)
	}
	return "CURRENT_TIMESTAMP"
}

// offset_sql
func oracleOffsetSQL(g *Generator, e *exp.Expression) string {
	return g.offsetSQL(e) + " ROWS"
}

// add_column_sql
func oracleAddColumnSQL(g *Generator, e *exp.Expression) string {
	return "ADD " + g.sql(e)
}

// queryoption_sql
func oracleQueryOptionSQL(g *Generator, e *exp.Expression) string {
	option := g.sql(e, "this")
	value := g.sql(e, "expression")
	if value != "" {
		value = " CONSTRAINT " + value
	}

	return option + value
}

// coalesce_sql
func oracleCoalesceSQL(g *Generator, e *exp.Expression) string {
	funcName := "COALESCE"
	if truthyValue(e.Get("is_nvl")) {
		funcName = "NVL"
	}
	return renameFunc(funcName)(g, e)
}

// into_sql
func oracleIntoSQL(g *Generator, e *exp.Expression) string {
	into := "INTO"
	if truthyValue(e.Get("bulk_collect")) {
		into = "BULK COLLECT INTO"
	}
	if e.This() != nil {
		return g.seg(into, " ") + " " + g.sql(e, "this")
	}

	return g.seg(into, " ") + " " + g.expressions(e, exprsOpts{})
}

// hint_sql
func oracleHintSQL(g *Generator, e *exp.Expression) string {
	var expressions []any

	for _, item := range e.GetList("expressions") {
		hint, _ := item.(*exp.Expression)
		if hint != nil && hint.Is(exp.Anonymous) {
			args := make([]any, 0, len(hint.Expressions()))
			for _, arg := range hint.Expressions() {
				args = append(args, arg)
			}
			formattedArgs := g.formatArgsSep(" ", args...)
			expressions = append(expressions, g.sql(hint, "this")+"("+formattedArgs+")")
		} else {
			expressions = append(expressions, g.sql(item))
		}
	}

	return " /*+ " + strings.TrimSpace(g.expressions(nil, exprsOpts{SQLs: expressions, Sep: g.settings.QueryHintSep})) + " */"
}

// isascii_sql
func oracleIsAsciiSQL(g *Generator, e *exp.Expression) string {
	return "NVL(REGEXP_LIKE(" + g.sql(e.This()) + ", '^[' || CHR(1) || '-' || CHR(127) || ']*$'), TRUE)"
}

// interval_sql
func oracleIntervalSQL(g *Generator, e *exp.Expression) string {
	prefix := ""
	if e.This() != nil && e.This().Is(exp.Literal) {
		prefix = "INTERVAL "
	}
	return prefix + g.sql(e, "this") + " " + g.sql(e, "unit")
}

// tonumber_sql
func oracleToNumberSQL(g *Generator, e *exp.Expression) string {
	this := g.sql(e, "this")
	deflt := g.sql(e, "default")
	if deflt != "" {
		this = this + " DEFAULT " + deflt + " ON CONVERSION ERROR"
	}

	return g.funcSQL("TO_NUMBER", this, e.Get("format"), e.Get("nlsparam"))
}

// columndef_sql
func oracleColumnDefSQL(g *Generator, e *exp.Expression) string {
	sep := " "
	if paramConstraint := e.Find(exp.InOutColumnConstraint); paramConstraint != nil {
		sep = " " + g.sql(paramConstraint) + " "
		paramConstraint.Pop()
	}
	return g.columndefSQLSep(e, sep)
}

func init() {
	RegisterDialect("oracle", map[exp.Kind]handler{
		// TRANSFORMS
		exp.GroupConcat: func(g *Generator, e *exp.Expression) string {
			return groupconcatSQL(g, e, "LISTAGG", ",", true, true)
		},
		exp.DateStrToDate: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TO_DATE", e.Get("this"), dlhStr("YYYY-MM-DD"))
		},
		exp.DateTrunc: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TRUNC", e.Get("this"), e.Get("unit"))
		},
		exp.EuclideanDistance: renameFunc("L2_DISTANCE"),
		exp.ILike:             noILikeSQL,
		exp.LogicalOr:         renameFunc("MAX"),
		exp.LogicalAnd:        renameFunc("MIN"),
		exp.Mod:               renameFunc("MOD"),
		exp.Rand:              renameFunc("DBMS_RANDOM.VALUE"),
		exp.Select: preprocessThen((*Generator).selectSQL,
			transforms.EliminateDistinctOn,
			transforms.EliminateQualify,
		),
		exp.StrPosition: func(g *Generator, e *exp.Expression) string {
			return strpositionSQL(g, e, "INSTR", true, true, false)
		},
		exp.StrToTime: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TO_TIMESTAMP", e.Get("this"), postgresFormatTimeArg(g, e))
		},
		exp.StrToDate: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TO_DATE", e.Get("this"), postgresFormatTimeArg(g, e))
		},
		exp.Subquery: func(g *Generator, e *exp.Expression) string {
			return g.subquerySQL(e, " ")
		},
		exp.Substring: renameFunc("SUBSTR"),
		exp.Table: func(g *Generator, e *exp.Expression) string {
			return g.tableSQLSep(e, " ")
		},
		exp.TemporaryProperty: func(g *Generator, e *exp.Expression) string {
			name := e.Name()
			if name == "" {
				name = "GLOBAL"
			}
			return name + " TEMPORARY"
		},
		exp.TimeToStr: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TO_CHAR", e.Get("this"), postgresFormatTimeArg(g, e))
		},
		exp.ToChar: func(g *Generator, e *exp.Expression) string {
			return g.functionFallbackSQL(e)
		},
		exp.Trim: oracleTrimSQL,
		exp.Unicode: func(g *Generator, e *exp.Expression) string {
			return "ASCII(UNISTR(" + g.sql(e.This()) + "))"
		},
		exp.UnixToTime: func(g *Generator, e *exp.Expression) string {
			return "TO_DATE('1970-01-01', 'YYYY-MM-DD') + (" + g.sql(e, "this") + " / 86400)"
		},
		exp.UtcTimestamp: renameFunc("UTC_TIMESTAMP"),
		exp.UtcTime:      renameFunc("UTC_TIME"),
		exp.Systimestamp: func(g *Generator, e *exp.Expression) string {
			return "SYSTIMESTAMP"
		},

		// Method overrides
		exp.CurrentTimestamp: oracleCurrentTimestampSQL,
		exp.Offset:           oracleOffsetSQL,
		exp.QueryOption:      oracleQueryOptionSQL,
		exp.Coalesce:         oracleCoalesceSQL,
		exp.Into:             oracleIntoSQL,
		exp.Hint:             oracleHintSQL,
		exp.IsAscii:          oracleIsAsciiSQL,
		exp.Interval:         oracleIntervalSQL,
		exp.ToNumber:         oracleToNumberSQL,
		exp.ColumnDef:        oracleColumnDefSQL,
	}, GenVirtual{
		AddColumnSQL: oracleAddColumnSQL,
		CanQuote: func(g *Generator, identifier *exp.Expression, identify string) bool {
			// Disable quoting for pseudocolumns as it may break queries e.g
			// `WHERE "ROWNUM" = ...` does not work but `WHERE ROWNUM = ...` does
			return (truthyValue(identifier.Get("quoted")) || !identifier.Parent().Is(exp.Pseudocolumn)) &&
				g.f1CanQuoteBase(identifier, identify)
		},
	})
}
