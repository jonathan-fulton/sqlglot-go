package tokens

import (
	"fmt"
	"strings"
	"unicode"
)

// TokenError is returned when tokenization fails, mirroring Python's
// sqlglot.errors.TokenError.
type TokenError struct {
	Message string
}

func (e *TokenError) Error() string { return e.Message }

// Tokenizer is a port of Python TokenizerCore: a character state machine that
// turns SQL text into tokens. It operates on runes so positions match
// Python's code-point indexing.
//
// Internally errors are raised as panics and recovered in Tokenize, mirroring
// Python's exception flow (tokenize wraps any failure in a TokenError).
type Tokenizer struct {
	settings *Settings
	trie     *Trie

	sql    []rune
	size   int
	tokens []Token

	start         int
	current       int
	line          int
	col           int
	comments      []string
	char          rune
	end           bool
	peek          rune
	prevTokenLine int
}

// NewTokenizer creates a tokenizer with the given settings.
func NewTokenizer(settings *Settings) *Tokenizer {
	return &Tokenizer{settings: settings, trie: settings.KeywordTrie()}
}

func (t *Tokenizer) reset() {
	t.sql = nil
	t.size = 0
	t.tokens = nil
	t.start = 0
	t.current = 0
	t.line = 1
	t.col = 0
	t.comments = nil
	t.char = 0
	t.end = false
	t.peek = 0
	t.prevTokenLine = -1
}

// Tokenize returns the tokens for sql. Like Python, any internal failure is
// reported as a TokenError with surrounding context.
func (t *Tokenizer) Tokenize(sql string) (tokens []Token, err error) {
	t.reset()
	t.sql = []rune(sql)
	t.size = len(t.sql)

	defer func() {
		if r := recover(); r != nil {
			start := max(t.current-50, 0)
			end := min(t.current+50, t.size-1)
			context := ""
			if start <= end && end < t.size {
				context = string(t.sql[start : end+1])
			}
			err = &TokenError{Message: fmt.Sprintf("Error tokenizing '%s': %v", context, r)}
		}
	}()

	t.scan(false)
	return t.tokens, nil
}

func isSpaceRune(r rune) bool { return r != 0 && unicode.IsSpace(r) }

// isAlnumRune mirrors Python str.isalnum for a single character.
func isAlnumRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsNumber(r)
}

func isDigitRune(r rune) bool { return r >= '0' && r <= '9' }

// upperRune mirrors Python's _CHAR_UPPER: uppercases a-z only.
func upperRune(r rune) rune {
	if r >= 'a' && r <= 'z' {
		return r - 32
	}
	return r
}

func (t *Tokenizer) scan(checkSemicolon bool) {
	identifiers := t.settings.Identifiers

	for t.size > 0 && !t.end {
		current := t.current

		// Skip spaces here rather than iteratively calling advance() for
		// performance reasons.
		for current < t.size {
			char := t.sql[current]
			if char == ' ' || char == '\t' {
				current++
			} else {
				break
			}
		}

		offset := 1
		if current > t.current {
			offset = current - t.current
		}

		t.start = current
		t.advance(offset, false)

		if !isSpaceRune(t.char) {
			if isDigitRune(t.char) {
				t.scanNumber()
			} else if endDelim, ok := identifiers[t.char]; ok {
				t.scanIdentifier(endDelim)
			} else {
				t.scanKeywords()
			}
		}

		if checkSemicolon && t.peek == ';' {
			break
		}
	}

	if len(t.tokens) > 0 && len(t.comments) > 0 {
		last := &t.tokens[len(t.tokens)-1]
		last.Comments = append(last.Comments, t.comments...)
		t.comments = nil
	}
}

func (t *Tokenizer) chars(size int) string {
	if size == 1 {
		return string(t.char)
	}
	start := t.current - 1
	end := start + size
	if end <= t.size {
		return string(t.sql[start:end])
	}
	return ""
}

func (t *Tokenizer) advance(i int, alnum bool) {
	char := t.char

	if char == '\n' || char == '\r' {
		// Ensures we don't count an extra line on a \r\n line break sequence.
		if !(char == '\r' && t.peek == '\n') {
			t.col = i
			t.line++
		}
	} else {
		t.col += i
	}

	t.current += i
	t.end = t.current >= t.size
	t.char = t.sql[t.current-1]
	if t.end {
		t.peek = 0
	} else {
		t.peek = t.sql[t.current]
	}

	if alnum && isAlnumRune(t.char) {
		col := t.col
		current := t.current
		end := t.end
		peek := t.peek

		for !end && isAlnumRune(peek) {
			col++
			current++
			end = current >= t.size
			if end {
				peek = 0
			} else {
				peek = t.sql[current]
			}
		}

		t.col = col
		t.current = current
		t.end = end
		t.peek = peek
		t.char = t.sql[current-1]
	}
}

func (t *Tokenizer) text() string {
	return string(t.sql[t.start:t.current])
}

func (t *Tokenizer) add(tokenType TokenType, text *string) {
	t.prevTokenLine = t.line

	if len(t.comments) > 0 && tokenType == SEMICOLON && len(t.tokens) > 0 {
		last := &t.tokens[len(t.tokens)-1]
		last.Comments = append(last.Comments, t.comments...)
		t.comments = nil
	}

	tokenText := ""
	if text == nil {
		tokenText = string(t.sql[t.start:t.current])
	} else {
		tokenText = *text
	}

	t.tokens = append(t.tokens, Token{
		Type:     tokenType,
		Text:     tokenText,
		Line:     t.line,
		Col:      t.col,
		Start:    t.start,
		End:      t.current - 1,
		Comments: t.comments,
	})
	t.comments = nil

	// If we have either a semicolon or a begin token before the command's
	// token, we'll parse whatever follows the command's token as a string.
	if t.settings.Commands[tokenType] && t.peek != ';' &&
		(len(t.tokens) == 1 || t.settings.CommandPrefixTokens[t.tokens[len(t.tokens)-2].Type]) {
		start := t.current
		count := len(t.tokens)
		t.scan(true)
		t.tokens = t.tokens[:count]
		cmdText := strings.TrimSpace(string(t.sql[start:t.current]))
		if cmdText != "" {
			t.add(STRING, &cmdText)
		}
	}
}

func (t *Tokenizer) scanKeywords() {
	singleTokens := t.settings.SingleTokens
	size := 0
	var word []rune
	hasWord := false
	chars := []rune{t.char}
	char := t.char
	prevSpace := false
	skip := false
	trie := t.trie
	_, singleToken := singleTokens[char]

	for len(chars) > 0 {
		if !skip {
			sub := trie.Get(upperRune(char))
			if sub == nil {
				break
			}
			trie = sub
			if trie.IsWord() {
				word = append(word[:0], chars...)
				hasWord = true
			}
		}

		end := t.current + size
		size++

		if end < t.size {
			char = t.sql[end]
			if !singleToken {
				_, singleToken = singleTokens[char]
			}
			isSpace := isSpaceRune(char)

			if !isSpace || !prevSpace {
				if isSpace {
					char = ' '
				}
				chars = append(chars, char)
				prevSpace = isSpace
				skip = false
			} else {
				skip = true
			}
		} else {
			char = 0
			break
		}
	}

	if hasWord {
		wordStr := string(word)
		if t.scanString(wordStr) {
			return
		}
		if t.scanComment(wordStr) {
			return
		}
		if prevSpace || singleToken || char == 0 {
			t.advance(size-1, false)
			wordStr = strings.ToUpper(wordStr)
			t.add(t.settings.Keywords[wordStr], &wordStr)
			return
		}
	}

	if tokenType, ok := singleTokens[t.char]; ok {
		text := string(t.char)
		t.add(tokenType, &text)
		return
	}

	t.scanVar()
}

func (t *Tokenizer) scanComment(commentStart string) bool {
	commentEnd, ok := t.settings.Comments[commentStart]
	if !ok {
		return false
	}

	commentStartLine := t.line
	commentStartSize := len([]rune(commentStart))

	if commentEnd != "" {
		// Skip the comment's start delimiter.
		t.advance(commentStartSize, false)

		commentCount := 1
		commentEndSize := len([]rune(commentEnd))
		nestedComments := t.settings.NestedComments

		for !t.end {
			if t.chars(commentEndSize) == commentEnd {
				commentCount--
				if commentCount == 0 {
					break
				}
			}

			t.advance(1, true)

			// Nested comments are allowed by some dialects, e.g. databricks,
			// duckdb, postgres.
			if nestedComments && !t.end && t.chars(commentEndSize) == commentStart {
				t.advance(commentStartSize, false)
				commentCount++
			}
		}

		// Mirrors Python's text[start : -end_size + 1], where an upper bound
		// of 0 (end size 1) yields an empty slice.
		text := []rune(t.text())
		stop := len(text) - commentEndSize + 1
		if commentEndSize == 1 {
			stop = 0
		}
		if stop < commentStartSize {
			stop = commentStartSize
		}
		t.comments = append(t.comments, string(text[commentStartSize:stop]))
		t.advance(commentEndSize-1, false)
	} else {
		for !t.end && t.peek != '\n' && t.peek != '\r' {
			t.advance(1, true)
		}
		text := []rune(t.text())
		t.comments = append(t.comments, string(text[commentStartSize:]))
	}

	if commentStart == t.settings.HintStart && len(t.tokens) > 0 &&
		t.settings.TokensPrecedingHint[t.tokens[len(t.tokens)-1].Type] {
		t.add(HINT, nil)
	}

	// Leading comment is attached to the succeeding token, whilst trailing
	// comment to the preceding. Multiple consecutive comments are preserved
	// by appending them to the current comments list.
	if commentStartLine == t.prevTokenLine {
		last := &t.tokens[len(t.tokens)-1]
		last.Comments = append(last.Comments, t.comments...)
		t.comments = nil
		t.prevTokenLine = t.line
	}

	return true
}

func (t *Tokenizer) scanNumber() {
	if t.char == '0' {
		peek := upperRune(t.peek)
		if peek == 'B' {
			if t.settings.HasBitStrings {
				t.scanBits()
			} else {
				t.add(NUMBER, nil)
			}
			return
		} else if peek == 'X' {
			if t.settings.HasHexStrings {
				t.scanHex()
			} else {
				t.add(NUMBER, nil)
			}
			return
		}
	}

	decimal := false
	scientific := 0

	isUnderscoreSeparated := false
	numberText := ""
	var numericLiteral []rune
	var numericType TokenType
	hasNumericType := false

	for {
		if isDigitRune(t.peek) {
			// Batch consecutive digits: scan ahead to find how many.
			end := t.current + 1
			for end < t.size && isDigitRune(t.sql[end]) {
				end++
			}
			t.advance(end-t.current, false)
		} else if t.peek == '.' && !decimal {
			if (len(t.tokens) > 0 && t.tokens[len(t.tokens)-1].Type == PARAMETER) ||
				!t.settings.NumbersCanHaveDecimals {
				break
			}
			decimal = true
			t.advance(1, false)
		} else if (t.peek == '-' || t.peek == '+') && scientific == 1 {
			// Only consume +/- if followed by a digit.
			if t.current+1 < t.size && isDigitRune(t.sql[t.current+1]) {
				scientific++
				t.advance(1, false)
			} else {
				break
			}
		} else if upperRune(t.peek) == 'E' && scientific == 0 {
			scientific++
			t.advance(1, false)
		} else if t.peek == '_' && t.settings.NumbersCanBeUnderscoreSeparated {
			isUnderscoreSeparated = true
			t.advance(1, false)
		} else if isIdentifierRune(t.peek) {
			numberText = t.text()

			for t.peek != 0 && !isSpaceRune(t.peek) {
				if _, single := t.settings.SingleTokens[t.peek]; single {
					break
				}
				numericLiteral = append(numericLiteral, t.peek)
				t.advance(1, false)
			}

			if lit, ok := t.settings.NumericLiterals[strings.ToUpper(string(numericLiteral))]; ok {
				if tokenType, ok := t.settings.Keywords[lit]; ok {
					numericType = tokenType
					hasNumericType = true
				}
			}

			if hasNumericType {
				break
			} else if t.settings.IdentifiersCanStartWithDigit {
				t.add(VAR, nil)
				return
			}

			t.advance(-len(numericLiteral), false)
			break
		} else {
			break
		}
	}

	if numberText == "" {
		numberText = string(t.sql[t.start:t.current])
	}

	// Normalize inputs such as 100_000 to 100000.
	if isUnderscoreSeparated {
		numberText = strings.ReplaceAll(numberText, "_", "")
	}

	t.add(NUMBER, &numberText)

	// Normalize inputs such as 123L to 123::BIGINT so that they're parsed as
	// casts.
	if hasNumericType {
		dcolon := "::"
		litText := string(numericLiteral)
		t.add(DCOLON, &dcolon)
		t.add(numericType, &litText)
	}
}

// isIdentifierRune mirrors Python single-char str.isidentifier.
func isIdentifierRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r)
}

// validInt mirrors Python int(value, base) acceptance: an optional 0b/0x
// prefix matching the base, then base digits with PEP 515 underscores.
func validInt(value string, base int, allowPrefix bool) bool {
	runes := []rune(value)
	if allowPrefix && len(runes) >= 2 && runes[0] == '0' {
		second := upperRune(runes[1])
		if (base == 2 && second == 'B') || (base == 16 && second == 'X') {
			runes = runes[2:]
			// PEP 515 allows one underscore right after the prefix.
			if len(runes) > 0 && runes[0] == '_' {
				runes = runes[1:]
			}
		}
	}
	if len(runes) == 0 {
		return false
	}
	prevUnderscore := true // leading underscore not allowed
	for _, r := range runes {
		if r == '_' {
			if prevUnderscore {
				return false
			}
			prevUnderscore = true
			continue
		}
		prevUnderscore = false
		var digit int
		switch {
		case r >= '0' && r <= '9':
			digit = int(r - '0')
		case r >= 'a' && r <= 'z':
			digit = int(r-'a') + 10
		case r >= 'A' && r <= 'Z':
			digit = int(r-'A') + 10
		default:
			return false
		}
		if digit >= base {
			return false
		}
	}
	return !prevUnderscore // trailing underscore not allowed
}

func (t *Tokenizer) scanBits() {
	t.advance(1, false)
	value := t.extractValue()
	// If value can't be converted to a binary, fall back to tokenizing it as
	// an identifier.
	if validInt(value, 2, true) {
		text := string([]rune(value)[2:]) // Drop the 0b
		t.add(BIT_STRING, &text)
	} else {
		t.add(IDENTIFIER, nil)
	}
}

func (t *Tokenizer) scanHex() {
	t.advance(1, false)
	value := t.extractValue()
	// If value can't be converted to a hex, fall back to tokenizing it as an
	// identifier.
	if validInt(value, 16, true) {
		text := string([]rune(value)[2:]) // Drop the 0x
		t.add(HEX_STRING, &text)
	} else {
		t.add(IDENTIFIER, nil)
	}
}

func (t *Tokenizer) extractValue() string {
	for {
		char := t.peek
		if char != 0 && !isSpaceRune(char) {
			if _, single := t.settings.SingleTokens[char]; !single {
				t.advance(1, true)
				continue
			}
		}
		break
	}
	return t.text()
}

func (t *Tokenizer) scanString(start string) bool {
	base := 0
	tokenType := STRING

	var end string
	if quoteEnd, ok := t.settings.Quotes[start]; ok {
		end = quoteEnd
	} else if format, ok := t.settings.FormatStrings[start]; ok {
		end = format.End
		tokenType = format.Type

		if tokenType == HEX_STRING {
			base = 16
		} else if tokenType == BIT_STRING {
			base = 2
		} else if tokenType == HEREDOC_STRING {
			t.advance(1, false)

			var tag string
			if string(t.char) == end {
				tag = ""
			} else {
				tag = t.extractString(end, nil, true, !t.settings.HeredocTagIsIdentifier)
			}

			if tag != "" && t.settings.HeredocTagIsIdentifier &&
				(t.end || isAllDigits(tag) || containsSpace(tag)) {
				if !t.end {
					t.advance(-1, false)
				}
				t.advance(-len([]rune(tag)), false)
				t.add(t.settings.HeredocStringAlternative, nil)
				return true
			}

			end = start + tag + end
		}
	} else {
		return false
	}

	t.advance(len([]rune(start)), false)

	escapes := t.settings.StringEscapes
	if tokenType == BYTE_STRING {
		escapes = t.settings.ByteStringEscapes
	}
	text := t.extractString(end, escapes, tokenType == RAW_STRING, true)

	if base != 0 && text != "" {
		if !validInt(text, base, false) {
			panic(&TokenError{Message: fmt.Sprintf(
				"Numeric string contains invalid characters from %d:%d", t.line, t.start)})
		}
	}

	t.add(tokenType, &text)
	return true
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func containsSpace(s string) bool {
	for _, r := range s {
		if unicode.IsSpace(r) {
			return true
		}
	}
	return false
}

func (t *Tokenizer) scanIdentifier(identifierEnd string) {
	t.advance(1, false)

	escapes := make(map[rune]bool, len(t.settings.IdentifierEscapes)+1)
	for k := range t.settings.IdentifierEscapes {
		escapes[k] = true
	}
	for _, r := range identifierEnd {
		escapes[r] = true
	}

	text := t.extractString(identifierEnd, escapes, false, true)
	t.add(IDENTIFIER, &text)
}

func (t *Tokenizer) scanVar() {
	varSingleTokens := t.settings.VarSingleTokens
	singleTokens := t.settings.SingleTokens

	for {
		peek := t.peek
		if peek == 0 || isSpaceRune(peek) {
			break
		}
		if !varSingleTokens[peek] {
			if _, single := singleTokens[peek]; single {
				break
			}
		}
		t.advance(1, true)
	}

	if len(t.tokens) > 0 && t.tokens[len(t.tokens)-1].Type == PARAMETER {
		t.add(VAR, nil)
		return
	}
	if keyword, ok := t.settings.Keywords[strings.ToUpper(string(t.sql[t.start:t.current]))]; ok {
		t.add(keyword, nil)
	} else {
		t.add(VAR, nil)
	}
}

// runesIndex returns the rune index of needle in haystack[from:to), or -1.
func runesIndex(haystack []rune, needle rune, from, to int) int {
	for i := from; i < to && i < len(haystack); i++ {
		if haystack[i] == needle {
			return i
		}
	}
	return -1
}

func runesLastIndex(haystack []rune, needle rune, from, to int) int {
	for i := min(to, len(haystack)) - 1; i >= from; i-- {
		if haystack[i] == needle {
			return i
		}
	}
	return -1
}

func runesCount(haystack []rune, needle rune, from, to int) int {
	count := 0
	for i := from; i < to && i < len(haystack); i++ {
		if haystack[i] == needle {
			count++
		}
	}
	return count
}

func (t *Tokenizer) extractString(delimiter string, escapes map[rune]bool, rawString bool, raiseUnmatched bool) string {
	var text strings.Builder
	delimRunes := []rune(delimiter)
	delimSize := len(delimRunes)
	if escapes == nil {
		escapes = t.settings.StringEscapes
	}
	unescapedSequences := t.settings.UnescapedSequences
	escapeFollowChars := t.settings.EscapeFollowChars
	stringEscapesAllowedInRawStrings := t.settings.StringEscapesAllowedInRawStrings
	quotes := t.settings.Quotes
	sql := t.sql

	// Use a direct scan when the string is simple: no \ or other escapes.
	if delimSize == 1 {
		delim := delimRunes[0]
		pos := t.current - 1
		end := runesIndex(sql, delim, pos, t.size)

		needsEscapeScan := len(unescapedSequences) > 0 || escapes['\\']
		if end != -1 &&
			// there's no doubled delimiter (e.g. '' escape), or the delimiter
			// isn't an escape char
			(end+1 >= t.size || sql[end+1] != delim || !escapes[delim]) &&
			// no backslash in the string that would need escape processing
			(!needsEscapeScan || runesIndex(sql, '\\', pos, end) == -1) {
			newlines := runesCount(sql, '\n', pos, end)
			if newlines > 0 {
				t.line += newlines
				t.col = end - runesLastIndex(sql, '\n', pos, end)
			} else {
				t.col += end - pos
			}

			t.current = end + 1
			t.end = t.current >= t.size
			t.char = sql[end]
			if t.end {
				t.peek = 0
			} else {
				t.peek = sql[t.current]
			}
			return string(sql[pos:end])
		}
	}

	for {
		if !rawString && len(unescapedSequences) > 0 && t.peek != 0 && escapes[t.char] {
			if unescaped, ok := unescapedSequences[string([]rune{t.char, t.peek})]; ok {
				t.advance(2, false)
				text.WriteString(unescaped)
				continue
			}
		}

		isValidCustomEscape := len(escapeFollowChars) > 0 && t.char == '\\' && !escapeFollowChars[t.peek]

		_, charIsQuote := quotes[string(t.char)]
		peekIsDelim := delimSize == 1 && t.peek == delimRunes[0]
		if (stringEscapesAllowedInRawStrings || !rawString) &&
			escapes[t.char] &&
			(peekIsDelim || escapes[t.peek] || isValidCustomEscape) &&
			(!charIsQuote || t.char == t.peek) {
			if peekIsDelim {
				text.WriteRune(t.peek)
			} else if isValidCustomEscape && t.char != t.peek {
				text.WriteRune(t.peek)
			} else {
				text.WriteRune(t.char)
				text.WriteRune(t.peek)
			}

			if t.current+1 < t.size {
				t.advance(2, false)
			} else {
				panic(&TokenError{Message: fmt.Sprintf("Missing %s from %d:%d", delimiter, t.line, t.current)})
			}
		} else {
			if t.chars(delimSize) == delimiter {
				if delimSize > 1 {
					t.advance(delimSize-1, false)
				}
				break
			}

			if t.end {
				if !raiseUnmatched {
					return text.String() + string(t.char)
				}
				panic(&TokenError{Message: fmt.Sprintf("Missing %s from %d:%d", delimiter, t.line, t.start)})
			}

			current := t.current - 1
			t.advance(1, true)
			text.WriteString(string(sql[current : t.current-1]))
		}
	}

	return text.String()
}
