// Package lineage is a port of Python sqlglot/lineage.py (minus the
// HTML/GraphViz rendering): it builds column-level lineage graphs for SQL
// queries.
package lineage

import (
	"fmt"
	"strconv"
	"strings"

	sqlglot "github.com/jonathan-fulton/sqlglot-go"
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/generator"
	"github.com/jonathan-fulton/sqlglot-go/optimizer"
	"github.com/jonathan-fulton/sqlglot-go/parser"
)

// Node mirrors lineage.Node: one step in a column's lineage chain.
type Node struct {
	Name              string
	Expression        *exp.Expression
	Source            *exp.Expression
	Downstream        []*Node
	SourceName        string
	ReferenceNodeName string

	// Payload is caller-injected per-node data, populated via the OnNode
	// hook on lineage().
	Payload map[string]any
}

// Walk mirrors Node.walk: yields the node and its downstream nodes
// depth-first, visiting each node exactly once.
func (n *Node) Walk() []*Node {
	visited := map[*Node]bool{}
	queue := []*Node{n}
	var out []*Node
	for len(queue) > 0 {
		node := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if visited[node] {
			continue
		}
		visited[node] = true
		out = append(out, node)
		for i := len(node.Downstream) - 1; i >= 0; i-- {
			queue = append(queue, node.Downstream[i])
		}
	}
	return out
}

// Options mirrors the keyword arguments of lineage.lineage. *bool fields
// default to true when nil.
type Options struct {
	// Schema is the schema of tables (a schema.Schema or nested
	// map[string]any), forwarded to the qualify rule.
	Schema any
	// Sources maps source names to queries (SQL strings or expressions)
	// which will be used to continue building lineage.
	Sources map[string]any
	// Dialect is the dialect of the input SQL.
	Dialect string
	// Scope is a pre-created scope to use instead of qualifying the input.
	Scope *optimizer.Scope
	// TrimSelects cleans up selects by trimming to only relevant columns.
	TrimSelects *bool
	// Copy controls whether expression arguments are copied.
	Copy *bool
	// OnNode is invoked for every Node created during the walk, after the
	// Node's downstream is populated.
	OnNode func(*Node)
}

func optBool(v *bool, missing bool) bool {
	if v == nil {
		return missing
	}
	return *v
}

// Lineage mirrors lineage.lineage for a single column: it builds the lineage
// graph of column in the given sql (a SQL string or *exp.Expression).
func Lineage(column string, sql any, opts Options) (*Node, error) {
	c, selectable, err := prepare(sql, opts)
	if err != nil {
		return nil, err
	}

	normalized, err := optimizer.NormalizeIdentifiersName(column, opts.Dialect)
	if err != nil {
		return nil, err
	}
	columnName := exprName(normalized)

	found := false
	for _, sel := range selectsOf(selectable) {
		if aliasOrName(sel) == columnName {
			found = true
			break
		}
	}
	if !found {
		return nil, fmt.Errorf("Cannot find column '%s' in query.", columnName)
	}

	return c.toNode(columnName, c.scope, "", nil, "", "")
}

// LineageAll mirrors lineage.lineage with column=None: it returns a Node for
// every top-level output column, keyed by column name, with a shared cache so
// cross-column work is deduplicated.
func LineageAll(sql any, opts Options) (map[string]*Node, error) {
	c, selectable, err := prepare(sql, opts)
	if err != nil {
		return nil, err
	}

	result := map[string]*Node{}
	for _, sel := range selectsOf(selectable) {
		name := aliasOrName(sel)
		if name == "" {
			sql, _ := c.gen.Generate(sel, true)
			return nil, fmt.Errorf("Cannot fetch lineage for unnamed projection: %s.", sql)
		}
		node, err := c.toNode(name, c.scope, "", nil, "", "")
		if err != nil {
			return nil, err
		}
		result[name] = node
	}
	return result, nil
}

// lineageCtx carries the per-call state of lineage()/to_node().
type lineageCtx struct {
	dialect     string
	trimSelects bool
	onNode      func(*Node)
	scope       *optimizer.Scope
	cache       map[cacheKey]*Node
	hasher      *exp.Hasher
	gen         *generator.Generator // comments=False generator for node names
}

type cacheKey struct {
	column            any // string or int
	scope             *optimizer.Scope
	scopeName         string
	sourceName        string
	referenceNodeName string
}

// prepare ports the shared body of lineage(): parse, expand sources, qualify
// and build the scope.
func prepare(sql any, opts Options) (*lineageCtx, *exp.Expression, error) {
	copyExprs := optBool(opts.Copy, true)

	expression, err := maybeParse(sql, opts.Dialect, copyExprs)
	if err != nil {
		return nil, nil, err
	}

	if len(opts.Sources) > 0 {
		sources := make(map[string]*exp.Expression, len(opts.Sources))
		for k, v := range opts.Sources {
			parsed, err := maybeParse(v, opts.Dialect, copyExprs)
			if err != nil {
				return nil, nil, err
			}
			sources[k] = parsed
		}
		expression, err = expand(expression, sources, opts.Dialect, copyExprs)
		if err != nil {
			return nil, nil, err
		}
	}

	scope := opts.Scope
	if scope == nil {
		expression, err = optimizer.Qualify(expression, optimizer.QualifyOptions{
			Dialect:                opts.Dialect,
			Schema:                 opts.Schema,
			ValidateQualifyColumns: boolPtr(false),
			Identify:               boolPtr(false),
		})
		if err != nil {
			return nil, nil, err
		}
		scope = optimizer.BuildScope(expression)
	}

	if scope == nil {
		return nil, nil, fmt.Errorf("Cannot build lineage, sql must be SELECT")
	}

	selectable := scope.Expression
	if !selectable.Is(exp.Selectable) {
		return nil, nil, fmt.Errorf("Cannot build lineage, sql must be a query")
	}

	gen, err := generator.New("", generator.Options{})
	if err != nil {
		return nil, nil, err
	}
	gen.Comments = false

	return &lineageCtx{
		dialect:     opts.Dialect,
		trimSelects: optBool(opts.TrimSelects, true),
		onNode:      opts.OnNode,
		scope:       scope,
		cache:       map[cacheKey]*Node{},
		hasher:      exp.NewHasher(),
		gen:         gen,
	}, selectable, nil
}

func boolPtr(b bool) *bool { return &b }

// toNode ports lineage.to_node. column is a string column name or an int
// projection index (used when traversing set operations).
func (c *lineageCtx) toNode(
	column any,
	scope *optimizer.Scope,
	scopeName string,
	upstream *Node,
	sourceName string,
	referenceNodeName string,
) (*Node, error) {
	key := cacheKey{column, scope, scopeName, sourceName, referenceNodeName}

	if cached, ok := c.cache[key]; ok {
		if upstream != nil {
			upstream.Downstream = append(upstream.Downstream, cached)
		}
		return cached, nil
	}

	// Find the specific select clause that is the source of the column we
	// want. This can either be a specific, named select or a generic `*`
	// clause.
	selectable := scope.Expression
	var sel *exp.Expression
	if index, isInt := column.(int); isInt {
		selects := selectsOf(selectable)
		if index >= len(selects) {
			sql, _ := c.gen.Generate(selectable, true)
			return nil, fmt.Errorf("Cannot find column's source with index %d in query: %s", index, sql)
		}
		sel = selects[index]
	} else {
		columnName := column.(string)
		for _, s := range selectsOf(selectable) {
			if aliasOrName(s) == columnName {
				sel = s
				break
			}
		}
		if sel == nil {
			if isStarSelectable(selectable) {
				sel = exp.New(exp.Star)
			} else {
				sel = scope.Expression
			}
		}
	}

	if scope.Expression.Is(exp.Subquery) {
		for _, innerScope := range scope.SubqueryScopes {
			result, err := c.toNode(column, innerScope, "", upstream, sourceName, referenceNodeName)
			if err != nil {
				return nil, err
			}
			// Skip caching a passed-in upstream returned by an inner SetOp: a
			// sibling call at the same key with that node as its upstream
			// would otherwise self-loop on the cache hit.
			if result != upstream {
				c.cache[key] = result
			}
			return result, nil
		}
	}
	if scope.Expression.Is(exp.SetOperation) {
		name := setOpName(scope.Expression)
		createdSetOp := upstream == nil
		if upstream == nil {
			upstream = &Node{Name: name, Source: scope.Expression, Expression: sel}
		}

		index := -1
		if i, isInt := column.(int); isInt {
			index = i
		} else {
			columnName := column.(string)
			for i, s := range selectsOf(selectable) {
				if aliasOrName(s) == columnName || s.IsStar() {
					index = i
					break
				}
			}
		}

		if index == -1 {
			sql, _ := c.gen.Generate(scope.Expression, true)
			return nil, fmt.Errorf("Could not find %v in %s", column, sql)
		}

		for _, s := range scope.UnionScopes {
			if _, err := c.toNode(index, s, "", upstream, sourceName, referenceNodeName); err != nil {
				return nil, err
			}
		}

		if createdSetOp {
			c.cache[key] = upstream
			if c.onNode != nil {
				c.onNode(upstream)
			}
		}
		return upstream, nil
	}

	var source *exp.Expression
	if c.trimSelects && scope.Expression.Is(exp.Select) {
		// For better ergonomics in our node labels, replace the full select
		// with a version that has only the column we care about.
		//   "x", SELECT x, y FROM foo
		//     => "x", SELECT x FROM foo
		// Like Python's scope.expression.select(select, append=False), the
		// untrimmed select node itself is moved into the copy.
		source = scope.Expression.Copy()
		source.Set("expressions", exp.NewList(sel))
	} else {
		source = scope.Expression
	}

	// Create the node for this step in the lineage chain, and attach it to
	// the previous one.
	name := columnString(column)
	if scopeName != "" {
		name = scopeName + "." + name
	}
	node := &Node{
		Name:              name,
		Source:            source,
		Expression:        sel,
		SourceName:        sourceName,
		ReferenceNodeName: referenceNodeName,
	}

	if upstream != nil {
		upstream.Downstream = append(upstream.Downstream, node)
	}

	subqueryScopes := map[*exp.Expression]*optimizer.Scope{}
	for _, subqueryScope := range scope.SubqueryScopes {
		subqueryScopes[subqueryScope.Expression] = subqueryScope
	}

	// exp.UNWRAPPED_QUERIES = (Select, SetOperation)
	for _, subquery := range optimizer.FindAllInScope(sel, exp.Select, exp.SetOperation) {
		subqueryScope, ok := subqueryScopes[subquery]
		if !ok {
			// Python logs a warning for unknown subquery scopes.
			continue
		}

		for _, selName := range namedSelects(subquery) {
			if _, err := c.toNode(selName, subqueryScope, "", node, "", ""); err != nil {
				return nil, err
			}
		}
	}

	// If the select is a star add all scope sources as downstreams.
	if sel.Is(exp.Star) {
		for _, srcName := range scope.Sources.Names() {
			src, _ := scope.Sources.Get(srcName)
			srcExpr := src.Table
			if src.IsScope() {
				srcExpr = src.Scope.Expression
			}
			starNode := &Node{Name: c.sqlNoComments(sel), Source: srcExpr, Expression: srcExpr}
			node.Downstream = append(node.Downstream, starNode)
			if c.onNode != nil {
				c.onNode(starNode)
			}
		}
	}

	// Find all columns that went into creating this one to list their lineage
	// nodes. Python uses set(), which dedups structurally equal columns.
	sourceColumns := c.dedupColumns(optimizer.FindAllInScope(sel, exp.Column))

	// If the source is a UDTF find columns used in the UDTF to generate the
	// table.
	var derivedTables []*exp.Expression
	if source.Is(exp.UDTF) {
		sourceColumns = c.dedupColumns(append(sourceColumns, source.FindAll(exp.Column)...))
		for _, srcName := range scope.Sources.Names() {
			src, _ := scope.Sources.Get(srcName)
			if src.IsScope() && src.Scope.IsDerivedTable() && src.Scope.Expression.Parent() != nil {
				derivedTables = append(derivedTables, src.Scope.Expression.Parent())
			}
		}
	} else {
		derivedTables = scope.DerivedTables()
	}

	sourceNames := map[string]string{}
	for _, dt := range derivedTables {
		comments := dt.Comments()
		if len(comments) > 0 && strings.HasPrefix(comments[0], "source: ") {
			if fields := strings.Fields(comments[0]); len(fields) > 1 {
				sourceNames[dt.Alias()] = fields[1]
			}
		}
	}

	pivots := scope.Pivots()
	var pivot *exp.Expression
	if len(pivots) == 1 {
		pivot = pivots[0]
	}
	pivotColumnMapping := map[string][]*exp.Expression{}
	if pivot != nil {
		pivotColumnMapping = pivotMapping(pivot)
	}

	for _, col := range sourceColumns {
		table := textOf(col, "table")
		colSource, _ := scope.Sources.Get(table)

		switch {
		case colSource.IsScope():
			// Python rebinds the reference_node_name parameter here, so later
			// iterations (and the pivot branch) observe the new value.
			referenceNodeName = ""
			if colSource.Scope.ScopeType == optimizer.ScopeTypeDerivedTable {
				if _, ok := sourceNames[table]; !ok {
					referenceNodeName = table
				}
			} else if colSource.Scope.ScopeType == optimizer.ScopeTypeCTE {
				if selected, ok := scope.SelectedSources()[table]; ok && selected.Node != nil {
					referenceNodeName = textOf(selected.Node, "this")
				}
			}

			// The table itself came from a more specific scope. Recurse into
			// that one using the unaliased column name.
			nextSourceName := sourceNames[table]
			if nextSourceName == "" {
				nextSourceName = sourceName
			}
			if _, err := c.toNode(
				textOf(col, "this"), colSource.Scope, table, node, nextSourceName, referenceNodeName,
			); err != nil {
				return nil, err
			}
		case pivot != nil && aliasOrName(pivot) == table:
			var downstreamColumns []*exp.Expression

			columnName := textOf(col, "this")
			if mapped, ok := pivotColumnMapping[columnName]; ok {
				downstreamColumns = append(downstreamColumns, mapped...)
			} else {
				// The column is not in the pivot, so it must be an implicit
				// column of the pivoted source -- adapt column to be from the
				// implicit pivoted source.
				var tableArg any
				if pivotParent := pivot.Parent(); pivotParent != nil {
					if name := aliasOrName(pivotParent); name != "" {
						tableArg = name
					}
				}
				downstreamColumns = append(downstreamColumns, exp.NewColumn(col.This(), tableArg, nil, nil))
			}

			for _, downstreamColumn := range downstreamColumns {
				table := textOf(downstreamColumn, "table")
				colSource, _ := scope.Sources.Get(table)
				if colSource.Table != nil && colSource.Table.Text("db") == "" {
					// A pivoted CTE reference maps to the raw table in
					// `scope.sources`, so recover the CTE's scope to keep
					// tracing through it.
					if cteSource, ok := scope.CTESources.Get(textOf(colSource.Table, "this")); ok {
						colSource = cteSource
					}
				}
				if colSource.IsScope() {
					nextSourceName := sourceNames[table]
					if nextSourceName == "" {
						nextSourceName = sourceName
					}
					if _, err := c.toNode(
						textOf(downstreamColumn, "this"), colSource.Scope, table, node,
						nextSourceName, referenceNodeName,
					); err != nil {
						return nil, err
					}
				} else {
					colExpr := colSource.Table
					if colExpr == nil {
						colExpr = exp.New(exp.Placeholder)
					}
					pivotLeaf := &Node{
						Name:       c.sqlNoComments(downstreamColumn),
						Source:     colExpr,
						Expression: colExpr,
					}
					node.Downstream = append(node.Downstream, pivotLeaf)
					if c.onNode != nil {
						c.onNode(pivotLeaf)
					}
				}
			}
		default:
			// The source is not a scope and the column is not in any pivot -
			// we've reached the end of the line. At this point, if a source is
			// not found it means this column's lineage is unknown. This can
			// happen if the definition of a source used in a query is not
			// passed into the `sources` map.
			colExpr := colSource.Table
			if colExpr == nil {
				colExpr = exp.New(exp.Placeholder)
			}
			leaf := &Node{Name: c.sqlNoComments(col), Source: colExpr, Expression: colExpr}
			node.Downstream = append(node.Downstream, leaf)
			if c.onNode != nil {
				c.onNode(leaf)
			}
		}
	}

	c.cache[key] = node

	if c.onNode != nil {
		c.onNode(node)
	}

	return node, nil
}

// pivotMapping ports lineage._pivot_column_mapping: maps each (UN)PIVOT
// output column name to the source columns it's derived from.
func pivotMapping(pivot *exp.Expression) map[string][]*exp.Expression {
	mapping := map[string][]*exp.Expression{}

	if pivot.GetBool("unpivot") {
		// UNPIVOT(val FOR name IN (a, b)): both the value column(s) and the
		// name column are derived from the IN-list source columns.
		var unpivotColumns []*exp.Expression
		for _, field := range exp.ExprList(pivot.GetList("fields")) {
			for _, e := range field.Expressions() {
				unpivotColumns = append(unpivotColumns, e.FindAll(exp.Column)...)
			}
		}
		for _, valueColumn := range pivot.Expressions() {
			for _, identifier := range valueColumn.FindAll(exp.Identifier) {
				mapping[identifier.GetString("this")] = unpivotColumns
			}
		}
		for _, field := range exp.ExprList(pivot.GetList("fields")) {
			if field.Is(exp.In) {
				mapping[textOf(field.This(), "this")] = unpivotColumns
			}
		}

		return mapping
	}

	// For each aggregation function, the pivot creates a new column for each
	// field in category combined with the aggfunc. So the columns parsed have
	// this order: cat_a_value_sum, cat_a, b_value_sum, b. Because of this
	// step wise manner the aggfunc 'sum(value) as value_sum' belongs to the
	// column indices 0, 2, and the aggfunc 'max(price)' without an alias
	// belongs to the column indices 1, 3. Here, only the columns used in the
	// aggregations are of interest in the lineage, so lookup the pivot column
	// name by index and map that with the columns used in the aggregation.
	//
	// Example: PIVOT (SUM(value) AS value_sum, MAX(price)) FOR category IN
	// ('a' AS cat_a, 'b')
	pivotColumns := exp.ExprList(pivot.GetList("columns"))
	pivotAggsCount := len(pivot.Expressions())

	for i, agg := range pivot.Expressions() {
		aggCols := agg.FindAll(exp.Column)
		for colIndex := i; colIndex < len(pivotColumns); colIndex += pivotAggsCount {
			mapping[textOf(pivotColumns[colIndex], "this")] = aggCols
		}
	}
	return mapping
}

// dedupColumns mirrors Python's set() over Column expressions: structurally
// equal columns collapse (keeping first-seen order).
func (c *lineageCtx) dedupColumns(columns []*exp.Expression) []*exp.Expression {
	seen := map[uint64]bool{}
	var out []*exp.Expression
	for _, col := range columns {
		h := c.hasher.Hash(col)
		if !seen[h] {
			seen[h] = true
			out = append(out, col)
		}
	}
	return out
}

func (c *lineageCtx) sqlNoComments(e *exp.Expression) string {
	sql, err := c.gen.Generate(e, true)
	if err != nil {
		return ""
	}
	return sql
}

func columnString(column any) string {
	switch v := column.(type) {
	case string:
		return v
	case int:
		return strconv.Itoa(v)
	}
	return fmt.Sprint(column)
}

// setOpName mirrors type(scope.expression).__name__.upper().
func setOpName(e *exp.Expression) string {
	name := e.Kind().String()
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		name = name[i+1:]
	}
	return strings.ToUpper(name)
}

// maybeParse mirrors sqlglot.maybe_parse for string/expression inputs.
func maybeParse(sql any, dialect string, copy bool) (*exp.Expression, error) {
	switch v := sql.(type) {
	case string:
		return sqlglot.ParseOne(v, sqlglot.Options{Read: dialect})
	case *exp.Expression:
		if copy {
			return v.Copy(), nil
		}
		return v, nil
	}
	return nil, fmt.Errorf("lineage: sql must be a string or *exp.Expression, got %T", sql)
}

// expand ports exp.expand: transforms an expression by expanding all
// referenced sources into subqueries.
func expand(expression *exp.Expression, sources map[string]*exp.Expression, dialect string, copy bool) (*exp.Expression, error) {
	normalizedSources := make(map[string]*exp.Expression, len(sources))
	for k, v := range sources {
		name, err := normalizeTableName(k, dialect)
		if err != nil {
			return nil, err
		}
		normalizedSources[name] = v
	}

	var firstErr error
	var expandFn func(node *exp.Expression) *exp.Expression
	expandFn = func(node *exp.Expression) *exp.Expression {
		if firstErr == nil && node.Is(exp.Table) {
			name, err := normalizeTableNameExpr(node, dialect)
			if err != nil {
				firstErr = err
				return node
			}
			if source := normalizedSources[name]; source != nil {
				// Create a subquery with the same alias (or table name if no
				// alias). Like Python's Query.subquery, the source is copied.
				alias := node.Alias()
				if alias == "" {
					alias = name
				}
				subquery := exp.New(exp.Subquery,
					"this", source.Copy(),
					"alias", exp.New(exp.TableAlias, "this", exp.ToIdentifier(alias, nil)),
				)
				subquery.SetComments([]string{"source: " + name})

				// Continue expanding within the subquery.
				return subquery.Transform(expandFn, false)
			}
		}
		return node
	}

	result := expression.Transform(expandFn, copy)
	if firstErr != nil {
		return nil, firstErr
	}
	return result, nil
}

// normalizeTableName ports exp.normalize_table_name for string inputs.
func normalizeTableName(table string, dialect string) (string, error) {
	parsed, err := parser.ParseTable(table, dialect)
	if err != nil {
		return "", err
	}
	return normalizedTablePartNames(parsed, dialect)
}

// normalizeTableNameExpr ports exp.normalize_table_name for Table inputs
// (copying, like Python's copy=True default).
func normalizeTableNameExpr(table *exp.Expression, dialect string) (string, error) {
	return normalizedTablePartNames(table.Copy(), dialect)
}

func normalizedTablePartNames(table *exp.Expression, dialect string) (string, error) {
	normalized, err := optimizer.NormalizeIdentifiers(table, dialect)
	if err != nil {
		return "", err
	}
	var names []string
	for _, part := range tablePartsOf(normalized) {
		names = append(names, textOf(part, "this"))
	}
	return strings.Join(names, "."), nil
}

// tablePartsOf mirrors Table.parts: catalog, db and this, flattening Dots.
func tablePartsOf(table *exp.Expression) []*exp.Expression {
	var parts []*exp.Expression
	for _, arg := range []string{"catalog", "db", "this"} {
		part := table.GetExpr(arg)
		if part == nil {
			continue
		}
		if part.Is(exp.Dot) {
			parts = append(parts, part.Flatten(true)...)
		} else {
			parts = append(parts, part)
		}
	}
	return parts
}

// ---------------------------------------------------------------------------
// Local ports of the Expr property helpers lineage relies on (these mirror
// the unexported equivalents in the optimizer package).
// ---------------------------------------------------------------------------

// textOf mirrors Expr.text, dispatching Star/Null to their name overrides.
func textOf(e *exp.Expression, key string) string {
	switch v := e.Get(key).(type) {
	case string:
		return v
	case *exp.Expression:
		if v.Is(exp.Identifier, exp.Literal, exp.Var) {
			return v.GetString("this")
		}
		if v.Is(exp.Star, exp.Null) {
			return exprName(v)
		}
	}
	return ""
}

// exprName mirrors Expr.name including the overrides lineage can hit.
func exprName(e *exp.Expression) string {
	switch {
	case e == nil:
		return ""
	case e.Is(exp.Star):
		return "*"
	case e.Is(exp.Null):
		return "NULL"
	case e.Is(exp.Dot):
		return exprName(e.Expr())
	case e.Kind().IsCast():
		return exprName(e.This())
	case e.Is(exp.Placeholder):
		if s := e.GetString("this"); s != "" {
			return s
		}
		return "?"
	}
	return textOf(e, "this")
}

// aliasOrName mirrors Expr.alias_or_name.
func aliasOrName(e *exp.Expression) string {
	if alias := e.Alias(); alias != "" {
		return alias
	}
	return exprName(e)
}

// outputName mirrors Expr.output_name for projection node types.
func outputName(e *exp.Expression) string {
	switch {
	case e == nil:
		return ""
	case e.Is(exp.Alias), e.Is(exp.Subquery):
		return e.Alias()
	case e.Is(exp.Paren):
		return exprName(e.This())
	case e.Is(exp.Bracket):
		if exprs := e.Expressions(); len(exprs) == 1 {
			return outputName(exprs[0])
		}
		return ""
	case e.Is(exp.JSONExtractScalar):
		return outputName(e.Expr())
	case e.Is(exp.JSONExtract):
		if len(e.Expressions()) == 0 {
			return outputName(e.Expr())
		}
		return ""
	case e.Is(exp.Column), e.Is(exp.Literal), e.Is(exp.Identifier), e.Is(exp.Star),
		e.Is(exp.Cast), e.Is(exp.Dot), e.Is(exp.TableColumn):
		return exprName(e)
	}
	return ""
}

// selectsOf mirrors the Selectable.selects property family.
func selectsOf(e *exp.Expression) []*exp.Expression {
	switch {
	case e == nil:
		return nil
	case e.Is(exp.Select):
		return e.Expressions()
	case e.Is(exp.SetOperation):
		x := e
		for x.Is(exp.SetOperation) {
			x = x.This().Unnest()
		}
		return selectsOf(x)
	case e.Is(exp.UDTF):
		if alias := e.GetExpr("alias"); alias != nil {
			return exp.ExprList(alias.GetList("columns"))
		}
		return nil
	case e.Is(exp.Table):
		return nil
	case e.Is(exp.Subquery), e.Is(exp.CTE), e.Is(exp.DerivedTable):
		if this := e.This(); this.Is(exp.Query) {
			return selectsOf(this)
		}
		return nil
	}
	return nil
}

// namedSelects mirrors the Selectable.named_selects property family.
func namedSelects(e *exp.Expression) []string {
	switch {
	case e.Is(exp.Select):
		var selects []string
		for _, s := range e.Expressions() {
			if aliasOrName(s) != "" {
				selects = append(selects, outputName(s))
			} else if s.Is(exp.Aliases) {
				for _, a := range s.Expressions() {
					selects = append(selects, exprName(a))
				}
			}
		}
		return selects
	case e.Is(exp.SetOperation):
		x := e
		for x.Is(exp.SetOperation) {
			x = x.This().Unnest()
		}
		var out []string
		for _, s := range selectsOf(x) {
			out = append(out, outputName(s))
		}
		return out
	case e.Is(exp.Table):
		return nil
	}
	var out []string
	for _, s := range selectsOf(e) {
		out = append(out, outputName(s))
	}
	return out
}

// isStarSelectable mirrors the Selectable.is_star property family.
func isStarSelectable(e *exp.Expression) bool {
	switch {
	case e == nil:
		return false
	case e.Is(exp.Select):
		for _, s := range e.Expressions() {
			if s.IsStar() {
				return true
			}
		}
		return false
	case e.Is(exp.SetOperation):
		return isStarSelectable(e.This()) || isStarSelectable(e.Expr())
	case e.Is(exp.Subquery):
		return isStarSelectable(e.This())
	}
	return e.IsStar()
}
