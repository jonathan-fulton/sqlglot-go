// Port of sqlglot/parsers/athena.py: AthenaParser is a router that delegates
// a whole token stream to either a Hive or a Trino parser, keyed off the
// HIVE_TOKEN_STREAM marker token the Athena tokenizer prepends. The Trino
// side is AthenaTrinoParser (TrinoParser plus a USING statement parser).

package parser

import (
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// athenaHiveParser mirrors hive.parser(...): a plain Hive dialect parser.
// If the hive dialect's overrides are not ported yet, the parser degrades
// to base behavior over the generated hive settings.
func athenaHiveParser(p *Parser) *Parser {
	hive, err := New("hive")
	if err != nil {
		raiseParseError(newParseError("athena: hive dialect unavailable: %s", err))
	}
	hive.ErrorLevel = p.ErrorLevel
	hive.ErrorMessageContext = p.ErrorMessageContext
	hive.MaxErrors = p.MaxErrors
	return hive
}

// athenaTrinoParser mirrors AthenaTrinoParser(TrinoParser): a Trino dialect
// parser whose STATEMENT_PARSERS additionally treat USING as a command.
func athenaTrinoParser(p *Parser) *Parser {
	trino, err := New("trino")
	if err != nil {
		raiseParseError(newParseError("athena: trino dialect unavailable: %s", err))
	}
	trino.ErrorLevel = p.ErrorLevel
	trino.ErrorMessageContext = p.ErrorMessageContext
	trino.MaxErrors = p.MaxErrors

	// STATEMENT_PARSERS = {**TrinoParser.STATEMENT_PARSERS, USING: command}
	// (the key set lives in the settings table, which is shared per dialect,
	// so the parser gets a private copy with USING added).
	settings := *trino.settings
	keys := make(map[tokens.TokenType]bool, len(settings.StatementParsersKeys)+1)
	for k, v := range trino.settings.StatementParsersKeys {
		keys[k] = v
	}
	keys[tokens.USING] = true
	settings.StatementParsersKeys = keys
	trino.settings = &settings

	trino.over = ExtendOverrides(trino.over, &Overrides{
		StatementParsers: map[tokens.TokenType]func(p *Parser) *exp.Expression{
			tokens.USING: func(p *Parser) *exp.Expression {
				return p.parseAsCommand(p.prev)
			},
		},
	})
	return trino
}

// AthenaParser.parse
func athenaParse(p *Parser, rawTokens []tokens.Token, sql string) []*exp.Expression {
	if len(rawTokens) > 0 && rawTokens[0].Type == tokens.HIVE_TOKEN_STREAM {
		return athenaHiveParser(p).parseInternal((*Parser).parseStatement, rawTokens[1:], sql)
	}

	return athenaTrinoParser(p).parseInternal((*Parser).parseStatement, rawTokens, sql)
}

func init() {
	RegisterDialect("athena", &Overrides{
		Parse: athenaParse,
	})
}
