// Package schema ports Python sqlglot's schema.py: the database schema
// abstractions (tables, columns, types) used by the optimizer and lineage
// analysis.
package schema

import (
	"fmt"
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/dialect"
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/parser"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// SchemaError mirrors Python sqlglot.errors.SchemaError.
type SchemaError struct{ Message string }

func (e *SchemaError) Error() string { return e.Message }

func schemaErrorf(format string, args ...any) *SchemaError {
	return &SchemaError{Message: fmt.Sprintf(format, args...)}
}

// tablePartsArgs mirrors exp.TABLE_PARTS.
var tablePartsArgs = []string{"this", "db", "catalog"}

// Bool returns a *bool, for the optional normalize parameters that mirror
// Python's `normalize: bool | None = None`.
func Bool(b bool) *bool { return &b }

// Schema mirrors the Python Schema ABC. Table and column arguments accept a
// SQL string or an *exp.Expression (Table / Column respectively);
// dialectName "" means "use the schema's dialect" (Python's dialect=None);
// normalize nil means "use the schema's normalize setting" (Python's
// normalize=None).
type Schema interface {
	// DialectName returns the schema's dialect name ("" = base dialect).
	DialectName() string
	// AddTable registers or updates a table. The added table must have the
	// necessary number of qualifiers in its path to match the schema's
	// nesting level (unless matchDepth is false). columnMapping accepts the
	// EnsureColumnMapping forms.
	AddTable(table any, columnMapping any, dialectName string, normalize *bool, matchDepth bool) error
	// ColumnNames returns the column names for a table.
	ColumnNames(table any, onlyVisible bool, dialectName string, normalize *bool) ([]string, error)
	// GetColumnType returns the exp.DataType type of a column in the schema
	// (UNKNOWN when the column is not found).
	GetColumnType(table any, column any, dialectName string, normalize *bool) (*exp.Expression, error)
	// HasColumn reports whether column appears in table's schema.
	HasColumn(table any, column any, dialectName string, normalize *bool) (bool, error)
	// GetUDFType returns the return type of a UDF (UNKNOWN if not found).
	GetUDFType(udf any, dialectName string, normalize *bool) (*exp.Expression, error)
	// SupportedTableArgs returns the table args supported by this schema,
	// e.g. ["this", "db", "catalog"].
	SupportedTableArgs() ([]string, error)
	// Empty reports whether the schema is empty.
	Empty() bool
}

var _ Schema = (*MappingSchema)(nil)

// AbstractMappingSchema ports schema.AbstractMappingSchema: a trie-backed
// nested mapping supporting partially-qualified table lookups.
type AbstractMappingSchema struct {
	Mapping     *Mapping
	UDFMapping  *Mapping
	mappingTrie *partsTrie
	udfTrie     *partsTrie

	supportedTableArgs []string

	// depthFn / udfDepthFn stand in for Python's virtual self.depth() /
	// self.udf_depth(): MappingSchema overrides depth() (to exclude the
	// column level) and the base-class logic must observe the override.
	depthFn    func() int
	udfDepthFn func() int
}

// NewAbstractMappingSchema mirrors AbstractMappingSchema.__init__.
func NewAbstractMappingSchema(mapping, udfMapping *Mapping) *AbstractMappingSchema {
	s := &AbstractMappingSchema{}
	s.init(mapping, udfMapping, nil, nil)
	return s
}

func (s *AbstractMappingSchema) init(mapping, udfMapping *Mapping, depthFn, udfDepthFn func() int) {
	if mapping == nil {
		mapping = NewMapping()
	}
	if udfMapping == nil {
		udfMapping = NewMapping()
	}
	s.Mapping = mapping
	s.UDFMapping = udfMapping
	s.depthFn = depthFn
	if s.depthFn == nil {
		s.depthFn = s.baseDepth
	}
	s.udfDepthFn = udfDepthFn
	if s.udfDepthFn == nil {
		s.udfDepthFn = s.baseUDFDepth
	}
	s.mappingTrie = newPartsTrie(reverseAll(flattenSchema(s.Mapping, s.Depth(), nil)))
	s.udfTrie = newPartsTrie(reverseAll(flattenSchema(s.UDFMapping, s.UDFDepth(), nil)))
}

func reverseAll(keys [][]string) [][]string {
	out := make([][]string, len(keys))
	for i, key := range keys {
		out[i] = reverseStrings(key)
	}
	return out
}

// Empty reports whether the mapping is empty.
func (s *AbstractMappingSchema) Empty() bool { return s.Mapping.Len() == 0 }

// Depth mirrors self.depth() (virtual: MappingSchema overrides it).
func (s *AbstractMappingSchema) Depth() int { return s.depthFn() }

func (s *AbstractMappingSchema) baseDepth() int { return dictDepth(s.Mapping) }

// UDFDepth mirrors self.udf_depth().
func (s *AbstractMappingSchema) UDFDepth() int { return s.udfDepthFn() }

func (s *AbstractMappingSchema) baseUDFDepth() int { return dictDepth(s.UDFMapping) }

// SupportedTableArgs mirrors the supported_table_args property.
func (s *AbstractMappingSchema) SupportedTableArgs() ([]string, error) {
	if len(s.supportedTableArgs) == 0 && s.Mapping.Len() > 0 {
		depth := s.Depth()
		switch {
		case depth == 0:
		case depth >= 1 && depth <= 3:
			s.supportedTableArgs = tablePartsArgs[:depth]
		default:
			return nil, schemaErrorf("Invalid mapping shape. Depth: %d", depth)
		}
	}
	return s.supportedTableArgs, nil
}

// tablePartExprs mirrors exp.Table.parts: the catalog, db and this args in
// that order, flattening Dot chains.
func tablePartExprs(table *exp.Expression) []*exp.Expression {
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

// TableParts mirrors table_parts: part names in table-first order
// (table, db, catalog).
func (s *AbstractMappingSchema) TableParts(table *exp.Expression) []string {
	parts := tablePartExprs(table)
	out := make([]string, 0, len(parts))
	for i := len(parts) - 1; i >= 0; i-- {
		out = append(out, parts[i].Name())
	}
	return out
}

// UDFParts mirrors udf_parts: a.b.c(...) is represented as
// Dot(Dot(a, b), Anonymous(c, ...)).
func (s *AbstractMappingSchema) UDFParts(udf *exp.Expression) []string {
	parent := udf.Parent()
	var parts []string
	if parent.Is(exp.Dot) {
		for _, p := range parent.Flatten(true) {
			parts = append(parts, p.Name())
		}
	} else {
		parts = []string{udf.Name()}
	}
	out := reverseStrings(parts)
	if depth := s.UDFDepth(); len(out) > depth {
		out = out[:depth]
	}
	return out
}

// findInTrie mirrors _find_in_trie: it resolves (and possibly extends)
// parts against the trie, returning nil when the lookup fails and a
// SchemaError for ambiguous prefixes when raiseOnMissing is set.
func (s *AbstractMappingSchema) findInTrie(parts []string, trie *partsTrie, raiseOnMissing bool) ([]string, error) {
	value, node := trie.in(parts)

	if value == tokens.TrieFailed {
		return nil, nil
	}

	if value == tokens.TriePrefix {
		possibilities := node.flatten()

		if len(possibilities) == 1 {
			parts = append(parts, possibilities[0]...)
		} else {
			if raiseOnMissing {
				joined := make([]string, len(possibilities))
				for i, p := range possibilities {
					joined[i] = strings.Join(p, ".")
				}
				return nil, schemaErrorf("Ambiguous mapping for %s: %s.",
					strings.Join(parts, "."), strings.Join(joined, ", "))
			}
			return nil, nil
		}
	}

	return parts, nil
}

// Find mirrors AbstractMappingSchema.find: it returns the schema of a given
// table (typically a *Mapping of column name to type), or nil if not found.
func (s *AbstractMappingSchema) Find(table *exp.Expression, raiseOnMissing, ensureDataTypes bool) (any, error) {
	supported, err := s.SupportedTableArgs()
	if err != nil {
		return nil, err
	}
	parts := s.TableParts(table)
	if len(parts) > len(supported) {
		parts = parts[:len(supported)]
	}
	resolved, err := s.findInTrie(parts, s.mappingTrie, raiseOnMissing)
	if err != nil || resolved == nil {
		return nil, err
	}
	return s.NestedGet(resolved, nil, raiseOnMissing)
}

// FindUDF mirrors find_udf: it returns the return type of a given UDF
// expression, or nil if not found.
func (s *AbstractMappingSchema) FindUDF(udf *exp.Expression, raiseOnMissing bool) (any, error) {
	parts := s.UDFParts(udf)
	resolved, err := s.findInTrie(parts, s.udfTrie, raiseOnMissing)
	if err != nil || resolved == nil {
		return nil, err
	}
	return nestedGet(s.UDFMapping, zipSelfReversed(resolved), raiseOnMissing)
}

// NestedGet mirrors AbstractMappingSchema.nested_get (d nil = the mapping).
func (s *AbstractMappingSchema) NestedGet(parts []string, d *Mapping, raiseOnMissing bool) (any, error) {
	if d == nil {
		d = s.Mapping
	}
	supported, err := s.SupportedTableArgs()
	if err != nil {
		return nil, err
	}
	n := min(len(supported), len(parts))
	path := make([]pathPart, 0, n)
	for i := 0; i < n; i++ {
		path = append(path, pathPart{name: supported[i], key: parts[len(parts)-1-i]})
	}
	return nestedGet(d, path, raiseOnMissing)
}

type nameCacheKey struct {
	name      string
	dialect   string
	isTable   bool
	normalize bool
}

type findCacheKey struct {
	table           string
	ensureDataTypes bool
}

// MappingSchema ports schema.MappingSchema: a schema based on a nested
// mapping in one of the forms
//
//  1. {table: {col: type}}
//  2. {db: {table: {col: type}}}
//  3. {catalog: {db: {table: {col: type}}}}
//
// where type is a type string or an *exp.Expression DataType. Identifiers
// are normalized according to the dialect's resolution rules unless
// normalize is false.
type MappingSchema struct {
	AbstractMappingSchema

	Visible   *Mapping
	Normalize bool

	dialectName string
	flags       *dialect.Flags

	typeMappingCache    map[string]*exp.Expression
	normalizedNameCache map[nameCacheKey]string
	findCache           map[findCacheKey]any
	depth               int
}

// New builds a normalized MappingSchema from a nested map[string]any, the Go
// analogue of MappingSchema(schema_dict, dialect=dialectName). Go maps do
// not preserve key order, so keys are ingested in sorted order; pass a
// *Mapping to NewMappingSchema to control table/column ordering.
func New(mapping map[string]any, dialectName string) (*MappingSchema, error) {
	return NewMappingSchema(FromMap(mapping), nil, dialectName, true, nil)
}

// NewMappingSchema mirrors MappingSchema.__init__; schemaMapping, visible
// and udfMapping may be nil.
func NewMappingSchema(schemaMapping, visible *Mapping, dialectName string, normalize bool, udfMapping *Mapping) (*MappingSchema, error) {
	// The dialect spec may carry settings ("mysql, normalization_strategy =
	// lowercase"); keep the base name for parsing but apply the override to
	// the flags that drive normalization.
	baseDialect, flags := dialect.Resolve(dialectName)
	if flags == nil {
		return nil, fmt.Errorf("schema: unknown dialect %q", dialectName)
	}
	dialectName = baseDialect
	if schemaMapping == nil {
		schemaMapping = NewMapping()
	}
	if visible == nil {
		visible = NewMapping()
	}
	if udfMapping == nil {
		udfMapping = NewMapping()
	}

	s := &MappingSchema{
		Visible:             visible,
		Normalize:           normalize,
		dialectName:         dialectName,
		flags:               flags,
		typeMappingCache:    map[string]*exp.Expression{},
		normalizedNameCache: map[nameCacheKey]string{},
		findCache:           map[findCacheKey]any{},
	}

	if normalize {
		var err error
		if schemaMapping, err = s.normalizeMapping(schemaMapping); err != nil {
			return nil, err
		}
		if udfMapping, err = s.normalizeUDFs(udfMapping); err != nil {
			return nil, err
		}
	}

	s.AbstractMappingSchema.init(schemaMapping, udfMapping, s.mappingDepth, nil)
	return s, nil
}

// EnsureSchema mirrors schema.ensure_schema: a Schema passes through, while
// nil, a nested map[string]any or a *Mapping build a new MappingSchema.
func EnsureSchema(s any, dialectName string) (Schema, error) {
	switch v := s.(type) {
	case Schema:
		return v, nil
	case nil:
		return NewMappingSchema(nil, nil, dialectName, true, nil)
	case map[string]any:
		return New(v, dialectName)
	case *Mapping:
		return NewMappingSchema(v, nil, dialectName, true, nil)
	}
	return nil, fmt.Errorf("schema: cannot build a schema from %T", s)
}

// FromMappingSchema mirrors MappingSchema.from_mapping_schema.
func FromMappingSchema(ms *MappingSchema) (*MappingSchema, error) {
	return NewMappingSchema(ms.Mapping, ms.Visible, ms.dialectName, ms.Normalize, ms.UDFMapping)
}

// DialectName returns the schema's dialect name.
func (s *MappingSchema) DialectName() string { return s.dialectName }

// Copy mirrors MappingSchema.copy (without kwarg overrides): pass a non-nil
// schemaMapping to replace the mapping.
func (s *MappingSchema) Copy(schemaMapping *Mapping) (*MappingSchema, error) {
	if schemaMapping == nil {
		schemaMapping = s.Mapping.Copy()
	}
	return NewMappingSchema(schemaMapping, s.Visible.Copy(), s.dialectName, s.Normalize, s.UDFMapping.Copy())
}

// mappingDepth mirrors MappingSchema.depth: the columns themselves are a
// mapping, but they don't count towards the nesting depth.
func (s *MappingSchema) mappingDepth() int {
	if !s.Empty() && s.depth == 0 {
		s.depth = dictDepth(s.Mapping) - 1
	}
	return s.depth
}

// Find mirrors MappingSchema.find: it adds caching on top of the base
// lookup and, when ensureDataTypes is set, converts string types to their
// exp.DataType equivalents.
func (s *MappingSchema) Find(table *exp.Expression, raiseOnMissing, ensureDataTypes bool) (any, error) {
	key := findCacheKey{table: strings.Join(s.TableParts(table), "\x00"), ensureDataTypes: ensureDataTypes}
	if cached, ok := s.findCache[key]; ok {
		return cached, nil
	}

	found, err := s.AbstractMappingSchema.Find(table, raiseOnMissing, ensureDataTypes)
	if err != nil {
		return nil, err
	}
	if m, ok := found.(*Mapping); ok && ensureDataTypes {
		converted := NewMapping()
		for _, col := range m.keys {
			value := m.vals[col]
			if typeStr, isStr := value.(string); isStr {
				dtype, err := s.toDataType(typeStr, "")
				if err != nil {
					return nil, err
				}
				converted.Set(col, dtype)
			} else {
				converted.Set(col, value)
			}
		}
		found = converted
	}
	if found != nil {
		s.findCache[key] = found
	}
	return found, nil
}

// AddTable mirrors MappingSchema.add_table. Updates are only performed if a
// new column mapping is provided.
func (s *MappingSchema) AddTable(table any, columnMapping any, dialectName string, normalize *bool, matchDepth bool) error {
	normalizedTable, err := s.normalizeTable(table, dialectName, normalize)
	if err != nil {
		return err
	}

	if matchDepth && !s.Empty() && len(tablePartExprs(normalizedTable)) != s.Depth() {
		return schemaErrorf("Table %s must match the schema's nesting level: %d.",
			s.tableSQL(normalizedTable), s.Depth())
	}

	colMapping, err := EnsureColumnMapping(columnMapping)
	if err != nil {
		return err
	}
	normalizedColumnMapping := NewMapping()
	for _, key := range colMapping.keys {
		name, err := s.normalizeName(key, dialectName, false, normalize)
		if err != nil {
			return err
		}
		normalizedColumnMapping.Set(name, colMapping.vals[key])
	}

	found, err := s.Find(normalizedTable, false, false)
	if err != nil {
		return err
	}
	// Python: `if schema and not normalized_column_mapping` (empty dicts are
	// falsy).
	if truthy(found) && normalizedColumnMapping.Len() == 0 {
		return nil
	}

	parts := s.TableParts(normalizedTable)

	nestedSet(s.Mapping, reverseStrings(parts), normalizedColumnMapping)
	s.mappingTrie.add([][]string{parts})

	cacheTable := strings.Join(parts, "\x00")
	delete(s.findCache, findCacheKey{table: cacheTable, ensureDataTypes: true})
	delete(s.findCache, findCacheKey{table: cacheTable, ensureDataTypes: false})
	return nil
}

// truthy mirrors Python truthiness for find results.
func truthy(v any) bool {
	if m, ok := v.(*Mapping); ok {
		return m.Len() > 0
	}
	return v != nil
}

// ColumnNames mirrors MappingSchema.column_names.
func (s *MappingSchema) ColumnNames(table any, onlyVisible bool, dialectName string, normalize *bool) ([]string, error) {
	normalizedTable, err := s.normalizeTable(table, dialectName, normalize)
	if err != nil {
		return nil, err
	}

	found, err := s.Find(normalizedTable, true, false)
	if err != nil {
		return nil, err
	}
	m, ok := found.(*Mapping)
	if !ok || m == nil {
		return []string{}, nil
	}

	if !onlyVisible || s.Visible.Len() == 0 {
		return m.Keys(), nil
	}

	visibleAny, err := s.NestedGet(s.TableParts(normalizedTable), s.Visible, true)
	if err != nil {
		return nil, err
	}
	visible, _ := visibleAny.([]string)
	visibleSet := make(map[string]bool, len(visible))
	for _, col := range visible {
		visibleSet[col] = true
	}
	out := []string{}
	for _, col := range m.keys {
		if visibleSet[col] {
			out = append(out, col)
		}
	}
	return out, nil
}

// GetColumnType mirrors MappingSchema.get_column_type.
func (s *MappingSchema) GetColumnType(table any, column any, dialectName string, normalize *bool) (*exp.Expression, error) {
	normalizedTable, err := s.normalizeTable(table, dialectName, normalize)
	if err != nil {
		return nil, err
	}

	normalizedColumnName, err := s.normalizeName(columnNameArg(column), dialectName, false, normalize)
	if err != nil {
		return nil, err
	}

	found, err := s.Find(normalizedTable, false, false)
	if err != nil {
		return nil, err
	}
	if m, ok := found.(*Mapping); ok && m.Len() > 0 {
		columnType, _ := m.Get(normalizedColumnName)
		switch ct := columnType.(type) {
		case *exp.Expression:
			if ct.Is(exp.DataType) {
				return ct, nil
			}
		case string:
			return s.toDataType(ct, dialectName)
		}
	}

	return unknownType(), nil
}

// GetUDFType mirrors MappingSchema.get_udf_type.
func (s *MappingSchema) GetUDFType(udf any, dialectName string, normalize *bool) (*exp.Expression, error) {
	parts, err := s.normalizeUDF(udf, dialectName, normalize)
	if err != nil {
		return nil, err
	}
	resolved, err := s.findInTrie(parts, s.udfTrie, false)
	if err != nil {
		return nil, err
	}
	if resolved == nil {
		return unknownType(), nil
	}

	udfType, err := nestedGet(s.UDFMapping, zipSelfReversed(resolved), false)
	if err != nil {
		return nil, err
	}
	switch ut := udfType.(type) {
	case *exp.Expression:
		if ut.Is(exp.DataType) {
			return ut, nil
		}
	case string:
		return s.toDataType(ut, dialectName)
	}

	return unknownType(), nil
}

// HasColumn mirrors MappingSchema.has_column.
func (s *MappingSchema) HasColumn(table any, column any, dialectName string, normalize *bool) (bool, error) {
	normalizedTable, err := s.normalizeTable(table, dialectName, normalize)
	if err != nil {
		return false, err
	}

	normalizedColumnName, err := s.normalizeName(columnNameArg(column), dialectName, false, normalize)
	if err != nil {
		return false, err
	}

	found, err := s.Find(normalizedTable, false, false)
	if err != nil {
		return false, err
	}
	if m, ok := found.(*Mapping); ok && m.Len() > 0 {
		_, has := m.Get(normalizedColumnName)
		return has, nil
	}
	return false, nil
}

// columnNameArg mirrors `column if isinstance(column, str) else column.this`.
func columnNameArg(column any) any {
	if c, ok := column.(*exp.Expression); ok {
		return c.This()
	}
	return column
}

// unknownType mirrors exp.DType.UNKNOWN.into_expr().
func unknownType() *exp.Expression {
	return exp.New(exp.DataType, "this", exp.DTypeUNKNOWN)
}

// normalizeMapping mirrors MappingSchema._normalize: it normalizes all
// identifiers in the schema and validates its shape.
func (s *MappingSchema) normalizeMapping(schemaMapping *Mapping) (*Mapping, error) {
	const errFormat = "Table %s must match the schema's nesting level: %d."

	normalized := NewMapping()
	flattened := flattenSchemaDefault(schemaMapping)

	for _, keys := range flattened {
		columnsAny, err := nestedGet(schemaMapping, zipSelf(keys), true)
		if err != nil {
			return nil, err
		}

		columns, ok := columnsAny.(*Mapping)
		if !ok {
			return nil, schemaErrorf(errFormat, strings.Join(keys[:len(keys)-1], "."), len(flattened[0]))
		}
		if columns.Len() == 0 {
			return nil, schemaErrorf("Table %s must have at least one column", strings.Join(keys[:len(keys)-1], "."))
		}
		if _, isMap := columns.first().(*Mapping); isMap {
			deeper := flattenSchemaDefault(columns)[0]
			return nil, schemaErrorf(errFormat,
				strings.Join(append(appendCopy(keys[:len(keys)-1], keys[len(keys)-1]), deeper...), "."),
				len(flattened[0]))
		}

		normalizedKeys := make([]string, len(keys))
		for i, key := range keys {
			if normalizedKeys[i], err = s.normalizeName(key, "", true, nil); err != nil {
				return nil, err
			}
		}
		for _, columnName := range columns.keys {
			normalizedColumn, err := s.normalizeName(columnName, "", false, nil)
			if err != nil {
				return nil, err
			}
			nestedSet(normalized, appendCopy(normalizedKeys, normalizedColumn), columns.vals[columnName])
		}
	}

	return normalized, nil
}

// normalizeUDFs mirrors MappingSchema._normalize_udfs.
func (s *MappingSchema) normalizeUDFs(udfs *Mapping) (*Mapping, error) {
	normalized := NewMapping()

	for _, keys := range flattenSchema(udfs, dictDepth(udfs), nil) {
		udfType, err := nestedGet(udfs, zipSelf(keys), true)
		if err != nil {
			return nil, err
		}
		normalizedKeys := make([]string, len(keys))
		for i, key := range keys {
			if normalizedKeys[i], err = s.normalizeName(key, "", true, nil); err != nil {
				return nil, err
			}
		}
		nestedSet(normalized, normalizedKeys, udfType)
	}

	return normalized, nil
}

// normalizeUDF mirrors MappingSchema._normalize_udf: it extracts and
// normalizes UDF parts for lookup; udf is a string like "db.my_func()" or an
// exp.Anonymous expression.
func (s *MappingSchema) normalizeUDF(udf any, dialectName string, normalize *bool) ([]string, error) {
	if dialectName == "" {
		dialectName = s.dialectName
	}
	norm := s.Normalize
	if normalize != nil {
		norm = *normalize
	}

	udfExpr, ok := udf.(*exp.Expression)
	if !ok {
		udfStr, isStr := udf.(string)
		if !isStr {
			return nil, fmt.Errorf("schema: udf must be a string or expression, got %T", udf)
		}
		parsed, err := schemaParseOne(udfStr, dialectName)
		if err != nil {
			return nil, err
		}
		if parsed.Is(exp.Anonymous) {
			udfExpr = parsed
		} else if parsed.Is(exp.Dot) && parsed.Expr().Is(exp.Anonymous) {
			udfExpr = parsed.Expr()
		} else {
			return nil, schemaErrorf("Unable to parse UDF from: %q", udfStr)
		}
	}
	parts := s.UDFParts(udfExpr)

	if norm {
		for i, part := range parts {
			normalizedPart, err := s.normalizeName(part, dialectName, true, nil)
			if err != nil {
				return nil, err
			}
			parts[i] = normalizedPart
		}
	}

	return parts, nil
}

// normalizeTable mirrors MappingSchema._normalize_table. Unlike Python, the
// normalized-table cache is omitted (Python keys it by expression hash; the
// remaining caches cover the hot paths).
func (s *MappingSchema) normalizeTable(table any, dialectName string, normalize *bool) (*exp.Expression, error) {
	if dialectName == "" {
		dialectName = s.dialectName
	}
	norm := s.Normalize
	if normalize != nil {
		norm = *normalize
	}

	var normalizedTable *exp.Expression
	switch t := table.(type) {
	case string:
		parsed, err := parser.ParseTable(t, dialectName)
		if err != nil {
			return nil, err
		}
		normalizedTable = parsed
	case *exp.Expression:
		if !t.Is(exp.Table) {
			return nil, fmt.Errorf("schema: expected a Table expression, got %s", t.Kind())
		}
		normalizedTable = t
		if norm {
			// maybe_parse(table, into=exp.Table, copy=normalize)
			normalizedTable = t.Copy()
		}
	default:
		return nil, fmt.Errorf("schema: table must be a string or expression, got %T", table)
	}

	if norm {
		for _, part := range tablePartExprs(normalizedTable) {
			if part.Is(exp.Identifier) {
				normalizedPart, err := NormalizeName(part, dialectName, true, norm)
				if err != nil {
					return nil, err
				}
				part.Replace(normalizedPart)
			}
		}
	}

	return normalizedTable, nil
}

// normalizeName mirrors MappingSchema._normalize_name; name is a string or
// an exp.Identifier.
func (s *MappingSchema) normalizeName(name any, dialectName string, isTable bool, normalize *bool) (string, error) {
	norm := s.Normalize
	if normalize != nil {
		norm = *normalize
	}
	if dialectName == "" {
		dialectName = s.dialectName
	}

	var nameStr string
	switch v := name.(type) {
	case string:
		nameStr = v
	case *exp.Expression:
		nameStr = v.Name()
	}
	key := nameCacheKey{name: nameStr, dialect: dialectName, isTable: isTable, normalize: norm}
	if cached, ok := s.normalizedNameCache[key]; ok {
		return cached, nil
	}

	ident, err := NormalizeName(name, dialectName, isTable, norm)
	if err != nil {
		return "", err
	}
	result := ident.Name()

	s.normalizedNameCache[key] = result
	return result, nil
}

// toDataType mirrors MappingSchema._to_data_type: it converts a type string
// to the corresponding exp.DataType expression, normalizing any identifiers
// nested inside it (e.g. STRUCT field names).
func (s *MappingSchema) toDataType(schemaType, dialectName string) (*exp.Expression, error) {
	if cached, ok := s.typeMappingCache[schemaType]; ok {
		return cached, nil
	}

	flags := s.flags
	if dialectName == "" {
		dialectName = s.dialectName
	} else if dialectName, flags = dialect.Resolve(dialectName); flags == nil {
		return nil, schemaErrorf("Failed to build type '%s' in dialect %s.", schemaType, dialectName)
	}

	expression, err := parser.ParseDataType(schemaType, dialectName)
	if err != nil {
		return nil, schemaErrorf("Failed to build type '%s' in dialect %s.", schemaType, dialectName)
	}
	expression = expression.Transform(func(n *exp.Expression) *exp.Expression {
		return normalizeIdentifier(n, flags)
	}, false)

	s.typeMappingCache[schemaType] = expression
	return expression, nil
}

// RenderTableSQL is wired by the top-level sqlglot package to the generator
// (schema cannot import generator without a cycle); it renders tables for
// error messages (Python: table.sql(dialect=...)).
var RenderTableSQL func(dialectName string, table *exp.Expression) (string, error)

// tableSQL renders a table for error messages (table.sql(dialect=...)).
func (s *MappingSchema) tableSQL(table *exp.Expression) string {
	if RenderTableSQL != nil {
		if sql, err := RenderTableSQL(s.dialectName, table); err == nil {
			return sql
		}
	}
	return strings.Join(reverseStrings(s.TableParts(table)), ".")
}

// schemaParseOne parses one statement directly via the parser (schema cannot
// import the root package without a cycle).
func schemaParseOne(sql, dialectName string) (*exp.Expression, error) {
	settings := tokens.SettingsFor(dialectName)
	if settings == nil {
		return nil, fmt.Errorf("schema: unknown dialect %q", dialectName)
	}
	toks, err := tokens.NewTokenizer(settings).Tokenize(sql)
	if err != nil {
		return nil, err
	}
	p, err := parser.New(dialectName)
	if err != nil {
		return nil, err
	}
	statements, err := p.Parse(toks, sql)
	if err != nil {
		return nil, err
	}
	if len(statements) == 0 || statements[0] == nil {
		return nil, fmt.Errorf("schema: no statement parsed from %q", sql)
	}
	return statements[0], nil
}
