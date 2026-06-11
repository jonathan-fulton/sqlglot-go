package tokens

// Trie is a keyword trie keyed by runes, mirroring Python sqlglot/trie.py
// (which represents tries as nested dicts with a 0 sentinel for word ends).
type Trie struct {
	children map[rune]*Trie
	isWord   bool
}

// TrieResult is the outcome of a trie lookup.
type TrieResult int

const (
	TrieFailed TrieResult = iota + 1
	TriePrefix
	TrieExists
)

// NewTrie creates a trie out of a collection of keywords.
func NewTrie(keywords []string) *Trie {
	root := &Trie{}
	for _, key := range keywords {
		current := root
		for _, ch := range key {
			if current.children == nil {
				current.children = map[rune]*Trie{}
			}
			next := current.children[ch]
			if next == nil {
				next = &Trie{}
				current.children[ch] = next
			}
			current = next
		}
		current.isWord = true
	}
	return root
}

// Get returns the child trie for ch, or nil.
func (t *Trie) Get(ch rune) *Trie {
	return t.children[ch]
}

// IsWord reports whether a keyword ends at this node.
func (t *Trie) IsWord() bool { return t.isWord }

// In checks whether key is in the trie, mirroring Python in_trie.
func (t *Trie) In(key string) (TrieResult, *Trie) {
	if key == "" {
		return TrieFailed, t
	}
	current := t
	for _, ch := range key {
		next := current.children[ch]
		if next == nil {
			return TrieFailed, current
		}
		current = next
	}
	if current.isWord {
		return TrieExists, current
	}
	return TriePrefix, current
}
