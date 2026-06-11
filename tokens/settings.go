package tokens

import "strings"

// FormatString describes a prefixed string literal form (bit/hex/byte/raw/
// heredoc/unicode/national): its end delimiter and resulting token type.
type FormatString struct {
	End  string
	Type TokenType
}

// Settings holds the fully-resolved tokenizer configuration for one dialect,
// mirroring the arguments of Python TokenizerCore.__init__. Instances are
// produced by generated code (see settings_gen.go) or built by hand in tests.
type Settings struct {
	SingleTokens                     map[rune]TokenType
	Keywords                         map[string]TokenType
	Quotes                           map[string]string
	FormatStrings                    map[string]FormatString
	Identifiers                      map[rune]string
	Comments                         map[string]string // "" end = single-line comment
	StringEscapes                    map[rune]bool
	StringEscapesList                []string // Python STRING_ESCAPES list order
	ByteStringEscapes                map[rune]bool
	IdentifierEscapes                map[rune]bool
	EscapeFollowChars                map[rune]bool
	Commands                         map[TokenType]bool
	CommandPrefixTokens              map[TokenType]bool
	NestedComments                   bool
	HintStart                        string
	TokensPrecedingHint              map[TokenType]bool
	HasBitStrings                    bool
	HasHexStrings                    bool
	NumericLiterals                  map[string]string
	VarSingleTokens                  map[rune]bool
	StringEscapesAllowedInRawStrings bool
	HeredocTagIsIdentifier           bool
	HeredocStringAlternative         TokenType
	NumbersCanBeUnderscoreSeparated  bool
	NumbersCanHaveDecimals           bool
	IdentifiersCanStartWithDigit     bool
	UnescapedSequences               map[string]string

	keywordTrie *Trie
}

// CloneWithKeywords returns a copy of s with extra keywords merged in (the
// keyword trie is rebuilt lazily on the clone).
func (s *Settings) CloneWithKeywords(extra map[string]TokenType) *Settings {
	clone := *s
	clone.keywordTrie = nil
	keywords := make(map[string]TokenType, len(s.Keywords)+len(extra))
	for k, v := range s.Keywords {
		keywords[k] = v
	}
	for k, v := range extra {
		keywords[k] = v
	}
	clone.Keywords = keywords
	return &clone
}

// KeywordTrie lazily builds the trie over keys that contain a space or any
// single-token character, mirroring _TokenizerBase.__init_subclass__.
func (s *Settings) KeywordTrie() *Trie {
	if s.keywordTrie == nil {
		var keys []string
		add := func(key string) {
			if strings.ContainsRune(key, ' ') {
				keys = append(keys, strings.ToUpper(key))
				return
			}
			for _, ch := range key {
				if _, ok := s.SingleTokens[ch]; ok {
					keys = append(keys, strings.ToUpper(key))
					return
				}
			}
		}
		for key := range s.Keywords {
			add(key)
		}
		for key := range s.Comments {
			add(key)
		}
		for key := range s.Quotes {
			add(key)
		}
		for key := range s.FormatStrings {
			add(key)
		}
		s.keywordTrie = NewTrie(keys)
	}
	return s.keywordTrie
}
