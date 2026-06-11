// Port of sqlglot/generators/hive.py (HiveGenerator): module-level helpers,
// TRANSFORMS lambdas and method overrides. All class-level data tables are
// generated in settings_gen.go; only functions are ported here.

package generator

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/transforms"
)

// These constants are duplicated from the Hive dialect class to avoid
// circular imports. They must be kept in sync with Hive.TIME_FORMAT,
// Hive.DATE_FORMAT, Hive.DATEINT_FORMAT.
const (
	hiveTimeFormat    = "'yyyy-MM-dd HH:mm:ss'"
	hiveDateFormat    = "'yyyy-MM-dd'"
	hiveDateintFormat = "'yyyyMMdd'"
)

// DATE_DELTA_INTERVAL: (FuncType, Multiplier)
var hiveDateDeltaInterval = map[string]struct {
	fn         string
	multiplier int
}{
	"YEAR":    {"ADD_MONTHS", 12},
	"MONTH":   {"ADD_MONTHS", 1},
	"QUARTER": {"ADD_MONTHS", 3},
	"WEEK":    {"DATE_ADD", 7},
	"DAY":     {"DATE_ADD", 1},
}

// TIME_DIFF_FACTOR
var hiveTimeDiffFactor = map[string]string{
	"MILLISECOND": " * 1000",
	"SECOND":      "",
	"MINUTE":      " / 60",
	"HOUR":        " / 3600",
}

// DIFF_MONTH_SWITCH
var hiveDiffMonthSwitch = map[string]bool{"YEAR": true, "QUARTER": true, "MONTH": true}

// HIVE_TS_OR_DS_EXPRESSIONS (the Spark2 generator extends this set; the
// handler reads the right one through hiveTsOrDsExpressionsFor).
var hiveTsOrDsExpressions = []exp.Kind{exp.DateDiff, exp.Day, exp.Month, exp.Year}

// hiveTsOrDsExpressionsFor mirrors the per-class TS_OR_DS_EXPRESSIONS
// attribute (hive's set; Spark2+ adds the day-of/week-of functions).
func hiveTsOrDsExpressionsFor(g *Generator) []exp.Kind {
	if g.DialectName == "hive" {
		return hiveTsOrDsExpressions
	}
	return spark2TsOrDsExpressions
}

// hiveTrue mirrors exp.true().
func hiveTrue() *exp.Expression { return exp.New(exp.Boolean, "this", true) }

// _add_date_sql
func hiveAddDateSQL(g *Generator, e *exp.Expression) string {
	if e.Is(exp.TsOrDsAdd) && e.GetExpr("unit") == nil {
		return g.funcSQL("DATE_ADD", e.Get("this"), e.Get("expression"))
	}

	unit := strings.ToUpper(e.Text("unit"))
	fn, multiplier := "DATE_ADD", 1
	if entry, ok := hiveDateDeltaInterval[unit]; ok {
		fn, multiplier = entry.fn, entry.multiplier
	}

	if e.Is(exp.DateSub) {
		multiplier *= -1
	}

	inc := e.Expr()
	var increment any = inc
	if inc.Is(exp.Literal) {
		name := inc.Name()
		if value, err := strconv.Atoi(name); err == nil {
			increment = dlhNum(strconv.Itoa(value * multiplier))
		} else if value, err := strconv.ParseFloat(name, 64); err == nil {
			increment = dlhNum(strconv.FormatFloat(value*float64(multiplier), 'f', -1, 64))
		}
	} else if multiplier != 1 {
		// increment *= exp.Literal.number(multiplier) (the operator overload
		// wraps Binary operands in parentheses)
		if inc.Is(exp.Binary) {
			inc = exp.New(exp.Paren, "this", inc)
		}
		increment = exp.New(exp.Mul, "this", inc, "expression", dlhNum(strconv.Itoa(multiplier)))
	}

	return g.funcSQL(fn, e.Get("this"), increment)
}

// _date_diff_sql
func hiveDateDiffSQL(g *Generator, e *exp.Expression) string {
	unit := strings.ToUpper(e.Text("unit"))

	if factor, ok := hiveTimeDiffFactor[unit]; ok {
		left := g.sql(e, "this")
		right := g.sql(e, "expression")
		secDiff := fmt.Sprintf("UNIX_TIMESTAMP(%s) - UNIX_TIMESTAMP(%s)", left, right)
		if factor != "" {
			return "(" + secDiff + ")" + factor
		}
		return secDiff
	}

	monthsBetween := hiveDiffMonthSwitch[unit]
	sqlFunc := "DATEDIFF"
	if monthsBetween {
		sqlFunc = "MONTHS_BETWEEN"
	}
	multiplier := 1
	if entry, ok := hiveDateDeltaInterval[unit]; ok {
		multiplier = entry.multiplier
	}
	multiplierSQL := ""
	if multiplier > 1 {
		multiplierSQL = fmt.Sprintf(" / %d", multiplier)
	}
	diffSQL := fmt.Sprintf("%s(%s)", sqlFunc, g.formatArgs(e.Get("this"), e.Get("expression")))

	if monthsBetween || multiplierSQL != "" {
		// MONTHS_BETWEEN returns a float, so we need to truncate the fractional part.
		// For the same reason, we want to truncate if there's a divisor present.
		diffSQL = fmt.Sprintf("CAST(%s%s AS INT)", diffSQL, multiplierSQL)
	}

	return diffSQL
}

// _json_format_sql
func hiveJSONFormatSQL(g *Generator, e *exp.Expression) string {
	this := e.This()

	if isParseJSON(this) {
		if this.This().IsString() {
			// Since FROM_JSON requires a nested type, we always wrap the json string with
			// an array to ensure that "naked" strings like "'a'" will be handled correctly
			wrappedJSON := dlhStr("[" + this.This().Name() + "]")

			fromJSON := g.funcSQL("FROM_JSON", wrappedJSON, g.funcSQL("SCHEMA_OF_JSON", wrappedJSON))
			toJSON := g.funcSQL("TO_JSON", fromJSON)

			// This strips the [, ] delimiters of the dummy array printed by TO_JSON
			return g.funcSQL("REGEXP_EXTRACT", toJSON, "'^.(.*).$'", "1")
		}
		return g.sql(this)
	}

	return g.funcSQL("TO_JSON", this, e.Get("options"))
}

// _array_sort_sql (@unsupported_args(("expression", "Hive's SORT_ARRAY does not support a comparator.")))
func hiveArraySortSQL(g *Generator, e *exp.Expression) string {
	if truthyValue(e.Get("expression")) {
		g.unsupported("Hive's SORT_ARRAY does not support a comparator.")
	}
	return g.funcSQL("SORT_ARRAY", e.Get("this"))
}

// _str_to_unix_sql
func hiveStrToUnixSQL(g *Generator, e *exp.Expression) string {
	return g.funcSQL("UNIX_TIMESTAMP", e.Get("this"), timeFormat("hive")(g, e))
}

// _unix_to_time_sql
func hiveUnixToTimeSQL(g *Generator, e *exp.Expression) string {
	timestamp := g.sql(e, "this")
	scale := e.GetExpr("scale")
	// scale in (None, exp.UnixToTime.SECONDS)
	if scale == nil || (scale.IsExactly(exp.Literal) && !scale.IsString() && scale.Name() == "0") {
		return renameFunc("FROM_UNIXTIME")(g, e)
	}

	return fmt.Sprintf("FROM_UNIXTIME(%s / POW(10, %s))", timestamp, g.sql(scale))
}

// _str_to_date_sql
func hiveStrToDateSQL(g *Generator, e *exp.Expression) string {
	this := g.sql(e, "this")
	timeFormatSQL := g.formatTime(e)
	if timeFormatSQL != hiveTimeFormat && timeFormatSQL != hiveDateFormat {
		this = fmt.Sprintf("FROM_UNIXTIME(UNIX_TIMESTAMP(%s, %s))", this, timeFormatSQL)
	}
	return fmt.Sprintf("CAST(%s AS DATE)", this)
}

// _str_to_time_sql
func hiveStrToTimeSQL(g *Generator, e *exp.Expression) string {
	this := g.sql(e, "this")
	timeFormatSQL := g.formatTime(e)
	if timeFormatSQL != hiveTimeFormat && timeFormatSQL != hiveDateFormat {
		this = fmt.Sprintf("FROM_UNIXTIME(UNIX_TIMESTAMP(%s, %s))", this, timeFormatSQL)
	}
	return fmt.Sprintf("CAST(%s AS TIMESTAMP)", this)
}

// _to_date_sql
func hiveToDateSQL(g *Generator, e *exp.Expression) string {
	timeFormatSQL := g.formatTime(e)
	if timeFormatSQL != "" && timeFormatSQL != hiveTimeFormat && timeFormatSQL != hiveDateFormat {
		return g.funcSQL("TO_DATE", e.Get("this"), timeFormatSQL)
	}

	if e.Parent().Is(hiveTsOrDsExpressionsFor(g)...) {
		return g.sql(e, "this")
	}

	return g.funcSQL("TO_DATE", e.Get("this"))
}

// IGNORE_NULLS_FUNCS
var hiveIgnoreNullsFuncs = []exp.Kind{exp.First, exp.Last, exp.FirstValue, exp.LastValue}

// ignorenulls_sql
func hiveIgnorenullsSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	if this.Is(hiveIgnoreNullsFuncs...) {
		return g.funcSQL(f2SQLName(this.Kind()), this.Get("this"), hiveTrue())
	}

	return g.ignoreNullsSQL(e)
}

// _jsonpathkey_sql
func hiveJSONPathKeySQL(g *Generator, e *exp.Expression) string {
	if this, ok := e.Get("this").(*exp.Expression); ok && this != nil && this.Is(exp.JSONPathWildcard) {
		g.unsupported("Unsupported wildcard in JSONPathKey expression")
		return ""
	}

	return g.jsonpathkeySQL(e)
}

// parameter_sql
func hiveParameterSQL(g *Generator, e *exp.Expression) string {
	this := g.sql(e, "this")
	expressionSQL := g.sql(e, "expression")

	parent := e.Parent()
	if expressionSQL != "" {
		this = this + ":" + expressionSQL
	}

	if parent.Is(exp.EQ) && parent.Parent().Is(exp.SetItem) {
		// We need to produce SET key = value instead of SET ${key} = value
		return this
	}

	return "${" + this + "}"
}

// schema_sql
func hiveSchemaSQL(g *Generator, e *exp.Expression) string {
	for _, ordered := range e.FindAll(exp.Ordered) {
		if desc, ok := ordered.Get("desc").(bool); ok && !desc {
			ordered.Set("desc", nil)
		}
	}

	return g.schemaSQL(e)
}

// constraint_sql
func hiveConstraintSQL(g *Generator, e *exp.Expression) string {
	for _, prop := range e.FindAll(exp.Properties) {
		prop.Pop()
	}

	this := g.sql(e, "this")
	expressions := g.expressions(e, exprsOpts{Sep: " ", Flat: true})
	return "CONSTRAINT " + this + " " + expressions
}

// rowformatserdeproperty_sql
func hiveRowFormatSerdePropertySQL(g *Generator, e *exp.Expression) string {
	serdeProps := g.sql(e, "serde_properties")
	if serdeProps != "" {
		serdeProps = " " + serdeProps
	}
	return "ROW FORMAT SERDE " + g.sql(e, "this") + serdeProps
}

// arrayagg_sql
func hiveArrayaggSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	if this.Is(exp.Order) {
		this = this.This()
	}
	return g.funcSQL("COLLECT_LIST", this)
}

// trunc_sql (@unsupported_args("decimals")): Hive/Spark lack native numeric
// TRUNC. CAST to BIGINT truncates toward zero (not rounds).
func hiveTruncSQL(g *Generator, e *exp.Expression) string {
	g.f3UnsupportedArgs(e, "decimals")
	return g.sql(dlhCastType(e.This(), exp.DTypeBIGINT, f3BaseTypeMapping, true))
}

// hiveTemporalTypes mirrors exp.DataType.TEMPORAL_TYPES.
var hiveTemporalTypes = map[exp.DType]bool{
	exp.DTypeDATE: true, exp.DTypeDATE32: true, exp.DTypeDATETIME: true,
	exp.DTypeDATETIME2: true, exp.DTypeDATETIME64: true, exp.DTypeSMALLDATETIME: true,
	exp.DTypeTIME: true, exp.DTypeTIMESTAMP: true, exp.DTypeTIMESTAMPLTZ: true,
	exp.DTypeTIMESTAMPNTZ: true, exp.DTypeTIMESTAMPTZ: true, exp.DTypeTIMESTAMP_MS: true,
	exp.DTypeTIMESTAMP_NS: true, exp.DTypeTIMESTAMP_S: true, exp.DTypeTIMETZ: true,
}

// datatype_sql
func hiveDatatypeSQL(g *Generator, e *exp.Expression) string {
	dt, _ := e.Get("this").(exp.DType)
	exprs := e.Expressions()
	switch {
	case g.settings.ParameterizableTextTypes[dt] &&
		(len(exprs) == 0 || exprs[0].Name() == "MAX"):
		e.Set("this", exp.DTypeTEXT)
		e.Set("expressions", nil)
	case dt == exp.DTypeTEXT && len(exprs) > 0:
		e.Set("this", exp.DTypeVARCHAR)
	case hiveTemporalTypes[dt]:
		e.Set("expressions", nil)
	case dt == exp.DTypeFLOAT:
		if sizeExpression := e.Find(exp.DataTypeParam); sizeExpression != nil {
			size, err := strconv.Atoi(sizeExpression.Name())
			if err == nil {
				if size <= 32 {
					e.Set("this", exp.DTypeFLOAT)
				} else {
					e.Set("this", exp.DTypeDOUBLE)
				}
				e.Set("expressions", nil)
			}
		}
	}
	return g.datatypeSQL(e)
}

// version_sql
func hiveVersionSQL(g *Generator, e *exp.Expression) string {
	sql := g.versionSQL(e)
	return strings.Replace(sql, "FOR ", "", 1)
}

// struct_sql
func hiveStructSQL(g *Generator, e *exp.Expression) string {
	var values []any

	for _, item := range e.Expressions() {
		if item.Is(exp.PropertyEQ) {
			g.unsupported("Hive does not support named structs.")
			values = append(values, item.Expr())
		} else {
			values = append(values, item)
		}
	}

	return g.funcSQL("STRUCT", values...)
}

// columndef_sql
func hiveColumndefSQL(g *Generator, e *exp.Expression) string {
	sep := " "
	parent := e.Parent()
	if parent.Is(exp.DataType) && f3IsType(parent, exp.DTypeSTRUCT) {
		sep = ": "
	}
	return g.columndefSQLSep(e, sep)
}

// altercolumn_sql
func hiveAltercolumnSQL(g *Generator, e *exp.Expression) string {
	this := g.sql(e, "this")
	newName := g.sql(e, "rename_to")
	if newName == "" {
		newName = this
	}
	dtype := g.sql(e, "dtype")
	comment := ""
	if commentSQL := g.sql(e, "comment"); commentSQL != "" {
		comment = " COMMENT " + commentSQL
	}
	defaultSQL := g.sql(e, "default")
	visible := e.Get("visible")
	allowNull := e.Get("allow_null")
	drop := e.Get("drop")

	if defaultSQL != "" || truthyValue(drop) || truthyValue(visible) || truthyValue(allowNull) {
		g.unsupported("Unsupported CHANGE COLUMN syntax")
	}

	if dtype == "" {
		g.unsupported("CHANGE COLUMN without a type is not supported")
	}

	return "CHANGE COLUMN " + this + " " + newName + " " + dtype + comment
}

// renamecolumn_sql
func hiveRenamecolumnSQL(g *Generator, e *exp.Expression) string {
	g.unsupported("Cannot rename columns without data type defined in Hive")
	return ""
}

// alterset_sql
func hiveAltersetSQL(g *Generator, e *exp.Expression) string {
	exprs := g.expressions(e, exprsOpts{Flat: true})
	if exprs != "" {
		exprs = " " + exprs
	}
	location := g.sql(e, "location")
	if location != "" {
		location = " LOCATION " + location
	}
	fileFormat := g.expressions(e, exprsOpts{Key: "file_format", Flat: true, Sep: " "})
	if fileFormat != "" {
		fileFormat = " FILEFORMAT " + fileFormat
	}
	serde := g.sql(e, "serde")
	if serde != "" {
		serde = " SERDE " + serde
	}
	tags := g.expressions(e, exprsOpts{Key: "tag", Flat: true, SepEmpty: true})
	if tags != "" {
		tags = " TAGS " + tags
	}

	return "SET" + serde + exprs + location + fileFormat + tags
}

// serdeproperties_sql
func hiveSerdepropertiesSQL(g *Generator, e *exp.Expression) string {
	prefix := ""
	if truthyValue(e.Get("with_")) {
		prefix = "WITH "
	}
	exprs := g.expressions(e, exprsOpts{Flat: true})

	return prefix + "SERDEPROPERTIES (" + exprs + ")"
}

// exists_sql
func hiveExistsSQL(g *Generator, e *exp.Expression) string {
	if e.Expr() != nil {
		return g.functionFallbackSQL(e)
	}

	return g.existsSQL(e)
}

// timetostr_sql
func hiveTimetostrSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	if this.Is(exp.TimeStrToTime) {
		this = this.This()
	}

	return g.funcSQL("DATE_FORMAT", this, g.formatTime(e))
}

// usingproperty_sql
func hiveUsingpropertySQL(g *Generator, e *exp.Expression) string {
	kind := g.sql(e.Get("kind"))
	return "USING " + kind + " " + g.sql(e, "this")
}

// fileformatproperty_sql
func hiveFileformatpropertySQL(g *Generator, e *exp.Expression) string {
	var this string
	if e.This().Is(exp.InputOutputFormat) {
		this = g.sql(e, "this")
	} else {
		this = strings.ToUpper(e.Name())
	}

	return "STORED AS " + this
}

func init() {
	RegisterDialect("hive", map[exp.Kind]handler{
		exp.Property:       propertySQLDlh,
		exp.AnyValue:       renameFunc("FIRST"),
		exp.ApproxDistinct: approxCountDistinctSQL,
		exp.ArgMax:         argMaxOrMinNoCount("MAX_BY"),
		exp.ArgMin:         argMaxOrMinNoCount("MIN_BY"),
		exp.Array: preprocessThen((*Generator).functionFallbackSQL,
			transforms.InheritStructFieldNames),
		exp.ArrayConcat: renameFunc("CONCAT"),
		exp.ArrayToString: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("CONCAT_WS", e.Get("expression"), e.Get("this"))
		},
		exp.ArraySort: hiveArraySortSQL,
		exp.With:      noRecursiveCTESQL,
		exp.DateAdd:   hiveAddDateSQL,
		exp.DateDiff:  hiveDateDiffSQL,
		exp.DateStrToDate: func(g *Generator, e *exp.Expression) string {
			return datestrtodateSQL(g, e)
		},
		exp.DateSub: hiveAddDateSQL,
		exp.DateToDi: func(g *Generator, e *exp.Expression) string {
			return fmt.Sprintf("CAST(DATE_FORMAT(%s, %s) AS INT)", g.sql(e, "this"), hiveDateintFormat)
		},
		exp.DiToDate: func(g *Generator, e *exp.Expression) string {
			return fmt.Sprintf("TO_DATE(CAST(%s AS STRING), %s)", g.sql(e, "this"), hiveDateintFormat)
		},
		exp.StorageHandlerProperty: func(g *Generator, e *exp.Expression) string {
			return "STORED BY " + g.sql(e, "this")
		},
		exp.FromBase64:        renameFunc("UNBASE64"),
		exp.GenerateSeries:    sequenceSQL,
		exp.GenerateDateArray: sequenceSQL,
		exp.If:                ifSQL("IF", nil),
		exp.ILike:             noILikeSQL,
		exp.IntDiv: func(g *Generator, e *exp.Expression) string {
			return g.binary(e, "DIV")
		},
		exp.IsNan: renameFunc("ISNAN"),
		exp.JSONExtract: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("GET_JSON_OBJECT", e.Get("this"), e.Get("expression"))
		},
		exp.JSONExtractScalar: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("GET_JSON_OBJECT", e.Get("this"), e.Get("expression"))
		},
		exp.JSONFormat: hiveJSONFormatSQL,
		exp.Left:       leftToSubstringSQL,
		exp.Map: func(g *Generator, e *exp.Expression) string {
			return varMapSQL(g, e, "MAP")
		},
		exp.Max: maxOrGreatest,
		exp.MD5Digest: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("UNHEX", g.funcSQL("MD5", e.Get("this")))
		},
		exp.Min: minOrLeast,
		exp.MonthsBetween: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("MONTHS_BETWEEN", e.Get("this"), e.Get("expression"))
		},
		exp.NotNullColumnConstraint: func(g *Generator, e *exp.Expression) string {
			if truthyValue(e.Get("allow_null")) {
				return ""
			}
			return "NOT NULL"
		},
		exp.VarMap: func(g *Generator, e *exp.Expression) string {
			return varMapSQL(g, e, "MAP")
		},
		exp.Create: preprocessThen((*Generator).createSQL,
			transforms.RemoveUniqueConstraints,
			func(e *exp.Expression) *exp.Expression {
				return transforms.CtasWithTmpTablesToCreateTmpView(e, nil)
			},
			transforms.MoveSchemaColumnsToPartitionedBy,
		),
		exp.Quantile:         renameFunc("PERCENTILE"),
		exp.ApproxQuantile:   renameFunc("PERCENTILE_APPROX"),
		exp.RegexpExtract:    regexpExtractSQL,
		exp.RegexpExtractAll: regexpExtractSQL,
		exp.RegexpReplace:    regexpReplaceSQL,
		exp.RegexpLike: func(g *Generator, e *exp.Expression) string {
			return g.binary(e, "RLIKE")
		},
		exp.RegexpSplit: renameFunc("SPLIT"),
		exp.Right:       rightToSubstringSQL,
		exp.SchemaCommentProperty: func(g *Generator, e *exp.Expression) string {
			return g.nakedProperty(e)
		},
		exp.ArrayUniqueAgg: renameFunc("COLLECT_SET"),
		exp.Split: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("SPLIT", e.Get("this"),
				g.funcSQL("CONCAT", "'\\\\Q'", e.Get("expression"), "'\\\\E'"))
		},
		exp.Select: preprocessThen((*Generator).selectSQL,
			transforms.EliminateQualify,
			transforms.EliminateDistinctOn,
			func(e *exp.Expression) *exp.Expression {
				return transforms.UnnestToExplodeOpts(e, false)
			},
			transforms.AnyToExists,
		),
		exp.StrPosition: func(g *Generator, e *exp.Expression) string {
			return strpositionSQL(g, e, "LOCATE", true, false, true)
		},
		exp.StrToDate:     hiveStrToDateSQL,
		exp.StrToTime:     hiveStrToTimeSQL,
		exp.StrToUnix:     hiveStrToUnixSQL,
		exp.StructExtract: structExtractSQL,
		exp.StarMap:       renameFunc("MAP"),
		exp.Table: preprocessThen((*Generator).tableSQL,
			transforms.UnnestGenerateSeries),
		exp.TimeStrToDate: renameFunc("TO_DATE"),
		exp.TimeStrToTime: func(g *Generator, e *exp.Expression) string {
			return timestrtotimeSQL(g, e, false)
		},
		exp.TimeStrToUnix: renameFunc("UNIX_TIMESTAMP"),
		exp.TimestampTrunc: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TRUNC", e.Get("this"), unitToStr(e, "DAY"))
		},
		exp.TimeToUnix: renameFunc("UNIX_TIMESTAMP"),
		exp.ToBase64:   renameFunc("BASE64"),
		exp.TsOrDiToDi: func(g *Generator, e *exp.Expression) string {
			return fmt.Sprintf("CAST(SUBSTR(REPLACE(CAST(%s AS STRING), '-', ''), 1, 8) AS INT)", g.sql(e, "this"))
		},
		exp.TsOrDsAdd:    hiveAddDateSQL,
		exp.TsOrDsDiff:   hiveDateDiffSQL,
		exp.TsOrDsToDate: hiveToDateSQL,
		exp.TryCast:      noTryCastSQL,
		exp.Trim: func(g *Generator, e *exp.Expression) string {
			return trimSQLDlh(g, e, "")
		},
		exp.Unicode: renameFunc("ASCII"),
		exp.UnixToStr: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("FROM_UNIXTIME", e.Get("this"), timeFormat("hive")(g, e))
		},
		exp.UnixToTime:    hiveUnixToTimeSQL,
		exp.UnixToTimeStr: renameFunc("FROM_UNIXTIME"),
		exp.Unnest:        renameFunc("EXPLODE"),
		exp.PartitionedByProperty: func(g *Generator, e *exp.Expression) string {
			return "PARTITIONED BY " + g.sql(e, "this")
		},
		exp.NumberToStr: renameFunc("FORMAT_NUMBER"),
		exp.National: func(g *Generator, e *exp.Expression) string {
			return g.nationalSQLPrefix(e, "")
		},
		exp.ClusteredColumnConstraint: func(g *Generator, e *exp.Expression) string {
			return "(" + g.expressions(e, exprsOpts{Key: "this", NoIndent: true}) + ")"
		},
		exp.NonClusteredColumnConstraint: func(g *Generator, e *exp.Expression) string {
			return "(" + g.expressions(e, exprsOpts{Key: "this", NoIndent: true}) + ")"
		},
		exp.NotForReplicationColumnConstraint: func(*Generator, *exp.Expression) string { return "" },
		exp.OnProperty:                        func(*Generator, *exp.Expression) string { return "" },
		exp.PartitionedByBucket: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("BUCKET", e.Get("expression"), e.Get("this"))
		},
		exp.PartitionByTruncate: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TRUNCATE", e.Get("expression"), e.Get("this"))
		},
		exp.PrimaryKeyColumnConstraint: func(*Generator, *exp.Expression) string { return "PRIMARY KEY" },
		exp.WeekOfYear:                 renameFunc("WEEKOFYEAR"),
		exp.DayOfMonth:                 renameFunc("DAYOFMONTH"),
		exp.DayOfWeek:                  renameFunc("DAYOFWEEK"),
		exp.Levenshtein: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "ins_cost", "del_cost", "sub_cost", "max_dist")
			return renameFunc("LEVENSHTEIN")(g, e)
		},

		// Method overrides (auto-discovered <kind>_sql methods in Python).
		exp.IgnoreNulls:            hiveIgnorenullsSQL,
		exp.JSONPathKey:            hiveJSONPathKeySQL,
		exp.Parameter:              hiveParameterSQL,
		exp.Schema:                 hiveSchemaSQL,
		exp.Constraint:             hiveConstraintSQL,
		exp.RowFormatSerdeProperty: hiveRowFormatSerdePropertySQL,
		exp.ArrayAgg:               hiveArrayaggSQL,
		exp.Trunc:                  hiveTruncSQL,
		exp.DataType:               hiveDatatypeSQL,
		exp.Version:                hiveVersionSQL,
		exp.Struct:                 hiveStructSQL,
		exp.ColumnDef:              hiveColumndefSQL,
		exp.AlterColumn:            hiveAltercolumnSQL,
		exp.RenameColumn:           hiveRenamecolumnSQL,
		exp.AlterSet:               hiveAltersetSQL,
		exp.SerdeProperties:        hiveSerdepropertiesSQL,
		exp.Exists:                 hiveExistsSQL,
		exp.TimeToStr:              hiveTimetostrSQL,
		exp.UsingProperty:          hiveUsingpropertySQL,
		exp.FileFormatProperty:     hiveFileformatpropertySQL,
	}, GenVirtual{
		// SAFE_JSON_PATH_KEY_RE = ^[_\-a-zA-Z][\-\w]*$
		SafeJSONPathKey: func(name string) bool {
			for i, r := range name {
				if i == 0 {
					if r != '_' && r != '-' && !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') {
						return false
					}
				} else if r != '-' && r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
					return false
				}
			}
			return len(name) > 0
		},
	})
}
