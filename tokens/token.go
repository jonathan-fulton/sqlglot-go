package tokens

// TokenType identifies the lexical class of a Token. The named constants are
// generated from Python TokenType (see tools/codegen).
type TokenType int16

// Token is a single lexed token, mirroring Python tokenizer_core.Token.
type Token struct {
	Type     TokenType
	Text     string
	Line     int
	Col      int
	Start    int
	End      int
	Comments []string
}

// String returns the Python TokenType name (e.g. "L_PAREN").
func (t TokenType) String() string {
	if name, ok := tokenTypeNames[t]; ok {
		return name
	}
	return "UNKNOWN"
}

// TokenTypeByName resolves a Python TokenType name; ok is false if unknown.
func TokenTypeByName(name string) (TokenType, bool) {
	tt, ok := tokenTypesByName[name]
	return tt, ok
}

// Sentinel is the "no token" sentinel, mirroring Python's SENTINEL_NONE.
var Sentinel = Token{Type: SENTINEL}

// Valid reports whether this is a real token (Python Token.__bool__).
func (t Token) Valid() bool { return t.Type != SENTINEL && t.Type != 0 }
