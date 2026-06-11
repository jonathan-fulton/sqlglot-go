// Port of Python sqlglot/optimizer/resolver.py: the column-resolution helper
// used by qualify_columns. Like Python's Resolver, the type is internal.
package optimizer

import (
	"fmt"
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/schema"
)

type sourceColumnsKey struct {
	name        string
	onlyVisible bool
}

// resolver mirrors resolver.Resolver: a helper for resolving columns, with
// lazily computed state shared across the qualification passes of one scope.
type resolver struct {
	scope       *Scope
	schema      schema.Schema
	dialect     *qualifyDialect
	inferSchema bool

	sourceColumnsOrder    []string
	sourceColumns         map[string][]string
	unambiguousColumns    map[string]string
	unambiguousValid      bool
	allColumnsSet         map[string]bool
	allColumnsValid       bool
	getSourceColumnsCache map[sourceColumnsKey][]string
}

func newResolver(scope *Scope, sch schema.Schema, d *qualifyDialect, inferSchema bool) *resolver {
	return &resolver{
		scope:                 scope,
		schema:                sch,
		dialect:               d,
		inferSchema:           inferSchema,
		getSourceColumnsCache: map[sourceColumnsKey][]string{},
	}
}

// getTable mirrors Resolver.get_table: column is a string or an exp.Column;
// the result is the table Identifier (nil if it can't be found/inferred).
func (r *resolver) getTable(column any) *exp.Expression {
	var columnName string
	var columnExpr *exp.Expression
	switch c := column.(type) {
	case string:
		columnName = c
	case *exp.Expression:
		columnExpr = c
		columnName = c.Name()
	}

	tableName, _ := r.getTableNameFromSources(columnName, nil, nil)

	if tableName == "" && columnExpr != nil {
		// Fall-back case: If we couldn't find the `table_name` from ALL of the
		// sources, attempt to disambiguate the column based on other
		// characteristics, e.g. if this column is in a join condition we may be
		// able to disambiguate based on the source order.
		if joinContext := r.getColumnJoinContext(columnExpr); joinContext != nil {
			// catch OptimizeError if column is still ambiguous and try to resolve
			// with schema inference below
			func() {
				defer func() {
					if rec := recover(); rec != nil {
						if _, ok := rec.(*OptimizeError); !ok {
							panic(rec)
						}
					}
				}()
				order, columns := r.getAvailableSourceColumns(joinContext)
				tableName, _ = r.getTableNameFromSources(columnName, order, columns)
			}()
		}
	}

	if tableName == "" && r.inferSchema {
		order, allColumns := r.getAllSourceColumns()
		var sourcesWithoutSchema []string
		for _, source := range order {
			columns := allColumns[source]
			if len(columns) == 0 || containsString(columns, "*") {
				sourcesWithoutSchema = append(sourcesWithoutSchema, source)
			}
		}
		if len(sourcesWithoutSchema) == 1 {
			tableName = sourcesWithoutSchema[0]
		}
	}

	selected, ok := r.scope.SelectedSources()[tableName]
	if !ok {
		if tableName == "" {
			return nil
		}
		return exp.ToIdentifier(tableName, nil)
	}

	node := selected.Node

	if node.Is(exp.Query) {
		for node != nil && node.Alias() != tableName && node.Parent() != nil {
			node = node.Parent()
		}
	}

	if nodeAlias := node.GetExpr("alias"); nodeAlias != nil {
		return exp.ToIdentifierExpr(nodeAlias.This(), nil, true)
	}

	return exp.ToIdentifier(tableName, nil)
}

// allColumns mirrors Resolver.all_columns: all available columns of all
// sources in this scope.
func (r *resolver) allColumns() map[string]bool {
	if !r.allColumnsValid {
		r.allColumnsSet = map[string]bool{}
		order, columns := r.getAllSourceColumns()
		for _, source := range order {
			for _, column := range columns[source] {
				r.allColumnsSet[column] = true
			}
		}
		r.allColumnsValid = true
	}
	return r.allColumnsSet
}

// getSourceColumnsFromSetOp mirrors Resolver.get_source_columns_from_set_op.
func (r *resolver) getSourceColumnsFromSetOp(expression *exp.Expression) []string {
	if expression.Is(exp.Select) {
		return namedSelects(expression)
	}
	if expression.Is(exp.Subquery) && expression.This().Is(exp.SetOperation) {
		// Different types of SET modifiers can be chained together if they're
		// explicitly grouped by nesting
		return r.getSourceColumnsFromSetOp(expression.This())
	}
	if !expression.Is(exp.SetOperation) {
		panic(&OptimizeError{Message: fmt.Sprintf("Unknown set operation: %s", expression.Kind())})
	}

	setOp := expression

	// BigQuery specific set operations modifiers, e.g INNER UNION ALL BY NAME
	onColumnList := exp.ExprList(setOp.GetList("on"))

	var columns []string

	if len(onColumnList) > 0 {
		// The resulting columns are the columns in the ON clause:
		// {INNER | LEFT | FULL} UNION ALL BY NAME ON (col1, col2, ...)
		for _, col := range onColumnList {
			columns = append(columns, col.Name())
		}
	} else if side, kind := strings.ToUpper(setOp.Text("side")), strings.ToUpper(setOp.Text("kind")); side != "" || kind != "" {
		// Visit the children UNIONs (if any) in a post-order traversal
		left := r.getSourceColumnsFromSetOp(setOp.This())
		right := r.getSourceColumnsFromSetOp(setOp.Expr())

		switch {
		case side == "LEFT":
			columns = left
		case side == "FULL":
			columns = dedupStrings(append(append([]string{}, left...), right...))
		case kind == "INNER":
			rightSet := map[string]bool{}
			for _, c := range right {
				rightSet[c] = true
			}
			for _, c := range dedupStrings(left) {
				if rightSet[c] {
					columns = append(columns, c)
				}
			}
		}
	} else {
		columns = namedSelects(setOp)
	}

	return columns
}

// getSourceColumns mirrors Resolver.get_source_columns: resolve the source
// columns for a given source name.
func (r *resolver) getSourceColumns(name string, onlyVisible bool) []string {
	cacheKey := sourceColumnsKey{name: name, onlyVisible: onlyVisible}
	if columns, ok := r.getSourceColumnsCache[cacheKey]; ok {
		return columns
	}

	source, ok := r.scope.Sources.Get(name)
	if !ok {
		panic(&OptimizeError{Message: fmt.Sprintf("Unknown table: %s", name)})
	}

	// A pivoted CTE reference is stored as an exp.Table in the scope sources
	// (see traverseTables in scope.go), but the underlying CTE Scope still
	// holds the column information we need to resolve pre-pivot columns.
	if source.Table != nil &&
		source.Table.Text("db") == "" &&
		len(source.Table.GetList("pivots")) > 0 {
		if cteSource, ok := r.scope.CTESources.Get(source.Table.Name()); ok {
			source = cteSource
		}
	}

	var columns []string

	switch {
	case source.Table != nil:
		cols, err := r.schema.ColumnNames(source.Table, onlyVisible, "", nil)
		if err != nil {
			panic(err)
		}
		columns = cols
	case source.Scope != nil && source.Scope.Expression.Is(exp.Values, exp.Unnest, exp.Lateral):
		sourceExpr := source.Scope.Expression
		columns = udtfNamedSelects(sourceExpr)

		// in bigquery, unnest structs are automatically scoped as tables, so you
		// can directly select a struct field in a query. this handles the case
		// where the unnest is statically defined.
		if r.dialect.flags.UnnestColumnOnly && sourceExpr.Is(exp.Unnest) {
			if t := sourceExpr.Type(); t == nil || qIsType(t, exp.DTypeUNKNOWN) {
				unnestExpr := qSeqGet(sourceExpr.Expressions(), 0)
				if unnestExpr.Is(exp.Column) && r.scope.Parent != nil {
					colType := r.getUnnestColumnType(unnestExpr, r.scope.Parent)
					if colType != nil && qIsType(colType, exp.DTypeARRAY) {
						if elementTypes := colType.Expressions(); len(elementTypes) > 0 {
							sourceExpr.SetType(elementTypes[0].Copy())
						}
					} else if colType != nil {
						sourceExpr.SetType(colType.Copy())
					}
				}
			}

			columns = append(columns, structFieldNames(sourceExpr.Type())...)
		} else if sourceExpr.Is(exp.Lateral) && sourceExpr.This().Is(exp.Explode) {
			explodeCol := sourceExpr.This().This()

			if explodeCol.Is(exp.Column) && source.Scope.Parent != nil {
				colType := r.getUnnestColumnType(explodeCol, source.Scope.Parent)
				columns = append(columns, structFieldNames(colType)...)
			}
		}
	case source.Scope != nil && source.Scope.Expression.Is(exp.SetOperation):
		columns = r.getSourceColumnsFromSetOp(source.Scope.Expression)
	default:
		selectable := source.Scope.Expression
		sel := qSeqGet(exprSelects(selectable), 0)

		if sel.Is(exp.QueryTransform) {
			// https://spark.apache.org/docs/3.5.1/sql-ref-syntax-qry-select-transform.html
			if schemaArg := sel.GetExpr("schema"); schemaArg != nil {
				for _, c := range schemaArg.Expressions() {
					columns = append(columns, c.Name())
				}
			} else {
				columns = []string{"key", "value"}
			}
		} else {
			columns = namedSelects(selectable)
		}
	}

	var columnAliases []string
	if selected, ok := r.scope.SelectedSources()[name]; ok && selected.Node != nil {
		columnAliases = aliasColumnNames(selected.Node)
	}

	if len(columnAliases) > 0 {
		// If the source's columns are aliased, their aliases shadow the
		// corresponding column names (itertools.zip_longest).
		n := len(columns)
		if len(columnAliases) > n {
			n = len(columnAliases)
		}
		shadowed := make([]string, 0, n)
		for i := 0; i < n; i++ {
			var columnName, columnAlias string
			if i < len(columns) {
				columnName = columns[i]
			}
			if i < len(columnAliases) {
				columnAlias = columnAliases[i]
			}
			if columnAlias != "" {
				shadowed = append(shadowed, columnAlias)
			} else {
				shadowed = append(shadowed, columnName)
			}
		}
		columns = shadowed
	}

	r.getSourceColumnsCache[cacheKey] = columns
	return columns
}

// getAllSourceColumns mirrors Resolver._get_all_source_columns, returning the
// source names in Python's dict order plus the columns per source.
func (r *resolver) getAllSourceColumns() ([]string, map[string][]string) {
	if r.sourceColumns == nil {
		r.sourceColumns = map[string][]string{}
		var order []string
		names := append(append([]string{}, r.scope.SelectedSourceNames()...), r.scope.LateralSources.Names()...)
		for _, sourceName := range names {
			if _, ok := r.sourceColumns[sourceName]; ok {
				continue
			}
			order = append(order, sourceName)
			r.sourceColumns[sourceName] = r.getSourceColumns(sourceName, false)
		}
		r.sourceColumnsOrder = order
	}
	return r.sourceColumnsOrder, r.sourceColumns
}

// getTableNameFromSources mirrors Resolver._get_table_name_from_sources; pass
// nil maps to use all sources.
func (r *resolver) getTableNameFromSources(columnName string, sourceOrder []string, sourceColumns map[string][]string) (string, bool) {
	if sourceColumns == nil {
		// If not supplied, get all sources to calculate unambiguous columns
		if !r.unambiguousValid {
			order, columns := r.getAllSourceColumns()
			r.unambiguousColumns = r.getUnambiguousColumns(order, columns)
			r.unambiguousValid = true
		}

		name, ok := r.unambiguousColumns[columnName]
		return name, ok
	}

	name, ok := r.getUnambiguousColumns(sourceOrder, sourceColumns)[columnName]
	return name, ok
}

// getColumnJoinContext mirrors Resolver._get_column_join_context: check if a
// column participating in a join can be qualified based on the source order.
func (r *resolver) getColumnJoinContext(column *exp.Expression) *exp.Expression {
	expr := r.scope.Expression
	joins := expr.GetList("joins")

	if len(joins) == 0 || truthy(expr.Get("laterals")) || truthy(expr.Get("pivots")) {
		// Feature gap: We currently don't try to disambiguate columns if other
		// sources (e.g laterals, pivots) exist alongside joins
		return nil
	}

	joinAncestor := column.FindAncestor(exp.Join, exp.Select)

	if joinAncestor.Is(exp.Join) {
		// Ensure that the found ancestor is a join that contains an actual
		// source, e.g in Clickhouse `b` is an array expression in `a ARRAY JOIN b`
		if _, ok := r.scope.SelectedSources()[aliasOrName(joinAncestor)]; ok {
			return joinAncestor
		}
	}

	return nil
}

// getAvailableSourceColumns mirrors Resolver._get_available_source_columns:
// the source columns that are available at the point where a column is
// referenced (FROM clause tables + joined tables up to the current join).
func (r *resolver) getAvailableSourceColumns(joinAncestor *exp.Expression) ([]string, map[string][]string) {
	expr := r.scope.Expression

	fromName := aliasOrName(expr.GetExpr("from_"))
	order := []string{fromName}
	availableSources := map[string][]string{fromName: r.getSourceColumns(fromName, false)}

	joins := exp.ExprList(expr.GetList("joins"))
	for _, join := range joins[:joinAncestor.Index()+1] {
		joinName := aliasOrName(join)
		if _, ok := availableSources[joinName]; !ok {
			order = append(order, joinName)
		}
		availableSources[joinName] = r.getSourceColumns(joinName, false)
	}

	return order, availableSources
}

// getUnambiguousColumns mirrors Resolver._get_unambiguous_columns: a mapping
// of column name to source name for all the unambiguous columns in sources.
func (r *resolver) getUnambiguousColumns(sourceOrder []string, sourceColumns map[string][]string) map[string]string {
	if len(sourceOrder) == 0 {
		return map[string]string{}
	}

	firstTable := sourceOrder[0]
	firstColumns := sourceColumns[firstTable]

	unambiguousColumns := map[string]string{}
	if len(sourceOrder) == 1 {
		// Python returns a SingleValuedMapping here as a performance
		// optimization; a regular map has the same semantics.
		for _, column := range firstColumns {
			unambiguousColumns[column] = firstTable
		}
		return unambiguousColumns
	}

	// For BigQuery UNNEST_COLUMN_ONLY, build a mapping of original UNNEST
	// aliases from alias.columns[0] to their source names. This is used to
	// resolve shadowing where an UNNEST alias shadows a column name from
	// another table.
	unnestOriginalAliases := map[string]string{}
	if r.dialect.flags.UnnestColumnOnly {
		for _, sourceName := range r.scope.Sources.Names() {
			source, _ := r.scope.Sources.Get(sourceName)
			if source.Scope != nil && source.Scope.Expression.Is(exp.Unnest) {
				if aliasArg := source.Scope.Expression.GetExpr("alias"); aliasArg != nil {
					if aliasColumns := exp.ExprList(aliasArg.GetList("columns")); len(aliasColumns) > 0 {
						unnestOriginalAliases[aliasColumns[0].Name()] = sourceName
					}
				}
			}
		}
	}

	for _, column := range firstColumns {
		unambiguousColumns[column] = firstTable
	}
	allColumns := map[string]bool{}
	for column := range unambiguousColumns {
		allColumns[column] = true
	}

	for _, table := range sourceOrder[1:] {
		columns := sourceColumns[table]
		unique := map[string]bool{}
		for _, column := range columns {
			unique[column] = true
		}

		for column := range unique {
			if allColumns[column] {
				// ambiguous
				if original, ok := unnestOriginalAliases[column]; ok {
					unambiguousColumns[column] = original
					continue
				}
				delete(unambiguousColumns, column)
			} else {
				unambiguousColumns[column] = table
			}
		}
		for _, column := range columns {
			allColumns[column] = true
		}
	}

	return unambiguousColumns
}

// getUnnestColumnType mirrors Resolver._get_unnest_column_type: the type of
// a column being unnested/exploded, tracing through CTEs/subqueries to find
// the base table.
func (r *resolver) getUnnestColumnType(column *exp.Expression, scope *Scope) *exp.Expression {
	var tableName string
	if table := column.Text("table"); table != "" {
		tableName = table
	} else {
		// use the parent scope's resolver to disambiguate the column
		parentResolver := newResolver(scope, r.schema, r.dialect, r.inferSchema)
		tableIdentifier := parentResolver.getTable(column)
		if tableIdentifier == nil {
			return nil
		}
		tableName = tableIdentifier.Name()
	}

	source, ok := scope.Sources.Get(tableName)
	if !ok {
		return nil
	}
	return r.getColumnTypeFromScope(source, column)
}

// getColumnTypeFromScope mirrors Resolver._get_column_type_from_scope: get a
// column's type by tracing through scopes/tables to find the base table.
func (r *resolver) getColumnTypeFromScope(source Source, column *exp.Expression) *exp.Expression {
	if source.Table != nil {
		// base table - get the column type from schema
		colType, err := r.schema.GetColumnType(source.Table, column, "", nil)
		if err != nil {
			panic(err)
		}
		if colType != nil && !qIsType(colType, exp.DTypeUNKNOWN) {
			return colType
		}
	} else if source.Scope != nil {
		// iterate over all sources in the scope
		for _, name := range source.Scope.Sources.Names() {
			nestedSource, _ := source.Scope.Sources.Get(name)
			if colType := r.getColumnTypeFromScope(nestedSource, column); colType != nil && !qIsType(colType, exp.DTypeUNKNOWN) {
				return colType
			}
		}
	}

	return nil
}

// structFieldNames mirrors Resolver._struct_field_names.
func structFieldNames(colType *exp.Expression) []string {
	if colType != nil && qIsType(colType, exp.DTypeARRAY) {
		colType = qSeqGet(colType.Expressions(), 0)
	}

	if colType == nil || !qIsType(colType, exp.DTypeSTRUCT) {
		return nil
	}
	var out []string
	for _, k := range colType.Expressions() {
		out = append(out, k.Name())
	}
	return out
}

func containsString(list []string, s string) bool {
	for _, item := range list {
		if item == s {
			return true
		}
	}
	return false
}

func dedupStrings(list []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range list {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
