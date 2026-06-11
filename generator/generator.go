package generator

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/jonathanfulton/sqlglot-go/dialect"
	"github.com/jonathanfulton/sqlglot-go/exp"
	"github.com/jonathanfulton/sqlglot-go/tokens"
	"github.com/jonathanfulton/sqlglot-go/transforms"
)

// ErrorLevel mirrors Python sqlglot.errors.ErrorLevel for generation.
type ErrorLevel int

const (
	ErrorLevelWarn ErrorLevel = iota
	ErrorLevelIgnore
	ErrorLevelImmediate
	ErrorLevelRaise
)

// UnsupportedError mirrors Python sqlglot.errors.UnsupportedError.
type UnsupportedError struct {
	Message string
}

func (e *UnsupportedError) Error() string { return e.Message }

// handler generates SQL for one expression kind.
type handler func(*Generator, *exp.Expression) string

// baseHandlers is the kind -> method dispatch table, the Go equivalent of
// Python's auto-discovered `<key>_sql` methods plus the base TRANSFORMS.
// Family files register their handlers in init().
var baseHandlers = map[exp.Kind]handler{}

func registerHandlers(m map[exp.Kind]handler) {
	for k, h := range m {
		if _, exists := baseHandlers[k]; exists {
			panic(fmt.Sprintf("generator: duplicate handler for %s", k))
		}
		baseHandlers[k] = h
	}
}

// GenVirtual holds the dialect-overridable non-handler helpers (the Go
// equivalent of dialect generator subclasses overriding plain methods).
// Nil fields fall through to the base implementation.
type GenVirtual struct {
	AfterHavingModifiers func(g *Generator, e *exp.Expression) []string
	AfterLimitModifiers  func(g *Generator, e *exp.Expression) []string
	ColumnParts          func(g *Generator, e *exp.Expression) string
	CreateableSQL        func(g *Generator, e *exp.Expression, locations map[string][]*exp.Expression) string
	InUnnestOp           func(g *Generator, unnest *exp.Expression) string
	LateralOp            func(g *Generator, e *exp.Expression) string
	LocateProperties     func(g *Generator, properties *exp.Expression) map[string][]*exp.Expression
	OffsetLimitModifiers func(g *Generator, e *exp.Expression, fetch bool, limit *exp.Expression) []string
	OptionsModifier      func(g *Generator, e *exp.Expression) string
	ScopeResolution      func(g *Generator, rhs, scopeName string) string
	TableParts           func(g *Generator, e *exp.Expression) string
	WithProperties       func(g *Generator, properties *exp.Expression) string

	// SafeJSONPathKey mirrors per-dialect SAFE_JSON_PATH_KEY_RE overrides
	// (nil = base exp.SAFE_IDENTIFIER_RE behavior).
	SafeJSONPathKey func(name string) bool

	// Generate mirrors a dialect generator overriding generate() itself
	// (Athena routes each expression to a Hive or a Trino generator).
	Generate func(g *Generator, expression *exp.Expression, copy bool) (string, error)

	// UnicodeSubstituteFunc mirrors per-dialect *callable* UNICODE_SUBSTITUTE
	// overrides (SingleStore): it maps a unicode escape's hex digits to the
	// replacement text. Nil = the string-template substitute from settings.
	UnicodeSubstituteFunc func(hexDigits string) string

	// Dialect-level overrides (Python Dialect subclass methods).
	CanQuote func(g *Generator, identifier *exp.Expression, identify string) bool

	// Target-dialect *parser* class attributes consulted during pivot
	// generation (Python reads self.dialect.parser_class.*; the generator
	// package does not depend on the parser package, so dialect files supply
	// their values here). Zero values are the base parser defaults
	// (PivotColumnNaming "" means "agg_name_if_aliased").
	IdentifyPivotStrings bool
	PrefixedPivotColumns bool
	PivotColumnNaming    string
}

// windowsModifier renders the WINDOW clause segment of the after-having
// modifier transforms ("windows" entry of AFTER_HAVING_MODIFIER_TRANSFORMS).
func (g *Generator) windowsModifier(e *exp.Expression) string {
	if truthyValue(e.Get("windows")) {
		return g.seg("WINDOW ", " ") + g.expressions(e, exprsOpts{Key: "windows", Flat: true})
	}
	return ""
}

// afterHavingModifiers mirrors iterating AFTER_HAVING_MODIFIER_TRANSFORMS,
// dispatching to a dialect override when registered.
func (g *Generator) afterHavingModifiers(e *exp.Expression) []string {
	if f := g.virtual.AfterHavingModifiers; f != nil {
		return f(g, e)
	}
	// Class-level order is cluster, distribute, sort, then the module-level
	// windows and qualify entries.
	return []string{
		g.sql(e, "cluster"),
		g.sql(e, "distribute"),
		g.sql(e, "sort"),
		g.windowsModifier(e),
		g.sql(e, "qualify"),
	}
}

// dialectConfig customizes a Generator for one dialect: extra/overriding
// handlers and virtual helper overrides.
type dialectConfig struct {
	handlers map[exp.Kind]handler
	virtual  GenVirtual
}

var (
	dialectConfigs       = map[string]*dialectConfig{}
	dialectConfigParents = map[string]string{}
	resolvedConfigs      = map[string]*dialectConfig{}
)

// RegisterDialect wires a dialect's generator overrides; called from init()
// in per-dialect files.
func RegisterDialect(name string, handlers map[exp.Kind]handler, virtual GenVirtual) {
	if _, exists := dialectConfigs[name]; exists {
		panic("generator: dialect already registered: " + name)
	}
	dialectConfigs[name] = &dialectConfig{handlers: handlers, virtual: virtual}
}

// RegisterDialectExtending wires a dialect whose Python generator subclasses
// another dialect's generator; the chain composes lazily on first use.
func RegisterDialectExtending(name, parent string, handlers map[exp.Kind]handler, virtual GenVirtual) {
	RegisterDialect(name, handlers, virtual)
	dialectConfigParents[name] = parent
}

// configFor resolves a dialect's generator config chain (memoized).
func configFor(name string) *dialectConfig {
	if resolved, ok := resolvedConfigs[name]; ok {
		return resolved
	}
	config := dialectConfigs[name]
	if parent, ok := dialectConfigParents[name]; ok {
		parentConfig := configFor(parent)
		if parentConfig != nil {
			if config == nil {
				config = &dialectConfig{}
			}
			handlers, virtual := ExtendDialect(parentConfig.handlers, config.handlers, parentConfig.virtual, config.virtual)
			config = &dialectConfig{handlers: handlers, virtual: virtual}
		}
	}
	resolvedConfigs[name] = config
	return config
}

// sentinelLineBreak mirrors Generator.SENTINEL_LINE_BREAK.
const sentinelLineBreak = "__SQLGLOT__LB__"

// Generator converts a syntax tree to a SQL string, a port of Python
// sqlglot's Generator.
type Generator struct {
	Pretty             bool
	Identify           string // "" (never), "true" (always), "safe"
	Normalize          bool
	Pad                int
	IndentWidth        int
	NormalizeFunctions string // "upper", "lower", or "" (disabled)
	UnsupportedLevel   ErrorLevel
	MaxUnsupported     int
	LeadingComma       bool
	MaxTextWidth       int
	Comments           bool

	DialectName string
	settings    *Settings
	flags       *dialect.Flags

	unsupportedMessages []string

	escapedQuoteEnd      string
	escapedByteQuoteEnd  string
	escapedIdentifierEnd string
	identifierStart      string
	identifierEnd        string

	quoteJSONPathKeyUsingBrackets bool

	nameCounter int
	version     []int // parsed "version=" dialect setting (nil = unset)

	handlers map[exp.Kind]handler
	virtual  GenVirtual
}

// Options configures New.
type Options struct {
	Pretty   bool
	Identify bool
	Safe     bool // identify="safe"
}

// splitDialectVersion parses Python Dialect.get_or_raise's "name, key=value"
// settings syntax; only the version setting is consumed (nil = unset, which
// Python defaults to sys.maxsize). Versions keep at most three numeric parts.
func splitDialectVersion(dialectName string) (string, []int) {
	name, rest, ok := strings.Cut(dialectName, ",")
	if !ok {
		return dialectName, nil
	}
	var version []int
	for _, kv := range strings.Split(rest, ",") {
		k, v, hasValue := strings.Cut(kv, "=")
		if !hasValue || strings.TrimSpace(k) != "version" {
			continue
		}
		for i, part := range strings.Split(strings.TrimSpace(v), ".") {
			if i == 3 {
				break
			}
			n, err := strconv.Atoi(part)
			if err != nil {
				return strings.TrimSpace(name), nil
			}
			version = append(version, n)
		}
	}
	return strings.TrimSpace(name), version
}

// versionLess mirrors Python's self.dialect.version < (parts,) tuple
// comparison; an unset version is sys.maxsize and never compares less.
func (g *Generator) versionLess(parts ...int) bool {
	if g.version == nil {
		return false
	}
	for i := 0; i < len(g.version) && i < len(parts); i++ {
		if g.version[i] != parts[i] {
			return g.version[i] < parts[i]
		}
	}
	return len(g.version) < len(parts)
}

// New creates a generator for a dialect name ("" = base sqlglot dialect).
// Dialect settings ("postgres, version=16") follow Python's
// Dialect.get_or_raise syntax; only the version setting is supported.
func New(dialectName string, opts Options) (*Generator, error) {
	dialectName, version := splitDialectVersion(dialectName)
	settings := SettingsFor(dialectName)
	flags := dialect.FlagsFor(dialectName)
	tokSettings := tokens.SettingsFor(dialectName)
	if settings == nil || flags == nil || tokSettings == nil {
		return nil, fmt.Errorf("generator: unknown dialect %q", dialectName)
	}

	identify := ""
	if opts.Identify {
		identify = "true"
	} else if opts.Safe {
		identify = "safe"
	}

	g := &Generator{
		Pretty:             opts.Pretty,
		Identify:           identify,
		Pad:                2,
		IndentWidth:        2,
		NormalizeFunctions: flags.NormalizeFunctions,
		UnsupportedLevel:   ErrorLevelWarn,
		MaxUnsupported:     3,
		MaxTextWidth:       80,
		Comments:           true,
		DialectName:        dialectName,
		settings:           settings,
		flags:              flags,
		version:            version,

		identifierStart:               flags.IdentifierStart,
		identifierEnd:                 flags.IdentifierEnd,
		quoteJSONPathKeyUsingBrackets: true,
	}

	// _escaped_quote_end / _escaped_identifier_end (Python STRING_ESCAPES[0])
	stringEscape := "'"
	if len(tokSettings.StringEscapesList) > 0 {
		stringEscape = tokSettings.StringEscapesList[0]
	}
	g.escapedQuoteEnd = stringEscape + flags.QuoteEnd
	if flags.ByteEnd != nil {
		g.escapedByteQuoteEnd = stringEscape + *flags.ByteEnd
	}
	g.escapedIdentifierEnd = flags.IdentifierEnd + flags.IdentifierEnd

	g.handlers = baseHandlers
	if config := configFor(dialectName); config != nil {
		g.virtual = config.virtual
		if len(config.handlers) > 0 {
			merged := make(map[exp.Kind]handler, len(baseHandlers)+len(config.handlers))
			for k, h := range baseHandlers {
				merged[k] = h
			}
			for k, h := range config.handlers {
				merged[k] = h
			}
			g.handlers = merged
		}
	}

	return g, nil
}

// Settings exposes the generator data tables (for sibling packages).
func (g *Generator) SettingsTable() *Settings { return g.settings }

// Flags exposes the dialect flags.
func (g *Generator) Flags() *dialect.Flags { return g.flags }

// Generate produces the SQL string for an expression tree.
func (g *Generator) Generate(expression *exp.Expression, copy bool) (result string, err error) {
	if f := g.virtual.Generate; f != nil {
		return f(g, expression, copy)
	}
	if copy {
		expression = expression.Copy()
	}

	expression = g.preprocess(expression)

	g.unsupportedMessages = nil

	defer func() {
		if r := recover(); r != nil {
			if uerr, ok := r.(*UnsupportedError); ok {
				err = uerr
				return
			}
			panic(r)
		}
	}()

	sql := strings.TrimSpace(g.sql(expression))

	if g.Pretty {
		sql = strings.ReplaceAll(sql, sentinelLineBreak, "\n")
	}

	if g.UnsupportedLevel == ErrorLevelIgnore || g.UnsupportedLevel == ErrorLevelWarn {
		return sql, nil
	}
	if g.UnsupportedLevel == ErrorLevelRaise && len(g.unsupportedMessages) > 0 {
		n := min(len(g.unsupportedMessages), g.MaxUnsupported)
		return "", &UnsupportedError{Message: strings.Join(g.unsupportedMessages[:n], "\n\n")}
	}

	return sql, nil
}

// preprocess applies generic preprocessing transformations.
func (g *Generator) preprocess(expression *exp.Expression) *exp.Expression {
	expression = g.moveCTEsToTopLevel(expression)
	// ENSURE_BOOLS dialects need transforms.ensure_bools (ported with the
	// transforms package).
	return expression
}

func (g *Generator) moveCTEsToTopLevel(expression *exp.Expression) *exp.Expression {
	// Python checks `type(expression) in EXPRESSIONS_WITHOUT_NESTED_CTES`
	// (exact type) on the root expression only. Create roots are excluded
	// until the dialects whose sets include exp.Create (the tsql family)
	// port their create_sql overrides, which re-attach the hoisted WITH.
	if expression.Parent() == nil && !expression.IsExactly(exp.Create) &&
		g.settings.ExpressionsWithoutNestedCtes[expression.Kind()] {
		for _, node := range expression.FindAll(exp.With) {
			if node.Parent() != expression {
				return transforms.MoveCtesToTopLevel(expression)
			}
		}
	}
	return expression
}

func (g *Generator) unsupported(message string) {
	if g.UnsupportedLevel == ErrorLevelImmediate {
		panic(&UnsupportedError{Message: message})
	}
	g.unsupportedMessages = append(g.unsupportedMessages, message)
}

func (g *Generator) sep(sep string) string {
	if g.Pretty {
		return strings.TrimSpace(sep) + "\n"
	}
	return sep
}

func (g *Generator) seg(sql string, sep string) string {
	return g.sep(sep) + sql
}

func (g *Generator) sanitizeComment(comment string) string {
	if comment == "" {
		return comment
	}
	if strings.TrimSpace(comment[:1]) != "" {
		comment = " " + comment
	}
	if strings.TrimSpace(comment[len(comment)-1:]) != "" {
		comment = comment + " "
	}
	comment = strings.ReplaceAll(comment, "*/", "* /")
	comment = strings.ReplaceAll(comment, "/*", "/ *")
	return comment
}

func (g *Generator) replaceLineBreaks(s string) string {
	if g.Pretty {
		return strings.ReplaceAll(s, "\n", sentinelLineBreak)
	}
	return s
}

// maybeComment wraps sql with an expression's comments.
func (g *Generator) maybeComment(sql string, expression *exp.Expression, comments []string, separated bool) string {
	if !g.Comments {
		return sql
	}
	if comments == nil && expression != nil {
		comments = expression.Comments()
	}
	if len(comments) == 0 || kindInSet(expression, g.settings.ExcludeComments) {
		return sql
	}

	var parts []string
	for _, comment := range comments {
		if comment != "" {
			parts = append(parts, "/*"+g.sanitizeComment(comment)+"*/")
		}
	}
	commentsSQL := strings.Join(parts, " ")
	if commentsSQL == "" {
		return sql
	}
	commentsSQL = g.replaceLineBreaks(commentsSQL)

	if separated || kindInSet(expression, g.settings.WithSeparatedComments) {
		if sql == "" || isSpaceByte(sql[0]) {
			return g.sep(" ") + commentsSQL + sql
		}
		return commentsSQL + g.sep(" ") + sql
	}

	return sql + " " + commentsSQL
}

func isSpaceByte(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\v' || b == '\f'
}

// wrap parenthesizes a (sub)query.
func (g *Generator) wrap(expression any) string {
	var thisSQL string
	switch v := expression.(type) {
	case string:
		thisSQL = v
	case *exp.Expression:
		// exp.UNWRAPPED_QUERIES = (Select, SetOperation)
		if v.Is(exp.Select, exp.SetOperation) {
			thisSQL = g.sql(v)
		} else {
			thisSQL = g.sql(v, "this")
		}
	}
	if thisSQL == "" {
		return "()"
	}
	thisSQL = g.indentSQL(thisSQL, 1, intPtr(0), false, false)
	return "(" + g.sep("") + thisSQL + g.seg(")", "")
}

func intPtr(i int) *int { return &i }

func (g *Generator) noIdentify(fn func() string) string {
	original := g.Identify
	g.Identify = ""
	result := fn()
	g.Identify = original
	return result
}

func (g *Generator) normalizeFunc(name string) string {
	switch g.NormalizeFunctions {
	case "upper", "true":
		return strings.ToUpper(name)
	case "lower":
		return strings.ToLower(name)
	}
	return name
}

// indentSQL mirrors Generator.indent (pad nil = use g.Pad).
func (g *Generator) indentSQL(sql string, level int, pad *int, skipFirst, skipLast bool) string {
	if !g.Pretty || sql == "" {
		return sql
	}
	padWidth := g.Pad
	if pad != nil {
		padWidth = *pad
	}
	lines := strings.Split(sql, "\n")
	indent := strings.Repeat(" ", level*g.IndentWidth+padWidth)
	for i, line := range lines {
		if (skipFirst && i == 0) || (skipLast && i == len(lines)-1) {
			continue
		}
		lines[i] = indent + line
	}
	return strings.Join(lines, "\n")
}

// sql is the central dispatch, mirroring Generator.sql(expression, key).
// v may be nil, a string (returned as-is), or an *exp.Expression.
func (g *Generator) sql(v any, key ...string) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case *exp.Expression:
		if x == nil {
			return ""
		}
		if len(key) > 0 {
			value := x.Get(key[0])
			if truthyValue(value) {
				return g.sql(value)
			}
			return ""
		}
		return g.sqlExpression(x, true)
	case bool, int, int64, float64:
		return fmt.Sprintf("%v", x)
	}
	return fmt.Sprintf("%v", v)
}

// sqlNoComment is sql(expression, comment=False).
func (g *Generator) sqlNoComment(v any) string {
	if e, ok := v.(*exp.Expression); ok && e != nil {
		return g.sqlExpression(e, false)
	}
	return g.sql(v)
}

func (g *Generator) sqlExpression(e *exp.Expression, comment bool) string {
	var sql string
	if h, ok := g.handlers[e.Kind()]; ok {
		sql = h(g, e)
	} else if e.Is(exp.Func) {
		sql = g.functionFallbackSQL(e)
	} else if e.Is(exp.Property) {
		sql = g.propertySQL(e)
	} else {
		panic(&UnsupportedError{Message: fmt.Sprintf("Unsupported expression type %s", e.Kind())})
	}

	if g.Comments && comment {
		return g.maybeComment(sql, e, nil, false)
	}
	return sql
}

func truthyValue(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case int:
		return x != 0
	case float64:
		return x != 0
	case []any:
		return len(x) > 0
	case *exp.Expression:
		return x != nil
	default:
		return true
	}
}

// fname generates sequential names (_t0, _t1, ...) like name_sequence("_t").
func (g *Generator) nextName() string {
	name := fmt.Sprintf("_t%d", g.nameCounter)
	g.nameCounter++
	return name
}

// funcSQL mirrors Generator.func: NAME(arg, arg, ...).
func (g *Generator) funcSQL(name string, args ...any) string {
	return g.funcSQLOpts(name, "(", ")", true, args...)
}

func (g *Generator) funcSQLOpts(name, prefix, suffix string, normalize bool, args ...any) string {
	if normalize {
		name = g.normalizeFunc(name)
	}
	return name + prefix + g.formatArgs(args...) + suffix
}

// formatArgs mirrors Generator.format_args (drops nil and bool args).
func (g *Generator) formatArgs(args ...any) string {
	return g.formatArgsSep(", ", args...)
}

func (g *Generator) formatArgsSep(sep string, args ...any) string {
	var argSQLs []string
	for _, arg := range args {
		if arg == nil {
			continue
		}
		if _, isBool := arg.(bool); isBool {
			continue
		}
		if e, ok := arg.(*exp.Expression); ok && e == nil {
			continue
		}
		argSQLs = append(argSQLs, g.sql(arg))
	}
	if g.Pretty && g.tooWide(argSQLs) {
		return g.indentSQL("\n"+strings.Join(argSQLs, strings.TrimSpace(sep)+"\n")+"\n", 0, nil, true, true)
	}
	return strings.Join(argSQLs, sep)
}

func (g *Generator) tooWide(args []string) bool {
	total := 0
	for _, arg := range args {
		total += len(arg)
	}
	return total > g.MaxTextWidth
}

// exprsOpts configures expressions(), mirroring its Python kwargs. A zero
// Sep means ", "; set SepEmpty for an explicit empty separator.
type exprsOpts struct {
	Key       string
	SQLs      []any
	Flat      bool
	NoIndent  bool
	SkipFirst bool
	SkipLast  bool
	Sep       string
	SepEmpty  bool
	Prefix    string
	Dynamic   bool
	NewLine   bool
}

// expressions mirrors Generator.expressions.
func (g *Generator) expressions(expression *exp.Expression, o exprsOpts) string {
	sep := o.Sep
	if sep == "" && !o.SepEmpty {
		sep = ", "
	}

	var items []any
	if expression != nil {
		key := o.Key
		if key == "" {
			key = "expressions"
		}
		items = expression.GetList(key)
		if items == nil {
			// a non-list arg (Python: args.get(key) may be a single value)
			if v := expression.Get(key); truthyValue(v) {
				items = []any{v}
			}
		}
	} else {
		items = o.SQLs
	}

	if len(items) == 0 {
		return ""
	}

	if o.Flat {
		var parts []string
		for _, e := range items {
			if sql := g.sql(e); sql != "" {
				parts = append(parts, sql)
			}
		}
		return strings.Join(parts, sep)
	}

	numSQLs := len(items)
	var resultSQLs []string

	for i, e := range items {
		sql := g.sqlNoComment(e)
		if sql == "" {
			continue
		}
		comments := ""
		if x, ok := e.(*exp.Expression); ok && x != nil {
			comments = g.maybeComment("", x, nil, false)
		}

		if g.Pretty {
			if g.LeadingComma {
				prefix := ""
				if i > 0 {
					prefix = sep
				}
				resultSQLs = append(resultSQLs, prefix+o.Prefix+sql+comments)
			} else {
				suffix := ""
				if i+1 < numSQLs {
					suffix = sep
					if comments != "" {
						suffix = strings.TrimRight(sep, " ")
					}
				}
				resultSQLs = append(resultSQLs, o.Prefix+sql+suffix+comments)
			}
		} else {
			suffix := ""
			if i+1 < numSQLs {
				suffix = sep
			}
			resultSQLs = append(resultSQLs, o.Prefix+sql+comments+suffix)
		}
	}

	var resultSQL string
	if g.Pretty && (!o.Dynamic || g.tooWide(resultSQLs)) {
		if o.NewLine {
			resultSQLs = append([]string{""}, resultSQLs...)
			resultSQLs = append(resultSQLs, "")
		}
		trimmed := make([]string, len(resultSQLs))
		for i, s := range resultSQLs {
			trimmed[i] = strings.TrimRight(s, " \t")
		}
		resultSQL = strings.Join(trimmed, "\n")
	} else {
		resultSQL = strings.Join(resultSQLs, "")
	}

	if !o.NoIndent {
		return g.indentSQL(resultSQL, 0, nil, o.SkipFirst, o.SkipLast)
	}
	return resultSQL
}

// opExpressions mirrors Generator.op_expressions.
func (g *Generator) opExpressions(op string, expression *exp.Expression, flat bool) string {
	flat = flat || expression.Parent().Is(exp.Properties)
	expressionsSQL := g.expressions(expression, exprsOpts{Flat: flat})
	if flat {
		return op + " " + expressionsSQL
	}
	if expressionsSQL == "" {
		return g.seg(op, " ")
	}
	return g.seg(op, " ") + g.sep(" ") + expressionsSQL
}

// tokenSQL mirrors Generator.token_sql.
func (g *Generator) tokenSQL(tokenType tokens.TokenType) string {
	if s, ok := g.settings.TokenMapping[tokenType]; ok {
		return s
	}
	return tokenType.String()
}

// functionFallbackSQL and propertySQL are implemented by the family files;
// declared here so dispatch compiles before they land.

// callHandler invokes another family's ported method directly by kind (the
// Go equivalent of Python's direct self.foo_sql(e) calls), without the
// maybe_comment wrapper.
func (g *Generator) callHandler(kind exp.Kind, e *exp.Expression) string {
	if h, ok := g.handlers[kind]; ok {
		return h(g, e)
	}
	g.unsupported("not ported: handler for " + kind.String())
	return ""
}

// ExtendDialect composes a child dialect's generator config over a parent's,
// mirroring Python generator class inheritance: handler maps are unioned
// (child wins); virtual fields fall back to the parent's.
func ExtendDialect(parentHandlers, childHandlers map[exp.Kind]handler, parentVirtual, childVirtual GenVirtual) (map[exp.Kind]handler, GenVirtual) {
	merged := make(map[exp.Kind]handler, len(parentHandlers)+len(childHandlers))
	for k, h := range parentHandlers {
		merged[k] = h
	}
	for k, h := range childHandlers {
		merged[k] = h
	}

	v := parentVirtual
	cv := reflect.ValueOf(childVirtual)
	pv := reflect.ValueOf(&v).Elem()
	for i := 0; i < cv.NumField(); i++ {
		if !cv.Field(i).IsZero() {
			pv.Field(i).Set(cv.Field(i))
		}
	}
	return merged, v
}
