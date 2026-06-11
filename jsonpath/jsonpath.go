// Package jsonpath is a port of Python sqlglot/jsonpath.py: it parses JSON
// path strings (e.g. "$.a[0].b") into exp.JSONPath expressions.
package jsonpath

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync"

	"github.com/jonathan-fulton/sqlglot-go/dialect"
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// ParseError mirrors Python sqlglot.errors.ParseError raised by parse().
type ParseError struct {
	Message string
}

func (e *ParseError) Error() string { return e.Message }

// baseVarTokens mirrors JSONPathTokenizer.VAR_TOKENS for the base dialect.
var baseVarTokens = map[tokens.TokenType]bool{tokens.VAR: true}

// bigqueryVarTokens mirrors BigQuery.JSONPathTokenizer.VAR_TOKENS (adds DASH
// and NUMBER). Other dialect overrides (snowflake) are not ported yet.
var bigqueryVarTokens = map[tokens.TokenType]bool{
	tokens.VAR:    true,
	tokens.DASH:   true,
	tokens.NUMBER: true,
}

// hiveVarTokens mirrors Hive.JSONPathTokenizer.VAR_TOKENS (adds DASH);
// inherited by spark2, spark and databricks.
var hiveVarTokens = map[tokens.TokenType]bool{
	tokens.VAR:  true,
	tokens.DASH: true,
}

// varTokensFor returns the dialect's JSONPathTokenizer VAR_TOKENS.
func varTokensFor(dialectName string) map[tokens.TokenType]bool {
	switch dialectName {
	case "bigquery":
		return bigqueryVarTokens
	case "hive", "spark2", "spark", "databricks":
		return hiveVarTokens
	}
	return baseVarTokens
}

// newSettings hand-writes the resolved tokenizer configuration of Python
// jsonpath.JSONPathTokenizer (class JSONPathTokenizer(Tokenizer) plus the
// base tokens.Tokenizer defaults), bound to the given dialect's flags like
// JSONPathTokenizer(dialect=...).
func newSettings(dialectName string) *tokens.Settings {
	flags := dialect.FlagsFor(dialectName)
	dialectTokens := tokens.SettingsFor(dialectName)

	settings := baseSettings(flags, dialectTokens)

	// Per-dialect JSONPathTokenizer overrides (Python: dialect-level
	// `class JSONPathTokenizer(jsonpath.JSONPathTokenizer)` subclasses).
	switch dialectName {
	case "snowflake":
		// Snowflake.JSONPathTokenizer: SINGLE_TOKENS.pop("$")
		delete(settings.SingleTokens, '$')
	case "databricks":
		// Databricks.JSONPathTokenizer: IDENTIFIERS = ["`", '"']
		settings.Identifiers = map[rune]string{'`': "`", '"': "\""}
	}

	return settings
}

func baseSettings(flags *dialect.Flags, dialectTokens *tokens.Settings) *tokens.Settings {
	return &tokens.Settings{
		// JSONPathTokenizer.SINGLE_TOKENS
		SingleTokens: map[rune]tokens.TokenType{
			'(':  tokens.L_PAREN,
			')':  tokens.R_PAREN,
			'[':  tokens.L_BRACKET,
			']':  tokens.R_BRACKET,
			':':  tokens.COLON,
			',':  tokens.COMMA,
			'-':  tokens.DASH,
			'.':  tokens.DOT,
			'?':  tokens.PLACEHOLDER,
			'@':  tokens.PARAMETER,
			'\'': tokens.QUOTE,
			'"':  tokens.QUOTE,
			'$':  tokens.DOLLAR,
			'*':  tokens.STAR,
		},
		// JSONPathTokenizer.KEYWORDS
		Keywords: map[string]tokens.TokenType{
			"..": tokens.DOT,
		},
		// Inherited from tokens.Tokenizer: QUOTES = ["'"], IDENTIFIERS = ['"']
		Quotes:      map[string]string{"'": "'"},
		Identifiers: map[rune]string{'"': "\""},
		// BIT/BYTE/HEX/RAW/HEREDOC/UNICODE_STRINGS are all empty
		FormatStrings: map[string]tokens.FormatString{},
		// COMMENTS = ["--", ("/*", "*/")] (inherited)
		Comments: map[string]string{"--": "", "/*": "*/"},
		// STRING_ESCAPES = IDENTIFIER_ESCAPES = ["\\"]; BYTE_STRING_ESCAPES
		// defaults to STRING_ESCAPES
		StringEscapes:     map[rune]bool{'\\': true},
		ByteStringEscapes: map[rune]bool{'\\': true},
		IdentifierEscapes: map[rune]bool{'\\': true},
		EscapeFollowChars: map[rune]bool{},
		// COMMANDS / COMMAND_PREFIX_TOKENS (inherited; unreachable here)
		Commands:            map[tokens.TokenType]bool{},
		CommandPrefixTokens: map[tokens.TokenType]bool{tokens.SEMICOLON: true, tokens.BEGIN: true},
		NestedComments:      true,
		HintStart:           "/*+",
		TokensPrecedingHint: map[tokens.TokenType]bool{
			tokens.SELECT: true, tokens.INSERT: true, tokens.UPDATE: true, tokens.DELETE: true,
		},
		HasBitStrings:                    false,
		HasHexStrings:                    false,
		NumericLiterals:                  map[string]string{},
		VarSingleTokens:                  map[rune]bool{},
		StringEscapesAllowedInRawStrings: true,
		HeredocTagIsIdentifier:           false,
		HeredocStringAlternative:         tokens.VAR,
		NumbersCanBeUnderscoreSeparated:  flags != nil && flags.NumbersCanBeUnderscoreSeparated,
		// NUMBERS_CAN_HAVE_DECIMALS = False: dots are key separators
		NumbersCanHaveDecimals:       false,
		IdentifiersCanStartWithDigit: flags != nil && flags.IdentifiersCanStartWithDigit,
		UnescapedSequences:           unescapedSequencesFor(dialectTokens),
	}
}

func unescapedSequencesFor(s *tokens.Settings) map[string]string {
	if s == nil {
		return map[string]string{}
	}
	return s.UnescapedSequences
}

var (
	settingsMu        sync.Mutex
	settingsByDialect = map[string]*tokens.Settings{}
)

func settingsFor(dialectName string) *tokens.Settings {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	if s, ok := settingsByDialect[dialectName]; ok {
		return s
	}
	s := newSettings(dialectName)
	settingsByDialect[dialectName] = s
	return s
}

// Parse is a port of Python jsonpath.parse: it takes a JSON path string and
// parses it into an exp.JSONPath expression. Errors that Python raises as
// ParseError are returned as *ParseError; tokenizer errors are returned
// as-is.
func Parse(path string, dialectName string) (result *exp.Expression, err error) {
	flags := dialect.FlagsFor(dialectName)
	if flags == nil {
		return nil, fmt.Errorf("jsonpath: unknown dialect %q", dialectName)
	}

	varTokens := varTokensFor(dialectName)

	toks, terr := tokens.NewTokenizer(settingsFor(dialectName)).Tokenize(path)
	if terr != nil {
		return nil, terr
	}
	size := len(toks)
	runes := []rune(path)

	defer func() {
		if r := recover(); r != nil {
			if pe, ok := r.(*ParseError); ok {
				result, err = nil, pe
				return
			}
			panic(r)
		}
	}()

	i := 0

	curr := func() tokens.TokenType {
		if i < size {
			return toks[i].Type
		}
		return 0
	}

	prev := func() tokens.Token {
		return toks[i-1]
	}

	advance := func() tokens.Token {
		i++
		return prev()
	}

	errorMsg := func(msg string) string {
		return fmt.Sprintf("%s at index %d: %s", msg, i, path)
	}

	match := func(tokenType tokens.TokenType) (tokens.Token, bool) {
		if curr() == tokenType {
			return advance(), true
		}
		return tokens.Sentinel, false
	}

	mustMatch := func(tokenType tokens.TokenType) tokens.Token {
		if tok, ok := match(tokenType); ok {
			return tok
		}
		panic(&ParseError{Message: errorMsg("Expected TokenType." + tokenType.String())})
	}

	matchSet := func(types map[tokens.TokenType]bool) (tokens.Token, bool) {
		if types[curr()] {
			return advance(), true
		}
		return tokens.Sentinel, false
	}

	// Python truthiness over _parse_literal results: str/int/expr/False/None.
	truthyLiteral := func(v any) bool {
		switch x := v.(type) {
		case nil:
			return false
		case bool:
			return x
		case string:
			return x != ""
		case int:
			return x != 0
		default:
			return true
		}
	}

	var parseBracket func() *exp.Expression

	parseLiteral := func() any {
		if token, ok := match(tokens.STRING); ok {
			return token.Text
		}
		if token, ok := match(tokens.IDENTIFIER); ok {
			return token.Text
		}
		if _, ok := match(tokens.STAR); ok {
			return exp.New(exp.JSONPathWildcard)
		}

		matchedPlaceholder := false
		matchedLParen := false
		if _, ok := match(tokens.PLACEHOLDER); ok {
			matchedPlaceholder = true
		} else if _, ok := match(tokens.L_PAREN); ok {
			matchedLParen = true
		}
		if matchedPlaceholder || matchedLParen {
			script := prev().Text == "("
			start := i

			for {
				if _, ok := match(tokens.L_BRACKET); ok {
					parseBracket() // nested call which we can throw away
				}
				if c := curr(); c == tokens.R_BRACKET || c == 0 {
					break
				}
				advance()
			}

			kind := exp.JSONPathFilter
			if script {
				kind = exp.JSONPathScript
			}
			end := toks[len(toks)-1].End
			if i < size {
				end = toks[i].End
			}
			return exp.New(kind, "this", string(runes[toks[start].Start:end]))
		}

		number := ""
		if _, ok := match(tokens.DASH); ok {
			number = "-"
		}

		if token, ok := match(tokens.NUMBER); ok {
			number += token.Text
		}

		if number != "" {
			n, convErr := strconv.Atoi(number)
			if convErr != nil {
				if errors.Is(convErr, strconv.ErrRange) {
					// Python's int() has arbitrary precision; keep the digits
					// as a json.Number so out-of-range indexes still parse.
					return json.Number(number)
				}
				// int(number) raising ValueError propagates in Python.
				panic(convErr)
			}
			return n
		}

		return false
	}

	parseSlice := func() any {
		start := parseLiteral()
		var end any
		if _, ok := match(tokens.COLON); ok {
			end = parseLiteral()
		}
		var step any
		if _, ok := match(tokens.COLON); ok {
			step = parseLiteral()
		}

		if end == nil && step == nil {
			return start
		}

		return exp.New(exp.JSONPathSlice, "start", start, "end", end, "step", step)
	}

	parseBracket = func() *exp.Expression {
		literal := parseSlice()

		var node *exp.Expression
		_, literalIsStr := literal.(string)
		if literalIsStr || literal != any(false) {
			indexes := []any{literal}
			for {
				if _, ok := match(tokens.COMMA); !ok {
					break
				}
				literal = parseSlice()

				if truthyLiteral(literal) {
					indexes = append(indexes, literal)
				}
			}

			if len(indexes) == 1 {
				if _, ok := literal.(string); ok {
					node = exp.New(exp.JSONPathKey, "this", indexes[0])
				} else if litExpr, ok := literal.(*exp.Expression); ok &&
					litExpr.Is(exp.JSONPathScript, exp.JSONPathFilter) {
					node = exp.New(exp.JSONPathSelector, "this", indexes[0])
				} else {
					node = exp.New(exp.JSONPathSubscript, "this", indexes[0])
				}
			} else {
				node = exp.New(exp.JSONPathUnion, "expressions", indexes)
			}
		} else {
			panic(&ParseError{Message: errorMsg("Cannot have empty segment")})
		}

		mustMatch(tokens.R_BRACKET)

		return node
	}

	// Consumes & returns the text for a var. In BigQuery it's valid to have a
	// key with spaces in it, e.g JSON_QUERY(..., '$. a b c ') should produce a
	// single JSONPathKey(' a b c '). This is done by merging "consecutive"
	// vars until a key separator is found (dot, colon etc) or the path string
	// is exhausted.
	parseVarText := func() string {
		prevIndex := i - 2

		for {
			if _, ok := matchSet(varTokens); !ok {
				break
			}
		}

		start := 0
		if prevIndex >= 0 {
			start = toks[prevIndex].End + 1
		}

		if i >= len(toks) {
			// This key is the last token for the path, so its text is the remaining path
			return string(runes[start:])
		}
		return string(runes[start:toks[i].Start])
	}

	// We canonicalize the JSON path AST so that it always starts with a
	// "root" element, so paths like "field" will be generated as "$.field"
	match(tokens.DOLLAR)
	expressions := []any{exp.New(exp.JSONPathRoot)}

	for curr() != 0 {
		matchedDot := false
		if _, ok := match(tokens.DOT); ok {
			matchedDot = true
		} else if _, ok := match(tokens.COLON); ok {
			matchedDot = true
		}

		if matchedDot {
			recursive := prev().Text == ".."

			var value any
			if _, ok := matchSet(varTokens); ok {
				value = parseVarText()
			} else if tok, ok := match(tokens.IDENTIFIER); ok {
				value = tok.Text
			} else if _, ok := match(tokens.STAR); ok {
				value = exp.New(exp.JSONPathWildcard)
			}

			if recursive {
				expressions = append(expressions, exp.New(exp.JSONPathRecursive, "this", value))
			} else if truthyLiteral(value) {
				expressions = append(expressions, exp.New(exp.JSONPathKey, "this", value))
			} else if !flags.JsonPathSingleDotIsWildcard {
				panic(&ParseError{Message: errorMsg("Expected key name or * after DOT")})
			}
		} else if _, ok := match(tokens.L_BRACKET); ok {
			expressions = append(expressions, parseBracket())
		} else if _, ok := matchSet(varTokens); ok {
			expressions = append(expressions, exp.New(exp.JSONPathKey, "this", parseVarText()))
		} else if tok, ok := match(tokens.IDENTIFIER); ok {
			expressions = append(expressions, exp.New(exp.JSONPathKey, "this", tok.Text))
		} else if _, ok := match(tokens.STAR); ok {
			expressions = append(expressions, exp.New(exp.JSONPathWildcard))
		} else {
			panic(&ParseError{Message: errorMsg("Unexpected TokenType." + toks[i].Type.String())})
		}
	}

	return exp.New(exp.JSONPath, "expressions", expressions), nil
}
