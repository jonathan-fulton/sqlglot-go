package schema

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/jonathan-fulton/sqlglot-go/dialect"
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/parser"
)

// NormalizeName mirrors schema.normalize_name: identifier is a string or an
// exp.Identifier expression; the returned Identifier has its case normalized
// according to the dialect's resolution rules when normalize is true.
func NormalizeName(identifier any, dialectName string, isTable, normalize bool) (*exp.Expression, error) {
	var ident *exp.Expression
	switch v := identifier.(type) {
	case string:
		ident = parseIdentifierString(v, dialectName)
	case *exp.Expression:
		ident = v
	default:
		return nil, fmt.Errorf("schema: identifier must be a string or expression, got %T", identifier)
	}

	if !normalize {
		return ident, nil
	}

	_, flags := dialect.Resolve(dialectName)
	if flags == nil {
		return nil, fmt.Errorf("schema: unknown dialect %q", dialectName)
	}

	// This is used by normalize_identifier; BigQuery has special rules
	// pertaining to tables (its dialect override is not ported yet).
	ident.Meta()["is_table"] = isTable
	return normalizeIdentifier(ident, flags), nil
}

// normalizeIdentifier ports the base Dialect.normalize_identifier
// (dialects/dialect.py), driven by the dialect's NORMALIZATION_STRATEGY:
// unquoted identifiers are lower/uppercased, quoted ones only under the
// CASE_INSENSITIVE strategies, and CASE_SENSITIVE dialects never normalize.
//
// NOTE: per-dialect overrides are not ported yet — most importantly
// BigQuery's, which keeps qualified table names case-sensitive while
// lowercasing column identifiers (hence the is_table meta hook above).
func normalizeIdentifier(e *exp.Expression, flags *dialect.Flags) *exp.Expression {
	strategy := flags.NormalizationStrategy
	if e.Is(exp.Identifier) && strategy != "CASE_SENSITIVE" &&
		(!e.GetBool("quoted") || strategy == "CASE_INSENSITIVE" || strategy == "CASE_INSENSITIVE_UPPERCASE") {
		name := e.GetString("this")
		if strategy == "UPPERCASE" || strategy == "CASE_INSENSITIVE_UPPERCASE" {
			name = strings.ToUpper(name)
		} else {
			name = strings.ToLower(name)
		}
		e.Set("this", name)
	}
	return e
}

// parseIdentifierString mirrors exp.parse_identifier for string names: safe
// names skip the tokenizer round-trip, anything else is parsed with the
// dialect (falling back to exp.to_identifier on parse errors).
func parseIdentifierString(name, dialectName string) *exp.Expression {
	if safeIdentifier(name) {
		return exp.New(exp.Identifier, "this", name, "quoted", false)
	}
	ident, err := parser.ParseIdentifier(name, dialectName)
	if err != nil {
		return exp.ToIdentifier(name, nil)
	}
	return ident
}

// safeIdentifier mirrors SAFE_IDENTIFIER_RE: ^[_a-zA-Z][\w]*$ with unicode
// \w semantics.
func safeIdentifier(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		if i == 0 {
			if r != '_' && !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') {
				return false
			}
		} else if r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}
