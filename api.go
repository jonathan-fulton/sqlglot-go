package sqlglot

import (
	"fmt"

	"github.com/jonathanfulton/sqlglot-go/tokens"
)

// Options configures parsing/generation, mirroring the common kwargs of the
// Python API (read/write dialects, pretty printing, identifier quoting).
type Options struct {
	Read     string // input dialect ("" = base sqlglot dialect)
	Write    string // output dialect ("" = base sqlglot dialect)
	Pretty   bool
	Identify bool
}

// Tokenize lexes sql with the tokenizer of the opts.Read dialect.
func Tokenize(sql string, opts Options) ([]tokens.Token, error) {
	if opts.Read == "athena" {
		return athenaTokenize(sql)
	}
	settings := tokens.SettingsFor(opts.Read)
	if settings == nil {
		return nil, fmt.Errorf("sqlglot: unknown dialect %q", opts.Read)
	}
	return tokens.NewTokenizer(settings).Tokenize(sql)
}

// Transpile parses sql with the opts.Read dialect and generates one SQL
// string per statement with the opts.Write dialect.
func Transpile(sql string, opts Options) ([]string, error) {
	return nil, ErrNotImplemented
}
