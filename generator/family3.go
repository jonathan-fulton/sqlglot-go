package generator

// Family 3: port of Python generator.py methods defined in lines ~4000-5570
// (bitwise/binary operators, CAST, ALTER/MERGE/COPY statements, the shared
// binary() helper and function_fallback_sql, plus assorted *_sql methods up
// to but excluding _add_arrayagg_null_filter).

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/jonathanfulton/sqlglot-go/exp"
	"github.com/jonathanfulton/sqlglot-go/timefmt"
)

// ---------------------------------------------------------------------------
// Local data tables
// ---------------------------------------------------------------------------

// f3BaseTypeMapping is the base dialect's TYPE_MAPPING, used by f3Cast to
// mirror exp.cast's "types are equivalent" check (Python resolves the default
// dialect when exp.cast is called without one).
var f3BaseTypeMapping = SettingsFor("").TypeMapping

// f3DialectClassNames maps dialect names to Python dialect class names, used
// only for unsupported-warning messages.
var f3DialectClassNames = map[string]string{
	"":            "Dialect",
	"athena":      "Athena",
	"bigquery":    "BigQuery",
	"clickhouse":  "ClickHouse",
	"databricks":  "Databricks",
	"doris":       "Doris",
	"drill":       "Drill",
	"druid":       "Druid",
	"duckdb":      "DuckDB",
	"dune":        "Dune",
	"exasol":      "Exasol",
	"fabric":      "Fabric",
	"hive":        "Hive",
	"materialize": "Materialize",
	"mysql":       "MySQL",
	"oracle":      "Oracle",
	"postgres":    "Postgres",
	"presto":      "Presto",
	"prql":        "PRQL",
	"redshift":    "Redshift",
	"risingwave":  "RisingWave",
	"singlestore": "SingleStore",
	"snowflake":   "Snowflake",
	"solr":        "Solr",
	"spark":       "Spark",
	"spark2":      "Spark2",
	"sqlite":      "SQLite",
	"starrocks":   "StarRocks",
	"tableau":     "Tableau",
	"teradata":    "Teradata",
	"trino":       "Trino",
	"tsql":        "TSQL",
}

func (g *Generator) f3DialectClassName() string {
	if name, ok := f3DialectClassNames[g.DialectName]; ok {
		return name
	}
	return strings.ToUpper(g.DialectName[:1]) + g.DialectName[1:]
}

// f3PropertyToName mirrors exp.Properties.PROPERTY_TO_NAME (the inverse of
// NAME_TO_PROPERTY in expressions/properties.py).
var f3PropertyToName = map[exp.Kind]string{
	exp.AlgorithmProperty:     "ALGORITHM",
	exp.AutoIncrementProperty: "AUTO_INCREMENT",
	exp.CharacterSetProperty:  "CHARACTER SET",
	exp.ClusteredByProperty:   "CLUSTERED_BY",
	exp.CollateProperty:       "COLLATE",
	exp.SchemaCommentProperty: "COMMENT",
	exp.CredentialsProperty:   "CREDENTIALS",
	exp.DefinerProperty:       "DEFINER",
	exp.DistKeyProperty:       "DISTKEY",
	exp.DistributedByProperty: "DISTRIBUTED_BY",
	exp.DistStyleProperty:     "DISTSTYLE",
	exp.EngineProperty:        "ENGINE",
	exp.ExecuteAsProperty:     "EXECUTE AS",
	exp.FileFormatProperty:    "FORMAT",
	exp.LanguageProperty:      "LANGUAGE",
	exp.LocationProperty:      "LOCATION",
	exp.LockProperty:          "LOCK",
	exp.PartitionedByProperty: "PARTITIONED_BY",
	exp.ReturnsProperty:       "RETURNS",
	exp.RowFormatProperty:     "ROW_FORMAT",
	exp.SortKeyProperty:       "SORTKEY",
	exp.EncodeProperty:        "ENCODE",
	exp.IncludeProperty:       "INCLUDE",
}

// f3TSQLConvertFormatMapping mirrors sqlglot.dialects.tsql.TSQL.CONVERT_FORMAT_MAPPING,
// referenced directly by the base generator's convert_sql.
var f3TSQLConvertFormatMapping = map[string]string{
	"0":   "%b %d %Y %-I:%M%p",
	"1":   "%m/%d/%y",
	"2":   "%y.%m.%d",
	"3":   "%d/%m/%y",
	"4":   "%d.%m.%y",
	"5":   "%d-%m-%y",
	"6":   "%d %b %y",
	"7":   "%b %d, %y",
	"8":   "%H:%M:%S",
	"9":   "%b %d %Y %-I:%M:%S:%f%p",
	"10":  "mm-dd-yy",
	"11":  "yy/mm/dd",
	"12":  "yymmdd",
	"13":  "%d %b %Y %H:%M:ss:%f",
	"14":  "%H:%M:%S:%f",
	"20":  "%Y-%m-%d %H:%M:%S",
	"21":  "%Y-%m-%d %H:%M:%S.%f",
	"22":  "%m/%d/%y %-I:%M:%S %p",
	"23":  "%Y-%m-%d",
	"24":  "%H:%M:%S",
	"25":  "%Y-%m-%d %H:%M:%S.%f",
	"100": "%b %d %Y %-I:%M%p",
	"101": "%m/%d/%Y",
	"102": "%Y.%m.%d",
	"103": "%d/%m/%Y",
	"104": "%d.%m.%Y",
	"105": "%d-%m-%Y",
	"106": "%d %b %Y",
	"107": "%b %d, %Y",
	"108": "%H:%M:%S",
	"109": "%b %d %Y %-I:%M:%S:%f%p",
	"110": "%m-%d-%Y",
	"111": "%Y/%m/%d",
	"112": "%Y%m%d",
	"113": "%d %b %Y %H:%M:%S:%f",
	"114": "%H:%M:%S:%f",
	"120": "%Y-%m-%d %H:%M:%S",
	"121": "%Y-%m-%d %H:%M:%S.%f",
	"126": "%Y-%m-%dT%H:%M:%S.%f",
}

// f3RealTypes mirrors exp.DataType.REAL_TYPES.
var f3RealTypes = map[exp.DType]bool{
	exp.DTypeDOUBLE:     true,
	exp.DTypeFLOAT:      true,
	exp.DTypeBIGDECIMAL: true,
	exp.DTypeDECIMAL:    true,
	exp.DTypeDECIMAL32:  true,
	exp.DTypeDECIMAL64:  true,
	exp.DTypeDECIMAL128: true,
	exp.DTypeDECIMAL256: true,
	exp.DTypeDECFLOAT:   true,
	exp.DTypeMONEY:      true,
	exp.DTypeSMALLMONEY: true,
	exp.DTypeUDECIMAL:   true,
	exp.DTypeUDOUBLE:    true,
}

// f3IntegerTypes mirrors exp.DataType.INTEGER_TYPES.
var f3IntegerTypes = map[exp.DType]bool{
	exp.DTypeBIGINT:     true,
	exp.DTypeINT:        true,
	exp.DTypeINT128:     true,
	exp.DTypeINT256:     true,
	exp.DTypeMEDIUMINT:  true,
	exp.DTypeSMALLINT:   true,
	exp.DTypeTINYINT:    true,
	exp.DTypeUBIGINT:    true,
	exp.DTypeUINT:       true,
	exp.DTypeUINT128:    true,
	exp.DTypeUINT256:    true,
	exp.DTypeUMEDIUMINT: true,
	exp.DTypeUSMALLINT:  true,
	exp.DTypeUTINYINT:   true,
	exp.DTypeBIT:        true,
}

// ---------------------------------------------------------------------------
// Local expression-building helpers (ports of expressions.py builders used by
// methods in this family)
// ---------------------------------------------------------------------------

// f3LiteralNumber mirrors exp.Literal.number for non-negative ints.
func f3LiteralNumber(n int) *exp.Expression {
	return exp.New(exp.Literal, "this", fmt.Sprint(n), "is_string", false)
}

// f3LiteralString mirrors exp.Literal.string.
func f3LiteralString(s string) *exp.Expression {
	return exp.New(exp.Literal, "this", s, "is_string", true)
}

// f3LiteralIsInt mirrors Literal.is_int for plain (non-Neg) literals.
func f3LiteralIsInt(e *exp.Expression) bool {
	if e == nil || !e.IsExactly(exp.Literal) || e.GetBool("is_string") {
		return false
	}
	_, err := strconv.ParseInt(e.Name(), 10, 64)
	return err == nil
}

// f3WrapIf mirrors exp._wrap: parenthesize when e is an instance of kind.
func f3WrapIf(e *exp.Expression, kind exp.Kind) *exp.Expression {
	if e.Is(kind) {
		return exp.New(exp.Paren, "this", e)
	}
	return e
}

// f3Binop mirrors Expression._binop (copies both operands, wrapping Binary
// operands in parens unless either operand already is the target class).
func f3Binop(kind exp.Kind, this, other *exp.Expression) *exp.Expression {
	t := this.Copy()
	o := other.Copy()
	if !this.Is(kind) && !other.Is(kind) {
		t = f3WrapIf(t, exp.Binary)
		o = f3WrapIf(o, exp.Binary)
	}
	return exp.New(kind, "this", t, "expression", o)
}

// f3BinopInt is f3Binop with an integer literal right-hand side (Python's
// convert() of an int).
func f3BinopInt(kind exp.Kind, this *exp.Expression, n int) *exp.Expression {
	return f3Binop(kind, this, f3LiteralNumber(n))
}

// f3Combine mirrors exp._combine for exactly two operands (used by
// exp.and_/exp.or_ with wrap=True).
func f3Combine(kind exp.Kind, a, b *exp.Expression, copy bool) *exp.Expression {
	if copy {
		a = a.Copy()
		b = b.Copy()
	}
	return exp.New(kind, "this", f3WrapIf(a, exp.Connector), "expression", f3WrapIf(b, exp.Connector))
}

// f3Not mirrors exp.not_.
func f3Not(e *exp.Expression, copy bool) *exp.Expression {
	if copy {
		e = e.Copy()
	}
	return exp.New(exp.Not, "this", f3WrapIf(e, exp.Connector))
}

// f3MapType applies a TYPE_MAPPING with the Python `.get(t, t.value)` default.
func f3MapType(mapping map[exp.DType]string, t exp.DType) string {
	if s, ok := mapping[t]; ok {
		return s
	}
	return string(t)
}

// f3Cast mirrors exp.cast(expression, to) for simple (non-nested) target
// types, including the "don't re-cast equivalent types" logic. The type
// mapping defaults to the base dialect's, like Python's exp.cast without a
// dialect argument.
func (g *Generator) f3Cast(expression *exp.Expression, to exp.DType) *exp.Expression {
	return g.f3CastMapping(expression, to, f3BaseTypeMapping)
}

func (g *Generator) f3CastMapping(expression *exp.Expression, to exp.DType, typeMapping map[exp.DType]string) *exp.Expression {
	expr := expression.Copy()
	dataType := exp.New(exp.DataType, "this", to)

	if expr.Is(exp.Cast) {
		if existing, ok := expr.GetExpr("to").Get("this").(exp.DType); ok {
			if f3MapType(typeMapping, existing) == f3MapType(typeMapping, to) {
				return expr
			}
		}
	}

	out := exp.New(exp.Cast, "this", expr, "to", dataType)
	out.SetType(dataType)
	return out
}

// f3IsType mirrors Expression.is_type for simple (non-parameterized) dtypes.
func f3IsType(e *exp.Expression, dtypes ...exp.DType) bool {
	if e == nil {
		return false
	}
	t := e.Type()
	if t == nil {
		return false
	}
	this, ok := t.Get("this").(exp.DType)
	if !ok || this == exp.DTypeUSERDEFINED {
		// Python compares USERDEFINED types structurally; a simple dtype
		// argument can never match one.
		return false
	}
	for _, dt := range dtypes {
		if this == dt {
			return true
		}
	}
	return false
}

func f3IsTypeIn(e *exp.Expression, set map[exp.DType]bool) bool {
	if e == nil {
		return false
	}
	t := e.Type()
	if t == nil {
		return false
	}
	this, ok := t.Get("this").(exp.DType)
	return ok && set[this]
}

// f3KindInSet reports whether e is an instance of any kind in set
// (isinstance semantics over a generated class tuple).
func f3KindInSet(e *exp.Expression, set map[exp.Kind]bool) bool {
	if e == nil || len(set) == 0 {
		return false
	}
	for k := range set {
		if e.Is(k) {
			return true
		}
	}
	return false
}

// f3AnyList converts a slice of expressions into variadic-friendly args.
func f3AnyList(exprs []*exp.Expression) []any {
	out := make([]any, len(exprs))
	for i, e := range exprs {
		out[i] = e
	}
	return out
}

// f3Alias mirrors exp.alias_(expression, alias) for the non-table case.
func f3Alias(expression *exp.Expression, alias any) *exp.Expression {
	expr := expression.Copy()
	ident := exp.ToIdentifierExpr(alias, nil, true)

	hasAliasArg := false
	for _, at := range expr.Kind().ArgTypes() {
		if at.Name == "alias" {
			hasAliasArg = true
			break
		}
	}
	if hasAliasArg && expr.Kind().String() != "Window" {
		expr.Set("alias", ident)
		return expr
	}
	return exp.New(exp.Alias, "this", expr, "alias", ident)
}

// f3UnitToStr mirrors sqlglot.dialects.dialect.unit_to_str.
func f3UnitToStr(expression *exp.Expression, defaultUnit string) *exp.Expression {
	unit := expression.GetExpr("unit")
	if unit == nil {
		if defaultUnit != "" {
			return f3LiteralString(defaultUnit)
		}
		return nil
	}
	if unit.Is(exp.Placeholder) || !unit.IsExactly(exp.Var, exp.Literal) {
		return unit
	}
	return f3LiteralString(unit.Name())
}

// f3PrependCTEs is a local copy of Generator.prepend_ctes (defined outside
// this family's range).
func (g *Generator) f3PrependCTEs(expression *exp.Expression, sql string) string {
	with_ := g.sql(expression, "with_")
	if with_ != "" {
		sql = with_ + g.sep(" ") + sql
	}
	return sql
}

// f3UnsupportedArgs mirrors the @unsupported_args decorator. Each entry is
// either an arg name or "name=custom message".
func (g *Generator) f3UnsupportedArgs(expression *exp.Expression, args ...string) {
	for _, arg := range args {
		name, msg, hasMsg := strings.Cut(arg, "=")
		if truthyValue(expression.Get(name)) {
			if !hasMsg {
				msg = fmt.Sprintf("Argument '%s' is not supported for expression '%s' when targeting %s.",
					name, expression.Kind().String(), g.f3DialectClassName())
			}
			g.unsupported(msg)
		}
	}
}

// ---------------------------------------------------------------------------
// Methods (in Python source order)
// ---------------------------------------------------------------------------

// bitwiseand_sql
func (g *Generator) bitwiseAndSQL(e *exp.Expression) string { return g.binary(e, "&") }

// bitwiseleftshift_sql
func (g *Generator) bitwiseLeftShiftSQL(e *exp.Expression) string { return g.binary(e, "<<") }

// bitwisenot_sql
func (g *Generator) bitwiseNotSQL(e *exp.Expression) string { return "~" + g.sql(e, "this") }

// bitwiseor_sql
func (g *Generator) bitwiseOrSQL(e *exp.Expression) string { return g.binary(e, "|") }

// bitwiserightshift_sql
func (g *Generator) bitwiseRightShiftSQL(e *exp.Expression) string { return g.binary(e, ">>") }

// bitwisexor_sql
func (g *Generator) bitwiseXorSQL(e *exp.Expression) string { return g.binary(e, "^") }

// cast_sql
func (g *Generator) castSQL(e *exp.Expression) string { return g.castSQLPrefix(e, "") }

func (g *Generator) castSQLPrefix(expression *exp.Expression, safePrefix string) string {
	formatSQL := g.sql(expression, "format")
	if formatSQL != "" {
		formatSQL = " FORMAT " + formatSQL
	}
	toSQL := g.sql(expression, "to")
	if toSQL != "" {
		toSQL = " " + toSQL
	}
	action := g.sql(expression, "action")
	if action != "" {
		action = " " + action
	}
	defaultSQL := g.sql(expression, "default")
	if defaultSQL != "" {
		defaultSQL = " DEFAULT " + defaultSQL + " ON CONVERSION ERROR"
	}
	return safePrefix + "CAST(" + g.sql(expression, "this") + " AS" + toSQL + defaultSQL + formatSQL + action + ")"
}

// strtotime_sql (base implementation that excludes safe, zone, and
// target_type metadata args)
func (g *Generator) strToTimeSQL(e *exp.Expression) string {
	return g.funcSQL("STR_TO_TIME", e.This(), e.Get("format"))
}

// currentdate_sql
func (g *Generator) currentDateSQL(e *exp.Expression) string {
	zone := g.sql(e, "this")
	if zone != "" {
		return "CURRENT_DATE(" + zone + ")"
	}
	return "CURRENT_DATE"
}

// collate_sql
func (g *Generator) collateSQL(e *exp.Expression) string {
	if g.settings.CollateIsFunc {
		return g.functionFallbackSQL(e)
	}
	return g.binary(e, "COLLATE")
}

// command_sql
func (g *Generator) commandSQL(e *exp.Expression) string {
	return g.sql(e, "this") + " " + strings.TrimSpace(e.Text("expression"))
}

// comment_sql
func (g *Generator) commentSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	kind := g.sql(e.Get("kind"))
	materialized := ""
	if truthyValue(e.Get("materialized")) {
		materialized = " MATERIALIZED"
	}
	existsSQL := " "
	if truthyValue(e.Get("exists")) {
		existsSQL = " IF EXISTS "
	}
	expressionSQL := g.sql(e, "expression")
	return "COMMENT" + existsSQL + "ON" + materialized + " " + kind + " " + this + " IS " + expressionSQL
}

// mergetreettlaction_sql
func (g *Generator) mergeTreeTTLActionSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	deleteSQL := ""
	if truthyValue(e.Get("delete")) {
		deleteSQL = " DELETE"
	}
	recompress := g.sql(e, "recompress")
	if recompress != "" {
		recompress = " RECOMPRESS " + recompress
	}
	toDisk := g.sql(e, "to_disk")
	if toDisk != "" {
		toDisk = " TO DISK " + toDisk
	}
	toVolume := g.sql(e, "to_volume")
	if toVolume != "" {
		toVolume = " TO VOLUME " + toVolume
	}
	return this + deleteSQL + recompress + toDisk + toVolume
}

// mergetreettl_sql
func (g *Generator) mergeTreeTTLSQL(e *exp.Expression) string {
	where := g.sql(e, "where")
	group := g.sql(e, "group")
	aggregates := g.expressions(e, exprsOpts{Key: "aggregates"})
	if aggregates != "" {
		aggregates = g.seg("SET", " ") + g.seg(aggregates, " ")
	}

	if where == "" && group == "" && aggregates == "" && len(e.GetList("expressions")) == 1 {
		return "TTL " + g.expressions(e, exprsOpts{Flat: true})
	}

	return "TTL" + g.seg(g.expressions(e, exprsOpts{}), " ") + where + group + aggregates
}

// transaction_sql
func (g *Generator) transactionSQL(e *exp.Expression) string {
	modes := g.expressions(e, exprsOpts{Key: "modes"})
	if modes != "" {
		modes = " " + modes
	}
	return "BEGIN" + modes
}

// commit_sql
func (g *Generator) commitSQL(e *exp.Expression) string {
	chainSQL := ""
	if chain := e.Get("chain"); chain != nil {
		if truthyValue(chain) {
			chainSQL = " AND CHAIN"
		} else {
			chainSQL = " AND NO CHAIN"
		}
	}
	return "COMMIT" + chainSQL
}

// rollback_sql
func (g *Generator) rollbackSQL(e *exp.Expression) string {
	savepoint := g.sql(e.Get("savepoint"))
	if savepoint != "" {
		savepoint = " TO " + savepoint
	}
	return "ROLLBACK" + savepoint
}

// altercolumn_sql
func (g *Generator) alterColumnSQL(e *exp.Expression) string {
	this := g.sql(e, "this")

	dtype := g.sql(e, "dtype")
	if dtype != "" {
		collate := g.sql(e, "collate")
		if collate != "" {
			collate = " COLLATE " + collate
		}
		using := g.sql(e, "using")
		if using != "" {
			using = " USING " + using
		}
		alterSetType := g.settings.AlterSetType
		if alterSetType != "" {
			alterSetType += " "
		}
		return "ALTER COLUMN " + this + " " + alterSetType + dtype + collate + using
	}

	defaultSQL := g.sql(e, "default")
	if defaultSQL != "" {
		return "ALTER COLUMN " + this + " SET DEFAULT " + defaultSQL
	}

	comment := g.sql(e, "comment")
	if comment != "" {
		return "ALTER COLUMN " + this + " COMMENT " + comment
	}

	if visible := e.Get("visible"); truthyValue(visible) {
		return "ALTER COLUMN " + this + " SET " + g.sql(visible)
	}

	allowNull := e.Get("allow_null")
	drop := e.Get("drop")

	if !truthyValue(drop) && !truthyValue(allowNull) {
		g.unsupported("Unsupported ALTER COLUMN syntax")
	}

	if allowNull != nil {
		keyword := "SET"
		if truthyValue(drop) {
			keyword = "DROP"
		}
		return "ALTER COLUMN " + this + " " + keyword + " NOT NULL"
	}

	return "ALTER COLUMN " + this + " DROP DEFAULT"
}

// modifycolumn_sql
func (g *Generator) modifyColumnSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	renameFrom := g.sql(e, "rename_from")
	if renameFrom != "" {
		if !g.settings.SupportsChangeColumn {
			g.unsupported("CHANGE COLUMN is not supported in this dialect")
		}
		return "CHANGE COLUMN " + renameFrom + " " + this
	}
	if !g.settings.SupportsModifyColumn {
		g.unsupported("MODIFY COLUMN is not supported in this dialect")
	}
	return "MODIFY COLUMN " + this
}

// alterindex_sql
func (g *Generator) alterIndexSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	visibleSQL := "INVISIBLE"
	if truthyValue(e.Get("visible")) {
		visibleSQL = "VISIBLE"
	}
	return "ALTER INDEX " + this + " " + visibleSQL
}

// alterdiststyle_sql
func (g *Generator) alterDistStyleSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	if !e.This().Is(exp.Var) {
		this = "KEY DISTKEY " + this
	}
	return "ALTER DISTSTYLE " + this
}

// altersortkey_sql
func (g *Generator) alterSortKeySQL(e *exp.Expression) string {
	compound := ""
	if truthyValue(e.Get("compound")) {
		compound = " COMPOUND"
	}
	this := g.sql(e, "this")
	expressions := g.expressions(e, exprsOpts{Flat: true})
	if expressions != "" {
		expressions = "(" + expressions + ")"
	}
	target := this
	if target == "" {
		target = expressions
	}
	return "ALTER" + compound + " SORTKEY " + target
}

// alterrename_sql
func (g *Generator) alterRenameSQL(e *exp.Expression, includeTo bool) string {
	if !g.settings.RenameTableWithDb {
		// Remove db from tables
		e = e.Transform(func(n *exp.Expression) *exp.Expression {
			if n.Is(exp.Table) {
				// exp.table_(n.this)
				return exp.New(exp.Table, "this", exp.ToIdentifierExpr(n.ThisValue(), nil, true))
			}
			return n
		}, true)
	}
	this := g.sql(e, "this")
	toKw := ""
	if includeTo {
		toKw = " TO"
	}
	return "RENAME" + toKw + " " + this
}

// renamecolumn_sql
func (g *Generator) renameColumnSQL(e *exp.Expression) string {
	exists := ""
	if truthyValue(e.Get("exists")) {
		exists = " IF EXISTS"
	}
	oldColumn := g.sql(e, "this")
	newColumn := g.sql(e, "to")
	return "RENAME COLUMN" + exists + " " + oldColumn + " TO " + newColumn
}

// alterset_sql
func (g *Generator) alterSetSQL(e *exp.Expression) string {
	exprs := g.expressions(e, exprsOpts{Flat: true})
	if g.settings.AlterSetWrapped {
		exprs = "(" + exprs + ")"
	}
	return "SET " + exprs
}

// alter_sql
func (g *Generator) alterSQL(e *exp.Expression) string {
	actions := e.GetList("actions")

	firstIsColumnDef := false
	if len(actions) > 0 {
		if a0, ok := actions[0].(*exp.Expression); ok && a0.Is(exp.ColumnDef) {
			firstIsColumnDef = true
		}
	}

	var actionsSQL string
	if !g.flags.AlterTableAddRequiredForEachColumn && firstIsColumnDef {
		actionsSQL = "ADD " + g.expressions(e, exprsOpts{Key: "actions", Flat: true})
	} else {
		var actionsList []any
		for _, raw := range actions {
			action, _ := raw.(*exp.Expression)
			var actionSQL string
			if action.Is(exp.ColumnDef, exp.Schema) {
				actionSQL = g.addColumnSQL(action)
			} else {
				actionSQL = g.sql(raw)
				if action.Is(exp.Query) {
					actionSQL = "AS " + actionSQL
				}
			}
			actionsList = append(actionsList, actionSQL)
		}
		actionsSQL = strings.TrimLeft(g.formatArgs(actionsList...), "\n")
	}

	iceberg := ""
	if truthyValue(e.Get("iceberg")) && g.settings.SupportsDropAlterIcebergProperty {
		iceberg = "ICEBERG "
	}
	exists := ""
	if truthyValue(e.Get("exists")) {
		exists = " IF EXISTS"
	}
	onCluster := g.sql(e, "cluster")
	if onCluster != "" {
		onCluster = " " + onCluster
	}
	only := ""
	if truthyValue(e.Get("only")) {
		only = " ONLY"
	}
	options := g.expressions(e, exprsOpts{Key: "options"})
	if options != "" {
		options = ", " + options
	}
	kind := g.sql(e, "kind")
	notValid := ""
	if truthyValue(e.Get("not_valid")) {
		notValid = " NOT VALID"
	}
	check := ""
	if truthyValue(e.Get("check")) {
		check = " WITH CHECK"
	}
	cascade := ""
	if truthyValue(e.Get("cascade")) && g.flags.AlterTableSupportsCascade {
		cascade = " CASCADE"
	}
	this := g.sql(e, "this")
	if this != "" {
		this = " " + this
	}

	return "ALTER " + iceberg + kind + exists + only + this + onCluster + check + g.sep(" ") + actionsSQL + notValid + options + cascade
}

// altersession_sql
func (g *Generator) alterSessionSQL(e *exp.Expression) string {
	itemsSQL := g.expressions(e, exprsOpts{Flat: true})
	keyword := "SET"
	if truthyValue(e.Get("unset")) {
		keyword = "UNSET"
	}
	return keyword + " " + itemsSQL
}

// add_column_sql
func (g *Generator) addColumnSQL(e *exp.Expression) string {
	sql := g.sql(e)
	var columnText string
	if e.Is(exp.Schema) {
		columnText = " COLUMNS"
	} else if e.Is(exp.ColumnDef) && g.settings.AlterTableIncludeColumnKeyword {
		columnText = " COLUMN"
	}
	return "ADD" + columnText + " " + sql
}

// droppartition_sql
func (g *Generator) dropPartitionSQL(e *exp.Expression) string {
	expressions := g.expressions(e, exprsOpts{})
	exists := " "
	if truthyValue(e.Get("exists")) {
		exists = " IF EXISTS "
	}
	return "DROP" + exists + expressions
}

// dropprimarykey_sql
func (g *Generator) dropPrimaryKeySQL(e *exp.Expression) string {
	return "DROP PRIMARY KEY"
}

// addconstraint_sql
func (g *Generator) addConstraintSQL(e *exp.Expression) string {
	return "ADD " + g.expressions(e, exprsOpts{NoIndent: true})
}

// addpartition_sql
func (g *Generator) addPartitionSQL(e *exp.Expression) string {
	exists := ""
	if truthyValue(e.Get("exists")) {
		exists = "IF NOT EXISTS "
	}
	location := g.sql(e, "location")
	if location != "" {
		location = " " + location
	}
	return "ADD " + exists + g.sql(e.This()) + location
}

// distinct_sql
func (g *Generator) distinctSQL(e *exp.Expression) string {
	this := g.expressions(e, exprsOpts{Flat: true})

	if !g.settings.MultiArgDistinct && len(e.GetList("expressions")) > 1 {
		caseNode := exp.New(exp.Case, "ifs", exp.NewList())
		for _, arg := range e.Expressions() {
			caseNode.Append("ifs", exp.New(exp.If,
				"this", f3Binop(exp.Is, arg, exp.NewNull()),
				"true", exp.NewNull(),
			))
		}
		// Python parses the raw "(...)" string via case.else_; the rendered
		// SQL is identical when emitted verbatim.
		caseNode.Set("default", "("+this+")")
		this = g.sql(caseNode)
	}

	if this != "" {
		this = " " + this
	}

	on := g.sql(e, "on")
	if on != "" {
		on = " ON " + on
	}
	return "DISTINCT" + this + on
}

// ignorenulls_sql
func (g *Generator) ignoreNullsSQL(e *exp.Expression) string {
	return g.embedIgnoreNulls(e, "IGNORE NULLS")
}

// respectnulls_sql
func (g *Generator) respectNullsSQL(e *exp.Expression) string {
	return g.embedIgnoreNulls(e, "RESPECT NULLS")
}

// havingmax_sql
func (g *Generator) havingMaxSQL(e *exp.Expression) string {
	thisSQL := g.sql(e, "this")
	expressionSQL := g.sql(e, "expression")
	kind := "MIN"
	if truthyValue(e.Get("max")) {
		kind = "MAX"
	}
	return thisSQL + " HAVING " + kind + " " + expressionSQL
}

// intdiv_sql
func (g *Generator) intDivSQL(e *exp.Expression) string {
	return g.sql(exp.New(exp.Cast,
		"this", exp.New(exp.Div, "this", e.This(), "expression", e.Expr()),
		"to", exp.New(exp.DataType, "this", exp.DTypeINT),
	))
}

// dpipe_sql
func (g *Generator) dpipeSQL(e *exp.Expression) string {
	if g.flags.StrictStringConcat && truthyValue(e.Get("safe")) {
		var args []any
		for _, node := range e.Flatten(true) {
			args = append(args, g.f3Cast(node, exp.DTypeTEXT))
		}
		return g.funcSQL("CONCAT", args...)
	}
	return g.binary(e, "||")
}

// div_sql
func (g *Generator) divSQL(e *exp.Expression) string {
	l, r := e.This(), e.Expr()

	if !g.flags.SafeDivision && truthyValue(e.Get("safe")) {
		r.Replace(exp.New(exp.Nullif, "this", r.Copy(), "expression", f3LiteralNumber(0)))
	}

	if g.flags.TypedDivision && !truthyValue(e.Get("typed")) {
		if !f3IsTypeIn(l, f3RealTypes) && !f3IsTypeIn(r, f3RealTypes) {
			l.Replace(g.f3Cast(l.Copy(), exp.DTypeDOUBLE))
		}
	} else if !g.flags.TypedDivision && truthyValue(e.Get("typed")) {
		if f3IsTypeIn(l, f3IntegerTypes) && f3IsTypeIn(r, f3IntegerTypes) {
			return g.sql(g.f3Cast(f3Binop(exp.Div, l, r), exp.DTypeBIGINT))
		}
	}

	return g.binary(e, "/")
}

// safedivide_sql
func (g *Generator) safeDivideSQL(e *exp.Expression) string {
	n := f3WrapIf(e.This(), exp.Binary)
	d := f3WrapIf(e.Expr(), exp.Binary)
	return g.sql(exp.New(exp.If,
		"this", f3BinopInt(exp.NEQ, d, 0),
		"true", f3Binop(exp.Div, n, d),
		"false", exp.NewNull(),
	))
}

// overlaps_sql
func (g *Generator) overlapsSQL(e *exp.Expression) string { return g.binary(e, "OVERLAPS") }

// distance_sql
func (g *Generator) distanceSQL(e *exp.Expression) string { return g.binary(e, "<->") }

// distancend_sql
func (g *Generator) distanceNdSQL(e *exp.Expression) string { return g.binary(e, "<<->>") }

// dot_sql
func (g *Generator) dotSQL(e *exp.Expression) string {
	return g.sql(e, "this") + "." + g.sql(e, "expression")
}

// eq_sql
func (g *Generator) eqSQL(e *exp.Expression) string { return g.binary(e, "=") }

// propertyeq_sql
func (g *Generator) propertyEQSQL(e *exp.Expression) string { return g.binary(e, ":=") }

// escape_sql
func (g *Generator) escapeSQL(e *exp.Expression) string {
	this := e.This()
	if this.Is(exp.Like, exp.ILike) && this.Expr().Is(exp.All, exp.Any) && !g.settings.SupportsLikeQuantifiers {
		return g.likeSQLImpl(this, e)
	}
	return g.binary(e, "ESCAPE")
}

// glob_sql
func (g *Generator) globSQL(e *exp.Expression) string { return g.binary(e, "GLOB") }

// gt_sql
func (g *Generator) gtSQL(e *exp.Expression) string { return g.binary(e, ">") }

// gte_sql
func (g *Generator) gteSQL(e *exp.Expression) string { return g.binary(e, ">=") }

// is_sql
func (g *Generator) isSQL(e *exp.Expression) string {
	if !g.settings.IsBoolAllowed && e.Expr().Is(exp.Boolean) {
		if e.Expr().GetBool("this") {
			return g.sql(e.This())
		}
		return g.sql(f3Not(e.This(), true))
	}
	return g.binary(e, "IS")
}

// _like_sql
func (g *Generator) likeSQLImpl(expression *exp.Expression, escape *exp.Expression) string {
	this := expression.This()
	rhs := expression.Expr()

	var expClass exp.Kind
	var op string
	if expression.Is(exp.Like) {
		expClass = exp.Like
		op = "LIKE"
	} else {
		expClass = exp.ILike
		op = "ILIKE"
	}

	if truthyValue(expression.Get("negate")) {
		op = "NOT " + op
	}

	if rhs.Is(exp.All, exp.Any) && !g.settings.SupportsLikeQuantifiers {
		unnested := rhs.This().Unnest()

		var exprs []*exp.Expression
		if unnested.Is(exp.Tuple) {
			exprs = unnested.Expressions()
		} else {
			exprs = []*exp.Expression{unnested}
		}

		connective := exp.And
		if rhs.Is(exp.Any) {
			connective = exp.Or
		}

		makeLike := func(expr *exp.Expression) *exp.Expression {
			like := exp.New(expClass,
				"this", this,
				"expression", expr,
				"negate", expression.Get("negate"),
			)
			if escape != nil {
				like = exp.New(exp.Escape, "this", like, "expression", escape.Expr().Copy())
			}
			return like
		}

		likeExpr := makeLike(exprs[0])
		for _, expr := range exprs[1:] {
			likeExpr = f3Combine(connective, likeExpr, makeLike(expr), false)
		}

		parent := expression.Parent()
		if escape != nil {
			parent = escape.Parent()
		}
		if !(parent.Is(likeExpr.Kind()) || parent.Is(exp.Paren)) && parent.Is(exp.Condition) {
			likeExpr = exp.New(exp.Paren, "this", likeExpr)
		}

		return g.sql(likeExpr)
	}

	return g.binary(expression, op)
}

// like_sql
func (g *Generator) likeSQL(e *exp.Expression) string { return g.likeSQLImpl(e, nil) }

// ilike_sql
func (g *Generator) ilikeSQL(e *exp.Expression) string { return g.likeSQLImpl(e, nil) }

// match_sql
func (g *Generator) matchSQL(e *exp.Expression) string { return g.binary(e, "MATCH") }

// similarto_sql
func (g *Generator) similarToSQL(e *exp.Expression) string { return g.binary(e, "SIMILAR TO") }

// lt_sql
func (g *Generator) ltSQL(e *exp.Expression) string { return g.binary(e, "<") }

// lte_sql
func (g *Generator) lteSQL(e *exp.Expression) string { return g.binary(e, "<=") }

// mod_sql
func (g *Generator) modSQL(e *exp.Expression) string { return g.binary(e, "%") }

// mul_sql
func (g *Generator) mulSQL(e *exp.Expression) string { return g.binary(e, "*") }

// neq_sql
func (g *Generator) neqSQL(e *exp.Expression) string { return g.binary(e, "<>") }

// nullsafeeq_sql
func (g *Generator) nullSafeEQSQL(e *exp.Expression) string {
	return g.binary(e, "IS NOT DISTINCT FROM")
}

// nullsafeneq_sql
func (g *Generator) nullSafeNEQSQL(e *exp.Expression) string {
	return g.binary(e, "IS DISTINCT FROM")
}

// sub_sql
func (g *Generator) subSQL(e *exp.Expression) string { return g.binary(e, "-") }

// trycast_sql
func (g *Generator) tryCastSQL(e *exp.Expression) string { return g.castSQLPrefix(e, "TRY_") }

// jsoncast_sql
func (g *Generator) jsonCastSQL(e *exp.Expression) string { return g.castSQLPrefix(e, "") }

// try_sql
func (g *Generator) trySQL(e *exp.Expression) string {
	if !g.settings.TrySupported {
		g.unsupported("Unsupported TRY function")
		return g.sql(e, "this")
	}
	return g.funcSQL("TRY", e.This())
}

// log_sql
func (g *Generator) logSQL(e *exp.Expression) string {
	this := e.ThisValue()
	expr := e.Get("expression")

	// Python LOG_BASE_FIRST is tri-state (True/False/None); the generated Go
	// flag only encodes True/False, so the None branch (LOG2/LOG10
	// rewriting) is unreachable here.
	if !g.flags.LogBaseFirst {
		this, expr = expr, this
	}

	return g.funcSQL("LOG", this, expr)
}

// use_sql
func (g *Generator) useSQL(e *exp.Expression) string {
	kind := g.sql(e, "kind")
	if kind != "" {
		kind = " " + kind
	}
	this := g.sql(e, "this")
	if this == "" {
		this = g.expressions(e, exprsOpts{Flat: true})
	}
	if this != "" {
		this = " " + this
	}
	return "USE" + kind + this
}

// binary (shared helper used by all binary operator methods)
func (g *Generator) binary(expression *exp.Expression, op string) string {
	var sqls []string
	stack := []any{expression}
	binaryKind := expression.Kind()

	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		if x, ok := node.(*exp.Expression); ok && x != nil && x.IsExactly(binaryKind) {
			if opFunc := x.Get("operator"); truthyValue(opFunc) {
				op = "OPERATOR(" + g.sql(opFunc) + ")"
			}

			stack = append(stack, x.Get("expression"))
			stack = append(stack, " "+g.maybeComment(op, nil, x.Comments(), false)+" ")
			stack = append(stack, x.Get("this"))
		} else {
			sqls = append(sqls, g.sql(node))
		}
	}

	return strings.Join(sqls, "")
}

// ceil_floor (shared by the Ceil/Floor TRANSFORMS lambdas owned by gen-core)
func (g *Generator) ceilFloor(e *exp.Expression) string {
	toClause := g.sql(e, "to")
	if toClause != "" {
		return e.Kind().FuncSQLNames()[0] + "(" + g.sql(e, "this") + " TO " + toClause + ")"
	}
	return g.functionFallbackSQL(e)
}

// function_fallback_sql
func (g *Generator) functionFallbackSQL(expression *exp.Expression) string {
	var args []any

	for _, at := range expression.Kind().ArgTypes() {
		argValue := expression.Get(at.Name)

		if list, ok := argValue.([]any); ok {
			args = append(args, list...)
		} else if argValue != nil {
			args = append(args, argValue)
		}
	}

	var name string
	if g.flags.PreserveOriginalNames {
		name, _ = expression.MetaGet("name").(string)
	}
	if name == "" {
		if names := expression.Kind().FuncSQLNames(); len(names) > 0 {
			name = names[0]
		} else {
			name = strings.ToUpper(expression.Kind().Key())
		}
	}

	return g.funcSQL(name, args...)
}

// format_time
func (g *Generator) formatTime(expression *exp.Expression) string {
	return timefmt.FormatTime(g.sql(expression, "format"), g.flags.InverseTimeMapping)
}

// naked_property
func (g *Generator) nakedProperty(e *exp.Expression) string {
	propertyName := f3PropertyToName[e.Kind()]
	if propertyName == "" {
		g.unsupported(fmt.Sprintf("Unsupported property %s", e.Kind()))
	}
	return propertyName + " " + g.sql(e, "this")
}

// tag_sql
func (g *Generator) tagSQL(e *exp.Expression) string {
	return g.sql(e.Get("prefix")) + g.sql(e.This()) + g.sql(e.Get("postfix"))
}

// userdefinedfunction_sql
func (g *Generator) userDefinedFunctionSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	expressions := g.noIdentify(func() string { return g.expressions(e, exprsOpts{}) })
	if truthyValue(e.Get("wrapped")) {
		expressions = g.wrap(expressions)
	} else {
		expressions = " " + expressions
	}
	if strings.TrimSpace(expressions) != "" {
		return this + expressions
	}
	return this
}

// macrooverloads_sql
func (g *Generator) macroOverloadsSQL(e *exp.Expression) string {
	return g.expressions(e, exprsOpts{Flat: true})
}

// macrooverload_sql
func (g *Generator) macroOverloadSQL(e *exp.Expression) string {
	params := g.noIdentify(func() string { return g.expressions(e, exprsOpts{Flat: true}) })
	body := g.sql(e, "this")
	prefix := ""
	if truthyValue(e.Get("is_table")) {
		prefix = "TABLE "
	}
	return "(" + params + ") AS " + prefix + body
}

// joinhint_sql
func (g *Generator) joinHintSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	expressions := g.expressions(e, exprsOpts{Flat: true})
	return this + "(" + expressions + ")"
}

// kwarg_sql
func (g *Generator) kwargSQL(e *exp.Expression) string { return g.binary(e, "=>") }

// when_sql
func (g *Generator) whenSQL(e *exp.Expression) string {
	matched := "NOT MATCHED"
	if truthyValue(e.Get("matched")) {
		matched = "MATCHED"
	}
	source := ""
	if g.settings.MatchedBySource && truthyValue(e.Get("source")) {
		source = " BY SOURCE"
	}
	condition := g.sql(e, "condition")
	if condition != "" {
		condition = " AND " + condition
	}

	thenExpression := e.GetExpr("then")
	var then string
	if thenExpression.Is(exp.Insert) {
		this := g.sql(thenExpression, "this")
		if this != "" {
			this = "INSERT " + this
		} else {
			this = "INSERT"
		}
		then = g.sql(thenExpression, "expression")
		if then != "" {
			then = this + " VALUES " + then
		} else {
			then = this
		}
	} else if thenExpression.Is(exp.Update) {
		if exprsArg, ok := thenExpression.Get("expressions").(*exp.Expression); ok && exprsArg.Is(exp.Star) {
			then = "UPDATE " + g.sql(thenExpression, "expressions")
		} else {
			expressionsSQL := g.expressions(thenExpression, exprsOpts{})
			if expressionsSQL != "" {
				then = "UPDATE SET" + g.sep(" ") + expressionsSQL
			} else {
				then = "UPDATE"
			}
		}
	} else {
		then = g.sql(thenExpression)
	}

	if thenExpression.Is(exp.Insert, exp.Update) {
		where := g.sql(thenExpression, "where")
		if where != "" && !g.settings.SupportsMergeWhere {
			kind := "UPDATE"
			if thenExpression.Is(exp.Insert) {
				kind = "INSERT"
			}
			g.unsupported(fmt.Sprintf("WHERE clause in MERGE %s is not supported", kind))
			where = ""
		}
		then = then + where
	}
	return "WHEN " + matched + source + condition + " THEN " + then
}

// whens_sql
func (g *Generator) whensSQL(e *exp.Expression) string {
	return g.expressions(e, exprsOpts{Sep: " ", NoIndent: true})
}

// merge_sql
func (g *Generator) mergeSQL(e *exp.Expression) string {
	table := e.This()
	tableAlias := ""

	hints := table.GetList("hints")
	if len(hints) > 0 && table.Alias() != "" {
		if h0, ok := hints[0].(*exp.Expression); ok && h0.Is(exp.WithTableHint) {
			// T-SQL syntax is MERGE ... <target_table> [WITH (<merge_hint>)] [[AS] table_alias]
			tableAlias = " AS " + g.sql(table.GetExpr("alias").Pop())
		}
	}

	this := g.sql(table)
	using := "USING " + g.sql(e, "using")
	whens := g.sql(e, "whens")

	on := g.sql(e, "on")
	if on != "" {
		on = "ON " + on
	}

	if on == "" {
		on = g.expressions(e, exprsOpts{Key: "using_cond"})
		if on != "" {
			on = "USING (" + on + ")"
		}
	}

	returning := g.sql(e, "returning")
	if returning != "" {
		whens = whens + returning
	}

	sep := g.sep(" ")

	return g.f3PrependCTEs(e, "MERGE INTO "+this+tableAlias+sep+using+sep+on+sep+whens)
}

// tochar_sql
func (g *Generator) toCharSQL(e *exp.Expression) string {
	g.f3UnsupportedArgs(e, "format")
	return g.sql(g.f3Cast(e.This(), exp.DTypeTEXT))
}

// tonumber_sql
func (g *Generator) toNumberSQL(e *exp.Expression) string {
	g.f3UnsupportedArgs(e, "default")
	if !g.settings.SupportsToNumber {
		g.unsupported("Unsupported TO_NUMBER function")
		return g.sql(g.f3Cast(e.This(), exp.DTypeDOUBLE))
	}

	fmtArg := e.Get("format")
	if !truthyValue(fmtArg) {
		g.unsupported("Conversion format is required for TO_NUMBER")
		return g.sql(g.f3Cast(e.This(), exp.DTypeDOUBLE))
	}

	return g.funcSQL("TO_NUMBER", e.This(), fmtArg)
}

// dictproperty_sql
func (g *Generator) dictPropertySQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	kind := g.sql(e, "kind")
	settingsSQL := g.expressions(e, exprsOpts{Key: "settings", Sep: " "})
	args := "()"
	if settingsSQL != "" {
		args = "(" + g.sep("") + settingsSQL + g.seg(")", "")
	}
	return this + "(" + kind + args + ")"
}

// dictrange_sql
func (g *Generator) dictRangeSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	maxSQL := g.sql(e, "max")
	minSQL := g.sql(e, "min")
	return this + "(MIN " + minSQL + " MAX " + maxSQL + ")"
}

// dictsubproperty_sql
func (g *Generator) dictSubPropertySQL(e *exp.Expression) string {
	return g.sql(e, "this") + " " + g.sql(e, "value")
}

// duplicatekeyproperty_sql
func (g *Generator) duplicateKeyPropertySQL(e *exp.Expression) string {
	return "DUPLICATE KEY (" + g.expressions(e, exprsOpts{Flat: true}) + ")"
}

// uniquekeyproperty_sql
// https://docs.starrocks.io/docs/sql-reference/sql-statements/table_bucket_part_index/CREATE_TABLE/
func (g *Generator) uniqueKeyPropertySQL(e *exp.Expression, prefix string) string {
	return prefix + " (" + g.expressions(e, exprsOpts{Flat: true}) + ")"
}

// distributedbyproperty_sql
// https://docs.starrocks.io/docs/sql-reference/sql-statements/data-definition/CREATE_TABLE/#distribution_desc
func (g *Generator) distributedByPropertySQL(e *exp.Expression) string {
	expressions := g.expressions(e, exprsOpts{Flat: true})
	if expressions != "" {
		expressions = " " + g.wrap(expressions)
	}
	buckets := g.sql(e, "buckets")
	kind := g.sql(e, "kind")
	if buckets != "" {
		buckets = " BUCKETS " + buckets
	}
	order := g.sql(e, "order")
	return "DISTRIBUTED BY " + kind + expressions + buckets + order
}

// oncluster_sql
func (g *Generator) onClusterSQL(e *exp.Expression) string { return "" }

// clusteredbyproperty_sql
func (g *Generator) clusteredByPropertySQL(e *exp.Expression) string {
	expressions := g.expressions(e, exprsOpts{Key: "expressions", Flat: true})
	sortedBy := g.expressions(e, exprsOpts{Key: "sorted_by", Flat: true})
	if sortedBy != "" {
		sortedBy = " SORTED BY (" + sortedBy + ")"
	}
	buckets := g.sql(e, "buckets")
	return "CLUSTERED BY (" + expressions + ")" + sortedBy + " INTO " + buckets + " BUCKETS"
}

// anyvalue_sql
func (g *Generator) anyValueSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	having := g.sql(e, "having")

	if having != "" {
		kind := "MIN"
		if truthyValue(e.Get("max")) {
			kind = "MAX"
		}
		this = this + " HAVING " + kind + " " + having
	}

	return g.funcSQL("ANY_VALUE", this)
}

// querytransform_sql
func (g *Generator) queryTransformSQL(e *exp.Expression) string {
	transform := g.funcSQL("TRANSFORM", f3AnyList(e.Expressions())...)
	rowFormatBefore := g.sql(e, "row_format_before")
	if rowFormatBefore != "" {
		rowFormatBefore = " " + rowFormatBefore
	}
	recordWriter := g.sql(e, "record_writer")
	if recordWriter != "" {
		recordWriter = " RECORDWRITER " + recordWriter
	}
	using := " USING " + g.sql(e, "command_script")
	schema := g.sql(e, "schema")
	if schema != "" {
		schema = " AS " + schema
	}
	rowFormatAfter := g.sql(e, "row_format_after")
	if rowFormatAfter != "" {
		rowFormatAfter = " " + rowFormatAfter
	}
	recordReader := g.sql(e, "record_reader")
	if recordReader != "" {
		recordReader = " RECORDREADER " + recordReader
	}
	return transform + rowFormatBefore + recordWriter + using + schema + rowFormatAfter + recordReader
}

// indexconstraintoption_sql
func (g *Generator) indexConstraintOptionSQL(e *exp.Expression) string {
	keyBlockSize := g.sql(e, "key_block_size")
	if keyBlockSize != "" {
		return "KEY_BLOCK_SIZE = " + keyBlockSize
	}

	using := g.sql(e, "using")
	if using != "" {
		return "USING " + using
	}

	parser := g.sql(e, "parser")
	if parser != "" {
		return "WITH PARSER " + parser
	}

	comment := g.sql(e, "comment")
	if comment != "" {
		return "COMMENT " + comment
	}

	if visible := e.Get("visible"); visible != nil {
		if truthyValue(visible) {
			return "VISIBLE"
		}
		return "INVISIBLE"
	}

	engineAttr := g.sql(e, "engine_attr")
	if engineAttr != "" {
		return "ENGINE_ATTRIBUTE = " + engineAttr
	}

	secondaryEngineAttr := g.sql(e, "secondary_engine_attr")
	if secondaryEngineAttr != "" {
		return "SECONDARY_ENGINE_ATTRIBUTE = " + secondaryEngineAttr
	}

	g.unsupported("Unsupported index constraint option.")
	return ""
}

// checkcolumnconstraint_sql
func (g *Generator) checkColumnConstraintSQL(e *exp.Expression) string {
	enforced := ""
	if truthyValue(e.Get("enforced")) {
		enforced = " ENFORCED"
	}
	return "CHECK (" + g.sql(e, "this") + ")" + enforced
}

// indexcolumnconstraint_sql
func (g *Generator) indexColumnConstraintSQL(e *exp.Expression) string {
	kind := g.sql(e, "kind")
	if kind != "" {
		kind = kind + " INDEX"
	} else {
		kind = "INDEX"
	}
	this := g.sql(e, "this")
	if this != "" {
		this = " " + this
	}
	indexType := g.sql(e, "index_type")
	if indexType != "" {
		indexType = " USING " + indexType
	}
	expressions := g.expressions(e, exprsOpts{Flat: true})
	if expressions != "" {
		expressions = " (" + expressions + ")"
	}
	options := g.expressions(e, exprsOpts{Key: "options", Sep: " "})
	if options != "" {
		options = " " + options
	}
	return kind + this + indexType + expressions + options
}

// nvl2_sql
func (g *Generator) nvl2SQL(e *exp.Expression) string {
	if g.settings.Nvl2Supported {
		return g.functionFallbackSQL(e)
	}

	caseNode := exp.New(exp.Case)
	caseNode.Append("ifs", exp.New(exp.If,
		"this", f3Not(f3Binop(exp.Is, e.This(), exp.NewNull()), false),
		"true", e.Get("true"),
	))
	if elseCond := e.Get("false"); truthyValue(elseCond) {
		caseNode.Set("default", elseCond)
	}

	return g.sql(caseNode)
}

// comprehension_sql
func (g *Generator) comprehensionSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	expr := g.sql(e, "expression")
	position := g.sql(e, "position")
	if position != "" {
		position = ", " + position
	}
	iterator := g.sql(e, "iterator")
	condition := g.sql(e, "condition")
	if condition != "" {
		condition = " IF " + condition
	}
	return this + " FOR " + expr + position + " IN " + iterator + condition
}

// columnprefix_sql
func (g *Generator) columnPrefixSQL(e *exp.Expression) string {
	return g.sql(e, "this") + "(" + g.sql(e, "expression") + ")"
}

// opclass_sql
func (g *Generator) opclassSQL(e *exp.Expression) string {
	return g.sql(e, "this") + " " + g.sql(e, "expression")
}

// _ml_sql
func (g *Generator) mlSQL(e *exp.Expression, name string) string {
	model := "MODEL " + g.sql(e, "this")
	expr := e.Expr()
	var exprSQL any
	if expr != nil {
		s := g.sql(e, "expression")
		if expr.Is(exp.Table) {
			s = "TABLE " + s
		}
		exprSQL = s
	}

	var parameters any
	if p := g.sql(e, "params_struct"); p != "" {
		parameters = p
	}

	return g.funcSQL(name, model, exprSQL, parameters)
}

// predict_sql
func (g *Generator) predictSQL(e *exp.Expression) string { return g.mlSQL(e, "PREDICT") }

// generateembedding_sql
func (g *Generator) generateEmbeddingSQL(e *exp.Expression) string {
	name := "GENERATE_EMBEDDING"
	if truthyValue(e.Get("is_text")) {
		name = "GENERATE_TEXT_EMBEDDING"
	}
	return g.mlSQL(e, name)
}

// generatetext_sql
func (g *Generator) generateTextSQL(e *exp.Expression) string { return g.mlSQL(e, "GENERATE_TEXT") }

// generatetable_sql
func (g *Generator) generateTableSQL(e *exp.Expression) string { return g.mlSQL(e, "GENERATE_TABLE") }

// generatebool_sql
func (g *Generator) generateBoolSQL(e *exp.Expression) string { return g.mlSQL(e, "GENERATE_BOOL") }

// generateint_sql
func (g *Generator) generateIntSQL(e *exp.Expression) string { return g.mlSQL(e, "GENERATE_INT") }

// generatedouble_sql
func (g *Generator) generateDoubleSQL(e *exp.Expression) string { return g.mlSQL(e, "GENERATE_DOUBLE") }

// mltranslate_sql
func (g *Generator) mlTranslateSQL(e *exp.Expression) string { return g.mlSQL(e, "TRANSLATE") }

// mlforecast_sql
func (g *Generator) mlForecastSQL(e *exp.Expression) string { return g.mlSQL(e, "FORECAST") }

// aiforecast_sql
func (g *Generator) aiForecastSQL(e *exp.Expression) string {
	thisSQL := g.sql(e, "this")
	if e.This().Is(exp.Table) {
		thisSQL = "TABLE " + thisSQL
	}

	return g.funcSQL(
		"FORECAST",
		thisSQL,
		e.Get("data_col"),
		e.Get("timestamp_col"),
		e.Get("model"),
		e.Get("id_cols"),
		e.Get("horizon"),
		e.Get("forecast_end_timestamp"),
		e.Get("confidence_level"),
		e.Get("output_historical_time_series"),
		e.Get("context_window"),
	)
}

// featuresattime_sql
func (g *Generator) featuresAtTimeSQL(e *exp.Expression) string {
	thisSQL := g.sql(e, "this")
	if e.This().Is(exp.Table) {
		thisSQL = "TABLE " + thisSQL
	}

	return g.funcSQL(
		"FEATURES_AT_TIME",
		thisSQL,
		e.Get("time"),
		e.Get("num_rows"),
		e.Get("ignore_feature_nulls"),
	)
}

// vectorsearch_sql
func (g *Generator) vectorSearchSQL(e *exp.Expression) string {
	thisSQL := g.sql(e, "this")
	if e.This().Is(exp.Table) {
		thisSQL = "TABLE " + thisSQL
	}

	queryTable := g.sql(e, "query_table")
	if e.GetExpr("query_table").Is(exp.Table) {
		queryTable = "TABLE " + queryTable
	}

	return g.funcSQL(
		"VECTOR_SEARCH",
		thisSQL,
		e.Get("column_to_search"),
		queryTable,
		e.Get("query_column_to_search"),
		e.Get("top_k"),
		e.Get("distance_type"),
		e.Get("options"),
	)
}

// forin_sql
func (g *Generator) forInSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	expressionSQL := g.sql(e, "expression")
	return "FOR " + this + " DO " + expressionSQL
}

// refresh_sql
func (g *Generator) refreshSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	kind := ""
	if !e.This().Is(exp.Literal) {
		kind = e.Text("kind") + " "
	}
	return "REFRESH " + kind + this
}

// toarray_sql
func (g *Generator) toArraySQL(e *exp.Expression) string {
	arg := e.This()
	// Python annotates untyped args via annotate_types here; the optimizer
	// is not ported yet, so untyped args fall through to the IF rewrite.
	if f3IsType(arg, exp.DTypeARRAY) {
		return g.sql(arg)
	}

	condForNull := f3Binop(exp.Is, arg, exp.NewNull())
	return g.sql(exp.FromArgList(exp.If, []any{
		condForNull,
		exp.NewNull(),
		exp.New(exp.Array, "expressions", exp.NewList(arg)),
	}))
}

// tsordstotime_sql
func (g *Generator) tsOrDsToTimeSQL(e *exp.Expression) string {
	this := e.This()
	timeFormat := g.formatTime(e)

	if timeFormat != "" {
		return g.sql(g.f3Cast(
			exp.New(exp.StrToTime, "this", this, "format", e.Get("format")),
			exp.DTypeTIME,
		))
	}

	if this.Is(exp.TsOrDsToTime) || f3IsType(this, exp.DTypeTIME) {
		return g.sql(this)
	}

	return g.sql(g.f3Cast(this, exp.DTypeTIME))
}

// tsordstotimestamp_sql
func (g *Generator) tsOrDsToTimestampSQL(e *exp.Expression) string {
	this := e.This()
	if this.Is(exp.TsOrDsToTimestamp) || f3IsType(this, exp.DTypeTIMESTAMP) {
		return g.sql(this)
	}

	return g.sql(g.f3CastMapping(this, exp.DTypeTIMESTAMP, g.settings.TypeMapping))
}

// tsordstodatetime_sql
func (g *Generator) tsOrDsToDatetimeSQL(e *exp.Expression) string {
	this := e.This()
	if this.Is(exp.TsOrDsToDatetime) || f3IsType(this, exp.DTypeDATETIME) {
		return g.sql(this)
	}

	return g.sql(g.f3CastMapping(this, exp.DTypeDATETIME, g.settings.TypeMapping))
}

// tsordstodate_sql
func (g *Generator) tsOrDsToDateSQL(e *exp.Expression) string {
	this := e.This()
	timeFormat := g.formatTime(e)
	safe := e.Get("safe")
	if timeFormat != "" && timeFormat != g.flags.TimeFormat && timeFormat != g.flags.DateFormat {
		return g.sql(g.f3Cast(
			exp.New(exp.StrToTime, "this", this, "format", e.Get("format"), "safe", safe),
			exp.DTypeDATE,
		))
	}

	if this.Is(exp.TsOrDsToDate) || f3IsType(this, exp.DTypeDATE) {
		return g.sql(this)
	}

	if truthyValue(safe) {
		return g.sql(exp.New(exp.TryCast, "this", this, "to", exp.New(exp.DataType, "this", exp.DTypeDATE)))
	}

	return g.sql(g.f3Cast(this, exp.DTypeDATE))
}

// unixdate_sql
func (g *Generator) unixDateSQL(e *exp.Expression) string {
	// Python passes the string "day", which TimeUnit.__init__ normalizes
	// into Var(this=DAY) when the DateDiff is constructed.
	return g.sql(exp.FromArgList(exp.DateDiff, []any{
		e.This().Copy(),
		g.f3Cast(f3LiteralString("1970-01-01"), exp.DTypeDATE),
		exp.NewVar("DAY"),
	}))
}

// lastday_sql
func (g *Generator) lastDaySQL(e *exp.Expression) string {
	if g.settings.LastDaySupportsDatePart {
		return g.functionFallbackSQL(e)
	}

	unit := e.Text("unit")
	if unit != "" && unit != "MONTH" {
		g.unsupported("Date parts are not supported in LAST_DAY.")
	}

	return g.funcSQL("LAST_DAY", e.This())
}

// dateadd_sql
func (g *Generator) dateAddSQL(e *exp.Expression) string {
	return g.funcSQL("DATE_ADD", e.This(), e.Expr(), f3UnitToStr(e, "DAY"))
}

// arrayany_sql
func (g *Generator) arrayAnySQL(e *exp.Expression) string {
	if g.settings.CanImplementArrayAny {
		filtered := exp.New(exp.ArrayFilter, "this", e.This(), "expression", e.Expr())
		filteredNotEmpty := f3BinopInt(exp.NEQ, exp.New(exp.ArraySize, "this", filtered), 0)
		originalIsEmpty := f3BinopInt(exp.EQ, exp.New(exp.ArraySize, "this", e.This()), 0)
		return g.sql(exp.New(exp.Paren, "this", f3Combine(exp.Or, originalIsEmpty, filteredNotEmpty, true)))
	}

	// SQLGlot's executor supports ARRAY_ANY, so we don't wanna warn for the SQLGlot dialect
	if g.DialectName != "" {
		g.unsupported("ARRAY_ANY is unsupported")
	}

	return g.functionFallbackSQL(e)
}

// struct_sql
func (g *Generator) structSQL(e *exp.Expression) string {
	items := e.GetList("expressions")
	newItems := make([]any, 0, len(items))
	for _, raw := range items {
		if pe, ok := raw.(*exp.Expression); ok && pe.Is(exp.PropertyEQ) {
			var alias any
			if pe.This().IsString() {
				alias = pe.Name()
			} else {
				alias = pe.ThisValue()
			}
			newItems = append(newItems, f3Alias(pe.Expr(), alias))
		} else {
			newItems = append(newItems, raw)
		}
	}
	e.Set("expressions", newItems)

	return g.functionFallbackSQL(e)
}

// partitionrange_sql
func (g *Generator) partitionRangeSQL(e *exp.Expression) string {
	low := g.sql(e, "this")
	high := g.sql(e, "expression")
	return low + " TO " + high
}

// truncatetable_sql
func (g *Generator) truncateTableSQL(e *exp.Expression) string {
	target := "TABLE"
	if truthyValue(e.Get("is_database")) {
		target = "DATABASE"
	}
	tables := " " + g.expressions(e, exprsOpts{})

	exists := ""
	if truthyValue(e.Get("exists")) {
		exists = " IF EXISTS"
	}

	onCluster := g.sql(e, "cluster")
	if onCluster != "" {
		onCluster = " " + onCluster
	}

	identity := g.sql(e, "identity")
	if identity != "" {
		identity = " " + identity + " IDENTITY"
	}

	option := g.sql(e, "option")
	if option != "" {
		option = " " + option
	}

	partition := g.sql(e, "partition")
	if partition != "" {
		partition = " " + partition
	}

	return "TRUNCATE " + target + exists + tables + onCluster + identity + option + partition
}

// convert_sql
// This transpiles T-SQL's CONVERT function
// https://learn.microsoft.com/en-us/sql/t-sql/functions/cast-and-convert-transact-sql?view=sql-server-ver16
func (g *Generator) convertSQL(e *exp.Expression) string {
	to := e.This()
	value := e.Expr()
	style := e.GetExpr("style")
	safe := e.Get("safe")
	strict := e.Get("strict")

	if to == nil || value == nil {
		return ""
	}

	// Retrieve length of datatype and override to default if not specified
	toThis, _ := to.Get("this").(exp.DType)
	toExprs := to.GetList("expressions")
	if (len(toExprs) == 0 || toExprs[0] == nil) && g.settings.ParameterizableTextTypes[toThis] {
		to = exp.New(exp.DataType, "this", toThis, "expressions", exp.NewList(f3LiteralNumber(30)), "nested", false)
	}

	var transformed *exp.Expression
	castKind := exp.TryCast
	if truthyValue(strict) {
		castKind = exp.Cast
	}

	// Check whether a conversion with format (T-SQL calls this 'style') is applicable
	if style.IsExactly(exp.Literal) && f3LiteralIsInt(style) {
		styleValue := style.Name()
		convertedStyle, ok := f3TSQLConvertFormatMapping[styleValue]
		if !ok {
			g.unsupported("Unsupported T-SQL 'style' value: " + styleValue)
		}

		fmtLit := f3LiteralString(convertedStyle)
		toThis, _ := to.Get("this").(exp.DType)

		switch {
		case toThis == exp.DTypeDATE:
			transformed = exp.New(exp.StrToDate, "this", value, "format", fmtLit)
		case toThis == exp.DTypeDATETIME || toThis == exp.DTypeDATETIME2:
			transformed = exp.New(exp.StrToTime, "this", value, "format", fmtLit)
		case g.settings.ParameterizableTextTypes[toThis]:
			transformed = exp.New(castKind, "this", exp.New(exp.TimeToStr, "this", value, "format", fmtLit), "to", to, "safe", safe)
		case toThis == exp.DTypeTEXT:
			transformed = exp.New(exp.TimeToStr, "this", value, "format", fmtLit)
		}
	}

	if transformed == nil {
		transformed = exp.New(castKind, "this", value, "to", to, "safe", safe)
	}

	return g.sql(transformed)
}

// _embed_ignore_nulls
func (g *Generator) embedIgnoreNulls(expression *exp.Expression, text string) string {
	this := expression.This()
	if f3KindInSet(this, g.settings.RespectIgnoreNullsUnsupportedExpressions) {
		g.unsupported(fmt.Sprintf("RESPECT/IGNORE NULLS is not supported for %s in %s",
			this.Kind().Key(), g.f3DialectClassName()))
		return g.sql(this)
	}

	if g.settings.IgnoreNullsInFunc && !truthyValue(expression.MetaGet("inline")) {
		if g.settings.IgnoreNullsBeforeOrder {
			// The first modifier here will be the one closest to the AggFunc's arg
			mods := expression.FindAll(exp.HavingMax, exp.Order, exp.Limit)
			sort.SliceStable(mods, func(i, j int) bool {
				return f3ModPriority(mods[i]) < f3ModPriority(mods[j])
			})

			if len(mods) > 0 {
				mod := mods[0]
				newThis := exp.New(expression.Kind(), "this", mod.This().Copy())
				newThis.Meta()["inline"] = true
				mod.This().Replace(newThis)
				return g.sql(expression, "this")
			}
		}

		aggFunc := expression.Find(exp.AggFunc)

		if aggFunc != nil {
			s := g.sqlNoComment(aggFunc)
			if s != "" {
				s = s[:len(s)-1]
			}
			aggFuncSQL := s + " " + text + ")"
			return g.maybeComment(aggFuncSQL, nil, aggFunc.Comments(), false)
		}
	}

	return g.sql(expression, "this") + " " + text
}

func f3ModPriority(e *exp.Expression) int {
	switch {
	case e.Is(exp.HavingMax):
		return 0
	case e.Is(exp.Order):
		return 1
	default:
		return 2
	}
}

// copyparameter_sql
func (g *Generator) copyParameterSQL(e *exp.Expression) string {
	option := g.sql(e, "this")

	if len(e.GetList("expressions")) > 0 {
		upper := strings.ToUpper(option)

		// Snowflake FILE_FORMAT options are separated by whitespace
		sep := ", "
		if upper == "FILE_FORMAT" {
			sep = " "
		}

		// Databricks copy/format options do not set their list of values with EQ
		op := " = "
		if upper == "COPY_OPTIONS" || upper == "FORMAT_OPTIONS" {
			op = " "
		}
		values := g.expressions(e, exprsOpts{Flat: true, Sep: sep})
		return option + op + "(" + values + ")"
	}

	value := g.sql(e, "expression")

	if value == "" {
		return option
	}

	op := " "
	if g.settings.CopyParamsEqRequired {
		op = " = "
	}

	return option + op + value
}

// credentials_sql
func (g *Generator) credentialsSQL(e *exp.Expression) string {
	credExpr := e.Get("credentials")
	var credentials string
	if ce, ok := credExpr.(*exp.Expression); ok && ce.Is(exp.Literal) {
		// Redshift case: CREDENTIALS <string>
		credentials = g.sql(e, "credentials")
		if credentials != "" {
			credentials = "CREDENTIALS " + credentials
		}
	} else {
		// Snowflake case: CREDENTIALS = (...)
		credentials = g.expressions(e, exprsOpts{Key: "credentials", Flat: true, Sep: " "})
		if credExpr != nil {
			credentials = "CREDENTIALS = (" + credentials + ")"
		} else {
			credentials = ""
		}
	}

	storage := g.sql(e, "storage")
	if storage != "" {
		storage = "STORAGE_INTEGRATION = " + storage
	}

	encryption := g.expressions(e, exprsOpts{Key: "encryption", Flat: true, Sep: " "})
	if encryption != "" {
		encryption = " ENCRYPTION = (" + encryption + ")"
	}

	iamRole := g.sql(e, "iam_role")
	if iamRole != "" {
		iamRole = "IAM_ROLE " + iamRole
	}

	region := g.sql(e, "region")
	if region != "" {
		region = " REGION " + region
	}

	return credentials + storage + encryption + iamRole + region
}

// copy_sql
func (g *Generator) copySQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	if g.settings.CopyHasIntoKeyword {
		this = " INTO " + this
	} else {
		this = " " + this
	}

	credentials := g.sql(e, "credentials")
	if credentials != "" {
		credentials = g.seg(credentials, " ")
	}
	files := g.expressions(e, exprsOpts{Key: "files", Flat: true})
	kind := ""
	if files != "" {
		if truthyValue(e.Get("kind")) {
			kind = g.seg("FROM", " ")
		} else {
			kind = g.seg("TO", " ")
		}
	}

	sep := " "
	if g.flags.CopyParamsAreCsv {
		sep = ", "
	}
	params := g.expressions(e, exprsOpts{
		Key:       "params",
		Sep:       sep,
		NewLine:   true,
		SkipLast:  true,
		SkipFirst: true,
		NoIndent:  !g.settings.CopyParamsAreWrapped,
	})

	if params != "" {
		if g.settings.CopyParamsAreWrapped {
			params = " WITH (" + params + ")"
		} else if !g.Pretty && (files != "" || credentials != "") {
			params = " " + params
		}
	}

	return "COPY" + this + kind + " " + files + credentials + params
}

// semicolon_sql
func (g *Generator) semicolonSQL(e *exp.Expression) string { return "" }

// datadeletionproperty_sql
func (g *Generator) dataDeletionPropertySQL(e *exp.Expression) string {
	onSQL := "OFF"
	if truthyValue(e.Get("on")) {
		onSQL = "ON"
	}
	var filterCol, retentionPeriod any
	if s := g.sql(e, "filter_column"); s != "" {
		filterCol = "FILTER_COLUMN=" + s
	}
	if s := g.sql(e, "retention_period"); s != "" {
		retentionPeriod = "RETENTION_PERIOD=" + s
	}

	if filterCol != nil || retentionPeriod != nil {
		onSQL = g.funcSQL("ON", filterCol, retentionPeriod)
	}

	return "DATA_DELETION=" + onSQL
}

// maskingpolicycolumnconstraint_sql
func (g *Generator) maskingPolicyColumnConstraintSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	expressions := g.expressions(e, exprsOpts{Flat: true})
	if expressions != "" {
		expressions = " USING (" + expressions + ")"
	}
	return "MASKING POLICY " + this + expressions
}

// gapfill_sql
func (g *Generator) gapFillSQL(e *exp.Expression) string {
	this := "TABLE " + g.sql(e, "this")
	args := []any{this}
	for _, k := range e.ArgKeys() {
		if k != "this" {
			args = append(args, e.Get(k))
		}
	}
	return g.funcSQL("GAP_FILL", args...)
}

// scope_resolution
func (g *Generator) scopeResolution(rhs string, scopeName string) string {
	var scopeArg any
	if scopeName != "" {
		scopeArg = scopeName
	}
	return g.funcSQL("SCOPE_RESOLUTION", scopeArg, rhs)
}

// scoperesolution_sql
func (g *Generator) scopeResolutionSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	expr := e.Expr()

	var exprSQL string
	if expr.Is(exp.Func) {
		// T-SQL's CLR functions are case sensitive
		exprSQL = g.sql(expr, "this") + "(" + g.formatArgs(f3AnyList(expr.Expressions())...) + ")"
	} else {
		exprSQL = g.sql(e, "expression")
	}

	return g.scopeResolution(exprSQL, this)
}

// parsejson_sql
func (g *Generator) parseJSONSQL(e *exp.Expression) string {
	if g.settings.ParseJsonName == "" {
		return g.sql(e.This())
	}

	return g.funcSQL(g.settings.ParseJsonName, e.This(), e.Expr())
}

// rand_sql
func (g *Generator) randSQL(e *exp.Expression) string {
	lower := g.sql(e, "lower")
	upper := g.sql(e, "upper")

	if lower != "" && upper != "" {
		return "(" + upper + " - " + lower + ") * " + g.funcSQL("RAND", e.This()) + " + " + lower
	}
	return g.funcSQL("RAND", e.This())
}

// changes_sql
func (g *Generator) changesSQL(e *exp.Expression) string {
	information := "INFORMATION => " + g.sql(e, "information")
	atBefore := g.sql(e, "at_before")
	if atBefore != "" {
		atBefore = g.seg("", " ") + atBefore
	}
	end := g.sql(e, "end")
	if end != "" {
		end = g.seg("", " ") + end
	}

	return "CHANGES (" + information + ")" + atBefore + end
}

// pad_sql
func (g *Generator) padSQL(e *exp.Expression) string {
	prefix := "R"
	if truthyValue(e.Get("is_left")) {
		prefix = "L"
	}

	var fillPattern any
	if s := g.sql(e, "fill_pattern"); s != "" {
		fillPattern = s
	}
	if fillPattern == nil && g.settings.PadFillPatternIsRequired {
		fillPattern = "' '"
	}

	return g.funcSQL(prefix+"PAD", e.This(), e.Expr(), fillPattern)
}

// summarize_sql
func (g *Generator) summarizeSQL(e *exp.Expression) string {
	table := ""
	if truthyValue(e.Get("table")) {
		table = " TABLE"
	}
	return "SUMMARIZE" + table + " " + g.sql(e.This())
}

// explodinggenerateseries_sql
func (g *Generator) explodingGenerateSeriesSQL(e *exp.Expression) string {
	var pairs []any
	for _, k := range e.ArgKeys() {
		pairs = append(pairs, k, e.Get(k))
	}
	generateSeries := exp.New(exp.GenerateSeries, pairs...)

	parent := e.Parent()
	if parent.Is(exp.Alias, exp.TableAlias) {
		parent = parent.Parent()
	}

	if g.settings.SupportsExplodingProjections && !parent.Is(exp.Table, exp.Unnest) {
		return g.sql(exp.New(exp.Unnest, "expressions", exp.NewList(generateSeries)))
	}

	if parent.Is(exp.Select) {
		g.unsupported("GenerateSeries projection unnesting is not supported.")
	}

	return g.sql(generateSeries)
}

// converttimezone_sql
func (g *Generator) convertTimezoneSQL(e *exp.Expression) string {
	if g.settings.SupportsConvertTimezone {
		return g.functionFallbackSQL(e)
	}

	sourceTz := e.GetExpr("source_tz")
	targetTz := e.GetExpr("target_tz")
	timestamp := e.GetExpr("timestamp")

	if sourceTz != nil && timestamp != nil {
		timestamp = exp.New(exp.AtTimeZone,
			"this", g.f3Cast(timestamp, exp.DTypeTIMESTAMPNTZ),
			"zone", sourceTz,
		)
	}

	return g.sql(exp.New(exp.AtTimeZone, "this", timestamp, "zone", targetTz))
}

// json_sql
func (g *Generator) jsonSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	if this != "" {
		this = " " + this
	}

	with_ := e.Get("with_")

	withSQL := ""
	if with_ != nil {
		if truthyValue(with_) {
			withSQL = " WITH"
		} else {
			withSQL = " WITHOUT"
		}
	}

	uniqueSQL := ""
	if truthyValue(e.Get("unique")) {
		uniqueSQL = " UNIQUE KEYS"
	}

	return "JSON" + this + withSQL + uniqueSQL
}

// jsonvalue_sql
func (g *Generator) jsonValueSQL(e *exp.Expression) string {
	path := g.sql(e, "path")
	returning := g.sql(e, "returning")
	if returning != "" {
		returning = " RETURNING " + returning
	}

	onCondition := g.sql(e, "on_condition")
	if onCondition != "" {
		onCondition = " " + onCondition
	}

	return g.funcSQL("JSON_VALUE", e.This(), path+returning+onCondition)
}

// skipjsoncolumn_sql
func (g *Generator) skipJSONColumnSQL(e *exp.Expression) string {
	regexp := ""
	if truthyValue(e.Get("regexp")) {
		regexp = " REGEXP"
	}
	return "SKIP" + regexp + " " + g.sql(e.Expr())
}

// conditionalinsert_sql
func (g *Generator) conditionalInsertSQL(e *exp.Expression) string {
	else_ := ""
	if truthyValue(e.Get("else_")) {
		else_ = "ELSE "
	}
	condition := g.sql(e, "expression")
	if condition != "" {
		condition = "WHEN " + condition + " THEN "
	} else {
		condition = else_
	}
	insert := g.sql(e, "this")
	if len(insert) >= len("INSERT") {
		insert = insert[len("INSERT"):]
	}
	insert = strings.TrimSpace(insert)
	return condition + insert
}

// multitableinserts_sql
func (g *Generator) multitableInsertsSQL(e *exp.Expression) string {
	kind := g.sql(e, "kind")
	expressions := g.seg(g.expressions(e, exprsOpts{Sep: " "}), " ")
	return "INSERT " + kind + expressions + g.seg(g.sql(e, "source"), " ")
}

// oncondition_sql
func (g *Generator) onConditionSQL(e *exp.Expression) string {
	// Static options like "NULL ON ERROR" are stored as strings, in contrast to "DEFAULT <expr> ON ERROR"
	var empty string
	if v := e.GetExpr("empty"); v != nil {
		empty = "DEFAULT " + g.sql(v) + " ON EMPTY"
	} else {
		empty = g.sql(e, "empty")
	}

	var errorSQL string
	if v := e.GetExpr("error"); v != nil {
		errorSQL = "DEFAULT " + g.sql(v) + " ON ERROR"
	} else {
		errorSQL = g.sql(e, "error")
	}

	if errorSQL != "" && empty != "" {
		if g.flags.OnConditionEmptyBeforeError {
			errorSQL = empty + " " + errorSQL
		} else {
			errorSQL = errorSQL + " " + empty
		}
		empty = ""
	}

	null := g.sql(e, "null")

	return empty + errorSQL + null
}

// jsonextractquote_sql
func (g *Generator) jsonExtractQuoteSQL(e *exp.Expression) string {
	scalar := ""
	if truthyValue(e.Get("scalar")) {
		scalar = " ON SCALAR STRING"
	}
	return g.sql(e, "option") + " QUOTES" + scalar
}

// jsonexists_sql
func (g *Generator) jsonExistsSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	path := g.sql(e, "path")

	passing := g.expressions(e, exprsOpts{Key: "passing"})
	if passing != "" {
		passing = " PASSING " + passing
	}

	onCondition := g.sql(e, "on_condition")
	if onCondition != "" {
		onCondition = " " + onCondition
	}

	path = path + passing + onCondition

	return g.funcSQL("JSON_EXISTS", this, path)
}

// ---------------------------------------------------------------------------
// Handler registration
// ---------------------------------------------------------------------------

func init() {
	registerHandlers(map[exp.Kind]handler{
		exp.BitwiseAnd:         (*Generator).bitwiseAndSQL,
		exp.BitwiseLeftShift:   (*Generator).bitwiseLeftShiftSQL,
		exp.BitwiseNot:         (*Generator).bitwiseNotSQL,
		exp.BitwiseOr:          (*Generator).bitwiseOrSQL,
		exp.BitwiseRightShift:  (*Generator).bitwiseRightShiftSQL,
		exp.BitwiseXor:         (*Generator).bitwiseXorSQL,
		exp.Cast:               (*Generator).castSQL,
		exp.StrToTime:          (*Generator).strToTimeSQL,
		exp.CurrentDate:        (*Generator).currentDateSQL,
		exp.Collate:            (*Generator).collateSQL,
		exp.Command:            (*Generator).commandSQL,
		exp.Comment:            (*Generator).commentSQL,
		exp.MergeTreeTTLAction: (*Generator).mergeTreeTTLActionSQL,
		exp.MergeTreeTTL:       (*Generator).mergeTreeTTLSQL,
		exp.Transaction:        (*Generator).transactionSQL,
		exp.Commit:             (*Generator).commitSQL,
		exp.Rollback:           (*Generator).rollbackSQL,
		exp.AlterColumn:        (*Generator).alterColumnSQL,
		exp.ModifyColumn:       (*Generator).modifyColumnSQL,
		exp.AlterIndex:         (*Generator).alterIndexSQL,
		exp.AlterDistStyle:     (*Generator).alterDistStyleSQL,
		exp.AlterSortKey:       (*Generator).alterSortKeySQL,
		exp.AlterRename: func(g *Generator, e *exp.Expression) string {
			return g.alterRenameSQL(e, true)
		},
		exp.RenameColumn:         (*Generator).renameColumnSQL,
		exp.AlterSet:             (*Generator).alterSetSQL,
		exp.Alter:                (*Generator).alterSQL,
		exp.AlterSession:         (*Generator).alterSessionSQL,
		exp.DropPartition:        (*Generator).dropPartitionSQL,
		exp.DropPrimaryKey:       (*Generator).dropPrimaryKeySQL,
		exp.AddConstraint:        (*Generator).addConstraintSQL,
		exp.AddPartition:         (*Generator).addPartitionSQL,
		exp.Distinct:             (*Generator).distinctSQL,
		exp.IgnoreNulls:          (*Generator).ignoreNullsSQL,
		exp.RespectNulls:         (*Generator).respectNullsSQL,
		exp.HavingMax:            (*Generator).havingMaxSQL,
		exp.IntDiv:               (*Generator).intDivSQL,
		exp.DPipe:                (*Generator).dpipeSQL,
		exp.Div:                  (*Generator).divSQL,
		exp.SafeDivide:           (*Generator).safeDivideSQL,
		exp.Overlaps:             (*Generator).overlapsSQL,
		exp.Distance:             (*Generator).distanceSQL,
		exp.DistanceNd:           (*Generator).distanceNdSQL,
		exp.Dot:                  (*Generator).dotSQL,
		exp.EQ:                   (*Generator).eqSQL,
		exp.PropertyEQ:           (*Generator).propertyEQSQL,
		exp.Escape:               (*Generator).escapeSQL,
		exp.Glob:                 (*Generator).globSQL,
		exp.GT:                   (*Generator).gtSQL,
		exp.GTE:                  (*Generator).gteSQL,
		exp.Is:                   (*Generator).isSQL,
		exp.Like:                 (*Generator).likeSQL,
		exp.ILike:                (*Generator).ilikeSQL,
		exp.Match:                (*Generator).matchSQL,
		exp.SimilarTo:            (*Generator).similarToSQL,
		exp.LT:                   (*Generator).ltSQL,
		exp.LTE:                  (*Generator).lteSQL,
		exp.Mod:                  (*Generator).modSQL,
		exp.Mul:                  (*Generator).mulSQL,
		exp.NEQ:                  (*Generator).neqSQL,
		exp.NullSafeEQ:           (*Generator).nullSafeEQSQL,
		exp.NullSafeNEQ:          (*Generator).nullSafeNEQSQL,
		exp.Sub:                  (*Generator).subSQL,
		exp.TryCast:              (*Generator).tryCastSQL,
		exp.JSONCast:             (*Generator).jsonCastSQL,
		exp.Try:                  (*Generator).trySQL,
		exp.Log:                  (*Generator).logSQL,
		exp.Use:                  (*Generator).useSQL,
		exp.Tag:                  (*Generator).tagSQL,
		exp.UserDefinedFunction:  (*Generator).userDefinedFunctionSQL,
		exp.MacroOverloads:       (*Generator).macroOverloadsSQL,
		exp.MacroOverload:        (*Generator).macroOverloadSQL,
		exp.JoinHint:             (*Generator).joinHintSQL,
		exp.Kwarg:                (*Generator).kwargSQL,
		exp.When:                 (*Generator).whenSQL,
		exp.Whens:                (*Generator).whensSQL,
		exp.Merge:                (*Generator).mergeSQL,
		exp.ToChar:               (*Generator).toCharSQL,
		exp.ToNumber:             (*Generator).toNumberSQL,
		exp.DictProperty:         (*Generator).dictPropertySQL,
		exp.DictRange:            (*Generator).dictRangeSQL,
		exp.DictSubProperty:      (*Generator).dictSubPropertySQL,
		exp.DuplicateKeyProperty: (*Generator).duplicateKeyPropertySQL,
		exp.UniqueKeyProperty: func(g *Generator, e *exp.Expression) string {
			return g.uniqueKeyPropertySQL(e, "UNIQUE KEY")
		},
		exp.DistributedByProperty:         (*Generator).distributedByPropertySQL,
		exp.OnCluster:                     (*Generator).onClusterSQL,
		exp.ClusteredByProperty:           (*Generator).clusteredByPropertySQL,
		exp.AnyValue:                      (*Generator).anyValueSQL,
		exp.QueryTransform:                (*Generator).queryTransformSQL,
		exp.IndexConstraintOption:         (*Generator).indexConstraintOptionSQL,
		exp.CheckColumnConstraint:         (*Generator).checkColumnConstraintSQL,
		exp.IndexColumnConstraint:         (*Generator).indexColumnConstraintSQL,
		exp.Nvl2:                          (*Generator).nvl2SQL,
		exp.Comprehension:                 (*Generator).comprehensionSQL,
		exp.ColumnPrefix:                  (*Generator).columnPrefixSQL,
		exp.Opclass:                       (*Generator).opclassSQL,
		exp.Predict:                       (*Generator).predictSQL,
		exp.GenerateEmbedding:             (*Generator).generateEmbeddingSQL,
		exp.GenerateText:                  (*Generator).generateTextSQL,
		exp.GenerateTable:                 (*Generator).generateTableSQL,
		exp.GenerateBool:                  (*Generator).generateBoolSQL,
		exp.GenerateInt:                   (*Generator).generateIntSQL,
		exp.GenerateDouble:                (*Generator).generateDoubleSQL,
		exp.MLTranslate:                   (*Generator).mlTranslateSQL,
		exp.MLForecast:                    (*Generator).mlForecastSQL,
		exp.AIForecast:                    (*Generator).aiForecastSQL,
		exp.FeaturesAtTime:                (*Generator).featuresAtTimeSQL,
		exp.VectorSearch:                  (*Generator).vectorSearchSQL,
		exp.ForIn:                         (*Generator).forInSQL,
		exp.Refresh:                       (*Generator).refreshSQL,
		exp.ToArray:                       (*Generator).toArraySQL,
		exp.TsOrDsToTime:                  (*Generator).tsOrDsToTimeSQL,
		exp.TsOrDsToTimestamp:             (*Generator).tsOrDsToTimestampSQL,
		exp.TsOrDsToDatetime:              (*Generator).tsOrDsToDatetimeSQL,
		exp.TsOrDsToDate:                  (*Generator).tsOrDsToDateSQL,
		exp.UnixDate:                      (*Generator).unixDateSQL,
		exp.LastDay:                       (*Generator).lastDaySQL,
		exp.DateAdd:                       (*Generator).dateAddSQL,
		exp.ArrayAny:                      (*Generator).arrayAnySQL,
		exp.Struct:                        (*Generator).structSQL,
		exp.PartitionRange:                (*Generator).partitionRangeSQL,
		exp.TruncateTable:                 (*Generator).truncateTableSQL,
		exp.Convert:                       (*Generator).convertSQL,
		exp.CopyParameter:                 (*Generator).copyParameterSQL,
		exp.Credentials:                   (*Generator).credentialsSQL,
		exp.Copy:                          (*Generator).copySQL,
		exp.Semicolon:                     (*Generator).semicolonSQL,
		exp.DataDeletionProperty:          (*Generator).dataDeletionPropertySQL,
		exp.MaskingPolicyColumnConstraint: (*Generator).maskingPolicyColumnConstraintSQL,
		exp.GapFill:                       (*Generator).gapFillSQL,
		exp.ScopeResolution:               (*Generator).scopeResolutionSQL,
		exp.ParseJSON:                     (*Generator).parseJSONSQL,
		exp.Rand:                          (*Generator).randSQL,
		exp.Changes:                       (*Generator).changesSQL,
		exp.Pad:                           (*Generator).padSQL,
		exp.Summarize:                     (*Generator).summarizeSQL,
		exp.ExplodingGenerateSeries:       (*Generator).explodingGenerateSeriesSQL,
		exp.ConvertTimezone:               (*Generator).convertTimezoneSQL,
		exp.JSON:                          (*Generator).jsonSQL,
		exp.JSONValue:                     (*Generator).jsonValueSQL,
		exp.SkipJSONColumn:                (*Generator).skipJSONColumnSQL,
		exp.ConditionalInsert:             (*Generator).conditionalInsertSQL,
		exp.MultitableInserts:             (*Generator).multitableInsertsSQL,
		exp.OnCondition:                   (*Generator).onConditionSQL,
		exp.JSONExtractQuote:              (*Generator).jsonExtractQuoteSQL,
		exp.JSONExists:                    (*Generator).jsonExistsSQL,
	})
}
