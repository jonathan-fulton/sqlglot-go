// Port of sqlglot/generators/spark.py (SparkGenerator; extends spark2):
// module-level helpers, TRANSFORMS lambdas and method overrides. All
// class-level data tables are generated in settings_gen.go.

package generator

import (
	"fmt"
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/transforms"
)

// _normalize_partition: normalize the expressions in
// PARTITION BY (<expression>, <expression>, ...)
func sparkNormalizePartition(e *exp.Expression) *exp.Expression {
	if e.IsExactly(exp.Literal) {
		return exp.ToIdentifier(e.Name(), nil)
	}
	return e
}

// _dateadd_sql
func sparkDateaddSQL(g *Generator, e *exp.Expression) string {
	if e.GetExpr("unit") == nil ||
		(e.Is(exp.TsOrDsAdd) && strings.ToUpper(e.Text("unit")) == "DAY") {
		// Coming from Hive/Spark2 DATE_ADD or roundtripping the 2-arg version of Spark3/DB
		return g.funcSQL("DATE_ADD", e.Get("this"), e.Get("expression"))
	}

	this := g.funcSQL("DATE_ADD",
		unitToVar(e, "DAY"),
		e.Get("expression"),
		e.Get("this"),
	)

	if e.Is(exp.TsOrDsAdd) {
		// The 3 arg version of DATE_ADD produces a timestamp in Spark3/DB but possibly not
		// in other dialects
		returnType := dlhTsOrDsAddReturnType(e)
		if !f3IsType(returnType, exp.DTypeTIMESTAMP, exp.DTypeDATETIME) {
			this = fmt.Sprintf("CAST(%s AS %s)", this, dlhPyStr(returnType))
		}
	}

	return this
}

// _groupconcat_sql
func sparkGroupconcatSQL(g *Generator, e *exp.Expression) string {
	if g.versionLess(4) {
		var separator any = e.GetExpr("separator")
		if e.GetExpr("separator") == nil {
			separator = dlhStr("")
		}
		expr := exp.New(exp.ArrayToString,
			"this", exp.New(exp.ArrayAgg, "this", e.Get("this")),
			"expression", separator,
		)
		return g.sql(expr)
	}

	return groupconcatSQL(g, e, "LISTAGG", ",", true, false)
}

// ignorenulls_sql: bypass the hive override (generator.Generator.ignorenulls_sql).
func sparkIgnorenullsSQL(g *Generator, e *exp.Expression) string {
	return g.ignoreNullsSQL(e)
}

// bracket_sql
func sparkBracketSQL(g *Generator, e *exp.Expression) string {
	if truthyValue(e.Get("safe")) {
		offset := 1
		var key *exp.Expression
		if adjusted := g.bracketOffsetExpressions(e, &offset); len(adjusted) > 0 {
			key = adjusted[0]
		}
		return g.funcSQL("TRY_ELEMENT_AT", e.Get("this"), key)
	}

	return spark2BracketSQL(g, e)
}

// computedcolumnconstraint_sql
func sparkComputedcolumnconstraintSQL(g *Generator, e *exp.Expression) string {
	return "GENERATED ALWAYS AS (" + g.sql(e, "this") + ")"
}

// anyvalue_sql
func sparkAnyvalueSQL(g *Generator, e *exp.Expression) string {
	return g.functionFallbackSQL(e)
}

// datediff_sql
func sparkDatediffSQL(g *Generator, e *exp.Expression) string {
	end := g.sql(e, "this")
	start := g.sql(e, "expression")

	if e.GetExpr("unit") != nil {
		return g.funcSQL("DATEDIFF", unitToVar(e, "DAY"), start, end)
	}

	return g.funcSQL("DATEDIFF", end, start)
}

// placeholder_sql
func sparkPlaceholderSQL(g *Generator, e *exp.Expression) string {
	if !truthyValue(e.Get("widget")) {
		return g.placeholderSQL(e)
	}

	return "{" + e.Name() + "}"
}

// readparquet_sql
func sparkReadparquetSQL(g *Generator, e *exp.Expression) string {
	exprs := e.Expressions()
	if len(exprs) != 1 {
		g.unsupported("READ_PARQUET with multiple arguments is not supported")
		return ""
	}

	parquetFile := exprs[0]
	return "parquet.`" + parquetFile.Name() + "`"
}

// ifblock_sql
func sparkIfblockSQL(g *Generator, e *exp.Expression) string {
	condition := e.This()
	trueBlock := e.GetExpr("true")

	var conditionExpr *exp.Expression
	if condition.Is(exp.Not) {
		inner := condition.This()
		if inner.Is(exp.Is) && inner.Expr().Is(exp.Null) {
			conditionExpr = inner.This()
		}
	}

	if conditionExpr.Is(exp.ObjectId) {
		objectType := conditionExpr.Expr()
		if (objectType == nil || strings.ToUpper(objectType.Name()) == "U") &&
			trueBlock.Is(exp.Block) && len(trueBlock.Expressions()) > 0 {
			if drop := trueBlock.Expressions()[0]; drop.Is(exp.Drop) {
				drop.Set("exists", true)
				return g.sql(drop)
			}
		}
	}

	return g.ifblockSQL(e)
}

func init() {
	RegisterDialectExtending("spark", "spark2", map[exp.Kind]handler{
		exp.ArrayConstructCompact: func(g *Generator, e *exp.Expression) string {
			var args []any
			for _, x := range e.Expressions() {
				args = append(args, x)
			}
			return g.funcSQL("ARRAY_COMPACT", g.funcSQL("ARRAY", args...))
		},
		exp.ArrayInsert: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("ARRAY_INSERT", e.Get("this"), e.Get("position"), e.Get("expression"))
		},
		exp.ArrayAppend:   arrayAppendSQL("ARRAY_APPEND", false),
		exp.ArrayPrepend:  arrayAppendSQL("ARRAY_PREPEND", false),
		exp.BitwiseAndAgg: renameFunc("BIT_AND"),
		exp.BitwiseOrAgg:  renameFunc("BIT_OR"),
		exp.BitwiseXorAgg: renameFunc("BIT_XOR"),
		exp.BitwiseCount:  renameFunc("BIT_COUNT"),
		exp.Create: preprocessThen((*Generator).createSQL,
			transforms.RemoveUniqueConstraints,
			func(e *exp.Expression) *exp.Expression {
				return transforms.CtasWithTmpTablesToCreateTmpView(e, spark2TemporaryStorageProvider)
			},
			transforms.MovePartitionedByToSchemaColumns,
		),
		exp.CurrentVersion:   renameFunc("VERSION"),
		exp.DateFromUnixDate: renameFunc("DATE_FROM_UNIX_DATE"),
		exp.DatetimeAdd:      dateDeltaToBinaryIntervalOp(false),
		exp.DatetimeSub:      dateDeltaToBinaryIntervalOp(false),
		exp.GroupConcat:      sparkGroupconcatSQL,
		exp.EndsWith:         renameFunc("ENDSWITH"),
		exp.JSONKeys:         renameFunc("JSON_OBJECT_KEYS"),
		exp.PartitionedByProperty: func(g *Generator, e *exp.Expression) string {
			var sqls []any
			for _, x := range e.This().Expressions() {
				sqls = append(sqls, sparkNormalizePartition(x))
			}
			return "PARTITIONED BY " + g.wrap(g.expressions(nil, exprsOpts{SQLs: sqls, SkipFirst: true}))
		},
		exp.SafeAdd:            renameFunc("TRY_ADD"),
		exp.SafeDivide:         renameFunc("TRY_DIVIDE"),
		exp.SafeMultiply:       renameFunc("TRY_MULTIPLY"),
		exp.SafeSubtract:       renameFunc("TRY_SUBTRACT"),
		exp.StartsWith:         renameFunc("STARTSWITH"),
		exp.TimeAdd:            dateDeltaToBinaryIntervalOp(false),
		exp.TimeSub:            dateDeltaToBinaryIntervalOp(false),
		exp.TsOrDsAdd:          sparkDateaddSQL,
		exp.TimestampAdd:       sparkDateaddSQL,
		exp.TimestampFromParts: renameFunc("MAKE_TIMESTAMP"),
		exp.TimestampSub:       dateDeltaToBinaryIntervalOp(false),
		exp.DatetimeDiff:       timestampdiffSQL,
		exp.TimestampDiff:      timestampdiffSQL,
		exp.TryCast: func(g *Generator, e *exp.Expression) string {
			if truthyValue(e.Get("safe")) {
				return g.tryCastSQL(e)
			}
			return spark2CastSQL(g, e)
		},

		// Python deletes these inherited TRANSFORMS entries (value None);
		// restore the base generator behavior (anyvalue_sql is also defined
		// as a function-fallback method override).
		exp.AnyValue: sparkAnyvalueSQL,
		exp.DateDiff: sparkDatediffSQL,
		exp.With:     (*Generator).withSQL,

		// Method overrides.
		exp.IgnoreNulls:              sparkIgnorenullsSQL,
		exp.Bracket:                  sparkBracketSQL,
		exp.ComputedColumnConstraint: sparkComputedcolumnconstraintSQL,
		exp.Placeholder:              sparkPlaceholderSQL,
		exp.ReadParquet:              sparkReadparquetSQL,
		exp.IfBlock:                  sparkIfblockSQL,
	}, GenVirtual{})
}
