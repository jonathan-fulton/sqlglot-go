// Port of sqlglot/generators/singlestore.py (SingleStoreGenerator, extending
// MySQLGenerator). Only functions are ported; the class-level data lives in
// the generated settings.

package generator

import (
	"strings"

	"strconv"

	"github.com/jonathan-fulton/sqlglot-go/dialect"
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/timefmt"
)

// VECTOR type aliases (SingleStore dialect-level data; the parser package has
// the forward mapping).
var singlestoreInverseVectorTypeAliases = map[string]string{
	"TINYINT":  "I8",
	"SMALLINT": "I16",
	"INT":      "I32",
	"BIGINT":   "I64",
	"FLOAT":    "F32",
	"DOUBLE":   "F64",
}

// singlestoreMySQLFormatTimeArg mirrors Python's
// self.format_time(e, inverse_time_mapping=MYSQL_INVERSE_TIME_MAPPING, ...):
// a missing format is None (dropped by self.func), not the empty string.
func singlestoreMySQLFormatTimeArg(g *Generator, e *exp.Expression) any {
	if s := timefmt.FormatTime(g.sql(e, "format"), dialect.FlagsFor("mysql").InverseTimeMapping); s != "" {
		return s
	}
	return nil
}

// singlestoreFormatTimeArg mirrors self.format_time(e) used as a func arg.
func singlestoreFormatTimeArg(g *Generator, e *exp.Expression) any {
	if s := g.formatTime(e); s != "" {
		return s
	}
	return nil
}

// CAST_TO_TIME6 (see sqlglot/parsers/singlestore.py cast_to_time6)
func singlestoreCastToTime6(expression *exp.Expression, timeType exp.DType) *exp.Expression {
	return exp.New(exp.Cast,
		"this", expression,
		"to", exp.New(exp.DataType,
			"this", timeType,
			"expressions", []any{exp.New(exp.DataTypeParam, "this", f4LiteralNumber("6"))},
		),
	)
}

// singlestoreTimestampDiffOrDateDiff mirrors the DateDiff/TsOrDsDiff lambdas.
func singlestoreTimestampDiffOrDateDiff(g *Generator, e *exp.Expression) string {
	if e.GetExpr("unit") != nil {
		return timestampdiffSQL(g, e)
	}
	return g.funcSQL("DATEDIFF", e.Get("this"), e.Get("expression"))
}

// singlestoreDateintFormat is self.dialect.DATEINT_FORMAT.
func singlestoreDateintFormat() string {
	return dialect.FlagsFor("singlestore").DateintFormat
}

func init() {
	RegisterDialectExtending("singlestore", "mysql", map[exp.Kind]handler{
		// TRANSFORMS
		exp.TsOrDsToDate: func(g *Generator, e *exp.Expression) string {
			if truthyValue(e.Get("format")) {
				return g.funcSQL("TO_DATE", e.Get("this"), singlestoreFormatTimeArg(g, e))
			}
			return g.funcSQL("DATE", e.Get("this"))
		},
		exp.StrToTime: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TO_TIMESTAMP", e.Get("this"), singlestoreFormatTimeArg(g, e))
		},
		exp.ToChar: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TO_CHAR", e.Get("this"), singlestoreFormatTimeArg(g, e))
		},
		exp.StrToDate: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("STR_TO_DATE", e.Get("this"), singlestoreMySQLFormatTimeArg(g, e))
		},
		exp.TimeToStr: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("DATE_FORMAT", e.Get("this"), singlestoreMySQLFormatTimeArg(g, e))
		},
		exp.Date: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "zone", "expressions")
			return renameFunc("DATE")(g, e)
		},
		exp.Cast: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "format", "action", "default")
			return g.sql(e, "this") + " :> " + g.sql(e, "to")
		},
		exp.TryCast: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "format", "action", "default")
			return g.sql(e, "this") + " !:> " + g.sql(e, "to")
		},
		exp.CastToStrType: func(g *Generator, e *exp.Expression) string {
			to := strings.ToUpper(e.GetExpr("to").Name())
			return g.sql(exp.NewCast(e.This(), exp.New(exp.DataType, "this", exp.DType(to))))
		},
		exp.StrToUnix: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "format")
			return renameFunc("UNIX_TIMESTAMP")(g, e)
		},
		exp.TimeToUnix:    renameFunc("UNIX_TIMESTAMP"),
		exp.TimeStrToUnix: renameFunc("UNIX_TIMESTAMP"),
		exp.UnixSeconds:   renameFunc("UNIX_TIMESTAMP"),
		exp.UnixToStr: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("FROM_UNIXTIME", e.Get("this"), singlestoreMySQLFormatTimeArg(g, e))
		},
		exp.UnixToTime: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "scale", "zone", "hours", "minutes")
			return g.funcSQL("FROM_UNIXTIME", e.Get("this"), singlestoreMySQLFormatTimeArg(g, e))
		},
		exp.UnixToTimeStr: func(g *Generator, e *exp.Expression) string {
			return "FROM_UNIXTIME(" + g.sql(e, "this") + ") :> TEXT"
		},
		exp.DateBin: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "unit", "zone")
			return g.funcSQL("TIME_BUCKET", e.Get("this"), e.Get("expression"), e.Get("origin"))
		},
		exp.TimeStrToDate: func(g *Generator, e *exp.Expression) string {
			return g.sql(dlhCastType(e.This(), exp.DTypeDATE, f3BaseTypeMapping, true))
		},
		exp.FromTimeZone: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("CONVERT_TZ", e.Get("this"), e.Get("zone"), "'UTC'")
		},
		exp.DiToDate: func(g *Generator, e *exp.Expression) string {
			return "STR_TO_DATE(" + g.sql(e, "this") + ", " + singlestoreDateintFormat() + ")"
		},
		exp.DateToDi: func(g *Generator, e *exp.Expression) string {
			return "(DATE_FORMAT(" + g.sql(e, "this") + ", " + singlestoreDateintFormat() + ") :> INT)"
		},
		exp.TsOrDiToDi: func(g *Generator, e *exp.Expression) string {
			return "(DATE_FORMAT(" + g.sql(e, "this") + ", " + singlestoreDateintFormat() + ") :> INT)"
		},
		exp.Time: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "zone")
			return g.sql(e, "this") + " :> TIME"
		},
		exp.DatetimeAdd: mysqlRemoveTsOrDsToDate(mysqlDateAddSQL("ADD")),
		exp.DatetimeTrunc: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "zone")
			return timestamptruncSQL("DATE_TRUNC", false)(g, e)
		},
		exp.DatetimeSub:  dateAddIntervalSQL("DATE", "SUB"),
		exp.DatetimeDiff: timestampdiffSQL,
		exp.DateTrunc: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "zone")
			return timestamptruncSQL("DATE_TRUNC", false)(g, e)
		},
		exp.DateDiff: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "zone")
			return singlestoreTimestampDiffOrDateDiff(g, e)
		},
		exp.TsOrDsDiff: singlestoreTimestampDiffOrDateDiff,
		exp.TimestampTrunc: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "zone")
			return timestamptruncSQL("DATE_TRUNC", false)(g, e)
		},
		exp.CurrentDatetime: func(g *Generator, e *exp.Expression) string {
			return g.sql(singlestoreCastToTime6(
				exp.New(exp.CurrentTimestamp, "this", f4LiteralNumber("6")),
				exp.DTypeDATETIME,
			))
		},
		exp.JSONExtract: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "only_json_types", "expressions", "variant_extract",
				"json_query", "option", "quote", "on_condition", "requires_json")
			return jsonExtractSegments("JSON_EXTRACT_JSON", true, "")(g, e)
		},
		exp.JSONBExtract: jsonExtractSegments("BSON_EXTRACT_BSON", true, ""),
		exp.JSONPathKey:  jsonPathKeyOnlyName,
		exp.JSONPathSubscript: func(g *Generator, e *exp.Expression) string {
			return g.jsonPathPart(e.Get("this"))
		},
		exp.JSONPathRoot: func(g *Generator, e *exp.Expression) string {
			return ""
		},
		exp.JSONFormat: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "options", "is_json")
			return renameFunc("JSON_PRETTY")(g, e)
		},
		exp.JSONArrayAgg: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "null_handling", "return_type", "strict")
			return g.funcSQLOpts("JSON_AGG", "(", g.sql(e, "order")+")", true, e.Get("this"))
		},
		exp.JSONArray: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "null_handling", "return_type", "strict")
			return renameFunc("JSON_BUILD_ARRAY")(g, e)
		},
		exp.JSONBExists: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("BSON_MATCH_ANY_EXISTS", e.Get("this"), e.Get("path"))
		},
		exp.JSONExists: func(g *Generator, e *exp.Expression) string {
			if truthyValue(e.Get("from_dcolonqmark")) {
				return g.sql(e.This()) + "::?" + g.sql(e.Get("path"))
			}
			return g.funcSQL("JSON_MATCH_ANY_EXISTS", e.Get("this"), e.Get("path"))
		},
		exp.JSONObject: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "null_handling", "unique_keys", "return_type", "encoding")
			return renameFunc("JSON_BUILD_OBJECT")(g, e)
		},
		exp.DayOfWeekIso: func(g *Generator, e *exp.Expression) string {
			return "((" + g.funcSQL("DAYOFWEEK", e.Get("this")) + " % 7) + 1)"
		},
		exp.DayOfMonth:     renameFunc("DAY"),
		exp.Hll:            renameFunc("APPROX_COUNT_DISTINCT"),
		exp.ApproxDistinct: renameFunc("APPROX_COUNT_DISTINCT"),
		exp.CountIf:        countIfToSum,
		exp.LogicalOr: func(g *Generator, e *exp.Expression) string {
			return "MAX(ABS(" + g.sql(e, "this") + "))"
		},
		exp.LogicalAnd: func(g *Generator, e *exp.Expression) string {
			return "MIN(ABS(" + g.sql(e, "this") + "))"
		},
		exp.ApproxQuantile: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "accuracy", "weight")
			return g.funcSQL("APPROX_PERCENTILE", e.Get("this"), e.Get("quantile"), e.Get("error_tolerance"))
		},
		exp.Variance:    renameFunc("VAR_SAMP"),
		exp.VariancePop: renameFunc("VAR_POP"),
		exp.Xor:         boolXorSQL,
		exp.Cbrt: func(g *Generator, e *exp.Expression) string {
			return g.sql(exp.New(exp.Pow,
				"this", e.Get("this"),
				"expression", f4Binop(exp.Div, f4LiteralNumber("1"), f4LiteralNumber("3")),
			))
		},
		exp.RegexpLike: func(g *Generator, e *exp.Expression) string {
			return g.binary(e, "RLIKE")
		},
		exp.Repeat: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("LPAD",
				f4LiteralString(""),
				exp.New(exp.Mul,
					"this", g.funcSQL("LENGTH", e.Get("this")),
					"expression", e.Get("times"),
				),
				e.Get("this"),
			)
		},
		exp.IsAscii: func(g *Generator, e *exp.Expression) string {
			return "(" + g.sql(e, "this") + " RLIKE '^[\x00-\x7f]*$')"
		},
		exp.MD5Digest: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("UNHEX", g.funcSQL("MD5", e.Get("this")))
		},
		exp.Contains: renameFunc("INSTR"),
		exp.RegexpExtractAll: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "position", "occurrence", "group")
			return g.funcSQL("REGEXP_MATCH", e.Get("this"), e.Get("expression"), e.Get("parameters"))
		},
		exp.RegexpExtract: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "group")
			return g.funcSQL("REGEXP_SUBSTR", e.Get("this"), e.Get("expression"),
				e.Get("position"), e.Get("occurrence"), e.Get("parameters"))
		},
		exp.StartsWith: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("REGEXP_INSTR", e.Get("this"),
				g.funcSQL("CONCAT", f4LiteralString("^"), e.Get("expression")))
		},
		exp.FromBase: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("CONV", e.Get("this"), e.Get("expression"), f4LiteralNumber("10"))
		},
		exp.RegexpILike: func(g *Generator, e *exp.Expression) string {
			return g.binary(exp.New(exp.RegexpLike,
				"this", exp.New(exp.Lower, "this", e.Get("this")),
				"expression", exp.New(exp.Lower, "this", e.Get("expression")),
			), "RLIKE")
		},
		exp.Stuff: func(g *Generator, e *exp.Expression) string {
			start := e.GetExpr("start")
			length := e.GetExpr("length")
			return g.funcSQL("CONCAT",
				g.funcSQL("SUBSTRING", e.Get("this"), f4LiteralNumber("1"),
					f4Binop(exp.Sub, start, f4LiteralNumber("1"))),
				e.Get("expression"),
				g.funcSQL("SUBSTRING", e.Get("this"), f4Binop(exp.Add, start, length)),
			)
		},
		exp.National: func(g *Generator, e *exp.Expression) string {
			return g.nationalSQLPrefix(e, "")
		},
		exp.Reduce: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "finish")
			return g.funcSQL("REDUCE", e.Get("initial"), e.Get("this"), e.Get("merge"))
		},
		exp.MatchAgainst: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "modifier")
			return g.matchagainstSQL(e)
		},
		exp.Show: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "history", "terse", "offset", "starts_with", "limit",
				"from_", "scope", "scope_kind", "mutex", "query", "channel", "log",
				"types", "privileges")
			return mysqlShowSQL(g, e)
		},
		exp.Describe: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "style", "kind", "expressions", "partition", "format")
			return g.describeSQL(e)
		},

		// Method overrides
		exp.JSONExtractScalar:        singlestoreJSONExtractScalarSQL,
		exp.JSONBExtractScalar:       singlestoreJSONBExtractScalarSQL,
		exp.JSONExtractArray:         singlestoreJSONExtractArraySQL,
		exp.JSONValue:                singlestoreJSONValueSQL,
		exp.All:                      singlestoreAllSQL,
		exp.JSONArrayContains:        singlestoreJSONArrayContainsSQL,
		exp.DataType:                 singlestoreDatatypeSQL,
		exp.Collate:                  singlestoreCollateSQL,
		exp.CurrentDate:              singlestoreCurrentDateSQL,
		exp.CurrentTime:              singlestoreCurrentTimeSQL,
		exp.CurrentTimestamp:         singlestoreCurrentTimestampSQL,
		exp.StandardHash:             singlestoreStandardHashSQL,
		exp.TruncateTable:            singlestoreTruncateTableSQL,
		exp.RenameColumn:             singlestoreRenameColumnSQL,
		exp.AlterColumn:              singlestoreAlterColumnSQL,
		exp.ComputedColumnConstraint: singlestoreComputedColumnConstraintSQL,
	}, GenVirtual{
		// _unicode_substitute
		UnicodeSubstituteFunc: func(hexDigits string) string {
			n, err := strconv.ParseInt(hexDigits, 16, 32)
			if err != nil {
				return ""
			}
			return string(rune(n))
		},
	})
}

// jsonextractscalar_sql
func singlestoreJSONExtractScalarSQL(g *Generator, e *exp.Expression) string {
	jsonType := strings.ToUpper(e.Text("json_type"))
	funcName := "JSON_EXTRACT_JSON"
	if jsonType != "" {
		funcName = "JSON_EXTRACT_" + jsonType
	}
	return jsonExtractSegments(funcName, true, "")(g, e)
}

// jsonbextractscalar_sql
func singlestoreJSONBExtractScalarSQL(g *Generator, e *exp.Expression) string {
	jsonType := strings.ToUpper(e.Text("json_type"))
	funcName := "BSON_EXTRACT_BSON"
	if jsonType != "" {
		funcName = "BSON_EXTRACT_" + jsonType
	}
	return jsonExtractSegments(funcName, true, "")(g, e)
}

// jsonextractarray_sql
func singlestoreJSONExtractArraySQL(g *Generator, e *exp.Expression) string {
	g.unsupported("Arrays are not supported in SingleStore")
	return g.functionFallbackSQL(e)
}

// jsonvalue_sql
func singlestoreJSONValueSQL(g *Generator, e *exp.Expression) string {
	if truthyValue(e.Get("on_condition")) {
		g.unsupported("JSON_VALUE does not support on_condition")
	}
	res := exp.New(exp.JSONExtractScalar,
		"this", e.Get("this"),
		"expression", e.Get("path"),
		"json_type", "STRING",
	)

	if returning := e.GetExpr("returning"); returning != nil {
		res = exp.New(exp.Cast, "this", res, "to", returning)
	}

	return g.sql(res)
}

// all_sql
func singlestoreAllSQL(g *Generator, e *exp.Expression) string {
	g.unsupported("ALL subquery predicate is not supported in SingleStore")
	return g.allSQL(e)
}

// jsonarraycontains_sql
func singlestoreJSONArrayContainsSQL(g *Generator, e *exp.Expression) string {
	jsonType := strings.ToUpper(e.Text("json_type"))

	if jsonType != "" {
		return g.funcSQL("JSON_ARRAY_CONTAINS_"+jsonType, e.Get("expression"), e.Get("this"))
	}

	return g.funcSQL("JSON_ARRAY_CONTAINS_JSON",
		e.Get("expression"),
		g.funcSQL("TO_JSON", e.Get("this")),
	)
}

// singlestoreIsType mirrors expression.is_type(dtype) for DataType nodes.
func singlestoreIsType(e *exp.Expression, dtypes ...exp.DType) bool {
	dt, ok := e.Get("this").(exp.DType)
	if !ok {
		return false
	}
	for _, d := range dtypes {
		if dt == d {
			return true
		}
	}
	return false
}

// datatype_sql
func singlestoreDatatypeSQL(g *Generator, e *exp.Expression) string {
	for _, argName := range []string{"kind", "values"} {
		if truthyValue(e.Get(argName)) {
			g.unsupported("DATATYPE does not support " + argName)
		}
	}
	if truthyValue(e.Get("nested")) && !singlestoreIsType(e, exp.DTypeSTRUCT) {
		if dt, ok := e.Get("this").(exp.DType); ok {
			g.unsupported("Argument 'nested' is not supported for representation of '" +
				string(dt) + "' in SingleStore")
		}
	}

	if singlestoreIsType(e, exp.DTypeVARBINARY) && len(e.GetList("expressions")) == 0 {
		// `VARBINARY` must always have a size - if it doesn't, we always
		// generate `BLOB`
		return "BLOB"
	}
	if singlestoreIsType(e, exp.DTypeDECIMAL32, exp.DTypeDECIMAL64, exp.DTypeDECIMAL128, exp.DTypeDECIMAL256) {
		scale := g.expressions(e, exprsOpts{Flat: true})

		var precision string
		switch {
		case singlestoreIsType(e, exp.DTypeDECIMAL32):
			precision = "9"
		case singlestoreIsType(e, exp.DTypeDECIMAL64):
			precision = "18"
		case singlestoreIsType(e, exp.DTypeDECIMAL128):
			precision = "38"
		default:
			// 65 is a maximum precision supported in SingleStore
			precision = "65"
		}
		if scale != "" {
			return "DECIMAL(" + precision + ", " + scale + ")"
		}
		return "DECIMAL(" + precision + ")"
	}
	if singlestoreIsType(e, exp.DTypeVECTOR) {
		expressions := e.Expressions()
		if len(expressions) == 2 {
			typeName := g.sql(expressions[0])
			if alias, ok := singlestoreInverseVectorTypeAliases[typeName]; ok {
				typeName = alias
			}

			return "VECTOR(" + g.sql(expressions[1]) + ", " + typeName + ")"
		}
	}

	// TYPE_PARAM_SETTINGS = {TIMESTAMP_MS: ((6,), ())}
	if !truthyValue(e.Get("nested")) && singlestoreIsType(e, exp.DTypeTIMESTAMP_MS) {
		e = g.datatypeParamBoundLimiter(e, exp.DTypeTIMESTAMP_MS, []int{6}, nil)
	}

	return mysqlDatatypeSQL(g, e)
}

// collate_sql — SingleStore does not support setting a collation for column
// in the SELECT query, so we cast column to a LONGTEXT type with specific
// collation.
func singlestoreCollateSQL(g *Generator, e *exp.Expression) string {
	return g.binary(e, ":> LONGTEXT COLLATE")
}

// currentdate_sql
func singlestoreCurrentDateSQL(g *Generator, e *exp.Expression) string {
	timezone := e.This()
	if timezone != nil {
		if timezone.IsExactly(exp.Literal) && strings.ToLower(timezone.Name()) == "utc" {
			return g.funcSQL("UTC_DATE")
		}
		g.unsupported("CurrentDate with timezone is not supported in SingleStore")
	}

	return g.funcSQL("CURRENT_DATE")
}

// currenttime_sql
func singlestoreCurrentTimeSQL(g *Generator, e *exp.Expression) string {
	arg := e.This()
	if arg != nil {
		if arg.IsExactly(exp.Literal) && strings.ToLower(arg.Name()) == "utc" {
			return g.funcSQL("UTC_TIME")
		}
		if arg.IsExactly(exp.Literal) && !arg.IsString() {
			return g.funcSQL("CURRENT_TIME", arg)
		}
		g.unsupported("CurrentTime with timezone is not supported in SingleStore")
	}

	return g.funcSQL("CURRENT_TIME")
}

// currenttimestamp_sql
func singlestoreCurrentTimestampSQL(g *Generator, e *exp.Expression) string {
	arg := e.This()
	if arg != nil {
		if arg.IsExactly(exp.Literal) && strings.ToLower(arg.Name()) == "utc" {
			return g.funcSQL("UTC_TIMESTAMP")
		}
		if arg.IsExactly(exp.Literal) && !arg.IsString() {
			return g.funcSQL("CURRENT_TIMESTAMP", arg)
		}
		g.unsupported("CurrentTimestamp with timezone is not supported in SingleStore")
	}

	return g.funcSQL("CURRENT_TIMESTAMP")
}

// standardhash_sql
func singlestoreStandardHashSQL(g *Generator, e *exp.Expression) string {
	hashFunction := e.Expr()
	if hashFunction == nil {
		return g.funcSQL("SHA", e.Get("this"))
	}
	if hashFunction.IsExactly(exp.Literal) {
		switch strings.ToLower(hashFunction.Name()) {
		case "sha":
			return g.funcSQL("SHA", e.Get("this"))
		case "md5":
			return g.funcSQL("MD5", e.Get("this"))
		}

		g.unsupported(hashFunction.Name() + " hash method is not supported in SingleStore")
		return g.funcSQL("SHA", e.Get("this"))
	}

	g.unsupported("STANDARD_HASH function is not supported in SingleStore")
	return g.funcSQL("SHA", e.Get("this"))
}

// truncatetable_sql
func singlestoreTruncateTableSQL(g *Generator, e *exp.Expression) string {
	for _, argName := range []string{"is_database", "exists", "cluster", "identity", "option", "partition"} {
		if truthyValue(e.Get(argName)) {
			g.unsupported("TRUNCATE TABLE does not support " + argName)
		}
	}
	var statements []string
	for _, table := range e.Expressions() {
		statements = append(statements, "TRUNCATE "+g.sql(table))
	}

	return strings.Join(statements, "; ")
}

// renamecolumn_sql
func singlestoreRenameColumnSQL(g *Generator, e *exp.Expression) string {
	if truthyValue(e.Get("exists")) {
		g.unsupported("RENAME COLUMN does not support exists")
	}
	oldColumn := g.sql(e, "this")
	newColumn := g.sql(e, "to")
	return "CHANGE " + oldColumn + " " + newColumn
}

// altercolumn_sql
func singlestoreAlterColumnSQL(g *Generator, e *exp.Expression) string {
	for _, argName := range []string{"drop", "comment", "allow_null", "visible", "using"} {
		if truthyValue(e.Get(argName)) {
			g.unsupported("ALTER COLUMN does not support " + argName)
		}
	}
	alter := mysqlAlterColumnSQL(g, e) // super()

	collate := g.sql(e, "collate")
	if collate != "" {
		collate = " COLLATE " + collate
	}
	return alter + collate
}

// computedcolumnconstraint_sql
func singlestoreComputedColumnConstraintSQL(g *Generator, e *exp.Expression) string {
	this := g.sql(e, "this")
	notNull := ""
	if truthyValue(e.Get("not_null")) {
		notNull = " NOT NULL"
	}
	dataType := g.sql(e, "data_type")
	if dataType == "" {
		dataType = "AUTO"
	}
	return "AS " + this + " PERSISTED " + dataType + notNull
}
