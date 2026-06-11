// Port of sqlglot/parsers/hive.py (HiveParser overrides). Only
// functions/lambdas are ported; all class-level data lives in the generated
// settings tables.

package parser

import (
	"fmt"
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// build_with_ignore_nulls
func hiveBuildWithIgnoreNulls(kind exp.Kind) func(p *Parser, args []any) *exp.Expression {
	return func(p *Parser, args []any) *exp.Expression {
		this := exp.New(kind, "this", seqGetA(args, 0))
		second := asExpr(seqGetA(args, 1))
		// seq_get(args, 1) == exp.true()
		if second != nil && second.IsExactly(exp.Boolean) && second.GetBool("this") {
			return exp.New(exp.IgnoreNulls, "this", this)
		}
		return this
	}
}

// _build_to_date
func hiveBuildToDate(p *Parser, args []any) *exp.Expression {
	expr := buildFormattedTime(exp.TsOrDsToDate, "", nil)(p, args)
	expr.Set("safe", true)
	return expr
}

// _build_named_struct: map named_struct('k', v, ...) to exp.Struct so
// _annotate_struct sees it.
func hiveBuildNamedStruct(p *Parser, args []any) *exp.Expression {
	var expressions []any
	for i := 0; i+1 < len(args); i += 2 {
		key := asExpr(args[i])
		value := args[i+1]
		expressions = append(expressions, exp.New(exp.PropertyEQ,
			"this", exp.ToIdentifier(key.Name(), nil),
			"expression", value,
		))
	}
	return exp.New(exp.Struct, "expressions", expressions)
}

// hiveWrapBinary mirrors expressions._wrap(expression, Binary) used by the
// arithmetic operator overloads.
func hiveWrapBinary(e *exp.Expression) *exp.Expression {
	if e.Is(exp.Binary) {
		return exp.New(exp.Paren, "this", e)
	}
	return e
}

// _build_date_add (DATE_SUB)
func hiveBuildDateSub(p *Parser, args []any) *exp.Expression {
	expression := asExpr(seqGetA(args, 1))
	var exprArg any
	if expression != nil {
		// expression * -1
		exprArg = exp.New(exp.Mul, "this", hiveWrapBinary(expression), "expression", literalNumber("-1"))
	}
	return exp.New(exp.TsOrDsAdd,
		"this", seqGetA(args, 0),
		"expression", exprArg,
		"unit", literalString("DAY"),
	)
}

// _parse_transform
func hiveParseTransform(p *Parser) *exp.Expression {
	if !p.matchNA(tokens.L_PAREN) {
		p.retreat(p.index - 1)
		return nil
	}

	args := p.parseWrappedCSV(func(pp *Parser) *exp.Expression { return pp.parseLambda(false) }, tokens.COMMA, false)
	rowFormatBefore := p.parseRowFormat(true)

	var recordWriter *exp.Expression
	if p.matchTextSeq("RECORDWRITER") {
		recordWriter = p.parseString()
	}

	if !p.match(tokens.USING) {
		return exp.FromArgList(exp.Transform, exp.ToList(args))
	}

	commandScript := p.parseString()

	p.match(tokens.ALIAS)
	schema := p.parseSchema(nil)

	rowFormatAfter := p.parseRowFormat(true)
	var recordReader *exp.Expression
	if p.matchTextSeq("RECORDREADER") {
		recordReader = p.parseString()
	}

	return p.expr(exp.New(exp.QueryTransform,
		"expressions", exp.ToList(args),
		"command_script", commandScript,
		"schema", anyOrNil(schema),
		"row_format_before", anyOrNil(rowFormatBefore),
		"record_writer", anyOrNil(recordWriter),
		"row_format_after", anyOrNil(rowFormatAfter),
		"record_reader", anyOrNil(recordReader),
	))
}

// _parse_quantile_function
func hiveParseQuantileFunction(p *Parser, kind exp.Kind) *exp.Expression {
	var firstArg *exp.Expression
	if p.match(tokens.DISTINCT) {
		firstArg = p.expr(exp.New(exp.Distinct, "expressions", []any{p.parseLambda(false)}))
	} else {
		p.match(tokens.ALL)
		firstArg = p.parseLambda(false)
	}

	args := []any{anyOrNil(firstArg)}
	if p.match(tokens.COMMA) {
		for _, arg := range p.parseFunctionArgs(false) {
			args = append(args, arg)
		}
	}

	return exp.FromArgList(kind, args)
}

// hiveIsCharVarchar mirrors node.is_type("char", "varchar").
func hiveIsCharVarchar(node *exp.Expression) bool {
	dt, ok := node.Get("this").(exp.DType)
	return ok && (dt == exp.DTypeCHAR || dt == exp.DTypeVARCHAR)
}

// _parse_types: Spark (and most likely Hive) treats casts to CHAR(length) and
// VARCHAR(length) as casts to STRING in all contexts except for schema
// definitions, so we need to drop the length to transpile correctly.
func hiveParseTypes(p *Parser, checkFunc, schema, allowIdentifiers, withCollation bool) *exp.Expression {
	this := p.parseTypesBase(checkFunc, schema, allowIdentifiers, withCollation)

	if this != nil && !schema {
		return this.Transform(func(node *exp.Expression) *exp.Expression {
			if node.Is(exp.DataType) && hiveIsCharVarchar(node) {
				node.Set("this", exp.DTypeTEXT)
				node.Set("expressions", nil)
			}
			return node
		}, false)
	}

	return this
}

// _parse_alter_table_change (changeColumnAlterSyntax mirrors the
// CHANGE_COLUMN_ALTER_SYNTAX parser class flag: false in Hive, true from
// Spark2 on).
func hiveParseAlterTableChange(p *Parser, changeColumnAlterSyntax bool) *exp.Expression {
	p.match(tokens.COLUMN)
	this := p.parseField(true, nil, false)

	if changeColumnAlterSyntax && p.matchTextSeq("TYPE") {
		return p.expr(exp.New(exp.AlterColumn, "this", this, "dtype", p.parseTypes(false, true, true, false)))
	}

	columnNew := p.parseField(true, nil, false)
	dtype := p.parseTypes(false, true, true, false)

	var comment any = false
	if p.match(tokens.COMMENT) {
		comment = anyOrNil(p.parseString())
	}

	if this == nil || columnNew == nil || dtype == nil {
		p.raiseError("Expected 'CHANGE COLUMN' to be followed by 'column_name' 'column_name' 'data_type'", nil)
	}

	return p.expr(exp.New(exp.AlterColumn,
		"this", this,
		"rename_to", columnNew,
		"dtype", dtype,
		"comment", comment,
	))
}

// _parse_using_property
func hiveParseUsingProperty(p *Parser) *exp.Expression {
	if p.matchTexts(map[string]bool{"JAR": true, "FILE": true, "ARCHIVE": true}) {
		kind := strings.ToUpper(p.prev.Text)
		return exp.New(exp.UsingProperty, "this", p.parseString(), "kind", kind)
	}

	return p.propertyAssignment(exp.FileFormatProperty)
}

// _parse_partition_and_order
func hiveParsePartitionAndOrder(p *Parser) ([]*exp.Expression, *exp.Expression) {
	var partition []*exp.Expression
	if p.matchSet(map[tokens.TokenType]bool{tokens.PARTITION_BY: true, tokens.DISTRIBUTE_BY: true}) {
		partition = p.parseCSV(func(pp *Parser) *exp.Expression { return pp.parseAssignment() })
	}
	return partition, p.parseOrder(nil, p.match(tokens.SORT_BY))
}

// _parse_parameter
func hiveParseParameter(p *Parser) *exp.Expression {
	p.match(tokens.L_BRACE)
	this := p.parseIdentifier()
	if this == nil {
		this = p.parsePrimaryOrVar()
	}

	var expression any = false
	if p.match(tokens.COLON) {
		e := p.parseIdentifier()
		if e == nil {
			e = p.parsePrimaryOrVar()
		}
		expression = anyOrNil(e)
	}

	p.match(tokens.R_BRACE)
	return p.expr(exp.New(exp.Parameter, "this", this, "expression", expression))
}

// _to_prop_eq
func hiveToPropEq(p *Parser, expression *exp.Expression, index int) *exp.Expression {
	if expression.IsStar() {
		return expression
	}

	var key *exp.Expression
	if expression.Is(exp.Column) {
		key = expression.This()
	} else {
		key = exp.ToIdentifier(fmt.Sprintf("col%d", index+1), nil)
	}

	return p.expr(exp.New(exp.PropertyEQ, "this", key, "expression", expression))
}

func init() {
	RegisterDialect("hive", &Overrides{
		// FUNCTION_PARSERS
		FunctionParsers: map[string]func(p *Parser) *exp.Expression{
			"PERCENTILE": func(p *Parser) *exp.Expression {
				return hiveParseQuantileFunction(p, exp.Quantile)
			},
			"PERCENTILE_APPROX": func(p *Parser) *exp.Expression {
				return hiveParseQuantileFunction(p, exp.ApproxQuantile)
			},
		},

		// FUNCTIONS
		Functions: map[string]func(p *Parser, args []any) *exp.Expression{
			"COLLECT_LIST": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.ArrayAgg, "this", seqGetA(args, 0), "nulls_excluded", true)
			},
			"DATE_ADD": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.TsOrDsAdd,
					"this", seqGetA(args, 0),
					"expression", seqGetA(args, 1),
					"unit", literalString("DAY"),
				)
			},
			"DATE_FORMAT": func(p *Parser, args []any) *exp.Expression {
				return buildFormattedTime(exp.TimeToStr, "", nil)(p, []any{
					exp.New(exp.TimeStrToTime, "this", seqGetA(args, 0)),
					seqGetA(args, 1),
				})
			},
			"DATE_SUB": hiveBuildDateSub,
			"DATEDIFF": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.DateDiff,
					"this", exp.New(exp.TsOrDsToDate, "this", seqGetA(args, 0)),
					"expression", exp.New(exp.TsOrDsToDate, "this", seqGetA(args, 1)),
				)
			},
			"DAY": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Day, "this", exp.New(exp.TsOrDsToDate, "this", seqGetA(args, 0)))
			},
			"FIRST":         hiveBuildWithIgnoreNulls(exp.First),
			"FIRST_VALUE":   hiveBuildWithIgnoreNulls(exp.FirstValue),
			"FROM_UNIXTIME": buildFormattedTime(exp.UnixToStr, "", true),
			"GET_JSON_OBJECT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.JSONExtractScalar,
					"this", seqGetA(args, 0),
					"expression", p.toJSONPath(asExpr(seqGetA(args, 1))),
				)
			},
			"LAST":       hiveBuildWithIgnoreNulls(exp.Last),
			"LAST_VALUE": hiveBuildWithIgnoreNulls(exp.LastValue),
			"MAP": func(p *Parser, args []any) *exp.Expression {
				return p.buildVarMap(args)
			},
			"MONTH": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Month, "this", exp.FromArgList(exp.TsOrDsToDate, args))
			},
			"NAMED_STRUCT":       hiveBuildNamedStruct,
			"REGEXP_EXTRACT":     buildRegexpExtract(exp.RegexpExtract),
			"REGEXP_EXTRACT_ALL": buildRegexpExtract(exp.RegexpExtractAll),
			"STR_TO_MAP": func(p *Parser, args []any) *exp.Expression {
				var pairDelim any = asExpr(seqGetA(args, 1))
				if asExpr(pairDelim) == nil {
					pairDelim = literalString(",")
				}
				var keyValueDelim any = asExpr(seqGetA(args, 2))
				if asExpr(keyValueDelim) == nil {
					keyValueDelim = literalString(":")
				}
				return exp.New(exp.StrToMap,
					"this", seqGetA(args, 0),
					"pair_delim", pairDelim,
					"key_value_delim", keyValueDelim,
				)
			},
			"TO_DATE": hiveBuildToDate,
			"UNIX_TIMESTAMP": func(p *Parser, args []any) *exp.Expression {
				if len(args) == 0 {
					args = []any{exp.New(exp.CurrentTimestamp)}
				}
				return buildFormattedTime(exp.StrToUnix, "", true)(p, args)
			},
			"YEAR": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Year, "this", exp.FromArgList(exp.TsOrDsToDate, args))
			},
		},

		// NO_PAREN_FUNCTION_PARSERS
		NoParenFunctionParsers: map[string]func(p *Parser) *exp.Expression{
			"TRANSFORM": hiveParseTransform,
		},

		// PROPERTY_PARSERS
		PropertyParsers: map[string]func(p *Parser) any{
			"SERDEPROPERTIES": func(p *Parser) any {
				return exp.New(exp.SerdeProperties,
					"expressions", exp.ToList(p.parseWrappedCSV(func(pp *Parser) *exp.Expression {
						return pp.parseProperty()
					}, tokens.COMMA, false)))
			},
			"USING": func(p *Parser) any {
				return anyOrNil(hiveParseUsingProperty(p))
			},
		},

		// ALTER_PARSERS
		AlterParsers: map[string]func(p *Parser) any{
			"CHANGE": func(p *Parser) any {
				return anyOrNil(hiveParseAlterTableChange(p, false))
			},
		},

		// _parse_types
		ParseTypes: hiveParseTypes,

		// _parse_partition_and_order
		ParsePartitionAndOrder: hiveParsePartitionAndOrder,

		// _parse_parameter
		ParseParameter: hiveParseParameter,

		// _to_prop_eq
		ToPropEq: hiveToPropEq,
	})
}
