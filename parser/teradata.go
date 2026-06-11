// Port of sqlglot/parsers/teradata.py (TeradataParser). Only functions are
// ported; all class-level data lives in the generated settings.

package parser

import (
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// CHARSET_TRANSLATORS
var teradataCharsetTranslators = func() map[string]bool {
	set := map[string]bool{}
	for _, name := range []string{
		"GRAPHIC_TO_KANJISJIS",
		"GRAPHIC_TO_LATIN",
		"GRAPHIC_TO_UNICODE",
		"GRAPHIC_TO_UNICODE_PadSpace",
		"KANJI1_KanjiEBCDIC_TO_UNICODE",
		"KANJI1_KanjiEUC_TO_UNICODE",
		"KANJI1_KANJISJIS_TO_UNICODE",
		"KANJI1_SBC_TO_UNICODE",
		"KANJISJIS_TO_GRAPHIC",
		"KANJISJIS_TO_LATIN",
		"KANJISJIS_TO_UNICODE",
		"LATIN_TO_GRAPHIC",
		"LATIN_TO_KANJISJIS",
		"LATIN_TO_UNICODE",
		"LOCALE_TO_UNICODE",
		"UNICODE_TO_GRAPHIC",
		"UNICODE_TO_GRAPHIC_PadGraphic",
		"UNICODE_TO_GRAPHIC_VarGraphic",
		"UNICODE_TO_KANJI1_KanjiEBCDIC",
		"UNICODE_TO_KANJI1_KanjiEUC",
		"UNICODE_TO_KANJI1_KANJISJIS",
		"UNICODE_TO_KANJI1_SBC",
		"UNICODE_TO_KANJISJIS",
		"UNICODE_TO_LATIN",
		"UNICODE_TO_LOCALE",
		"UNICODE_TO_UNICODE_FoldSpace",
		"UNICODE_TO_UNICODE_Fullwidth",
		"UNICODE_TO_UNICODE_Halfwidth",
		"UNICODE_TO_UNICODE_NFC",
		"UNICODE_TO_UNICODE_NFD",
		"UNICODE_TO_UNICODE_NFKC",
		"UNICODE_TO_UNICODE_NFKD",
	} {
		set[name] = true
	}
	return set
}()

// _parse_locking_statement
func teradataParseLockingStatement(p *Parser) *exp.Expression {
	// Reuse exp.LockingProperty parsing for the lock kind, type etc
	lockingProperty := p.parseLocking()
	wrappedQuery := p.parseSelect(false, false, true, true)

	if wrappedQuery == nil {
		p.raiseError("Expected SELECT statement after LOCKING clause", nil)
	}

	return p.expr(exp.New(exp.LockingStatement, "this", lockingProperty, "expression", wrappedQuery))
}

// _parse_translate
func teradataParseTranslate(p *Parser) *exp.Expression {
	this := p.parseAssignment()
	p.match(tokens.USING)
	p.matchTexts(teradataCharsetTranslators)

	return p.expr(exp.New(exp.TranslateCharacters,
		"this", anyOrNil(this),
		"expression", strings.ToUpper(p.prev.Text),
		"with_error", p.matchTextSeq("WITH", "ERROR"),
	))
}

// _parse_rangen
func teradataParseRangen(p *Parser) *exp.Expression {
	this := p.parseIdVar(true, nil)
	p.match(tokens.BETWEEN)

	expressions := p.parseCSV((*Parser).parseAssignment)
	var each *exp.Expression
	if p.matchTextSeq("EACH") {
		each = p.parseAssignment()
	}

	return p.expr(exp.New(exp.RangeN,
		"this", anyOrNil(this),
		"expressions", exp.ToList(expressions),
		"each", anyOrNil(each),
	))
}

// _parse_query_band
func teradataParseQueryBand(p *Parser) *exp.Expression {
	// Parse: SET QUERY_BAND = 'key=value;key2=value2;' FOR SESSION|TRANSACTION
	// Also supports: SET QUERY_BAND = 'key=value;' UPDATE FOR SESSION|TRANSACTION
	// Also supports: SET QUERY_BAND = NONE FOR SESSION|TRANSACTION
	p.match(tokens.EQ)

	// Handle both string literals and NONE keyword
	var queryBandString *exp.Expression
	if p.matchTextSeq("NONE") {
		queryBandString = exp.New(exp.Var, "this", "NONE")
	} else {
		queryBandString = p.parseString()
	}

	update := p.matchTextSeq("UPDATE")
	p.matchTextSeq("FOR")

	// Handle scope - can be SESSION, TRANSACTION, VOLATILE, or SESSION VOLATILE
	var scope any
	if p.matchTextSeq("SESSION", "VOLATILE") {
		scope = "SESSION VOLATILE"
	} else if p.matchTexts(map[string]bool{"SESSION": true, "TRANSACTION": true}) {
		scope = strings.ToUpper(p.prev.Text)
	}

	return p.expr(exp.New(exp.QueryBand, "this", anyOrNil(queryBandString), "scope", scope, "update", update))
}

func init() {
	RegisterDialect("teradata", &Overrides{
		// STATEMENT_PARSERS
		StatementParsers: map[tokens.TokenType]func(p *Parser) *exp.Expression{
			tokens.DATABASE: func(p *Parser) *exp.Expression {
				return p.expr(exp.New(exp.Use,
					"this", anyOrNil(p.parseTable(false, false, nil, false, false, false, false))))
			},
			tokens.REPLACE: func(p *Parser) *exp.Expression { return p.parseCreate() },
			tokens.LOCK:    teradataParseLockingStatement,
		},

		// SET_PARSERS
		SetParsers: map[string]func(p *Parser) *exp.Expression{
			"QUERY_BAND": teradataParseQueryBand,
		},

		// FUNCTION_PARSERS
		FunctionParsers: map[string]func(p *Parser) *exp.Expression{
			// https://docs.teradata.com/r/SQL-Functions-Operators-Exprs-and-Predicates/June-2017/Data-Type-Conversions/TRYCAST
			"TRYCAST":   func(p *Parser) *exp.Expression { return p.functionParser("TRY_CAST") },
			"RANGE_N":   teradataParseRangen,
			"TRANSLATE": teradataParseTranslate,
		},

		// FUNCTIONS
		Functions: map[string]func(p *Parser, args []any) *exp.Expression{
			"RANDOM": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Rand, "lower", seqGetA(args, 0), "upper", seqGetA(args, 1))
			},
		},

		// _parse_update
		//
		// FROM before SET in Teradata UPDATE syntax
		// https://docs.teradata.com/r/Enterprise_IntelliFlex_VMware/Teradata-VantageTM-SQL-Data-Manipulation-Language-17.20/Statement-Syntax/UPDATE/UPDATE-Syntax-Basic-Form-FROM-Clause
		ParseUpdate: func(p *Parser) *exp.Expression {
			this := p.parseTable(false, false, p.settings.UpdateAliasTokens, false, false, false, false)
			from := p.parseFrom(true, false, false)
			var expressions []*exp.Expression
			if p.match(tokens.SET) {
				expressions = p.parseCSV((*Parser).parseEquality)
			}
			return p.expr(exp.New(exp.Update,
				"this", anyOrNil(this),
				"from_", anyOrNil(from),
				"expressions", exp.ToList(expressions),
				"where", anyOrNil(p.parseWhere(false)),
			))
		},

		// _parse_index_params
		ParseIndexParams: func(p *Parser) *exp.Expression {
			this := p.parseIndexParamsBase()

			if this != nil && truthy(this.Get("on")) {
				this.Set("on", nil)
				p.retreat(p.index - 2)
			}
			return this
		},

		// _parse_function
		ParseFunction: func(p *Parser, anonymous, optionalParens, anyToken bool) *exp.Expression {
			// Teradata uses a `(FORMAT <format_string>)` clause after column references to
			// override the output format. When we see this pattern we do not
			// parse it as a function call. The syntax is documented at
			// https://docs.teradata.com/r/Enterprise_IntelliFlex_VMware/SQL-Data-Types-and-Literals/Data-Type-Formats-and-Format-Phrases/FORMAT
			if p.next.Valid() && p.next.Type == tokens.L_PAREN &&
				p.index+2 < len(p.tokens) && p.tokens[p.index+2].Type == tokens.FORMAT {
				return nil
			}

			return p.parseFunctionBase(anonymous, optionalParens, anyToken)
		},

		// _parse_column_ops
		ParseColumnOps: func(p *Parser, this *exp.Expression) *exp.Expression {
			this = p.parseColumnOpsBase(this)

			if p.matchPair(tokens.L_PAREN, tokens.FORMAT) {
				// `(FORMAT <format_string>)` after a column specifies a Teradata format override.
				// See https://docs.teradata.com/r/Enterprise_IntelliFlex_VMware/SQL-Data-Types-and-Literals/Data-Type-Formats-and-Format-Phrases/FORMAT
				fmtString := p.parseString()
				p.matchRParen()

				this = p.expr(exp.New(exp.FormatPhrase, "this", anyOrNil(this), "format", anyOrNil(fmtString)))
			}

			return this
		},
	})
}
