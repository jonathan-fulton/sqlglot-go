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

// tokenTypeNames maps TokenType to its Python TokenType name. Replaced by
// the generated table in Phase 2.
var tokenTypeNames []string

// String returns the Python TokenType name (e.g. "L_PAREN").
func (t TokenType) String() string {
	if int(t) >= 0 && int(t) < len(tokenTypeNames) {
		return tokenTypeNames[t]
	}
	return "UNKNOWN"
}
