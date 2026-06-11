// Port of Python sqlglot/optimizer/qualify_columns.py.
package optimizer

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/schema"
)

// QualifyColumns mirrors qualify_columns.qualify_columns: rewrites the AST
// so that all columns are fully qualified. sch is a schema.Schema or a
// nested map[string]any; inferSchema nil mirrors Python's None (infer when
// the schema is empty).
func QualifyColumns(
	expression *exp.Expression,
	sch any,
	expandAliasRefs bool,
	expandStars bool,
	inferSchema *bool,
	allowPartialQualification bool,
	dialectName string,
) (result *exp.Expression, err error) {
	defer catchOptimizeError(&err)

	ensured, err := schema.EnsureSchema(sch, dialectName)
	if err != nil {
		return nil, err
	}
	d, err := getDialect(ensured.DialectName())
	if err != nil {
		return nil, err
	}
	ann := &annotator{schema: ensured, dialect: d}
	infer := ensured.Empty()
	if inferSchema != nil {
		infer = *inferSchema
	}
	pseudocolumns := d.flags.Pseudocolumns

	for _, scope := range TraverseScope(expression) {
		if d.flags.PreferCteAliasColumn {
			PushdownCTEAliasColumns(scope)
		}

		scopeExpression := scope.Expression
		isSelect := scopeExpression.Is(exp.Select)

		separatePseudocolumns(scope, pseudocolumns)

		rslv := newResolver(scope, ensured, d, infer)
		popTableColumnAliases(scope.CTEs())
		popTableColumnAliases(scope.DerivedTables())
		usingColumnTables := expandUsing(scope, rslv)

		if (ensured.Empty() || d.flags.ForceEarlyAliasRefExpansion) && expandAliasRefs {
			expandAliasRefsFn(scope, rslv, d, d.flags.ExpandOnlyGroupAliasRef)
		}

		convertColumnsToDots(scope, rslv)
		qualifyColumnsScope(scope, rslv, allowPartialQualification)

		if !ensured.Empty() && expandAliasRefs {
			expandAliasRefsFn(scope, rslv, d, false)
		}

		if isSelect {
			if expandStars {
				expandStarsFn(scope, rslv, usingColumnTables, pseudocolumns, ann)
			}
			qualifyOutputsScope(scope)
		}

		expandGroupBy(scope, d)

		// DISTINCT ON and ORDER BY follow the same rules (tested in DuckDB,
		// Postgres, ClickHouse)
		expandOrderByAndDistinctOn(scope, rslv)

		if d.flags.AnnotateAllScopes {
			ann.annotateScope(scope)
		}
	}

	return expression, nil
}

// ValidateQualifyColumns mirrors qualify_columns.validate_qualify_columns:
// returns an OptimizeError if any columns aren't qualified. Unlike Python,
// sqlText is only used to gate position reporting (SQL highlighting is not
// ported).
func ValidateQualifyColumns(expression *exp.Expression, sqlText string) (result *exp.Expression, err error) {
	defer catchOptimizeError(&err)
	_ = sqlText

	var allUnqualifiedColumns []*exp.Expression
	for _, scope := range TraverseScope(expression) {
		if scope.Expression.Is(exp.Select) {
			unqualifiedColumns := scope.UnqualifiedColumns()

			if len(scope.ExternalColumns()) > 0 && !scope.IsCorrelatedSubquery() && len(scope.Pivots()) == 0 {
				column := scope.ExternalColumns()[0]
				forTable := ""
				if table := column.Text("table"); table != "" {
					forTable = fmt.Sprintf(" for table: '%s'", table)
				}

				msg := fmt.Sprintf("Column '%s' could not be resolved%s.", column.Name(), forTable)
				msg += columnPositionSuffix(column, " Line: %v, Col: %v")
				return nil, &OptimizeError{Message: msg}
			}

			allUnqualifiedColumns = append(allUnqualifiedColumns, unqualifiedColumns...)
		}
	}

	if len(allUnqualifiedColumns) > 0 {
		firstColumn := allUnqualifiedColumns[0]
		msg := fmt.Sprintf("Ambiguous column '%s'", firstColumn.Name())
		msg += columnPositionSuffix(firstColumn, " (Line: %v, Col: %v)")
		return nil, &OptimizeError{Message: msg}
	}

	return expression, nil
}

func columnPositionSuffix(column *exp.Expression, format string) string {
	this := column.This()
	if this == nil {
		return ""
	}
	line, col := this.MetaGet("line"), this.MetaGet("col")
	if truthy(line) && truthy(col) {
		return fmt.Sprintf(format, line, col)
	}
	return ""
}

// separatePseudocolumns mirrors qualify_columns._separate_pseudocolumns.
func separatePseudocolumns(scope *Scope, pseudocolumns map[string]bool) {
	if len(pseudocolumns) == 0 {
		return
	}

	hasPseudocolumns := false
	scopeExpression := scope.Expression

	for _, column := range scope.Columns() {
		name := strings.ToUpper(column.Name())
		if !pseudocolumns[name] {
			continue
		}

		if name != "LEVEL" ||
			(scopeExpression.Is(exp.Select) && truthy(scopeExpression.Get("connect"))) {
			var pairs []any
			for _, key := range column.ArgKeys() {
				pairs = append(pairs, key, column.Get(key))
			}
			column.Replace(exp.New(exp.Pseudocolumn, pairs...))
			hasPseudocolumns = true
		}
	}

	if hasPseudocolumns {
		scope.ClearCache()
	}
}

// popTableColumnAliases mirrors qualify_columns._pop_table_column_aliases:
// e.g. `col1` and `col2` will be dropped in SELECT ... FROM (SELECT ...) AS
// foo(col1, col2).
func popTableColumnAliases(derivedTables []*exp.Expression) {
	for _, derivedTable := range derivedTables {
		if derivedTable.Parent().Is(exp.With) && truthy(derivedTable.Parent().Get("recursive")) {
			continue
		}
		if tableAlias := derivedTable.GetExpr("alias"); tableAlias != nil {
			tableAlias.Set("columns", nil)
		}
	}
}

// expandUsing mirrors qualify_columns._expand_using. The returned map keys
// are the automatically joined column names; the values are the ordered
// source names (Python's ordered dict of name -> None).
func expandUsing(scope *Scope, rslv *resolver) map[string][]string {
	columns := map[string]string{}

	updateSourceColumns := func(sourceName string) {
		for _, columnName := range rslv.getSourceColumns(sourceName, false) {
			if _, ok := columns[columnName]; !ok {
				columns[columnName] = sourceName
			}
		}
	}

	joins := scope.FindAll(exp.Join)
	if len(joins) == 0 {
		return nil
	}

	names := map[string]bool{}
	for _, join := range joins {
		names[aliasOrName(join)] = true
	}
	var ordered []string
	for _, key := range scope.SelectedSourceNames() {
		if !names[key] {
			ordered = append(ordered, key)
		}
	}

	if len(names) > 0 && len(ordered) == 0 {
		panic(&OptimizeError{Message: fmt.Sprintf("Joins %v missing source table %s", names, scope.Expression.Kind())})
	}

	// Mapping of automatically joined column names to an ordered set of
	// source names.
	columnTables := map[string][]string{}

	anyUsing := false
	for _, join := range joins {
		if truthy(join.Get("using")) {
			anyUsing = true
			break
		}
	}
	if !anyUsing {
		return columnTables
	}

	for _, sourceName := range ordered {
		updateSourceColumns(sourceName)
	}

	for i, join := range joins {
		sourceTable := ordered[len(ordered)-1]
		if sourceTable != "" {
			updateSourceColumns(sourceTable)
		}

		joinTable := aliasOrName(join)
		ordered = append(ordered, joinTable)

		using := exp.ExprList(join.GetList("using"))
		if len(using) == 0 {
			continue
		}

		joinColumns := rslv.getSourceColumns(joinTable, false)
		var conditions []*exp.Expression
		usingIdentifierCount := len(using)
		isSemiOrAnti := isSemiOrAntiJoin(join)

		for _, identifierExpr := range using {
			identifier := identifierExpr.Name()
			table := columns[identifier]

			if table == "" || !containsString(joinColumns, identifier) {
				_, hasStar := columns["*"]
				if len(columns) > 0 && !hasStar && len(joinColumns) > 0 {
					panic(&OptimizeError{Message: "Cannot automatically join: " + identifier})
				}
			}

			if table == "" {
				table = sourceTable
			}

			var lhs *exp.Expression
			if i == 0 || usingIdentifierCount == 1 {
				lhs = newColumn(identifier, table)
			} else {
				var coalesceColumns []*exp.Expression
				for _, t := range ordered[:len(ordered)-1] {
					if containsString(rslv.getSourceColumns(t, false), identifier) {
						coalesceColumns = append(coalesceColumns, newColumn(identifier, t))
					}
				}
				if len(coalesceColumns) > 1 {
					lhs = coalesceFunc(coalesceColumns)
				} else {
					lhs = newColumn(identifier, table)
				}
			}

			conditions = append(conditions, eq(lhs, newColumn(identifier, joinTable)))

			// Only the key ordering of the table "set" matters.
			tables, ok := columnTables[identifier]
			if !ok {
				columnTables[identifier] = nil
			}

			// Do not update the set if this was a SEMI/ANTI join in order to
			// avoid generating COALESCE columns for this join pair
			if !isSemiOrAnti {
				if !containsString(tables, table) {
					tables = append(tables, table)
				}
				if !containsString(tables, joinTable) {
					tables = append(tables, joinTable)
				}
				columnTables[identifier] = tables
			}
		}

		join.Set("using", nil)
		join.Set("on", andConditions(conditions))
	}

	if len(columnTables) > 0 {
		for _, column := range scope.Columns() {
			tables, ok := columnTables[column.Name()]
			if column.Text("table") != "" || !ok {
				continue
			}

			var coalesceArgs []*exp.Expression
			for _, table := range tables {
				coalesceArgs = append(coalesceArgs, newColumn(column.Name(), table))
			}
			replacement := coalesceFunc(coalesceArgs)

			if column.Parent().Is(exp.Select) {
				// Ensure the USING column keeps its name if it's projected
				replacement = aliasExpr(replacement, column.Name(), false)
			} else if column.Parent().Is(exp.Struct) {
				// Ensure the USING column keeps its name if it's an anonymous
				// STRUCT field
				replacement = exp.New(exp.PropertyEQ,
					"this", exp.ToIdentifier(column.Name(), nil),
					"expression", replacement,
				)
			}

			scope.Replace(column, replacement)
		}
	}

	return columnTables
}

// expandAliasRefsFn mirrors qualify_columns._expand_alias_refs:
// SELECT y.foo AS bar, bar * 2 AS baz FROM y
// => SELECT y.foo AS bar, y.foo * 2 AS baz FROM y
func expandAliasRefsFn(scope *Scope, rslv *resolver, d *qualifyDialect, expandOnlyGroupby bool) {
	expression := scope.Expression

	if !expression.Is(exp.Select) || d.flags.DisablesAliasRefExpansion {
		return
	}

	type aliasEntry struct {
		expr  *exp.Expression
		index int
	}
	aliasToExpression := map[string]aliasEntry{}
	projections := map[string]bool{}
	for _, s := range exprSelects(expression) {
		projections[aliasOrName(s)] = true
	}
	replaced := false

	replaceColumns := func(node *exp.Expression, resolveTable bool, literalIndex bool) {
		isGroupBy := node.Is(exp.Group)
		isHaving := node.Is(exp.Having)
		if node == nil || (expandOnlyGroupby && !isGroupBy) {
			return
		}

		var nodeColumns []*exp.Expression
		walkInScope(node, func(n *exp.Expression) bool { return isStarNode(n) }, func(n *exp.Expression) bool {
			if n.Is(exp.Column) {
				nodeColumns = append(nodeColumns, n)
			}
			return true
		})

		for _, column := range nodeColumns {
			// BigQuery's GROUP BY allows alias expansion only for standalone names
			if expandOnlyGroupby && isGroupBy && column.Parent() != node {
				continue
			}

			skipReplace := false
			var table *exp.Expression
			if resolveTable && column.Text("table") == "" {
				table = rslv.getTable(column.Name())
			}
			entry, hasAlias := aliasToExpression[column.Name()]
			aliasExpression := entry.expr
			i := entry.index
			if !hasAlias {
				i = 1
			}

			if aliasExpression != nil {
				skipReplace = aliasExpression.Find(exp.AggFunc) != nil &&
					column.FindAncestor(exp.AggFunc) != nil &&
					!column.FindAncestor(exp.Window, exp.Select).Is(exp.Window)

				// BigQuery's having clause gets confused if an alias matches a
				// source name; expanding could nest aggregations.
				if isHaving && d.flags.ProjectionAliasesShadowSourceNames && !skipReplace {
					for _, n := range aliasExpression.FindAll(exp.Column) {
						parts := qColumnParts(n)
						if len(parts) > 0 && projections[parts[0].Name()] {
							skipReplace = true
							break
						}
					}
				}
			} else if d.flags.ProjectionAliasesShadowSourceNames && (isGroupBy || isHaving) {
				columnTable := column.Text("table")
				if table != nil {
					columnTable = table.Name()
				}
				if projections[columnTable] {
					// BigQuery's GROUP BY and HAVING clauses get confused if the
					// column name matches a source name and a projection.
					column.Replace(exp.ToIdentifier(column.Name(), nil))
					replaced = true
					return
				}
			}

			if table != nil && (aliasExpression == nil || skipReplace) {
				column.Set("table", table)
			} else if column.Text("table") == "" && aliasExpression != nil && !skipReplace {
				if (aliasExpression.Is(exp.Literal) || aliasExpression.IsNumber()) &&
					(literalIndex || resolveTable) {
					if literalIndex {
						column.Replace(numberLiteral(i))
						replaced = true
					}
				} else {
					replaced = true
					newNode := column.Replace(exp.New(exp.Paren, "this", aliasExpression.Copy()))
					simplified := qSimplifyParens(newNode, d)
					if simplified != newNode {
						newNode.Replace(simplified)
					}
				}
			}
		}
	}

	for i, projection := range exprSelects(expression) {
		replaceColumns(projection, false, false)
		if projection.Is(exp.Alias) {
			aliasToExpression[projection.Alias()] = aliasEntry{expr: projection.This(), index: i + 1}
		}
	}

	parentScope := scope
	onRightSubTree := false
	for parentScope != nil && !parentScope.IsCTE() {
		parentScope = parentScope.Parent
		if parentScope != nil && parentScope.Expression.Is(exp.Union) {
			onRightSubTree = parentScope.Expression.Expr() == parentScope.Expression
		}
	}

	// We shouldn't expand aliases if they match the recursive CTE's columns
	// and we are in the recursive part (right sub tree) of the CTE
	if parentScope != nil && onRightSubTree {
		if cte := parentScope.Expression.Parent(); cte != nil {
			with_ := cte.FindAncestor(exp.With)
			if with_ != nil && truthy(with_.Get("recursive")) {
				recursiveCteColumns := exp.ExprList(cte.GetExpr("alias").GetList("columns"))
				if len(recursiveCteColumns) == 0 {
					recursiveCteColumns = exprSelects(cte.This())
				}
				for _, recursiveCteColumn := range recursiveCteColumns {
					delete(aliasToExpression, outputName(recursiveCteColumn))
				}
			}
		}
	}

	replaceColumns(expression.GetExpr("where"), false, false)
	replaceColumns(expression.GetExpr("group"), false, true)
	replaceColumns(expression.GetExpr("having"), true, false)
	replaceColumns(expression.GetExpr("qualify"), true, false)

	if d.flags.SupportsAliasRefsInJoinConditions {
		for _, join := range exp.ExprList(expression.GetList("joins")) {
			replaceColumns(join, false, false)
		}
	}

	if replaced {
		scope.ClearCache()
	}
}

// expandGroupBy mirrors qualify_columns._expand_group_by.
func expandGroupBy(scope *Scope, d *qualifyDialect) {
	expression := scope.Expression
	group := expression.GetExpr("group")
	if group == nil {
		return
	}

	group.Set("expressions", exp.ToList(expandPositionalReferences(scope, group.Expressions(), d, false)))
	expression.Set("group", group)
}

// expandOrderByAndDistinctOn mirrors
// qualify_columns._expand_order_by_and_distinct_on.
func expandOrderByAndDistinctOn(scope *Scope, rslv *resolver) {
	expression := scope.Expression

	if !expression.Is(exp.Selectable) {
		return
	}

	for _, modifierKey := range []string{"order", "distinct"} {
		modifier := expression.GetExpr(modifierKey)
		if modifier.Is(exp.Distinct) {
			modifier = modifier.GetExpr("on")
		}

		if modifier == nil {
			continue
		}

		modifierExpressions := modifier.Expressions()
		if modifierKey == "order" {
			inner := make([]*exp.Expression, 0, len(modifierExpressions))
			for _, ordered := range modifierExpressions {
				inner = append(inner, ordered.This())
			}
			modifierExpressions = inner
		}

		expanded := expandPositionalReferences(scope, modifierExpressions, rslv.dialect, true)
		for idx := 0; idx < len(modifierExpressions) && idx < len(expanded); idx++ {
			original := modifierExpressions[idx]

			for _, agg := range original.FindAll(exp.AggFunc) {
				for _, col := range agg.FindAll(exp.Column) {
					if col.Text("table") == "" {
						col.Set("table", rslv.getTable(col.Name()))
					}
				}
			}

			original.Replace(expanded[idx])
		}

		if truthy(expression.Get("group")) {
			type selectPair struct{ key, value *exp.Expression }
			var selects []selectPair
			for _, s := range exprSelects(expression) {
				selects = append(selects, selectPair{key: s.This(), value: newColumn(aliasOrName(s), nil)})
			}

			for _, node := range modifierExpressions {
				if qIsIntLiteral(node) {
					node.Replace(exp.ToIdentifier(selectByPos(expression, node).Alias(), nil))
				} else {
					replacement := node
					// Python dict semantics: the last structurally-equal key wins.
					for i := len(selects) - 1; i >= 0; i-- {
						if qExprEqual(selects[i].key, node) {
							replacement = selects[i].value
							break
						}
					}
					node.Replace(replacement)
				}
			}
		}
	}
}

// expandPositionalReferences mirrors
// qualify_columns._expand_positional_references.
func expandPositionalReferences(scope *Scope, expressions []*exp.Expression, d *qualifyDialect, aliasFlag bool) []*exp.Expression {
	var newNodes []*exp.Expression
	var ambiguousProjections map[string]bool

	expression := scope.Expression
	if !expression.Is(exp.Selectable) {
		return newNodes
	}

	for _, node := range expressions {
		if qIsIntLiteral(node) && node.IsExactly(exp.Literal) {
			sel := selectByPos(expression, node)

			if aliasFlag {
				newNodes = append(newNodes, newColumn(sel.GetExpr("alias").Copy(), nil))
			} else {
				selectExpr := sel.This()

				ambiguous := false
				if d.flags.ProjectionAliasesShadowSourceNames {
					if ambiguousProjections == nil {
						// When a projection name is also a source name and it is
						// referenced in the GROUP BY clause, BQ can't understand what
						// the identifier corresponds to
						ambiguousProjections = map[string]bool{}
						selectedSources := scope.SelectedSources()
						for _, s := range exprSelects(expression) {
							if _, ok := selectedSources[aliasOrName(s)]; ok {
								ambiguousProjections[aliasOrName(s)] = true
							}
						}
					}

					for _, column := range selectExpr.FindAll(exp.Column) {
						parts := qColumnParts(column)
						if len(parts) > 0 && ambiguousProjections[parts[0].Name()] {
							ambiguous = true
							break
						}
					}
				}

				// exp.CONSTANTS = (Literal, Boolean, Null)
				if selectExpr.Is(exp.Literal, exp.Boolean, exp.Null) ||
					selectExpr.IsNumber() ||
					selectExpr.Find(exp.Explode, exp.Unnest) != nil ||
					ambiguous {
					newNodes = append(newNodes, node)
				} else {
					newNodes = append(newNodes, selectExpr.Copy())
				}
			}
		} else {
			newNodes = append(newNodes, node)
		}
	}

	return newNodes
}

// selectByPos mirrors qualify_columns._select_by_pos.
func selectByPos(expression *exp.Expression, node *exp.Expression) *exp.Expression {
	selects := exprSelects(expression)
	idx, err := strconv.Atoi(node.GetString("this"))
	if err != nil || idx < 1 || idx > len(selects) {
		panic(&OptimizeError{Message: "Unknown output column: " + node.Name()})
	}
	sel := selects[idx-1]
	if !sel.Is(exp.Alias) {
		panic(&OptimizeError{Message: fmt.Sprintf("%s is not exp.Alias", sel.Kind())})
	}
	return sel
}

// convertColumnsToDots mirrors qualify_columns._convert_columns_to_dots:
// Column instances that represent STRUCT or JSON field lookups are
// normalized into chained Dots so they can be qualified properly.
func convertColumnsToDots(scope *Scope, rslv *resolver) {
	converted := false
	candidates := append(append([]*exp.Expression{}, scope.Columns()...), scope.Stars()...)
	for _, column := range candidates {
		if column.Is(exp.Dot) {
			continue
		}

		columnTableName := column.Text("table")
		var dotPartsMeta []string
		if v := column.MetaGet("dot_parts"); v != nil {
			dotPartsMeta, _ = v.([]string)
			delete(column.RawMeta(), "dot_parts")
		}

		if columnTableName == "" {
			continue
		}
		_, inSelected := scope.SelectedSources()[columnTableName]
		if inSelected {
			continue
		}
		if scope.Parent != nil && scope.Parent.Sources.Has(columnTableName) && scope.IsCorrelatedSubquery() {
			continue
		}

		parts := qColumnParts(column)
		root, rest := parts[0], parts[1:]

		var columnTable *exp.Expression
		wasQualified := false
		if root.Is(exp.Identifier) {
			if _, ok := scope.SelectedSources()[root.Name()]; ok {
				// The struct is already qualified, but we still need to change the AST
				columnTable = root
				root, rest = rest[0], rest[1:]
				wasQualified = true
			}
		}
		if columnTable == nil && !wasQualified {
			columnTable = rslv.getTable(root.Name())
		}

		if columnTable != nil {
			converted = true
			newColumnNode := newColumn(root, columnTable)

			if len(dotPartsMeta) > 0 {
				// Remove the actual column parts from the rest of dot parts
				drop := 1
				if wasQualified {
					drop = 2
				}
				if drop > len(dotPartsMeta) {
					drop = len(dotPartsMeta)
				}
				newColumnNode.Meta()["dot_parts"] = dotPartsMeta[drop:]
			}

			column.Replace(exp.DotBuild(append([]*exp.Expression{newColumnNode}, rest...)...))
		}
	}

	if converted {
		// Re-aggregate the converted columns so they aren't skipped in
		// subsequent `scope.Columns()` iterations.
		scope.ClearCache()
	}
}

// qualifyColumnsScope mirrors qualify_columns._qualify_columns: disambiguate
// columns, ensuring each column specifies a source.
func qualifyColumnsScope(scope *Scope, rslv *resolver, allowPartialQualification bool) {
	for _, column := range scope.Columns() {
		columnTable := column.Text("table")
		columnName := column.Name()

		if columnTable != "" {
			if columnSource, ok := scope.Sources.Get(columnTable); ok {
				sourceColumns := rslv.getSourceColumns(columnTable, false)
				// For pivoted sources, source_columns are pre-pivot; validate
				// against the post-pivot set.
				if columnSource.Table != nil {
					if pivots := exp.ExprList(columnSource.Table.GetList("pivots")); len(pivots) > 0 {
						sourceColumns = qPivotOutputColumns(pivots[0], sourceColumns)
					}
				}
				if !allowPartialQualification &&
					len(sourceColumns) > 0 &&
					!containsString(sourceColumns, columnName) &&
					!containsString(sourceColumns, "*") {
					panic(&OptimizeError{Message: "Unknown column: " + columnName})
				}
			}
		}

		if columnTable == "" {
			if len(scope.Pivots()) > 0 && column.FindAncestor(exp.Pivot) == nil {
				// If the column is under the Pivot expression, we need to qualify it
				// using the name of the pivoted source instead of the pivot's alias
				column.Set("table", exp.ToIdentifier(scope.Pivots()[0].Alias(), nil))
				continue
			}

			// column_table can be a '' because bigquery unnest has no table alias
			table := rslv.getTable(column)

			if table != nil {
				if source, ok := scope.Sources.Get(table.Name()); ok &&
					source.Scope != nil &&
					source.Scope.ColumnIndex()[column] {
					continue
				}
			}

			if table != nil {
				column.Set("table", table)
			} else if rslv.dialect.flags.TablesReferenceableAsColumns && len(qColumnParts(column)) == 1 {
				if _, ok := scope.SelectedSources()[columnName]; ok {
					// BigQuery and Postgres allow tables to be referenced as columns,
					// treating them as structs/records
					scope.Replace(column, exp.New(exp.TableColumn, "this", column.This()))
				}
			}
		}
	}

	for _, pivot := range scope.Pivots() {
		for _, column := range pivot.FindAll(exp.Column) {
			if column.Text("table") == "" && rslv.allColumns()[column.Name()] {
				if table := rslv.getTable(column.Name()); table != nil {
					column.Set("table", table)
				}
			}
		}
	}
}

// expandStructStarsNoParens mirrors
// qualify_columns._expand_struct_stars_no_parens: [BigQuery] expand/flatten
// foo.bar.* where bar is a struct column.
func expandStructStarsNoParens(expression *exp.Expression) []*exp.Expression {
	dotColumn := expression.Find(exp.Column)
	if dotColumn == nil || !qIsType(dotColumn.Type(), exp.DTypeSTRUCT) {
		return nil
	}

	// All nested struct values are ColumnDefs, so normalize the first
	// exp.Column into one
	dotColumn = dotColumn.Copy()
	startingStruct := exp.New(exp.ColumnDef, "this", dotColumn.This(), "kind", dotColumn.Type())

	// First part is the table name and last part is the star so they can be
	// dropped
	allParts := partsOf(expression)
	if len(allParts) < 2 {
		return nil
	}
	dotPartsList := allParts[1 : len(allParts)-1]

	// If we're expanding a nested struct eg. t.c.f1.f2.* find the last struct
	// (f2 in this case)
	for _, part := range dotPartsList[1:] {
		matched := false
		for _, field := range startingStruct.GetExpr("kind").Expressions() {
			// Unable to expand star unless all fields are named
			if !field.This().Is(exp.Identifier) {
				return nil
			}

			if field.Name() == part.Name() && qIsType(field.GetExpr("kind"), exp.DTypeSTRUCT) {
				startingStruct = field
				matched = true
				break
			}
		}
		if !matched {
			// There is no matching field in the struct
			return nil
		}
	}

	takenNames := map[string]bool{}
	var newSelections []*exp.Expression

	for _, field := range startingStruct.GetExpr("kind").Expressions() {
		name := field.Name()

		// Ambiguous or anonymous fields can't be expanded
		if takenNames[name] || !field.This().Is(exp.Identifier) {
			return nil
		}

		takenNames[name] = true

		this := field.This().Copy()
		chain := make([]*exp.Expression, 0, len(dotPartsList)+1)
		for _, part := range dotPartsList {
			chain = append(chain, part.Copy())
		}
		chain = append(chain, this)
		root, fields := chain[0], chain[1:]

		newColumnNode := newColumnWithFields(root, dotColumn.GetExpr("table"), fields)
		newSelections = append(newSelections, aliasExprIdent(newColumnNode, this))
	}

	return newSelections
}

// expandStructStarsWithParens mirrors
// qualify_columns._expand_struct_stars_with_parens: [RisingWave]
// expand/flatten (<exp>.bar).* where bar is a struct column.
func expandStructStarsWithParens(expression *exp.Expression) []*exp.Expression {
	// it is not (<sub_exp>).* pattern, which means we can't expand
	if !expression.This().Is(exp.Paren) {
		return nil
	}

	// find column definition to get data-type
	dotColumn := expression.Find(exp.Column)
	if dotColumn == nil || !qIsType(dotColumn.Type(), exp.DTypeSTRUCT) {
		return nil
	}

	parent := dotColumn.Parent()
	startingStruct := dotColumn.Type()

	// walk up AST and down into struct definition in sync
	for parent != nil {
		if parent.Is(exp.Paren) {
			parent = parent.Parent()
			continue
		}

		// if parent is not a dot, then something is wrong
		if !parent.Is(exp.Dot) {
			return nil
		}

		// if the rhs of the dot is star we are done
		rhs := parent.Expr()
		if rhs.Is(exp.Star) {
			break
		}

		// if it is not identifier, then something is wrong
		if !rhs.Is(exp.Identifier) {
			return nil
		}

		// Check if current rhs identifier is in struct
		matched := false
		for _, structFieldDef := range startingStruct.Expressions() {
			if structFieldDef.Name() == rhs.Name() {
				matched = true
				startingStruct = structFieldDef.GetExpr("kind") // update struct
				break
			}
		}

		if !matched {
			return nil
		}

		parent = parent.Parent()
	}

	// build new aliases to expand star
	var newSelections []*exp.Expression

	// fetch the outermost parentheses for new aliases
	outerParen := expression.This()

	for _, structFieldDef := range startingStruct.Expressions() {
		if structFieldDef.This() == nil {
			return nil
		}
		newIdentifier := structFieldDef.This().Copy()
		newDot := exp.DotBuild(outerParen.Copy(), newIdentifier)
		newSelections = append(newSelections, aliasExprIdent(newDot, newIdentifier))
	}

	return newSelections
}

// expandStarsFn mirrors qualify_columns._expand_stars: expand stars to lists
// of column selections.
func expandStarsFn(
	scope *Scope,
	rslv *resolver,
	usingColumnTables map[string][]string,
	pseudocolumns map[string]bool,
	ann *annotator,
) {
	var newSelections []any
	exceptColumns := map[string]map[string]bool{}
	replaceColumns := map[string]map[string]*exp.Expression{}
	renameColumns := map[string]map[string]string{}

	coalescedColumns := map[string]bool{}
	d := rslv.dialect

	pivot := qSeqGet(scope.Pivots(), 0)

	if d.flags.SupportsStructStarExpansion {
		for _, col := range scope.Stars() {
			if col.Is(exp.Dot) {
				// Found struct expansion, annotate scope ahead of time
				ann.annotateScope(scope)
				break
			}
		}
	}

	scopeExpression := scope.Expression

	if !scopeExpression.Is(exp.Selectable) {
		return
	}

	for _, expression := range exprSelects(scopeExpression) {
		var tables []string
		if expression.Is(exp.Star) {
			tables = append(tables, scope.SelectedSourceNames()...)
			addExceptColumns(expression, tables, exceptColumns)
			addReplaceColumns(expression, tables, replaceColumns)
			addRenameColumns(expression, tables, renameColumns)
		} else if isStarNode(expression) {
			if expression.Is(exp.Column) {
				tables = append(tables, expression.Text("table"))
				addExceptColumns(expression.This(), tables, exceptColumns)
				addReplaceColumns(expression.This(), tables, replaceColumns)
				addRenameColumns(expression.This(), tables, renameColumns)
			} else if expression.Is(exp.Dot) {
				if d.flags.SupportsStructStarExpansion && !d.flags.RequiresParenthesizedStructAccess {
					if structFields := expandStructStarsNoParens(expression); len(structFields) > 0 {
						for _, field := range structFields {
							newSelections = append(newSelections, field)
						}
						continue
					}
				} else if d.flags.RequiresParenthesizedStructAccess {
					if structFields := expandStructStarsWithParens(expression); len(structFields) > 0 {
						for _, field := range structFields {
							newSelections = append(newSelections, field)
						}
						continue
					}
				}
			}
		}

		if len(tables) == 0 {
			newSelections = append(newSelections, expression)
			continue
		}

		for _, table := range tables {
			if !scope.Sources.Has(table) {
				panic(&OptimizeError{Message: "Unknown table: " + table})
			}

			columns := rslv.getSourceColumns(table, true)
			if len(columns) == 0 {
				columns = scope.OuterColumns
			}

			if len(pseudocolumns) > 0 && d.flags.ExcludesPseudocolumnsFromStar {
				var filtered []string
				for _, name := range columns {
					if !pseudocolumns[strings.ToUpper(name)] {
						filtered = append(filtered, name)
					}
				}
				columns = filtered
			}

			if len(columns) == 0 || containsString(columns, "*") {
				return
			}

			columnsToExclude := exceptColumns[table]
			renamedColumns := renameColumns[table]
			replacedColumns := replaceColumns[table]

			if pivot != nil {
				pivotColumns := qPivotOutputColumns(pivot, columns)
				if len(pivotColumns) == 0 {
					pivotColumns = pivotAliasColumnNames(pivot)
				}

				if len(pivotColumns) > 0 {
					for _, name := range pivotColumns {
						if !columnsToExclude[name] {
							newSelections = append(newSelections,
								aliasExpr(newColumn(name, pivot.Alias()), name, false))
						}
					}
					continue
				}
			}

			for _, name := range columns {
				if columnsToExclude[name] || coalescedColumns[name] {
					continue
				}
				if usingTables, ok := usingColumnTables[name]; ok && containsString(usingTables, table) {
					coalescedColumns[name] = true
					var coalesceArgs []*exp.Expression
					for _, usingTable := range usingTables {
						coalesceArgs = append(coalesceArgs, newColumn(name, usingTable))
					}

					newSelections = append(newSelections,
						aliasExpr(coalesceFunc(coalesceArgs), name, false))
				} else {
					alias_ := name
					if renamed, ok := renamedColumns[name]; ok {
						alias_ = renamed
					}
					selectionExpr := replacedColumns[name]
					if selectionExpr == nil {
						selectionExpr = newColumn(name, table)
					}
					if alias_ != name {
						newSelections = append(newSelections, aliasExpr(selectionExpr, alias_, false))
					} else {
						newSelections = append(newSelections, selectionExpr)
					}
				}
			}
		}
	}

	// Ensures we don't overwrite the initial selections with an empty list
	if len(newSelections) > 0 && scopeExpression.Is(exp.Select) {
		scopeExpression.Set("expressions", newSelections)
	}
}

// addExceptColumns mirrors qualify_columns._add_except_columns.
func addExceptColumns(expression *exp.Expression, tables []string, exceptColumns map[string]map[string]bool) {
	except := exp.ExprList(expression.GetList("except_"))
	if len(except) == 0 {
		return
	}

	columns := map[string]bool{}
	for _, e := range except {
		columns[e.Name()] = true
	}

	for _, table := range tables {
		exceptColumns[table] = columns
	}
}

// addRenameColumns mirrors qualify_columns._add_rename_columns.
func addRenameColumns(expression *exp.Expression, tables []string, renameColumns map[string]map[string]string) {
	rename := exp.ExprList(expression.GetList("rename"))
	if len(rename) == 0 {
		return
	}

	columns := map[string]string{}
	for _, e := range rename {
		columns[e.This().Name()] = e.Alias()
	}

	for _, table := range tables {
		renameColumns[table] = columns
	}
}

// addReplaceColumns mirrors qualify_columns._add_replace_columns.
func addReplaceColumns(expression *exp.Expression, tables []string, replaceColumns map[string]map[string]*exp.Expression) {
	replace := exp.ExprList(expression.GetList("replace"))
	if len(replace) == 0 {
		return
	}

	columns := map[string]*exp.Expression{}
	for _, e := range replace {
		columns[e.Alias()] = e
	}

	for _, table := range tables {
		replaceColumns[table] = columns
	}
}

// QualifyOutputs mirrors qualify_columns.qualify_outputs for expression
// inputs: ensure all output columns are aliased.
func QualifyOutputs(expression *exp.Expression) {
	scope := BuildScope(expression)
	if scope == nil {
		return
	}
	qualifyOutputsScope(scope)
}

// qualifyOutputsScope mirrors qualify_outputs for Scope inputs.
func qualifyOutputsScope(scope *Scope) {
	expression := scope.Expression

	if !expression.Is(exp.Selectable) {
		return
	}

	var newSelections []any

	selects := exprSelects(expression)
	n := len(selects)
	if len(scope.OuterColumns) > n {
		n = len(scope.OuterColumns)
	}
	for i := 0; i < n; i++ {
		var selection *exp.Expression
		if i < len(selects) {
			selection = selects[i]
		}
		aliasedColumn := ""
		if i < len(scope.OuterColumns) {
			aliasedColumn = scope.OuterColumns[i]
		}

		if selection == nil || selection.Is(exp.QueryTransform) {
			break
		}

		if selection.Is(exp.Subquery) {
			if outputName(selection) == "" {
				selection.Set("alias", exp.New(exp.TableAlias, "this", exp.ToIdentifier(fmt.Sprintf("_col_%d", i), nil)))
			}
		} else if !selection.Is(exp.Alias, exp.Aliases) && !isStarNode(selection) {
			name := outputName(selection)
			if name == "" {
				name = fmt.Sprintf("_col_%d", i)
			}
			selection = aliasExpr(selection, name, false)
		}
		if aliasedColumn != "" {
			selection.Set("alias", exp.ToIdentifier(aliasedColumn, nil))
		}

		newSelections = append(newSelections, selection)
	}

	if len(newSelections) > 0 && expression.Is(exp.Select) {
		expression.Set("expressions", newSelections)
	}
}

// QuoteIdentifiers mirrors qualify_columns.quote_identifiers: makes sure all
// identifiers that need to be quoted are quoted.
func QuoteIdentifiers(expression *exp.Expression, dialectName string, identify bool) (*exp.Expression, error) {
	d, err := getDialect(dialectName)
	if err != nil {
		return nil, err
	}

	expression.Walk(true, func(node *exp.Expression) bool {
		if node.Is(exp.Identifier) {
			d.quoteIdentifier(node, identify)
		}
		return true
	})

	return expression, nil
}

// PushdownCTEAliasColumns mirrors qualify_columns.pushdown_cte_alias_columns:
// pushes down the CTE alias columns into the projection. This step is useful
// in Snowflake where the CTE alias columns can be referenced in the HAVING.
func PushdownCTEAliasColumns(scope *Scope) {
	for _, cte := range scope.CTEs() {
		aliasNames := aliasColumnNames(cte)
		if len(aliasNames) > 0 && cte.This().Is(exp.Select) {
			var newExpressions []any
			projections := cte.This().Expressions()
			n := len(aliasNames)
			if len(projections) < n {
				n = len(projections)
			}
			for i := 0; i < n; i++ {
				projection := projections[i]
				if projection.Is(exp.Alias) {
					projection.Set("alias", exp.ToIdentifier(aliasNames[i], nil))
				} else {
					projection = aliasExpr(projection, aliasNames[i], false)
				}
				newExpressions = append(newExpressions, projection)
			}
			cte.This().Set("expressions", newExpressions)
		}
	}
}

// aliasExprIdent mirrors alias_(expression, identifier, copy=False) where the
// alias is an existing Identifier node (copied like Python's to_identifier).
func aliasExprIdent(expression *exp.Expression, ident *exp.Expression) *exp.Expression {
	return exp.New(exp.Alias, "this", expression, "alias", ident.Copy())
}
