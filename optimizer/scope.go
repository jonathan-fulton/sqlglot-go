// Port of Python sqlglot/optimizer/scope.py: selection-scope analysis used by
// the optimizer rules. Functions and methods mirror the Python names
// (`_traverse_select` -> traverseSelect, `Scope.selected_sources` ->
// Scope.SelectedSources, ...).
package optimizer

import (
	"fmt"
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// OptimizeError mirrors sqlglot.errors.OptimizeError. Scope methods panic
// with *OptimizeError where Python raises it (e.g. duplicate source aliases
// in SelectedSources).
type OptimizeError struct{ Message string }

func (e *OptimizeError) Error() string { return e.Message }

// ScopeType mirrors scope.ScopeType.
type ScopeType int

const (
	ScopeTypeRoot ScopeType = iota
	ScopeTypeSubquery
	ScopeTypeDerivedTable
	ScopeTypeCTE
	ScopeTypeUnion
	ScopeTypeUDTF
)

func (t ScopeType) String() string {
	switch t {
	case ScopeTypeRoot:
		return "ROOT"
	case ScopeTypeSubquery:
		return "SUBQUERY"
	case ScopeTypeDerivedTable:
		return "DERIVED_TABLE"
	case ScopeTypeCTE:
		return "CTE"
	case ScopeTypeUnion:
		return "UNION"
	case ScopeTypeUDTF:
		return "UDTF"
	}
	return fmt.Sprintf("ScopeType(%d)", int(t))
}

// Source models Python's `exp.Table | Scope` union for scope sources: exactly
// one of Table or Scope is set.
type Source struct {
	Table *exp.Expression
	Scope *Scope
}

// TableSource wraps a Table expression as a source.
func TableSource(table *exp.Expression) Source { return Source{Table: table} }

// ScopeSource wraps a child scope as a source.
func ScopeSource(scope *Scope) Source { return Source{Scope: scope} }

// IsScope reports whether the source is a child scope (vs a Table).
func (s Source) IsScope() bool { return s.Scope != nil }

// IsZero reports whether the source is unset (Python: name not in sources).
func (s Source) IsZero() bool { return s.Scope == nil && s.Table == nil }

// Key returns the identity of the underlying object (the Go equivalent of
// Python's id(source)), usable as a map key in RefCount results.
func (s Source) Key() any {
	if s.Scope != nil {
		return s.Scope
	}
	return s.Table
}

// SourceMap is an insertion-ordered map of source name -> Source, standing in
// for the (insertion-ordered) Python dicts that scope.py keeps its sources
// in. Source order is observable: qualification rules iterate sources to
// allocate aliases and resolve `SELECT *`, so it must match Python's.
type SourceMap struct {
	names []string
	m     map[string]Source
}

// NewSourceMap returns an empty source map.
func NewSourceMap() *SourceMap { return &SourceMap{m: map[string]Source{}} }

// Len returns the number of sources (0 for nil).
func (sm *SourceMap) Len() int {
	if sm == nil {
		return 0
	}
	return len(sm.names)
}

// Get returns the source for name and whether it is present.
func (sm *SourceMap) Get(name string) (Source, bool) {
	if sm == nil {
		return Source{}, false
	}
	source, ok := sm.m[name]
	return source, ok
}

// Has reports whether name is present.
func (sm *SourceMap) Has(name string) bool {
	_, ok := sm.Get(name)
	return ok
}

// Set inserts or updates name; like Python dicts, updating an existing key
// keeps its original position.
func (sm *SourceMap) Set(name string, source Source) {
	if _, ok := sm.m[name]; !ok {
		sm.names = append(sm.names, name)
	}
	sm.m[name] = source
}

// Delete removes name if present.
func (sm *SourceMap) Delete(name string) {
	if sm == nil {
		return
	}
	if _, ok := sm.m[name]; !ok {
		return
	}
	delete(sm.m, name)
	for i, n := range sm.names {
		if n == name {
			sm.names = append(sm.names[:i], sm.names[i+1:]...)
			break
		}
	}
}

// Names returns the source names in insertion order. The returned slice must
// not be mutated.
func (sm *SourceMap) Names() []string {
	if sm == nil {
		return nil
	}
	return sm.names
}

// Copy returns a shallow copy (Python dict.copy()).
func (sm *SourceMap) Copy() *SourceMap {
	out := NewSourceMap()
	if sm == nil {
		return out
	}
	for _, name := range sm.names {
		out.Set(name, sm.m[name])
	}
	return out
}

// Reference mirrors the (name, node) tuples of Scope.references.
type Reference struct {
	Name string
	Node *exp.Expression
}

// SelectedSource mirrors the (node, source) tuples of Scope.selected_sources.
type SelectedSource struct {
	Node   *exp.Expression
	Source Source
}

// Scope mirrors scope.Scope: the selection context of a query expression.
//
// Expression is the root expression of this scope. Sources maps a source name
// to either a Table expression or another Scope. LateralSources/CTESources
// are the subsets of Sources coming from laterals and CTEs. OuterColumns is
// the column list the outer query defines for this derived table/CTE alias.
type Scope struct {
	Expression      *exp.Expression
	Sources         *SourceMap
	LateralSources  *SourceMap
	CTESources      *SourceMap
	OuterColumns    []string
	Parent          *Scope
	ScopeType       ScopeType
	CanBeCorrelated bool

	SubqueryScopes     []*Scope
	DerivedTableScopes []*Scope
	TableScopes        []*Scope
	CTEScopes          []*Scope
	UnionScopes        []*Scope
	UDTFScopes         []*Scope

	// Lazily computed state, mirroring Python's underscore attributes. The
	// *Valid flags stand in for Python's `is None` checks.
	collected               bool
	scansAllSubscopeColumns bool
	rawColumns              []*exp.Expression
	tableColumns            []*exp.Expression
	stars                   []*exp.Expression
	derivedTables           []*exp.Expression
	udtfs                   []*exp.Expression
	tables                  []*exp.Expression
	ctes                    []*exp.Expression
	subqueries              []*exp.Expression
	joinHints               []*exp.Expression
	semiAntiJoinTables      map[string]bool
	columnIndex             map[*exp.Expression]bool
	selectedSources         map[string]SelectedSource
	selectedSourceNames     []string
	selectedSourcesValid    bool
	columns                 []*exp.Expression
	columnsValid            bool
	externalColumns         []*exp.Expression
	externalColumnsValid    bool
	localColumns            []*exp.Expression
	localColumnsValid       bool
	pivots                  []*exp.Expression
	pivotsValid             bool
	references              []Reference
	referencesValid         bool
}

// ScopeParams mirrors the keyword arguments of Scope.__init__.
type ScopeParams struct {
	Sources         *SourceMap
	OuterColumns    []string
	Parent          *Scope
	ScopeType       ScopeType
	LateralSources  *SourceMap
	CTESources      *SourceMap
	CanBeCorrelated bool
}

// NewScope mirrors Scope(expression, **params); params may be nil.
//
// Like Python, the Sources/LateralSources/CTESources maps are adopted (not
// copied), and LateralSources and CTESources entries are merged into Sources.
func NewScope(expression *exp.Expression, params *ScopeParams) *Scope {
	if params == nil {
		params = &ScopeParams{}
	}
	s := &Scope{
		Expression:      expression,
		Sources:         params.Sources,
		LateralSources:  params.LateralSources,
		CTESources:      params.CTESources,
		OuterColumns:    params.OuterColumns,
		Parent:          params.Parent,
		ScopeType:       params.ScopeType,
		CanBeCorrelated: params.CanBeCorrelated,
	}
	if s.Sources == nil {
		s.Sources = NewSourceMap()
	}
	if s.LateralSources == nil {
		s.LateralSources = NewSourceMap()
	}
	if s.CTESources == nil {
		s.CTESources = NewSourceMap()
	}
	for _, name := range s.LateralSources.Names() {
		source, _ := s.LateralSources.Get(name)
		s.Sources.Set(name, source)
	}
	for _, name := range s.CTESources.Names() {
		source, _ := s.CTESources.Get(name)
		s.Sources.Set(name, source)
	}
	s.ClearCache()
	return s
}

// ClearCache mirrors Scope.clear_cache.
func (s *Scope) ClearCache() {
	s.collected = false
	s.scansAllSubscopeColumns = false
	s.rawColumns = nil
	s.tableColumns = nil
	s.stars = nil
	s.derivedTables = nil
	s.udtfs = nil
	s.tables = nil
	s.ctes = nil
	s.subqueries = nil
	s.joinHints = nil
	s.semiAntiJoinTables = map[string]bool{}
	s.columnIndex = map[*exp.Expression]bool{}
	s.selectedSources = nil
	s.selectedSourcesValid = false
	s.columns = nil
	s.columnsValid = false
	s.externalColumns = nil
	s.externalColumnsValid = false
	s.localColumns = nil
	s.localColumnsValid = false
	s.pivots = nil
	s.pivotsValid = false
	s.references = nil
	s.referencesValid = false
}

// BranchOptions mirrors the optional keyword arguments of Scope.branch.
type BranchOptions struct {
	Sources        *SourceMap
	CTESources     *SourceMap
	LateralSources *SourceMap
	OuterColumns   []string
}

// Branch mirrors Scope.branch: branch from the current scope to a new, inner
// scope.
func (s *Scope) Branch(expression *exp.Expression, scopeType ScopeType, opts BranchOptions) *Scope {
	cteSources := s.CTESources.Copy()
	for _, name := range opts.CTESources.Names() {
		source, _ := opts.CTESources.Get(name)
		cteSources.Set(name, source)
	}
	return NewScope(unnestNode(expression), &ScopeParams{
		Sources:        copySources(opts.Sources),
		Parent:         s,
		ScopeType:      scopeType,
		CTESources:     cteSources,
		LateralSources: copySources(opts.LateralSources),
		CanBeCorrelated: s.CanBeCorrelated ||
			scopeType == ScopeTypeSubquery || scopeType == ScopeTypeUDTF,
		OuterColumns: opts.OuterColumns,
	})
}

// collect mirrors Scope._collect.
func (s *Scope) collect() {
	s.tables = nil
	s.ctes = nil
	s.subqueries = nil
	s.derivedTables = nil
	s.udtfs = nil
	s.rawColumns = nil
	s.tableColumns = nil
	s.stars = nil
	s.joinHints = nil
	s.semiAntiJoinTables = map[string]bool{}
	s.columnIndex = map[*exp.Expression]bool{}

	s.Walk(nil, func(node *exp.Expression) bool {
		if node == s.Expression {
			return true
		}

		switch {
		case node.Is(exp.Dot) && isStarNode(node):
			s.stars = append(s.stars, node)
		case node.IsExactly(exp.Column):
			s.columnIndex[node] = true

			if node.This().Is(exp.Star) {
				s.stars = append(s.stars, node)
			} else {
				s.rawColumns = append(s.rawColumns, node)
			}
		case node.Is(exp.Table) && !node.Parent().Is(exp.JoinHint):
			parent := node.Parent()
			if parent.Is(exp.Join) && isSemiOrAntiJoin(parent) {
				s.semiAntiJoinTables[node.AliasOrName()] = true
			}

			s.tables = append(s.tables, node)
		case node.Is(exp.JoinHint):
			s.joinHints = append(s.joinHints, node)
		case node.IsExactly(exp.Lateral) ||
			(node.Is(exp.UDTF) && node.Parent().Is(exp.From, exp.Join)):
			s.udtfs = append(s.udtfs, node)
		case node.Is(exp.CTE):
			s.ctes = append(s.ctes, node)
		case isDerivedTable(node) && isFromOrJoin(node):
			s.derivedTables = append(s.derivedTables, node)
		case node.Is(exp.Select, exp.SetOperation) && !isFromOrJoin(node):
			s.subqueries = append(s.subqueries, node)
		case node.Is(exp.TableColumn):
			s.tableColumns = append(s.tableColumns, node)
		case node.Is(exp.Star) &&
			(truthy(node.Get("except_")) || !node.Parent().Is(exp.Count)):
			// ROW_LEVEL_AGG_FUNCS = (exp.Count,)
			s.scansAllSubscopeColumns = true
		}
		return true
	})

	s.collected = true
}

func (s *Scope) ensureCollected() {
	if !s.collected {
		s.collect()
	}
}

// Walk mirrors Scope.walk: visits all nodes in this scope without entering
// child scopes. prune may be nil.
func (s *Scope) Walk(prune func(*exp.Expression) bool, yield func(*exp.Expression) bool) {
	walkInScope(s.Expression, prune, yield)
}

// Find mirrors Scope.find.
func (s *Scope) Find(kinds ...exp.Kind) *exp.Expression {
	return FindInScope(s.Expression, kinds...)
}

// FindAll mirrors Scope.find_all.
func (s *Scope) FindAll(kinds ...exp.Kind) []*exp.Expression {
	return FindAllInScope(s.Expression, kinds...)
}

// Replace mirrors Scope.replace: replaces old with new and invalidates the
// cached scope state. Use this instead of Expression.Replace to keep the
// Scope up-to-date.
func (s *Scope) Replace(old, new *exp.Expression) {
	old.Replace(new)
	s.ClearCache()
}

// Tables mirrors Scope.tables: list of tables in this scope.
func (s *Scope) Tables() []*exp.Expression {
	s.ensureCollected()
	return s.tables
}

// CTEs mirrors Scope.ctes: list of CTEs in this scope.
func (s *Scope) CTEs() []*exp.Expression {
	s.ensureCollected()
	return s.ctes
}

// DerivedTables mirrors Scope.derived_tables, e.g. the parenthesized query in
// SELECT * FROM (SELECT ...).
func (s *Scope) DerivedTables() []*exp.Expression {
	s.ensureCollected()
	return s.derivedTables
}

// UDTFs mirrors Scope.udtfs: user defined tabular functions in this scope.
func (s *Scope) UDTFs() []*exp.Expression {
	s.ensureCollected()
	return s.udtfs
}

// Subqueries mirrors Scope.subqueries, e.g. SELECT * FROM x WHERE a IN
// (SELECT ...); the IN query is a subquery.
func (s *Scope) Subqueries() []*exp.Expression {
	s.ensureCollected()
	return s.subqueries
}

// ScansAllSubscopeColumns mirrors Scope.scans_all_subscope_columns.
func (s *Scope) ScansAllSubscopeColumns() bool {
	s.ensureCollected()
	return s.scansAllSubscopeColumns
}

// Stars mirrors Scope.stars: star expressions (columns or dots) in scope.
func (s *Scope) Stars() []*exp.Expression {
	s.ensureCollected()
	return s.stars
}

// ColumnIndex mirrors Scope.column_index: the set of Column nodes that belong
// to this scope's expression (Python keys it by id(node); Go by pointer).
func (s *Scope) ColumnIndex() map[*exp.Expression]bool {
	s.ensureCollected()
	return s.columnIndex
}

// Columns mirrors Scope.columns: Column instances in this scope, plus any
// Columns that reference this scope from correlated subqueries.
func (s *Scope) Columns() []*exp.Expression {
	if !s.columnsValid {
		s.ensureCollected()
		columns := s.rawColumns

		var externalColumns []*exp.Expression
		var chain []*Scope
		chain = append(chain, s.SubqueryScopes...)
		chain = append(chain, s.UDTFScopes...)
		for _, dts := range s.DerivedTableScopes {
			if dts.CanBeCorrelated {
				chain = append(chain, dts)
			}
		}
		for _, scope := range chain {
			externalColumns = append(externalColumns, scope.ExternalColumns()...)
		}

		expr := s.Expression
		namedSelectsSet := map[string]bool{}
		if expr.Is(exp.Query) {
			for _, name := range namedSelects(expr) {
				namedSelectsSet[name] = true
			}
		}

		s.columns = []*exp.Expression{}
		for _, column := range append(append([]*exp.Expression{}, columns...), externalColumns...) {
			ancestor := column.FindAncestor(
				exp.Select,
				exp.Qualify,
				exp.Order,
				exp.Having,
				exp.Hint,
				exp.Table,
				exp.Star,
				exp.Distinct,
			)
			if ancestor == nil ||
				column.Text("table") != "" ||
				ancestor.Is(exp.Select) ||
				(ancestor.Is(exp.Table) && !ancestor.This().Is(exp.Func)) ||
				(ancestor.Is(exp.Order, exp.Distinct) &&
					(ancestor.Parent().Is(exp.Window, exp.WithinGroup) ||
						!ancestor.Parent().Is(exp.Select) ||
						!namedSelectsSet[column.Name()])) ||
				(ancestor.Is(exp.Star) && column.ArgKey() != "except_") {
				s.columns = append(s.columns, column)
			}
		}
		s.columnsValid = true
	}

	return s.columns
}

// TableColumns mirrors Scope.table_columns.
func (s *Scope) TableColumns() []*exp.Expression {
	s.ensureCollected()
	return s.tableColumns
}

// SelectedSources mirrors Scope.selected_sources: the sources that are
// actually selected from in this scope (i.e. appear in a FROM or JOIN).
func (s *Scope) SelectedSources() map[string]SelectedSource {
	if !s.selectedSourcesValid {
		result := map[string]SelectedSource{}
		var order []string

		for _, ref := range s.References() {
			if s.semiAntiJoinTables[ref.Name] {
				// The RHS table of SEMI/ANTI joins shouldn't be collected as a
				// selected source
				continue
			}

			if _, ok := result[ref.Name]; ok {
				panic(&OptimizeError{Message: fmt.Sprintf("Alias already used: %s", ref.Name)})
			}
			if source, ok := s.Sources.Get(ref.Name); ok {
				result[ref.Name] = SelectedSource{Node: ref.Node, Source: source}
				order = append(order, ref.Name)
			}
		}

		s.selectedSources = result
		s.selectedSourceNames = order
		s.selectedSourcesValid = true
	}
	return s.selectedSources
}

// SelectedSourceNames returns the selected source names in Python's dict
// insertion order (the order SelectedSources was built in).
func (s *Scope) SelectedSourceNames() []string {
	s.SelectedSources()
	return s.selectedSourceNames
}

// References mirrors Scope.references.
func (s *Scope) References() []Reference {
	if !s.referencesValid {
		s.references = []Reference{}

		for _, table := range s.Tables() {
			s.references = append(s.references, Reference{Name: table.AliasOrName(), Node: table})
		}
		for _, expression := range append(append([]*exp.Expression{}, s.DerivedTables()...), s.UDTFs()...) {
			node := expression
			if len(expression.GetList("pivots")) == 0 {
				node = unnestNode(expression)
			}
			s.references = append(s.references, Reference{
				Name: getSourceAlias(expression),
				Node: node,
			})
		}
		s.referencesValid = true
	}

	return s.references
}

// ExternalColumns mirrors Scope.external_columns: columns that appear to
// reference sources in outer scopes.
func (s *Scope) ExternalColumns() []*exp.Expression {
	if !s.externalColumnsValid {
		if s.Expression.Is(exp.SetOperation) {
			left, right := s.UnionScopes[0], s.UnionScopes[1]
			s.externalColumns = append(
				append([]*exp.Expression{}, left.ExternalColumns()...),
				right.ExternalColumns()...,
			)
		} else {
			localSourceNames := map[string]bool{}
			for _, ref := range s.References() {
				localSourceNames[ref.Name] = true
			}
			semiOrAnti := s.SemiOrAntiJoinTables()
			s.externalColumns = []*exp.Expression{}
			for _, c := range s.Columns() {
				table := c.Text("table")
				if !localSourceNames[table] && !semiOrAnti[table] {
					s.externalColumns = append(s.externalColumns, c)
				}
			}
		}
		s.externalColumnsValid = true
	}

	return s.externalColumns
}

// LocalColumns mirrors Scope.local_columns: columns in this scope that are
// not external.
func (s *Scope) LocalColumns() []*exp.Expression {
	if !s.localColumnsValid {
		// Compare nodes by identity, like Python's id() set.
		externalColumnIDs := map[*exp.Expression]bool{}
		for _, c := range s.ExternalColumns() {
			externalColumnIDs[c] = true
		}
		s.localColumns = []*exp.Expression{}
		for _, c := range s.Columns() {
			if !externalColumnIDs[c] {
				s.localColumns = append(s.localColumns, c)
			}
		}
		s.localColumnsValid = true
	}

	return s.localColumns
}

// UnqualifiedColumns mirrors Scope.unqualified_columns.
func (s *Scope) UnqualifiedColumns() []*exp.Expression {
	var out []*exp.Expression
	for _, c := range s.Columns() {
		if c.Text("table") == "" {
			out = append(out, c)
		}
	}
	return out
}

// JoinHints mirrors Scope.join_hints.
func (s *Scope) JoinHints() []*exp.Expression {
	s.ensureCollected()
	return s.joinHints
}

// Pivots mirrors Scope.pivots.
func (s *Scope) Pivots() []*exp.Expression {
	if !s.pivotsValid {
		s.pivots = []*exp.Expression{}
		for _, ref := range s.References() {
			s.pivots = append(s.pivots, exp.ExprList(ref.Node.GetList("pivots"))...)
		}
		s.pivotsValid = true
	}

	return s.pivots
}

// SemiOrAntiJoinTables mirrors Scope.semi_or_anti_join_tables.
func (s *Scope) SemiOrAntiJoinTables() map[string]bool {
	s.ensureCollected()
	return s.semiAntiJoinTables
}

// SourceColumns mirrors Scope.source_columns: all columns in the current
// scope that reference sourceName.
func (s *Scope) SourceColumns(sourceName string) []*exp.Expression {
	var out []*exp.Expression
	for _, column := range s.Columns() {
		if column.Text("table") == sourceName {
			out = append(out, column)
		}
	}
	return out
}

// IsSubquery mirrors Scope.is_subquery.
func (s *Scope) IsSubquery() bool { return s.ScopeType == ScopeTypeSubquery }

// IsDerivedTable mirrors Scope.is_derived_table.
func (s *Scope) IsDerivedTable() bool { return s.ScopeType == ScopeTypeDerivedTable }

// IsUnion mirrors Scope.is_union.
func (s *Scope) IsUnion() bool { return s.ScopeType == ScopeTypeUnion }

// IsCTE mirrors Scope.is_cte.
func (s *Scope) IsCTE() bool { return s.ScopeType == ScopeTypeCTE }

// IsRoot mirrors Scope.is_root.
func (s *Scope) IsRoot() bool { return s.ScopeType == ScopeTypeRoot }

// IsUDTF mirrors Scope.is_udtf.
func (s *Scope) IsUDTF() bool { return s.ScopeType == ScopeTypeUDTF }

// IsCorrelatedSubquery mirrors Scope.is_correlated_subquery.
func (s *Scope) IsCorrelatedSubquery() bool {
	return s.CanBeCorrelated && len(s.ExternalColumns()) > 0
}

// RenameSource mirrors Scope.rename_source. Like Python's pop + assign, the
// renamed source moves to the end of the source order.
func (s *Scope) RenameSource(oldName, newName string) {
	if source, ok := s.Sources.Get(oldName); ok {
		s.Sources.Delete(oldName)
		s.Sources.Set(newName, source)
	}
}

// AddSource mirrors Scope.add_source.
func (s *Scope) AddSource(name string, source Source) {
	s.Sources.Set(name, source)
	s.ClearCache()
}

// RemoveSource mirrors Scope.remove_source.
func (s *Scope) RemoveSource(name string) {
	s.Sources.Delete(name)
	s.ClearCache()
}

// Traverse mirrors Scope.traverse: scope instances in depth-first-search
// post-order.
func (s *Scope) Traverse() []*Scope {
	stack := []*Scope{s}
	var result []*Scope
	for len(stack) > 0 {
		scope := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		result = append(result, scope)
		stack = append(stack, scope.CTEScopes...)
		stack = append(stack, scope.UnionScopes...)
		stack = append(stack, scope.TableScopes...)
		stack = append(stack, scope.SubqueryScopes...)
	}

	for i, j := 0, len(result)-1; i < j; i, j = i+1, j-1 {
		result[i], result[j] = result[j], result[i]
	}
	return result
}

// RefCount mirrors Scope.ref_count: counts the number of times each scope in
// this tree is referenced. Python keys the result by id(source); Go keys it
// by Source.Key() (the *exp.Expression or *Scope pointer).
func (s *Scope) RefCount() map[any]int {
	scopeRefCount := map[any]int{}

	for _, scope := range s.Traverse() {
		for _, selected := range scope.SelectedSources() {
			scopeRefCount[selected.Source.Key()]++
		}

		for name := range scope.semiAntiJoinTables {
			// semi/anti join sources are not actually selected but we still need to
			// increment their ref count to avoid them being optimized away
			if source, ok := scope.Sources.Get(name); ok {
				scopeRefCount[source.Key()]++
			}
		}
	}

	return scopeRefCount
}

// TraverseScope mirrors scope.traverse_scope: traverse an expression by its
// "scopes", returning the created scope instances (inner-most first, root
// last). Returns nil for non-traversable expressions.
func TraverseScope(expression *exp.Expression) []*Scope {
	// TRAVERSABLES = (exp.Query, exp.DDL, exp.DML)
	if expression.Is(exp.Query, exp.DDL, exp.DML) {
		var acc []*Scope
		traverseScope(NewScope(expression, nil), &acc)
		return acc
	}
	return nil
}

// BuildScope mirrors scope.build_scope: builds a scope tree and returns the
// root scope (nil if the expression isn't traversable).
func BuildScope(expression *exp.Expression) *Scope {
	scopes := TraverseScope(expression)
	if len(scopes) == 0 {
		return nil
	}
	return scopes[len(scopes)-1]
}

// traverseScope mirrors scope._traverse_scope; yielded scopes are appended to
// acc in the order Python yields them.
func traverseScope(scope *Scope, acc *[]*Scope) {
	expression := scope.Expression

	switch {
	case expression.Is(exp.Select):
		traverseSelect(scope, acc)
	case expression.Is(exp.SetOperation):
		traverseCTEs(scope, acc)
		traverseUnion(scope, acc)
		return
	case expression.Is(exp.Subquery):
		if scope.IsRoot() {
			traverseSelect(scope, acc)
		} else {
			traverseSubqueries(scope, acc)
		}
	case expression.Is(exp.Table):
		traverseTables(scope, acc)
	case expression.Is(exp.UDTF):
		traverseUDTFs(scope, acc)
	case expression.Is(exp.DDL):
		if ddlExpression := expression.GetExpr("expression"); ddlExpression.Is(exp.Query) {
			traverseCTEs(scope, acc)
			traverseScope(NewScope(ddlExpression, &ScopeParams{CTESources: scope.CTESources}), acc)
		}
		return
	case expression.Is(exp.DML):
		traverseCTEs(scope, acc)
		for _, query := range FindAllInScope(expression, exp.Query) {
			// This check ensures we don't yield the CTE/nested queries twice
			if !query.Parent().Is(exp.CTE, exp.Subquery) {
				traverseScope(NewScope(query, &ScopeParams{CTESources: scope.CTESources}), acc)
			}
		}
		return
	default:
		// Python logs: "Cannot traverse scope %s with type '%s'"
		return
	}

	*acc = append(*acc, scope)
}

// traverseSelect mirrors scope._traverse_select.
func traverseSelect(scope *Scope, acc *[]*Scope) {
	traverseCTEs(scope, acc)
	traverseTables(scope, acc)
	traverseSubqueries(scope, acc)
}

// traverseUnion mirrors scope._traverse_union.
func traverseUnion(scope *Scope, acc *[]*Scope) {
	var prevScope *Scope
	unionScopeStack := []*Scope{scope}

	setOp := scope.Expression
	expressionStack := []*exp.Expression{setOp.Expr(), setOp.This()}

	// Python's loop rebinds the `scope` variable to the last yielded scope.
	lastScope := scope

	for len(expressionStack) > 0 {
		expression := expressionStack[len(expressionStack)-1]
		expressionStack = expressionStack[:len(expressionStack)-1]
		unionScope := unionScopeStack[len(unionScopeStack)-1]

		newScope := unionScope.Branch(expression, ScopeTypeUnion, BranchOptions{
			OuterColumns: unionScope.OuterColumns,
		})

		if expression.Is(exp.SetOperation) {
			traverseCTEs(newScope, acc)

			unionScopeStack = append(unionScopeStack, newScope)
			expressionStack = append(expressionStack, expression.Expr(), expression.This())
			continue
		}

		before := len(*acc)
		traverseScope(newScope, acc)
		if len(*acc) > before {
			lastScope = (*acc)[len(*acc)-1]
		}

		if prevScope != nil {
			unionScopeStack = unionScopeStack[:len(unionScopeStack)-1]
			unionScope.UnionScopes = []*Scope{prevScope, lastScope}
			prevScope = unionScope

			*acc = append(*acc, unionScope)
		} else {
			prevScope = lastScope
		}
	}
}

// traverseCTEs mirrors scope._traverse_ctes.
func traverseCTEs(scope *Scope, acc *[]*Scope) {
	sources := NewSourceMap()

	for _, cte := range scope.CTEs() {
		cteName := cte.Alias()

		// if the scope is a recursive cte, it must be in the form of base_case UNION
		// recursive. thus the recursive scope is the first section of the union.
		with_ := scope.Expression.GetExpr("with_")
		if with_ != nil && truthy(with_.Get("recursive")) {
			union := cte.This()

			if union.Is(exp.SetOperation) {
				sources.Set(cteName, ScopeSource(scope.Branch(union.This(), ScopeTypeCTE, BranchOptions{})))
			}
		}

		var childScope *Scope

		before := len(*acc)
		traverseScope(scope.Branch(cte.This(), ScopeTypeCTE, BranchOptions{
			CTESources:   sources,
			OuterColumns: aliasColumnNames(cte),
		}), acc)
		if len(*acc) > before {
			childScope = (*acc)[len(*acc)-1]
		}

		// append the final child_scope yielded
		if childScope != nil {
			sources.Set(cteName, ScopeSource(childScope))
			scope.CTEScopes = append(scope.CTEScopes, childScope)
		}
	}

	for _, name := range sources.Names() {
		source, _ := sources.Get(name)
		scope.Sources.Set(name, source)
		scope.CTESources.Set(name, source)
	}
}

// isDerivedTable mirrors scope._is_derived_table: we represent (tbl1 JOIN
// tbl2) as a Subquery, but it's not really a "derived table", as it doesn't
// introduce a new scope. If an alias is present, it shadows all names under
// the Subquery, so that's one exception to this rule.
func isDerivedTable(expression *exp.Expression) bool {
	return expression.Is(exp.Subquery) &&
		(expression.Alias() != "" || expression.This().Is(exp.Select, exp.SetOperation))
}

// isFromOrJoin mirrors scope._is_from_or_join: determine if expression is the
// FROM or JOIN clause of a SELECT statement.
func isFromOrJoin(expression *exp.Expression) bool {
	parent := expression.Parent()

	// Subqueries can be arbitrarily nested
	for parent.IsExactly(exp.Subquery) {
		parent = parent.Parent()
	}

	return parent.IsExactly(exp.From, exp.Join)
}

// traverseTables mirrors scope._traverse_tables.
func traverseTables(scope *Scope, acc *[]*Scope) {
	sources := NewSourceMap()

	// Traverse FROMs, JOINs, and LATERALs in the order they are defined
	var expressions []*exp.Expression
	if from_ := scope.Expression.GetExpr("from_"); from_ != nil {
		expressions = append(expressions, from_.This())
	}

	for _, join := range exp.ExprList(scope.Expression.GetList("joins")) {
		expressions = append(expressions, join.This())
	}

	if scope.Expression.Is(exp.Table) {
		expressions = append(expressions, scope.Expression)
	}

	expressions = append(expressions, exp.ExprList(scope.Expression.GetList("laterals"))...)

	// Python iterates the list while appending to it; mirror with an index loop.
	for i := 0; i < len(expressions); i++ {
		expression := expressions[i]
		if expression.Is(exp.Final) {
			expression = expression.This()
		}
		if expression.Is(exp.Table) {
			tableName := expression.Name()
			sourceName := expression.AliasOrName()

			if parentSource, ok := scope.Sources.Get(tableName); ok && expression.Text("db") == "" {
				// This is a reference to a parent source (e.g. a CTE), not an actual table,
				// unless it is pivoted, because then we get back a new table and hence a new
				// source.
				pivots := exp.ExprList(expression.GetList("pivots"))
				if len(pivots) > 0 {
					sources.Set(pivots[0].Alias(), TableSource(expression))
				} else {
					sources.Set(sourceName, parentSource)
				}
			} else if sources.Has(sourceName) {
				sources.Set(findNewName(sources, tableName), TableSource(expression))
			} else {
				sources.Set(sourceName, TableSource(expression))
			}

			// Make sure to not include the joins twice
			if expression != scope.Expression {
				for _, join := range exp.ExprList(expression.GetList("joins")) {
					expressions = append(expressions, join.This())
				}
			}

			continue
		}

		if !expression.Is(exp.DerivedTable) {
			continue
		}

		var lateralSources *SourceMap
		var scopeType ScopeType
		var scopes *[]*Scope
		if expression.Is(exp.UDTF) {
			lateralSources = sources
			scopeType = ScopeTypeUDTF
			scopes = &scope.UDTFScopes
		} else if isDerivedTable(expression) {
			lateralSources = nil
			scopeType = ScopeTypeDerivedTable
			scopes = &scope.DerivedTableScopes
			for _, join := range exp.ExprList(expression.GetList("joins")) {
				expressions = append(expressions, join.This())
			}
		} else {
			// Makes sure we check for possible sources in nested table constructs
			expressions = append(expressions, expression.This())
			for _, join := range exp.ExprList(expression.GetList("joins")) {
				expressions = append(expressions, join.This())
			}
			continue
		}

		var childScope *Scope

		before := len(*acc)
		traverseScope(scope.Branch(expression, scopeType, BranchOptions{
			LateralSources: lateralSources,
			OuterColumns:   aliasColumnNames(expression),
		}), acc)
		for _, cs := range (*acc)[before:] {
			childScope = cs

			// Tables without aliases will be set as ""
			// This shouldn't be a problem once qualify_columns runs, as it adds aliases on
			// everything. Until then, this means that only a single, unaliased derived
			// table is allowed (rather, the latest one wins.
			sources.Set(getSourceAlias(expression), ScopeSource(cs))
		}

		// append the final child_scope yielded
		if childScope != nil {
			*scopes = append(*scopes, childScope)
			scope.TableScopes = append(scope.TableScopes, childScope)
		}
	}

	for _, name := range sources.Names() {
		source, _ := sources.Get(name)
		scope.Sources.Set(name, source)
	}
}

// traverseSubqueries mirrors scope._traverse_subqueries.
func traverseSubqueries(scope *Scope, acc *[]*Scope) {
	for _, subquery := range scope.Subqueries() {
		var top *Scope
		before := len(*acc)
		traverseScope(scope.Branch(subquery, ScopeTypeSubquery, BranchOptions{}), acc)
		if len(*acc) > before {
			top = (*acc)[len(*acc)-1]
		}
		if top != nil {
			scope.SubqueryScopes = append(scope.SubqueryScopes, top)
		}
	}
}

// traverseUDTFs mirrors scope._traverse_udtfs.
func traverseUDTFs(scope *Scope, acc *[]*Scope) {
	var udtfExpressions []*exp.Expression
	if scope.Expression.Is(exp.Unnest) {
		udtfExpressions = scope.Expression.Expressions()
	} else if scope.Expression.Is(exp.Lateral) {
		udtfExpressions = []*exp.Expression{scope.Expression.This()}
	}

	sources := NewSourceMap()
	for _, expression := range udtfExpressions {
		if expression.Is(exp.Subquery) {
			var top *Scope
			before := len(*acc)
			traverseScope(scope.Branch(expression, ScopeTypeSubquery, BranchOptions{
				OuterColumns: aliasColumnNames(expression),
			}), acc)
			for _, cs := range (*acc)[before:] {
				top = cs
				sources.Set(getSourceAlias(expression), ScopeSource(cs))
			}

			if top != nil {
				scope.SubqueryScopes = append(scope.SubqueryScopes, top)
			}
		}
	}

	for _, name := range sources.Names() {
		source, _ := sources.Get(name)
		scope.Sources.Set(name, source)
	}
}

// WalkInScope mirrors scope.walk_in_scope: visits all nodes in the syntax
// tree, stopping at nodes that start child scopes. prune may be nil; yield
// returns false to stop the traversal.
func WalkInScope(expression *exp.Expression, prune func(*exp.Expression) bool, yield func(*exp.Expression) bool) {
	walkInScope(expression, prune, yield)
}

func walkInScope(expression *exp.Expression, prune func(*exp.Expression) bool, yield func(*exp.Expression) bool) bool {
	stack := []*exp.Expression{expression}

	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		if !yield(node) {
			return false
		}

		// Only CTEs and Queries can start child scopes; checking that first lets all
		// other nodes (the vast majority) skip the rest of the boundary checks.
		if node != expression &&
			node.Is(exp.CTE, exp.Query) &&
			(node.Is(exp.CTE) ||
				(node.Parent().Is(exp.From, exp.Join) && isDerivedTable(node)) ||
				node.Parent().Is(exp.UDTF) ||
				node.Is(exp.Select, exp.SetOperation)) { // exp.UNWRAPPED_QUERIES
			if node.Is(exp.Subquery, exp.UDTF) {
				for _, key := range []string{"joins", "laterals", "pivots"} {
					for _, arg := range exp.ExprList(node.GetList(key)) {
						if !walkInScope(arg, nil, yield) {
							return false
						}
					}
				}
			}
			continue
		}

		if prune != nil && prune(node) {
			continue
		}

		// reversed(node.args.values())
		keys := node.ArgKeys()
		for i := len(keys) - 1; i >= 0; i-- {
			switch v := node.Get(keys[i]).(type) {
			case []any:
				for j := len(v) - 1; j >= 0; j-- {
					if x, ok := v[j].(*exp.Expression); ok {
						stack = append(stack, x)
					}
				}
			case *exp.Expression:
				stack = append(stack, v)
			}
		}
	}
	return true
}

// FindAllInScope mirrors scope.find_all_in_scope: all nodes in this scope
// matching at least one of the given kinds. Does NOT traverse into subscopes.
func FindAllInScope(expression *exp.Expression, kinds ...exp.Kind) []*exp.Expression {
	var out []*exp.Expression
	walkInScope(expression, nil, func(node *exp.Expression) bool {
		if node.Is(kinds...) {
			out = append(out, node)
		}
		return true
	})
	return out
}

// FindInScope mirrors scope.find_in_scope: the first node in this scope
// matching at least one of the given kinds, or nil.
func FindInScope(expression *exp.Expression, kinds ...exp.Kind) *exp.Expression {
	var found *exp.Expression
	walkInScope(expression, nil, func(node *exp.Expression) bool {
		if node.Is(kinds...) {
			found = node
			return false
		}
		return true
	})
	return found
}

// getSourceAlias mirrors scope._get_source_alias.
func getSourceAlias(expression *exp.Expression) string {
	aliasArg := expression.GetExpr("alias")
	aliasName := expression.Alias()

	if aliasName == "" && aliasArg.Is(exp.TableAlias) {
		if columns := exp.ExprList(aliasArg.GetList("columns")); len(columns) == 1 {
			aliasName = columns[0].Name()
		}
	}

	return aliasName
}

// ---------------------------------------------------------------------------
// Local ports of the exp/helper utilities scope.py relies on.
// ---------------------------------------------------------------------------

// truthy mirrors Python truthiness for raw arg values.
func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case []any:
		return len(x) > 0
	case *exp.Expression:
		return x != nil
	case int:
		return x != 0
	case int64:
		return x != 0
	case float64:
		return x != 0
	}
	return true
}

func copySources(m *SourceMap) *SourceMap {
	if m == nil {
		return nil
	}
	return m.Copy()
}

// findNewName mirrors helper.find_new_name.
func findNewName(taken *SourceMap, base string) string {
	if !taken.Has(base) {
		return base
	}
	i := 2
	name := fmt.Sprintf("%s_%d", base, i)
	for taken.Has(name) {
		i++
		name = fmt.Sprintf("%s_%d", base, i)
	}
	return name
}

// unnestNode mirrors the polymorphic Expr.unnest: Subquery unwraps nested
// subqueries; everything else unwraps parentheses.
func unnestNode(e *exp.Expression) *exp.Expression {
	if e.Is(exp.Subquery) {
		for e.Is(exp.Subquery) {
			e = e.This()
		}
		return e
	}
	return e.Unnest()
}

// aliasColumnNames mirrors DerivedTable.alias_column_names.
func aliasColumnNames(e *exp.Expression) []string {
	tableAlias := e.GetExpr("alias")
	if tableAlias == nil {
		return nil
	}
	var names []string
	for _, c := range exp.ExprList(tableAlias.GetList("columns")) {
		names = append(names, c.Name())
	}
	return names
}

// isSemiOrAntiJoin mirrors Join.is_semi_or_anti_join.
func isSemiOrAntiJoin(join *exp.Expression) bool {
	kind := strings.ToUpper(join.Text("kind"))
	return kind == "SEMI" || kind == "ANTI"
}

// isStarNode mirrors Expr.is_star including the Dot override.
func isStarNode(e *exp.Expression) bool {
	if e == nil {
		return false
	}
	if e.Is(exp.Dot) {
		return isStarNode(e.Expr())
	}
	return e.IsStar()
}

// exprName mirrors Expr.name including the overrides scope analysis can hit.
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
	case e.Is(exp.From):
		return exprName(e.This())
	case e.Kind().IsCast():
		// Cast.name returns this.name
		return exprName(e.This())
	case e.Is(exp.Placeholder):
		if s := e.Text("this"); s != "" {
			return s
		}
		return "?"
	}
	return e.Text("this")
}

// aliasOrName mirrors Expr.alias_or_name (From/Join delegate to this).
func aliasOrName(e *exp.Expression) string {
	if e.Is(exp.From, exp.Join) {
		return aliasOrName(e.This())
	}
	if alias := e.Alias(); alias != "" {
		return alias
	}
	return exprName(e)
}

// outputName mirrors Expr.output_name for the node types that can appear as
// projections.
func outputName(e *exp.Expression) string {
	switch {
	case e == nil:
		return ""
	case e.Is(exp.Alias):
		return e.Alias()
	case e.Is(exp.Subquery):
		return e.Alias()
	case e.Is(exp.Paren):
		return exprName(e.This())
	case e.Is(exp.Bracket):
		if exprs := e.Expressions(); len(exprs) == 1 {
			return outputName(exprs[0])
		}
		return ""
	case e.Is(exp.JSONPath):
		// JSONPath.output_name: the last segment's key when it is a string.
		if exprs := e.Expressions(); len(exprs) > 0 {
			if s, ok := exprs[len(exprs)-1].Get("this").(string); ok {
				return s
			}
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

// exprSelects mirrors the Selectable.selects property family.
func exprSelects(e *exp.Expression) []*exp.Expression {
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
		return exprSelects(x)
	case e.Is(exp.UDTF):
		if alias := e.GetExpr("alias"); alias != nil {
			return exp.ExprList(alias.GetList("columns"))
		}
		return nil
	case e.Is(exp.Table):
		return nil
	case e.Is(exp.Subquery), e.Is(exp.CTE), e.Is(exp.DerivedTable):
		// DerivedTable.selects: this.selects if this is a Query else [].
		if this := e.This(); this.Is(exp.Query) {
			return exprSelects(this)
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
		for _, s := range exprSelects(x) {
			out = append(out, outputName(s))
		}
		return out
	case e.Is(exp.Table):
		return nil
	}
	var out []string
	for _, s := range exprSelects(e) {
		out = append(out, outputName(s))
	}
	return out
}
