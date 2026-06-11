package schema

import "sort"

// Mapping is an insertion-ordered map[string]any, standing in for Python's
// (insertion-ordered) dicts that schema.py builds its nested mappings out
// of. Inner levels hold nested *Mapping values; leaves hold column types
// (a type string or a *exp.Expression DataType) — or, for visibility
// mappings, []string column sets.
type Mapping struct {
	keys []string
	vals map[string]any
}

// NewMapping returns an empty ordered mapping.
func NewMapping() *Mapping {
	return &Mapping{vals: map[string]any{}}
}

// Len returns the number of keys (0 for a nil mapping).
func (m *Mapping) Len() int {
	if m == nil {
		return 0
	}
	return len(m.keys)
}

// Keys returns a copy of the keys in insertion order.
func (m *Mapping) Keys() []string {
	if m == nil {
		return nil
	}
	return append([]string(nil), m.keys...)
}

// Get returns the value for key and whether it is present.
func (m *Mapping) Get(key string) (any, bool) {
	if m == nil {
		return nil, false
	}
	v, ok := m.vals[key]
	return v, ok
}

// Set inserts or updates key; new keys are appended in insertion order.
func (m *Mapping) Set(key string, value any) {
	if _, ok := m.vals[key]; !ok {
		m.keys = append(m.keys, key)
	}
	m.vals[key] = value
}

// first mirrors helper.first over the mapping's values (the first inserted
// value); it must not be called on an empty mapping.
func (m *Mapping) first() any {
	return m.vals[m.keys[0]]
}

// Copy returns a shallow copy, mirroring Python's dict.copy().
func (m *Mapping) Copy() *Mapping {
	c := NewMapping()
	if m == nil {
		return c
	}
	for _, k := range m.keys {
		c.Set(k, m.vals[k])
	}
	return c
}

// FromMap converts a nested map[string]any into a *Mapping. Go maps do not
// preserve insertion order, so keys are sorted lexicographically for
// determinism; build a *Mapping directly (NewMapping + Set) to control
// ordering, e.g. column order. Nested map[string]any values are converted
// recursively; *Mapping values are kept as-is; other values (type strings,
// *exp.Expression data types, []string visibility sets, nil) pass through.
func FromMap(m map[string]any) *Mapping {
	out := NewMapping()
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		out.Set(k, fromAny(m[k]))
	}
	return out
}

func fromAny(v any) any {
	switch x := v.(type) {
	case map[string]any:
		return FromMap(x)
	default:
		return x
	}
}
