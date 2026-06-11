// Port of sqlglot/generators/mysql.py (MySQLGenerator). Only functions are
// ported; the base class-level data lives in the generated settings, and the
// MySQL-only data attributes used by the ported methods are declared here.

package generator

import (
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/transforms"
)

// _date_trunc_sql
func mysqlDateTruncSQL(g *Generator, e *exp.Expression) string {
	expr := g.sql(e, "this")
	unit := strings.ToUpper(e.Text("unit"))

	var concat, dateFormat string
	switch unit {
	case "WEEK":
		concat = "CONCAT(YEAR(" + expr + "), ' ', WEEK(" + expr + ", 1), ' 1')"
		dateFormat = "%Y %u %w"
	case "MONTH":
		concat = "CONCAT(YEAR(" + expr + "), ' ', MONTH(" + expr + "), ' 1')"
		dateFormat = "%Y %c %e"
	case "QUARTER":
		concat = "CONCAT(YEAR(" + expr + "), ' ', QUARTER(" + expr + ") * 3 - 2, ' 1')"
		dateFormat = "%Y %c %e"
	case "YEAR":
		concat = "CONCAT(YEAR(" + expr + "), ' 1 1')"
		dateFormat = "%Y %c %e"
	default:
		if unit != "DAY" {
			g.unsupported("Unexpected interval unit: " + unit)
		}
		return g.funcSQL("DATE", expr)
	}

	return g.funcSQL("STR_TO_DATE", concat, "'"+dateFormat+"'")
}

// mysqlFormatTimeArg mirrors Python self.format_time(e) used as a func arg:
// a missing format is None (dropped by self.func), not the empty string.
func mysqlFormatTimeArg(g *Generator, e *exp.Expression) any {
	if s := g.formatTime(e); s != "" {
		return s
	}
	return nil
}

// _str_to_date_sql
func mysqlStrToDateSQL(g *Generator, e *exp.Expression) string {
	return g.funcSQL("STR_TO_DATE", e.Get("this"), mysqlFormatTimeArg(g, e))
}

// _unix_to_time_sql
func mysqlUnixToTimeSQL(g *Generator, e *exp.Expression) string {
	scale := e.GetExpr("scale")
	timestamp := e.This()

	// scale in (None, exp.UnixToTime.SECONDS)
	if scale == nil || (scale.IsExactly(exp.Literal) && !scale.IsString() && scale.Name() == "0") {
		return g.funcSQL("FROM_UNIXTIME", timestamp, mysqlFormatTimeArg(g, e))
	}

	return g.funcSQL("FROM_UNIXTIME",
		exp.New(exp.Div,
			"this", timestamp,
			"expression", exp.New(exp.Pow, "this", dlhNum("10"), "expression", scale),
		),
		mysqlFormatTimeArg(g, e),
	)
}

// date_add_sql
func mysqlDateAddSQL(kind string) handler {
	return func(g *Generator, e *exp.Expression) string {
		return g.funcSQL("DATE_"+kind,
			e.Get("this"),
			exp.New(exp.Interval, "this", e.Expr(), "unit", unitToVar(e, "DAY")),
		)
	}
}

// _MAKE_INTERVAL_UNIT_ALIASES
var mysqlMakeIntervalUnitAliases = map[string]string{
	"years":   "year",
	"months":  "month",
	"weeks":   "week",
	"days":    "day",
	"hours":   "hour",
	"minutes": "minute",
	"mins":    "minute",
	"seconds": "second",
	"secs":    "second",
}

// _ts_or_ds_to_date_sql
func mysqlTsOrDsToDateSQL(g *Generator, e *exp.Expression) string {
	if truthyValue(e.Get("format")) {
		return mysqlStrToDateSQL(g, e)
	}
	return g.funcSQL("DATE", e.Get("this"))
}

// _remove_ts_or_ds_to_date(to_sql=None, args=("this",))
func mysqlRemoveTsOrDsToDate(toSQL handler, args ...string) handler {
	if len(args) == 0 {
		args = []string{"this"}
	}
	return func(g *Generator, e *exp.Expression) string {
		for _, argKey := range args {
			arg := e.GetExpr(argKey)
			if arg.Is(exp.TsOrDsToDate, exp.TsOrDsToTimestamp) && !truthyValue(arg.Get("format")) {
				e.Set(argKey, arg.This())
			}
		}

		if toSQL != nil {
			return toSQL(g, e)
		}
		return g.functionFallbackSQL(e)
	}
}

// MySQL-only generator data attributes (not part of the base Settings).

// UNSIGNED_TYPE_MAPPING
var mysqlUnsignedTypeMapping = map[exp.DType]string{
	exp.DTypeUBIGINT:    "BIGINT",
	exp.DTypeUINT:       "INT",
	exp.DTypeUMEDIUMINT: "MEDIUMINT",
	exp.DTypeUSMALLINT:  "SMALLINT",
	exp.DTypeUTINYINT:   "TINYINT",
	exp.DTypeUDECIMAL:   "DECIMAL",
	exp.DTypeUDOUBLE:    "DOUBLE",
}

// CAST_MAPPING — MySQL doesn't support many datatypes in cast.
// https://dev.mysql.com/doc/refman/8.0/en/cast-functions.html#function_cast
var mysqlCastMapping = map[exp.DType]string{
	exp.DTypeLONGTEXT:   "CHAR",
	exp.DTypeLONGBLOB:   "CHAR",
	exp.DTypeMEDIUMBLOB: "CHAR",
	exp.DTypeMEDIUMTEXT: "CHAR",
	exp.DTypeTEXT:       "CHAR",
	exp.DTypeTINYBLOB:   "CHAR",
	exp.DTypeTINYTEXT:   "CHAR",
	exp.DTypeVARCHAR:    "CHAR",
	exp.DTypeBIGINT:     "SIGNED",
	exp.DTypeBOOLEAN:    "SIGNED",
	exp.DTypeINT:        "SIGNED",
	exp.DTypeSMALLINT:   "SIGNED",
	exp.DTypeTINYINT:    "SIGNED",
	exp.DTypeMEDIUMINT:  "SIGNED",
	exp.DTypeUBIGINT:    "UNSIGNED",
}

// TIMESTAMP_FUNC_TYPES
var mysqlTimestampFuncTypes = map[exp.DType]bool{
	exp.DTypeTIMESTAMPTZ:  true,
	exp.DTypeTIMESTAMPLTZ: true,
}

// VARCHAR_REQUIRES_SIZE (MySQLGenerator class attribute)
const mysqlVarcharRequiresSize = true

// SQL_SECURITY_VIEW_LOCATION
const mysqlSQLSecurityViewLocation = "POST_CREATE"

// mysqlApplyTransforms mirrors transforms.preprocess's transform loop: an
// UnsupportedError raised mid-chain is routed to unsupported() and the last
// successfully transformed expression is kept.
func mysqlApplyTransforms(g *Generator, e *exp.Expression, fns ...transforms.Transform) (out *exp.Expression) {
	out = e
	defer func() {
		if r := recover(); r != nil {
			if uerr, ok := r.(*transforms.UnsupportedError); ok {
				g.unsupported(uerr.Message)
				return
			}
			panic(r)
		}
	}()
	for _, fn := range fns {
		out = fn(out)
	}
	return out
}

func init() {
	RegisterDialect("mysql", map[exp.Kind]handler{
		// TRANSFORMS
		exp.ArrayAgg:      renameFunc("GROUP_CONCAT"),
		exp.BitwiseAndAgg: renameFunc("BIT_AND"),
		exp.BitwiseOrAgg:  renameFunc("BIT_OR"),
		exp.BitwiseXorAgg: renameFunc("BIT_XOR"),
		exp.BitwiseCount:  renameFunc("BIT_COUNT"),
		// lambda self, e: self.chr_sql(e, "CHAR")
		exp.Chr: func(g *Generator, e *exp.Expression) string {
			this := g.expressions(e, exprsOpts{})
			charset := g.sql(e, "charset")
			using := ""
			if charset != "" {
				using = " USING " + charset
			}
			return g.funcSQL("CHAR", this+using)
		},
		exp.CurrentDate:    noParenCurrentDateSQL,
		exp.CurrentVersion: renameFunc("VERSION"),
		exp.DateDiff: mysqlRemoveTsOrDsToDate(func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("DATEDIFF", e.Get("this"), e.Get("expression"))
		}, "this", "expression"),
		exp.DateAdd:       mysqlRemoveTsOrDsToDate(mysqlDateAddSQL("ADD")),
		exp.DateStrToDate: datestrtodateSQL,
		exp.DateSub:       mysqlRemoveTsOrDsToDate(mysqlDateAddSQL("SUB")),
		exp.DateTrunc:     mysqlDateTruncSQL,
		exp.Day:           mysqlRemoveTsOrDsToDate(nil),
		exp.DayOfMonth:    mysqlRemoveTsOrDsToDate(renameFunc("DAYOFMONTH")),
		exp.DayOfWeek:     mysqlRemoveTsOrDsToDate(renameFunc("DAYOFWEEK")),
		exp.DayOfYear:     mysqlRemoveTsOrDsToDate(renameFunc("DAYOFYEAR")),
		exp.GroupConcat: func(g *Generator, e *exp.Expression) string {
			separator := g.sql(e, "separator")
			if separator == "" {
				separator = "','"
			}
			return "GROUP_CONCAT(" + g.sql(e, "this") + " SEPARATOR " + separator + ")"
		},
		exp.ILike:             noILikeSQL,
		exp.JSONExtractScalar: arrowJSONExtractSQL,
		exp.Length:            lengthOrCharLengthSQL,
		exp.LogicalOr:         renameFunc("MAX"),
		exp.LogicalAnd:        renameFunc("MIN"),
		exp.Max:               maxOrGreatest,
		exp.Min:               minOrLeast,
		exp.Month:             mysqlRemoveTsOrDsToDate(nil),
		exp.NullSafeEQ: func(g *Generator, e *exp.Expression) string {
			return g.binary(e, "<=>")
		},
		exp.NullSafeNEQ: func(g *Generator, e *exp.Expression) string {
			return "NOT " + g.binary(e, "<=>")
		},
		exp.NumberToStr: renameFunc("FORMAT"),
		exp.Pivot:       noPivotSQL,
		exp.Select: func(g *Generator, e *exp.Expression) string {
			e = mysqlApplyTransforms(g, e,
				transforms.EliminateDistinctOn,
				transforms.EliminateSemiAndAntiJoins,
				transforms.EliminateQualify,
				transforms.EliminateFullOuterJoin,
				transforms.UnnestGenerateDateArrayUsingRecursiveCte,
			)
			return g.selectSQL(e)
		},
		exp.StrPosition: func(g *Generator, e *exp.Expression) string {
			return strpositionSQL(g, e, "LOCATE", true, false, true)
		},
		exp.StrToDate: mysqlStrToDateSQL,
		exp.StrToTime: mysqlStrToDateSQL,
		exp.Stuff:     renameFunc("INSERT"),
		exp.SessionUser: func(g *Generator, e *exp.Expression) string {
			return "SESSION_USER()"
		},
		exp.TableSample:   noTablesampleSQL,
		exp.TimeFromParts: renameFunc("MAKETIME"),
		exp.TimestampAdd:  dateAddIntervalSQL("DATE", "ADD"),
		exp.TimestampDiff: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TIMESTAMPDIFF", unitToVar(e, "DAY"), e.Get("expression"), e.Get("this"))
		},
		exp.TimestampSub:  dateAddIntervalSQL("DATE", "SUB"),
		exp.TimeStrToUnix: renameFunc("UNIX_TIMESTAMP"),
		exp.TimeStrToTime: func(g *Generator, e *exp.Expression) string {
			return timestrtotimeSQL(g, e, !truthyValue(e.Get("zone")))
		},
		exp.TimeToStr: mysqlRemoveTsOrDsToDate(func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("DATE_FORMAT", e.Get("this"), mysqlFormatTimeArg(g, e))
		}),
		exp.Trim: func(g *Generator, e *exp.Expression) string {
			return trimSQLDlh(g, e, "")
		},
		exp.Trunc:     renameFunc("TRUNCATE"),
		exp.TryCast:   mysqlCastSQL, // no_trycast_sql resolves to MySQL's cast_sql
		exp.TsOrDsAdd: mysqlDateAddSQL("ADD"),
		exp.TsOrDsDiff: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("DATEDIFF", e.Get("this"), e.Get("expression"))
		},
		exp.TsOrDsToDate: mysqlTsOrDsToDateSQL,
		exp.Unicode: func(g *Generator, e *exp.Expression) string {
			return "ORD(CONVERT(" + g.sql(e.This()) + " USING utf32))"
		},
		exp.UnixToTime:   mysqlUnixToTimeSQL,
		exp.Week:         mysqlRemoveTsOrDsToDate(nil),
		exp.WeekOfYear:   mysqlRemoveTsOrDsToDate(renameFunc("WEEKOFYEAR")),
		exp.Year:         mysqlRemoveTsOrDsToDate(nil),
		exp.UtcTimestamp: renameFunc("UTC_TIMESTAMP"),
		exp.UtcTime:      renameFunc("UTC_TIME"),

		// Method overrides
		exp.MakeInterval:             mysqlMakeIntervalSQL,
		exp.ComputedColumnConstraint: mysqlComputedColumnConstraintSQL,
		exp.Array:                    mysqlArraySQL,
		exp.ArrayContainsAll:         mysqlArrayContainsAllSQL,
		exp.DPipe:                    mysqlDPipeSQL,
		exp.Extract:                  mysqlExtractSQL,
		exp.DataType:                 mysqlDatatypeSQL,
		exp.JSONArrayContains:        mysqlJSONArrayContainsSQL,
		exp.Cast:                     mysqlCastSQL,
		exp.Show:                     mysqlShowSQL,
		exp.AlterRename:              mysqlAlterRenameSQL,
		exp.AlterColumn:              mysqlAlterColumnSQL,
		exp.TimestampTrunc:           mysqlTimestampTruncSQL,
		exp.ConvertTimezone:          mysqlConvertTimezoneSQL,
		exp.AtTimeZone:               mysqlAtTimeZoneSQL,
		exp.IsAscii:                  mysqlIsAsciiSQL,
		exp.IgnoreNulls:              mysqlIgnoreNullsSQL,
		exp.CurrentSchema:            mysqlCurrentSchemaSQL,
		exp.Partition:                mysqlPartitionSQL,
		exp.PartitionByRangeProperty: mysqlPartitionByRangePropertySQL,
		exp.PartitionByListProperty:  mysqlPartitionByListPropertySQL,
		exp.PartitionList:            mysqlPartitionListSQL,
		exp.PartitionRange:           mysqlPartitionRangeSQL,
	}, GenVirtual{
		LocateProperties: mysqlLocateProperties,
	})
}

// makeinterval_sql
func mysqlMakeIntervalSQL(g *Generator, e *exp.Expression) string {
	var intervals []*exp.Expression
	for _, argKey := range e.ArgKeys() {
		value, _ := e.Get(argKey).(*exp.Expression)
		if value == nil {
			continue
		}

		unitName := argKey
		if value.Is(exp.Kwarg) {
			lower := strings.ToLower(value.This().Name())
			if alias, ok := mysqlMakeIntervalUnitAliases[lower]; ok {
				unitName = alias
			} else {
				unitName = lower
			}
			value = value.Expr()
		}

		intervals = append(intervals, exp.New(exp.Interval,
			"this", value.Copy(),
			"unit", exp.NewVar(strings.ToUpper(unitName)),
		))
	}

	if len(intervals) == 0 {
		return g.functionFallbackSQL(e)
	}

	parent := e.Parent()
	sep := " + "
	if parent.Is(exp.Sub) && parent.Expr() == e {
		sep = " - "
	}

	parts := make([]string, len(intervals))
	for i, interval := range intervals {
		parts[i] = g.sql(interval)
	}
	return strings.Join(parts, sep)
}

// locate_properties
func mysqlLocateProperties(g *Generator, properties *exp.Expression) map[string][]*exp.Expression {
	locations := g.locatePropertiesBase(properties)

	// MySQL puts SQL SECURITY before VIEW but after the schema for functions/procedures
	create := properties.Parent()
	if create.Is(exp.Create) && strings.ToUpper(create.Text("kind")) == "VIEW" {
		postSchema := locations["POST_SCHEMA"]
		for i, prop := range postSchema {
			if prop.Is(exp.SqlSecurityProperty) {
				locations["POST_SCHEMA"] = append(postSchema[:i], postSchema[i+1:]...)
				locations[mysqlSQLSecurityViewLocation] = append(locations[mysqlSQLSecurityViewLocation], prop)
				break
			}
		}
	}

	return locations
}

// computedcolumnconstraint_sql
func mysqlComputedColumnConstraintSQL(g *Generator, e *exp.Expression) string {
	persisted := "VIRTUAL"
	if truthyValue(e.Get("persisted")) {
		persisted = "STORED"
	}
	return "GENERATED ALWAYS AS (" + g.sql(e.This().Unnest()) + ") " + persisted
}

// array_sql
func mysqlArraySQL(g *Generator, e *exp.Expression) string {
	g.unsupported("Arrays are not supported by MySQL")
	return g.functionFallbackSQL(e)
}

// arraycontainsall_sql
func mysqlArrayContainsAllSQL(g *Generator, e *exp.Expression) string {
	g.unsupported("Array operations are not supported by MySQL")
	return g.functionFallbackSQL(e)
}

// dpipe_sql
func mysqlDPipeSQL(g *Generator, e *exp.Expression) string {
	var args []any
	for _, part := range e.Flatten(true) {
		args = append(args, part)
	}
	return g.funcSQL("CONCAT", args...)
}

// extract_sql
func mysqlExtractSQL(g *Generator, e *exp.Expression) string {
	unit := e.Name()
	if unit != "" && strings.ToLower(unit) == "epoch" {
		return g.funcSQL("UNIX_TIMESTAMP", e.Get("expression"))
	}

	return g.extractSQL(e)
}

// datatype_sql
func mysqlDatatypeSQL(g *Generator, e *exp.Expression) string {
	if mysqlVarcharRequiresSize && f3IsType(e, exp.DTypeVARCHAR) && len(e.GetList("expressions")) == 0 {
		// `VARCHAR` must always have a size - if it doesn't, we always generate `TEXT`
		return "TEXT"
	}

	// https://dev.mysql.com/doc/refman/8.0/en/numeric-type-syntax.html
	result := g.datatypeSQL(e)
	if dt, ok := e.Get("this").(exp.DType); ok {
		if _, found := mysqlUnsignedTypeMapping[dt]; found {
			result += " UNSIGNED"
		}
	}

	return result
}

// jsonarraycontains_sql
func mysqlJSONArrayContainsSQL(g *Generator, e *exp.Expression) string {
	return g.sql(e, "this") + " MEMBER OF(" + g.sql(e, "expression") + ")"
}

// cast_sql
func mysqlCastSQL(g *Generator, e *exp.Expression) string {
	to := e.GetExpr("to")
	if dt, ok := to.Get("this").(exp.DType); ok {
		if mysqlTimestampFuncTypes[dt] {
			return g.funcSQL("TIMESTAMP", e.Get("this"))
		}

		if mapped, found := mysqlCastMapping[dt]; found {
			to.Set("this", mapped)
		}
	}
	return g.castSQL(e)
}

// show_sql
func mysqlShowSQL(g *Generator, e *exp.Expression) string {
	this := " " + e.Name()
	full := ""
	if truthyValue(e.Get("full")) {
		full = " FULL"
	}
	global_ := ""
	if truthyValue(e.Get("global_")) {
		global_ = " GLOBAL"
	}

	target := g.sql(e, "target")
	if target != "" {
		target = " " + target
	}
	switch name := e.Name(); {
	case name == "COLUMNS" || name == "INDEX":
		target = " FROM" + target
	case name == "GRANTS":
		target = " FOR" + target
	case name == "LINKS" || name == "PARTITIONS":
		if target != "" {
			target = " ON" + target
		}
	case name == "PROJECTIONS":
		if target != "" {
			target = " ON TABLE" + target
		}
	}

	db := mysqlPrefixedSQL(g, "FROM", e, "db")

	like := mysqlPrefixedSQL(g, "LIKE", e, "like")
	where := g.sql(e, "where")

	types := g.expressions(e, exprsOpts{Key: "types"})
	if types != "" {
		types = " " + types
	}
	query := mysqlPrefixedSQL(g, "FOR QUERY", e, "query")

	var offset, limit string
	if e.Name() == "PROFILE" {
		offset = mysqlPrefixedSQL(g, "OFFSET", e, "offset")
		limit = mysqlPrefixedSQL(g, "LIMIT", e, "limit")
	} else {
		limit = mysqlOldstyleLimitSQL(g, e)
	}

	log := mysqlPrefixedSQL(g, "IN", e, "log")
	position := mysqlPrefixedSQL(g, "FROM", e, "position")

	channel := mysqlPrefixedSQL(g, "FOR CHANNEL", e, "channel")

	mutexOrStatus := ""
	if e.Name() == "ENGINE" {
		if truthyValue(e.Get("mutex")) {
			mutexOrStatus = " MUTEX"
		} else {
			mutexOrStatus = " STATUS"
		}
	}

	forTable := mysqlPrefixedSQL(g, "FOR TABLE", e, "for_table")
	forGroup := mysqlPrefixedSQL(g, "FOR GROUP", e, "for_group")
	forUser := mysqlPrefixedSQL(g, "FOR USER", e, "for_user")
	forRole := mysqlPrefixedSQL(g, "FOR ROLE", e, "for_role")
	intoOutfile := mysqlPrefixedSQL(g, "INTO OUTFILE", e, "into_outfile")
	json := ""
	if truthyValue(e.Get("json")) {
		json = " JSON"
	}

	return "SHOW" + full + global_ + this + json + target + forTable + types + db + query + log +
		position + channel + mutexOrStatus + like + where + offset + limit + forGroup + forUser +
		forRole + intoOutfile
}

// alterrename_sql — To avoid TO keyword in ALTER ... RENAME statements.
func mysqlAlterRenameSQL(g *Generator, e *exp.Expression) string {
	return g.alterRenameSQL(e, false)
}

// altercolumn_sql
func mysqlAlterColumnSQL(g *Generator, e *exp.Expression) string {
	dtype := g.sql(e, "dtype")
	if dtype == "" {
		return g.alterColumnSQL(e)
	}

	this := g.sql(e, "this")
	return "MODIFY COLUMN " + this + " " + dtype
}

// _prefixed_sql
func mysqlPrefixedSQL(g *Generator, prefix string, e *exp.Expression, arg string) string {
	sql := g.sql(e, arg)
	if sql == "" {
		return ""
	}
	return " " + prefix + " " + sql
}

// _oldstyle_limit_sql
func mysqlOldstyleLimitSQL(g *Generator, e *exp.Expression) string {
	limit := g.sql(e, "limit")
	offset := g.sql(e, "offset")
	if limit != "" {
		limitOffset := limit
		if offset != "" {
			limitOffset = offset + ", " + limit
		}
		return " LIMIT " + limitOffset
	}
	return ""
}

// timestamptrunc_sql
func mysqlTimestampTruncSQL(g *Generator, e *exp.Expression) string {
	unit := e.Get("unit")

	// Pick an old-enough date to avoid negative timestamp diffs
	startTs := "'0000-01-01 00:00:00'"

	// Source: https://stackoverflow.com/a/32955740
	// build_date_delta(exp.TimestampDiff)([unit, start_ts, expression.this])
	timestampDiff := exp.New(exp.TimestampDiff, "this", e.Get("this"), "expression", startTs, "unit", unit)
	interval := exp.New(exp.Interval, "this", timestampDiff, "unit", unit)
	// build_date_delta_with_interval(exp.DateAdd)([start_ts, interval])
	dateadd := exp.New(exp.DateAdd, "this", startTs, "expression", interval.This(), "unit", unitToStr(interval, "DAY"))

	return g.sql(dateadd)
}

// converttimezone_sql
func mysqlConvertTimezoneSQL(g *Generator, e *exp.Expression) string {
	fromTz := e.Get("source_tz")
	toTz := e.Get("target_tz")
	dt := e.Get("timestamp")

	return g.funcSQL("CONVERT_TZ", dt, fromTz, toTz)
}

// attimezone_sql
func mysqlAtTimeZoneSQL(g *Generator, e *exp.Expression) string {
	g.unsupported("AT TIME ZONE is not supported by MySQL")
	return g.sql(e.This())
}

// isascii_sql
func mysqlIsAsciiSQL(g *Generator, e *exp.Expression) string {
	return "REGEXP_LIKE(" + g.sql(e.This()) + ", '^[[:ascii:]]*$')"
}

// ignorenulls_sql
func mysqlIgnoreNullsSQL(g *Generator, e *exp.Expression) string {
	// https://dev.mysql.com/doc/refman/8.4/en/window-function-descriptions.html
	g.unsupported("MySQL does not support IGNORE NULLS.")
	return g.sql(e.This())
}

// currentschema_sql (@unsupported_args("this"))
func mysqlCurrentSchemaSQL(g *Generator, e *exp.Expression) string {
	g.f3UnsupportedArgs(e, "this")
	return g.funcSQL("SCHEMA")
}

// partition_sql
func mysqlPartitionSQL(g *Generator, e *exp.Expression) string {
	parent := e.Parent()
	if parent.Is(exp.PartitionByRangeProperty, exp.PartitionByListProperty) {
		return g.expressions(e, exprsOpts{Flat: true})
	}
	return g.partitionSQL(e)
}

// _partition_by_sql
func mysqlPartitionBySQL(g *Generator, e *exp.Expression, kind string) string {
	partitions := g.expressions(e, exprsOpts{Key: "partition_expressions", Flat: true})
	create := g.expressions(e, exprsOpts{Key: "create_expressions", Flat: true})
	return "PARTITION BY " + kind + " (" + partitions + ") (" + create + ")"
}

// partitionbyrangeproperty_sql
func mysqlPartitionByRangePropertySQL(g *Generator, e *exp.Expression) string {
	return mysqlPartitionBySQL(g, e, "RANGE")
}

// partitionbylistproperty_sql
func mysqlPartitionByListPropertySQL(g *Generator, e *exp.Expression) string {
	return mysqlPartitionBySQL(g, e, "LIST")
}

// partitionlist_sql
func mysqlPartitionListSQL(g *Generator, e *exp.Expression) string {
	name := g.sql(e, "this")
	values := g.expressions(e, exprsOpts{Flat: true})
	return "PARTITION " + name + " VALUES IN (" + values + ")"
}

// partitionrange_sql
func mysqlPartitionRangeSQL(g *Generator, e *exp.Expression) string {
	name := g.sql(e, "this")
	values := g.expressions(e, exprsOpts{Flat: true})
	return "PARTITION " + name + " VALUES LESS THAN (" + values + ")"
}
