package schema

import (
	"fmt"
	"strings"
)

// dictDepth mirrors helper.dict_depth for *Mapping values: non-mappings have
// depth 0, an empty mapping has depth 1, and nesting is measured along the
// first value chain.
func dictDepth(d any) int {
	m, ok := d.(*Mapping)
	if !ok {
		return 0
	}
	if m.Len() == 0 {
		return 1
	}
	return 1 + dictDepth(m.first())
}

// flattenSchema mirrors schema.flatten_schema with an explicit depth.
func flattenSchema(schema *Mapping, depth int, keys []string) [][]string {
	if schema == nil {
		return nil
	}
	var tables [][]string
	for _, k := range schema.keys {
		v := schema.vals[k]
		sub, isMap := v.(*Mapping)
		if depth == 1 || !isMap {
			tables = append(tables, appendCopy(keys, k))
		} else if depth >= 2 {
			tables = append(tables, flattenSchema(sub, depth-1, appendCopy(keys, k))...)
		}
	}
	return tables
}

// flattenSchemaDefault mirrors flatten_schema(schema) with depth=None
// (dict_depth(schema) - 1).
func flattenSchemaDefault(schema *Mapping) [][]string {
	return flattenSchema(schema, dictDepth(schema)-1, nil)
}

func appendCopy(keys []string, k string) []string {
	out := make([]string, 0, len(keys)+1)
	out = append(out, keys...)
	return append(out, k)
}

// pathPart is a (name, key) tuple for nestedGet: key is looked up, name is
// used in the error message when key is missing.
type pathPart struct{ name, key string }

// zipSelf mirrors zip(keys, keys).
func zipSelf(keys []string) []pathPart {
	path := make([]pathPart, len(keys))
	for i, k := range keys {
		path[i] = pathPart{name: k, key: k}
	}
	return path
}

// zipSelfReversed mirrors zip(parts, reversed(parts)).
func zipSelfReversed(parts []string) []pathPart {
	path := make([]pathPart, len(parts))
	for i := range parts {
		path[i] = pathPart{name: parts[i], key: parts[len(parts)-1-i]}
	}
	return path
}

// nestedGet mirrors schema.nested_get: it walks the nested mapping along
// path, returning nil (or an error when raiseOnMissing) if a key is absent.
func nestedGet(d *Mapping, path []pathPart, raiseOnMissing bool) (any, error) {
	var result any = d
	for _, p := range path {
		m, _ := result.(*Mapping)
		value, ok := m.Get(p.key)
		if !ok || value == nil {
			if raiseOnMissing {
				name := p.name
				if name == "this" {
					name = "table"
				}
				return nil, fmt.Errorf("Unknown %s: %s", name, p.key)
			}
			return nil, nil
		}
		result = value
	}
	return result, nil
}

// nestedSet mirrors schema.nested_set: an in-place set on a nested mapping,
// creating intermediate mappings as needed.
func nestedSet(d *Mapping, keys []string, value any) *Mapping {
	if len(keys) == 0 {
		return d
	}
	if len(keys) == 1 {
		d.Set(keys[0], value)
		return d
	}
	subd := d
	for _, key := range keys[:len(keys)-1] {
		if v, ok := subd.Get(key); ok {
			if m, isMap := v.(*Mapping); isMap {
				subd = m
				continue
			}
		}
		m := NewMapping()
		subd.Set(key, m)
		subd = m
	}
	subd.Set(keys[len(keys)-1], value)
	return d
}

// reverseStrings returns a reversed copy of parts.
func reverseStrings(parts []string) []string {
	out := make([]string, 0, len(parts))
	for i := len(parts) - 1; i >= 0; i-- {
		out = append(out, parts[i])
	}
	return out
}

// EnsureColumnMapping mirrors schema.ensure_column_mapping. It accepts:
//   - nil: an empty mapping
//   - *Mapping: returned as-is (insertion order preserved)
//   - map[string]any / map[string]string: keys sorted lexicographically
//   - string: "col1: type1, col2: type2" (order preserved)
//   - []string: column names without types (order preserved)
func EnsureColumnMapping(mapping any) (*Mapping, error) {
	switch m := mapping.(type) {
	case nil:
		return NewMapping(), nil
	case *Mapping:
		if m == nil {
			return NewMapping(), nil
		}
		return m, nil
	case map[string]any:
		return FromMap(m), nil
	case map[string]string:
		converted := make(map[string]any, len(m))
		for k, v := range m {
			converted[k] = v
		}
		return FromMap(converted), nil
	case string:
		out := NewMapping()
		for _, nameType := range strings.Split(m, ",") {
			name, typ, ok := strings.Cut(nameType, ":")
			if !ok {
				return nil, fmt.Errorf("schema: invalid column mapping %q", m)
			}
			out.Set(strings.TrimSpace(name), strings.TrimSpace(typ))
		}
		return out, nil
	case []string:
		out := NewMapping()
		for _, col := range m {
			out.Set(strings.TrimSpace(col), nil)
		}
		return out, nil
	}
	return nil, fmt.Errorf("schema: invalid column mapping provided: %T", mapping)
}
