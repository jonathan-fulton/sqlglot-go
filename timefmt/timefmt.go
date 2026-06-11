// Package timefmt ports sqlglot/time.py: translation of time format strings
// between dialects via longest-match tries.
package timefmt

import (
	"strings"
	"time"

	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// FormatTime converts a time format string using a mapping, mirroring
// Python's format_time. Returns "" when the input is empty (Python None).
func FormatTime(s string, mapping map[string]string) string {
	return FormatTimeTrie(s, mapping, nil)
}

// NewTrie builds a trie over the mapping keys (cacheable across calls).
func NewTrie(mapping map[string]string) *tokens.Trie {
	keys := make([]string, 0, len(mapping))
	for k := range mapping {
		keys = append(keys, k)
	}
	return tokens.NewTrie(keys)
}

// FormatTimeTrie is FormatTime with a pre-built trie.
func FormatTimeTrie(s string, mapping map[string]string, trie *tokens.Trie) string {
	if s == "" {
		return ""
	}
	if trie == nil {
		trie = NewTrie(mapping)
	}

	runes := []rune(s)
	start := 0
	end := 1
	size := len(runes)
	current := trie
	var chunks []string
	sym := ""
	hasSym := false

	for end <= size {
		chars := string(runes[start:end])
		last := runes[end-1]

		var result tokens.TrieResult
		if next := current.Get(last); next == nil {
			result = tokens.TrieFailed
		} else {
			current = next
			if next.IsWord() {
				result = tokens.TrieExists
			} else {
				result = tokens.TriePrefix
			}
		}

		if result == tokens.TrieFailed {
			if hasSym {
				end--
				chars = sym
				sym = ""
				hasSym = false
			} else {
				chars = string(runes[start : start+1])
				end = start + 1
			}
			start += len([]rune(chars))
			chunks = append(chunks, chars)
			current = trie
		} else if result == tokens.TrieExists {
			sym = chars
			hasSym = true
		}

		end++

		if result != tokens.TrieFailed && end > size {
			chunks = append(chunks, chars)
		}
	}

	var out strings.Builder
	for _, chunk := range chunks {
		if mapped, ok := mapping[chunk]; ok {
			out.WriteString(mapped)
		} else {
			out.WriteString(chunk)
		}
	}
	return out.String()
}

// SubsecondPrecision mirrors time.subsecond_precision: 0, 3, or 6 for an
// ISO-8601 timestamp literal.
func SubsecondPrecision(timestampLiteral string) int {
	layouts := []string{
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02T15:04:05.999999999Z07:00",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02T15:04:05.999999999",
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		parsed, err := time.Parse(layout, timestampLiteral)
		if err != nil {
			continue
		}
		micro := parsed.Nanosecond() / 1000
		digits := len(strings.TrimRight(intToString(micro), "0"))
		if micro == 0 {
			digits = 0
		}
		switch {
		case digits > 3:
			return 6
		case digits > 0:
			return 3
		}
		return 0
	}
	return 0
}

func intToString(i int) string {
	if i == 0 {
		return "0"
	}
	var digits []byte
	for i > 0 {
		digits = append([]byte{byte('0' + i%10)}, digits...)
		i /= 10
	}
	return string(digits)
}
