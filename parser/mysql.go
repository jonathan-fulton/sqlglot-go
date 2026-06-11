// Port of sqlglot/parsers/mysql.py (MySQLParser). Only functions are ported;
// all class-level data lives in the generated settings.

package parser

import (
	"sort"
	"strings"
	"unicode"

	"github.com/jonathan-fulton/sqlglot-go/dialect"
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// TIME_SPECIFIERS — all specifiers for time parts (as opposed to date parts)
// https://dev.mysql.com/doc/refman/8.0/en/date-and-time-functions.html#function_date-format
var mysqlTimeSpecifiers = map[byte]bool{
	'f': true, 'H': true, 'h': true, 'I': true, 'i': true, 'k': true,
	'l': true, 'p': true, 'r': true, 'S': true, 's': true, 'T': true,
}

// _has_time_specifier
func mysqlHasTimeSpecifier(dateFormat string) bool {
	i := 0
	length := len(dateFormat)

	for i < length {
		if dateFormat[i] == '%' {
			i++
			if i < length && mysqlTimeSpecifiers[dateFormat[i]] {
				return true
			}
		}
		i++
	}
	return false
}

// _str_to_date
func mysqlStrToDate(p *Parser, args []any) *exp.Expression {
	mysqlDateFormat := asExpr(seqGetA(args, 1))
	dateFormat := dlhFormatTime(dialect.FlagsFor("mysql"), mysqlDateFormat)
	this := seqGetA(args, 0)

	if mysqlDateFormat != nil && mysqlHasTimeSpecifier(mysqlDateFormat.Name()) {
		return exp.New(exp.StrToTime, "this", this, "format", dateFormat)
	}

	return exp.New(exp.StrToDate, "this", this, "format", dateFormat)
}

// _show_parser
func mysqlShowParser(this string, target any, full any, global_ any) func(p *Parser) *exp.Expression {
	return func(p *Parser) *exp.Expression {
		return p.mysqlParseShowMysql(this, target, full, global_)
	}
}

// PROFILE_TYPES
var mysqlProfileTypes = map[string][][]string{
	"ALL":     {},
	"CPU":     {},
	"IPC":     {},
	"MEMORY":  {},
	"SOURCE":  {},
	"SWAPS":   {},
	"BLOCK":   {{"IO"}},
	"CONTEXT": {{"SWITCHES"}},
	"PAGE":    {{"FAULTS"}},
}

// mysqlSafeIdentifier mirrors exp.SAFE_IDENTIFIER_RE (^[_a-zA-Z][\w]*$).
func mysqlSafeIdentifier(name string) bool {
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

func init() {
	tsOrDsToDateArg := func(args []any, i int) *exp.Expression {
		return exp.New(exp.TsOrDsToDate, "this", seqGetA(args, i))
	}

	RegisterDialect("mysql", &Overrides{
		Functions: map[string]func(p *Parser, args []any) *exp.Expression{
			"CONVERT_TZ": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.ConvertTimezone,
					"source_tz", seqGetA(args, 1),
					"target_tz", seqGetA(args, 2),
					"timestamp", seqGetA(args, 0),
				)
			},
			"DATE": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.TsOrDsToDate, "this", seqGetA(args, 0))
			},
			"DATE_ADD": buildDateDeltaWithInterval(exp.DateAdd, ""),
			"DATE_FORMAT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.TimeToStr,
					"this", exp.New(exp.TsOrDsToTimestamp, "this", seqGetA(args, 0)),
					"format", dlhFormatTime(dialect.FlagsFor("mysql"), asExpr(seqGetA(args, 1))),
				)
			},
			"DATE_SUB": buildDateDeltaWithInterval(exp.DateSub, ""),
			"DAY": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Day, "this", tsOrDsToDateArg(args, 0))
			},
			"DAYOFMONTH": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.DayOfMonth, "this", tsOrDsToDateArg(args, 0))
			},
			"DAYOFWEEK": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.DayOfWeek, "this", tsOrDsToDateArg(args, 0))
			},
			"DAYOFYEAR": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.DayOfYear, "this", tsOrDsToDateArg(args, 0))
			},
			"FROM_UNIXTIME": buildFormattedTime(exp.UnixToTime, "", nil),
			"ISNULL":        isnullToIsNull,
			"LENGTH": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Length, "this", seqGetA(args, 0), "binary", true)
			},
			"MONTH": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Month, "this", tsOrDsToDateArg(args, 0))
			},
			"MONTHNAME": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.TimeToStr,
					"this", tsOrDsToDateArg(args, 0),
					"format", literalString("%B"),
				)
			},
			"STR_TO_DATE":   mysqlStrToDate,
			"TIMESTAMPDIFF": buildDateDelta(exp.TimestampDiff, nil, "DAY", false),
			"TO_DAYS": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Paren, "this", exp.New(exp.Add,
					"this", exp.New(exp.DateDiff,
						"this", tsOrDsToDateArg(args, 0),
						"expression", exp.New(exp.TsOrDsToDate, "this", literalString("0000-01-01")),
						"unit", exp.NewVar("DAY"),
					),
					"expression", literalNumber("1"),
				))
			},
			"WEEK": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Week, "this", tsOrDsToDateArg(args, 0), "mode", seqGetA(args, 1))
			},
			"WEEKOFYEAR": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.WeekOfYear, "this", tsOrDsToDateArg(args, 0))
			},
			"YEAR": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Year, "this", tsOrDsToDateArg(args, 0))
			},
		},

		FunctionParsers: map[string]func(p *Parser) *exp.Expression{
			"GROUP_CONCAT": func(p *Parser) *exp.Expression { return p.parseGroupConcat() },
			// https://dev.mysql.com/doc/refman/5.7/en/miscellaneous-functions.html#function_values
			"VALUES": func(p *Parser) *exp.Expression {
				return p.expr(exp.New(exp.Anonymous,
					"this", "VALUES",
					"expressions", []any{anyOrNil(p.parseIdVar(true, nil))},
				))
			},
			"JSON_VALUE": func(p *Parser) *exp.Expression { return p.mysqlParseJSONValue() },
			"SUBSTR":     func(p *Parser) *exp.Expression { return p.parseSubstring() },
		},

		StatementParsers: map[tokens.TokenType]func(p *Parser) *exp.Expression{
			tokens.SHOW: func(p *Parser) *exp.Expression { return p.mysqlParseShow() },
		},

		RangeParsers: map[tokens.TokenType]func(p *Parser, this *exp.Expression) *exp.Expression{
			tokens.SOUNDS_LIKE: func(p *Parser, this *exp.Expression) *exp.Expression {
				return p.expr(exp.New(exp.EQ,
					"this", p.expr(exp.New(exp.Soundex, "this", this)),
					"expression", p.expr(exp.New(exp.Soundex, "this", anyOrNil(p.parseTerm()))),
				))
			},
			tokens.MEMBER_OF: func(p *Parser, this *exp.Expression) *exp.Expression {
				return p.expr(exp.New(exp.JSONArrayContains,
					"this", this,
					"expression", anyOrNil(p.parseWrapped(func(pp *Parser) *exp.Expression {
						return pp.parseExpression()
					}, false)),
				))
			},
		},

		ShowParsers: map[string]func(p *Parser) *exp.Expression{
			"BINARY LOGS":       mysqlShowParser("BINARY LOGS", false, nil, nil),
			"MASTER LOGS":       mysqlShowParser("BINARY LOGS", false, nil, nil),
			"BINLOG EVENTS":     mysqlShowParser("BINLOG EVENTS", false, nil, nil),
			"CHARACTER SET":     mysqlShowParser("CHARACTER SET", false, nil, nil),
			"CHARSET":           mysqlShowParser("CHARACTER SET", false, nil, nil),
			"COLLATION":         mysqlShowParser("COLLATION", false, nil, nil),
			"FULL COLUMNS":      mysqlShowParser("COLUMNS", "FROM", true, nil),
			"COLUMNS":           mysqlShowParser("COLUMNS", "FROM", nil, nil),
			"CREATE DATABASE":   mysqlShowParser("CREATE DATABASE", true, nil, nil),
			"CREATE EVENT":      mysqlShowParser("CREATE EVENT", true, nil, nil),
			"CREATE FUNCTION":   mysqlShowParser("CREATE FUNCTION", true, nil, nil),
			"CREATE PROCEDURE":  mysqlShowParser("CREATE PROCEDURE", true, nil, nil),
			"CREATE TABLE":      mysqlShowParser("CREATE TABLE", true, nil, nil),
			"CREATE TRIGGER":    mysqlShowParser("CREATE TRIGGER", true, nil, nil),
			"CREATE VIEW":       mysqlShowParser("CREATE VIEW", true, nil, nil),
			"DATABASES":         mysqlShowParser("DATABASES", false, nil, nil),
			"SCHEMAS":           mysqlShowParser("DATABASES", false, nil, nil),
			"ENGINE":            mysqlShowParser("ENGINE", true, nil, nil),
			"STORAGE ENGINES":   mysqlShowParser("ENGINES", false, nil, nil),
			"ENGINES":           mysqlShowParser("ENGINES", false, nil, nil),
			"ERRORS":            mysqlShowParser("ERRORS", false, nil, nil),
			"EVENTS":            mysqlShowParser("EVENTS", false, nil, nil),
			"FUNCTION CODE":     mysqlShowParser("FUNCTION CODE", true, nil, nil),
			"FUNCTION STATUS":   mysqlShowParser("FUNCTION STATUS", false, nil, nil),
			"GRANTS":            mysqlShowParser("GRANTS", "FOR", nil, nil),
			"INDEX":             mysqlShowParser("INDEX", "FROM", nil, nil),
			"MASTER STATUS":     mysqlShowParser("MASTER STATUS", false, nil, nil),
			"OPEN TABLES":       mysqlShowParser("OPEN TABLES", false, nil, nil),
			"PLUGINS":           mysqlShowParser("PLUGINS", false, nil, nil),
			"PROCEDURE CODE":    mysqlShowParser("PROCEDURE CODE", true, nil, nil),
			"PROCEDURE STATUS":  mysqlShowParser("PROCEDURE STATUS", false, nil, nil),
			"PRIVILEGES":        mysqlShowParser("PRIVILEGES", false, nil, nil),
			"FULL PROCESSLIST":  mysqlShowParser("PROCESSLIST", false, true, nil),
			"PROCESSLIST":       mysqlShowParser("PROCESSLIST", false, nil, nil),
			"PROFILE":           mysqlShowParser("PROFILE", false, nil, nil),
			"PROFILES":          mysqlShowParser("PROFILES", false, nil, nil),
			"RELAYLOG EVENTS":   mysqlShowParser("RELAYLOG EVENTS", false, nil, nil),
			"REPLICAS":          mysqlShowParser("REPLICAS", false, nil, nil),
			"SLAVE HOSTS":       mysqlShowParser("REPLICAS", false, nil, nil),
			"REPLICA STATUS":    mysqlShowParser("REPLICA STATUS", false, nil, nil),
			"SLAVE STATUS":      mysqlShowParser("REPLICA STATUS", false, nil, nil),
			"GLOBAL STATUS":     mysqlShowParser("STATUS", false, nil, true),
			"SESSION STATUS":    mysqlShowParser("STATUS", false, nil, nil),
			"STATUS":            mysqlShowParser("STATUS", false, nil, nil),
			"TABLE STATUS":      mysqlShowParser("TABLE STATUS", false, nil, nil),
			"FULL TABLES":       mysqlShowParser("TABLES", false, true, nil),
			"TABLES":            mysqlShowParser("TABLES", false, nil, nil),
			"TRIGGERS":          mysqlShowParser("TRIGGERS", false, nil, nil),
			"GLOBAL VARIABLES":  mysqlShowParser("VARIABLES", false, nil, true),
			"SESSION VARIABLES": mysqlShowParser("VARIABLES", false, nil, nil),
			"VARIABLES":         mysqlShowParser("VARIABLES", false, nil, nil),
			"WARNINGS":          mysqlShowParser("WARNINGS", false, nil, nil),
		},

		PropertyParsers: map[string]func(p *Parser) any{
			"LOCK":         func(p *Parser) any { return p.propertyAssignment(exp.LockProperty) },
			"PARTITION BY": func(p *Parser) any { return p.mysqlParsePartitionProperty() },
		},

		SetParsers: map[string]func(p *Parser) *exp.Expression{
			"PERSIST":       func(p *Parser) *exp.Expression { return p.parseSetItemAssignment("PERSIST") },
			"PERSIST_ONLY":  func(p *Parser) *exp.Expression { return p.parseSetItemAssignment("PERSIST_ONLY") },
			"CHARACTER SET": func(p *Parser) *exp.Expression { return p.mysqlParseSetItemCharset("CHARACTER SET") },
			"CHARSET":       func(p *Parser) *exp.Expression { return p.mysqlParseSetItemCharset("CHARACTER SET") },
			"NAMES":         func(p *Parser) *exp.Expression { return p.mysqlParseSetItemNames() },
		},

		ConstraintParsers: map[string]func(p *Parser) *exp.Expression{
			"FULLTEXT": func(p *Parser) *exp.Expression { return p.mysqlParseIndexConstraint("FULLTEXT") },
			"INDEX":    func(p *Parser) *exp.Expression { return p.mysqlParseIndexConstraint("") },
			"KEY":      func(p *Parser) *exp.Expression { return p.mysqlParseIndexConstraint("") },
			"SPATIAL":  func(p *Parser) *exp.Expression { return p.mysqlParseIndexConstraint("SPATIAL") },
			"ZEROFILL": func(p *Parser) *exp.Expression {
				return p.expr(exp.New(exp.ZeroFillColumnConstraint))
			},
			"INVISIBLE": func(p *Parser) *exp.Expression {
				return p.expr(exp.New(exp.InvisibleColumnConstraint))
			},
		},

		AlterParsers: map[string]func(p *Parser) any{
			"CHANGE": func(p *Parser) any { return anyOrNil(p.mysqlParseAlterTableModify(true)) },
			"MODIFY": func(p *Parser) any { return anyOrNil(p.mysqlParseAlterTableModify(false)) },
			"AUTO_INCREMENT": func(p *Parser) any {
				return anyOrNil(p.propertyAssignment(exp.AutoIncrementProperty))
			},
		},

		AlterAlterParsers: map[string]func(p *Parser) *exp.Expression{
			"INDEX": func(p *Parser) *exp.Expression { return p.mysqlParseAlterTableAlterIndex() },
		},

		// _parse_alter_table_rename
		ParseAlterTableRename: func(p *Parser) *exp.Expression {
			if p.matchTexts(map[string]bool{"INDEX": true, "KEY": true}) {
				old := p.parseField(true, nil, false)
				p.matchTextSeq("TO")
				newField := p.parseField(true, nil, false)
				return p.expr(exp.New(exp.RenameIndex, "this", anyOrNil(old), "to", anyOrNil(newField)))
			}
			return p.parseAlterTableRenameBase()
		},

		// _parse_alter_drop_action
		ParseAlterDropAction: func(p *Parser) *exp.Expression {
			if p.matchPair(tokens.DROP, tokens.PRIMARY_KEY) {
				return p.expr(exp.New(exp.DropPrimaryKey))
			}
			return p.parseAlterDropActionBase()
		},

		// _parse_generated_as_identity
		ParseGeneratedAsIdentity: func(p *Parser) *exp.Expression {
			this := p.parseGeneratedAsIdentityBase()

			if p.matchTexts(map[string]bool{"STORED": true, "VIRTUAL": true}) {
				persisted := strings.ToUpper(p.prev.Text) == "STORED"

				if this.Is(exp.ComputedColumnConstraint) {
					this.Set("persisted", persisted)
				} else if this.Is(exp.GeneratedAsIdentityColumnConstraint) {
					this = p.expr(exp.New(exp.ComputedColumnConstraint,
						"this", anyOrNil(this.Expr()), "persisted", persisted))
				}
			}

			return this
		},

		// _parse_primary_key_part
		ParsePrimaryKeyPart: func(p *Parser) *exp.Expression {
			this := p.parseIdVar(true, nil)
			if !p.match(tokens.L_PAREN) {
				return this
			}

			expression := p.parseNumber()
			p.matchRParen()
			return p.expr(exp.New(exp.ColumnPrefix, "this", anyOrNil(this), "expression", anyOrNil(expression)))
		},

		// _parse_charset_name
		//
		// Preserve quoting when a charset name has characters that require it
		// (e.g. spaces, as allowed for custom XML-registered charsets). Safe
		// names unwrap to a bare Var so roundtrips remain minimal.
		ParseCharsetName: func(p *Parser) *exp.Expression {
			identifier := p.parseIdentifier()
			if identifier != nil {
				if name := identifier.Name(); mysqlSafeIdentifier(name) {
					return exp.New(exp.Var, "this", name)
				}
				return identifier
			}
			return p.parseVar(false, map[tokens.TokenType]bool{tokens.BINARY: true}, false)
		},

		// _parse_type
		ParseType: func(p *Parser, parseInterval, fallbackToIdentifier bool) *exp.Expression {
			// mysql binary is special and can work anywhere, even in order by operations
			// it operates like a no paren func
			if p.matchNA(tokens.BINARY) {
				dataType := p.parseTypes(true, false, false, false)

				if dataType.Is(exp.DataType) {
					return p.expr(exp.New(exp.Cast, "this", anyOrNil(p.parseColumn()), "to", dataType))
				}
			}

			return p.parseTypeBase(parseInterval, fallbackToIdentifier)
		},

		// _parse_primary_key
		ParsePrimaryKey: func(p *Parser, wrappedOptional, inProps, namedPrimaryKey bool) *exp.Expression {
			return p.parsePrimaryKeyBase(wrappedOptional, inProps, true)
		},
	})
}

// _parse_alter_table_modify(rename=False)
func (p *Parser) mysqlParseAlterTableModify(rename bool) *exp.Expression {
	// MODIFY [COLUMN]            col_name      column_definition [FIRST | AFTER col_name]
	// CHANGE [COLUMN] old_col_name new_col_name column_definition [FIRST | AFTER col_name]
	p.match(tokens.COLUMN)

	column := p.parseField(true, nil, false)
	if column == nil {
		return nil
	}

	var renameFrom *exp.Expression
	if rename {
		renameFrom = column
		column = p.parseField(true, nil, false)
		if column == nil {
			return nil
		}
	}

	columnDef := p.parseColumnDef(column, true)
	if !columnDef.Is(exp.ColumnDef) {
		return nil
	}

	return p.expr(exp.New(exp.ModifyColumn, "this", columnDef, "rename_from", anyOrNil(renameFrom)))
}

// _parse_index_constraint(kind=None) — "" encodes Python None.
func (p *Parser) mysqlParseIndexConstraint(kind string) *exp.Expression {
	if kind != "" {
		p.matchTexts(map[string]bool{"INDEX": true, "KEY": true})
	}

	this := p.parseIdVar(false, nil)
	var indexType any
	if p.match(tokens.USING) && p.advanceAny(false).Valid() {
		indexType = p.prev.Text
	}
	expressions := p.parseWrappedCSV(func(pp *Parser) *exp.Expression {
		return pp.parseOrdered(nil)
	}, tokens.COMMA, false)

	options := []any{}
	for {
		var opt *exp.Expression
		if p.matchTextSeq("KEY_BLOCK_SIZE") {
			p.match(tokens.EQ)
			opt = exp.New(exp.IndexConstraintOption, "key_block_size", anyOrNil(p.parseNumber()))
		} else if p.match(tokens.USING) {
			var using any
			if p.advanceAny(false).Valid() {
				using = p.prev.Text
			}
			opt = exp.New(exp.IndexConstraintOption, "using", using)
		} else if p.matchTextSeq("WITH", "PARSER") {
			opt = exp.New(exp.IndexConstraintOption, "parser", anyOrNil(p.parseVar(true, nil, false)))
		} else if p.match(tokens.COMMENT) {
			opt = exp.New(exp.IndexConstraintOption, "comment", anyOrNil(p.parseString()))
		} else if p.matchTextSeq("VISIBLE") {
			opt = exp.New(exp.IndexConstraintOption, "visible", true)
		} else if p.matchTextSeq("INVISIBLE") {
			opt = exp.New(exp.IndexConstraintOption, "visible", false)
		} else if p.matchTextSeq("ENGINE_ATTRIBUTE") {
			p.match(tokens.EQ)
			opt = exp.New(exp.IndexConstraintOption, "engine_attr", anyOrNil(p.parseString()))
		} else if p.matchTextSeq("SECONDARY_ENGINE_ATTRIBUTE") {
			p.match(tokens.EQ)
			opt = exp.New(exp.IndexConstraintOption, "secondary_engine_attr", anyOrNil(p.parseString()))
		}

		if opt == nil {
			break
		}

		options = append(options, opt)
	}

	return p.expr(exp.New(exp.IndexColumnConstraint,
		"this", anyOrNil(this),
		"expressions", exp.ToList(expressions),
		"kind", stringOrNil(kind),
		"index_type", indexType,
		"options", options,
	))
}

// _parse_show (base parser method; SHOW is a statement only for MySQL-family
// dialects, so the dispatch lives here).
func (p *Parser) mysqlParseShow() *exp.Expression {
	key := p.findParserKey(newWordTrie(p.settings.ShowParsersKeys))
	if key != "" && p.over != nil && p.over.ShowParsers != nil {
		if f, ok := p.over.ShowParsers[key]; ok {
			return f(p)
		}
	}
	return p.parseAsCommand(p.prev)
}

// _parse_show_mysql(this, target=False, full=None, global_=None)
func (p *Parser) mysqlParseShowMysql(this string, target any, full any, global_ any) *exp.Expression {
	var json any
	if p.matchTextSeq("JSON") {
		json = true
	}

	var targetID *exp.Expression
	if truthy(target) {
		if s, ok := target.(string); ok {
			p.matchTextSeq(strings.Split(s, " ")...)
		}
		targetID = p.parseIdVar(true, nil)
	}

	index := p.index
	var log *exp.Expression
	if p.matchTextSeq("IN") {
		log = p.parseString()
		if log == nil {
			p.retreat(index)
		}
	}

	var position, db *exp.Expression
	if this == "BINLOG EVENTS" || this == "RELAYLOG EVENTS" {
		if p.matchTextSeq("FROM") {
			position = p.parseNumber()
		}
	} else {
		if p.match(tokens.FROM) || p.matchTextSeq("IN") {
			db = p.parseIdVar(true, nil)
		} else if p.match(tokens.DOT) {
			db = targetID
			targetID = p.parseIdVar(true, nil)
		}
	}

	var channel *exp.Expression
	if p.matchTextSeq("FOR", "CHANNEL") {
		channel = p.parseIdVar(true, nil)
	}

	var like *exp.Expression
	if p.matchTextSeq("LIKE") {
		like = p.parseString()
	}
	where := p.parseWhere(false)

	var types any
	var query, offset, limit *exp.Expression
	if this == "PROFILE" {
		types = exp.ToList(p.parseCSV(func(pp *Parser) *exp.Expression {
			return pp.parseVarFromOptions(mysqlProfileTypes, true)
		}))
		if p.matchTextSeq("FOR", "QUERY") {
			query = p.parseNumber()
		}
		if p.matchTextSeq("OFFSET") {
			offset = p.parseNumber()
		}
		if p.matchTextSeq("LIMIT") {
			limit = p.parseNumber()
		}
	} else {
		offset, limit = p.mysqlParseOldstyleLimit()
	}

	var mutex any
	if p.matchTextSeq("MUTEX") {
		mutex = true
	}
	if p.matchTextSeq("STATUS") {
		mutex = false
	}

	var forTable *exp.Expression
	if p.matchTextSeq("FOR", "TABLE") {
		forTable = p.parseIdVar(true, nil)
	}
	var forGroup *exp.Expression
	if p.matchTextSeq("FOR", "GROUP") {
		forGroup = p.parseString()
	}
	var forUser *exp.Expression
	if p.matchTextSeq("FOR", "USER") {
		forUser = p.parseString()
	}
	var forRole *exp.Expression
	if p.matchTextSeq("FOR", "ROLE") {
		forRole = p.parseString()
	}
	var intoOutfile *exp.Expression
	if p.matchTextSeq("INTO", "OUTFILE") {
		intoOutfile = p.parseString()
	}

	return p.expr(exp.New(exp.Show,
		"this", this,
		"target", anyOrNil(targetID),
		"full", full,
		"log", anyOrNil(log),
		"position", anyOrNil(position),
		"db", anyOrNil(db),
		"channel", anyOrNil(channel),
		"like", anyOrNil(like),
		"where", anyOrNil(where),
		"types", types,
		"query", anyOrNil(query),
		"offset", anyOrNil(offset),
		"limit", anyOrNil(limit),
		"mutex", mutex,
		"for_table", anyOrNil(forTable),
		"for_group", anyOrNil(forGroup),
		"for_user", anyOrNil(forUser),
		"for_role", anyOrNil(forRole),
		"into_outfile", anyOrNil(intoOutfile),
		"json", json,
		"global_", global_,
	))
}

// _parse_oldstyle_limit
func (p *Parser) mysqlParseOldstyleLimit() (*exp.Expression, *exp.Expression) {
	var limit, offset *exp.Expression
	if p.matchTextSeq("LIMIT") {
		parts := p.parseCSV((*Parser).parseNumber)
		if len(parts) == 1 {
			limit = parts[0]
		} else if len(parts) == 2 {
			limit = parts[1]
			offset = parts[0]
		}
	}

	return offset, limit
}

// _parse_set_item_charset
func (p *Parser) mysqlParseSetItemCharset(kind string) *exp.Expression {
	this := p.parseString()
	if this == nil {
		this = p.parseUnquotedField()
	}
	return p.expr(exp.New(exp.SetItem, "this", anyOrNil(this), "kind", kind))
}

// _parse_set_item_names
func (p *Parser) mysqlParseSetItemNames() *exp.Expression {
	charset := p.parseString()
	if charset == nil {
		charset = p.parseUnquotedField()
	}
	var collate *exp.Expression
	if p.matchTextSeq("COLLATE") {
		collate = p.parseString()
		if collate == nil {
			collate = p.parseUnquotedField()
		}
	}

	return p.expr(exp.New(exp.SetItem, "this", anyOrNil(charset), "collate", anyOrNil(collate), "kind", "NAMES"))
}

// _parse_alter_table_alter_index
func (p *Parser) mysqlParseAlterTableAlterIndex() *exp.Expression {
	index := p.parseField(true, nil, false)

	var visible any
	if p.matchTextSeq("VISIBLE") {
		visible = true
	} else if p.matchTextSeq("INVISIBLE") {
		visible = false
	}

	return p.expr(exp.New(exp.AlterIndex, "this", anyOrNil(index), "visible", visible))
}

// _parse_partition_property — returns an *exp.Expression, nil, or a []any of
// expressions (the bare Doris/Starrocks form).
func (p *Parser) mysqlParsePartitionProperty() any {
	var partitionKind exp.Kind
	var valueParser func(*Parser) *exp.Expression

	if p.matchTextSeq("RANGE") {
		partitionKind = exp.PartitionByRangeProperty
		valueParser = (*Parser).mysqlPartitionRangeValue
	} else if p.matchTextSeq("LIST") {
		partitionKind = exp.PartitionByListProperty
		valueParser = (*Parser).mysqlParsePartitionListValue
	}

	if valueParser == nil {
		return nil
	}

	partitionExpressions := p.parseWrappedCSV((*Parser).parseAssignment, tokens.COMMA, false)

	// For Doris and Starrocks
	if !p.matchTextSeqNA("(", "PARTITION") {
		return exp.ToList(partitionExpressions)
	}

	createExpressions := p.parseWrappedCSV(valueParser, tokens.COMMA, false)

	return p.expr(exp.New(partitionKind,
		"partition_expressions", exp.ToList(partitionExpressions),
		"create_expressions", exp.ToList(createExpressions),
	))
}

// mysqlPartitionRangeValue dispatches _parse_partition_range_value to a
// dialect override (Doris) or MySQL's implementation.
func (p *Parser) mysqlPartitionRangeValue() *exp.Expression {
	if p.over != nil && p.over.ParsePartitionRangeValue != nil {
		return p.over.ParsePartitionRangeValue(p)
	}
	return p.mysqlParsePartitionRangeValue()
}

// _parse_partition_range_value
func (p *Parser) mysqlParsePartitionRangeValue() *exp.Expression {
	p.matchTextSeq("PARTITION")
	name := p.parseIdVar(true, nil)

	if !p.matchTextSeq("VALUES", "LESS", "THAN") {
		return name
	}

	values := p.parseWrappedCSV((*Parser).parseExpression, tokens.COMMA, false)

	if len(values) == 1 && values[0].Is(exp.Column) && strings.ToUpper(values[0].Name()) == "MAXVALUE" {
		values = []*exp.Expression{exp.NewVar("MAXVALUE")}
	}

	partRange := p.expr(exp.New(exp.PartitionRange, "this", anyOrNil(name), "expressions", exp.ToList(values)))
	return p.expr(exp.New(exp.Partition, "expressions", []any{partRange}))
}

// _parse_partition_list_value
func (p *Parser) mysqlParsePartitionListValue() *exp.Expression {
	p.matchTextSeq("PARTITION")
	name := p.parseIdVar(true, nil)
	p.matchTextSeq("VALUES", "IN")
	values := p.parseWrappedCSV((*Parser).parseExpression, tokens.COMMA, false)
	partList := p.expr(exp.New(exp.PartitionList, "this", anyOrNil(name), "expressions", exp.ToList(values)))
	return p.expr(exp.New(exp.Partition, "expressions", []any{partList}))
}

// _parse_json_value (base parser method; only reachable through MySQL-family
// FUNCTION_PARSERS, so it lives here).
func (p *Parser) mysqlParseJSONValue() *exp.Expression {
	this := p.parseBitwise()
	p.match(tokens.COMMA)
	path := p.parseBitwise()

	var returning *exp.Expression
	if p.match(tokens.RETURNING) {
		returning = p.parseType(true, false)
	}

	return p.expr(exp.New(exp.JSONValue,
		"this", anyOrNil(this),
		"path", anyOrNil(p.toJSONPath(path)),
		"returning", anyOrNil(returning),
		"on_condition", anyOrNil(p.mysqlParseOnCondition()),
	))
}

// _parse_on_condition (base parser method, see mysqlParseJSONValue).
func (p *Parser) mysqlParseOnCondition() *exp.Expression {
	values := make([]string, 0, len(p.settings.OnConditionTokens))
	for v := range p.settings.OnConditionTokens {
		values = append(values, v)
	}
	sort.Strings(values)

	// MySQL uses "X ON EMPTY Y ON ERROR" (e.g. JSON_VALUE) while Oracle uses the opposite (e.g. JSON_EXISTS)
	var empty, errorVal any
	if p.flags.OnConditionEmptyBeforeError {
		empty = p.parseOnHandling("EMPTY", values...)
		errorVal = p.parseOnHandling("ERROR", values...)
	} else {
		errorVal = p.parseOnHandling("ERROR", values...)
		empty = p.parseOnHandling("EMPTY", values...)
	}

	null := p.parseOnHandling("NULL", values...)

	if !truthy(empty) && !truthy(errorVal) && !truthy(null) {
		return nil
	}

	return p.expr(exp.New(exp.OnCondition, "empty", empty, "error", errorVal, "null", null))
}
