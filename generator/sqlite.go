// Port of sqlglot/generators/sqlite.py (SQLiteGenerator overrides). Only
// functions/lambdas/method overrides are ported; all class-level data lives
// in the generated settings tables.

package generator

import (
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/transforms"
)

// _transform_create: move primary key to a column and enforce auto_increment
// on primary keys.
func sqliteTransformCreate(expression *exp.Expression) *exp.Expression {
	schema := expression.This()

	if expression.Is(exp.Create) && schema.Is(exp.Schema) {
		defs := map[string]*exp.Expression{}
		var defOrder []string
		var primaryKey *exp.Expression

		for _, e := range schema.Expressions() {
			if e.Is(exp.ColumnDef) {
				if _, seen := defs[e.Name()]; !seen {
					defOrder = append(defOrder, e.Name())
				}
				defs[e.Name()] = e
			} else if e.Is(exp.PrimaryKey) {
				primaryKey = e
			}
		}

		if primaryKey != nil && len(primaryKey.Expressions()) == 1 {
			if column, ok := defs[primaryKey.Expressions()[0].Name()]; ok {
				column.Append("constraints", exp.New(exp.ColumnConstraint, "kind", exp.New(exp.PrimaryKeyColumnConstraint)))
				// schema.expressions.remove(primary_key)
				exprs := schema.GetList("expressions")
				for i, x := range exprs {
					if xe, ok := x.(*exp.Expression); ok && xe == primaryKey {
						schema.Set("expressions", append(append([]any{}, exprs[:i]...), exprs[i+1:]...))
						break
					}
				}
			}
		}

		for _, name := range defOrder {
			column := defs[name]
			primaryKeyIndex := -1
			var autoIncrement *exp.Expression
			autoIncrementIndex := -1

			constraints := column.GetList("constraints")
			for i, c := range constraints {
				constraint, ok := c.(*exp.Expression)
				if !ok {
					continue
				}
				kind := constraint.GetExpr("kind")
				if kind.Is(exp.PrimaryKeyColumnConstraint) {
					primaryKeyIndex = i
				} else if kind.Is(exp.AutoIncrementColumnConstraint) {
					autoIncrement = constraint
					autoIncrementIndex = i
				}
			}

			if autoIncrement != nil && (primaryKeyIndex == -1 || autoIncrementIndex < primaryKeyIndex) {
				// column.constraints.remove(auto_increment)
				updated := append(append([]any{}, constraints[:autoIncrementIndex]...), constraints[autoIncrementIndex+1:]...)
				if primaryKeyIndex != -1 {
					// column.constraints.insert(primary_key_index, auto_increment)
					updated = append(updated[:primaryKeyIndex], append([]any{any(autoIncrement)}, updated[primaryKeyIndex:]...)...)
				}
				column.Set("constraints", updated)
			}
		}
	}

	return expression
}

// _generated_to_auto_increment
func sqliteGeneratedToAutoIncrement(expression *exp.Expression) *exp.Expression {
	if !expression.Is(exp.ColumnDef) {
		return expression
	}

	generated := expression.Find(exp.GeneratedAsIdentityColumnConstraint)

	if generated != nil {
		generated.Parent().Pop()

		notNull := expression.Find(exp.NotNullColumnConstraint)
		if notNull != nil {
			notNull.Parent().Pop()
		}

		expression.Append("constraints", exp.New(exp.ColumnConstraint, "kind", exp.New(exp.AutoIncrementColumnConstraint)))
	}

	return expression
}

// _offset_to_limit
func sqliteOffsetToLimit(expression *exp.Expression) *exp.Expression {
	if !expression.Is(exp.Select) {
		return expression
	}

	offset := expression.Get("offset")

	if truthyValue(offset) && !truthyValue(expression.Get("limit")) {
		// expression.limit(-1, copy=False)
		expression.Set("limit", exp.New(exp.Limit,
			"expression", exp.New(exp.Neg, "this", dlhNum("1")),
		))
	}

	return expression
}

// insert_sql
func sqliteInsertSQL(g *Generator, e *exp.Expression) string {
	if truthyValue(e.Get("ignore")) {
		e.Set("ignore", false)
		e.Set("alternative", "IGNORE")
	}

	return g.insertSQL(e)
}

// bitwiseandagg_sql / bitwiseoragg_sql / bitwisexoragg_sql
func sqliteBitwiseAggSQL(name string) handler {
	return func(g *Generator, e *exp.Expression) string {
		g.unsupported(name + " aggregation is not supported in SQLite")
		return g.functionFallbackSQL(e)
	}
}

// jsonextract_sql
func sqliteJSONExtractSQL(g *Generator, e *exp.Expression) string {
	if len(e.Expressions()) > 0 {
		return g.functionFallbackSQL(e)
	}
	return arrowJSONExtractSQL(g, e)
}

// dateadd_sql
func sqliteDateAddSQL(g *Generator, e *exp.Expression) string {
	modifierExpr := e.Expr()
	var modifier string
	if modifierExpr.IsString() {
		modifier = modifierExpr.Name()
	} else {
		modifier = g.sql(modifierExpr)
	}
	if unit := e.GetExpr("unit"); unit != nil {
		modifier = "'" + modifier + " " + unit.Name() + "'"
	} else {
		modifier = "'" + modifier + "'"
	}
	return g.funcSQL("DATE", e.This(), modifier)
}

// cast_sql
func sqliteCastSQL(g *Generator, e *exp.Expression) string {
	if f3IsType(e, exp.DTypeDATE) {
		return g.funcSQL("DATE", e.This())
	}

	return g.castSQL(e)
}

// trunc_sql
//
// Note: SQLite's TRUNC always returns REAL (e.g., trunc(10.99) -> 10.0), not
// INTEGER. This creates a transpilation gap affecting division semantics,
// similar to Presto.
func sqliteTruncSQL(g *Generator, e *exp.Expression) string {
	g.f3UnsupportedArgs(e, "decimals")
	return g.funcSQL("TRUNC", e.This())
}

// generateseries_sql
func sqliteGenerateSeriesSQL(g *Generator, e *exp.Expression) string {
	parent := e.Parent()
	var alias *exp.Expression
	if parent != nil {
		alias = parent.GetExpr("alias")
	}

	if alias.Is(exp.TableAlias) && len(alias.GetList("columns")) > 0 {
		columnAlias := alias.GetList("columns")[0]
		alias.Set("columns", nil)

		// exp.select(exp.alias_("value", column_alias)).from_(expression).subquery()
		sel := exp.New(exp.Select, "expressions", []any{
			exp.New(exp.Alias,
				"this", exp.NewColumn(exp.ToIdentifier("value", nil), nil, nil, nil),
				"alias", columnAlias,
			),
		})
		sel.Set("from_", exp.New(exp.From, "this", e))
		return g.sql(exp.New(exp.Subquery, "this", sel, "alias", exp.New(exp.TableAlias)))
	}

	return g.functionFallbackSQL(e)
}

// datediff_sql
func sqliteDateDiffSQL(g *Generator, e *exp.Expression) string {
	unit := "DAY"
	if u := e.GetExpr("unit"); u != nil {
		unit = strings.ToUpper(u.Name())
	}

	sql := "(JULIANDAY(" + g.sql(e, "this") + ") - JULIANDAY(" + g.sql(e, "expression") + "))"

	switch unit {
	case "MONTH":
		sql += " / 30.0"
	case "YEAR":
		sql += " / 365.0"
	case "HOUR":
		sql += " * 24.0"
	case "MINUTE":
		sql += " * 1440.0"
	case "SECOND":
		sql += " * 86400.0"
	case "MILLISECOND":
		sql += " * 86400000.0"
	case "MICROSECOND":
		sql += " * 86400000000.0"
	case "NANOSECOND":
		sql += " * 8640000000000.0"
	case "DAY":
	default:
		g.unsupported("DATEDIFF unsupported for '" + unit + "'.")
	}

	return "CAST(" + sql + " AS INTEGER)"
}

// groupconcat_sql
// https://www.sqlite.org/lang_aggfunc.html#group_concat
func sqliteGroupConcatSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	distinct := e.Find(exp.Distinct)

	distinctSQL := ""
	if distinct != nil {
		this = distinct.Expressions()[0]
		distinctSQL = "DISTINCT "
	}

	if e.This().Is(exp.Order) {
		g.unsupported("SQLite GROUP_CONCAT doesn't support ORDER BY.")
		if e.This().This() != nil && distinct == nil {
			this = e.This().This()
		}
	}

	return "GROUP_CONCAT(" + distinctSQL + g.formatArgs(this, e.Get("separator")) + ")"
}

// least_sql
func sqliteLeastSQL(g *Generator, e *exp.Expression) string {
	if len(e.Expressions()) > 0 {
		return renameFunc("MIN")(g, e)
	}

	return g.sql(e, "this")
}

// greatest_sql
func sqliteGreatestSQL(g *Generator, e *exp.Expression) string {
	if len(e.Expressions()) > 0 {
		return renameFunc("MAX")(g, e)
	}

	return g.sql(e, "this")
}

// transaction_sql
func sqliteTransactionSQL(g *Generator, e *exp.Expression) string {
	this := g.sql(e, "this")
	if this != "" {
		this = " " + this
	}
	return "BEGIN" + this + " TRANSACTION"
}

// isascii_sql
func sqliteIsAsciiSQL(g *Generator, e *exp.Expression) string {
	return "(NOT " + g.sql(e.This()) + " GLOB CAST(x'2a5b5e012d7f5d2a' AS TEXT))"
}

// currentschema_sql (@unsupported_args("this"))
func sqliteCurrentSchemaSQL(g *Generator, e *exp.Expression) string {
	g.f3UnsupportedArgs(e, "this")
	return "'main'"
}

// ignorenulls_sql
func sqliteIgnoreNullsSQL(g *Generator, e *exp.Expression) string {
	g.unsupported("SQLite does not support IGNORE NULLS.")
	return g.sql(e.This())
}

// respectnulls_sql
func sqliteRespectNullsSQL(g *Generator, e *exp.Expression) string {
	return g.sql(e.This())
}

// windowspec_sql
func sqliteWindowSpecSQL(g *Generator, e *exp.Expression) string {
	if strings.ToUpper(e.Text("kind")) == "RANGE" && strings.ToUpper(e.Text("start")) == "CURRENT ROW" {
		return "RANGE CURRENT ROW"
	}

	return g.windowspecSQL(e)
}

func init() {
	RegisterDialect("sqlite", map[exp.Kind]handler{
		// TRANSFORMS
		exp.AnyValue: anyValueToMaxSQL,
		exp.Chr:      renameFunc("CHAR"),
		exp.Concat:   concatToDpipeSQL,
		exp.CountIf:  countIfToSum,
		exp.Create:   preprocessThen((*Generator).createSQL, sqliteTransformCreate),
		exp.CurrentDate: func(g *Generator, e *exp.Expression) string {
			return "CURRENT_DATE"
		},
		exp.CurrentTime: func(g *Generator, e *exp.Expression) string {
			return "CURRENT_TIME"
		},
		exp.CurrentTimestamp: func(g *Generator, e *exp.Expression) string {
			return "CURRENT_TIMESTAMP"
		},
		exp.CurrentVersion: func(g *Generator, e *exp.Expression) string {
			return "SQLITE_VERSION()"
		},
		exp.ColumnDef: preprocessThen((*Generator).columndefSQL, sqliteGeneratedToAutoIncrement),
		exp.DateStrToDate: func(g *Generator, e *exp.Expression) string {
			return g.sql(e, "this")
		},
		exp.If:    renameFunc("IIF"),
		exp.ILike: noILikeSQL,
		exp.JSONArrayAgg: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "order", "null_handling", "return_type", "strict")
			return renameFunc("JSON_GROUP_ARRAY")(g, e)
		},
		exp.JSONExtractScalar: arrowJSONExtractSQL,
		exp.JSONObjectAgg: func(g *Generator, e *exp.Expression) string {
			return g.f1JSONObjectSQL(e, "JSON_GROUP_OBJECT")
		},
		exp.Levenshtein: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "ins_cost", "del_cost", "sub_cost", "max_dist")
			return renameFunc("EDITDIST3")(g, e)
		},
		exp.LogicalOr:  renameFunc("MAX"),
		exp.LogicalAnd: renameFunc("MIN"),
		exp.Pivot:      noPivotSQL,
		exp.Rand:       renameFunc("RANDOM"),
		exp.Select: preprocessThen((*Generator).selectSQL,
			sqliteOffsetToLimit,
			transforms.EliminateDistinctOn,
			transforms.EliminateQualify,
			transforms.EliminateSemiAndAntiJoins,
		),
		exp.StrPosition: func(g *Generator, e *exp.Expression) string {
			return strpositionSQL(g, e, "INSTR", false, false, false)
		},
		exp.TableSample: noTablesampleSQL,
		exp.TimeStrToTime: func(g *Generator, e *exp.Expression) string {
			return g.sql(e, "this")
		},
		exp.TimeToStr: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("STRFTIME", e.Get("format"), e.This())
		},
		exp.TryCast: noTryCastSQL,
		exp.TsOrDsToTimestamp: func(g *Generator, e *exp.Expression) string {
			return g.sql(e, "this")
		},

		// Method overrides
		exp.Insert:         sqliteInsertSQL,
		exp.BitwiseAndAgg:  sqliteBitwiseAggSQL("BITWISE_AND"),
		exp.BitwiseOrAgg:   sqliteBitwiseAggSQL("BITWISE_OR"),
		exp.BitwiseXorAgg:  sqliteBitwiseAggSQL("BITWISE_XOR"),
		exp.JSONExtract:    sqliteJSONExtractSQL,
		exp.DateAdd:        sqliteDateAddSQL,
		exp.Cast:           sqliteCastSQL,
		exp.Trunc:          sqliteTruncSQL,
		exp.GenerateSeries: sqliteGenerateSeriesSQL,
		exp.DateDiff:       sqliteDateDiffSQL,
		exp.GroupConcat:    sqliteGroupConcatSQL,
		exp.Least:          sqliteLeastSQL,
		exp.Greatest:       sqliteGreatestSQL,
		exp.Transaction:    sqliteTransactionSQL,
		exp.IsAscii:        sqliteIsAsciiSQL,
		exp.CurrentSchema:  sqliteCurrentSchemaSQL,
		exp.IgnoreNulls:    sqliteIgnoreNullsSQL,
		exp.RespectNulls:   sqliteRespectNullsSQL,
		exp.WindowSpec:     sqliteWindowSpecSQL,
	}, GenVirtual{})
}
