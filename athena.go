package sqlglot

import (
	"strings"
	"sync"

	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// Athena consumes a combination of HiveQL and Trino SQL: a first pass with
// merged settings disambiguates which engine's tokenizer to actually use.
// Ported from sqlglot/dialects/athena.py; this special case moves into the
// dialect framework once it exists.

var athenaTrinoSettings = sync.OnceValue(func() *tokens.Settings {
	return tokens.SettingsFor("trino").CloneWithKeywords(map[string]tokens.TokenType{
		"UNLOAD": tokens.COMMAND,
	})
})

func athenaTokenize(sql string) ([]tokens.Token, error) {
	toks, err := tokens.NewTokenizer(tokens.SettingsFor("athena")).Tokenize(sql)
	if err != nil {
		return nil, err
	}

	if athenaTokenizeAsHive(toks) {
		hiveToks, err := tokens.NewTokenizer(tokens.SettingsFor("hive")).Tokenize(sql)
		if err != nil {
			return nil, err
		}
		prefix := []tokens.Token{{Type: tokens.HIVE_TOKEN_STREAM, Text: "", Line: 1, Col: 1}}
		return append(prefix, hiveToks...), nil
	}

	return tokens.NewTokenizer(athenaTrinoSettings()).Tokenize(sql)
}

func athenaTokenizeAsHive(toks []tokens.Token) bool {
	if len(toks) < 2 {
		return false
	}

	first, second, rest := toks[0], toks[1], toks[2:]

	firstText := strings.ToUpper(first.Text)
	secondText := strings.ToUpper(second.Text)

	if first.Type == tokens.DESCRIBE || first.Type == tokens.SHOW || firstText == "MSCK REPAIR" {
		return true
	}

	if first.Type == tokens.ALTER || first.Type == tokens.CREATE || first.Type == tokens.DROP {
		if secondText == "DATABASE" || secondText == "EXTERNAL" || secondText == "SCHEMA" {
			return true
		}
		if second.Type == tokens.VIEW {
			return false
		}
		for _, t := range rest {
			if t.Type == tokens.SELECT {
				return false
			}
		}
		return true
	}

	return false
}
