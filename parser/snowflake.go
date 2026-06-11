// Snowflake dialect parser overrides: a port of the functions/lambdas in
// Python sqlglot/parsers/snowflake.py. All class-level data (token sets,
// FUNCTIONS keys, SHOW_PARSERS keys, ...) is generated in settings_gen.go;
// only behavior is ported here.

package parser

import (
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/dialect"
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

// _build_approx_top_k
func snowflakeBuildApproxTopK(p *Parser, args []any) *exp.Expression {
	// Add default k=1 if only column is provided
	if len(args) == 1 {
		args = append(args, literalNumber("1"))
	}

	return exp.FromArgList(exp.ApproxTopK, args)
}

// _build_to_number
func snowflakeBuildToNumber(args []any, safe bool) *exp.Expression {
	secondArg := asExpr(seqGetA(args, 1))
	var fmtArg any
	var precision any
	var scale any
	if secondArg != nil && secondArg.IsNumber() {
		fmtArg = nil
		precision = secondArg
		scale = seqGetA(args, 2)
		if asExpr(scale) == nil {
			scale = literalNumber("0")
		}
	} else {
		fmtArg = anyOrNil(secondArg)
		precision = seqGetA(args, 2)
		if asExpr(precision) == nil {
			precision = literalNumber("38")
		}
		scale = seqGetA(args, 3)
		if asExpr(scale) == nil {
			scale = literalNumber("0")
		}
	}

	return exp.New(exp.ToNumber,
		"this", seqGetA(args, 0),
		"format", fmtArg,
		"precision", precision,
		"scale", scale,
		"safe", safe,
	)
}

// _build_date_from_parts
func snowflakeBuildDateFromParts(p *Parser, args []any) *exp.Expression {
	return exp.New(exp.DateFromParts,
		"year", seqGetA(args, 0),
		"month", seqGetA(args, 1),
		"day", seqGetA(args, 2),
		"allow_overflow", true,
	)
}

// TIMESTAMP_TYPES (timestamp types used in _build_datetime)
var snowflakeTimestampTypes = map[exp.DType]string{
	exp.DTypeTIMESTAMP:    "TO_TIMESTAMP",
	exp.DTypeTIMESTAMPLTZ: "TO_TIMESTAMP_LTZ",
	exp.DTypeTIMESTAMPNTZ: "TO_TIMESTAMP_NTZ",
	exp.DTypeTIMESTAMPTZ:  "TO_TIMESTAMP_TZ",
}

// snowflakeDataType mirrors DType.into_expr() for a bare type.
func snowflakeDataType(t exp.DType) *exp.Expression {
	return exp.New(exp.DataType, "this", t)
}

// _build_datetime
func snowflakeBuildDatetime(name string, kind exp.DType, safe bool) func(p *Parser, args []any) *exp.Expression {
	return func(p *Parser, args []any) *exp.Expression {
		value := asExpr(seqGetA(args, 0))
		scaleOrFmt := asExpr(seqGetA(args, 1))

		intValue := value != nil && dlhIsInt(value.Name())
		intScaleOrFmt := scaleOrFmt != nil && scaleOrFmt.IsNumber() && dlhIsInt(scaleOrFmt.Name())

		if value.Is(exp.Literal, exp.Neg) || (value != nil && scaleOrFmt != nil) {
			// Converts calls like `TO_TIME('01:02:03')` into casts
			if len(args) == 1 && value.IsString() && !intValue {
				var cast *exp.Expression
				if safe {
					cast = exp.New(exp.TryCast, "this", value, "to", snowflakeDataType(kind), "requires_string", true)
				} else {
					cast = castExpr(value, snowflakeDataType(kind))
				}
				if safe && kind == exp.DTypeDATE {
					cast.Set("probe_date_format", true)
				}
				return cast
			}

			// Handles `TO_TIMESTAMP(str, fmt)` and `TO_TIMESTAMP(num, scale)` as special
			// cases so we can transpile them, since they're relatively common
			if _, isTimestamp := snowflakeTimestampTypes[kind]; isTimestamp {
				if !safe && (intScaleOrFmt || (intValue && scaleOrFmt == nil)) {
					// TRY_TO_TIMESTAMP('integer') is not parsed into exp.UnixToTime as
					// it's not easily transpilable. Also, numeric-looking strings with
					// format strings (e.g., TO_TIMESTAMP('20240115', 'YYYYMMDD')) should
					// use StrToTime, not UnixToTime.
					unixExpr := exp.New(exp.UnixToTime, "this", value, "scale", anyOrNil(scaleOrFmt))
					unixExpr.Set("target_type", snowflakeDataType(kind))
					return unixExpr
				}
				if scaleOrFmt != nil && !intScaleOrFmt {
					// Format string provided (e.g., 'YYYY-MM-DD'), use StrToTime
					strtotimeExpr := buildFormattedTime(exp.StrToTime, "", nil)(p, args)
					strtotimeExpr.Set("safe", safe)
					strtotimeExpr.Set("target_type", snowflakeDataType(kind))
					return strtotimeExpr
				}
			}
		}

		// Handle DATE/TIME with format strings - allow int_value if a format string is provided
		hasFormatString := scaleOrFmt != nil && !intScaleOrFmt
		if (kind == exp.DTypeDATE || kind == exp.DTypeTIME) && (!intValue || hasFormatString) {
			klass := exp.TsOrDsToTime
			if kind == exp.DTypeDATE {
				klass = exp.TsOrDsToDate
			}
			formattedExp := buildFormattedTime(klass, "", nil)(p, args)
			formattedExp.Set("safe", safe)
			return formattedExp
		}

		return exp.New(exp.Anonymous, "this", name, "expressions", args)
	}
}

// _build_bitwise
func snowflakeBuildBitwise(kind exp.Kind, name string) func(p *Parser, args []any) *exp.Expression {
	return func(p *Parser, args []any) *exp.Expression {
		if len(args) == 3 {
			// Special handling for bitwise operations with padside argument
			if kind == exp.BitwiseAnd || kind == exp.BitwiseOr || kind == exp.BitwiseXor {
				return exp.New(kind,
					"this", seqGetA(args, 0),
					"expression", seqGetA(args, 1),
					"padside", seqGetA(args, 2),
				)
			}
			return exp.New(exp.Anonymous, "this", name, "expressions", args)
		}

		result := binaryFromFunction(kind)(p, args)

		// Snowflake specifies INT128 for bitwise shifts
		if kind == exp.BitwiseLeftShift || kind == exp.BitwiseRightShift {
			result.Set("requires_int128", true)
		}

		return result
	}
}

// exp._wrap(expression, exp.Binary)
func snowflakeWrapBinary(e *exp.Expression) *exp.Expression {
	if e.Is(exp.Binary) {
		return exp.New(exp.Paren, "this", e)
	}
	return e
}

// _build_if_from_div0
func snowflakeBuildIfFromDiv0(p *Parser, args []any) *exp.Expression {
	lhs := snowflakeWrapBinary(asExpr(seqGetA(args, 0)))
	rhs := snowflakeWrapBinary(asExpr(seqGetA(args, 1)))

	cond := exp.New(exp.And,
		"this", exp.New(exp.EQ, "this", rhs, "expression", literalNumber("0")),
		"expression", exp.New(exp.Not, "this", exp.New(exp.Is, "this", lhs, "expression", exp.NewNull())),
	)
	true_ := literalNumber("0")
	false_ := exp.New(exp.Div, "this", lhs, "expression", rhs)
	return exp.New(exp.If, "this", cond, "true", true_, "false", false_)
}

// _build_if_from_div0null
func snowflakeBuildIfFromDiv0Null(p *Parser, args []any) *exp.Expression {
	lhs := snowflakeWrapBinary(asExpr(seqGetA(args, 0)))
	rhs := snowflakeWrapBinary(asExpr(seqGetA(args, 1)))

	// Returns 0 when divisor is 0 OR NULL
	cond := exp.New(exp.Or,
		"this", exp.New(exp.EQ, "this", rhs, "expression", literalNumber("0")),
		"expression", exp.New(exp.Is, "this", rhs, "expression", exp.NewNull()),
	)
	true_ := literalNumber("0")
	false_ := exp.New(exp.Div, "this", lhs, "expression", rhs)
	return exp.New(exp.If, "this", cond, "true", true_, "false", false_)
}

// _build_if_from_zeroifnull
func snowflakeBuildIfFromZeroifnull(p *Parser, args []any) *exp.Expression {
	cond := exp.New(exp.Is, "this", seqGetA(args, 0), "expression", exp.NewNull())
	return exp.New(exp.If, "this", cond, "true", literalNumber("0"), "false", seqGetA(args, 0))
}

// _build_search
func snowflakeBuildSearch(p *Parser, args []any) *exp.Expression {
	pairs := []any{"this", seqGetA(args, 0), "expression", seqGetA(args, 1)}
	for _, arg := range sliceFrom(args, 2) {
		if e := asExpr(arg); e.Is(exp.Kwarg) {
			pairs = append(pairs, strings.ToLower(e.Name()), e)
		}
	}
	return exp.New(exp.Search, pairs...)
}

// _build_if_from_nullifzero
func snowflakeBuildIfFromNullifzero(p *Parser, args []any) *exp.Expression {
	cond := exp.New(exp.EQ, "this", seqGetA(args, 0), "expression", literalNumber("0"))
	return exp.New(exp.If, "this", cond, "true", exp.NewNull(), "false", seqGetA(args, 0))
}

// _build_regexp_replace
func snowflakeBuildRegexpReplace(p *Parser, args []any) *exp.Expression {
	regexpReplace := exp.FromArgList(exp.RegexpReplace, args)

	if !truthy(regexpReplace.Get("replacement")) {
		regexpReplace.Set("replacement", literalString(""))
	}

	return regexpReplace
}

// _build_regexp_like
func snowflakeBuildRegexpLike(p *Parser, args []any) *exp.Expression {
	return exp.New(exp.RegexpLike,
		"this", seqGetA(args, 0),
		"expression", seqGetA(args, 1),
		"flag", seqGetA(args, 2),
		"full_match", true,
	)
}

// _date_trunc_to_time
func snowflakeDateTruncToTime(p *Parser, args []any) *exp.Expression {
	trunc := dateTruncToTime(p, args)
	unit := dlhMapDatePart(trunc.GetExpr("unit"), dialect.FlagsFor(""))
	trunc.Set("unit", unit)
	thisType := dlhExprType(trunc.This())
	isTimeInput := thisType == exp.DTypeTIME || thisType == exp.DTypeTIMETZ
	if (trunc.Is(exp.TimestampTrunc) && dlhIsDateUnit(unit) || isTimeInput) ||
		(trunc.Is(exp.DateTrunc) && !dlhIsDateUnit(unit)) {
		trunc.Set("input_type_preserved", true)
	}
	return trunc
}

// _build_regexp_extract
func snowflakeBuildRegexpExtract(kind exp.Kind) func(p *Parser, args []any) *exp.Expression {
	return func(p *Parser, args []any) *exp.Expression {
		var group any = seqGetA(args, 5)
		if asExpr(group) == nil {
			group = literalNumber("0")
		}
		pairs := []any{
			"this", seqGetA(args, 0),
			"expression", seqGetA(args, 1),
			"position", seqGetA(args, 2),
			"occurrence", seqGetA(args, 3),
			"parameters", seqGetA(args, 4),
			"group", group,
		}
		if kind == exp.RegexpExtract {
			pairs = append(pairs, "null_if_pos_overflow", p.flags.RegexpExtractPositionOverflowReturnsNull)
		}
		return exp.New(kind, pairs...)
	}
}

// _build_timestamp_from_parts
func snowflakeBuildTimestampFromParts(p *Parser, args []any) *exp.Expression {
	if len(args) == 2 {
		return exp.New(exp.TimestampFromParts, "this", seqGetA(args, 0), "expression", seqGetA(args, 1))
	}

	return exp.FromArgList(exp.TimestampFromParts, args)
}

// _build_round
func snowflakeBuildRound(p *Parser, args []any) *exp.Expression {
	kwargMap := map[string]string{"EXPR": "this", "SCALE": "decimals", "ROUNDING_MODE": "truncate"}
	var pairs []any
	positionalKeys := []string{"this", "decimals", "truncate"}
	positionalIdx := 0

	for _, arg := range args {
		e := asExpr(arg)
		if e.Is(exp.Kwarg) {
			key := strings.ToUpper(e.This().Name())
			if roundKey, ok := kwargMap[key]; ok {
				pairs = append(pairs, roundKey, e.Expr())
			}
		} else if positionalIdx < len(positionalKeys) {
			pairs = append(pairs, positionalKeys[positionalIdx], arg)
			positionalIdx++
		}
	}

	expression := exp.New(exp.Round, pairs...)
	expression.Set("casts_non_integer_decimals", true)
	return expression
}

// _build_array_sort
func snowflakeBuildArraySort(p *Parser, args []any) *exp.Expression {
	asc := asExpr(seqGetA(args, 1))
	var nullsFirst any = seqGetA(args, 2)
	if asExpr(nullsFirst) == nil && asc.Is(exp.Boolean) {
		nullsFirst = exp.New(exp.Boolean, "this", !asc.GetBool("this"))
	}
	return exp.New(exp.SortArray, "this", seqGetA(args, 0), "asc", anyOrNil(asc), "nulls_first", nullsFirst)
}

// _build_generator
func snowflakeBuildGenerator(p *Parser, args []any) *exp.Expression {
	kwargMap := map[string]string{"ROWCOUNT": "rowcount", "TIMELIMIT": "timelimit"}
	var pairs []any

	positionalKeys := []string{"rowcount", "timelimit"}

	for i, arg := range args {
		e := asExpr(arg)
		if e.Is(exp.Kwarg) {
			key := strings.ToUpper(e.This().Name())
			if genKey, ok := kwargMap[key]; ok {
				pairs = append(pairs, genKey, e.Expr())
			}
		} else if i < len(positionalKeys) {
			pairs = append(pairs, positionalKeys[i], arg)
		}
	}

	return exp.New(exp.Generator, pairs...)
}

// FLATTEN_COLUMNS
var snowflakeFlattenColumns = []string{"SEQ", "KEY", "PATH", "INDEX", "VALUE", "THIS"}

// SCHEMA_KINDS
var snowflakeSchemaKinds = map[string]bool{
	"OBJECTS": true, "TABLES": true, "VIEWS": true, "SEQUENCES": true,
	"UNIQUE KEYS": true, "IMPORTED KEYS": true,
}

// NON_TABLE_CREATABLES
var snowflakeNonTableCreatables = map[string]bool{
	"STORAGE INTEGRATION": true, "TAG": true, "WAREHOUSE": true, "STREAMLIT": true,
}

// SHOW_PARSERS — the keys live in the generated settings; this table supplies
// the (this, terse, iceberg) argument triples for _parse_show_snowflake.
var snowflakeShowParsers = map[string]func(p *Parser) *exp.Expression{
	"DATABASES":            snowflakeShowParser("DATABASES", false, false),
	"SCHEMAS":              snowflakeShowParser("SCHEMAS", false, false),
	"OBJECTS":              snowflakeShowParser("OBJECTS", false, false),
	"TABLES":               snowflakeShowParser("TABLES", false, false),
	"VIEWS":                snowflakeShowParser("VIEWS", false, false),
	"PRIMARY KEYS":         snowflakeShowParser("PRIMARY KEYS", false, false),
	"IMPORTED KEYS":        snowflakeShowParser("IMPORTED KEYS", false, false),
	"UNIQUE KEYS":          snowflakeShowParser("UNIQUE KEYS", false, false),
	"SEQUENCES":            snowflakeShowParser("SEQUENCES", false, false),
	"STAGES":               snowflakeShowParser("STAGES", false, false),
	"COLUMNS":              snowflakeShowParser("COLUMNS", false, false),
	"USERS":                snowflakeShowParser("USERS", false, false),
	"FILE FORMATS":         snowflakeShowParser("FILE FORMATS", false, false),
	"FUNCTIONS":            snowflakeShowParser("FUNCTIONS", false, false),
	"PROCEDURES":           snowflakeShowParser("PROCEDURES", false, false),
	"WAREHOUSES":           snowflakeShowParser("WAREHOUSES", false, false),
	"ICEBERG TABLES":       snowflakeShowParser("TABLES", false, true),
	"TERSE ICEBERG TABLES": snowflakeShowParser("TABLES", true, true),
	"TERSE DATABASES":      snowflakeShowParser("DATABASES", true, false),
	"TERSE SCHEMAS":        snowflakeShowParser("SCHEMAS", true, false),
	"TERSE OBJECTS":        snowflakeShowParser("OBJECTS", true, false),
	"TERSE TABLES":         snowflakeShowParser("TABLES", true, false),
	"TERSE VIEWS":          snowflakeShowParser("VIEWS", true, false),
	"TERSE SEQUENCES":      snowflakeShowParser("SEQUENCES", true, false),
	"TERSE USERS":          snowflakeShowParser("USERS", true, false),
	// TERSE has no semantic effect for KEYS, so we do not set the terse AST arg
	"TERSE PRIMARY KEYS":  snowflakeShowParser("PRIMARY KEYS", false, false),
	"TERSE IMPORTED KEYS": snowflakeShowParser("IMPORTED KEYS", false, false),
	"TERSE UNIQUE KEYS":   snowflakeShowParser("UNIQUE KEYS", false, false),
}

// _show_parser
func snowflakeShowParser(this string, terse, iceberg bool) func(p *Parser) *exp.Expression {
	return func(p *Parser) *exp.Expression {
		return snowflakeParseShowSnowflake(p, this, terse, iceberg)
	}
}

// DESCRIBE_QUALIFIER_PARSERS
var snowflakeDescribeQualifierParsers = map[string]func(p *Parser) *exp.Expression{
	"API":         func(p *Parser) *exp.Expression { return p.expr(exp.New(exp.ApiProperty)) },
	"APPLICATION": func(p *Parser) *exp.Expression { return p.expr(exp.New(exp.ApplicationProperty)) },
	"CATALOG":     func(p *Parser) *exp.Expression { return p.expr(exp.New(exp.CatalogProperty)) },
	"COMPUTE":     func(p *Parser) *exp.Expression { return p.expr(exp.New(exp.ComputeProperty)) },
	"DATABASE": func(p *Parser) *exp.Expression {
		if p.curr.Valid() && strings.ToUpper(p.curr.Text) == "ROLE" {
			return p.expr(exp.New(exp.DatabaseProperty))
		}
		return nil
	},
	"DYNAMIC":      func(p *Parser) *exp.Expression { return p.expr(exp.New(exp.DynamicProperty)) },
	"EXTERNAL":     func(p *Parser) *exp.Expression { return p.expr(exp.New(exp.ExternalProperty)) },
	"HYBRID":       func(p *Parser) *exp.Expression { return p.expr(exp.New(exp.HybridProperty)) },
	"ICEBERG":      func(p *Parser) *exp.Expression { return p.expr(exp.New(exp.IcebergProperty)) },
	"MASKING":      func(p *Parser) *exp.Expression { return p.expr(exp.New(exp.MaskingProperty)) },
	"MATERIALIZED": func(p *Parser) *exp.Expression { return p.expr(exp.New(exp.MaterializedProperty)) },
	"NETWORK":      func(p *Parser) *exp.Expression { return p.expr(exp.New(exp.NetworkProperty)) },
	"ROW": func(p *Parser) *exp.Expression {
		if p.matchTextSeq("ACCESS") {
			return p.expr(exp.New(exp.RowAccessProperty))
		}
		return nil
	},
	"SECURITY": func(p *Parser) *exp.Expression {
		if p.curr.Valid() && strings.ToUpper(p.curr.Text) == "INTEGRATION" {
			return p.expr(exp.New(exp.SecurityIntegrationProperty))
		}
		return nil
	},
}

var snowflakeDescribeQualifierKeys = func() map[string]bool {
	keys := map[string]bool{}
	for k := range snowflakeDescribeQualifierParsers {
		keys[k] = true
	}
	return keys
}()

// _parse_directory
func snowflakeParseDirectory(p *Parser) *exp.Expression {
	table := p.parseTableParts(false, false, false, false)
	this := table
	if table.Is(exp.Table) {
		this = table.This()
	}
	return p.expr(exp.New(exp.DirectoryStage, "this", this))
}

// _parse_describe
func snowflakeParseDescribe(p *Parser) *exp.Expression {
	index := p.index

	if p.matchTexts(snowflakeDescribeQualifierKeys) {
		qualifier := snowflakeDescribeQualifierParsers[strings.ToUpper(p.prev.Text)](p)

		if qualifier != nil {
			kind := ""
			if p.matchSet(p.settings.Creatables) {
				kind = strings.ToUpper(p.prev.Text)
			}

			if kind != "" {
				this := p.parseTable(true, false, nil, false, false, false, false)
				properties := p.expr(exp.New(exp.Properties, "expressions", []any{qualifier}))
				postProps := p.parseProperties(nil)
				var expressions any
				if postProps != nil {
					expressions = postProps.GetList("expressions")
				}
				return p.expr(exp.New(exp.Describe,
					"this", this,
					"kind", kind,
					"properties", properties,
					"expressions", expressions,
				))
			}
		}
	}

	p.retreat(index)
	return p.parseDescribeBase()
}

// _parse_use
func snowflakeParseUse(p *Parser) *exp.Expression {
	if p.matchTextSeq("SECONDARY", "ROLES") {
		var this any = false
		if p.matchTexts(map[string]bool{"ALL": true, "NONE": true}) {
			this = exp.NewVar(strings.ToUpper(p.prev.Text))
		}
		var roles any
		if truthy(this) {
			roles = nil
		} else {
			roles = exp.ToList(p.parseCSV(func(pp *Parser) *exp.Expression {
				return pp.parseTable(false, false, nil, false, false, false, false)
			}))
		}
		return p.expr(exp.New(exp.Use, "kind", "SECONDARY ROLES", "this", this, "expressions", roles))
	}

	return p.parseUseBase()
}

// _negate_range
func snowflakeNegateRange(p *Parser, this *exp.Expression) *exp.Expression {
	if this == nil {
		return this
	}

	query := this.GetExpr("query")
	if this.Is(exp.In) && query.Is(exp.Query) {
		// Snowflake treats `value NOT IN (subquery)` as `VALUE <> ALL (subquery)`, so
		// we do this conversion here to avoid parsing it into `NOT value IN (subquery)`
		// which can produce different results (most likely a SnowFlake bug).
		//
		// https://docs.snowflake.com/en/sql-reference/functions/in
		// Context: https://github.com/tobymao/sqlglot/issues/3890
		return p.expr(exp.New(exp.NEQ,
			"this", this.This(),
			"expression", exp.New(exp.All, "this", query.Unnest()),
		))
	}

	return p.expr(exp.New(exp.Not, "this", this))
}

// _parse_tag
func snowflakeParseTag(p *Parser) *exp.Expression {
	return p.expr(exp.New(exp.Tags,
		"expressions", exp.ToList(p.parseWrappedCSV((*Parser).parseProperty, tokens.COMMA, false)),
	))
}

// _parse_with_constraint
func snowflakeParseWithConstraint(p *Parser) *exp.Expression {
	if p.prev.Type != tokens.WITH {
		p.retreat(p.index - 1)
	}

	if p.matchTextSeq("MASKING", "POLICY") {
		policy := p.parseColumn()
		policyThis := policy
		if policy.Is(exp.Column) {
			policyThis = columnToDot(policy)
		}
		var expressions any = false
		if p.match(tokens.USING) {
			expressions = exp.ToList(p.parseWrappedCSV(func(pp *Parser) *exp.Expression {
				return pp.parseIdVar(true, nil)
			}, tokens.COMMA, false))
		}
		return p.expr(exp.New(exp.MaskingPolicyColumnConstraint,
			"this", policyThis,
			"expressions", expressions,
		))
	}
	if p.matchTextSeq("PROJECTION", "POLICY") {
		policy := p.parseColumn()
		policyThis := policy
		if policy.Is(exp.Column) {
			policyThis = columnToDot(policy)
		}
		return p.expr(exp.New(exp.ProjectionPolicyColumnConstraint, "this", policyThis))
	}
	if p.match(tokens.TAG) {
		return snowflakeParseTag(p)
	}

	return nil
}

// _parse_with_property
func snowflakeParseWithProperty(p *Parser) any {
	if p.match(tokens.TAG) {
		return anyOrNil(snowflakeParseTag(p))
	}

	if p.matchTextSeq("ROW", "ACCESS", "POLICY") {
		return anyOrNil(snowflakeParseRowAccessPolicy(p))
	}

	return p.parseWithPropertyBase()
}

// _parse_row_access_policy
func snowflakeParseRowAccessPolicy(p *Parser) *exp.Expression {
	var policy *exp.Expression
	var expressions any
	// GET_DDL outputs #unknown_policy when the user lacks privileges to see the policy name
	if p.match(tokens.HASH) {
		policy = p.parseVar(true, nil, false)
		if policy != nil {
			policy = exp.NewVar("#" + policy.Name())
		}
		expressions = nil
	} else {
		policy = p.parseColumn()
		if policy.Is(exp.Column) {
			policy = columnToDot(policy)
		}
		if !p.match(tokens.ON) {
			p.raiseError("Expected ON after ROW ACCESS POLICY name", nil)
		}
		expressions = exp.ToList(p.parseWrappedCSV(func(pp *Parser) *exp.Expression {
			return pp.parseIdVar(true, nil)
		}, tokens.COMMA, false))
	}

	return p.expr(exp.New(exp.RowAccessProperty, "this", policy, "expressions", expressions))
}

// _parse_create
func snowflakeParseCreate(p *Parser) *exp.Expression {
	expression := p.parseCreateBase()
	if expression.Is(exp.Create) && snowflakeNonTableCreatables[strings.ToUpper(expression.Text("kind"))] {
		// Replace the Table node with the enclosed Identifier
		expression.This().Replace(expression.This().This())
	}

	return expression
}

// _parse_date_part
// https://docs.snowflake.com/en/sql-reference/functions/date_part.html
// https://docs.snowflake.com/en/sql-reference/functions-date-time.html#label-supported-date-time-parts
func snowflakeParseDatePart(p *Parser) *exp.Expression {
	this := p.parseVar(false, nil, false)
	if this == nil {
		this = p.parseType(true, false)
	}

	if this == nil {
		return nil
	}

	// Handle both syntaxes: DATE_PART(part, expr) and DATE_PART(part FROM expr)
	var expression any = false
	if p.matchSet(map[tokens.TokenType]bool{tokens.FROM: true, tokens.COMMA: true}) {
		expression = anyOrNil(p.parseBitwise())
	}
	return p.expr(exp.New(exp.Extract,
		"this", dlhMapDatePart(this, p.flags),
		"expression", expression,
	))
}

// _parse_bracket_key_value
func snowflakeParseBracketKeyValue(p *Parser, isMap bool) *exp.Expression {
	if isMap {
		// Keys are strings in Snowflake's objects, see also:
		// - https://docs.snowflake.com/en/sql-reference/data-types-semistructured
		// - https://docs.snowflake.com/en/sql-reference/functions/object_construct
		if this := p.parseSlice(p.parseString()); this != nil {
			return this
		}
		return p.parseAssignment()
	}

	return p.parseSlice(p.parseAliasExplicit(p.parseAssignment()))
}

// _parse_lateral
func snowflakeParseLateral(p *Parser) *exp.Expression {
	lateral := p.parseLateralBase()
	if lateral == nil {
		return lateral
	}

	if lateral.This().Is(exp.Explode) {
		tableAlias := lateral.GetExpr("alias")
		columns := make([]*exp.Expression, 0, len(snowflakeFlattenColumns))
		for _, col := range snowflakeFlattenColumns {
			columns = append(columns, exp.ToIdentifier(col, nil))
		}
		if tableAlias != nil && !truthy(tableAlias.Get("columns")) {
			tableAlias.Set("columns", exp.ToList(columns))
		} else if tableAlias == nil {
			// exp.alias_(lateral, "_flattened", table=columns, copy=False)
			newAlias := exp.New(exp.TableAlias, "this", exp.ToIdentifier("_flattened", nil))
			lateral.Set("alias", newAlias)
			for _, col := range columns {
				newAlias.Append("columns", col)
			}
		}
	}

	return lateral
}

// _parse_table_parts
func snowflakeParseTableParts(p *Parser, schema, isDBReference, wildcard, fast bool) *exp.Expression {
	// https://docs.snowflake.com/en/user-guide/querying-stage
	var table *exp.Expression
	if p.matchNA(tokens.STRING) {
		table = p.parseString()
	} else if p.matchTextSeqNA("@") {
		table = snowflakeParseLocationPath(p)
	}

	if table != nil {
		var fileFormat *exp.Expression
		var pattern *exp.Expression

		wrapped := p.match(tokens.L_PAREN)
		for p.curr.Valid() && wrapped && !p.match(tokens.R_PAREN) {
			if p.matchTextSeq("FILE_FORMAT", "=>") {
				fileFormat = p.parseString()
				if fileFormat == nil {
					fileFormat = p.parseTablePartsBase(false, isDBReference, false, false)
				}
			} else if p.matchTextSeq("PATTERN", "=>") {
				pattern = p.parseString()
			} else {
				break
			}

			p.match(tokens.COMMA)
		}

		table = p.expr(exp.New(exp.Table, "this", table, "format", fileFormat, "pattern", pattern))
	} else {
		table = p.parseTablePartsBase(schema, isDBReference, false, fast)
	}

	return table
}

// _parse_table
func snowflakeParseTable(p *Parser, schema, joins bool, aliasTokens map[tokens.TokenType]bool, parseBracket, isDBReference, parsePartition, consumePipe bool) *exp.Expression {
	table := p.parseTableBase(schema, joins, aliasTokens, parseBracket, isDBReference, parsePartition, false)
	if table.Is(exp.Table) && table.This().Is(exp.TableFromRows) {
		tableFromRows := table.This()
		for _, at := range exp.TableFromRows.ArgTypes() {
			if at.Name != "this" {
				tableFromRows.Set(at.Name, table.Get(at.Name))
			}
		}

		table = tableFromRows
	}

	return table
}

// _parse_id_var
func snowflakeParseIdVar(p *Parser, anyToken bool, tokenSet map[tokens.TokenType]bool) *exp.Expression {
	if p.matchTextSeq("IDENTIFIER", "(") {
		identifier := p.parseIdVarBase(anyToken, tokenSet)
		if identifier == nil {
			identifier = p.parseString()
		}
		p.matchRParen()
		return p.expr(exp.New(exp.Anonymous, "this", "IDENTIFIER", "expressions", []any{anyOrNil(identifier)}))
	}

	return p.parseIdVarBase(anyToken, tokenSet)
}

// _parse_show_snowflake
func snowflakeParseShowSnowflake(p *Parser, this string, terse, iceberg bool) *exp.Expression {
	var scope any
	var scopeKind any

	history := p.matchTextSeq("HISTORY")

	var like any
	if p.match(tokens.LIKE) {
		like = anyOrNil(p.parseString())
	}

	if p.match(tokens.IN) {
		if p.matchTextSeq("ACCOUNT") {
			scopeKind = "ACCOUNT"
		} else if p.matchTextSeq("CLASS") {
			scopeKind = "CLASS"
			scope = anyOrNil(p.parseTableParts(false, false, false, false))
		} else if p.matchTextSeq("APPLICATION") {
			kind := "APPLICATION"
			if p.matchTextSeq("PACKAGE") {
				kind += " PACKAGE"
			}
			scopeKind = kind
			scope = anyOrNil(p.parseTableParts(false, false, false, false))
		} else if p.matchSet(p.settings.DbCreatables) {
			scopeKind = strings.ToUpper(p.prev.Text)
			if p.curr.Valid() {
				scope = anyOrNil(p.parseTableParts(false, false, false, false))
			}
		} else if p.curr.Valid() {
			if snowflakeSchemaKinds[this] {
				scopeKind = "SCHEMA"
			} else {
				scopeKind = "TABLE"
			}
			scope = anyOrNil(p.parseTableParts(false, false, false, false))
		}
	}

	var startsWith any = false
	if p.matchTextSeq("STARTS", "WITH") {
		startsWith = anyOrNil(p.parseString())
	}
	limit := p.parseLimit(nil, false, false)
	var from any
	if p.match(tokens.FROM) {
		from = anyOrNil(p.parseString())
	}
	var privileges any = false
	if p.matchTextSeq("WITH", "PRIVILEGES") {
		privileges = exp.ToList(p.parseCSV(func(pp *Parser) *exp.Expression {
			return pp.parseVar(true, nil, true)
		}))
	}

	return p.expr(exp.New(exp.Show,
		"terse", terse,
		"iceberg", iceberg,
		"this", this,
		"history", history,
		"like", like,
		"scope", scope,
		"scope_kind", scopeKind,
		"starts_with", startsWith,
		"limit", limit,
		"from_", from,
		"privileges", privileges,
	))
}

// _parse_show (parser.py base method; SHOW only dispatches for dialects with
// SHOW_PARSERS, so it lives here with the snowflake overrides)
func snowflakeParseShow(p *Parser) *exp.Expression {
	key := p.findParserKey(newWordTrie(p.settings.ShowParsersKeys))
	if key != "" {
		if p.over != nil && p.over.ShowParsers != nil {
			if f, ok := p.over.ShowParsers[key]; ok {
				return f(p)
			}
		}
	}
	return p.parseAsCommand(p.prev)
}

// _parse_put
func snowflakeParsePut(p *Parser) *exp.Expression {
	if p.curr.Type != tokens.STRING {
		return p.parseAsCommand(p.prev)
	}

	return p.expr(exp.New(exp.Put,
		"this", p.parseString(),
		"target", snowflakeParseLocationPath(p),
		"properties", p.parseProperties(nil),
	))
}

// _parse_get
func snowflakeParseGet(p *Parser) *exp.Expression {
	start := p.prev

	// If we detect GET( then we need to parse a function, not a statement
	if p.match(tokens.L_PAREN) {
		p.retreat(p.index - 2)
		return p.parseExpression()
	}

	target := snowflakeParseLocationPath(p)

	// Parse as command if unquoted file path
	if p.curr.Type == tokens.URI_START {
		return p.parseAsCommand(start)
	}

	return p.expr(exp.New(exp.Get,
		"this", p.parseString(),
		"target", target,
		"properties", p.parseProperties(nil),
	))
}

// _parse_location_property
func snowflakeParseLocationProperty(p *Parser) *exp.Expression {
	p.match(tokens.EQ)
	return p.expr(exp.New(exp.LocationProperty, "this", snowflakeParseLocationPath(p)))
}

// _parse_file_location
func snowflakeParseFileLocation(p *Parser) *exp.Expression {
	// Parse either a subquery or a staged file
	if p.matchNA(tokens.L_PAREN) {
		return p.parseSelect(false, true, false, true)
	}
	return p.parseTableParts(false, false, false, false)
}

// _parse_location_path
func snowflakeParseLocationPath(p *Parser) *exp.Expression {
	start := p.curr
	p.advanceAny(true)

	// We avoid consuming a comma token because external tables like @foo and @bar
	// can be joined in a query with a comma separator, as well as closing paren
	// in case of subqueries
	for p.isConnected() && !p.matchSetNA(map[tokens.TokenType]bool{
		tokens.COMMA: true, tokens.L_PAREN: true, tokens.R_PAREN: true,
	}) {
		p.advanceAny(true)
	}

	return exp.NewVar(p.findSQL(start, p.prev))
}

// _parse_lambda_arg
func snowflakeParseLambdaArg(p *Parser) *exp.Expression {
	this := p.parseLambdaArgBase()

	if this == nil {
		return this
	}

	typ := p.parseTypes(false, false, true, false)

	if typ != nil {
		return p.expr(exp.New(exp.Cast, "this", this, "to", typ))
	}

	return this
}

// _parse_foreign_key
func snowflakeParseForeignKey(p *Parser) *exp.Expression {
	// inlineFK, the REFERENCES columns are implied
	if p.matchNA(tokens.REFERENCES) {
		return p.expr(exp.New(exp.ForeignKey))
	}

	// outoflineFK, explicitly names the columns
	return p.parseForeignKeyBase()
}

// _parse_file_format_property
func snowflakeParseFileFormatProperty(p *Parser) *exp.Expression {
	p.match(tokens.EQ)
	var expressions []*exp.Expression
	if p.matchNA(tokens.L_PAREN) {
		expressions = p.parseWrappedOptions()
	} else {
		expressions = []*exp.Expression{p.parseFormatName()}
	}

	return p.expr(exp.New(exp.FileFormatProperty, "expressions", exp.ToList(expressions)))
}

// _parse_credentials_property
func snowflakeParseCredentialsProperty(p *Parser) *exp.Expression {
	return p.expr(exp.New(exp.CredentialsProperty, "expressions", exp.ToList(p.parseWrappedOptions())))
}

// _parse_semantic_view
func snowflakeParseSemanticView(p *Parser) *exp.Expression {
	pairs := []any{"this", anyOrNil(p.parseTableParts(false, false, false, false))}
	seen := map[string]int{} // Python dict semantics: a repeated keyword overwrites
	seen["this"] = 0

	setKwarg := func(key string, value any) {
		if idx, ok := seen[key]; ok {
			pairs[idx+1] = value
			return
		}
		seen[key] = len(pairs)
		pairs = append(pairs, key, value)
	}

	for p.curr.Valid() && !p.matchNA(tokens.R_PAREN) {
		if p.matchTexts(map[string]bool{"DIMENSIONS": true, "METRICS": true, "FACTS": true}) {
			keyword := strings.ToLower(p.prev.Text)
			setKwarg(keyword, exp.ToList(p.parseCSV(func(pp *Parser) *exp.Expression {
				return pp.parseAliasExplicit(pp.parseDisjunction())
			})))
		} else if p.matchTextSeq("WHERE") {
			setKwarg("where", anyOrNil(p.parseExpression()))
		} else {
			p.raiseError("Expecting ) or encountered unexpected keyword", nil)
			break
		}
	}

	return p.expr(exp.New(exp.SemanticView, pairs...))
}

// _parse_set
func snowflakeParseSetFull(p *Parser, unset, tag bool) *exp.Expression {
	set := p.parseSetFullBase(unset, tag)

	if set.Is(exp.Set) {
		for _, expr := range set.Expressions() {
			if expr.Is(exp.SetItem) {
				expr.Set("kind", "VARIABLE")
			}
		}
	}
	return set
}

// _parse_position
func snowflakeParsePosition(p *Parser, haystackFirst bool) *exp.Expression {
	result := p.parsePositionBase(haystackFirst)
	result.Set("clamp_position", true)
	return result
}

// _parse_substring
func snowflakeParseSubstring(p *Parser) *exp.Expression {
	result := p.parseSubstringBase()
	result.Set("zero_start", true)
	return result
}

// build_cast
func snowflakeBuildCast(p *Parser, strict bool, pairs ...any) *exp.Expression {
	var to *exp.Expression
	var thisArg any
	for i := 0; i+1 < len(pairs); i += 2 {
		switch pairs[i] {
		case "to":
			to = asExpr(pairs[i+1])
		case "this":
			thisArg = pairs[i+1]
		}
	}

	if !strict && to != nil {
		if dt, _ := to.Get("this").(exp.DType); dt == exp.DTypeBOOLEAN {
			return p.expr(exp.New(exp.ToBoolean, "this", thisArg, "safe", true))
		}
	}
	cast := p.buildCastBase(strict, pairs...)
	if cast.Is(exp.TryCast) && to != nil {
		dt, _ := to.Get("this").(exp.DType)
		if dlhTextTypes[dt] && len(to.GetList("expressions")) > 0 {
			cast.Set("null_on_text_overflow", true)
		} else if dt == exp.DTypeDATE && cast.This().IsString() {
			cast.Set("probe_date_format", true)
		}
	}
	return cast
}

// _parse_window
func snowflakeParseWindow(p *Parser, this *exp.Expression, alias bool) *exp.Expression {
	if this.Is(exp.NthValue) {
		if p.matchTextSeq("FROM") {
			if p.matchTexts(map[string]bool{"FIRST": true, "LAST": true}) {
				fromFirst := strings.ToUpper(p.prev.Text) == "FIRST"
				this.Set("from_first", fromFirst)
			}
		}
	}

	result := p.parseWindowBase(this, alias)

	// Set default window frame for ranking functions if not present
	if result.Is(exp.Window) &&
		this.Is(exp.FirstValue, exp.LastValue, exp.NthValue) &&
		!truthy(result.Get("spec")) {
		frame := exp.New(exp.WindowSpec,
			"kind", "ROWS",
			"start", "UNBOUNDED",
			"start_side", "PRECEDING",
			"end", "UNBOUNDED",
			"end_side", "FOLLOWING",
		)
		result.Set("spec", frame)
	}
	return result
}

// _parse_alter_session (parser.py base method; only reachable through
// snowflake's ALTER_PARSERS, so it lives here)
func snowflakeParseAlterSession(p *Parser) *exp.Expression {
	if p.match(tokens.SET) {
		expressions := p.parseCSV(func(pp *Parser) *exp.Expression {
			return pp.parseSetItemAssignment("")
		})
		return p.expr(exp.New(exp.AlterSession, "expressions", exp.ToList(expressions), "unset", false))
	}

	p.matchTextSeq("UNSET")
	expressions := p.parseCSV(func(pp *Parser) *exp.Expression {
		return pp.expr(exp.New(exp.SetItem, "this", pp.parseIdVar(true, nil)))
	})
	return p.expr(exp.New(exp.AlterSession, "expressions", exp.ToList(expressions), "unset", true))
}

// build_object_construct
func snowflakeBuildObjectConstruct(p *Parser, args []any) *exp.Expression {
	expression := p.buildVarMap(args)

	if expression.Is(exp.StarMap) {
		return expression
	}

	keys := expression.GetExpr("keys").Expressions()
	values := expression.GetExpr("values").Expressions()
	expressions := []any{}
	for i := 0; i < len(keys) && i < len(values); i++ {
		expressions = append(expressions, exp.New(exp.PropertyEQ, "this", keys[i], "expression", values[i]))
	}

	return exp.New(exp.Struct, "expressions", expressions)
}

func init() {
	intPtr := func(v int) *int { return &v }
	toNumber := func(safe bool) func(p *Parser, args []any) *exp.Expression {
		return func(p *Parser, args []any) *exp.Expression {
			return snowflakeBuildToNumber(args, safe)
		}
	}

	RegisterDialect("snowflake", &Overrides{
		Functions: map[string]func(p *Parser, args []any) *exp.Expression{
			"CHARINDEX": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.StrPosition,
					"this", seqGetA(args, 1),
					"substr", seqGetA(args, 0),
					"position", seqGetA(args, 2),
					"clamp_position", true,
				)
			},
			"ADD_MONTHS": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.AddMonths,
					"this", seqGetA(args, 0),
					"expression", seqGetA(args, 1),
					"preserve_end_of_month", true,
				)
			},
			"CURRENT_TIME": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Localtime, "this", seqGetA(args, 0))
			},
			"APPROX_TOP_K": snowflakeBuildApproxTopK,
			"ARRAY_CONSTRUCT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Array, "expressions", args)
			},
			"ARRAY_CONTAINS": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.ArrayContains,
					"this", seqGetA(args, 1),
					"expression", seqGetA(args, 0),
					"ensure_variant", false,
					"check_null", true,
				)
			},
			"ARRAY_DISTINCT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.ArrayDistinct,
					"this", seqGetA(args, 0),
					"check_null", true,
				)
			},
			"ARRAY_GENERATE_RANGE": func(p *Parser, args []any) *exp.Expression {
				// Snowflake has exclusive end semantics
				return exp.New(exp.GenerateSeries,
					"start", seqGetA(args, 0),
					"end", seqGetA(args, 1),
					"step", seqGetA(args, 2),
					"is_end_exclusive", true,
				)
			},
			"ARRAY_EXCEPT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.ArrayExcept,
					"this", seqGetA(args, 0),
					"expression", seqGetA(args, 1),
					"is_multiset", true,
				)
			},
			"ARRAY_INTERSECTION": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.ArrayIntersect,
					"expressions", args,
					"is_multiset", true,
				)
			},
			"ARRAY_POSITION": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.ArrayPosition,
					"this", seqGetA(args, 1),
					"expression", seqGetA(args, 0),
					"zero_based", true,
				)
			},
			"ARRAY_SLICE": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.ArraySlice,
					"this", seqGetA(args, 0),
					"start", seqGetA(args, 1),
					"end", seqGetA(args, 2),
					"zero_based", true,
				)
			},
			"ARRAY_SORT": snowflakeBuildArraySort,
			"ARRAY_TO_STRING": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.ArrayToString,
					"this", seqGetA(args, 0),
					"expression", seqGetA(args, 1),
					"null_is_empty", true,
					"null_delim_is_null", true,
				)
			},
			"ARRAYS_OVERLAP": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.ArrayOverlaps,
					"this", seqGetA(args, 0), "expression", seqGetA(args, 1), "null_safe", true,
				)
			},
			"BITAND":  snowflakeBuildBitwise(exp.BitwiseAnd, "BITAND"),
			"BIT_AND": snowflakeBuildBitwise(exp.BitwiseAnd, "BITAND"),
			"BITNOT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.BitwiseNot, "this", seqGetA(args, 0))
			},
			"BIT_NOT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.BitwiseNot, "this", seqGetA(args, 0))
			},
			"BITXOR":         snowflakeBuildBitwise(exp.BitwiseXor, "BITXOR"),
			"BIT_XOR":        snowflakeBuildBitwise(exp.BitwiseXor, "BITXOR"),
			"BITOR":          snowflakeBuildBitwise(exp.BitwiseOr, "BITOR"),
			"BIT_OR":         snowflakeBuildBitwise(exp.BitwiseOr, "BITOR"),
			"BITSHIFTLEFT":   snowflakeBuildBitwise(exp.BitwiseLeftShift, "BITSHIFTLEFT"),
			"BIT_SHIFTLEFT":  snowflakeBuildBitwise(exp.BitwiseLeftShift, "BIT_SHIFTLEFT"),
			"BITSHIFTRIGHT":  snowflakeBuildBitwise(exp.BitwiseRightShift, "BITSHIFTRIGHT"),
			"BIT_SHIFTRIGHT": snowflakeBuildBitwise(exp.BitwiseRightShift, "BIT_SHIFTRIGHT"),
			"BOOLAND": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Booland,
					"this", seqGetA(args, 0), "expression", seqGetA(args, 1), "round_input", true,
				)
			},
			"BOOLOR": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Boolor,
					"this", seqGetA(args, 0), "expression", seqGetA(args, 1), "round_input", true,
				)
			},
			"BOOLNOT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Boolnot, "this", seqGetA(args, 0), "round_input", true)
			},
			"BOOLXOR": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Xor,
					"this", seqGetA(args, 0), "expression", seqGetA(args, 1), "round_input", true,
				)
			},
			"CORR": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Corr,
					"this", seqGetA(args, 0),
					"expression", seqGetA(args, 1),
					"null_on_zero_variance", true,
				)
			},
			"DATE":            snowflakeBuildDatetime("DATE", exp.DTypeDATE, false),
			"DATEFROMPARTS":   snowflakeBuildDateFromParts,
			"DATE_FROM_PARTS": snowflakeBuildDateFromParts,
			"DATE_TRUNC":      snowflakeDateTruncToTime,
			"DATEADD": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.DateAdd,
					"this", seqGetA(args, 2),
					"expression", seqGetA(args, 1),
					"unit", dlhMapDatePart(asExpr(seqGetA(args, 0)), dialect.FlagsFor("")),
				)
			},
			"DATEDIFF": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.DateDiff,
					"this", seqGetA(args, 2),
					"expression", seqGetA(args, 1),
					"unit", dlhMapDatePart(asExpr(seqGetA(args, 0)), dialect.FlagsFor("")),
					"date_part_boundary", true,
				)
			},
			"DAYNAME": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Dayname, "this", seqGetA(args, 0), "abbreviated", true)
			},
			"DIV0":     snowflakeBuildIfFromDiv0,
			"DIV0NULL": snowflakeBuildIfFromDiv0Null,
			"EDITDISTANCE": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Levenshtein,
					"this", seqGetA(args, 0), "expression", seqGetA(args, 1), "max_dist", seqGetA(args, 2),
				)
			},
			"GENERATOR": snowflakeBuildGenerator,
			"GET_PATH": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.JSONExtract,
					"this", seqGetA(args, 0),
					"expression", anyOrNil(p.toJSONPath(asExpr(seqGetA(args, 1)))),
					"requires_json", true,
				)
			},
			"GREATEST_IGNORE_NULLS": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Greatest,
					"this", seqGetA(args, 0), "expressions", sliceFrom(args, 1), "ignore_nulls", true,
				)
			},
			"LEAST_IGNORE_NULLS": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Least,
					"this", seqGetA(args, 0), "expressions", sliceFrom(args, 1), "ignore_nulls", true,
				)
			},
			"LEFT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Left,
					"this", seqGetA(args, 0), "expression", seqGetA(args, 1), "negative_length_returns_empty", true,
				)
			},
			"JAROWINKLER_SIMILARITY": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.JarowinklerSimilarity,
					"this", seqGetA(args, 0),
					"expression", seqGetA(args, 1),
					"case_insensitive", true,
					"integer_scale", true,
				)
			},
			"MONTHNAME": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Monthname, "this", seqGetA(args, 0), "abbreviated", true)
			},
			"LAST_DAY": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.LastDay,
					"this", seqGetA(args, 0), "unit", anyOrNil(dlhMapDatePart(asExpr(seqGetA(args, 1)), dialect.FlagsFor(""))),
				)
			},
			"LEN": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Length, "this", seqGetA(args, 0), "binary", true)
			},
			"LENGTH": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Length, "this", seqGetA(args, 0), "binary", true)
			},
			"NULLIFZERO": snowflakeBuildIfFromNullifzero,
			"OBJECT_CONSTRUCT": func(p *Parser, args []any) *exp.Expression {
				return snowflakeBuildObjectConstruct(p, args)
			},
			"PARSE_URL": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.ParseUrl, "this", seqGetA(args, 0), "permissive", seqGetA(args, 1))
			},
			"REGEXP_EXTRACT_ALL": snowflakeBuildRegexpExtract(exp.RegexpExtractAll),
			"REGEXP_LIKE":        snowflakeBuildRegexpLike,
			"REGEXP_REPLACE":     snowflakeBuildRegexpReplace,
			"REGEXP_SUBSTR":      snowflakeBuildRegexpExtract(exp.RegexpExtract),
			"REGEXP_SUBSTR_ALL":  snowflakeBuildRegexpExtract(exp.RegexpExtractAll),
			"RANDOM": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Rand,
					"this", seqGetA(args, 0),
					// -2^63 / 2^63-1 as floats to avoid overflow (Python str() rendering)
					"lower", literalNumber("-9.223372036854776e+18"),
					"upper", literalNumber("9.223372036854776e+18"),
				)
			},
			"REPLACE": buildReplaceWithOptionalReplacement,
			"RIGHT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Right,
					"this", seqGetA(args, 0), "expression", seqGetA(args, 1), "negative_length_returns_empty", true,
				)
			},
			"RLIKE": snowflakeBuildRegexpLike,
			"ROUND": snowflakeBuildRound,
			"SPLIT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Split,
					"this", seqGetA(args, 0),
					"expression", seqGetA(args, 1),
					"null_returns_null", true,
					"empty_delimiter_returns_whole", true,
				)
			},
			"SQUARE": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Pow, "this", seqGetA(args, 0), "expression", literalNumber("2"))
			},
			"SYSDATE": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.CurrentTimestamp, "this", seqGetA(args, 0), "sysdate", true)
			},
			"TABLE": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.TableFromRows, "this", seqGetA(args, 0))
			},
			"TIMEADD": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.TimeAdd,
					"this", seqGetA(args, 2),
					"expression", seqGetA(args, 1),
					"unit", dlhMapDatePart(asExpr(seqGetA(args, 0)), dialect.FlagsFor("")),
				)
			},
			"TIMEDIFF": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.DateDiff,
					"this", seqGetA(args, 2),
					"expression", seqGetA(args, 1),
					"unit", dlhMapDatePart(asExpr(seqGetA(args, 0)), dialect.FlagsFor("")),
					"date_part_boundary", true,
				)
			},
			"TIME_FROM_PARTS": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.TimeFromParts,
					"hour", seqGetA(args, 0),
					"min", seqGetA(args, 1),
					"sec", seqGetA(args, 2),
					"nano", seqGetA(args, 3),
					"overflow", true,
				)
			},
			"TIMESTAMPADD": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.DateAdd,
					"this", seqGetA(args, 2),
					"expression", seqGetA(args, 1),
					"unit", dlhMapDatePart(asExpr(seqGetA(args, 0)), dialect.FlagsFor("")),
				)
			},
			"TIMESTAMPDIFF": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.DateDiff,
					"this", seqGetA(args, 2),
					"expression", seqGetA(args, 1),
					"unit", dlhMapDatePart(asExpr(seqGetA(args, 0)), dialect.FlagsFor("")),
					"date_part_boundary", true,
				)
			},
			"TIMESTAMPFROMPARTS":       snowflakeBuildTimestampFromParts,
			"TIMESTAMP_FROM_PARTS":     snowflakeBuildTimestampFromParts,
			"TIMESTAMPNTZFROMPARTS":    snowflakeBuildTimestampFromParts,
			"TIMESTAMP_NTZ_FROM_PARTS": snowflakeBuildTimestampFromParts,
			"TRUNC": func(p *Parser, args []any) *exp.Expression {
				return buildTrunc(p, args, true, "", false, true)
			},
			"TRUNCATE": func(p *Parser, args []any) *exp.Expression {
				return buildTrunc(p, args, true, "", false, true)
			},
			"TRY_DECRYPT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Decrypt,
					"this", seqGetA(args, 0),
					"passphrase", seqGetA(args, 1),
					"aad", seqGetA(args, 2),
					"encryption_method", seqGetA(args, 3),
					"safe", true,
				)
			},
			"TRY_DECRYPT_RAW": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.DecryptRaw,
					"this", seqGetA(args, 0),
					"key", seqGetA(args, 1),
					"iv", seqGetA(args, 2),
					"aad", seqGetA(args, 3),
					"encryption_method", seqGetA(args, 4),
					"aead", seqGetA(args, 5),
					"safe", true,
				)
			},
			"TRY_PARSE_JSON": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.ParseJSON, "this", seqGetA(args, 0), "safe", true)
			},
			"TRY_TO_BINARY": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.ToBinary,
					"this", seqGetA(args, 0), "format", seqGetA(args, 1), "safe", true,
				)
			},
			"TRY_TO_BOOLEAN": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.ToBoolean, "this", seqGetA(args, 0), "safe", true)
			},
			"TRY_TO_DATE":    snowflakeBuildDatetime("TRY_TO_DATE", exp.DTypeDATE, true),
			"TRY_TO_DECIMAL": toNumber(true),
			"TRY_TO_NUMBER":  toNumber(true),
			"TRY_TO_NUMERIC": toNumber(true),
			"TRY_TO_DOUBLE": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.ToDouble,
					"this", seqGetA(args, 0), "format", seqGetA(args, 1), "safe", true,
				)
			},
			"TRY_TO_FILE": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.ToFile,
					"this", seqGetA(args, 0), "path", seqGetA(args, 1), "safe", true,
				)
			},
			"TRY_TO_TIME":          snowflakeBuildDatetime("TRY_TO_TIME", exp.DTypeTIME, true),
			"TRY_TO_TIMESTAMP":     snowflakeBuildDatetime("TRY_TO_TIMESTAMP", exp.DTypeTIMESTAMP, true),
			"TRY_TO_TIMESTAMP_LTZ": snowflakeBuildDatetime("TRY_TO_TIMESTAMP_LTZ", exp.DTypeTIMESTAMPLTZ, true),
			"TRY_TO_TIMESTAMP_NTZ": snowflakeBuildDatetime("TRY_TO_TIMESTAMP_NTZ", exp.DTypeTIMESTAMPNTZ, true),
			"TRY_TO_TIMESTAMP_TZ":  snowflakeBuildDatetime("TRY_TO_TIMESTAMP_TZ", exp.DTypeTIMESTAMPTZ, true),
			"TO_CHAR":              buildTimetostrOrTochar,
			"TO_DATE":              snowflakeBuildDatetime("TO_DATE", exp.DTypeDATE, false),
			"TO_DECIMAL":           toNumber(false),
			"TO_NUMBER":            toNumber(false),
			"TO_NUMERIC":           toNumber(false),
			"TO_TIME":              snowflakeBuildDatetime("TO_TIME", exp.DTypeTIME, false),
			"TO_TIMESTAMP":         snowflakeBuildDatetime("TO_TIMESTAMP", exp.DTypeTIMESTAMP, false),
			"TO_TIMESTAMP_LTZ":     snowflakeBuildDatetime("TO_TIMESTAMP_LTZ", exp.DTypeTIMESTAMPLTZ, false),
			"TO_TIMESTAMP_NTZ":     snowflakeBuildDatetime("TO_TIMESTAMP_NTZ", exp.DTypeTIMESTAMPNTZ, false),
			"TO_TIMESTAMP_TZ":      snowflakeBuildDatetime("TO_TIMESTAMP_TZ", exp.DTypeTIMESTAMPTZ, false),
			"TO_GEOGRAPHY": func(p *Parser, args []any) *exp.Expression {
				if len(args) == 1 {
					return castExpr(asExpr(args[0]), snowflakeDataType(exp.DTypeGEOGRAPHY))
				}
				return exp.New(exp.Anonymous, "this", "TO_GEOGRAPHY", "expressions", args)
			},
			"TO_GEOMETRY": func(p *Parser, args []any) *exp.Expression {
				if len(args) == 1 {
					return castExpr(asExpr(args[0]), snowflakeDataType(exp.DTypeGEOMETRY))
				}
				return exp.New(exp.Anonymous, "this", "TO_GEOMETRY", "expressions", args)
			},
			"TO_VARCHAR": buildTimetostrOrTochar,
			"ZEROIFNULL": snowflakeBuildIfFromZeroifnull,
			"LIKE":       buildLikeDlh(exp.Like, false),
			"ILIKE":      buildLikeDlh(exp.ILike, false),
			"SEARCH":     snowflakeBuildSearch,
			"SPLIT_PART": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.SplitPart,
					"this", seqGetA(args, 0),
					"delimiter", seqGetA(args, 1),
					"part_index", seqGetA(args, 2),
					"part_index_zero_as_one", true,
					"empty_delimiter_returns_whole", true,
				)
			},
			"STRTOK": func(p *Parser, args []any) *exp.Expression {
				var delimiter any = seqGetA(args, 1)
				if asExpr(delimiter) == nil {
					delimiter = literalString(" ")
				}
				var partIndex any = seqGetA(args, 2)
				if asExpr(partIndex) == nil {
					partIndex = literalNumber("1")
				}
				return exp.New(exp.Strtok,
					"this", seqGetA(args, 0),
					"delimiter", delimiter,
					"part_index", partIndex,
				)
			},
			"STRTOK_TO_ARRAY": func(p *Parser, args []any) *exp.Expression {
				var expression any = seqGetA(args, 1)
				if asExpr(expression) == nil {
					expression = literalString(" ")
				}
				return exp.New(exp.StrtokToArray,
					"this", seqGetA(args, 0),
					"expression", expression,
				)
			},
			"UNICODE": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Unicode, "this", seqGetA(args, 0), "empty_is_zero", true)
			},
		},

		FunctionParsers: map[string]func(p *Parser) *exp.Expression{
			"DATE_PART":                  snowflakeParseDatePart,
			"DIRECTORY":                  snowflakeParseDirectory,
			"OBJECT_CONSTRUCT_KEEP_NULL": func(p *Parser) *exp.Expression { return p.parseJSONObject(false) },
			"LISTAGG":                    func(p *Parser) *exp.Expression { return p.parseStringAgg() },
			"SEMANTIC_VIEW":              snowflakeParseSemanticView,
			"SUBSTR":                     func(p *Parser) *exp.Expression { return p.parseSubstring() },
		},

		RangeParsers: map[tokens.TokenType]func(p *Parser, this *exp.Expression) *exp.Expression{
			tokens.RLIKE: func(p *Parser, this *exp.Expression) *exp.Expression {
				return p.expr(exp.New(exp.RegexpLike,
					"this", this, "expression", p.parseBitwise(), "full_match", true,
				))
			},
		},

		AlterParsers: map[string]func(p *Parser) any{
			"MODIFY":  func(p *Parser) any { return anyOrNil(p.parseAlterTableAlter()) },
			"SESSION": func(p *Parser) any { return anyOrNil(snowflakeParseAlterSession(p)) },
			"UNSET": func(p *Parser) any {
				return anyOrNil(p.expr(exp.New(exp.Set,
					"tag", p.matchTextSeq("TAG"),
					"expressions", exp.ToList(p.parseCSV(func(pp *Parser) *exp.Expression {
						return pp.parseIdVar(true, nil)
					})),
					"unset", true,
				)))
			},
		},

		StatementParsers: map[tokens.TokenType]func(p *Parser) *exp.Expression{
			tokens.GET:  snowflakeParseGet,
			tokens.PUT:  snowflakeParsePut,
			tokens.SHOW: snowflakeParseShow,
		},

		PropertyParsers: map[string]func(p *Parser) any{
			"CREDENTIALS": func(p *Parser) any { return snowflakeParseCredentialsProperty(p) },
			"FILE_FORMAT": func(p *Parser) any { return snowflakeParseFileFormatProperty(p) },
			"LOCATION":    func(p *Parser) any { return snowflakeParseLocationProperty(p) },
			"ROW": func(p *Parser) any {
				if p.matchTextSeq("ACCESS", "POLICY") {
					return snowflakeParseRowAccessPolicy(p)
				}
				return p.parseRow()
			},
			"TAG": func(p *Parser) any { return snowflakeParseTag(p) },
			"USING": func(p *Parser) any {
				if p.matchTextSeq("TEMPLATE") {
					return p.expr(exp.New(exp.UsingTemplateProperty, "this", p.parseStatement()))
				}
				return nil
			},
		},

		TypeConverters: map[exp.DType]func(p *Parser, dataType *exp.Expression) *exp.Expression{
			// https://docs.snowflake.com/en/sql-reference/data-types-numeric#number
			exp.DTypeDECIMAL: func(p *Parser, dataType *exp.Expression) *exp.Expression {
				return buildDefaultDecimalType(intPtr(38), intPtr(0))(dataType)
			},
		},

		ShowParsers: snowflakeShowParsers,

		ConstraintParsers: map[string]func(p *Parser) *exp.Expression{
			"WITH":       snowflakeParseWithConstraint,
			"MASKING":    snowflakeParseWithConstraint,
			"PROJECTION": snowflakeParseWithConstraint,
			"TAG":        snowflakeParseWithConstraint,
		},

		Lambdas: map[tokens.TokenType]func(p *Parser, expressions []*exp.Expression) *exp.Expression{
			tokens.ARROW: func(p *Parser, expressions []*exp.Expression) *exp.Expression {
				this := p.replaceLambda(p.parseAssignment(), expressions)
				exprs := []any{}
				for _, e := range expressions {
					if e.Is(exp.Cast) {
						exprs = append(exprs, e.This())
					} else {
						exprs = append(exprs, e)
					}
				}
				return p.expr(exp.New(exp.Lambda, "this", this, "expressions", exprs))
			},
		},

		ColumnOperators: map[tokens.TokenType]func(p *Parser, this, field *exp.Expression) *exp.Expression{
			tokens.EXCLAMATION: func(p *Parser, this, attr *exp.Expression) *exp.Expression {
				return p.expr(exp.New(exp.ModelAttribute, "this", this, "expression", attr))
			},
		},

		NegateRange:          snowflakeNegateRange,
		BuildCast:            snowflakeBuildCast,
		ParseBracketKeyValue: snowflakeParseBracketKeyValue,
		ParseCreate:          snowflakeParseCreate,
		ParseDescribe:        snowflakeParseDescribe,
		ParseFileLocation:    snowflakeParseFileLocation,
		ParseForeignKey:      snowflakeParseForeignKey,
		ParseIdVar:           snowflakeParseIdVar,
		ParseLambdaArg:       snowflakeParseLambdaArg,
		ParseLateral:         snowflakeParseLateral,
		ParsePosition:        snowflakeParsePosition,
		ParseSetFull:         snowflakeParseSetFull,
		ParseSubstring:       snowflakeParseSubstring,
		ParseTable:           snowflakeParseTable,
		ParseTableParts:      snowflakeParseTableParts,
		ParseUse:             snowflakeParseUse,
		ParseWindow:          snowflakeParseWindow,
		ParseWithProperty:    snowflakeParseWithProperty,
	})
}
