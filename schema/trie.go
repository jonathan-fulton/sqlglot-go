package schema

import (
	"sort"

	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// partsTrie mirrors Python sqlglot/trie.py over sequences of table-path
// parts. tokens.Trie is the same structure specialized to runes for keyword
// matching; this variant is keyed by whole parts and reuses the
// tokens.TrieResult constants.
type partsTrie struct {
	children map[string]*partsTrie
	isWord   bool
}

// newPartsTrie mirrors new_trie(keywords).
func newPartsTrie(keys [][]string) *partsTrie {
	root := &partsTrie{}
	root.add(keys)
	return root
}

// add mirrors new_trie(keywords, trie): it inserts keys into an existing
// trie.
func (t *partsTrie) add(keys [][]string) {
	for _, key := range keys {
		current := t
		for _, part := range key {
			if current.children == nil {
				current.children = map[string]*partsTrie{}
			}
			next := current.children[part]
			if next == nil {
				next = &partsTrie{}
				current.children[part] = next
			}
			current = next
		}
		current.isWord = true
	}
}

// in mirrors in_trie.
func (t *partsTrie) in(key []string) (tokens.TrieResult, *partsTrie) {
	if len(key) == 0 {
		return tokens.TrieFailed, t
	}
	current := t
	for _, part := range key {
		next := current.children[part]
		if next == nil {
			return tokens.TrieFailed, current
		}
		current = next
	}
	if current.isWord {
		return tokens.TrieExists, current
	}
	return tokens.TriePrefix, current
}

// flatten enumerates the remaining part-paths below t. Python reuses
// flatten_schema over the nested-dict trie representation for this; here the
// complete words below the node are enumerated (identical for the
// uniform-depth tries that schemas build), in sorted order for determinism.
func (t *partsTrie) flatten() [][]string {
	var out [][]string
	var parts []string
	var walk func(node *partsTrie)
	walk = func(node *partsTrie) {
		if node.isWord {
			out = append(out, append([]string(nil), parts...))
		}
		keys := make([]string, 0, len(node.children))
		for k := range node.children {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			parts = append(parts, k)
			walk(node.children[k])
			parts = parts[:len(parts)-1]
		}
	}
	walk(t)
	return out
}
