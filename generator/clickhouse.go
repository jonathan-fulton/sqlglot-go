// Port of sqlglot/generators/clickhouse.py (ClickHouseGenerator). Only
// functions are ported; the base class-level data lives in the generated
// settings, and the ClickHouse-only data attributes used by the ported
// methods are declared here.

package generator

import (
	"strconv"
	"strings"
	"time"

	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// _unix_to_time_sql
func clickhouseUnixToTimeSQL(g *Generator, e *exp.Expression) string {
	scale := e.GetExpr("scale")
	timestamp := e.This()

	bigintCast := func(this *exp.Expression) *exp.Expression {
		return dlhCastType(this, exp.DTypeBIGINT, f3BaseTypeMapping, true)
	}

	// scale in (None, exp.UnixToTime.SECONDS)
	scaleValue := ""
	if scale.IsExactly(exp.Literal) && !scale.IsString() {
		scaleValue = scale.Name()
	}
	switch {
	case scale == nil || scaleValue == "0":
		return g.funcSQL("fromUnixTimestamp", bigintCast(timestamp))
	case scaleValue == "3":
		return g.funcSQL("fromUnixTimestamp64Milli", bigintCast(timestamp))
	case scaleValue == "6":
		return g.funcSQL("fromUnixTimestamp64Micro", bigintCast(timestamp))
	case scaleValue == "9":
		return g.funcSQL("fromUnixTimestamp64Nano", bigintCast(timestamp))
	}

	return g.funcSQL("fromUnixTimestamp",
		bigintCast(exp.New(exp.Div,
			"this", timestamp,
			"expression", exp.New(exp.Pow, "this", dlhNum("10"), "expression", scale),
		)),
	)
}

// _lower_func
func clickhouseLowerFunc(sql string) string {
	index := strings.Index(sql, "(")
	if index < 0 {
		return sql
	}
	return strings.ToLower(sql[:index]) + sql[index:]
}

// _quantile_sql
func clickhouseQuantileSQL(g *Generator, e *exp.Expression) string {
	quantile := e.GetExpr("quantile")
	args := "(" + g.sql(e, "this") + ")"

	var fn string
	if quantile.Is(exp.Array) {
		params := make([]any, 0, len(quantile.Expressions()))
		for _, q := range quantile.Expressions() {
			params = append(params, q)
		}
		fn = g.funcSQL("quantiles", params...)
	} else {
		fn = g.funcSQL("quantile", quantile)
	}

	return fn + args
}

// _datetime_delta_sql
func clickhouseDatetimeDeltaSQL(name string) handler {
	return func(g *Generator, e *exp.Expression) string {
		if e.GetExpr("unit") == nil {
			return renameFunc(name)(g, e)
		}

		return g.funcSQL(name,
			unitToVar(e, ""),
			e.Get("expression"),
			e.Get("this"),
			e.Get("zone"),
		)
	}
}

// _timestrtotime_sql
func clickhouseTimeStrToTimeSQL(g *Generator, e *exp.Expression) string {
	ts := e.This()

	tz := e.GetExpr("zone")
	if tz != nil && ts.IsExactly(exp.Literal) {
		// Clickhouse will not accept timestamps that include a UTC offset, so
		// we must remove them.
		if stripped, ok := clickhouseStripTimezone(strings.TrimSpace(ts.Name())); ok {
			ts = dlhStr(stripped)
		}
	}

	// Non-nullable DateTime64 with microsecond precision
	expressions := []any{exp.New(exp.DataTypeParam, "this", dlhNum("6"))}
	if tz != nil {
		expressions = append(expressions, exp.New(exp.DataTypeParam, "this", tz))
	}
	datatype := exp.New(exp.DataType,
		"this", exp.DTypeDATETIME64,
		"expressions", expressions,
		"nullable", false,
	)

	return g.sql(dlhCast(ts, datatype, g.settings.TypeMapping, true))
}

// clickhouseStripTimezone mirrors the datetime.fromisoformat round-trip: it
// parses an ISO timestamp (padding fractional seconds), removes any UTC
// offset, and reformats with a " " separator.
func clickhouseStripTimezone(s string) (string, bool) {
	norm := s
	if len(norm) > 10 && norm[10] == ' ' {
		norm = norm[:10] + "T" + norm[11:]
	}
	for _, layout := range []string{
		"2006-01-02T15:04:05.999999999Z07:00",
		"2006-01-02T15:04:05.999999999",
		"2006-01-02T15:04Z07:00",
		"2006-01-02T15:04",
		"2006-01-02",
	} {
		if t, err := time.Parse(layout, norm); err == nil {
			if t.Nanosecond() != 0 {
				return t.Format("2006-01-02 15:04:05.000000"), true
			}
			return t.Format("2006-01-02 15:04:05"), true
		}
	}
	return "", false
}

// _map_sql
func clickhouseMapSQL(g *Generator, e *exp.Expression) string {
	if !(e.Parent() != nil && e.Parent().ArgKey() == "settings") {
		return clickhouseLowerFunc(varMapSQL(g, e, "MAP"))
	}

	keys := e.GetExpr("keys")
	values := e.GetExpr("values")

	if !keys.Is(exp.Array) || !values.Is(exp.Array) {
		g.unsupported("Cannot convert array columns into map.")
		return ""
	}

	var args []string
	keyExprs := keys.Expressions()
	valueExprs := values.Expressions()
	for i := 0; i < len(keyExprs) && i < len(valueExprs); i++ {
		args = append(args, g.sql(keyExprs[i])+": "+g.sql(valueExprs[i]))
	}

	return "{" + strings.Join(args, ", ") + "}"
}

// _json_cast_sql
func clickhouseJSONCastSQL(g *Generator, e *exp.Expression) string {
	this := g.sql(e, "this")
	to := e.GetExpr("to")
	toSQL := g.sql(to)

	if to != nil && len(to.GetList("expressions")) > 0 {
		toSQL = g.sql(exp.ToIdentifier(toSQL, nil))
	}

	return this + ".:" + toSQL
}

// STRING_TYPE_MAPPING
var clickhouseStringTypeMapping = map[exp.DType]bool{
	exp.DTypeBLOB:       true,
	exp.DTypeCHAR:       true,
	exp.DTypeLONGBLOB:   true,
	exp.DTypeLONGTEXT:   true,
	exp.DTypeMEDIUMBLOB: true,
	exp.DTypeMEDIUMTEXT: true,
	exp.DTypeTINYBLOB:   true,
	exp.DTypeTINYTEXT:   true,
	exp.DTypeTEXT:       true,
	exp.DTypeVARBINARY:  true,
	exp.DTypeVARCHAR:    true,
}

// ON_CLUSTER_TARGETS — there's no list in docs, but it can be found in
// Clickhouse code; see `ClickHouse/src/Parsers/ParserCreate*.cpp`
var clickhouseOnClusterTargets = map[string]bool{
	"SCHEMA":           true, // Transpiled CREATE SCHEMA may have OnCluster property set
	"DATABASE":         true,
	"TABLE":            true,
	"VIEW":             true,
	"DICTIONARY":       true,
	"INDEX":            true,
	"FUNCTION":         true,
	"NAMED COLLECTION": true,
}

// NON_NULLABLE_TYPES
// https://clickhouse.com/docs/en/sql-reference/data-types/nullable
var clickhouseNonNullableTypes = map[exp.DType]bool{
	exp.DTypeARRAY:           true,
	exp.DTypeMAP:             true,
	exp.DTypeSTRUCT:          true,
	exp.DTypePOINT:           true,
	exp.DTypeRING:            true,
	exp.DTypeLINESTRING:      true,
	exp.DTypeMULTILINESTRING: true,
	exp.DTypePOLYGON:         true,
	exp.DTypeMULTIPOLYGON:    true,
}

// clickhouseIsTypeCheckNullable mirrors DataType.is_type(*dtypes,
// check_nullable=True) on a DataType node: an explicitly nullable type never
// matches a plain target type.
func clickhouseIsTypeCheckNullable(e *exp.Expression, dtypes map[exp.DType]bool) bool {
	if e == nil || truthyValue(e.Get("nullable")) {
		return false
	}
	dt, ok := e.Get("this").(exp.DType)
	return ok && dtypes[dt]
}

func init() {
	RegisterDialect("clickhouse", map[exp.Kind]handler{
		// TRANSFORMS
		exp.AnyValue:       renameFunc("any"),
		exp.ApproxDistinct: renameFunc("uniq"),
		exp.ArrayDistinct:  renameFunc("arrayDistinct"),
		exp.ArrayConcat:    renameFunc("arrayConcat"),
		exp.ArrayContains:  renameFunc("has"),
		exp.ArrayFilter: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("arrayFilter", e.Get("expression"), e.Get("this"))
		},
		exp.ArrayRemove:     removeFromArrayUsingFilter,
		exp.ArrayReverse:    renameFunc("arrayReverse"),
		exp.ArraySlice:      renameFunc("arraySlice"),
		exp.ArraySum:        renameFunc("arraySum"),
		exp.ArrayMax:        renameFunc("arrayMax"),
		exp.ArrayMin:        renameFunc("arrayMin"),
		exp.ArgMax:          argMaxOrMinNoCount("argMax"),
		exp.ArgMin:          argMaxOrMinNoCount("argMin"),
		exp.Array:           inlineArraySQL,
		exp.CityHash64:      renameFunc("cityHash64"),
		exp.CastToStrType:   renameFunc("CAST"),
		exp.CurrentDatabase: renameFunc("CURRENT_DATABASE"),
		exp.CurrentSchemas:  renameFunc("CURRENT_SCHEMAS"),
		exp.CountIf:         renameFunc("countIf"),
		exp.CosineDistance:  renameFunc("cosineDistance"),
		exp.CompressColumnConstraint: func(g *Generator, e *exp.Expression) string {
			return "CODEC(" + g.expressions(e, exprsOpts{Key: "this", Flat: true}) + ")"
		},
		exp.ComputedColumnConstraint: func(g *Generator, e *exp.Expression) string {
			keyword := "ALIAS"
			if truthyValue(e.Get("persisted")) {
				keyword = "MATERIALIZED"
			}
			return keyword + " " + g.sql(e, "this")
		},
		exp.CurrentDate: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("CURRENT_DATE")
		},
		exp.CurrentVersion:  renameFunc("VERSION"),
		exp.DateAdd:         clickhouseDatetimeDeltaSQL("DATE_ADD"),
		exp.DateDiff:        clickhouseDatetimeDeltaSQL("DATE_DIFF"),
		exp.DateStrToDate:   renameFunc("toDate"),
		exp.DateSub:         clickhouseDatetimeDeltaSQL("DATE_SUB"),
		exp.Explode:         renameFunc("arrayJoin"),
		exp.FarmFingerprint: renameFunc("farmFingerprint64"),
		exp.Final: func(g *Generator, e *exp.Expression) string {
			return g.sql(e, "this") + " FINAL"
		},
		exp.IsNan:                 renameFunc("isNaN"),
		exp.JarowinklerSimilarity: jarowinklerSimilarity("jaroWinklerSimilarity"),
		exp.JSONCast:              clickhouseJSONCastSQL,
		exp.JSONExtract:           jsonExtractSegments("JSONExtractString", false, ""),
		exp.JSONExtractScalar:     jsonExtractSegments("JSONExtractString", false, ""),
		exp.JSONPathKey:           jsonPathKeyOnlyName,
		exp.JSONPathRoot: func(g *Generator, e *exp.Expression) string {
			return ""
		},
		exp.Length: lengthOrCharLengthSQL,
		exp.Map:    clickhouseMapSQL,
		exp.Median: renameFunc("median"),
		exp.Nullif: renameFunc("nullIf"),
		exp.PartitionedByProperty: func(g *Generator, e *exp.Expression) string {
			return "PARTITION BY " + g.sql(e, "this")
		},
		exp.Pivot:    noPivotSQL,
		exp.Quantile: clickhouseQuantileSQL,
		exp.RegexpLike: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("match", e.Get("this"), e.Get("expression"))
		},
		exp.Rand:              renameFunc("randCanonical"),
		exp.StartsWith:        renameFunc("startsWith"),
		exp.Struct:            renameFunc("tuple"),
		exp.Trunc:             renameFunc("trunc"),
		exp.EndsWith:          renameFunc("endsWith"),
		exp.EuclideanDistance: renameFunc("L2Distance"),
		exp.StrPosition: func(g *Generator, e *exp.Expression) string {
			return strpositionSQL(g, e, "POSITION", true, false, false)
		},
		exp.TimeToStr: func(g *Generator, e *exp.Expression) string {
			this := e.This()
			if this.Is(exp.TsOrDsToTimestamp) {
				this = this.This()
			}
			var format any
			if s := g.formatTime(e); s != "" {
				format = s
			}
			return g.funcSQL("formatDateTime", this, format, e.Get("zone"))
		},
		exp.TimeStrToTime: clickhouseTimeStrToTimeSQL,
		exp.TimestampAdd:  clickhouseDatetimeDeltaSQL("TIMESTAMP_ADD"),
		exp.TimestampSub:  clickhouseDatetimeDeltaSQL("TIMESTAMP_SUB"),
		exp.Typeof:        renameFunc("toTypeName"),
		exp.VarMap:        clickhouseMapSQL,
		exp.Xor: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("xor", e.Get("this"), e.Get("expression"))
		},
		exp.MD5Digest: renameFunc("MD5"),
		exp.MD5: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("LOWER", g.funcSQL("HEX", g.funcSQL("MD5", e.Get("this"))))
		},
		exp.SHA:        renameFunc("SHA1"),
		exp.SHA1Digest: renameFunc("SHA1"),
		exp.SHA2:       sha256SQL,
		exp.SHA2Digest: sha2DigestSQL,
		exp.Split: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("splitByString", e.Get("expression"), e.Get("this"), e.Get("limit"))
		},
		exp.RegexpSplit: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("splitByRegexp", e.Get("expression"), e.Get("this"), e.Get("limit"))
		},
		exp.UnixToTime: clickhouseUnixToTimeSQL,
		exp.Trim: func(g *Generator, e *exp.Expression) string {
			return trimSQLDlh(g, e, "BOTH")
		},
		exp.Variance:              renameFunc("varSamp"),
		exp.SchemaCommentProperty: (*Generator).nakedProperty,
		exp.Stddev:                renameFunc("stddevSamp"),
		exp.Chr:                   renameFunc("CHAR"),
		exp.Lag: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("lagInFrame", e.Get("this"), e.Get("offset"), e.Get("default"))
		},
		exp.Lead: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("leadInFrame", e.Get("this"), e.Get("offset"), e.Get("default"))
		},
		exp.Levenshtein: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "ins_cost", "del_cost", "sub_cost", "max_dist")
			return renameFunc("editDistance")(g, e)
		},
		exp.ParseDatetime: renameFunc("parseDateTime"),

		// Method overrides
		exp.GroupConcat:           clickhouseGroupConcatSQL,
		exp.Offset:                clickhouseOffsetSQL,
		exp.StrToDate:             clickhouseStrToDateSQL,
		exp.Cast:                  clickhouseCastSQL,
		exp.TryCast:               clickhouseTryCastSQL,
		exp.JSONPathSubscript:     clickhouseJSONPathSubscriptSQL,
		exp.LikeProperty:          clickhouseLikePropertySQL,
		exp.EQ:                    clickhouseEQSQL,
		exp.NEQ:                   clickhouseNEQSQL,
		exp.RegexpILike:           clickhouseRegexpILikeSQL,
		exp.DataType:              clickhouseDatatypeSQL,
		exp.CTE:                   clickhouseCTESQL,
		exp.Placeholder:           clickhousePlaceholderSQL,
		exp.OnCluster:             clickhouseOnClusterSQL,
		exp.Create:                clickhouseCreateSQL,
		exp.PreWhere:              clickhousePrewhereSQL,
		exp.IndexColumnConstraint: clickhouseIndexColumnConstraintSQL,
		exp.Partition:             clickhousePartitionSQL,
		exp.PartitionId:           clickhousePartitionIdSQL,
		exp.ReplacePartition:      clickhouseReplacePartitionSQL,
		exp.ProjectionDef:         clickhouseProjectionDefSQL,
		exp.NestedJSONSelect:      clickhouseNestedJSONSelectSQL,
		exp.Is:                    clickhouseIsSQL,
		exp.In:                    clickhouseInSQL,
		exp.Not:                   clickhouseNotSQL,
		exp.Values:                clickhouseValuesSQL,
		exp.TimestampTrunc:        clickhouseTimestampTruncSQL,
		exp.DateTrunc:             clickhouseTimestampTruncSQL,
	}, GenVirtual{
		AfterLimitModifiers: clickhouseAfterLimitModifiers,
		CreateableSQL:       clickhouseCreateableSQL,
	})
}

// groupconcat_sql
func clickhouseGroupConcatSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	separator := e.GetExpr("separator")

	if this.Is(exp.Limit) && this.This() != nil {
		limit := this
		this = limit.This().Pop()
		return g.sql(exp.New(exp.ParameterizedAgg,
			"this", "groupConcat",
			"params", []any{this},
			"expressions", []any{separator, limit.Expr()},
		))
	}

	if separator != nil {
		return g.sql(exp.New(exp.ParameterizedAgg,
			"this", "groupConcat",
			"params", []any{this},
			"expressions", []any{separator},
		))
	}

	return g.funcSQL("groupConcat", this)
}

// offset_sql
func clickhouseOffsetSQL(g *Generator, e *exp.Expression) string {
	offset := g.offsetSQL(e)

	// OFFSET ... FETCH syntax requires a "ROW" or "ROWS" keyword
	// https://clickhouse.com/docs/sql-reference/statements/select/offset
	parent := e.Parent()
	if parent.Is(exp.Select) && parent.GetExpr("limit").Is(exp.Fetch) {
		offset += " ROWS"
	}

	return offset
}

// strtodate_sql
func clickhouseStrToDateSQL(g *Generator, e *exp.Expression) string {
	strtodateSQL := g.functionFallbackSQL(e)

	if !e.Parent().Is(exp.Cast) {
		// StrToDate returns DATEs in other dialects (eg. postgres), so this
		// branch aims to improve the transpilation to clickhouse
		return clickhouseCastSQL(g, dlhCastType(e, exp.DTypeDATE, g.settings.TypeMapping, true))
	}

	return strtodateSQL
}

// cast_sql
func clickhouseCastSQL(g *Generator, e *exp.Expression) string {
	this := e.This()

	if this.Is(exp.StrToDate) {
		to := e.GetExpr("to")
		if dt, ok := to.Get("this").(exp.DType); ok && dt == exp.DTypeDATETIME &&
			len(to.GetList("expressions")) == 0 && to.Get("nullable") == nil {
			return g.sql(this)
		}
	}

	return g.castSQL(e)
}

// trycast_sql
func clickhouseTryCastSQL(g *Generator, e *exp.Expression) string {
	dtype := e.GetExpr("to")
	if !clickhouseIsTypeCheckNullable(dtype, clickhouseNonNullableTypes) {
		// Casting x into Nullable(T) appears to behave similarly to
		// TRY_CAST(x AS T)
		dtype.Set("nullable", true)
	}

	return g.castSQL(e)
}

// _jsonpathsubscript_sql
func clickhouseJSONPathSubscriptSQL(g *Generator, e *exp.Expression) string {
	this := g.jsonPathPart(e.Get("this"))
	if n, err := strconv.Atoi(this); err == nil {
		return strconv.Itoa(n + 1)
	}
	return this
}

// likeproperty_sql
func clickhouseLikePropertySQL(g *Generator, e *exp.Expression) string {
	return "AS " + g.sql(e, "this")
}

// _any_to_has
func clickhouseAnyToHas(g *Generator, e *exp.Expression, deflt handler, prefix string) string {
	var arr, this *exp.Expression
	if e.This().Is(exp.Any) {
		arr = e.This()
		this = e.Expr()
	} else if e.Expr().Is(exp.Any) {
		arr = e.Expr()
		this = e.This()
	} else {
		return deflt(g, e)
	}

	return prefix + g.funcSQL("has", arr.This().Unnest(), this)
}

// eq_sql
func clickhouseEQSQL(g *Generator, e *exp.Expression) string {
	return clickhouseAnyToHas(g, e, (*Generator).eqSQL, "")
}

// neq_sql
func clickhouseNEQSQL(g *Generator, e *exp.Expression) string {
	return clickhouseAnyToHas(g, e, (*Generator).neqSQL, "NOT ")
}

// regexpilike_sql — manually add a flag to make the search case-insensitive
func clickhouseRegexpILikeSQL(g *Generator, e *exp.Expression) string {
	regex := g.funcSQL("CONCAT", "'(?i)'", e.Get("expression"))
	return g.funcSQL("match", e.Get("this"), regex)
}

// datatype_sql
func clickhouseDatatypeSQL(g *Generator, e *exp.Expression) string {
	// String is the standard ClickHouse type, every other variant is just an
	// alias. Additionally, any supplied length parameter will be ignored.
	//
	// https://clickhouse.com/docs/en/sql-reference/data-types/string
	var dtype string
	if dt, ok := e.Get("this").(exp.DType); ok && clickhouseStringTypeMapping[dt] {
		dtype = "String"
	} else {
		dtype = g.datatypeSQL(e)
	}

	// This section changes the type to `Nullable(...)` if the following
	// conditions hold:
	// - It's marked as nullable - this ensures we won't wrap ClickHouse types
	//   with `Nullable` and change their semantics
	// - It's not the key type of a `Map`. This is because ClickHouse enforces
	//   the following constraint: "Type of Map key must be a type, that can be
	//   represented by integer or String or FixedString (possibly
	//   LowCardinality) or UUID or IPv6"
	// - It's not a composite type, e.g. `Nullable(Array(...))` is not valid
	parent := e.Parent()
	nullable, nullableSet := e.Get("nullable").(bool)
	parentIsMapKey := parent.Is(exp.DataType) &&
		clickhouseIsTypeCheckNullable(parent, map[exp.DType]bool{exp.DTypeMAP: true}) &&
		e.Index() == 0
	if (nullableSet && nullable) ||
		(!nullableSet &&
			!parentIsMapKey &&
			!clickhouseIsTypeCheckNullable(e, clickhouseNonNullableTypes)) {
		dtype = "Nullable(" + dtype + ")"
	}

	return dtype
}

// cte_sql
func clickhouseCTESQL(g *Generator, e *exp.Expression) string {
	if truthyValue(e.Get("scalar")) {
		this := g.sql(e, "this")
		alias := g.sql(e, "alias")
		return this + " AS " + alias
	}

	return g.cteSQL(e)
}

// after_limit_modifiers
func clickhouseAfterLimitModifiers(g *Generator, e *exp.Expression) []string {
	parts := g.afterLimitModifiersBase(e)

	settings := ""
	if truthyValue(e.Get("settings")) {
		settings = g.seg("SETTINGS ", " ") + g.expressions(e, exprsOpts{Key: "settings", Flat: true})
	}
	format := ""
	if truthyValue(e.Get("format")) {
		format = g.seg("FORMAT ", " ") + g.sql(e, "format")
	}

	return append(parts, settings, format)
}

// placeholder_sql
func clickhousePlaceholderSQL(g *Generator, e *exp.Expression) string {
	return "{" + e.Name() + ": " + g.sql(e, "kind") + "}"
}

// oncluster_sql
func clickhouseOnClusterSQL(g *Generator, e *exp.Expression) string {
	return "ON CLUSTER " + g.sql(e, "this")
}

// createable_sql
func clickhouseCreateableSQL(g *Generator, e *exp.Expression, locations map[string][]*exp.Expression) string {
	if clickhouseOnClusterTargets[strings.ToUpper(e.Text("kind"))] && len(locations["POST_NAME"]) > 0 {
		target := e
		if e.This().Is(exp.Schema) {
			target = e.This()
		}
		thisName := g.sql(target, "this")

		var props []string
		for _, prop := range locations["POST_NAME"] {
			props = append(props, g.sql(prop))
		}
		thisProperties := strings.Join(props, " ")

		thisSchema := g.schemaColumnsSQL(e.This())
		if thisSchema != "" {
			thisSchema = g.sep(" ") + thisSchema
		}

		return thisName + g.sep(" ") + thisProperties + thisSchema
	}

	return g.createableSQLBase(e, locations)
}

// create_sql
func clickhouseCreateSQL(g *Generator, e *exp.Expression) string {
	// The comment property comes last in CTAS statements, i.e. after the query
	query := e.Expr()
	var commentProp *exp.Expression
	if query.Is(exp.Query) {
		commentProp = e.Find(exp.SchemaCommentProperty)
		if commentProp != nil {
			commentProp.Pop()
			query.Replace(exp.New(exp.Paren, "this", query.Copy()))
		}
	}

	createSQL := g.createSQL(e)

	commentSQL := g.sql(commentProp)
	if commentSQL != "" {
		commentSQL = " " + commentSQL
	}

	return createSQL + commentSQL
}

// prewhere_sql
func clickhousePrewhereSQL(g *Generator, e *exp.Expression) string {
	this := g.indentSQL(g.sql(e, "this"), 0, nil, false, false)
	return g.seg("PREWHERE", " ") + g.sep(" ") + this
}

// indexcolumnconstraint_sql
func clickhouseIndexColumnConstraintSQL(g *Generator, e *exp.Expression) string {
	this := g.sql(e, "this")
	if this != "" {
		this = " " + this
	}
	expr := g.sql(e, "expression")
	if expr != "" {
		expr = " " + expr
	}
	indexType := g.sql(e, "index_type")
	if indexType != "" {
		indexType = " TYPE " + indexType
	}
	granularity := g.sql(e, "granularity")
	if granularity != "" {
		granularity = " GRANULARITY " + granularity
	}

	return "INDEX" + this + expr + indexType + granularity
}

// partition_sql
func clickhousePartitionSQL(g *Generator, e *exp.Expression) string {
	return "PARTITION " + g.expressions(e, exprsOpts{Flat: true})
}

// partitionid_sql
func clickhousePartitionIdSQL(g *Generator, e *exp.Expression) string {
	return "ID " + g.sql(e.This())
}

// replacepartition_sql
func clickhouseReplacePartitionSQL(g *Generator, e *exp.Expression) string {
	return "REPLACE " + g.sql(e.Expr()) + " FROM " + g.sql(e, "source")
}

// projectiondef_sql
func clickhouseProjectionDefSQL(g *Generator, e *exp.Expression) string {
	return "PROJECTION " + g.sql(e.This()) + " " + g.wrap(e.Expr())
}

// nestedjsonselect_sql
func clickhouseNestedJSONSelectSQL(g *Generator, e *exp.Expression) string {
	return g.sql(e, "this") + ".^" + g.sql(e, "expression")
}

// is_sql
func clickhouseIsSQL(g *Generator, e *exp.Expression) string {
	isSQL := g.isSQL(e)

	if e.Parent().Is(exp.Not) {
		// value IS NOT NULL -> NOT (value IS NULL)
		isSQL = g.wrap(isSQL)
	}

	return isSQL
}

// in_sql
func clickhouseInSQL(g *Generator, e *exp.Expression) string {
	inSQL := g.inSQL(e)

	if e.Parent().Is(exp.Not) && truthyValue(e.Get("is_global")) {
		inSQL = strings.Replace(inSQL, "GLOBAL IN", "GLOBAL NOT IN", 1)
	}

	return inSQL
}

// not_sql
func clickhouseNotSQL(g *Generator, e *exp.Expression) string {
	if e.This().Is(exp.In) {
		if truthyValue(e.This().Get("is_global")) {
			// let `GLOBAL IN` child interpose `NOT`
			return g.sql(e, "this")
		}

		e.Set("this", exp.New(exp.Paren, "this", e.This()))
	}

	return g.notSQL(e)
}

// values_sql — if the VALUES clause contains tuples of expressions, we need
// to treat it as a table since Clickhouse will automatically alias it as such.
func clickhouseValuesSQL(g *Generator, e *exp.Expression) string {
	alias := e.GetExpr("alias")

	valuesAsTable := true
	if alias != nil && truthyValue(alias.Get("columns")) && len(e.Expressions()) > 0 {
		valuesAsTable = false
		for _, value := range e.Expressions()[0].Expressions() {
			if value.Is(exp.Tuple) {
				valuesAsTable = true
				break
			}
		}
	}

	return g.valuesSQL(e, valuesAsTable)
}

// timestamptrunc_sql (also used for exp.DateTrunc via datetrunc_sql)
func clickhouseTimestampTruncSQL(g *Generator, e *exp.Expression) string {
	unit := unitToStr(e, "")
	// https://clickhouse.com/docs/whats-new/changelog/2023#improvement
	if g.versionLess(23, 12) && unit != nil && unit.IsString() {
		unit = dlhStr(strings.ToLower(unit.Name()))
	}
	return g.funcSQL("dateTrunc", unit, e.Get("this"), e.Get("zone"))
}
