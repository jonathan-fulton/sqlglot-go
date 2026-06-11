package generator

// family4.go ports the tail of Python sqlglot's generator.py — every method
// whose `def` line falls in [5100, 6180]: lastday_sql .. renameindex_sql,
// including the plain helpers defined in that range (_jsonpathkey_sql,
// _jsonpathsubscript_sql, _simplify_unless_literal, _embed_ignore_nulls,
// scope_resolution, _add_arrayagg_null_filter, _grant_or_revoke_sql and
// get_put_sql). Non-handler helpers that live outside the range are ported
// here as f4-prefixed local copies.

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode"

	"github.com/jonathan-fulton/sqlglot-go/exp"
)

func init() {
	registerHandlers(map[exp.Kind]handler{
		exp.LastDay:                         (*Generator).lastdaySQL,
		exp.DateAdd:                         (*Generator).dateaddSQL,
		exp.ArrayAny:                        (*Generator).arrayanySQL,
		exp.Struct:                          (*Generator).structSQL,
		exp.PartitionRange:                  (*Generator).partitionrangeSQL,
		exp.TruncateTable:                   (*Generator).truncatetableSQL,
		exp.Convert:                         (*Generator).convertSQL,
		exp.CopyParameter:                   (*Generator).copyparameterSQL,
		exp.Credentials:                     (*Generator).credentialsSQL,
		exp.Copy:                            (*Generator).copySQL,
		exp.Semicolon:                       (*Generator).semicolonSQL,
		exp.DataDeletionProperty:            (*Generator).datadeletionpropertySQL,
		exp.MaskingPolicyColumnConstraint:   (*Generator).maskingpolicycolumnconstraintSQL,
		exp.GapFill:                         (*Generator).gapfillSQL,
		exp.ScopeResolution:                 (*Generator).scoperesolutionSQL,
		exp.ParseJSON:                       (*Generator).parsejsonSQL,
		exp.Rand:                            (*Generator).randSQL,
		exp.Changes:                         (*Generator).changesSQL,
		exp.Pad:                             (*Generator).padSQL,
		exp.Summarize:                       (*Generator).summarizeSQL,
		exp.ExplodingGenerateSeries:         (*Generator).explodinggenerateseriesSQL,
		exp.ConvertTimezone:                 (*Generator).converttimezoneSQL,
		exp.JSON:                            (*Generator).jsonSQL,
		exp.JSONValue:                       (*Generator).jsonvalueSQL,
		exp.SkipJSONColumn:                  (*Generator).skipjsoncolumnSQL,
		exp.ConditionalInsert:               (*Generator).conditionalinsertSQL,
		exp.MultitableInserts:               (*Generator).multitableinsertsSQL,
		exp.OnCondition:                     (*Generator).onconditionSQL,
		exp.JSONExtractQuote:                (*Generator).jsonextractquoteSQL,
		exp.JSONExists:                      (*Generator).jsonexistsSQL,
		exp.ArrayAgg:                        (*Generator).arrayaggSQL,
		exp.Slice:                           (*Generator).sliceSQL,
		exp.Apply:                           (*Generator).applySQL,
		exp.Grant:                           (*Generator).grantSQL,
		exp.Revoke:                          (*Generator).revokeSQL,
		exp.GrantPrivilege:                  (*Generator).grantprivilegeSQL,
		exp.GrantPrincipal:                  (*Generator).grantprincipalSQL,
		exp.Columns:                         (*Generator).columnsSQL,
		exp.Overlay:                         (*Generator).overlaySQL,
		exp.ToDouble:                        (*Generator).todoubleSQL,
		exp.String:                          (*Generator).stringSQL,
		exp.Median:                          (*Generator).medianSQL,
		exp.OverflowTruncateBehavior:        (*Generator).overflowtruncatebehaviorSQL,
		exp.UnixSeconds:                     (*Generator).unixsecondsSQL,
		exp.ArraySize:                       (*Generator).arraysizeSQL,
		exp.Attach:                          (*Generator).attachSQL,
		exp.Detach:                          (*Generator).detachSQL,
		exp.AttachOption:                    (*Generator).attachoptionSQL,
		exp.WatermarkColumnConstraint:       (*Generator).watermarkcolumnconstraintSQL,
		exp.EncodeProperty:                  (*Generator).encodepropertySQL,
		exp.IncludeProperty:                 (*Generator).includepropertySQL,
		exp.XMLElement:                      (*Generator).xmlelementSQL,
		exp.XMLKeyValueOption:               (*Generator).xmlkeyvalueoptionSQL,
		exp.PartitionByRangeProperty:        (*Generator).partitionbyrangepropertySQL,
		exp.PartitionByRangePropertyDynamic: (*Generator).partitionbyrangepropertydynamicSQL,
		exp.UnpivotColumns:                  (*Generator).unpivotcolumnsSQL,
		exp.AnalyzeSample:                   (*Generator).analyzesampleSQL,
		exp.AnalyzeStatistics:               (*Generator).analyzestatisticsSQL,
		exp.AnalyzeHistogram:                (*Generator).analyzehistogramSQL,
		exp.AnalyzeDelete:                   (*Generator).analyzedeleteSQL,
		exp.AnalyzeListChainedRows:          (*Generator).analyzelistchainedrowsSQL,
		exp.AnalyzeValidate:                 (*Generator).analyzevalidateSQL,
		exp.Analyze:                         (*Generator).analyzeSQL,
		exp.XMLTable:                        (*Generator).xmltableSQL,
		exp.XMLNamespace:                    (*Generator).xmlnamespaceSQL,
		exp.Export:                          (*Generator).exportSQL,
		exp.Declare:                         (*Generator).declareSQL,
		exp.DeclareItem:                     (*Generator).declareitemSQL,
		exp.RecursiveWithSearch:             (*Generator).recursivewithsearchSQL,
		exp.ParameterizedAgg:                (*Generator).parameterizedaggSQL,
		exp.AnonymousAggFunc:                (*Generator).anonymousaggfuncSQL,
		exp.CombinedAggFunc:                 (*Generator).combinedaggfuncSQL,
		exp.CombinedParameterizedAgg:        (*Generator).combinedparameterizedaggSQL,
		exp.Show:                            (*Generator).showSQL,
		exp.Install:                         (*Generator).installSQL,
		exp.TranslateCharacters:             (*Generator).translatecharactersSQL,
		exp.DecodeCase:                      (*Generator).decodecaseSQL,
		exp.SemanticView:                    (*Generator).semanticviewSQL,
		exp.GetExtract:                      (*Generator).getextractSQL,
		exp.DateFromUnixDate:                (*Generator).datefromunixdateSQL,
		exp.Space:                           (*Generator).spaceSQL,
		exp.BuildProperty:                   (*Generator).buildpropertySQL,
		exp.RefreshTriggerProperty:          (*Generator).refreshtriggerpropertySQL,
		exp.ModelAttribute:                  (*Generator).modelattributeSQL,
		exp.DirectoryStage:                  (*Generator).directorystageSQL,
		exp.Uuid:                            (*Generator).uuidSQL,
		exp.Initcap:                         (*Generator).initcapSQL,
		exp.Localtime:                       (*Generator).localtimeSQL,
		exp.Localtimestamp:                  (*Generator).localtimestampSQL,
		exp.WeekStart:                       (*Generator).weekstartSQL,
		exp.Chr:                             (*Generator).chrSQL,
		exp.Block:                           (*Generator).blockSQL,
		exp.StoredProcedure:                 (*Generator).storedprocedureSQL,
		exp.IfBlock:                         (*Generator).ifblockSQL,
		exp.WhileBlock:                      (*Generator).whileblockSQL,
		exp.Execute:                         (*Generator).executeSQL,
		exp.ExecuteSql:                      (*Generator).executesqlSQL,
		exp.AlterModifySqlSecurity:          (*Generator).altermodifysqlsecuritySQL,
		exp.UsingProperty:                   (*Generator).usingpropertySQL,
		exp.RenameIndex:                     (*Generator).renameindexSQL,
		// NOTE: exp.Put and exp.Get are base TRANSFORMS keys (owned by the
		// gen-core family); their lambdas call getPutSQL below. The JSONPath*
		// kinds are also TRANSFORMS keys; jsonpathkeySQL/jsonpathsubscriptSQL
		// below are the methods their lambdas call.
	})
}

// f4BaseTypeMapping is the base dialect TYPE_MAPPING, used by f4Cast for
// Python exp.cast calls that don't pass a dialect.
var f4BaseTypeMapping = SettingsFor("").TypeMapping

// f4DialectName mirrors Python's self.dialect.__class__.__name__ in warning
// messages; per PORTING.md the base dialect maps to "Generator".
func (g *Generator) f4DialectName() string {
	if g.DialectName == "" {
		return "Generator"
	}
	return g.DialectName
}

// f4Str renders a raw (non-expression) arg value the way a Python f-string
// would.
func f4Str(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "True"
		}
		return "False"
	case json.Number:
		return x.String()
	default:
		return fmt.Sprintf("%v", x)
	}
}

// f4LiteralNumber / f4LiteralString mirror exp.Literal.number / .string.
func f4LiteralNumber(s string) *exp.Expression {
	return exp.New(exp.Literal, "this", s, "is_string", false)
}

func f4LiteralString(s string) *exp.Expression {
	return exp.New(exp.Literal, "this", s, "is_string", true)
}

// f4IsInt mirrors Expression.is_int (a number literal whose value is an int).
func f4IsInt(e *exp.Expression) bool {
	if e == nil {
		return false
	}
	if e.Is(exp.Neg) {
		return f4IsInt(e.This())
	}
	if !e.IsExactly(exp.Literal) || e.GetBool("is_string") {
		return false
	}
	s := e.Name()
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// f4WrapIf mirrors expressions._wrap: parenthesize if e is an instance of base.
func f4WrapIf(e *exp.Expression, base exp.Kind) *exp.Expression {
	if e.Is(base) {
		return exp.New(exp.Paren, "this", e)
	}
	return e
}

// f4Binop mirrors Condition._binop (copies both operands).
func f4Binop(kind exp.Kind, this, other *exp.Expression) *exp.Expression {
	t := this.Copy()
	o := other.Copy()
	if !t.Is(kind) && !o.Is(kind) {
		t = f4WrapIf(t, exp.Binary)
		o = f4WrapIf(o, exp.Binary)
	}
	return exp.New(kind, "this", t, "expression", o)
}

// f4Combine mirrors expressions._combine (wrap=True).
func f4Combine(op exp.Kind, copy bool, exprs ...*exp.Expression) *exp.Expression {
	conds := make([]*exp.Expression, len(exprs))
	for i, x := range exprs {
		if copy {
			conds[i] = x.Copy()
		} else {
			conds[i] = x
		}
	}
	this := conds[0]
	rest := conds[1:]
	if len(rest) > 0 {
		this = f4WrapIf(this, exp.Connector)
	}
	for _, x := range rest {
		this = exp.New(op, "this", this, "expression", f4WrapIf(x, exp.Connector))
	}
	return this
}

func f4And(copy bool, exprs ...*exp.Expression) *exp.Expression {
	return f4Combine(exp.And, copy, exprs...)
}

func f4Or(copy bool, exprs ...*exp.Expression) *exp.Expression {
	return f4Combine(exp.Or, copy, exprs...)
}

// f4Not mirrors expressions.not_.
func f4Not(e *exp.Expression, copy bool) *exp.Expression {
	c := e
	if copy {
		c = e.Copy()
	}
	return exp.New(exp.Not, "this", f4WrapIf(c, exp.Connector))
}

// f4Paren mirrors expressions.paren.
func f4Paren(e *exp.Expression, copy bool) *exp.Expression {
	c := e
	if copy {
		c = e.Copy()
	}
	return exp.New(exp.Paren, "this", c)
}

// f4Cast mirrors expressions.cast for the simple data types used in this
// family (copies the expression; the is_type check is subsumed by the
// TYPE_MAPPING equivalence check for non-parameterized types).
func f4Cast(this *exp.Expression, to exp.DType, typeMapping map[exp.DType]string) *exp.Expression {
	expr := this.Copy()
	dataType := exp.New(exp.DataType, "this", to)

	if expr.Is(exp.Cast) {
		existing, _ := expr.GetExpr("to").Get("this").(exp.DType)
		exMapped, ok := typeMapping[existing]
		if !ok {
			exMapped = string(existing)
		}
		newMapped, ok := typeMapping[to]
		if !ok {
			newMapped = string(to)
		}
		if exMapped == newMapped {
			return expr
		}
	}

	c := exp.New(exp.Cast, "this", expr, "to", dataType)
	c.SetType(dataType)
	return c
}

// f4Alias mirrors expressions.alias_ for the table=False case (copies the
// expression).
func f4Alias(expression *exp.Expression, alias any) *exp.Expression {
	e := expression.Copy()
	aliasIdent := exp.ToIdentifierExpr(alias, nil, true)
	if e.Kind().String() != "Window" {
		for _, at := range e.Kind().ArgTypes() {
			if at.Name == "alias" {
				e.Set("alias", aliasIdent)
				return e
			}
		}
	}
	return exp.New(exp.Alias, "this", e, "alias", aliasIdent)
}

// f4UnitToStr mirrors sqlglot.dialects.dialect.unit_to_str.
func f4UnitToStr(e *exp.Expression, deflt string) *exp.Expression {
	unit := e.GetExpr("unit")
	if unit == nil {
		if deflt != "" {
			return f4LiteralString(deflt)
		}
		return nil
	}

	if unit.Is(exp.Placeholder) || !unit.IsExactly(exp.Var, exp.Literal) {
		return unit
	}

	return f4LiteralString(unit.Name())
}

// f4Properties is a local copy of Generator.properties (generator.py:2023),
// which is owned by another family.
func (g *Generator) f4Properties(properties *exp.Expression, prefix, sep, suffix string, wrapped bool) string {
	if properties != nil && len(properties.GetList("expressions")) > 0 {
		expressions := g.expressions(properties, exprsOpts{Sep: sep, SepEmpty: sep == "", NoIndent: true})
		if expressions != "" {
			if wrapped {
				expressions = g.wrap(expressions)
			}
			space := ""
			if strings.TrimSpace(prefix) != "" {
				space = " "
			}
			return prefix + space + expressions + suffix
		}
	}
	return ""
}

// f4TSQLConvertFormatMapping is TSQL.CONVERT_FORMAT_MAPPING
// (dialects/tsql.py), needed by convert_sql.
var f4TSQLConvertFormatMapping = map[string]string{
	"0":   "%b %d %Y %-I:%M%p",
	"1":   "%m/%d/%y",
	"2":   "%y.%m.%d",
	"3":   "%d/%m/%y",
	"4":   "%d.%m.%y",
	"5":   "%d-%m-%y",
	"6":   "%d %b %y",
	"7":   "%b %d, %y",
	"8":   "%H:%M:%S",
	"9":   "%b %d %Y %-I:%M:%S:%f%p",
	"10":  "mm-dd-yy",
	"11":  "yy/mm/dd",
	"12":  "yymmdd",
	"13":  "%d %b %Y %H:%M:ss:%f",
	"14":  "%H:%M:%S:%f",
	"20":  "%Y-%m-%d %H:%M:%S",
	"21":  "%Y-%m-%d %H:%M:%S.%f",
	"22":  "%m/%d/%y %-I:%M:%S %p",
	"23":  "%Y-%m-%d",
	"24":  "%H:%M:%S",
	"25":  "%Y-%m-%d %H:%M:%S.%f",
	"100": "%b %d %Y %-I:%M%p",
	"101": "%m/%d/%Y",
	"102": "%Y.%m.%d",
	"103": "%d/%m/%Y",
	"104": "%d.%m.%Y",
	"105": "%d-%m-%Y",
	"106": "%d %b %Y",
	"107": "%b %d, %Y",
	"108": "%H:%M:%S",
	"109": "%b %d %Y %-I:%M:%S:%f%p",
	"110": "%m-%d-%Y",
	"111": "%Y/%m/%d",
	"112": "%Y%m%d",
	"113": "%d %b %Y %H:%M:%S:%f",
	"114": "%H:%M:%S:%f",
	"120": "%Y-%m-%d %H:%M:%S",
	"121": "%Y-%m-%d %H:%M:%S.%f",
	"126": "%Y-%m-%dT%H:%M:%S.%f",
}

// lastday_sql
func (g *Generator) lastdaySQL(e *exp.Expression) string {
	if g.settings.LastDaySupportsDatePart {
		return g.functionFallbackSQL(e)
	}

	unit := e.Text("unit")
	if unit != "" && unit != "MONTH" {
		g.unsupported("Date parts are not supported in LAST_DAY.")
	}

	return g.funcSQL("LAST_DAY", e.ThisValue())
}

// dateadd_sql
func (g *Generator) dateaddSQL(e *exp.Expression) string {
	return g.funcSQL("DATE_ADD", e.ThisValue(), e.Get("expression"), f4UnitToStr(e, "DAY"))
}

// arrayany_sql
func (g *Generator) arrayanySQL(e *exp.Expression) string {
	if g.settings.CanImplementArrayAny {
		filtered := exp.New(exp.ArrayFilter, "this", e.Get("this"), "expression", e.Get("expression"))
		filteredNotEmpty := f4Binop(exp.NEQ, exp.New(exp.ArraySize, "this", filtered), f4LiteralNumber("0"))
		originalIsEmpty := f4Binop(exp.EQ, exp.New(exp.ArraySize, "this", e.Get("this")), f4LiteralNumber("0"))
		return g.sql(f4Paren(f4Or(true, originalIsEmpty, filteredNotEmpty), true))
	}

	// SQLGlot's executor supports ARRAY_ANY, so we don't wanna warn for the
	// SQLGlot (base) dialect.
	if g.DialectName != "" {
		g.unsupported("ARRAY_ANY is unsupported")
	}

	return g.functionFallbackSQL(e)
}

// struct_sql
func (g *Generator) structSQL(e *exp.Expression) string {
	items := e.GetList("expressions")
	newItems := make([]any, 0, len(items))
	for _, item := range items {
		x, ok := item.(*exp.Expression)
		if ok && x.Is(exp.PropertyEQ) {
			var alias any
			if x.This().IsString() {
				alias = x.Name()
			} else {
				alias = x.This()
			}
			newItems = append(newItems, f4Alias(x.Expr(), alias))
		} else {
			newItems = append(newItems, item)
		}
	}
	e.Set("expressions", newItems)

	return g.functionFallbackSQL(e)
}

// partitionrange_sql
func (g *Generator) partitionrangeSQL(e *exp.Expression) string {
	low := g.sql(e, "this")
	high := g.sql(e, "expression")

	return low + " TO " + high
}

// truncatetable_sql
func (g *Generator) truncatetableSQL(e *exp.Expression) string {
	target := "TABLE"
	if truthyValue(e.Get("is_database")) {
		target = "DATABASE"
	}
	tables := " " + g.expressions(e, exprsOpts{})

	exists := ""
	if truthyValue(e.Get("exists")) {
		exists = " IF EXISTS"
	}

	onCluster := g.sql(e, "cluster")
	if onCluster != "" {
		onCluster = " " + onCluster
	}

	identity := g.sql(e, "identity")
	if identity != "" {
		identity = " " + identity + " IDENTITY"
	}

	option := g.sql(e, "option")
	if option != "" {
		option = " " + option
	}

	partition := g.sql(e, "partition")
	if partition != "" {
		partition = " " + partition
	}

	return "TRUNCATE " + target + exists + tables + onCluster + identity + option + partition
}

// convert_sql — transpiles T-SQL's CONVERT function.
func (g *Generator) convertSQL(e *exp.Expression) string {
	to := e.This()
	value := e.Expr()
	style := e.GetExpr("style")
	safe := e.Get("safe")
	strict := e.Get("strict")

	if to == nil || value == nil {
		return ""
	}

	// Retrieve length of datatype and override to default if not specified
	toThis, _ := to.Get("this").(exp.DType)
	if len(to.Expressions()) == 0 && g.settings.ParameterizableTextTypes[toThis] {
		to = exp.New(exp.DataType, "this", toThis, "expressions", exp.NewList(f4LiteralNumber("30")), "nested", false)
	}

	var transformed *exp.Expression
	castKind := exp.TryCast
	if truthyValue(strict) {
		castKind = exp.Cast
	}

	// Check whether a conversion with format (T-SQL calls this 'style') is applicable
	if style.Is(exp.Literal) && f4IsInt(style) {
		styleValue := style.Name()
		convertedStyle, ok := f4TSQLConvertFormatMapping[styleValue]
		if !ok {
			g.unsupported(fmt.Sprintf("Unsupported T-SQL 'style' value: %s", styleValue))
		}

		format := f4LiteralString(convertedStyle)

		toThis, _ = to.Get("this").(exp.DType)
		switch {
		case toThis == exp.DTypeDATE:
			transformed = exp.New(exp.StrToDate, "this", value, "format", format)
		case toThis == exp.DTypeDATETIME || toThis == exp.DTypeDATETIME2:
			transformed = exp.New(exp.StrToTime, "this", value, "format", format)
		case g.settings.ParameterizableTextTypes[toThis]:
			transformed = exp.New(castKind,
				"this", exp.New(exp.TimeToStr, "this", value, "format", format), "to", to, "safe", safe)
		case toThis == exp.DTypeTEXT:
			transformed = exp.New(exp.TimeToStr, "this", value, "format", format)
		}
	}

	if transformed == nil {
		transformed = exp.New(castKind, "this", value, "to", to, "safe", safe)
	}

	return g.sql(transformed)
}

// f4SafeJSONPathKey mirrors SAFE_JSON_PATH_KEY_RE (= exp.SAFE_IDENTIFIER_RE).
func f4SafeJSONPathKey(name string) bool {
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

// _jsonpathkey_sql
func (g *Generator) jsonpathkeySQL(e *exp.Expression) string {
	thisVal := e.Get("this")
	if x, ok := thisVal.(*exp.Expression); ok && x.Is(exp.JSONPathWildcard) {
		this := g.f4JSONPathPart(x)
		if this != "" {
			return "." + this
		}
		return ""
	}

	if s, ok := thisVal.(string); ok {
		safe := f4SafeJSONPathKey(s)
		if f := g.virtual.SafeJSONPathKey; f != nil {
			safe = f(s)
		}
		if safe {
			return "." + s
		}
	}

	this := g.f4JSONPathPart(thisVal)
	if g.quoteJSONPathKeyUsingBrackets && g.settings.JsonPathBracketedKeySupported {
		return "[" + this + "]"
	}
	return "." + this
}

// _jsonpathsubscript_sql
func (g *Generator) jsonpathsubscriptSQL(e *exp.Expression) string {
	this := g.f4JSONPathPart(e.Get("this"))
	if this != "" {
		return "[" + this + "]"
	}
	return ""
}

// f4JSONPathPartTransforms is a local copy of jsonpath.JSON_PATH_PART_TRANSFORMS.
// It is populated in init to break the initialization cycle with f4JSONPathPart.
var f4JSONPathPartTransforms map[exp.Kind]func(*Generator, *exp.Expression) string

func init() {
	f4JSONPathPartTransforms = f4MakeJSONPathPartTransforms()
}

func f4MakeJSONPathPartTransforms() map[exp.Kind]func(*Generator, *exp.Expression) string {
	return map[exp.Kind]func(*Generator, *exp.Expression) string{
		exp.JSONPathFilter: func(g *Generator, e *exp.Expression) string {
			return "?" + f4Str(e.Get("this"))
		},
		exp.JSONPathKey: (*Generator).jsonpathkeySQL,
		exp.JSONPathRecursive: func(g *Generator, e *exp.Expression) string {
			if v := e.Get("this"); truthyValue(v) {
				return ".." + f4Str(v)
			}
			return ".."
		},
		exp.JSONPathRoot: func(*Generator, *exp.Expression) string { return "$" },
		exp.JSONPathScript: func(g *Generator, e *exp.Expression) string {
			return "(" + f4Str(e.Get("this"))
		},
		exp.JSONPathSelector: func(g *Generator, e *exp.Expression) string {
			return "[" + g.f4JSONPathPart(e.Get("this")) + "]"
		},
		exp.JSONPathSlice: func(g *Generator, e *exp.Expression) string {
			var parts []string
			for _, key := range []string{"start", "end", "step"} {
				p := e.Get(key)
				if p == nil {
					continue
				}
				if b, ok := p.(bool); ok && !b {
					parts = append(parts, "")
					continue
				}
				parts = append(parts, g.f4JSONPathPart(p))
			}
			return strings.Join(parts, ":")
		},
		exp.JSONPathSubscript: (*Generator).jsonpathsubscriptSQL,
		exp.JSONPathUnion: func(g *Generator, e *exp.Expression) string {
			var parts []string
			for _, p := range e.GetList("expressions") {
				parts = append(parts, g.f4JSONPathPart(p))
			}
			return "[" + strings.Join(parts, ",") + "]"
		},
		exp.JSONPathWildcard: func(*Generator, *exp.Expression) string { return "*" },
	}
}

// f4JSONPathPart is a local copy of Generator.json_path_part
// (generator.py:3730), which is owned by another family.
func (g *Generator) f4JSONPathPart(v any) string {
	if e, ok := v.(*exp.Expression); ok {
		if e == nil {
			return ""
		}
		if e.Is(exp.JSONPathPart) {
			transform, ok := f4JSONPathPartTransforms[e.Kind()]
			if !ok || !g.settings.SupportedJsonPathParts[e.Kind()] {
				g.unsupported(fmt.Sprintf("Unsupported JSONPathPart type %s", e.Kind()))
				return ""
			}
			return transform(g, e)
		}
		return g.sql(e)
	}

	switch n := v.(type) {
	case int:
		return fmt.Sprintf("%d", n)
	case int64:
		return fmt.Sprintf("%d", n)
	case json.Number:
		return n.String()
	}

	s := f4Str(v)
	if g.quoteJSONPathKeyUsingBrackets && g.settings.JsonPathSingleQuoteEscape {
		// Faithful to upstream, which overwrites the single-quote-escaped
		// value with the raw one.
		return "\\'" + s + "\\'"
	}
	return "\"" + strings.ReplaceAll(s, "\"", "\\\"") + "\""
}

// _simplify_unless_literal — Python runs optimizer.simplify on non-literals;
// the Go optimizer hasn't been ported yet, so the expression is returned
// unchanged (only LIMIT_ONLY_LITERALS dialects are affected).
func (g *Generator) simplifyUnlessLiteral(e *exp.Expression) *exp.Expression {
	return e
}

// _embed_ignore_nulls
func (g *Generator) embedIgnoreNulls(e *exp.Expression, text string) string {
	this := e.This()
	for kind := range g.settings.RespectIgnoreNullsUnsupportedExpressions {
		if this.Is(kind) {
			g.unsupported(fmt.Sprintf(
				"RESPECT/IGNORE NULLS is not supported for %s in %s", this.Kind().Key(), g.f4DialectName()))
			return g.sql(this)
		}
	}

	if g.settings.IgnoreNullsInFunc && !truthyValue(e.MetaGet("inline")) {
		if g.settings.IgnoreNullsBeforeOrder {
			// The first modifier here will be the one closest to the AggFunc's arg
			mods := e.FindAll(exp.HavingMax, exp.Order, exp.Limit)
			sort.SliceStable(mods, func(i, j int) bool {
				return f4ModOrder(mods[i]) < f4ModOrder(mods[j])
			})

			if len(mods) > 0 {
				mod := mods[0]
				modThis := mod.This()
				inner := exp.New(e.Kind(), "this", modThis.Copy())
				inner.Meta()["inline"] = true
				modThis.Replace(inner)
				return g.sql(e.This())
			}
		}

		aggFunc := e.Find(exp.AggFunc)

		if aggFunc != nil {
			aggFuncSQL := g.sqlNoComment(aggFunc)
			aggFuncSQL = aggFuncSQL[:len(aggFuncSQL)-1] + " " + text + ")"
			return g.maybeComment(aggFuncSQL, nil, aggFunc.Comments(), false)
		}
	}

	return g.sql(e, "this") + " " + text
}

func f4ModOrder(e *exp.Expression) int {
	if e.Is(exp.HavingMax) {
		return 0
	}
	if e.Is(exp.Order) {
		return 1
	}
	return 2
}

// _replace_line_breaks is already ported as replaceLineBreaks in generator.go.

// copyparameter_sql
func (g *Generator) copyparameterSQL(e *exp.Expression) string {
	option := g.sql(e, "this")

	if len(e.GetList("expressions")) > 0 {
		upper := strings.ToUpper(option)

		// Snowflake FILE_FORMAT options are separated by whitespace
		sep := ", "
		if upper == "FILE_FORMAT" {
			sep = " "
		}

		// Databricks copy/format options do not set their list of values with EQ
		op := " = "
		if upper == "COPY_OPTIONS" || upper == "FORMAT_OPTIONS" {
			op = " "
		}
		values := g.expressions(e, exprsOpts{Flat: true, Sep: sep})
		return option + op + "(" + values + ")"
	}

	value := g.sql(e, "expression")

	if value == "" {
		return option
	}

	op := " "
	if g.settings.CopyParamsEqRequired {
		op = " = "
	}

	return option + op + value
}

// credentials_sql
func (g *Generator) credentialsSQL(e *exp.Expression) string {
	credExpr := e.Get("credentials")
	var credentials string
	if ce, ok := credExpr.(*exp.Expression); ok && ce.Is(exp.Literal) {
		// Redshift case: CREDENTIALS <string>
		credentials = g.sql(e, "credentials")
		if credentials != "" {
			credentials = "CREDENTIALS " + credentials
		}
	} else {
		// Snowflake case: CREDENTIALS = (...)
		credentials = g.expressions(e, exprsOpts{Key: "credentials", Flat: true, Sep: " "})
		if credExpr != nil {
			credentials = "CREDENTIALS = (" + credentials + ")"
		} else {
			credentials = ""
		}
	}

	storage := g.sql(e, "storage")
	if storage != "" {
		storage = "STORAGE_INTEGRATION = " + storage
	}

	encryption := g.expressions(e, exprsOpts{Key: "encryption", Flat: true, Sep: " "})
	if encryption != "" {
		encryption = " ENCRYPTION = (" + encryption + ")"
	}

	iamRole := g.sql(e, "iam_role")
	if iamRole != "" {
		iamRole = "IAM_ROLE " + iamRole
	}

	region := g.sql(e, "region")
	if region != "" {
		region = " REGION " + region
	}

	return credentials + storage + encryption + iamRole + region
}

// copy_sql
func (g *Generator) copySQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	if g.settings.CopyHasIntoKeyword {
		this = " INTO " + this
	} else {
		this = " " + this
	}

	credentials := g.sql(e, "credentials")
	if credentials != "" {
		credentials = g.seg(credentials, " ")
	}
	files := g.expressions(e, exprsOpts{Key: "files", Flat: true})
	kind := ""
	if files != "" {
		if truthyValue(e.Get("kind")) {
			kind = g.seg("FROM", " ")
		} else {
			kind = g.seg("TO", " ")
		}
	}

	sep := " "
	if g.flags.CopyParamsAreCsv {
		sep = ", "
	}
	params := g.expressions(e, exprsOpts{
		Key:       "params",
		Sep:       sep,
		NewLine:   true,
		SkipLast:  true,
		SkipFirst: true,
		NoIndent:  !g.settings.CopyParamsAreWrapped,
	})

	if params != "" {
		if g.settings.CopyParamsAreWrapped {
			params = " WITH (" + params + ")"
		} else if !g.Pretty && (files != "" || credentials != "") {
			params = " " + params
		}
	}

	return "COPY" + this + kind + " " + files + credentials + params
}

// semicolon_sql
func (g *Generator) semicolonSQL(e *exp.Expression) string {
	return ""
}

// datadeletionproperty_sql
func (g *Generator) datadeletionpropertySQL(e *exp.Expression) string {
	onSQL := "OFF"
	if truthyValue(e.Get("on")) {
		onSQL = "ON"
	}
	var filterCol, retentionPeriod any
	if s := g.sql(e, "filter_column"); s != "" {
		filterCol = "FILTER_COLUMN=" + s
	}
	if s := g.sql(e, "retention_period"); s != "" {
		retentionPeriod = "RETENTION_PERIOD=" + s
	}

	if filterCol != nil || retentionPeriod != nil {
		onSQL = g.funcSQL("ON", filterCol, retentionPeriod)
	}

	return "DATA_DELETION=" + onSQL
}

// maskingpolicycolumnconstraint_sql
func (g *Generator) maskingpolicycolumnconstraintSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	expressions := g.expressions(e, exprsOpts{Flat: true})
	if expressions != "" {
		expressions = " USING (" + expressions + ")"
	}
	return "MASKING POLICY " + this + expressions
}

// gapfill_sql
func (g *Generator) gapfillSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	this = "TABLE " + this
	args := []any{this}
	for _, k := range e.ArgKeys() {
		if k != "this" {
			args = append(args, e.Get(k))
		}
	}
	return g.funcSQL("GAP_FILL", args...)
}

// scope_resolution
func (g *Generator) scopeResolutionBase(rhs, scopeName string) string {
	var sn any
	if scopeName != "" {
		sn = scopeName
	}
	return g.funcSQL("SCOPE_RESOLUTION", sn, rhs)
}

// scoperesolution_sql
func (g *Generator) scoperesolutionSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	expr := e.Expr()

	var exprSQL string
	if expr.Is(exp.Func) {
		// T-SQL's CLR functions are case sensitive
		exprSQL = g.sql(expr, "this") + "(" + g.formatArgs(expr.GetList("expressions")...) + ")"
	} else {
		exprSQL = g.sql(e, "expression")
	}

	return g.scopeResolution(exprSQL, this)
}

// parsejson_sql
func (g *Generator) parsejsonSQL(e *exp.Expression) string {
	if g.settings.ParseJsonName == "" {
		return g.sql(e.ThisValue())
	}

	return g.funcSQL(g.settings.ParseJsonName, e.ThisValue(), e.Get("expression"))
}

// rand_sql
func (g *Generator) randSQL(e *exp.Expression) string {
	lower := g.sql(e, "lower")
	upper := g.sql(e, "upper")

	if lower != "" && upper != "" {
		return "(" + upper + " - " + lower + ") * " + g.funcSQL("RAND", e.ThisValue()) + " + " + lower
	}
	return g.funcSQL("RAND", e.ThisValue())
}

// changes_sql
func (g *Generator) changesSQL(e *exp.Expression) string {
	information := g.sql(e, "information")
	information = "INFORMATION => " + information
	atBefore := g.sql(e, "at_before")
	if atBefore != "" {
		atBefore = g.seg("", " ") + atBefore
	}
	end := g.sql(e, "end")
	if end != "" {
		end = g.seg("", " ") + end
	}

	return "CHANGES (" + information + ")" + atBefore + end
}

// pad_sql
func (g *Generator) padSQL(e *exp.Expression) string {
	prefix := "R"
	if truthyValue(e.Get("is_left")) {
		prefix = "L"
	}

	var fillPattern any
	if s := g.sql(e, "fill_pattern"); s != "" {
		fillPattern = s
	}
	if fillPattern == nil && g.settings.PadFillPatternIsRequired {
		fillPattern = "' '"
	}

	return g.funcSQL(prefix+"PAD", e.ThisValue(), e.Get("expression"), fillPattern)
}

// summarize_sql
func (g *Generator) summarizeSQL(e *exp.Expression) string {
	table := ""
	if truthyValue(e.Get("table")) {
		table = " TABLE"
	}
	return "SUMMARIZE" + table + " " + g.sql(e.ThisValue())
}

// explodinggenerateseries_sql
func (g *Generator) explodinggenerateseriesSQL(e *exp.Expression) string {
	pairs := make([]any, 0, 2*len(e.ArgKeys()))
	for _, k := range e.ArgKeys() {
		pairs = append(pairs, k, e.Get(k))
	}
	generateSeries := exp.New(exp.GenerateSeries, pairs...)

	parent := e.Parent()
	if parent.Is(exp.Alias, exp.TableAlias) {
		parent = parent.Parent()
	}

	if g.settings.SupportsExplodingProjections && !parent.Is(exp.Table, exp.Unnest) {
		return g.sql(exp.New(exp.Unnest, "expressions", exp.NewList(generateSeries)))
	}

	if parent.Is(exp.Select) {
		g.unsupported("GenerateSeries projection unnesting is not supported.")
	}

	return g.sql(generateSeries)
}

// converttimezone_sql
func (g *Generator) converttimezoneSQL(e *exp.Expression) string {
	if g.settings.SupportsConvertTimezone {
		return g.functionFallbackSQL(e)
	}

	sourceTz := e.GetExpr("source_tz")
	targetTz := e.GetExpr("target_tz")
	timestamp := e.GetExpr("timestamp")

	if sourceTz != nil && timestamp != nil {
		timestamp = exp.New(exp.AtTimeZone,
			"this", f4Cast(timestamp, exp.DTypeTIMESTAMPNTZ, f4BaseTypeMapping), "zone", sourceTz)
	}

	expr := exp.New(exp.AtTimeZone, "this", timestamp, "zone", targetTz)

	return g.sql(expr)
}

// json_sql
func (g *Generator) jsonSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	if this != "" {
		this = " " + this
	}

	with := e.Get("with_")

	var withSQL string
	switch {
	case with == nil:
		withSQL = ""
	case !truthyValue(with):
		withSQL = " WITHOUT"
	default:
		withSQL = " WITH"
	}

	uniqueSQL := ""
	if truthyValue(e.Get("unique")) {
		uniqueSQL = " UNIQUE KEYS"
	}

	return "JSON" + this + withSQL + uniqueSQL
}

// jsonvalue_sql
func (g *Generator) jsonvalueSQL(e *exp.Expression) string {
	path := g.sql(e, "path")
	returning := g.sql(e, "returning")
	if returning != "" {
		returning = " RETURNING " + returning
	}

	onCondition := g.sql(e, "on_condition")
	if onCondition != "" {
		onCondition = " " + onCondition
	}

	return g.funcSQL("JSON_VALUE", e.ThisValue(), path+returning+onCondition)
}

// skipjsoncolumn_sql
func (g *Generator) skipjsoncolumnSQL(e *exp.Expression) string {
	regexp := ""
	if truthyValue(e.Get("regexp")) {
		regexp = " REGEXP"
	}
	return "SKIP" + regexp + " " + g.sql(e.Get("expression"))
}

// conditionalinsert_sql
func (g *Generator) conditionalinsertSQL(e *exp.Expression) string {
	elseSQL := ""
	if truthyValue(e.Get("else_")) {
		elseSQL = "ELSE "
	}
	condition := g.sql(e, "expression")
	if condition != "" {
		condition = "WHEN " + condition + " THEN "
	} else {
		condition = elseSQL
	}
	insert := strings.TrimSpace(g.sql(e, "this")[len("INSERT"):])
	return condition + insert
}

// multitableinserts_sql
func (g *Generator) multitableinsertsSQL(e *exp.Expression) string {
	kind := g.sql(e, "kind")
	expressions := g.seg(g.expressions(e, exprsOpts{Sep: " "}), " ")
	return "INSERT " + kind + expressions + g.seg(g.sql(e, "source"), " ")
}

// oncondition_sql
func (g *Generator) onconditionSQL(e *exp.Expression) string {
	// Static options like "NULL ON ERROR" are stored as strings, in contrast to "DEFAULT <expr> ON ERROR"
	var empty string
	if ee, ok := e.Get("empty").(*exp.Expression); ok {
		empty = "DEFAULT " + g.sql(ee) + " ON EMPTY"
	} else {
		empty = g.sql(e, "empty")
	}

	var errorSQL string
	if ee, ok := e.Get("error").(*exp.Expression); ok {
		errorSQL = "DEFAULT " + g.sql(ee) + " ON ERROR"
	} else {
		errorSQL = g.sql(e, "error")
	}

	if errorSQL != "" && empty != "" {
		if g.flags.OnConditionEmptyBeforeError {
			errorSQL = empty + " " + errorSQL
		} else {
			errorSQL = errorSQL + " " + empty
		}
		empty = ""
	}

	null := g.sql(e, "null")

	return empty + errorSQL + null
}

// jsonextractquote_sql
func (g *Generator) jsonextractquoteSQL(e *exp.Expression) string {
	scalar := ""
	if truthyValue(e.Get("scalar")) {
		scalar = " ON SCALAR STRING"
	}
	return g.sql(e, "option") + " QUOTES" + scalar
}

// jsonexists_sql
func (g *Generator) jsonexistsSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	path := g.sql(e, "path")

	passing := g.expressions(e, exprsOpts{Key: "passing"})
	if passing != "" {
		passing = " PASSING " + passing
	}

	onCondition := g.sql(e, "on_condition")
	if onCondition != "" {
		onCondition = " " + onCondition
	}

	path = path + passing + onCondition

	return g.funcSQL("JSON_EXISTS", this, path)
}

// _add_arrayagg_null_filter adds a NULL filter to ARRAY_AGG if the dialect
// requires it.
func (g *Generator) addArrayaggNullFilter(arrayAggSQL string, arrayAggExpr, columnExpr *exp.Expression) string {
	// Add a NULL FILTER on the column to mimic the results going from a dialect that excludes nulls
	// on ARRAY_AGG (e.g Spark) to one that doesn't (e.g. DuckDB)
	if !(g.flags.ArrayAggIncludesNulls && truthyValue(arrayAggExpr.Get("nulls_excluded"))) {
		return arrayAggSQL
	}

	parent := arrayAggExpr.Parent()
	if parent.Is(exp.Filter) {
		parentCond := parent.Expr().This()
		parentCond.Replace(f4And(true, parentCond, f4Not(f4Binop(exp.Is, columnExpr, exp.NewNull()), true)))
	} else if columnExpr.Find(exp.Column) != nil {
		// Do not add the filter if the input is not a column (e.g. literal, struct etc)
		// DISTINCT is already present in the agg function, do not propagate it to FILTER as well
		var thisSQL string
		if columnExpr.Is(exp.Distinct) {
			thisSQL = g.expressions(columnExpr, exprsOpts{})
		} else {
			thisSQL = g.sql(columnExpr)
		}
		arrayAggSQL = arrayAggSQL + " FILTER(WHERE " + thisSQL + " IS NOT NULL)"
	}

	return arrayAggSQL
}

// arrayagg_sql
func (g *Generator) arrayaggSQL(e *exp.Expression) string {
	arrayAgg := g.functionFallbackSQL(e)
	return g.addArrayaggNullFilter(arrayAgg, e, e.This())
}

// slice_sql
func (g *Generator) sliceSQL(e *exp.Expression) string {
	step := g.sql(e, "step")
	end := g.sql(e.Get("expression"))
	begin := g.sql(e.ThisValue())

	sql := end
	if step != "" {
		sql = end + ":" + step
	}
	if sql != "" {
		return begin + ":" + sql
	}
	return begin + ":"
}

// apply_sql
func (g *Generator) applySQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	expr := g.sql(e, "expression")

	return this + " APPLY(" + expr + ")"
}

// _grant_or_revoke_sql
func (g *Generator) grantOrRevokeSQL(e *exp.Expression, keyword, preposition, grantOptionPrefix, grantOptionSuffix string) string {
	privilegesSQL := g.expressions(e, exprsOpts{Key: "privileges", Flat: true})

	kind := g.sql(e, "kind")
	if kind != "" {
		kind = " " + kind
	}

	securable := g.sql(e, "securable")
	if securable != "" {
		securable = " " + securable
	}

	principals := g.expressions(e, exprsOpts{Key: "principals", Flat: true})

	if !truthyValue(e.Get("grant_option")) {
		grantOptionPrefix, grantOptionSuffix = "", ""
	}

	// cascade for revoke only
	cascade := g.sql(e, "cascade")
	if cascade != "" {
		cascade = " " + cascade
	}

	return keyword + " " + grantOptionPrefix + privilegesSQL + " ON" + kind + securable +
		" " + preposition + " " + principals + grantOptionSuffix + cascade
}

// grant_sql
func (g *Generator) grantSQL(e *exp.Expression) string {
	return g.grantOrRevokeSQL(e, "GRANT", "TO", "", " WITH GRANT OPTION")
}

// revoke_sql
func (g *Generator) revokeSQL(e *exp.Expression) string {
	return g.grantOrRevokeSQL(e, "REVOKE", "FROM", "GRANT OPTION FOR ", "")
}

// grantprivilege_sql
func (g *Generator) grantprivilegeSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	columns := g.expressions(e, exprsOpts{Flat: true})
	if columns != "" {
		columns = "(" + columns + ")"
	}

	return this + columns
}

// grantprincipal_sql
func (g *Generator) grantprincipalSQL(e *exp.Expression) string {
	this := g.sql(e, "this")

	kind := g.sql(e, "kind")
	if kind != "" {
		kind = kind + " "
	}

	return kind + this
}

// columns_sql
func (g *Generator) columnsSQL(e *exp.Expression) string {
	funcSQL := g.functionFallbackSQL(e)
	if truthyValue(e.Get("unpack")) {
		funcSQL = "*" + funcSQL
	}

	return funcSQL
}

// overlay_sql
func (g *Generator) overlaySQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	expr := g.sql(e, "expression")
	fromSQL := g.sql(e, "from_")
	forSQL := g.sql(e, "for_")
	if forSQL != "" {
		forSQL = " FOR " + forSQL
	}

	return "OVERLAY(" + this + " PLACING " + expr + " FROM " + fromSQL + forSQL + ")"
}

// todouble_sql — @unsupported_args("format")
func (g *Generator) todoubleSQL(e *exp.Expression) string {
	if truthyValue(e.Get("format")) {
		g.unsupported(fmt.Sprintf(
			"Argument 'format' is not supported for expression 'ToDouble' when targeting %s.", g.f4DialectName()))
	}

	castKind := exp.Cast
	if truthyValue(e.Get("safe")) {
		castKind = exp.TryCast
	}
	return g.sql(exp.New(castKind, "this", e.Get("this"), "to", exp.New(exp.DataType, "this", exp.DTypeDOUBLE)))
}

// string_sql
func (g *Generator) stringSQL(e *exp.Expression) string {
	this := e.This()
	zone := e.GetExpr("zone")

	if zone != nil {
		// This is a BigQuery specific argument for STRING(<timestamp_expr>, <time_zone>)
		// BigQuery stores timestamps internally as UTC, so ConvertTimezone is used with UTC
		// set for source_tz to transpile the time conversion before the STRING cast
		this = exp.New(exp.ConvertTimezone,
			"source_tz", f4LiteralString("UTC"), "target_tz", zone, "timestamp", this)
	}

	return g.sql(f4Cast(this, exp.DTypeVARCHAR, f4BaseTypeMapping))
}

// median_sql
func (g *Generator) medianSQL(e *exp.Expression) string {
	if !g.settings.SupportsMedian {
		return g.sql(exp.New(exp.PercentileCont, "this", e.Get("this"), "expression", f4LiteralNumber("0.5")))
	}

	return g.functionFallbackSQL(e)
}

// overflowtruncatebehavior_sql
func (g *Generator) overflowtruncatebehaviorSQL(e *exp.Expression) string {
	filler := g.sql(e, "this")
	if filler != "" {
		filler = " " + filler
	}
	withCount := "WITHOUT COUNT"
	if truthyValue(e.Get("with_count")) {
		withCount = "WITH COUNT"
	}
	return "TRUNCATE" + filler + " " + withCount
}

// unixseconds_sql
func (g *Generator) unixsecondsSQL(e *exp.Expression) string {
	if g.settings.SupportsUnixSeconds {
		return g.functionFallbackSQL(e)
	}

	startTs := f4Cast(f4LiteralString("1970-01-01 00:00:00+00"), exp.DTypeTIMESTAMPTZ, f4BaseTypeMapping)

	return g.sql(exp.New(exp.TimestampDiff,
		"this", e.Get("this"), "expression", startTs, "unit", exp.NewVar("SECONDS")))
}

// arraysize_sql
func (g *Generator) arraysizeSQL(e *exp.Expression) string {
	dim := e.Expr()

	// For dialects that don't support the dimension arg, we can safely transpile it's default value (1st dimension)
	if dim != nil && g.settings.ArraySizeDimRequired == nil {
		if !(f4IsInt(dim) && dim.Name() == "1") {
			g.unsupported("Cannot transpile dimension argument for ARRAY_LENGTH")
		}
		dim = nil
	}

	// If dimension is required but not specified, default initialize it
	if g.settings.ArraySizeDimRequired != nil && *g.settings.ArraySizeDimRequired && dim == nil {
		dim = f4LiteralNumber("1")
	}

	return g.funcSQL(g.settings.ArraySizeName, e.ThisValue(), dim)
}

// attach_sql
func (g *Generator) attachSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	existsSQL := ""
	if truthyValue(e.Get("exists")) {
		existsSQL = " IF NOT EXISTS"
	}
	expressions := g.expressions(e, exprsOpts{})
	if expressions != "" {
		expressions = " (" + expressions + ")"
	}

	return "ATTACH" + existsSQL + " " + this + expressions
}

// detach_sql
func (g *Generator) detachSQL(e *exp.Expression) string {
	kind := g.sql(e, "kind")
	if kind != "" {
		kind = " " + kind
	}
	// the DATABASE keyword is required if IF EXISTS is set for DuckDB
	// ref: https://duckdb.org/docs/stable/sql/statements/attach.html#detach-syntax
	exists := ""
	if truthyValue(e.Get("exists")) {
		exists = " IF EXISTS"
	}
	if exists != "" && kind == "" {
		kind = " DATABASE"
	}

	this := g.sql(e, "this")
	if this != "" {
		this = " " + this
	}
	cluster := g.sql(e, "cluster")
	if cluster != "" {
		cluster = " " + cluster
	}
	permanent := ""
	if truthyValue(e.Get("permanent")) {
		permanent = " PERMANENTLY"
	}
	sync := ""
	if truthyValue(e.Get("sync")) {
		sync = " SYNC"
	}
	return "DETACH" + kind + exists + this + cluster + permanent + sync
}

// attachoption_sql
func (g *Generator) attachoptionSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	value := g.sql(e, "expression")
	if value != "" {
		value = " " + value
	}
	return this + value
}

// watermarkcolumnconstraint_sql
func (g *Generator) watermarkcolumnconstraintSQL(e *exp.Expression) string {
	return "WATERMARK FOR " + g.sql(e, "this") + " AS " + g.sql(e, "expression")
}

// encodeproperty_sql
func (g *Generator) encodepropertySQL(e *exp.Expression) string {
	encode := "ENCODE"
	if truthyValue(e.Get("key")) {
		encode = "KEY ENCODE"
	}
	encode = encode + " " + g.sql(e, "this")

	properties := e.GetExpr("properties")
	if properties != nil {
		encode = encode + " " + g.f4Properties(properties, "", ", ", "", true)
	}

	return encode
}

// includeproperty_sql
func (g *Generator) includepropertySQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	include := "INCLUDE " + this

	columnDef := g.sql(e, "column_def")
	if columnDef != "" {
		include = include + " " + columnDef
	}

	alias := g.sql(e, "alias")
	if alias != "" {
		include = include + " AS " + alias
	}

	return include
}

// xmlelement_sql
func (g *Generator) xmlelementSQL(e *exp.Expression) string {
	prefix := "NAME"
	if truthyValue(e.Get("evalname")) {
		prefix = "EVALNAME"
	}
	name := prefix + " " + g.sql(e, "this")
	return g.funcSQL("XMLELEMENT", append([]any{name}, e.GetList("expressions")...)...)
}

// xmlkeyvalueoption_sql
func (g *Generator) xmlkeyvalueoptionSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	expr := g.sql(e, "expression")
	if expr != "" {
		expr = "(" + expr + ")"
	}
	return this + expr
}

// partitionbyrangeproperty_sql
func (g *Generator) partitionbyrangepropertySQL(e *exp.Expression) string {
	partitions := g.expressions(e, exprsOpts{Key: "partition_expressions"})
	create := g.expressions(e, exprsOpts{Key: "create_expressions"})
	return "PARTITION BY RANGE " + g.wrap(partitions) + " " + g.wrap(create)
}

// partitionbyrangepropertydynamic_sql
func (g *Generator) partitionbyrangepropertydynamicSQL(e *exp.Expression) string {
	start := g.sql(e, "start")
	end := g.sql(e, "end")

	every := e.GetExpr("every")
	if every.Is(exp.Interval) && every.This().IsString() {
		every.This().Replace(f4LiteralNumber(every.Name()))
	}

	return "START " + g.wrap(start) + " END " + g.wrap(end) + " EVERY " + g.wrap(g.sql(every))
}

// unpivotcolumns_sql
func (g *Generator) unpivotcolumnsSQL(e *exp.Expression) string {
	name := g.sql(e, "this")
	values := g.expressions(e, exprsOpts{Flat: true})

	return "NAME " + name + " VALUE " + values
}

// analyzesample_sql
func (g *Generator) analyzesampleSQL(e *exp.Expression) string {
	kind := g.sql(e, "kind")
	sample := g.sql(e, "sample")
	return "SAMPLE " + sample + " " + kind
}

// analyzestatistics_sql
func (g *Generator) analyzestatisticsSQL(e *exp.Expression) string {
	kind := g.sql(e, "kind")
	option := g.sql(e, "option")
	if option != "" {
		option = " " + option
	}
	this := g.sql(e, "this")
	if this != "" {
		this = " " + this
	}
	columns := g.expressions(e, exprsOpts{})
	if columns != "" {
		columns = " " + columns
	}
	return kind + option + " STATISTICS" + this + columns
}

// analyzehistogram_sql
func (g *Generator) analyzehistogramSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	columns := g.expressions(e, exprsOpts{})
	innerExpression := g.sql(e, "expression")
	if innerExpression != "" {
		innerExpression = " " + innerExpression
	}
	updateOptions := g.sql(e, "update_options")
	if updateOptions != "" {
		updateOptions = " " + updateOptions + " UPDATE"
	}
	return this + " HISTOGRAM ON " + columns + innerExpression + updateOptions
}

// analyzedelete_sql
func (g *Generator) analyzedeleteSQL(e *exp.Expression) string {
	kind := g.sql(e, "kind")
	if kind != "" {
		kind = " " + kind
	}
	return "DELETE" + kind + " STATISTICS"
}

// analyzelistchainedrows_sql
func (g *Generator) analyzelistchainedrowsSQL(e *exp.Expression) string {
	innerExpression := g.sql(e, "expression")
	return "LIST CHAINED ROWS" + innerExpression
}

// analyzevalidate_sql
func (g *Generator) analyzevalidateSQL(e *exp.Expression) string {
	kind := g.sql(e, "kind")
	this := g.sql(e, "this")
	if this != "" {
		this = " " + this
	}
	innerExpression := g.sql(e, "expression")
	return "VALIDATE " + kind + this + innerExpression
}

// analyze_sql
func (g *Generator) analyzeSQL(e *exp.Expression) string {
	options := g.expressions(e, exprsOpts{Key: "options", Sep: " "})
	if options != "" {
		options = " " + options
	}
	kind := g.sql(e, "kind")
	if kind != "" {
		kind = " " + kind
	}
	this := g.sql(e, "this")
	if this != "" {
		this = " " + this
	}
	mode := g.sql(e, "mode")
	if mode != "" {
		mode = " " + mode
	}
	properties := g.sql(e, "properties")
	if properties != "" {
		properties = " " + properties
	}
	partition := g.sql(e, "partition")
	if partition != "" {
		partition = " " + partition
	}
	innerExpression := g.sql(e, "expression")
	if innerExpression != "" {
		innerExpression = " " + innerExpression
	}
	return "ANALYZE" + options + kind + this + partition + mode + innerExpression + properties
}

// xmltable_sql
func (g *Generator) xmltableSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	namespaces := g.expressions(e, exprsOpts{Key: "namespaces"})
	if namespaces != "" {
		namespaces = "XMLNAMESPACES(" + namespaces + "), "
	}
	passing := g.expressions(e, exprsOpts{Key: "passing"})
	if passing != "" {
		passing = g.sep(" ") + "PASSING" + g.seg(passing, " ")
	}
	columns := g.expressions(e, exprsOpts{Key: "columns"})
	if columns != "" {
		columns = g.sep(" ") + "COLUMNS" + g.seg(columns, " ")
	}
	byRef := ""
	if truthyValue(e.Get("by_ref")) {
		byRef = g.sep(" ") + "RETURNING SEQUENCE BY REF"
	}
	return "XMLTABLE(" + g.sep("") +
		g.indentSQL(namespaces+this+passing+byRef+columns, 0, nil, false, false) + g.seg(")", "")
}

// xmlnamespace_sql
func (g *Generator) xmlnamespaceSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	if e.This().Is(exp.Alias) {
		return this
	}
	return "DEFAULT " + this
}

// export_sql
func (g *Generator) exportSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	connection := g.sql(e, "connection")
	if connection != "" {
		connection = "WITH CONNECTION " + connection + " "
	}
	options := g.sql(e, "options")
	return "EXPORT DATA " + connection + options + " AS " + this
}

// declare_sql
func (g *Generator) declareSQL(e *exp.Expression) string {
	replace := ""
	if truthyValue(e.Get("replace")) {
		replace = "OR REPLACE "
	}
	return "DECLARE " + replace + g.expressions(e, exprsOpts{Flat: true})
}

// declareitem_sql
func (g *Generator) declareitemSQL(e *exp.Expression) string {
	variables := g.expressions(e, exprsOpts{Key: "this"})
	defaultSQL := g.sql(e, "default")
	if defaultSQL != "" {
		defaultSQL = " " + g.settings.DeclareDefaultAssignment + " " + defaultSQL
	}

	kind := g.sql(e, "kind")
	if e.GetExpr("kind").Is(exp.Schema) {
		kind = "TABLE " + kind
	}

	if kind != "" {
		kind = " " + kind
	}

	return variables + kind + defaultSQL
}

// recursivewithsearch_sql
func (g *Generator) recursivewithsearchSQL(e *exp.Expression) string {
	kind := g.sql(e, "kind")
	this := g.sql(e, "this")
	set := g.sql(e, "expression")
	using := g.sql(e, "using")
	if using != "" {
		using = " USING " + using
	}

	kindSQL := "SEARCH " + kind + " FIRST BY"
	if kind == "CYCLE" {
		kindSQL = kind
	}

	return kindSQL + " " + this + " SET " + set + using
}

// parameterizedagg_sql
func (g *Generator) parameterizedaggSQL(e *exp.Expression) string {
	params := g.expressions(e, exprsOpts{Key: "params", Flat: true})
	return g.funcSQL(e.Name(), e.GetList("expressions")...) + "(" + params + ")"
}

// anonymousaggfunc_sql
func (g *Generator) anonymousaggfuncSQL(e *exp.Expression) string {
	return g.funcSQL(e.Name(), e.GetList("expressions")...)
}

// combinedaggfunc_sql
func (g *Generator) combinedaggfuncSQL(e *exp.Expression) string {
	return g.anonymousaggfuncSQL(e)
}

// combinedparameterizedagg_sql
func (g *Generator) combinedparameterizedaggSQL(e *exp.Expression) string {
	return g.parameterizedaggSQL(e)
}

// show_sql
func (g *Generator) showSQL(e *exp.Expression) string {
	g.unsupported("Unsupported SHOW statement")
	return ""
}

// install_sql
func (g *Generator) installSQL(e *exp.Expression) string {
	g.unsupported("Unsupported INSTALL statement")
	return ""
}

// get_put_sql handles both exp.Put and exp.Get; the base TRANSFORMS lambdas
// for those kinds (gen-core family) dispatch here.
//
// Snowflake GET/PUT statements:
//
//	PUT <file> <internalStage> <properties>
//	GET <internalStage> <file> <properties>
func (g *Generator) getPutSQL(e *exp.Expression) string {
	props := e.GetExpr("properties")
	propsSQL := ""
	if props != nil {
		propsSQL = g.f4Properties(props, " ", " ", "", false)
	}
	this := g.sql(e, "this")
	target := g.sql(e, "target")

	if e.Is(exp.Put) {
		return "PUT " + this + " " + target + propsSQL
	}
	return "GET " + target + " " + this + propsSQL
}

// translatecharacters_sql
func (g *Generator) translatecharactersSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	expr := g.sql(e, "expression")
	withError := ""
	if truthyValue(e.Get("with_error")) {
		withError = " WITH ERROR"
	}
	return "TRANSLATE(" + this + " USING " + expr + withError + ")"
}

// decodecase_sql
func (g *Generator) decodecaseSQL(e *exp.Expression) string {
	if g.settings.SupportsDecodeCase {
		return g.funcSQL("DECODE", e.GetList("expressions")...)
	}

	exprs := e.Expressions()
	decodeExpr := exprs[0]
	expressions := exprs[1:]

	var ifs []any
	for i := 0; i+1 < len(expressions); i += 2 {
		search := expressions[i]
		result := expressions[i+1]

		if search.Is(exp.Literal) {
			ifs = append(ifs, exp.New(exp.If, "this", f4Binop(exp.EQ, decodeExpr, search), "true", result))
		} else if search.Is(exp.Null) {
			ifs = append(ifs, exp.New(exp.If,
				"this", f4Binop(exp.Is, decodeExpr, exp.NewNull()), "true", result))
		} else {
			if search.Is(exp.Binary) {
				search = f4Paren(search, true)
			}

			cond := f4Or(false,
				f4Binop(exp.EQ, decodeExpr, search),
				f4And(false,
					f4Binop(exp.Is, decodeExpr, exp.NewNull()),
					f4Binop(exp.Is, search, exp.NewNull())))
			ifs = append(ifs, exp.New(exp.If, "this", cond, "true", result))
		}
	}

	var defaultExpr any
	if len(expressions)%2 == 1 {
		defaultExpr = expressions[len(expressions)-1]
	}
	caseExpr := exp.New(exp.Case, "ifs", ifs, "default", defaultExpr)
	return g.sql(caseExpr)
}

// semanticview_sql
func (g *Generator) semanticviewSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	this = g.seg(this, "")
	dimensions := g.expressions(e, exprsOpts{Key: "dimensions", Dynamic: true, SkipFirst: true, SkipLast: true})
	if dimensions != "" {
		dimensions = g.seg("DIMENSIONS "+dimensions, " ")
	}
	metrics := g.expressions(e, exprsOpts{Key: "metrics", Dynamic: true, SkipFirst: true, SkipLast: true})
	if metrics != "" {
		metrics = g.seg("METRICS "+metrics, " ")
	}
	facts := g.expressions(e, exprsOpts{Key: "facts", Dynamic: true, SkipFirst: true, SkipLast: true})
	if facts != "" {
		facts = g.seg("FACTS "+facts, " ")
	}
	where := g.sql(e, "where")
	if where != "" {
		where = g.seg("WHERE "+where, " ")
	}
	body := g.indentSQL(this+metrics+dimensions+facts+where, 0, nil, true, false)
	return "SEMANTIC_VIEW(" + body + g.seg(")", "")
}

// getextract_sql
func (g *Generator) getextractSQL(e *exp.Expression) string {
	this := e.This()
	expr := e.Expr()

	// Python annotates untyped inputs via optimizer.annotate_types here; the
	// Go optimizer port doesn't exist yet, so untyped inputs fall through to
	// the JSON_EXTRACT branch below.

	if f4IsType(this, exp.DTypeARRAY, exp.DTypeMAP) {
		return g.sql(exp.New(exp.Bracket, "this", this, "expressions", exp.NewList(expr)))
	}

	return g.sql(exp.New(exp.JSONExtract, "this", this, "expression", g.f4ToJSONPath(expr)))
}

// f4IsType mirrors Condition.is_type for simple (non-parameterized) types.
func f4IsType(e *exp.Expression, dtypes ...exp.DType) bool {
	t := e.Type()
	if t == nil {
		return false
	}
	dt, _ := t.Get("this").(exp.DType)
	for _, d := range dtypes {
		if dt == d {
			return true
		}
	}
	return false
}

// f4ToJSONPath ports Dialect.to_json_path. The Python version parses literal
// paths through sqlglot.jsonpath; that parser isn't available to this package
// yet, so literal paths are returned unchanged.
func (g *Generator) f4ToJSONPath(path *exp.Expression) *exp.Expression {
	return path
}

// datefromunixdate_sql
func (g *Generator) datefromunixdateSQL(e *exp.Expression) string {
	return g.sql(exp.New(exp.DateAdd,
		"this", f4Cast(f4LiteralString("1970-01-01"), exp.DTypeDATE, f4BaseTypeMapping),
		"expression", e.Get("this"),
		"unit", exp.NewVar("DAY")))
}

// space_sql
func (g *Generator) spaceSQL(e *exp.Expression) string {
	return g.sql(exp.New(exp.Repeat, "this", f4LiteralString(" "), "times", e.Get("this")))
}

// buildproperty_sql
func (g *Generator) buildpropertySQL(e *exp.Expression) string {
	return "BUILD " + g.sql(e, "this")
}

// refreshtriggerproperty_sql
func (g *Generator) refreshtriggerpropertySQL(e *exp.Expression) string {
	method := g.sql(e, "method")
	kind := e.Get("kind")
	if !truthyValue(kind) {
		return "REFRESH " + method
	}

	every := g.sql(e, "every")
	unit := g.sql(e, "unit")
	if every != "" {
		every = " EVERY " + every + " " + unit
	}
	starts := g.sql(e, "starts")
	if starts != "" {
		starts = " STARTS " + starts
	}

	return "REFRESH " + method + " ON " + f4Str(kind) + every + starts
}

// modelattribute_sql
func (g *Generator) modelattributeSQL(e *exp.Expression) string {
	g.unsupported("The model!attribute syntax is not supported")
	return ""
}

// directorystage_sql
func (g *Generator) directorystageSQL(e *exp.Expression) string {
	return g.funcSQL("DIRECTORY", e.ThisValue())
}

// uuid_sql
func (g *Generator) uuidSQL(e *exp.Expression) string {
	isString := truthyValue(e.Get("is_string"))
	uuidFuncSQL := g.funcSQL("UUID")

	if isString && !g.flags.UuidIsStringType {
		// Python round-trips uuid_func_sql through the parser via exp.cast;
		// building the equivalent node directly yields the same SQL.
		return g.sql(f4Cast(exp.New(exp.Uuid), exp.DTypeVARCHAR, g.settings.TypeMapping))
	}

	return uuidFuncSQL
}

// initcap_sql
func (g *Generator) initcapSQL(e *exp.Expression) string {
	delimiters := e.Expr()

	if delimiters != nil {
		// do not generate delimiters arg if we are round-tripping from default delimiters
		if delimiters.IsString() && delimiters.GetString("this") == g.flags.InitcapDefaultDelimiterChars {
			delimiters = nil
		} else if !g.flags.InitcapSupportsCustomDelimiters {
			g.unsupported("INITCAP does not support custom delimiters")
			delimiters = nil
		}
	}

	return g.funcSQL("INITCAP", e.ThisValue(), delimiters)
}

// localtime_sql
func (g *Generator) localtimeSQL(e *exp.Expression) string {
	this := e.ThisValue()
	if truthyValue(this) {
		return g.funcSQL("LOCALTIME", this)
	}
	return "LOCALTIME"
}

// localtimestamp_sql
func (g *Generator) localtimestampSQL(e *exp.Expression) string {
	this := e.ThisValue()
	if truthyValue(this) {
		return g.funcSQL("LOCALTIMESTAMP", this)
	}
	return "LOCALTIMESTAMP"
}

// weekstart_sql
func (g *Generator) weekstartSQL(e *exp.Expression) string {
	this := strings.ToUpper(e.This().Name())
	if g.flags.WeekOffset == -1 && this == "SUNDAY" {
		// BigQuery specific optimization since WEEK(SUNDAY) == WEEK
		return "WEEK"
	}

	return g.funcSQL("WEEK", e.ThisValue())
}

// chr_sql (the Python method takes a name parameter defaulting to "CHR" for
// dialect reuse).
func (g *Generator) chrSQL(e *exp.Expression) string {
	this := g.expressions(e, exprsOpts{})
	charset := g.sql(e, "charset")
	using := ""
	if charset != "" {
		using = " USING " + charset
	}
	return g.funcSQL("CHR", this+using)
}

// block_sql
func (g *Generator) blockSQL(e *exp.Expression) string {
	return g.expressions(e, exprsOpts{Sep: "; ", Flat: true})
}

// storedprocedure_sql
func (g *Generator) storedprocedureSQL(e *exp.Expression) string {
	g.unsupported("Unsupported Stored Procedure syntax")
	return ""
}

// ifblock_sql
func (g *Generator) ifblockSQL(e *exp.Expression) string {
	g.unsupported("Unsupported If block syntax")
	return ""
}

// whileblock_sql
func (g *Generator) whileblockSQL(e *exp.Expression) string {
	g.unsupported("Unsupported While block syntax")
	return ""
}

// execute_sql
func (g *Generator) executeSQL(e *exp.Expression) string {
	g.unsupported("Unsupported Execute syntax")
	return ""
}

// executesql_sql
func (g *Generator) executesqlSQL(e *exp.Expression) string {
	g.unsupported("Unsupported Execute syntax")
	return ""
}

// altermodifysqlsecurity_sql
func (g *Generator) altermodifysqlsecuritySQL(e *exp.Expression) string {
	props := g.expressions(e, exprsOpts{Sep: " "})
	return "MODIFY " + props
}

// usingproperty_sql
func (g *Generator) usingpropertySQL(e *exp.Expression) string {
	kind := f4Str(e.Get("kind"))
	return "USING " + kind + " " + g.sql(e, "this")
}

// renameindex_sql
func (g *Generator) renameindexSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	to := g.sql(e, "to")
	return "RENAME INDEX " + this + " TO " + to
}

// scopeResolution dispatches to a dialect override or the base implementation.
func (g *Generator) scopeResolution(rhs, scopeName string) string {
	if f := g.virtual.ScopeResolution; f != nil {
		return f(g, rhs, scopeName)
	}
	return g.scopeResolutionBase(rhs, scopeName)
}
