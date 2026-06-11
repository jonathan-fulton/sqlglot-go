package exp

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Hasher ports Python Expression.__hash__/__eq__: a structural hash over
// (class key, sorted args), with None/False args skipped and strings
// lowercased (except for Identifier/Literal, whose raw args are hashed
// case-sensitively and skipped when falsy). Hash values are cached per node,
// mirroring Python's `_hash` slot; callers that mutate expressions must use a
// fresh Hasher.
type Hasher struct {
	cache map[*Expression]uint64
}

// NewHasher returns a Hasher with an empty cache.
func NewHasher() *Hasher { return &Hasher{cache: map[*Expression]uint64{}} }

const (
	fnvOffset uint64 = 14695981039346656037
	fnvPrime  uint64 = 1099511628211
)

func fnvMix(h uint64, data string) uint64 {
	for i := 0; i < len(data); i++ {
		h ^= uint64(data[i])
		h *= fnvPrime
	}
	// Separator byte so that concatenated fields can't collide.
	h ^= 0xff
	h *= fnvPrime
	return h
}

func fnvMixUint64(h uint64, v uint64) uint64 {
	for i := 0; i < 8; i++ {
		h ^= v & 0xff
		h *= fnvPrime
		v >>= 8
	}
	return h
}

// Hash returns the structural hash of e (0 for nil).
func (h *Hasher) Hash(e *Expression) uint64 {
	if e == nil {
		return 0
	}
	if v, ok := h.cache[e]; ok {
		return v
	}

	hash := fnvMix(fnvOffset, e.kind.Key())

	keys := append([]string(nil), e.argKeys...)
	sort.Strings(keys)

	// _hash_raw_args is set on Literal and Identifier in Python.
	if e.kind.Isa(Literal) || e.kind.Isa(Identifier) {
		for _, k := range keys {
			v := e.args[k]
			if pyTruthy(v) {
				hash = fnvMix(hash, k)
				hash = h.mixValue(hash, v, false)
			}
		}
	} else {
		for _, k := range keys {
			switch v := e.args[k].(type) {
			case []any:
				for _, x := range v {
					if x == nil || x == any(false) {
						hash = fnvMix(hash, k)
					} else {
						hash = fnvMix(hash, k)
						hash = h.mixValue(hash, x, true)
					}
				}
			case nil:
			case bool:
				if v {
					hash = fnvMix(hash, k)
					hash = h.mixValue(hash, v, true)
				}
			default:
				hash = fnvMix(hash, k)
				hash = h.mixValue(hash, v, true)
			}
		}
	}

	h.cache[e] = hash
	return hash
}

// mixValue folds one arg value into the hash. lower mirrors Python's
// `x.lower() if type(x) is str else x` in the non-raw-args branch.
func (h *Hasher) mixValue(hash uint64, v any, lower bool) uint64 {
	switch x := v.(type) {
	case *Expression:
		return fnvMixUint64(fnvMix(hash, "e"), h.Hash(x))
	case string:
		if lower {
			x = strings.ToLower(x)
		}
		return fnvMix(fnvMix(hash, "s"), x)
	case bool:
		// Only reachable with x == true (false is skipped by callers).
		return fnvMix(hash, "b")
	case DType:
		return fnvMix(fnvMix(hash, "d"), string(x))
	case json.Number:
		return fnvMix(fnvMix(hash, "n"), x.String())
	case int, int64, float64:
		return fnvMix(fnvMix(hash, "n"), fmt.Sprint(x))
	default:
		return fnvMix(fnvMix(hash, "?"), fmt.Sprint(x))
	}
}

// Equal ports Expression.__eq__: same type and equal structural hash.
func (h *Hasher) Equal(a, b *Expression) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil || a.kind != b.kind {
		return false
	}
	return h.Hash(a) == h.Hash(b)
}

// pyTruthy mirrors Python truthiness for raw arg values.
func pyTruthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case []any:
		return len(x) > 0
	case int:
		return x != 0
	case int64:
		return x != 0
	case float64:
		return x != 0
	case json.Number:
		return x.String() != "0" && x.String() != ""
	case *Expression:
		return x != nil
	}
	return true
}
