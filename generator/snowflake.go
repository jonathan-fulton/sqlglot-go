// Snowflake dialect generator overrides: a port of the TRANSFORMS lambdas and
// method overrides in Python sqlglot/generators/snowflake.py. All class-level
// data (TYPE_MAPPING, PROPERTIES_LOCATION, feature flags, ...) is generated in
// settings_gen.go; only behavior is ported here.

package generator

import (
	"fmt"
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/dialect"
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/transforms"
)

// preprocessThen mirrors transforms.preprocess([...]) wrapping: apply the
// transforms (routing UnsupportedError to g.unsupported), then dispatch the
// resulting expression — `then` plays the role of the `<key>_sql` lookup for
// an unchanged expression type.
func snowflakePreprocess(then handler, fns ...transforms.Transform) handler {
	return func(g *Generator, e *exp.Expression) string {
		origKind := e.Kind()
		func() {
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
				e = fn(e)
			}
		}()
		if e.Kind() == origKind {
			return then(g, e)
		}
		if h, ok := g.handlers[e.Kind()]; ok {
			return h(g, e)
		}
		if e.Is(exp.Func) {
			return g.functionFallbackSQL(e)
		}
		return g.sql(e)
	}
}

// TIMESTAMP_TYPES (imported from parsers/snowflake.py)
var snowflakeGenTimestampTypes = map[exp.DType]string{
	exp.DTypeTIMESTAMP:    "TO_TIMESTAMP",
	exp.DTypeTIMESTAMPLTZ: "TO_TIMESTAMP_LTZ",
	exp.DTypeTIMESTAMPNTZ: "TO_TIMESTAMP_NTZ",
	exp.DTypeTIMESTAMPTZ:  "TO_TIMESTAMP_TZ",
}

// exp.DataType.STRUCT_TYPES
var snowflakeStructTypes = map[exp.DType]bool{
	exp.DTypeFILE: true, exp.DTypeNESTED: true, exp.DTypeOBJECT: true,
	exp.DTypeSTRUCT: true, exp.DTypeUNION: true,
}

// exp.DataType.NESTED_TYPES
var snowflakeNestedTypes = map[exp.DType]bool{
	exp.DTypeFILE: true, exp.DTypeNESTED: true, exp.DTypeOBJECT: true,
	exp.DTypeSTRUCT: true, exp.DTypeUNION: true, exp.DTypeARRAY: true,
	exp.DTypeLIST: true, exp.DTypeMAP: true,
}

// exp.DataType.TEXT_TYPES
var snowflakeTextTypes = map[exp.DType]bool{
	exp.DTypeCHAR: true, exp.DTypeNCHAR: true, exp.DTypeNVARCHAR: true,
	exp.DTypeTEXT: true, exp.DTypeVARCHAR: true, exp.DTypeNAME: true,
}

// UNSUPPORTED_VALUES_EXPRESSIONS
var snowflakeUnsupportedValuesExpressions = []exp.Kind{
	exp.Map, exp.StarMap, exp.Struct, exp.VarMap,
}

// snowflakeSeqGet mirrors helper.seq_get for expression slices.
func snowflakeSeqGet(list []*exp.Expression, i int) *exp.Expression {
	if i >= 0 && i < len(list) {
		return list[i]
	}
	return nil
}

// snowflakeAs mirrors expression.as_(alias) (copy=True).
func snowflakeAs(e *exp.Expression, alias any) *exp.Expression {
	var ident *exp.Expression
	switch v := alias.(type) {
	case string:
		ident = exp.ToIdentifier(v, nil)
	case *exp.Expression:
		ident = exp.ToIdentifierExpr(v, nil, false)
	}
	return exp.New(exp.Alias, "this", e.Copy(), "alias", ident)
}

// _build_datediff (map_date_part defaults to the base dialect's mapping)
func snowflakeGenBuildDatediff(g *Generator, unit, this, expression *exp.Expression) *exp.Expression {
	return exp.New(exp.DateDiff,
		"this", this,
		"expression", expression,
		"unit", mapDatePart(unit, dialect.FlagsFor("")),
		"date_part_boundary", true,
	)
}

// _regexpilike_sql
func snowflakeRegexpILikeSQL(g *Generator, e *exp.Expression) string {
	flag := e.Text("flag")

	if !strings.Contains(flag, "i") {
		flag += "i"
	}

	return g.funcSQL("REGEXP_LIKE", e.Get("this"), e.Get("expression"), dlhStr(flag))
}

// _unqualify_pivot_columns
func snowflakeUnqualifyPivotColumns(expression *exp.Expression) *exp.Expression {
	if expression.Is(exp.Pivot) {
		if truthyValue(expression.Get("unpivot")) {
			expression = transforms.UnqualifyColumns(expression)
		} else {
			for _, field := range exp.ExprList(expression.GetList("fields")) {
				var fieldExpr *exp.Expression
				if field != nil {
					fieldExpr = snowflakeSeqGet(field.Expressions(), 0)
				}

				if fieldExpr.Is(exp.PivotAny) {
					unqualified := transforms.UnqualifyColumns(fieldExpr)
					field.SetIndex("expressions", unqualified, 0)
				}
			}
		}
	}

	return expression
}

// _flatten_structured_types_unless_iceberg
func snowflakeFlattenStructuredTypesUnlessIceberg(expression *exp.Expression) *exp.Expression {
	flattenStructuredType := func(node *exp.Expression) *exp.Expression {
		if node.Is(exp.DataType) {
			if dt, ok := node.Get("this").(exp.DType); ok && snowflakeNestedTypes[dt] {
				node.Set("expressions", nil)
			}
		}
		return node
	}

	props := expression.GetExpr("properties")
	if expression.This().Is(exp.Schema) && !(props != nil && props.Find(exp.IcebergProperty) != nil) {
		for _, schemaExpression := range expression.This().Expressions() {
			if schemaExpression.Is(exp.ColumnDef) {
				columnType := schemaExpression.GetExpr("kind")
				if columnType.Is(exp.DataType) {
					columnType.Transform(flattenStructuredType, false)
				}
			}
		}
	}

	return expression
}

// _unnest_generate_date_array
func snowflakeUnnestGenerateDateArray(g *Generator, unnest *exp.Expression) {
	generateDateArray := unnest.Expressions()[0]
	start := generateDateArray.GetExpr("start")
	end := generateDateArray.GetExpr("end")
	step := generateDateArray.GetExpr("step")

	if start == nil || end == nil || !step.Is(exp.Interval) || step.Name() != "1" {
		return
	}

	unit := step.GetExpr("unit")

	unnestAlias := unnest.GetExpr("alias")
	var sequenceValueName any = "value"
	if unnestAlias != nil {
		unnestAlias = unnestAlias.Copy()
		if col := snowflakeSeqGet(exp.ExprList(unnestAlias.GetList("columns")), 0); col != nil {
			sequenceValueName = col
		}
	}

	// We'll add the next sequence value to the starting date and project the result
	var valueExpr *exp.Expression
	if s, ok := sequenceValueName.(string); ok {
		valueExpr = exp.New(exp.Column, "this", exp.ToIdentifier(s, nil))
	} else {
		valueExpr = sequenceValueName.(*exp.Expression)
	}
	dateAdd := exp.New(exp.DateAdd,
		"this", dlhCastType(start, exp.DTypeDATE, f3BaseTypeMapping, true),
		"expression", dlhCastType(valueExpr, exp.DTypeINT, f3BaseTypeMapping, true),
		"unit", mapDatePart(unit, dialect.FlagsFor("")),
	)

	// We use DATEDIFF to compute the number of sequence values needed
	datediff := snowflakeGenBuildDatediff(g, unit, end, start)
	numberSequence := exp.New(exp.GenerateSeries,
		"start", dlhNum("0"),
		"end", f4Binop(exp.Add, datediff, dlhNum("1")),
		"step", nil,
		"is_end_exclusive", true,
	)

	unnest.Set("expressions", []any{numberSequence})

	unnestParent := unnest.Parent()
	if unnestParent.Is(exp.Join) {
		sel := unnestParent.Parent()
		if sel.Is(exp.Select) {
			replaceColumnName := ""
			if s, ok := sequenceValueName.(string); ok {
				replaceColumnName = s
			} else {
				replaceColumnName = sequenceValueName.(*exp.Expression).Name()
			}

			// build_scope(select) approximation: columns in the current scope
			var columns []*exp.Expression
			transforms.FindAllInScope(sel, func(c *exp.Expression) {
				columns = append(columns, c)
			}, exp.Column)
			for _, column := range columns {
				if strings.EqualFold(column.Name(), replaceColumnName) {
					if column.Parent() == sel {
						column.Replace(snowflakeAs(dateAdd, replaceColumnName))
					} else {
						column.Replace(dateAdd)
					}
				}
			}

			lateral := exp.New(exp.Lateral, "this", unnestParent.This().Pop())
			unnestParent.Replace(exp.New(exp.Join, "this", lateral))
		}
	} else {
		sel := exp.New(exp.Select, "expressions", []any{snowflakeAs(dateAdd, sequenceValueName)})
		sel.Set("from_", exp.New(exp.From, "this", unnest.Copy()))
		unnest.Replace(exp.New(exp.Subquery, "this", sel, "alias", anyExprOrNil(unnestAlias)))
	}
}

// anyExprOrNil converts a possibly-nil expression to an untyped any.
func anyExprOrNil(e *exp.Expression) any {
	if e == nil {
		return nil
	}
	return e
}

// snowflakeFormatTime mirrors Python self.format_time(e), which returns None
// (skipped by format_args) when there is no format.
func snowflakeFormatTime(g *Generator, e *exp.Expression) any {
	if s := g.formatTime(e); s != "" {
		return s
	}
	return nil
}

// _transform_generate_date_array
func snowflakeTransformGenerateDateArray(g *Generator) transforms.Transform {
	return func(expression *exp.Expression) *exp.Expression {
		if expression.Is(exp.Select) {
			for _, generateDateArray := range expression.FindAll(exp.GenerateDateArray) {
				parent := generateDateArray.Parent()

				// If GENERATE_DATE_ARRAY is used directly as an array (e.g passed into ARRAY_LENGTH), the transformed Snowflake
				// query is the following (it'll be unnested properly on the next iteration due to copy):
				// SELECT ref(GENERATE_DATE_ARRAY(...)) -> SELECT ref((SELECT ARRAY_AGG(*) FROM UNNEST(GENERATE_DATE_ARRAY(...))))
				if !parent.Is(exp.Unnest) {
					unnest := exp.New(exp.Unnest, "expressions", []any{generateDateArray.Copy()})
					sel := exp.New(exp.Select, "expressions", []any{exp.New(exp.ArrayAgg, "this", exp.New(exp.Star))})
					sel.Set("from_", exp.New(exp.From, "this", unnest))
					generateDateArray.Replace(exp.New(exp.Subquery, "this", sel))
				}

				if parent.Is(exp.Unnest) && parent.Parent().Is(exp.From, exp.Join) &&
					len(parent.Expressions()) == 1 {
					snowflakeUnnestGenerateDateArray(g, parent)
				}
			}
		}

		return expression
	}
}

// _regexpextract_sql
func snowflakeRegexpExtractSQL(g *Generator, e *exp.Expression) string {
	// Other dialects don't support all of the following parameters, so we need to
	// generate default values as necessary to ensure the transpilation is correct
	group := e.GetExpr("group")

	// To avoid generating all these default values, we set group to None if
	// it's 0 (also default value) which doesn't trigger the following chain
	if group != nil && group.Name() == "0" {
		group = nil
	}

	parameters := e.GetExpr("parameters")
	if parameters == nil && group != nil {
		parameters = dlhStr("c")
	}
	occurrence := e.GetExpr("occurrence")
	if occurrence == nil && parameters != nil {
		occurrence = dlhNum("1")
	}
	position := e.GetExpr("position")
	if position == nil && occurrence != nil {
		position = dlhNum("1")
	}

	name := "REGEXP_SUBSTR_ALL"
	if e.Is(exp.RegexpExtract) {
		name = "REGEXP_SUBSTR"
	}

	return g.funcSQL(name,
		e.Get("this"),
		e.Get("expression"),
		anyExprOrNil(position),
		anyExprOrNil(occurrence),
		anyExprOrNil(parameters),
		anyExprOrNil(group),
	)
}

// _json_extract_value_array_sql
func snowflakeJSONExtractValueArraySQL(g *Generator, e *exp.Expression) string {
	jsonExtract := exp.New(exp.JSONExtract, "this", e.Get("this"), "expression", e.Get("expression"))
	ident := exp.ToIdentifier("x", nil)

	var this *exp.Expression
	if e.Is(exp.JSONValueArray) {
		this = dlhCastType(ident, exp.DTypeVARCHAR, f3BaseTypeMapping, true)
	} else {
		this = exp.New(exp.ParseJSON, "this", fmt.Sprintf("TO_JSON(%s)", dlhPyStr(ident)))
	}

	transformLambda := exp.New(exp.Lambda, "expressions", []any{ident}, "this", this)

	return g.funcSQL("TRANSFORM", jsonExtract, transformLambda)
}

// _qualify_unnested_columns
// Python builds an optimizer Scope; walk_in_scope-based approximation here
// (the optimizer package is not ported yet).
func snowflakeQualifyUnnestedColumns(expression *exp.Expression) *exp.Expression {
	if !expression.Is(exp.Select) {
		return expression
	}

	var unnests []*exp.Expression
	transforms.FindAllInScope(expression, func(n *exp.Expression) {
		unnests = append(unnests, n)
	}, exp.Unnest)

	if len(unnests) == 0 {
		return expression
	}

	takenSourceNames := transforms.ScopeReferenceNames(expression)
	initialSourceCount := len(takenSourceNames)
	columnSource := map[string]*exp.Expression{}
	unnestToIdentifier := map[*exp.Expression]*exp.Expression{}

	var unnestIdentifier *exp.Expression
	origExpression := expression.Copy()

	for _, unnest := range unnests {
		if !unnest.Parent().Is(exp.From, exp.Join) {
			continue
		}

		// Try to infer column names produced by an unnest operator. This is only possible
		// when we can peek into the (statically known) contents of the unnested value.
		unnestColumns := map[string]bool{}
		for _, unnestExpr := range unnest.Expressions() {
			if !unnestExpr.Is(exp.Array) {
				continue
			}

			for _, arrayExpr := range unnestExpr.Expressions() {
				structExprs := arrayExpr.Expressions()
				ok := arrayExpr.Is(exp.Struct) && len(structExprs) > 0
				if ok {
					for _, structExpr := range structExprs {
						if !structExpr.Is(exp.PropertyEQ) {
							ok = false
							break
						}
					}
				}
				if !ok {
					continue
				}

				for _, structExpr := range structExprs {
					unnestColumns[strings.ToLower(structExpr.This().Name())] = true
				}
				break
			}

			if len(unnestColumns) > 0 {
				break
			}
		}

		unnestAlias := unnest.GetExpr("alias")
		if unnestAlias == nil {
			aliasName := transforms.FindNewName(takenSourceNames, "value")
			takenSourceNames[aliasName] = true

			// Produce a `TableAlias` AST similar to what is produced for BigQuery. This
			// will be corrected later, when we generate SQL for the `Unnest` AST node.
			aliasedUnnest := unnest.Copy()
			tableAlias := exp.New(exp.TableAlias, "this", nil)
			aliasedUnnest.Set("alias", tableAlias)
			tableAlias.Append("columns", exp.ToIdentifier(aliasName, nil))
			unnest.Replace(aliasedUnnest)

			unnestIdentifier = exp.ExprList(tableAlias.GetList("columns"))[0]
		} else {
			aliasColumns := exp.ExprList(unnestAlias.GetList("columns"))
			unnestIdentifier = unnestAlias.This()
			if unnestIdentifier == nil {
				unnestIdentifier = snowflakeSeqGet(aliasColumns, 0)
			}
		}

		if !unnestIdentifier.Is(exp.Identifier) {
			return origExpression
		}

		unnestToIdentifier[unnest] = unnestIdentifier
		for c := range unnestColumns {
			columnSource[c] = unnestIdentifier
		}
	}

	var columns []*exp.Expression
	transforms.FindAllInScope(expression, func(c *exp.Expression) {
		columns = append(columns, c)
	}, exp.Column)

	for _, column := range columns {
		if column.Text("table") != "" {
			continue
		}

		table := columnSource[strings.ToLower(column.Name())]
		if unnestIdentifier != nil && table == nil && initialSourceCount == 1 &&
			!strings.EqualFold(column.Name(), unnestIdentifier.Name()) {
			unnestAncestor := column.FindAncestor(exp.Unnest, exp.Select)
			if unnestAncestor.Is(exp.Unnest) {
				ancestorIdentifier := unnestToIdentifier[unnestAncestor]
				if ancestorIdentifier != nil &&
					strings.EqualFold(ancestorIdentifier.Name(), unnestIdentifier.Name()) {
					continue
				}
			}

			table = unnestIdentifier
		}

		if table != nil {
			column.Set("table", table.Copy())
		} else {
			column.Set("table", nil)
		}
	}

	return expression
}

// _eliminate_dot_variant_lookup
func snowflakeEliminateDotVariantLookup(expression *exp.Expression) *exp.Expression {
	if expression.Is(exp.Select) {
		// This transformation is used to facilitate transpilation of BigQuery `UNNEST` operations
		// to Snowflake. It should not affect roundtrip because `Unnest` nodes cannot be produced
		// by Snowflake's parser.
		//
		// Additionally, at the time of writing this, BigQuery is the only dialect that produces a
		// `TableAlias` node that only fills `columns` and not `this`, due to `UNNEST_COLUMN_ONLY`.
		unnestAliases := map[string]bool{}
		transforms.FindAllInScope(expression, func(unnest *exp.Expression) {
			unnestAlias := unnest.GetExpr("alias")
			if unnestAlias.Is(exp.TableAlias) && unnestAlias.This() == nil &&
				len(unnestAlias.GetList("columns")) == 1 {
				unnestAliases[exp.ExprList(unnestAlias.GetList("columns"))[0].Name()] = true
			}
		}, exp.Unnest)

		if len(unnestAliases) > 0 {
			var columns []*exp.Expression
			transforms.FindAllInScope(expression, func(c *exp.Expression) {
				columns = append(columns, c)
			}, exp.Column)
			for _, c := range columns {
				if unnestAliases[c.Text("table")] {
					bracketLHS := c.GetExpr("table")
					bracketRHS := dlhStr(c.Name())
					bracket := exp.New(exp.Bracket, "this", bracketLHS, "expressions", []any{bracketRHS})

					if c.Parent() == expression {
						// Retain column projection names by using aliases
						c.Replace(exp.New(exp.Alias, "this", bracket, "alias", c.This().Copy()))
					} else {
						c.Replace(bracket)
					}
				}
			}
		}
	}

	return expression
}

// build_object_construct (imported from parsers/snowflake.py; build_var_map +
// Struct conversion)
func snowflakeGenBuildObjectConstruct(args []any) *exp.Expression {
	// parser.build_var_map
	if len(args) == 1 {
		if e, ok := args[0].(*exp.Expression); ok && e.IsStar() {
			return exp.New(exp.StarMap, "this", e)
		}
	}
	var keys []any
	var values []any
	for i := 0; i < len(args); i += 2 {
		keys = append(keys, args[i])
		if i+1 < len(args) {
			values = append(values, args[i+1])
		}
	}

	expressions := []any{}
	for i := 0; i < len(keys) && i < len(values); i++ {
		expressions = append(expressions, exp.New(exp.PropertyEQ, "this", keys[i], "expression", values[i]))
	}
	return exp.New(exp.Struct, "expressions", expressions)
}

// sortarray_sql
func snowflakeSortArraySQL(g *Generator, e *exp.Expression) string {
	asc := e.GetExpr("asc")
	var nullsFirst any = e.Get("nulls_first")
	if asc.Is(exp.Boolean) && !asc.GetBool("this") {
		if nf, ok := nullsFirst.(*exp.Expression); ok && nf.Is(exp.Boolean) && nf.GetBool("this") {
			nullsFirst = nil
		}
	}
	return g.funcSQL("ARRAY_SORT", e.Get("this"), anyExprOrNil(asc), nullsFirst)
}

// nthvalue_sql
func snowflakeNthValueSQL(g *Generator, e *exp.Expression) string {
	result := g.funcSQL("NTH_VALUE", e.Get("this"), e.Get("offset"))

	fromFirst := e.Get("from_first")

	if fromFirst != nil {
		if truthyValue(fromFirst) {
			result += " FROM FIRST"
		} else {
			result += " FROM LAST"
		}
	}

	return result
}

// with_properties
func snowflakeWithProperties(g *Generator, properties *exp.Expression) string {
	return g.propertiesOpts(properties, g.sep(""), " ", "", false)
}

// values_sql
func snowflakeValuesSQL(g *Generator, e *exp.Expression) string {
	valuesAsTable := true
	if e.Find(snowflakeUnsupportedValuesExpressions...) != nil {
		valuesAsTable = false
	}

	return g.valuesSQL(e, valuesAsTable)
}

// datatype_sql
func snowflakeDatatypeSQL(g *Generator, e *exp.Expression) string {
	// Check if this is a FLOAT type nested inside a VECTOR type
	// VECTOR only accepts FLOAT (not DOUBLE), INT, and STRING as element types
	// https://docs.snowflake.com/en/sql-reference/data-types-vector
	if f3IsType(e, exp.DTypeDOUBLE) {
		parent := e.Parent()
		if parent.Is(exp.DataType) && f3IsType(parent, exp.DTypeVECTOR) {
			// Preserve FLOAT for VECTOR types instead of mapping to synonym DOUBLE
			return "FLOAT"
		}
	}

	expressions := e.Expressions()
	if len(expressions) > 0 && f3IsTypeIn(e, snowflakeStructTypes) {
		for _, fieldType := range expressions {
			// The correct syntax is OBJECT [ (<key> <value_type [NOT NULL] [, ...]) ]
			if fieldType.Is(exp.DataType) {
				return "OBJECT"
			}
			if fieldType.Is(exp.ColumnDef) && fieldType.This() != nil && fieldType.This().IsString() {
				// Doing OBJECT('foo' VARCHAR) is invalid snowflake Syntax. Moreover, besides
				// converting 'foo' into an identifier, we also need to quote it because these
				// keys are case-sensitive.
				quoted := true
				fieldType.This().Replace(exp.ToIdentifier(fieldType.Name(), &quoted))
			}
		}
	}

	return g.datatypeSQL(e)
}

// tonumber_sql
func snowflakeToNumberSQL(g *Generator, e *exp.Expression) string {
	precision := e.GetExpr("precision")
	scale := e.GetExpr("scale")

	defaultPrecision := precision.Is(exp.Literal) && precision.Name() == "38"
	defaultScale := scale.Is(exp.Literal) && scale.Name() == "0"

	if defaultPrecision && defaultScale {
		precision = nil
		scale = nil
	} else if defaultScale {
		scale = nil
	}

	funcName := "TO_NUMBER"
	if truthyValue(e.Get("safe")) {
		funcName = "TRY_TO_NUMBER"
	}

	return g.funcSQL(funcName,
		e.Get("this"),
		e.Get("format"),
		anyExprOrNil(precision),
		anyExprOrNil(scale),
	)
}

// timestampfromparts_sql
func snowflakeTimestampFromPartsSQL(g *Generator, e *exp.Expression) string {
	milli := e.GetExpr("milli")
	if milli != nil {
		milliToNano := f4Binop(exp.Mul, milli.Pop(), dlhNum("1000000"))
		e.Set("nano", milliToNano)
	}

	return renameFunc("TIMESTAMP_FROM_PARTS")(g, e)
}

// cast_sql
func snowflakeCastSQLPrefix(g *Generator, e *exp.Expression, safePrefix string) string {
	if f3IsType(e, exp.DTypeGEOGRAPHY) {
		return g.funcSQL("TO_GEOGRAPHY", e.Get("this"))
	}
	if f3IsType(e, exp.DTypeGEOMETRY) {
		return g.funcSQL("TO_GEOMETRY", e.Get("this"))
	}

	return g.castSQLPrefix(e, safePrefix)
}

// trycast_sql
func snowflakeTryCastSQL(g *Generator, e *exp.Expression) string {
	value := e.This()

	// Python annotates `value` with optimizer.annotate_types when it has no
	// type (not ported); literal-only inference instead.
	isText := f3IsTypeIn(value, snowflakeTextTypes)
	if value.Type() == nil && value.IsExactly(exp.Literal) && value.IsString() {
		isText = true
	}

	// Snowflake requires that TRY_CAST's value be a string
	// If TRY_CAST is being roundtripped (since Snowflake is the only dialect that sets "requires_string") or
	// if we can deduce that the value is a string, then we can generate TRY_CAST
	if truthyValue(e.Get("requires_string")) || isText {
		return snowflakeCastSQLPrefix(g, e, "TRY_")
	}

	return snowflakeCastSQLPrefix(g, e, "")
}

// log_sql
func snowflakeLogSQL(g *Generator, e *exp.Expression) string {
	if e.Expr() == nil {
		return g.funcSQL("LN", e.Get("this"))
	}

	return g.logSQL(e)
}

// greatest_sql
func snowflakeGreatestSQL(g *Generator, e *exp.Expression) string {
	name := "GREATEST"
	if truthyValue(e.Get("ignore_nulls")) {
		name = "GREATEST_IGNORE_NULLS"
	}
	args := append([]any{e.Get("this")}, e.GetList("expressions")...)
	return g.funcSQL(name, args...)
}

// least_sql
func snowflakeLeastSQL(g *Generator, e *exp.Expression) string {
	name := "LEAST"
	if truthyValue(e.Get("ignore_nulls")) {
		name = "LEAST_IGNORE_NULLS"
	}
	args := append([]any{e.Get("this")}, e.GetList("expressions")...)
	return g.funcSQL(name, args...)
}

// generator_sql
func snowflakeGeneratorSQL(g *Generator, e *exp.Expression) string {
	var args []any
	rowcount := e.GetExpr("rowcount")
	timelimit := e.GetExpr("timelimit")

	if rowcount != nil {
		args = append(args, exp.New(exp.Kwarg, "this", exp.NewVar("ROWCOUNT"), "expression", rowcount))
	}
	if timelimit != nil {
		args = append(args, exp.New(exp.Kwarg, "this", exp.NewVar("TIMELIMIT"), "expression", timelimit))
	}

	return g.funcSQL("GENERATOR", args...)
}

// unnest_sql
func snowflakeUnnestSQL(g *Generator, e *exp.Expression) string {
	unnestAlias := e.GetExpr("alias")
	offset := e.GetExpr("offset")

	var unnestAliasColumns []*exp.Expression
	if unnestAlias != nil {
		unnestAliasColumns = exp.ExprList(unnestAlias.GetList("columns"))
	}
	value := snowflakeSeqGet(unnestAliasColumns, 0)
	if value == nil {
		value = exp.ToIdentifier("value", nil)
	}

	var offsetColumn *exp.Expression
	if offset != nil {
		offsetColumn = offset.Pop()
	} else {
		offsetColumn = exp.ToIdentifier("index", nil)
	}

	columns := []any{
		exp.ToIdentifier("seq", nil),
		exp.ToIdentifier("key", nil),
		exp.ToIdentifier("path", nil),
		offsetColumn,
		value,
		exp.ToIdentifier("this", nil),
	}

	if unnestAlias != nil {
		unnestAlias.Set("columns", columns)
	} else {
		unnestAlias = exp.New(exp.TableAlias, "this", "_u", "columns", columns)
	}

	tableInput := g.sql(e.Expressions()[0])
	if !strings.HasPrefix(tableInput, "INPUT =>") {
		tableInput = "INPUT => " + tableInput
	}

	expressionParent := e.Parent()

	explode := "TABLE(FLATTEN(" + tableInput + "))"
	if expressionParent.Is(exp.Lateral) {
		explode = "FLATTEN(" + tableInput + ")"
	}
	alias := g.sql(unnestAlias)
	if alias != "" {
		alias = " AS " + alias
	}
	valueSQL := ""
	if !expressionParent.Is(exp.From, exp.Join, exp.Lateral) {
		valueSQL = dlhPyStr(value) + " FROM "
	}

	return valueSQL + explode + alias
}

// show_sql
func snowflakeShowSQL(g *Generator, e *exp.Expression) string {
	terse := ""
	if truthyValue(e.Get("terse")) {
		terse = "TERSE "
	}
	iceberg := ""
	if truthyValue(e.Get("iceberg")) {
		iceberg = "ICEBERG "
	}
	history := ""
	if truthyValue(e.Get("history")) {
		history = " HISTORY"
	}
	like := g.sql(e, "like")
	if like != "" {
		like = " LIKE " + like
	}

	scope := g.sql(e, "scope")
	if scope != "" {
		scope = " " + scope
	}

	scopeKind := g.sql(e, "scope_kind")
	if scopeKind != "" {
		scopeKind = " IN " + scopeKind
	}

	startsWith := g.sql(e, "starts_with")
	if startsWith != "" {
		startsWith = " STARTS WITH " + startsWith
	}

	limit := g.sql(e, "limit")

	from := g.sql(e, "from_")
	if from != "" {
		from = " FROM " + from
	}

	privileges := g.expressions(e, exprsOpts{Key: "privileges", Flat: true})
	if privileges != "" {
		privileges = " WITH PRIVILEGES " + privileges
	}

	return "SHOW " + terse + iceberg + e.Name() + history + like + scopeKind + scope + startsWith + limit + from + privileges
}

// rowaccessproperty_sql
func snowflakeRowAccessPropertySQL(g *Generator, e *exp.Expression) string {
	if e.This() == nil {
		return "ROW ACCESS"
	}
	on := ""
	if len(e.Expressions()) > 0 {
		on = " ON (" + g.expressions(e, exprsOpts{Flat: true}) + ")"
	}
	return "WITH ROW ACCESS POLICY " + g.sql(e, "this") + on
}

// describe_sql
func snowflakeDescribeSQL(g *Generator, e *exp.Expression) string {
	kindValue := e.Text("kind")
	if kindValue == "" {
		kindValue = "TABLE"
	}

	properties := e.GetExpr("properties")
	var kind string
	if properties != nil {
		qualifier := g.expressions(properties, exprsOpts{Sep: " "})
		kind = " " + qualifier + " " + kindValue
	} else {
		kind = " " + kindValue
	}

	this := " " + g.sql(e, "this")
	expressions := g.expressions(e, exprsOpts{Flat: true})
	if expressions != "" {
		expressions = " " + expressions
	}
	return "DESCRIBE" + kind + this + expressions
}

// generatedasidentitycolumnconstraint_sql
func snowflakeGeneratedAsIdentitySQL(g *Generator, e *exp.Expression) string {
	start := ""
	if s := e.GetExpr("start"); s != nil {
		start = " START " + dlhPyStr(s)
	}
	increment := ""
	if i := e.GetExpr("increment"); i != nil {
		increment = " INCREMENT " + dlhPyStr(i)
	}

	orderClause := ""
	if order := e.Get("order"); order != nil {
		if truthyValue(order) {
			orderClause = " ORDER"
		} else {
			orderClause = " NOORDER"
		}
	}

	return "AUTOINCREMENT" + start + increment + orderClause
}

// struct_sql
func snowflakeStructSQL(g *Generator, e *exp.Expression) string {
	exprs := e.Expressions()
	if len(exprs) == 1 {
		arg := exprs[0]
		if arg.IsStar() || (arg.Is(exp.ILike) && arg.This().IsStar()) {
			// Wildcard syntax: https://docs.snowflake.com/en/sql-reference/data-types-semistructured#object
			return "{" + g.sql(exprs[0]) + "}"
		}
	}

	var keys []any
	var values []any

	for i, ex := range exprs {
		if ex.Is(exp.PropertyEQ) {
			if ex.This().Is(exp.Identifier) {
				keys = append(keys, dlhStr(ex.Name()))
			} else {
				keys = append(keys, ex.This())
			}
			values = append(values, ex.Expr())
		} else {
			keys = append(keys, dlhStr(fmt.Sprintf("_%d", i)))
			values = append(values, ex)
		}
	}

	var args []any
	for i := range keys {
		args = append(args, keys[i], values[i])
	}

	return g.funcSQL("OBJECT_CONSTRUCT", args...)
}

// approxquantile_sql (@unsupported_args("weight", "accuracy"))
func snowflakeApproxQuantileSQL(g *Generator, e *exp.Expression) string {
	g.f3UnsupportedArgs(e, "weight", "accuracy")
	return g.funcSQL("APPROX_PERCENTILE", e.Get("this"), e.Get("quantile"))
}

// alterset_sql
func snowflakeAlterSetSQL(g *Generator, e *exp.Expression) string {
	exprs := g.expressions(e, exprsOpts{Flat: true})
	if exprs != "" {
		exprs = " " + exprs
	}
	fileFormat := g.expressions(e, exprsOpts{Key: "file_format", Flat: true, Sep: " "})
	if fileFormat != "" {
		fileFormat = " STAGE_FILE_FORMAT = (" + fileFormat + ")"
	}
	copyOptions := g.expressions(e, exprsOpts{Key: "copy_options", Flat: true, Sep: " "})
	if copyOptions != "" {
		copyOptions = " STAGE_COPY_OPTIONS = (" + copyOptions + ")"
	}
	tag := g.expressions(e, exprsOpts{Key: "tag", Flat: true})
	if tag != "" {
		tag = " TAG " + tag
	}

	return "SET" + exprs + fileFormat + copyOptions + tag
}

// strtotime_sql
func snowflakeStrToTimeSQL(g *Generator, e *exp.Expression) string {
	// target_type is stored as a DataType instance
	targetType := e.GetExpr("target_type")

	// Get the type enum from DataType instance or from type annotation
	var typeEnum exp.DType
	if targetType.Is(exp.DataType) {
		typeEnum, _ = targetType.Get("this").(exp.DType)
	} else if t := e.RawType(); t != nil {
		typeEnum, _ = t.Get("this").(exp.DType)
	} else {
		typeEnum = exp.DTypeTIMESTAMP
	}

	funcName, ok := snowflakeGenTimestampTypes[typeEnum]
	if !ok {
		funcName = "TO_TIMESTAMP"
	}

	prefix := ""
	if truthyValue(e.Get("safe")) {
		prefix = "TRY_"
	}

	return g.funcSQL(prefix+funcName, e.Get("this"), snowflakeFormatTime(g, e))
}

// timestampsub_sql
func snowflakeTimestampSubSQL(g *Generator, e *exp.Expression) string {
	return g.sql(exp.New(exp.TimestampAdd,
		"this", e.Get("this"),
		"expression", f4Binop(exp.Mul, e.Expr(), dlhNum("-1")),
		"unit", e.Get("unit"),
	))
}

// jsonextract_sql
func snowflakeJSONExtractSQL(g *Generator, e *exp.Expression) string {
	var this any = e.This()

	// JSON strings are valid coming from other dialects such as BQ so
	// for these cases we PARSE_JSON preemptively
	if !e.This().Is(exp.ParseJSON, exp.JSONExtract) && !truthyValue(e.Get("requires_json")) {
		this = exp.New(exp.ParseJSON, "this", e.This())
	}

	return g.funcSQL("GET_PATH", this, e.Get("expression"))
}

// timetostr_sql
func snowflakeTimeToStrSQL(g *Generator, e *exp.Expression) string {
	this := e.This()
	if this.IsString() {
		this = dlhCastType(this, exp.DTypeTIMESTAMP, f3BaseTypeMapping, true)
	}

	return g.funcSQL("TO_CHAR", this, snowflakeFormatTime(g, e))
}

// datesub_sql
func snowflakeDateSubSQL(g *Generator, e *exp.Expression) string {
	value := e.Expr()
	if value != nil {
		value.Replace(f4Binop(exp.Mul, value, dlhNum("-1")))
	} else {
		g.unsupported("DateSub cannot be transpiled if the subtracted count is unknown")
	}

	return dateDeltaSQL("DATEADD", false)(g, e)
}

// select_sql
func snowflakeSelectSQL(g *Generator, e *exp.Expression) string {
	limit := e.GetExpr("limit")
	offset := e.GetExpr("offset")
	if offset != nil && limit == nil {
		e.Set("limit", exp.New(exp.Limit, "expression", exp.New(exp.Null)))
	}
	return g.selectSQL(e)
}

// createable_sql
func snowflakeCreateableSQL(g *Generator, e *exp.Expression, locations map[string][]*exp.Expression) string {
	isMaterialized := e.Find(exp.MaterializedProperty)
	copyGrantsProperty := e.Find(exp.CopyGrantsProperty)

	if strings.ToUpper(e.Text("kind")) == "VIEW" && isMaterialized != nil && copyGrantsProperty != nil {
		// For materialized views, COPY GRANTS is located *before* the columns list
		// This is in contrast to normal views where COPY GRANTS is located *after* the columns list
		// We default CopyGrantsProperty to POST_SCHEMA which means we need to output it POST_NAME if a materialized view is detected
		// ref: https://docs.snowflake.com/en/sql-reference/sql/create-materialized-view#syntax
		// ref: https://docs.snowflake.com/en/sql-reference/sql/create-view#syntax
		postSchemaProperties := locations["POST_SCHEMA"]
		for i, prop := range postSchemaProperties {
			if prop == copyGrantsProperty {
				locations["POST_SCHEMA"] = append(postSchemaProperties[:i], postSchemaProperties[i+1:]...)
				break
			}
		}

		thisName := g.sql(e.This(), "this")
		copyGrants := g.sql(copyGrantsProperty)
		thisSchema := g.schemaColumnsSQL(e.This())
		if thisSchema != "" {
			thisSchema = g.sep(" ") + thisSchema
		}

		return thisName + g.sep(" ") + copyGrants + thisSchema
	}

	return g.createableSQLBase(e, locations)
}

// arrayagg_sql
func snowflakeArrayAggSQL(g *Generator, e *exp.Expression) string {
	this := e.This()

	// If an ORDER BY clause is present, we need to remove it from ARRAY_AGG
	// and add it later as part of the WITHIN GROUP clause
	var order *exp.Expression
	if this.Is(exp.Order) {
		order = this
	}
	if order != nil {
		e.Set("this", order.This().Pop())
	}

	exprSQL := g.arrayaggSQL(e)

	if order != nil {
		exprSQL = g.sql(exp.New(exp.WithinGroup, "this", exprSQL, "expression", order))
	}

	return exprSQL
}

// arraydistinct_sql
func snowflakeArrayDistinctSQL(g *Generator, e *exp.Expression) string {
	if truthyValue(e.Get("check_null")) {
		return g.funcSQL("ARRAY_DISTINCT", e.Get("this"))
	}
	return g.funcSQL("ARRAY_DISTINCT", exp.New(exp.ArrayCompact, "this", e.Get("this")))
}

// arraytostring_sql
func snowflakeArrayToStringSQL(g *Generator, e *exp.Expression) string {
	return g.funcSQL("ARRAY_TO_STRING", e.Get("this"), e.Get("expression"))
}

// array_sql
func snowflakeArraySQL(g *Generator, e *exp.Expression) string {
	expressions := e.Expressions()

	firstExpr := snowflakeSeqGet(expressions, 0)
	if firstExpr.Is(exp.Select) {
		// SELECT AS STRUCT foo AS alias_foo -> ARRAY_AGG(OBJECT_CONSTRUCT('alias_foo', foo))
		if strings.ToUpper(firstExpr.Text("kind")) == "STRUCT" {
			var objectConstructArgs []any
			for _, expr := range firstExpr.Expressions() {
				// Alias case: SELECT AS STRUCT foo AS alias_foo -> OBJECT_CONSTRUCT('alias_foo', foo)
				// Column case: SELECT AS STRUCT foo -> OBJECT_CONSTRUCT('foo', foo)
				name := expr
				if expr.Is(exp.Alias) {
					name = expr.This()
				}

				objectConstructArgs = append(objectConstructArgs, dlhStr(expr.AliasOrName()), name)
			}

			arrayAgg := exp.New(exp.ArrayAgg, "this", snowflakeGenBuildObjectConstruct(objectConstructArgs))

			firstExpr.Set("kind", nil)
			firstExpr.Set("expressions", []any{arrayAgg})

			return g.sql(exp.New(exp.Subquery, "this", firstExpr.Copy()))
		}
	}

	return inlineArraySQL(g, e)
}

// currentdate_sql
func snowflakeCurrentDateSQL(g *Generator, e *exp.Expression) string {
	zone := g.sql(e, "this")
	if zone == "" {
		return g.currentDateSQL(e)
	}

	expr := exp.New(exp.Cast,
		"this", exp.New(exp.ConvertTimezone, "target_tz", zone, "timestamp", exp.New(exp.CurrentTimestamp)),
		"to", exp.New(exp.DataType, "this", exp.DTypeDATE),
	)
	return g.sql(expr)
}

// dot_sql
func snowflakeDotSQL(g *Generator, e *exp.Expression) string {
	this := e.This()

	// Python annotates `this` with optimizer.annotate_types when it has no
	// type (not ported); existing annotations (e.g. cast targets) only.
	if !this.Is(exp.Dot) && f3IsType(this, exp.DTypeSTRUCT) {
		// Generate colon notation for the top level STRUCT
		return g.sql(this) + ":" + g.sql(e, "expression")
	}

	return g.dotSQL(e)
}

// modelattribute_sql
func snowflakeModelAttributeSQL(g *Generator, e *exp.Expression) string {
	return g.sql(e, "this") + "!" + g.sql(e, "expression")
}

// format_sql
func snowflakeFormatSQL(g *Generator, e *exp.Expression) string {
	if strings.ToLower(e.Name()) == "%s" && len(e.Expressions()) == 1 {
		return g.funcSQL("TO_CHAR", e.Expressions()[0])
	}

	return g.functionFallbackSQL(e)
}

// splitpart_sql
func snowflakeSplitPartSQL(g *Generator, e *exp.Expression) string {
	// Set part_index to 1 if missing
	if !truthyValue(e.Get("delimiter")) {
		e.Set("delimiter", dlhStr(" "))
	}

	if !truthyValue(e.Get("part_index")) {
		e.Set("part_index", dlhNum("1"))
	}

	return renameFunc("SPLIT_PART")(g, e)
}

// uniform_sql
func snowflakeUniformSQL(g *Generator, e *exp.Expression) string {
	gen := e.GetExpr("gen")
	seed := e.GetExpr("seed")

	// From Databricks UNIFORM(min, max, seed) -> Wrap gen in RANDOM(seed)
	if seed != nil {
		gen = exp.New(exp.Rand, "this", seed)
	}

	// No gen argument (from Databricks 2-arg UNIFORM(min, max)) -> Add RANDOM()
	if gen == nil {
		gen = exp.New(exp.Rand)
	}

	return g.funcSQL("UNIFORM", e.Get("this"), e.Get("expression"), gen)
}

// window_sql
func snowflakeWindowSQL(g *Generator, e *exp.Expression) string {
	spec := e.GetExpr("spec")
	this := e.This()

	isRanking := this.Is(exp.FirstValue, exp.LastValue, exp.NthValue) ||
		(this.Is(exp.RespectNulls, exp.IgnoreNulls) &&
			this.This().Is(exp.FirstValue, exp.LastValue, exp.NthValue))

	if isRanking && spec != nil &&
		strings.ToUpper(spec.Text("kind")) == "ROWS" &&
		strings.ToUpper(spec.Text("start")) == "UNBOUNDED" &&
		strings.ToUpper(spec.Text("start_side")) == "PRECEDING" &&
		strings.ToUpper(spec.Text("end")) == "UNBOUNDED" &&
		strings.ToUpper(spec.Text("end_side")) == "FOLLOWING" {
		// omit the default window from window ranking functions
		e.Set("spec", nil)
	}
	return g.windowSQL(e)
}

func init() {
	handlers := map[exp.Kind]handler{
		exp.ApproxDistinct: renameFunc("APPROX_COUNT_DISTINCT"),
		exp.ArgMax:         renameFunc("MAX_BY"),
		exp.ArgMin:         renameFunc("MIN_BY"),
		exp.Array: snowflakePreprocess(snowflakeArraySQL,
			transforms.InheritStructFieldNames),
		exp.ArrayConcat:  arrayConcatSQL("ARRAY_CAT"),
		exp.ArrayAppend:  arrayAppendSQL("ARRAY_APPEND", false),
		exp.ArrayPrepend: arrayAppendSQL("ARRAY_PREPEND", false),
		exp.ArrayContains: func(g *Generator, e *exp.Expression) string {
			var arg any
			if v, ok := e.Get("ensure_variant").(bool); ok && !v {
				arg = e.Get("expression")
			} else {
				arg = dlhCastType(e.Expr(), exp.DTypeVARIANT, f3BaseTypeMapping, false)
			}
			return g.funcSQL("ARRAY_CONTAINS", arg, e.Get("this"))
		},
		exp.ArrayPosition: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("ARRAY_POSITION", e.Get("expression"), e.Get("this"))
		},
		exp.ArrayIntersect: renameFunc("ARRAY_INTERSECTION"),
		exp.ArrayOverlaps:  renameFunc("ARRAYS_OVERLAP"),
		exp.AtTimeZone: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("CONVERT_TIMEZONE", e.Get("zone"), e.Get("this"))
		},
		exp.BitwiseOr:         renameFunc("BITOR"),
		exp.BitwiseXor:        renameFunc("BITXOR"),
		exp.BitwiseAnd:        renameFunc("BITAND"),
		exp.BitwiseAndAgg:     renameFunc("BITANDAGG"),
		exp.BitwiseOrAgg:      renameFunc("BITORAGG"),
		exp.BitwiseXorAgg:     renameFunc("BITXORAGG"),
		exp.BitwiseNot:        renameFunc("BITNOT"),
		exp.BitwiseLeftShift:  renameFunc("BITSHIFTLEFT"),
		exp.BitwiseRightShift: renameFunc("BITSHIFTRIGHT"),
		exp.Create: snowflakePreprocess(func(g *Generator, e *exp.Expression) string {
			return g.createSQL(e)
		}, snowflakeFlattenStructuredTypesUnlessIceberg),
		exp.CurrentTimestamp: func(g *Generator, e *exp.Expression) string {
			if truthyValue(e.Get("sysdate")) {
				return g.funcSQL("SYSDATE")
			}
			return g.functionFallbackSQL(e)
		},
		exp.CurrentSchemas: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("CURRENT_SCHEMAS")
		},
		exp.Localtime: func(g *Generator, e *exp.Expression) string {
			if e.This() != nil {
				return g.funcSQL("CURRENT_TIME", e.Get("this"))
			}
			return "CURRENT_TIME"
		},
		exp.Localtimestamp: func(g *Generator, e *exp.Expression) string {
			if e.This() != nil {
				return g.funcSQL("CURRENT_TIMESTAMP", e.Get("this"))
			}
			return "CURRENT_TIMESTAMP"
		},
		exp.DateAdd:      dateDeltaSQL("DATEADD", false),
		exp.DateDiff:     dateDeltaSQL("DATEDIFF", false),
		exp.DatetimeAdd:  dateDeltaSQL("TIMESTAMPADD", false),
		exp.DatetimeDiff: timestampdiffSQL,
		exp.DateStrToDate: func(g *Generator, e *exp.Expression) string {
			return datestrtodateSQL(g, e)
		},
		exp.Decrypt: func(g *Generator, e *exp.Expression) string {
			name := "DECRYPT"
			if truthyValue(e.Get("safe")) {
				name = "TRY_DECRYPT"
			}
			return g.funcSQL(name, e.Get("this"), e.Get("passphrase"), e.Get("aad"), e.Get("encryption_method"))
		},
		exp.DecryptRaw: func(g *Generator, e *exp.Expression) string {
			name := "DECRYPT_RAW"
			if truthyValue(e.Get("safe")) {
				name = "TRY_DECRYPT_RAW"
			}
			return g.funcSQL(name, e.Get("this"), e.Get("key"), e.Get("iv"), e.Get("aad"),
				e.Get("encryption_method"), e.Get("aead"))
		},
		exp.DayOfMonth:   renameFunc("DAYOFMONTH"),
		exp.DayOfWeek:    renameFunc("DAYOFWEEK"),
		exp.DayOfWeekIso: renameFunc("DAYOFWEEKISO"),
		exp.DayOfYear:    renameFunc("DAYOFYEAR"),
		exp.DotProduct:   renameFunc("VECTOR_INNER_PRODUCT"),
		exp.Explode:      renameFunc("FLATTEN"),
		exp.Extract: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("DATE_PART", mapDatePart(e.This(), g.flags), e.Get("expression"))
		},
		exp.CosineDistance:    renameFunc("VECTOR_COSINE_SIMILARITY"),
		exp.EuclideanDistance: renameFunc("VECTOR_L2_DISTANCE"),
		exp.HandlerProperty: func(g *Generator, e *exp.Expression) string {
			return "HANDLER = " + g.sql(e, "this")
		},
		exp.FileFormatProperty: func(g *Generator, e *exp.Expression) string {
			return "FILE_FORMAT=(" + g.expressions(e, exprsOpts{Sep: " "}) + ")"
		},
		exp.FromTimeZone: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("CONVERT_TIMEZONE", e.Get("zone"), "'UTC'", e.Get("this"))
		},
		exp.GenerateSeries: func(g *Generator, e *exp.Expression) string {
			var end any = e.Get("end")
			if !truthyValue(e.Get("is_end_exclusive")) {
				end = f4Binop(exp.Add, e.GetExpr("end"), dlhNum("1"))
			}
			return g.funcSQL("ARRAY_GENERATE_RANGE", e.Get("start"), end, e.Get("step"))
		},
		exp.GetExtract: renameFunc("GET"),
		exp.GroupConcat: func(g *Generator, e *exp.Expression) string {
			return groupconcatSQL(g, e, "LISTAGG", "", true, false)
		},
		exp.If: ifSQL("IFF", "NULL"),
		exp.JSONArray: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TO_VARIANT", g.funcSQL("ARRAY_CONSTRUCT", e.GetList("expressions")...))
		},
		exp.JSONExtractArray: snowflakeJSONExtractValueArraySQL,
		exp.JSONExtractScalar: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("JSON_EXTRACT_PATH_TEXT", e.Get("this"), e.Get("expression"))
		},
		exp.JSONKeys: renameFunc("OBJECT_KEYS"),
		exp.JSONObject: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("OBJECT_CONSTRUCT_KEEP_NULL", e.GetList("expressions")...)
		},
		exp.JSONPathRoot:   func(g *Generator, e *exp.Expression) string { return "" },
		exp.JSONValueArray: snowflakeJSONExtractValueArraySQL,
		exp.Levenshtein: func(g *Generator, e *exp.Expression) string {
			g.f3UnsupportedArgs(e, "ins_cost", "del_cost", "sub_cost")
			return renameFunc("EDITDISTANCE")(g, e)
		},
		exp.LocationProperty: func(g *Generator, e *exp.Expression) string {
			return "LOCATION=" + g.sql(e, "this")
		},
		exp.LogicalAnd: renameFunc("BOOLAND_AGG"),
		exp.LogicalOr:  renameFunc("BOOLOR_AGG"),
		exp.Map: func(g *Generator, e *exp.Expression) string {
			return varMapSQL(g, e, "OBJECT_CONSTRUCT")
		},
		exp.ManhattanDistance: renameFunc("VECTOR_L1_DISTANCE"),
		exp.MakeInterval: func(g *Generator, e *exp.Expression) string {
			return noMakeIntervalSQL(g, e, ", ")
		},
		exp.Max: maxOrGreatest,
		exp.Min: minOrLeast,
		exp.ParseJSON: func(g *Generator, e *exp.Expression) string {
			name := "PARSE_JSON"
			if truthyValue(e.Get("safe")) {
				name = "TRY_PARSE_JSON"
			}
			return g.funcSQL(name, e.Get("this"))
		},
		exp.ToBinary: func(g *Generator, e *exp.Expression) string {
			name := "TO_BINARY"
			if truthyValue(e.Get("safe")) {
				name = "TRY_TO_BINARY"
			}
			return g.funcSQL(name, e.Get("this"), e.Get("format"))
		},
		exp.ToBoolean: func(g *Generator, e *exp.Expression) string {
			name := "TO_BOOLEAN"
			if truthyValue(e.Get("safe")) {
				name = "TRY_TO_BOOLEAN"
			}
			return g.funcSQL(name, e.Get("this"))
		},
		exp.ToDouble: func(g *Generator, e *exp.Expression) string {
			name := "TO_DOUBLE"
			if truthyValue(e.Get("safe")) {
				name = "TRY_TO_DOUBLE"
			}
			return g.funcSQL(name, e.Get("this"), e.Get("format"))
		},
		exp.ToFile: func(g *Generator, e *exp.Expression) string {
			name := "TO_FILE"
			if truthyValue(e.Get("safe")) {
				name = "TRY_TO_FILE"
			}
			return g.funcSQL(name, e.Get("this"), e.Get("path"))
		},
		exp.JSONFormat: renameFunc("TO_JSON"),
		exp.PartitionedByProperty: func(g *Generator, e *exp.Expression) string {
			return "PARTITION BY " + g.sql(e, "this")
		},
		exp.PercentileCont: snowflakePreprocess(func(g *Generator, e *exp.Expression) string {
			return g.functionFallbackSQL(e)
		}, transforms.AddWithinGroupForPercentiles),
		exp.PercentileDisc: snowflakePreprocess(func(g *Generator, e *exp.Expression) string {
			return g.functionFallbackSQL(e)
		}, transforms.AddWithinGroupForPercentiles),
		exp.Pivot: snowflakePreprocess(func(g *Generator, e *exp.Expression) string {
			return g.pivotSQL(e)
		}, snowflakeUnqualifyPivotColumns),
		exp.RegexpExtract:     snowflakeRegexpExtractSQL,
		exp.RegexpExtractAll:  snowflakeRegexpExtractSQL,
		exp.RegexpILike:       snowflakeRegexpILikeSQL,
		exp.RowAccessProperty: snowflakeRowAccessPropertySQL,
		exp.SHA:               renameFunc("SHA1"),
		exp.SHA1Digest:        renameFunc("SHA1_BINARY"),
		exp.MD5Digest:         renameFunc("MD5_BINARY"),
		exp.MD5NumberLower64:  renameFunc("MD5_NUMBER_LOWER64"),
		exp.MD5NumberUpper64:  renameFunc("MD5_NUMBER_UPPER64"),
		exp.Hex:               renameFunc("HEX_ENCODE"),
		exp.LowerHex:          renameFunc("TO_CHAR"),
		exp.Skewness:          renameFunc("SKEW"),
		exp.StarMap:           renameFunc("OBJECT_CONSTRUCT"),
		exp.StartsWith:        renameFunc("STARTSWITH"),
		exp.EndsWith:          renameFunc("ENDSWITH"),
		exp.Rand: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("RANDOM", e.Get("this"))
		},
		exp.StrPosition: func(g *Generator, e *exp.Expression) string {
			return strpositionSQL(g, e, "CHARINDEX", true, false, true)
		},
		exp.StrToDate: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("DATE", e.Get("this"), snowflakeFormatTime(g, e))
		},
		exp.StringToArray: renameFunc("STRTOK_TO_ARRAY"),
		exp.StrtokToArray: renameFunc("STRTOK_TO_ARRAY"),
		exp.Stuff:         renameFunc("INSERT"),
		exp.StPoint:       renameFunc("ST_MAKEPOINT"),
		exp.TimeAdd:       dateDeltaSQL("TIMEADD", false),
		exp.TimeSlice: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TIME_SLICE",
				e.Get("this"), e.Get("expression"), unitToStr(e, "DAY"), e.Get("kind"))
		},
		exp.Timestamp:    noTimestampSQL,
		exp.TimestampAdd: dateDeltaSQL("TIMESTAMPADD", false),
		exp.TimestampDiff: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TIMESTAMPDIFF", e.Get("unit"), e.Get("expression"), e.Get("this"))
		},
		exp.TimestampTrunc: timestamptruncSQL("DATE_TRUNC", false),
		exp.TimeStrToTime: func(g *Generator, e *exp.Expression) string {
			return timestrtotimeSQL(g, e, false)
		},
		exp.TimeToUnix: func(g *Generator, e *exp.Expression) string {
			return "EXTRACT(epoch_second FROM " + g.sql(e, "this") + ")"
		},
		exp.ToArray: renameFunc("TO_ARRAY"),
		exp.ToChar: func(g *Generator, e *exp.Expression) string {
			return g.functionFallbackSQL(e)
		},
		exp.TsOrDsAdd:  dateDeltaSQL("DATEADD", true),
		exp.TsOrDsDiff: dateDeltaSQL("DATEDIFF", false),
		exp.TsOrDsToDate: func(g *Generator, e *exp.Expression) string {
			name := "TO_DATE"
			if truthyValue(e.Get("safe")) {
				name = "TRY_TO_DATE"
			}
			return g.funcSQL(name, e.Get("this"), snowflakeFormatTime(g, e))
		},
		exp.TsOrDsToTime: func(g *Generator, e *exp.Expression) string {
			name := "TO_TIME"
			if truthyValue(e.Get("safe")) {
				name = "TRY_TO_TIME"
			}
			return g.funcSQL(name, e.Get("this"), snowflakeFormatTime(g, e))
		},
		exp.Unhex: renameFunc("HEX_DECODE_BINARY"),
		exp.UnixToTime: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TO_TIMESTAMP", e.Get("this"), e.Get("scale"))
		},
		exp.Uuid: renameFunc("UUID_STRING"),
		exp.VarMap: func(g *Generator, e *exp.Expression) string {
			return varMapSQL(g, e, "OBJECT_CONSTRUCT")
		},
		exp.Booland:       renameFunc("BOOLAND"),
		exp.Boolor:        renameFunc("BOOLOR"),
		exp.WeekOfYear:    renameFunc("WEEKISO"),
		exp.YearOfWeek:    renameFunc("YEAROFWEEK"),
		exp.YearOfWeekIso: renameFunc("YEAROFWEEKISO"),
		exp.Xor:           renameFunc("BOOLXOR"),
		exp.ByteLength:    renameFunc("OCTET_LENGTH"),
		exp.Flatten:       renameFunc("ARRAY_FLATTEN"),
		exp.ArrayConcatAgg: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("ARRAY_FLATTEN", exp.New(exp.ArrayAgg, "this", e.Get("this")))
		},
		exp.SHA2Digest: func(g *Generator, e *exp.Expression) string {
			var length any = e.Get("length")
			if !truthyValue(length) {
				length = dlhNum("256")
			}
			return g.funcSQL("SHA2_BINARY", e.Get("this"), length)
		},

		// Method overrides (def <key>_sql in generators/snowflake.py)
		exp.SortArray:          snowflakeSortArraySQL,
		exp.NthValue:           snowflakeNthValueSQL,
		exp.Values:             snowflakeValuesSQL,
		exp.DataType:           snowflakeDatatypeSQL,
		exp.ToNumber:           snowflakeToNumberSQL,
		exp.TimestampFromParts: snowflakeTimestampFromPartsSQL,
		exp.Cast: func(g *Generator, e *exp.Expression) string {
			return snowflakeCastSQLPrefix(g, e, "")
		},
		exp.TryCast:                             snowflakeTryCastSQL,
		exp.Log:                                 snowflakeLogSQL,
		exp.Greatest:                            snowflakeGreatestSQL,
		exp.Least:                               snowflakeLeastSQL,
		exp.Generator:                           snowflakeGeneratorSQL,
		exp.Unnest:                              snowflakeUnnestSQL,
		exp.Show:                                snowflakeShowSQL,
		exp.Describe:                            snowflakeDescribeSQL,
		exp.GeneratedAsIdentityColumnConstraint: snowflakeGeneratedAsIdentitySQL,
		exp.Struct:                              snowflakeStructSQL,
		exp.ApproxQuantile:                      snowflakeApproxQuantileSQL,
		exp.AlterSet:                            snowflakeAlterSetSQL,
		exp.StrToTime:                           snowflakeStrToTimeSQL,
		exp.TimestampSub:                        snowflakeTimestampSubSQL,
		exp.JSONExtract:                         snowflakeJSONExtractSQL,
		exp.TimeToStr:                           snowflakeTimeToStrSQL,
		exp.DateSub:                             snowflakeDateSubSQL,
		exp.ArrayAgg:                            snowflakeArrayAggSQL,
		exp.ArrayDistinct:                       snowflakeArrayDistinctSQL,
		exp.ArrayToString:                       snowflakeArrayToStringSQL,
		exp.CurrentDate:                         snowflakeCurrentDateSQL,
		exp.Dot:                                 snowflakeDotSQL,
		exp.ModelAttribute:                      snowflakeModelAttributeSQL,
		exp.Format:                              snowflakeFormatSQL,
		exp.SplitPart:                           snowflakeSplitPartSQL,
		exp.Uniform:                             snowflakeUniformSQL,
		exp.Window:                              snowflakeWindowSQL,
	}

	// exp.Select needs the generator to build its transform chain (the
	// generate-date-array rewrite consults dialect flags).
	handlers[exp.Select] = func(g *Generator, e *exp.Expression) string {
		return snowflakePreprocess(snowflakeSelectSQL,
			transforms.EliminateWindowClause,
			transforms.EliminateDistinctOn,
			transforms.ExplodeProjectionToUnnest(0),
			transforms.EliminateSemiAndAntiJoins,
			snowflakeTransformGenerateDateArray(g),
			snowflakeQualifyUnnestedColumns,
			snowflakeEliminateDotVariantLookup,
		)(g, e)
	}

	RegisterDialect("snowflake", handlers, GenVirtual{
		CreateableSQL:        snowflakeCreateableSQL,
		WithProperties:       snowflakeWithProperties,
		IdentifyPivotStrings: true, // SnowflakeParser.IDENTIFY_PIVOT_STRINGS
		CanQuote: func(g *Generator, identifier *exp.Expression, identify string) bool {
			// This disables quoting DUAL in SELECT ... FROM DUAL, because Snowflake treats an
			// unquoted DUAL keyword in a special way and does not map it to a user-defined table
			return g.f1CanQuoteBase(identifier, identify) &&
				!(identifier.Parent().Is(exp.Table) &&
					!identifier.GetBool("quoted") &&
					strings.ToLower(identifier.Name()) == "dual")
		},
	})
}
