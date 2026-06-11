package sqlglot

import (
	"fmt"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/generator"
	"github.com/jonathan-fulton/sqlglot-go/parser"
	"github.com/jonathan-fulton/sqlglot-go/schema"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

func init() {
	// Wire the parser's SQL-rendering hook (avoids a parser->generator
	// import cycle; see parser.RenderSQL).
	schema.RenderTableSQL = func(dialectName string, table *exp.Expression) (string, error) {
		g, err := generator.New(dialectName, generator.Options{})
		if err != nil {
			return "", err
		}
		return g.Generate(table, false)
	}
	parser.GeneratorTypeMapping = func(dialectName string) map[exp.DType]string {
		if s := generator.SettingsFor(dialectName); s != nil {
			return s.TypeMapping
		}
		return nil
	}
	parser.RenderSQL = func(dialectName string, e *exp.Expression, normalizeFunctions string) (string, error) {
		g, err := generator.New(dialectName, generator.Options{})
		if err != nil {
			return "", err
		}
		if normalizeFunctions != "" {
			g.NormalizeFunctions = normalizeFunctions
		}
		return g.Generate(e, true)
	}
}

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

// Parse parses sql into one expression tree per statement.
func Parse(sql string, opts Options) ([]*exp.Expression, error) {
	toks, err := Tokenize(sql, opts)
	if err != nil {
		return nil, err
	}
	p, err := parser.New(opts.Read)
	if err != nil {
		return nil, err
	}
	return p.Parse(toks, sql)
}

// ParseOne parses sql and returns the first statement's expression tree.
func ParseOne(sql string, opts Options) (*exp.Expression, error) {
	statements, err := Parse(sql, opts)
	if err != nil {
		return nil, err
	}
	if len(statements) == 0 || statements[0] == nil {
		return nil, fmt.Errorf("sqlglot: no statement parsed from %q", sql)
	}
	return statements[0], nil
}

// Transpile parses sql with the opts.Read dialect and generates one SQL
// string per statement with the opts.Write dialect.
func Transpile(sql string, opts Options) ([]string, error) {
	statements, err := Parse(sql, opts)
	if err != nil {
		return nil, err
	}
	g, err := generator.New(opts.Write, generator.Options{
		Pretty:   opts.Pretty,
		Identify: opts.Identify,
	})
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(statements))
	for _, statement := range statements {
		if statement == nil {
			out = append(out, "")
			continue
		}
		sql, err := g.Generate(statement, false)
		if err != nil {
			return nil, err
		}
		out = append(out, sql)
	}
	return out, nil
}
