// Port of sqlglot/parsers/singlestore.py (SingleStoreParser, extending
// MySQLParser). Only functions are ported; all class-level data lives in the
// generated settings.

package parser

import (
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/dialect"
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// cast_to_time6
func singlestoreCastToTime6(expression any, timeType exp.DType) *exp.Expression {
	return exp.New(exp.Cast,
		"this", expression,
		"to", exp.New(exp.DataType,
			"this", timeType,
			"expressions", []any{exp.New(exp.DataTypeParam, "this", literalNumber("6"))},
		),
	)
}

// VECTOR_TYPE_ALIASES (SingleStore dialect-level data)
var singlestoreVectorTypeAliases = map[string]string{
	"I8":  "TINYINT",
	"I16": "SMALLINT",
	"I32": "INT",
	"I64": "BIGINT",
	"F32": "FLOAT",
	"F64": "DOUBLE",
}

// mysqlFormatTimeExpr mirrors MySQL.format_time(expression).
func singlestoreMySQLFormatTime(expression any) any {
	return dlhFormatTime(dialect.FlagsFor("mysql"), expression)
}

// singlestoreTimeToStrTime6 builds the cast-to-TIME(6) TimeToStr used by the
// HOUR/MICROSECOND/SECOND/MINUTE builders: the first argument is converted to
// TIME(6) because exp.TimeToStr is converted to DATE_FORMAT, which interprets
// the first argument as DATETIME and fails to parse string literals like
// '12:05:47' without a date part.
func singlestoreTimeToStrTime6(arg any, format string) *exp.Expression {
	return exp.New(exp.TimeToStr,
		"this", singlestoreCastToTime6(arg, exp.DTypeTIME),
		"format", singlestoreMySQLFormatTime(literalString(format)),
	)
}

func singlestoreIntCast(this *exp.Expression) *exp.Expression {
	return exp.NewCast(this, exp.New(exp.DataType, "this", exp.DTypeINT))
}

func init() {
	RegisterDialectExtending("singlestore", "mysql", &Overrides{
		Functions: map[string]func(p *Parser, args []any) *exp.Expression{
			"TO_DATE":      buildFormattedTime(exp.TsOrDsToDate, "", nil),
			"TO_TIMESTAMP": buildFormattedTime(exp.StrToTime, "", nil),
			"TO_CHAR":      buildFormattedTime(exp.ToChar, "", nil),
			"STR_TO_DATE":  buildFormattedTime(exp.StrToDate, "mysql", nil),
			"DATE_FORMAT":  buildFormattedTime(exp.TimeToStr, "mysql", nil),
			"TIME_FORMAT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.TimeToStr,
					"this", singlestoreCastToTime6(seqGetA(args, 0), exp.DTypeTIME),
					"format", singlestoreMySQLFormatTime(asExpr(seqGetA(args, 1))),
				)
			},
			"HOUR": func(p *Parser, args []any) *exp.Expression {
				return singlestoreIntCast(singlestoreTimeToStrTime6(seqGetA(args, 0), "%k"))
			},
			"MICROSECOND": func(p *Parser, args []any) *exp.Expression {
				return singlestoreIntCast(singlestoreTimeToStrTime6(seqGetA(args, 0), "%f"))
			},
			"SECOND": func(p *Parser, args []any) *exp.Expression {
				return singlestoreIntCast(singlestoreTimeToStrTime6(seqGetA(args, 0), "%s"))
			},
			"MINUTE": func(p *Parser, args []any) *exp.Expression {
				return singlestoreIntCast(singlestoreTimeToStrTime6(seqGetA(args, 0), "%i"))
			},
			"MONTHNAME": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.TimeToStr,
					"this", seqGetA(args, 0),
					"format", singlestoreMySQLFormatTime(literalString("%M")),
				)
			},
			"WEEKDAY": func(p *Parser, args []any) *exp.Expression {
				dayOfWeek := exp.New(exp.DayOfWeek, "this", seqGetA(args, 0))
				paren := exp.New(exp.Paren, "this", exp.New(exp.Add,
					"this", dayOfWeek, "expression", literalNumber("5")))
				return exp.New(exp.Mod, "this", paren, "expression", literalNumber("7"))
			},
			"FROM_UNIXTIME": buildFormattedTime(exp.UnixToTime, "mysql", nil),
			"TIME_BUCKET": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.DateBin,
					"this", seqGetA(args, 0),
					"expression", seqGetA(args, 1),
					"origin", seqGetA(args, 2),
				)
			},
			"BSON_EXTRACT_BSON":   buildJSONExtractPath(exp.JSONBExtract, true, false, nil),
			"BSON_EXTRACT_STRING": buildJSONExtractPath(exp.JSONBExtractScalar, true, false, "STRING"),
			"BSON_EXTRACT_DOUBLE": buildJSONExtractPath(exp.JSONBExtractScalar, true, false, "DOUBLE"),
			"BSON_EXTRACT_BIGINT": buildJSONExtractPath(exp.JSONBExtractScalar, true, false, "BIGINT"),
			"JSON_EXTRACT_JSON":   buildJSONExtractPath(exp.JSONExtract, true, false, nil),
			"JSON_EXTRACT_STRING": buildJSONExtractPath(exp.JSONExtractScalar, true, false, "STRING"),
			"JSON_EXTRACT_DOUBLE": buildJSONExtractPath(exp.JSONExtractScalar, true, false, "DOUBLE"),
			"JSON_EXTRACT_BIGINT": buildJSONExtractPath(exp.JSONExtractScalar, true, false, "BIGINT"),
			"JSON_ARRAY_CONTAINS_STRING": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.JSONArrayContains,
					"this", seqGetA(args, 1), "expression", seqGetA(args, 0), "json_type", "STRING")
			},
			"JSON_ARRAY_CONTAINS_DOUBLE": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.JSONArrayContains,
					"this", seqGetA(args, 1), "expression", seqGetA(args, 0), "json_type", "DOUBLE")
			},
			"JSON_ARRAY_CONTAINS_JSON": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.JSONArrayContains,
					"this", seqGetA(args, 1), "expression", seqGetA(args, 0), "json_type", "JSON")
			},
			"JSON_KEYS": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.JSONKeys, "this", seqGetA(args, 0), "expressions", sliceFrom(args, 1))
			},
			"JSON_BUILD_ARRAY": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.JSONArray, "expressions", args)
			},
			"JSON_BUILD_OBJECT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.JSONObject, "expressions", args)
			},
			"DAYNAME": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.TimeToStr,
					"this", seqGetA(args, 0),
					"format", singlestoreMySQLFormatTime(literalString("%W")),
				)
			},
			"TIMESTAMPDIFF": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.TimestampDiff,
					"this", seqGetA(args, 2),
					"expression", seqGetA(args, 1),
					"unit", seqGetA(args, 0),
				)
			},
			"APPROX_PERCENTILE": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.ApproxQuantile,
					"this", seqGetA(args, 0),
					"quantile", seqGetA(args, 1),
					"error_tolerance", seqGetA(args, 2),
				)
			},
			"REGEXP_MATCH": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.RegexpExtractAll,
					"this", seqGetA(args, 0),
					"expression", seqGetA(args, 1),
					"parameters", seqGetA(args, 2),
				)
			},
			"REGEXP_SUBSTR": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.RegexpExtract,
					"this", seqGetA(args, 0),
					"expression", seqGetA(args, 1),
					"position", seqGetA(args, 2),
					"occurrence", seqGetA(args, 3),
					"parameters", seqGetA(args, 4),
				)
			},
			"REDUCE": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Reduce,
					"initial", seqGetA(args, 0),
					"this", seqGetA(args, 1),
					"merge", seqGetA(args, 2),
				)
			},
		},

		FunctionParsers: map[string]func(p *Parser) *exp.Expression{
			"JSON_AGG": func(p *Parser) *exp.Expression {
				return exp.New(exp.JSONArrayAgg,
					"this", anyOrNil(p.parseTerm()),
					"order", anyOrNil(p.parseOrder(nil, false)),
				)
			},
		},

		ColumnOperators: map[tokens.TokenType]func(p *Parser, this, field *exp.Expression) *exp.Expression{
			tokens.COLON_GT: func(p *Parser, this, to *exp.Expression) *exp.Expression {
				return p.expr(exp.New(exp.Cast, "this", anyOrNil(this), "to", anyOrNil(to)))
			},
			tokens.NCOLON_GT: func(p *Parser, this, to *exp.Expression) *exp.Expression {
				return p.expr(exp.New(exp.TryCast, "this", anyOrNil(this), "to", anyOrNil(to)))
			},
			tokens.DCOLON: func(p *Parser, this, path *exp.Expression) *exp.Expression {
				return buildJSONExtractPath(exp.JSONExtract, true, false, nil)(p,
					[]any{this, literalString(path.Name())})
			},
			tokens.DCOLONDOLLAR: func(p *Parser, this, path *exp.Expression) *exp.Expression {
				return buildJSONExtractPath(exp.JSONExtractScalar, true, false, "STRING")(p,
					[]any{this, literalString(path.Name())})
			},
			tokens.DCOLONPERCENT: func(p *Parser, this, path *exp.Expression) *exp.Expression {
				return buildJSONExtractPath(exp.JSONExtractScalar, true, false, "DOUBLE")(p,
					[]any{this, literalString(path.Name())})
			},
			tokens.DCOLONQMARK: func(p *Parser, this, path *exp.Expression) *exp.Expression {
				return p.expr(exp.New(exp.JSONExists,
					"this", anyOrNil(this),
					"path", path.Name(),
					"from_dcolonqmark", true,
				))
			},
		},

		ShowParsers: map[string]func(p *Parser) *exp.Expression{
			"AGGREGATES":                        mysqlShowParser("AGGREGATES", false, nil, nil),
			"CDC EXTRACTOR POOL":                mysqlShowParser("CDC EXTRACTOR POOL", false, nil, nil),
			"CREATE AGGREGATE":                  mysqlShowParser("CREATE AGGREGATE", true, nil, nil),
			"CREATE PIPELINE":                   mysqlShowParser("CREATE PIPELINE", true, nil, nil),
			"CREATE PROJECTION":                 mysqlShowParser("CREATE PROJECTION", true, nil, nil),
			"DATABASE STATUS":                   mysqlShowParser("DATABASE STATUS", false, nil, nil),
			"DISTRIBUTED_PLANCACHE STATUS":      mysqlShowParser("DISTRIBUTED_PLANCACHE STATUS", false, nil, nil),
			"FULLTEXT SERVICE METRICS LOCAL":    mysqlShowParser("FULLTEXT SERVICE METRICS LOCAL", false, nil, nil),
			"FULLTEXT SERVICE METRICS FOR NODE": mysqlShowParser("FULLTEXT SERVICE METRICS FOR NODE", true, nil, nil),
			"FULLTEXT SERVICE STATUS":           mysqlShowParser("FULLTEXT SERVICE STATUS", false, nil, nil),
			"FUNCTIONS":                         mysqlShowParser("FUNCTIONS", false, nil, nil),
			"GROUPS":                            mysqlShowParser("GROUPS", false, nil, nil),
			"GROUPS FOR ROLE":                   mysqlShowParser("GROUPS FOR ROLE", true, nil, nil),
			"GROUPS FOR USER":                   mysqlShowParser("GROUPS FOR USER", true, nil, nil),
			"INDEXES":                           mysqlShowParser("INDEX", "FROM", nil, nil),
			"KEYS":                              mysqlShowParser("INDEX", "FROM", nil, nil),
			"LINKS":                             mysqlShowParser("LINKS", "ON", nil, nil),
			"LOAD ERRORS":                       mysqlShowParser("LOAD ERRORS", false, nil, nil),
			"LOAD WARNINGS":                     mysqlShowParser("LOAD WARNINGS", false, nil, nil),
			"PARTITIONS":                        mysqlShowParser("PARTITIONS", "ON", nil, nil),
			"PIPELINES":                         mysqlShowParser("PIPELINES", false, nil, nil),
			"PLAN":                              mysqlShowParser("PLAN", true, nil, nil),
			"PLANCACHE":                         mysqlShowParser("PLANCACHE", false, nil, nil),
			"PROCEDURES":                        mysqlShowParser("PROCEDURES", false, nil, nil),
			"PROJECTIONS":                       mysqlShowParser("PROJECTIONS", "ON TABLE", nil, nil),
			"REPLICATION STATUS":                mysqlShowParser("REPLICATION STATUS", false, nil, nil),
			"REPRODUCTION":                      mysqlShowParser("REPRODUCTION", false, nil, nil),
			"RESOURCE POOLS":                    mysqlShowParser("RESOURCE POOLS", false, nil, nil),
			"ROLES":                             mysqlShowParser("ROLES", false, nil, nil),
			"ROLES FOR USER":                    mysqlShowParser("ROLES FOR USER", true, nil, nil),
			"ROLES FOR GROUP":                   mysqlShowParser("ROLES FOR GROUP", true, nil, nil),
			"STATUS EXTENDED":                   mysqlShowParser("STATUS EXTENDED", false, nil, nil),
			"USERS":                             mysqlShowParser("USERS", false, nil, nil),
			"USERS FOR ROLE":                    mysqlShowParser("USERS FOR ROLE", true, nil, nil),
			"USERS FOR GROUP":                   mysqlShowParser("USERS FOR GROUP", true, nil, nil),
		},

		AlterParsers: map[string]func(p *Parser) any{
			"CHANGE": func(p *Parser) any {
				return anyOrNil(p.expr(exp.New(exp.RenameColumn,
					"this", anyOrNil(p.parseColumn()),
					"to", anyOrNil(p.parseColumn()),
				)))
			},
		},

		// _parse_vector_expressions
		ParseVectorExpressions: func(p *Parser, expressions []*exp.Expression) []*exp.Expression {
			typeName := strings.ToUpper(expressions[1].Name())
			if alias, ok := singlestoreVectorTypeAliases[typeName]; ok {
				typeName = alias
			}

			return []*exp.Expression{
				exp.New(exp.DataType, "this", exp.DType(typeName)),
				expressions[0],
			}
		},
	})
}
