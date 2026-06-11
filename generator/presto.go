// Port of sqlglot/generators/presto.py (PrestoGenerator): module-level
// helpers, TRANSFORMS lambdas and method overrides. All class-level data
// tables are generated in settings_gen.go; only functions are ported here.

package generator

import (
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/dialect"
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/optimizer"
	"github.com/jonathan-fulton/sqlglot-go/timefmt"
	"github.com/jonathan-fulton/sqlglot-go/transforms"
)

// prestoIntegerTypes mirrors exp.DataType.INTEGER_TYPES.
var prestoIntegerTypes = map[exp.DType]bool{
	exp.DTypeBIGINT: true, exp.DTypeINT: true, exp.DTypeINT128: true,
	exp.DTypeINT256: true, exp.DTypeMEDIUMINT: true, exp.DTypeSMALLINT: true,
	exp.DTypeTINYINT: true, exp.DTypeUBIGINT: true, exp.DTypeUINT: true,
	exp.DTypeUINT128: true, exp.DTypeUINT256: true, exp.DTypeUMEDIUMINT: true,
	exp.DTypeUSMALLINT: true, exp.DTypeUTINYINT: true, exp.DTypeBIT: true,
}

// _initcap_sql
func prestoInitcapSQL(g *Generator, e *exp.Expression) string {
	delimiters := e.Expr()
	if delimiters != nil && !(delimiters.IsString() &&
		delimiters.GetString("this") == g.flags.InitcapDefaultDelimiterChars) {
		g.unsupported("INITCAP does not support custom delimiters")
	}

	regex := `(\w)(\w*)`
	return "REGEXP_REPLACE(" + g.sql(e, "this") + ", '" + regex + "', x -> UPPER(x[1]) || LOWER(x[2]))"
}

// _no_sort_array
func prestoNoSortArray(g *Generator, e *exp.Expression) string {
	var comparator any
	if asc := e.GetExpr("asc"); asc != nil && asc.IsExactly(exp.Boolean) && !truthyValue(asc.Get("this")) {
		comparator = "(a, b) -> CASE WHEN a < b THEN 1 WHEN a > b THEN -1 ELSE 0 END"
	}
	return g.funcSQL("ARRAY_SORT", e.Get("this"), comparator)
}

// prestoStripIdentifiers mirrors Python's
// expression.transform(lambda n: n.name if isinstance(n, exp.Identifier) else n, copy=False):
// every Identifier node argument is replaced by its raw name string, so the
// generator emits it verbatim (no quoting).
func prestoStripIdentifiers(e *exp.Expression) {
	for _, key := range e.ArgKeys() {
		switch v := e.Get(key).(type) {
		case *exp.Expression:
			if v == nil {
				continue
			}
			if v.Is(exp.Identifier) {
				e.Set(key, v.Name())
			} else {
				prestoStripIdentifiers(v)
			}
		case []any:
			items := make([]any, len(v))
			for i, item := range v {
				if x, ok := item.(*exp.Expression); ok && x != nil {
					if x.Is(exp.Identifier) {
						items[i] = x.Name()
						continue
					}
					prestoStripIdentifiers(x)
				}
				items[i] = item
			}
			e.Set(key, items)
		}
	}
}

// _schema_sql
func prestoSchemaSQL(g *Generator, e *exp.Expression) string {
	if e.Parent().Is(exp.PartitionedByProperty) {
		// Any columns in the ARRAY[] string literals should not be quoted
		prestoStripIdentifiers(e)

		var partitionExprs []any
		for _, item := range e.GetList("expressions") {
			var sql string
			switch c := item.(type) {
			case string:
				// stripped top-level Identifier (Python: self.sql(str) is identity)
				sql = c
			case *exp.Expression:
				if c.Is(exp.Func, exp.Property) {
					sql = g.sql(c)
				} else {
					sql = g.sql(c, "this")
				}
			}
			partitionExprs = append(partitionExprs, dlhStr(sql))
		}
		return g.sql(exp.New(exp.Array, "expressions", partitionExprs))
	}

	if e.Parent() != nil {
		for _, schema := range e.Parent().FindAll(exp.Schema) {
			if schema == e {
				continue
			}

			columnDefs := schema.FindAll(exp.ColumnDef)
			if len(columnDefs) > 0 && schema.Parent().Is(exp.Property) {
				for _, cd := range columnDefs {
					e.Append("expressions", cd.Copy())
				}
			}
		}
	}

	return g.schemaSQL(e)
}

// _quantile_sql
func prestoQuantileSQL(g *Generator, e *exp.Expression) string {
	g.unsupported("Presto does not support exact quantiles")
	return g.funcSQL("APPROX_PERCENTILE", e.Get("this"), e.Get("quantile"))
}

// prestoFormatTimeArg mirrors Python's None-dropping self.format_time(e)
// argument ("" becomes nil so func() skips it).
func prestoFormatTimeArg(g *Generator, e *exp.Expression) any {
	if s := g.formatTime(e); s != "" {
		return s
	}
	return nil
}

// _str_to_time_sql
func prestoStrToTimeSQL(g *Generator, e *exp.Expression) string {
	return g.funcSQL("DATE_PARSE", e.Get("this"), prestoFormatTimeArg(g, e))
}

// _ts_or_ds_to_date_sql
func prestoTsOrDsToDateSQL(g *Generator, e *exp.Expression) string {
	timeFormat := g.formatTime(e)
	if timeFormat != "" && timeFormat != g.flags.TimeFormat && timeFormat != g.flags.DateFormat {
		return "CAST(" + prestoStrToTimeSQL(g, e) + " AS DATE)"
	}
	return g.sql(dlhCastType(
		dlhCastType(e.This(), exp.DTypeTIMESTAMP, f3BaseTypeMapping, true),
		exp.DTypeDATE, f3BaseTypeMapping, true,
	))
}

// _ts_or_ds_add_sql
func prestoTsOrDsAddSQL(g *Generator, e *exp.Expression) string {
	e = tsOrDsAddCast(e)
	unit := unitToStr(e, "DAY")
	return g.funcSQL("DATE_ADD", unit, e.Get("expression"), e.Get("this"))
}

// _ts_or_ds_diff_sql
func prestoTsOrDsDiffSQL(g *Generator, e *exp.Expression) string {
	this := dlhCastType(e.This(), exp.DTypeTIMESTAMP, f3BaseTypeMapping, true)
	expr := dlhCastType(e.Expr(), exp.DTypeTIMESTAMP, f3BaseTypeMapping, true)
	unit := unitToStr(e, "DAY")
	return g.funcSQL("DATE_DIFF", unit, expr, this)
}

// _first_last_sql: Trino doesn't support FIRST / LAST as functions, but
// they're valid in the context of MATCH_RECOGNIZE, so we need to preserve
// them in that case. In all other cases they're converted into an ARBITRARY
// call.
func prestoFirstLastSQL(g *Generator, e *exp.Expression) string {
	if ancestor := e.FindAncestor(exp.MatchRecognize, exp.Select); ancestor.Is(exp.MatchRecognize) {
		return g.functionFallbackSQL(e)
	}

	return renameFunc("ARBITRARY")(g, e)
}

// _unix_to_time_sql
func prestoUnixToTimeSQL(g *Generator, e *exp.Expression) string {
	scale := e.GetExpr("scale")
	timestamp := g.sql(e, "this")
	// scale in (None, exp.UnixToTime.SECONDS) — SECONDS is Literal.number(0)
	if scale == nil || postgresPyEq(scale, dlhNum("0")) {
		return renameFunc("FROM_UNIXTIME")(g, e)
	}

	return "FROM_UNIXTIME(CAST(" + timestamp + " AS DOUBLE) / POW(10, " + g.sql(scale) + "))"
}

// _to_int (Python annotates with optimizer.annotate_types; literal/cast-only
// behavior via dlhExprType — unknowns are cast like annotate's UNKNOWN type)
func prestoToInt(g *Generator, e *exp.Expression) *exp.Expression {
	if t := f3ExprType(e); !prestoIntegerTypes[t] {
		return dlhCastType(e, exp.DTypeBIGINT, f3BaseTypeMapping, true)
	}
	return e
}

// _date_delta_sql
func prestoDateDeltaSQL(name string, negateInterval bool) handler {
	return func(g *Generator, e *exp.Expression) string {
		interval := prestoToInt(g, e.Expr())
		var arg any = interval
		if negateInterval {
			arg = f4Binop(exp.Mul, interval, dlhNum("-1"))
		}
		return g.funcSQL(name, unitToStr(e, "DAY"), arg, e.Get("this"))
	}
}

// _explode_to_unnest_sql (exp.Lateral)
func prestoExplodeToUnnestSQL(g *Generator, e *exp.Expression) string {
	explode := e.This()
	if explode.Is(exp.Explode) {
		explodedType := explode.This().Type()
		alias := e.GetExpr("alias")

		// This attempts a best-effort transpilation of LATERAL VIEW EXPLODE on a struct array
		if alias.Is(exp.TableAlias) && explodedType != nil &&
			f3IsType(explodedType, exp.DTypeARRAY) &&
			len(explodedType.Expressions()) > 0 &&
			f3IsType(explodedType.Expressions()[0], exp.DTypeSTRUCT) {
			// When unnesting a ROW in Presto, it produces N columns, so we need to fix the alias
			var columns []any
			for _, c := range explodedType.Expressions()[0].Expressions() {
				columns = append(columns, c.This().Copy())
			}
			alias.Set("columns", columns)
		}
	} else if explode.Is(exp.Inline) {
		explode.Replace(exp.New(exp.Explode, "this", explode.This().Copy()))
	}

	return explodeToUnnestSQL(g, e)
}

// amend_exploded_column_table
func prestoAmendExplodedColumnTable(expression *exp.Expression) *exp.Expression {
	// We check for expression.type because the columns can be amended only if types were inferred
	if expression.Is(exp.Select) && expression.Type() != nil {
		for _, lateral := range exp.ExprList(expression.GetList("laterals")) {
			alias := lateral.GetExpr("alias")
			if !lateral.This().Is(exp.Explode) || !alias.Is(exp.TableAlias) ||
				len(alias.GetList("columns")) != 1 {
				continue
			}

			newTable := alias.This()
			oldTable := strings.ToLower(exp.ExprList(alias.GetList("columns"))[0].Name())

			// When transpiling a LATERAL VIEW EXPLODE Spark query, the exploded fields may be qualified
			// with the struct column, resulting in invalid Presto references that need to be amended
			for _, column := range optimizer.FindAllInScope(expression, exp.Column) {
				if strings.ToLower(column.Text("db")) == oldTable {
					db := column.GetExpr("db")
					db.Pop()
					column.Set("table", db)
				} else if strings.ToLower(column.Text("table")) == oldTable {
					column.Set("table", newTable.Copy())
				} else if strings.ToLower(column.Name()) == oldTable && column.Parent().Is(exp.Dot) {
					column.Parent().Replace(exp.NewColumn(column.Parent().Expr(), newTable, nil, nil))
				}
			}
		}
	}

	return expression
}

// extract_sql
func prestoExtractSQL(g *Generator, e *exp.Expression) string {
	datePart := e.Name()

	if !strings.HasPrefix(datePart, "EPOCH") {
		return g.extractSQL(e)
	}

	scale := ""
	switch datePart {
	case "EPOCH_MILLISECOND":
		scale = "1000"
	case "EPOCH_MICROSECOND":
		scale = "1000000"
	case "EPOCH_NANOSECOND":
		scale = "1000000000"
	}

	value := e.Expr()

	ts := dlhCastType(value, exp.DTypeTIMESTAMP, f3BaseTypeMapping, true)
	toUnix := exp.New(exp.TimeToUnix, "this", ts)

	if scale != "" {
		toUnix = exp.New(exp.Mul, "this", toUnix, "expression", dlhNum(scale))
	}

	return g.sql(toUnix)
}

// jsonformat_sql (Python annotates with optimizer.annotate_types; here only
// pre-annotated/cast/literal type info is consulted)
func prestoJSONFormatSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	isJSON := truthyValue(e.Get("is_json"))

	if this != nil && !isJSON && !f3IsType(this, exp.DTypeJSON) {
		this.Replace(dlhCastType(this, exp.DTypeJSON, f3BaseTypeMapping, true))
	}

	return g.functionFallbackSQL(e)
}

// md5_sql (Python annotates with optimizer.annotate_types; literal/cast-only
// behavior via f3ExprType)
func prestoMD5SQL(g *Generator, e *exp.Expression) string {
	var this any = e.This()

	if dlhGenTextTypes[f3ExprType(e.This())] {
		this = exp.New(exp.Encode, "this", this, "charset", dlhStr("utf-8"))
	}

	return g.funcSQL("LOWER", g.funcSQL("TO_HEX", g.funcSQL("MD5", g.sql(this))))
}

// strtounix_sql
func prestoStrToUnixSQL(g *Generator, e *exp.Expression) string {
	// Since `TO_UNIXTIME` requires a `TIMESTAMP`, we need to parse the argument into one.
	// To do this, we first try to `DATE_PARSE` it, but since this can fail when there's a
	// timezone involved, we wrap it in a `TRY` call and use `PARSE_DATETIME` as a fallback,
	// which seems to be using the same time mapping as Hive, as per:
	// https://joda-time.sourceforge.net/apidocs/org/joda/time/format/DateTimeFormat.html
	this := e.This()
	valueAsText := dlhCastType(this, exp.DTypeTEXT, f3BaseTypeMapping, true)
	valueAsTimestamp := this
	if this.IsString() {
		valueAsTimestamp = dlhCastType(this, exp.DTypeTIMESTAMP, f3BaseTypeMapping, true)
	}

	parseWithoutTz := g.funcSQL("DATE_PARSE", valueAsText, g.formatTime(e))

	formattedValue := g.funcSQL("DATE_FORMAT", valueAsTimestamp, g.formatTime(e))
	parseWithTz := g.funcSQL("PARSE_DATETIME", formattedValue,
		timefmt.FormatTime(g.sql(e, "format"), dialect.FlagsFor("hive").InverseTimeMapping))
	coalesced := g.funcSQL("COALESCE", g.funcSQL("TRY", parseWithoutTz), parseWithTz)
	return g.funcSQL("TO_UNIXTIME", coalesced)
}

// bracket_sql
func prestoBracketSQL(g *Generator, e *exp.Expression) string {
	if truthyValue(e.Get("safe")) {
		return bracketToElementAtSQL(g, e)
	}
	return g.bracketSQL(e)
}

// f3ExprType mirrors parser-side dlhExprType for the generator package: the
// DType of an expression as far as it is known without optimizer
// annotation (already-annotated types, cast targets, literals plus the
// arg-propagating annotators of typing/presto.py for literal-only trees).
func f3ExprType(e *exp.Expression) exp.DType {
	if e == nil {
		return ""
	}
	if t := e.Type(); t != nil {
		if dt, ok := t.Get("this").(exp.DType); ok {
			return dt
		}
	}
	switch {
	case e.IsExactly(exp.Literal):
		if e.IsString() {
			return exp.DTypeVARCHAR
		}
		if !strings.ContainsAny(e.Name(), ".eE") {
			return exp.DTypeINT
		}
		return exp.DTypeDOUBLE
	case e.IsExactly(exp.Neg, exp.Paren, exp.Floor, exp.Ceil, exp.Round, exp.Sign):
		// _annotate_by_args(e, "this")
		return f3ExprType(e.This())
	case e.IsExactly(exp.Add, exp.Sub, exp.Mul, exp.Mod):
		// binary coercion over the operand types (literal-only subset)
		left, right := f3ExprType(e.This()), f3ExprType(e.Expr())
		if left == "" || right == "" {
			return ""
		}
		if left == exp.DTypeDOUBLE || right == exp.DTypeDOUBLE {
			return exp.DTypeDOUBLE
		}
		if left == right {
			return left
		}
		return ""
	}
	return ""
}

// dlhGenTextTypes mirrors exp.DataType.TEXT_TYPES.
var dlhGenTextTypes = map[exp.DType]bool{
	exp.DTypeCHAR:     true,
	exp.DTypeNCHAR:    true,
	exp.DTypeNVARCHAR: true,
	exp.DTypeTEXT:     true,
	exp.DTypeVARCHAR:  true,
	exp.DTypeNAME:     true,
}

// struct_sql (Python annotates with optimizer.annotate_types; literal-only
// behavior via f3ExprType for PropertyEQ values)
func prestoStructSQL(g *Generator, e *exp.Expression) string {
	var values []string
	var schema []string
	unknownType := false

	exprs := e.Expressions()
	for _, x := range exprs {
		if x.Is(exp.PropertyEQ) {
			var dt exp.DType
			var typeSQL string
			if t := x.Type(); t != nil {
				dt, _ = t.Get("this").(exp.DType)
				typeSQL = g.sql(t)
			} else if dt = f3ExprType(x.Expr()); dt != "" {
				typeSQL = g.sql(dlhDataType(dt))
			}
			if dt == "" || dt == exp.DTypeUNKNOWN {
				unknownType = true
			} else {
				schema = append(schema, g.sql(x, "this")+" "+typeSQL)
			}
			values = append(values, g.sql(x, "expression"))
		} else {
			values = append(values, g.sql(x))
		}
	}

	size := len(exprs)

	if size == 0 || len(schema) != size {
		if unknownType {
			g.unsupported("Cannot convert untyped key-value definitions (try annotate_types).")
		}
		args := make([]any, len(values))
		for i, v := range values {
			args[i] = v
		}
		return g.funcSQL("ROW", args...)
	}
	return "CAST(ROW(" + strings.Join(values, ", ") + ") AS ROW(" + strings.Join(schema, ", ") + "))"
}

// interval_sql
func prestoIntervalSQL(g *Generator, e *exp.Expression) string {
	if e.This() != nil && strings.HasPrefix(strings.ToUpper(e.Text("unit")), "WEEK") {
		return "(" + e.This().Name() + " * INTERVAL '7' DAY)"
	}
	return g.intervalSQL(e)
}

// transaction_sql
func prestoTransactionSQL(g *Generator, e *exp.Expression) string {
	modes := ""
	if list := e.GetList("modes"); len(list) > 0 {
		var parts []string
		for _, m := range list {
			parts = append(parts, g.sql(m))
		}
		modes = " " + strings.Join(parts, ", ")
	}
	return "START TRANSACTION" + modes
}

// offset_limit_modifiers
func prestoOffsetLimitModifiers(g *Generator, e *exp.Expression, fetch bool, limit *exp.Expression) []string {
	return []string{
		g.sql(e, "offset"),
		g.sql(limit),
	}
}

// create_sql: Presto doesn't support CREATE VIEW with expressions
// (ex: `CREATE VIEW x (cola)` then `(cola)` is the expression),
// so we need to remove them
func prestoCreateSQL(g *Generator, e *exp.Expression) string {
	kind := e.GetString("kind")
	schema := e.This()
	if kind == "VIEW" && schema != nil && len(schema.GetList("expressions")) > 0 {
		schema.Set("expressions", nil)
	}
	return g.createSQL(e)
}

// delete_sql: Presto only supports DELETE FROM for a single table without an
// alias, so we need to remove the unnecessary parts. If the original DELETE
// statement contains more than one table to be deleted, we can't safely map
// it 1-1 to a Presto statement.
func prestoDeleteSQL(g *Generator, e *exp.Expression) string {
	tables := exp.ExprList(e.GetList("tables"))
	if len(tables) == 0 {
		tables = []*exp.Expression{e.This()}
	}
	if len(tables) > 1 {
		return g.deleteSQL(e)
	}

	table := tables[0]
	e.Set("this", table)
	e.Set("tables", nil)

	if table.Is(exp.Table) {
		if tableAlias := table.GetExpr("alias"); tableAlias != nil {
			tableAlias.Pop()
			// Python: expression.transform(unqualify_columns) (copies)
			e = transforms.UnqualifyColumns(e.Copy())
		}
	}

	return g.deleteSQL(e)
}

// jsonextract_sql
func prestoJSONExtractSQL(g *Generator, e *exp.Expression) string {
	// Python consults the runtime dialect setting
	// variant_extract_is_json_extract (default True); per-dialect runtime
	// settings are not supported in the Go port, so the default JSON_EXTRACT
	// branch is always taken.
	args := []any{e.Get("this"), e.Get("expression")}
	args = append(args, e.GetList("expressions")...)
	return g.funcSQL("JSON_EXTRACT", args...)
}

// groupconcat_sql
func prestoGroupConcatSQL(g *Generator, e *exp.Expression) string {
	return g.funcSQL("ARRAY_JOIN",
		g.funcSQL("ARRAY_AGG", e.Get("this")),
		e.Get("separator"),
	)
}

func init() {
	RegisterDialect("presto", map[exp.Kind]handler{
		// TRANSFORMS
		exp.AnyValue: renameFunc("ARBITRARY"),
		exp.ApproxQuantile: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("APPROX_PERCENTILE",
				e.Get("this"), e.Get("weight"), e.Get("quantile"), e.Get("accuracy"))
		},
		exp.ArgMax: renameFunc("MAX_BY"),
		exp.ArgMin: renameFunc("MIN_BY"),
		exp.Array: preprocessThen(func(g *Generator, e *exp.Expression) string {
			return "ARRAY[" + g.expressions(e, exprsOpts{Flat: true}) + "]"
		}, transforms.InheritStructFieldNames),
		exp.ArrayAny:       renameFunc("ANY_MATCH"),
		exp.ArrayConcat:    renameFunc("CONCAT"),
		exp.ArrayContains:  renameFunc("CONTAINS"),
		exp.ArrayToString:  renameFunc("ARRAY_JOIN"),
		exp.ArrayUniqueAgg: renameFunc("SET_AGG"),
		exp.ArraySlice:     renameFunc("SLICE"),
		exp.AtTimeZone:     renameFunc("AT_TIMEZONE"),
		exp.BitwiseAnd: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("BITWISE_AND", e.Get("this"), e.Get("expression"))
		},
		exp.BitwiseLeftShift: renameFunc("BITWISE_LEFT_SHIFT"),
		exp.BitwiseNot: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("BITWISE_NOT", e.Get("this"))
		},
		exp.BitwiseOr: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("BITWISE_OR", e.Get("this"), e.Get("expression"))
		},
		exp.BitwiseRightShift: renameFunc("BITWISE_RIGHT_SHIFT"),
		exp.BitwiseXor: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("BITWISE_XOR", e.Get("this"), e.Get("expression"))
		},
		exp.Cast: preprocessThen((*Generator).castSQL, transforms.EpochCastToTs),
		exp.CurrentTime: func(g *Generator, e *exp.Expression) string {
			return "CURRENT_TIME"
		},
		exp.CurrentTimestamp: func(g *Generator, e *exp.Expression) string {
			return "CURRENT_TIMESTAMP"
		},
		exp.CurrentUser: func(g *Generator, e *exp.Expression) string {
			return "CURRENT_USER"
		},
		exp.DateAdd: prestoDateDeltaSQL("DATE_ADD", false),
		exp.DateDiff: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("DATE_DIFF", unitToStr(e, "DAY"), e.Get("expression"), e.Get("this"))
		},
		exp.DateStrToDate: datestrtodateSQL,
		exp.DateToDi: func(g *Generator, e *exp.Expression) string {
			return "CAST(DATE_FORMAT(" + g.sql(e, "this") + ", " + g.flags.DateintFormat + ") AS INT)"
		},
		exp.DateSub: prestoDateDeltaSQL("DATE_ADD", true),
		exp.DayOfWeek: func(g *Generator, e *exp.Expression) string {
			return "((" + g.funcSQL("DAY_OF_WEEK", e.Get("this")) + " % 7) + 1)"
		},
		exp.DayOfWeekIso: renameFunc("DAY_OF_WEEK"),
		exp.Decode: func(g *Generator, e *exp.Expression) string {
			return encodeDecodeSQL(g, e, "FROM_UTF8", true)
		},
		exp.DiToDate: func(g *Generator, e *exp.Expression) string {
			return "CAST(DATE_PARSE(CAST(" + g.sql(e, "this") + " AS VARCHAR), " + g.flags.DateintFormat + ") AS DATE)"
		},
		exp.Encode: func(g *Generator, e *exp.Expression) string {
			return encodeDecodeSQL(g, e, "TO_UTF8", true)
		},
		exp.FileFormatProperty: func(g *Generator, e *exp.Expression) string {
			return "format=" + g.sql(dlhStr(e.Name()))
		},
		exp.First: prestoFirstLastSQL,
		exp.FromTimeZone: func(g *Generator, e *exp.Expression) string {
			return "WITH_TIMEZONE(" + g.sql(e, "this") + ", " + g.sql(e, "zone") + ") AT TIME ZONE 'UTC'"
		},
		exp.GenerateSeries:    sequenceSQL,
		exp.GenerateDateArray: sequenceSQL,
		exp.If:                ifSQL("IF", nil),
		exp.ILike:             noILikeSQL,
		exp.Initcap:           prestoInitcapSQL,
		exp.Last:              prestoFirstLastSQL,
		exp.LastDay: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("LAST_DAY_OF_MONTH", e.Get("this"))
		},
		exp.Lateral: prestoExplodeToUnnestSQL,
		exp.Left:    leftToSubstringSQL,
		exp.Levenshtein: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "ins_cost", "del_cost", "sub_cost", "max_dist")
			return renameFunc("LEVENSHTEIN_DISTANCE")(g, e)
		},
		exp.LogicalAnd:    renameFunc("BOOL_AND"),
		exp.LogicalOr:     renameFunc("BOOL_OR"),
		exp.Pivot:         noPivotSQL,
		exp.Quantile:      prestoQuantileSQL,
		exp.RegexpExtract: regexpExtractSQL,
		exp.RegexpExtractAll: func(g *Generator, e *exp.Expression) string {
			return regexpExtractSQL(g, e)
		},
		exp.Right:  rightToSubstringSQL,
		exp.Schema: prestoSchemaSQL,
		exp.SchemaCommentProperty: func(g *Generator, e *exp.Expression) string {
			return g.nakedProperty(e)
		},
		exp.Select: preprocessThen((*Generator).selectSQL,
			transforms.EliminateWindowClause,
			transforms.EliminateQualify,
			transforms.EliminateDistinctOn,
			transforms.ExplodeProjectionToUnnest(1),
			transforms.EliminateSemiAndAntiJoins,
			prestoAmendExplodedColumnTable,
		),
		exp.SortArray: prestoNoSortArray,
		exp.SqlSecurityProperty: func(g *Generator, e *exp.Expression) string {
			return "SECURITY " + g.sql(e.Get("this"))
		},
		exp.StrPosition: func(g *Generator, e *exp.Expression) string {
			return strpositionSQL(g, e, "STRPOS", false, true, true)
		},
		exp.StrToDate: func(g *Generator, e *exp.Expression) string {
			return "CAST(" + prestoStrToTimeSQL(g, e) + " AS DATE)"
		},
		exp.StrToMap:      renameFunc("SPLIT_TO_MAP"),
		exp.StrToTime:     prestoStrToTimeSQL,
		exp.StructExtract: structExtractSQL,
		exp.Table:         preprocessThen((*Generator).tableSQL, transforms.UnnestGenerateSeries),
		exp.Timestamp:     noTimestampSQL,
		exp.TimestampAdd:  prestoDateDeltaSQL("DATE_ADD", false),
		exp.TimestampTrunc: func(g *Generator, e *exp.Expression) string {
			return timestamptruncSQL("DATE_TRUNC", false)(g, e)
		},
		exp.TimeStrToDate: func(g *Generator, e *exp.Expression) string {
			return timestrtotimeSQL(g, e, false)
		},
		exp.TimeStrToTime: func(g *Generator, e *exp.Expression) string {
			return timestrtotimeSQL(g, e, false)
		},
		exp.TimeStrToUnix: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TO_UNIXTIME",
				g.funcSQL("DATE_PARSE", e.Get("this"), g.flags.TimeFormat))
		},
		exp.TimeToStr: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("DATE_FORMAT", e.Get("this"), prestoFormatTimeArg(g, e))
		},
		exp.TimeToUnix: renameFunc("TO_UNIXTIME"),
		exp.ToChar: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("DATE_FORMAT", e.Get("this"), prestoFormatTimeArg(g, e))
		},
		exp.TryCast: preprocessThen((*Generator).tryCastSQL, transforms.EpochCastToTs),
		exp.TsOrDiToDi: func(g *Generator, e *exp.Expression) string {
			return "CAST(SUBSTR(REPLACE(CAST(" + g.sql(e, "this") + " AS VARCHAR), '-', ''), 1, 8) AS INT)"
		},
		exp.TsOrDsAdd:    prestoTsOrDsAddSQL,
		exp.TsOrDsDiff:   prestoTsOrDsDiffSQL,
		exp.TsOrDsToDate: prestoTsOrDsToDateSQL,
		exp.Unhex:        renameFunc("FROM_HEX"),
		exp.UnixToStr: func(g *Generator, e *exp.Expression) string {
			return "DATE_FORMAT(FROM_UNIXTIME(" + g.sql(e, "this") + "), " + g.formatTime(e) + ")"
		},
		exp.UnixToTime: prestoUnixToTimeSQL,
		exp.UnixToTimeStr: func(g *Generator, e *exp.Expression) string {
			return "CAST(FROM_UNIXTIME(" + g.sql(e, "this") + ") AS VARCHAR)"
		},
		exp.VariancePop: renameFunc("VAR_POP"),
		exp.With: preprocessThen((*Generator).withSQL,
			transforms.AddRecursiveCteColumnNames),
		exp.WithinGroup: preprocessThen((*Generator).withingroupSQL,
			transforms.RemoveWithinGroupForPercentiles),
		// Note: Presto's TRUNCATE always returns DOUBLE, even with decimals=0, whereas
		// most dialects return INT (SQLite also returns REAL, see sqlite.py). This creates
		// a bidirectional transpilation gap: Presto→Other may change float division to int
		// division, and vice versa. Modeling precisely would require exp.FloatTrunc or
		// similar, deemed overengineering for this subtle semantic difference.
		exp.Trunc:      renameFunc("TRUNCATE"),
		exp.Xor:        boolXorSQL,
		exp.MD5Digest:  renameFunc("MD5"),
		exp.SHA:        renameFunc("SHA1"),
		exp.SHA1Digest: renameFunc("SHA1"),
		exp.SHA2:       sha256SQL,
		exp.SHA2Digest: sha2DigestSQL,
		exp.Substring:  renameFunc("SUBSTR"),

		// method overrides
		exp.Extract:     prestoExtractSQL,
		exp.JSONFormat:  prestoJSONFormatSQL,
		exp.MD5:         prestoMD5SQL,
		exp.StrToUnix:   prestoStrToUnixSQL,
		exp.Bracket:     prestoBracketSQL,
		exp.Struct:      prestoStructSQL,
		exp.Interval:    prestoIntervalSQL,
		exp.Transaction: prestoTransactionSQL,
		exp.Create:      prestoCreateSQL,
		exp.Delete:      prestoDeleteSQL,
		exp.JSONExtract: prestoJSONExtractSQL,
		exp.GroupConcat: prestoGroupConcatSQL,
	}, GenVirtual{
		OffsetLimitModifiers: prestoOffsetLimitModifiers,
	})
}
