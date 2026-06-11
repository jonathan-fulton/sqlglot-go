// Port of sqlglot/generators/redshift.py (RedshiftGenerator overrides). Only
// functions/lambdas/method overrides are ported; all class-level data lives
// in the generated settings tables.

package generator

import (
	"strconv"
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/transforms"
)

// cast_sql (safe_prefix threads through to the base CAST rendering, like
// Python's cast_sql(expression, safe_prefix=...) chain through Postgres).
func redshiftCastSQL(prefix string) handler {
	return func(g *Generator, e *exp.Expression) string {
		if f3IsType(e, exp.DTypeJSON) {
			// Redshift doesn't support a JSON type, so casting to it is treated as a noop
			return g.sql(e, "this")
		}

		// super(): PostgresGenerator.cast_sql
		this := e.This()
		if this.Is(exp.IntDiv) && postgresPyEq(e.GetExpr("to"), exp.New(exp.DataType, "this", exp.DTypeDECIMAL)) {
			return g.sql(this)
		}

		return g.castSQLPrefix(e, prefix)
	}
}

// datatype_sql
//
// Redshift converts the `TEXT` data type to `VARCHAR(255)` by default when
// people more generally mean VARCHAR of max length which is `VARCHAR(max)` in
// Redshift. Therefore if we get a `TEXT` data type without precision we
// convert it to `VARCHAR(max)` and if it does have precision then we just
// convert `TEXT` to `VARCHAR`.
func redshiftDatatypeSQL(g *Generator, e *exp.Expression) string {
	if f3IsType(e, exp.DTypeTEXT) {
		e.Set("this", exp.DTypeVARCHAR)
		if len(e.GetList("expressions")) == 0 {
			e.Append("expressions", exp.NewVar("MAX"))
		}
	}

	return postgresDatatypeSQL(g, e)
}

// stpoint_sql
func redshiftStPointSQL(g *Generator, e *exp.Expression) string {
	// ST_POINT only accepts 2 args in Redshift; use ST_MAKEPOINT for 3 or 4 args
	if truthyValue(e.Get("z")) || truthyValue(e.Get("m")) {
		return g.funcSQL("ST_MAKEPOINT", e.Get("this"), e.Get("expression"), e.Get("z"), e.Get("m"))
	}
	return g.funcSQL("ST_POINT", e.Get("this"), e.Get("expression"))
}

// arraycontains_sql
func redshiftArrayContainsSQL(g *Generator, e *exp.Expression) string {
	return g.funcSQL("ARRAY_CONTAINS", e.Get("this"), e.Get("expression"), e.Get("check_null"))
}

// objecttransform_sql
func redshiftObjectTransformSQL(g *Generator, e *exp.Expression) string {
	this := g.sql(e, "this")
	keep := g.expressions(e, exprsOpts{Key: "keep", Flat: true})
	set := g.expressions(e, exprsOpts{Key: "set_", Flat: true})
	keepSQL := ""
	if keep != "" {
		keepSQL = " KEEP " + keep
	}
	setSQL := ""
	if set != "" {
		setSQL = " SET " + set
	}
	return "OBJECT_TRANSFORM(" + this + keepSQL + setSQL + ")"
}

// approxquantile_sql
func redshiftApproxQuantileSQL(g *Generator, e *exp.Expression) string {
	return "APPROXIMATE " + g.sql(exp.New(exp.WithinGroup,
		"this", exp.New(exp.PercentileDisc, "this", e.Get("quantile")),
		"expression", exp.New(exp.Order, "expressions", []any{exp.New(exp.Ordered, "this", e.This())}),
	))
}

// unnest_sql
func redshiftUnnestSQL(g *Generator, e *exp.Expression) string {
	args := e.Expressions()
	numArgs := len(args)

	if numArgs != 1 {
		g.unsupported("Unsupported number of arguments in UNNEST: " + intToStr(numArgs))
		return ""
	}

	if e.FindAncestor(exp.From, exp.Join, exp.Select).Is(exp.Select) {
		g.unsupported("Unsupported UNNEST when not used in FROM/JOIN clauses")
		return ""
	}

	arg := g.sql(seqGetE(args, 0))

	alias := g.expressions(e.GetExpr("alias"), exprsOpts{Key: "columns", Flat: true})
	if alias != "" {
		return arg + " AS " + alias
	}
	return arg
}

// alterset_sql
func redshiftAlterSetSQL(g *Generator, e *exp.Expression) string {
	exprs := g.expressions(e, exprsOpts{Flat: true})
	if exprs != "" {
		exprs = " TABLE PROPERTIES (" + exprs + ")"
	}
	location := g.sql(e, "location")
	if location != "" {
		location = " LOCATION " + location
	}
	fileFormat := g.expressions(e, exprsOpts{Key: "file_format", Flat: true, Sep: " "})
	if fileFormat != "" {
		fileFormat = " FILE FORMAT " + fileFormat
	}

	return "SET" + exprs + location + fileFormat
}

// array_sql
func redshiftArraySQL(g *Generator, e *exp.Expression) string {
	if truthyValue(e.Get("bracket_notation")) {
		return postgresArraySQL(g, e)
	}

	return renameFunc("ARRAY")(g, e)
}

// explode_sql
func redshiftExplodeSQL(g *Generator, e *exp.Expression) string {
	g.unsupported("Unsupported EXPLODE() function")
	return ""
}

// _unix_to_time_sql
func redshiftUnixToTimeSQL(g *Generator, e *exp.Expression) string {
	scale := e.GetExpr("scale")
	this := g.sql(e.This())

	// scale is not None and scale != exp.UnixToTime.SECONDS and scale.is_int
	if scale != nil && !postgresPyEq(scale, dlhNum("0")) && scaleIsInt(scale) {
		this = "(" + this + " / POWER(10, " + intToStr(dlhIntLiteralValue(scale)) + "))"
	}

	return "(TIMESTAMP 'epoch' + " + this + " * INTERVAL '1 SECOND')"
}

func scaleIsInt(e *exp.Expression) bool {
	return e.IsNumber() && !strings.Contains(e.Name(), ".")
}

func intToStr(n int) string {
	return strconv.Itoa(n)
}

func seqGetE(list []*exp.Expression, i int) *exp.Expression {
	if i >= 0 && i < len(list) {
		return list[i]
	}
	return nil
}

func init() {
	RegisterDialectExtending("redshift", "postgres", map[exp.Kind]handler{
		// TRANSFORMS keys removed from the Postgres table (revert to base
		// behavior)
		exp.Pivot:     (*Generator).pivotSQL,
		exp.ParseJSON: (*Generator).parsejsonSQL,
		exp.AnyValue:  (*Generator).anyValueSQL,
		exp.LastDay:   (*Generator).lastdaySQL,
		exp.SHA2:      (*Generator).functionFallbackSQL,
		exp.Getbit:    (*Generator).functionFallbackSQL,
		exp.Round:     (*Generator).functionFallbackSQL,
		exp.TryCast:   redshiftCastSQL("TRY_"),

		// TRANSFORMS
		exp.ArrayConcat: arrayConcatSQL("ARRAY_CONCAT"),
		exp.Concat:      concatToDpipeSQL,
		exp.ConcatWs:    concatWsToDpipeSQL,
		exp.ApproxDistinct: func(g *Generator, e *exp.Expression) string {
			return "APPROXIMATE COUNT(DISTINCT " + g.sql(e, "this") + ")"
		},
		exp.CurrentTimestamp: func(g *Generator, e *exp.Expression) string {
			if truthyValue(e.Get("sysdate")) {
				return "SYSDATE"
			}
			return "GETDATE()"
		},
		exp.CurrentUserId: func(g *Generator, e *exp.Expression) string {
			return "CURRENT_USER_ID"
		},
		exp.DateAdd:  dateDeltaSQL("DATEADD", false),
		exp.DateDiff: dateDeltaSQL("DATEDIFF", false),
		exp.DistKeyProperty: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("DISTKEY", e.This())
		},
		exp.DistStyleProperty: func(g *Generator, e *exp.Expression) string {
			return g.f1NakedProperty(e)
		},
		exp.Explode:                             redshiftExplodeSQL,
		exp.FarmFingerprint:                     renameFunc("FARMFINGERPRINT64"),
		exp.FromBase:                            renameFunc("STRTOL"),
		exp.GeneratedAsIdentityColumnConstraint: generatedAsIdentityColumnConstraintSQL,
		exp.JSONExtract:                         jsonExtractSegments("JSON_EXTRACT_PATH_TEXT", true, ""),
		exp.JSONExtractScalar:                   jsonExtractSegments("JSON_EXTRACT_PATH_TEXT", true, ""),
		exp.GroupConcat:                         renameFunc("LISTAGG"),
		exp.Hex: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("UPPER", g.funcSQL("TO_HEX", g.sql(e, "this")))
		},
		exp.RegexpExtract: renameFunc("REGEXP_SUBSTR"),
		exp.Select: preprocessThen((*Generator).selectSQL,
			transforms.EliminateWindowClause,
			transforms.EliminateDistinctOn,
			transforms.EliminateSemiAndAntiJoins,
			transforms.UnqualifyUnnest,
			transforms.UnnestGenerateDateArrayUsingRecursiveCte,
		),
		exp.SortKeyProperty: func(g *Generator, e *exp.Expression) string {
			compound := ""
			if truthyValue(e.Get("compound")) {
				compound = "COMPOUND "
			}
			return compound + "SORTKEY(" + g.formatArgs(e.GetList("this")...) + ")"
		},
		exp.StartsWith: func(g *Generator, e *exp.Expression) string {
			return g.sql(e.This()) + " LIKE " + g.sql(e.Expr()) + " || '%'"
		},
		exp.StringToArray: renameFunc("SPLIT_TO_ARRAY"),
		exp.TableSample:   noTablesampleSQL,
		exp.TsOrDsAdd:     dateDeltaSQL("DATEADD", false),
		exp.TsOrDsDiff:    dateDeltaSQL("DATEDIFF", false),
		exp.UnixToTime:    redshiftUnixToTimeSQL,
		exp.SHA2Digest: func(g *Generator, e *exp.Expression) string {
			var length any = e.Get("length")
			if !truthyValue(length) {
				length = dlhNum("256")
			}
			return g.funcSQL("SHA2", e.This(), length)
		},

		// Method overrides
		exp.StPoint:         redshiftStPointSQL,
		exp.ArrayContains:   redshiftArrayContainsSQL,
		exp.ObjectTransform: redshiftObjectTransformSQL,
		exp.ApproxQuantile:  redshiftApproxQuantileSQL,
		exp.Unnest:          redshiftUnnestSQL,
		exp.Cast:            redshiftCastSQL(""),
		exp.DataType:        redshiftDatatypeSQL,
		exp.AlterSet:        redshiftAlterSetSQL,
		exp.Array:           redshiftArraySQL,
		exp.IgnoreNulls:     (*Generator).ignoreNullsSQL,
		exp.RespectNulls:    (*Generator).respectNullsSQL,
	}, GenVirtual{})
}
