package tokens

import "testing"

func TestTrie(t *testing.T) {
	trie := NewTrie([]string{"cat", "bla", "foo", "blab"})

	if result, _ := trie.In("bob"); result != TrieFailed {
		t.Errorf("bob: got %v, want TrieFailed", result)
	}
	if result, _ := trie.In("ca"); result != TriePrefix {
		t.Errorf("ca: got %v, want TriePrefix", result)
	}
	if result, _ := trie.In("cat"); result != TrieExists {
		t.Errorf("cat: got %v, want TrieExists", result)
	}
	if result, _ := trie.In("bla"); result != TrieExists {
		t.Errorf("bla: got %v, want TrieExists", result)
	}
	if result, _ := trie.In("blab"); result != TrieExists {
		t.Errorf("blab: got %v, want TrieExists", result)
	}
	if result, _ := trie.In(""); result != TrieFailed {
		t.Errorf("empty: got %v, want TrieFailed", result)
	}
}
