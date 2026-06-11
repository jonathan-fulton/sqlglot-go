// Ports of the Dialect methods from sqlglot/dialects/dialect.py that the
// qualification rules depend on (normalize_identifier, quote_identifier,
// generate_values_aliases, ...), including the per-dialect overrides that
// upstream defines in bigquery.py, snowflake.py, oracle.py, clickhouse.py
// and postgres.py.
package optimizer

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/jonathan-fulton/sqlglot-go/dialect"
	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// qualifyDialect bundles the per-dialect state used by the qualify rules: the
// resolved dialect name (settings stripped), the generated feature flags, and
// the effective normalization strategy (which the "name,key=value" settings
// syntax of Dialect.get_or_raise can override).
type qualifyDialect struct {
	name                  string
	flags                 *dialect.Flags
	normalizationStrategy string
}

// getDialect mirrors Dialect.get_or_raise for the subset of dialect settings
// the optimizer fixtures exercise (normalization_strategy and version).
func getDialect(name string) (*qualifyDialect, error) {
	base, rest, hasSettings := strings.Cut(name, ",")
	base = strings.TrimSpace(base)

	flags := dialect.FlagsFor(base)
	if flags == nil {
		return nil, fmt.Errorf("optimizer: unknown dialect %q", base)
	}

	d := &qualifyDialect{
		name:                  base,
		flags:                 flags,
		normalizationStrategy: flags.NormalizationStrategy,
	}

	if hasSettings {
		for _, kv := range strings.Split(rest, ",") {
			k, v, ok := strings.Cut(kv, "=")
			if ok && strings.TrimSpace(k) == "normalization_strategy" {
				d.normalizationStrategy = strings.ToUpper(strings.TrimSpace(v))
			}
		}
	}

	return d, nil
}

// postgresLike holds the dialects that subclass Postgres in Python (they
// inherit its DEFAULT_FUNCTIONS_COLUMN_NAMES).
var postgresLike = map[string]bool{
	"postgres":    true,
	"materialize": true,
	"redshift":    true,
	"risingwave":  true,
}

// normalizeIdentifier mirrors Dialect.normalize_identifier, including
// BigQuery's override (CTEs are case-insensitive but UDF/table names are
// case-sensitive by default).
func (d *qualifyDialect) normalizeIdentifier(e *exp.Expression) *exp.Expression {
	if d.name == "bigquery" && d.normalizationStrategy == "CASE_INSENSITIVE" {
		if e.Is(exp.Identifier) {
			parent := e.Parent()
			for parent.Is(exp.Dot) {
				parent = parent.Parent()
			}

			// In BigQuery, CTEs are case-insensitive, but UDF and table names are
			// case-sensitive by default. The following check uses a heuristic to
			// detect tables based on whether they are qualified.
			caseSensitive := parent.Is(exp.UserDefinedFunction) ||
				(parent.Is(exp.Table) && parent.Text("db") != "" &&
					(metaTruthy(parent, "quoted_table") || !metaTruthy(parent, "maybe_column"))) ||
				metaTruthy(e, "is_table")
			if !caseSensitive {
				e.Set("this", strings.ToLower(e.GetString("this")))
			}
		}
		return e
	}

	strategy := d.normalizationStrategy
	if e.Is(exp.Identifier) && strategy != "CASE_SENSITIVE" &&
		(!e.GetBool("quoted") || strategy == "CASE_INSENSITIVE" || strategy == "CASE_INSENSITIVE_UPPERCASE") {
		name := e.GetString("this")
		if strategy == "UPPERCASE" || strategy == "CASE_INSENSITIVE_UPPERCASE" {
			name = strings.ToUpper(name)
		} else {
			name = strings.ToLower(name)
		}
		e.Set("this", name)
	}

	return e
}

// caseSensitive mirrors Dialect.case_sensitive: checks if text contains any
// case sensitive characters, based on the dialect's rules.
func (d *qualifyDialect) caseSensitive(text string) bool {
	if d.normalizationStrategy == "CASE_INSENSITIVE" {
		return false
	}
	unsafe := unicode.IsUpper
	if d.normalizationStrategy == "UPPERCASE" {
		unsafe = unicode.IsLower
	}
	for _, r := range text {
		if unsafe(r) {
			return true
		}
	}
	return false
}

// canQuote mirrors Dialect.can_quote (identify is "true", "safe" or
// "unsafe"; "" mirrors a falsy Python value), including Snowflake's DUAL and
// Oracle's pseudocolumn overrides.
func (d *qualifyDialect) canQuote(identifier *exp.Expression, identify string) bool {
	if d.name == "snowflake" {
		// This disables quoting DUAL in SELECT ... FROM DUAL, because Snowflake
		// treats an unquoted DUAL keyword in a special way and does not map it
		// to a user-defined table.
		if d.baseCanQuote(identifier, identify) &&
			!(identifier.Parent().Is(exp.Table) &&
				!identifier.GetBool("quoted") &&
				strings.ToLower(identifier.Name()) == "dual") {
			return true
		}
		return false
	}
	if d.name == "oracle" {
		// Disable quoting for pseudocolumns as it may break queries, e.g.
		// `WHERE "ROWNUM" = ...` does not work but `WHERE ROWNUM = ...` does.
		return (identifier.GetBool("quoted") || !identifier.Parent().Is(exp.Pseudocolumn)) &&
			d.baseCanQuote(identifier, identify)
	}
	return d.baseCanQuote(identifier, identify)
}

func (d *qualifyDialect) baseCanQuote(identifier *exp.Expression, identify string) bool {
	if identifier.GetBool("quoted") {
		return true
	}
	if identify == "" {
		return false
	}
	if identifier.Parent().Is(exp.Func) {
		return false
	}
	if identify == "true" {
		return true
	}

	isSafe := !d.caseSensitive(identifier.GetString("this")) && safeIdentifierName(identifier.GetString("this"))

	if identify == "safe" {
		return isSafe
	}
	// "unsafe"
	return !isSafe
}

// quoteIdentifier mirrors Dialect.quote_identifier: adds quotes to a given
// expression if it is an identifier. With identify=false, quotes are only
// added if the identifier is deemed "unsafe".
func (d *qualifyDialect) quoteIdentifier(e *exp.Expression, identify bool) *exp.Expression {
	if e.Is(exp.Identifier) {
		mode := "unsafe"
		if identify {
			mode = "true"
		}
		e.Set("quoted", d.canQuote(e, mode))
	}
	return e
}

// generateValuesAliases mirrors Dialect.generate_values_aliases, including
// ClickHouse's override for VALUES with an embedded structure.
func (d *qualifyDialect) generateValuesAliases(values *exp.Expression) []*exp.Expression {
	rows := values.Expressions()
	if d.name == "clickhouse" {
		// Clickhouse allows VALUES to have an embedded structure e.g:
		// VALUES('person String, place String', ('Noah', 'Paris'), ...)
		// In this case, we don't want to qualify the columns
		vals := rows[0].Expressions()

		var structure *exp.Expression
		if len(vals) > 1 && vals[0].IsString() && vals[1].Is(exp.Tuple) {
			structure = vals[0]
		}

		var columnAliases []*exp.Expression
		if structure != nil {
			// Split each column definition into the column name e.g:
			// 'person String, place String' -> ['person', 'place']
			for _, coldef := range strings.Split(structure.Name(), ",") {
				name := strings.SplitN(strings.TrimSpace(coldef), " ", 2)[0]
				columnAliases = append(columnAliases, exp.ToIdentifier(name, nil))
			}
		} else {
			// Default column aliases in CH are "c1", "c2", etc.
			for i := range vals {
				columnAliases = append(columnAliases, exp.ToIdentifier("c"+strconv.Itoa(i+1), nil))
			}
		}
		return columnAliases
	}

	var out []*exp.Expression
	for i := range rows[0].Expressions() {
		out = append(out, exp.ToIdentifier(fmt.Sprintf("_col_%d", i), nil))
	}
	return out
}

// defaultFunctionsColumnNames mirrors a lookup into the dialect's
// DEFAULT_FUNCTIONS_COLUMN_NAMES mapping (defined by Postgres upstream).
func (d *qualifyDialect) defaultFunctionsColumnNames(kind exp.Kind) []string {
	if postgresLike[d.name] && kind == exp.ExplodingGenerateSeries {
		return []string{"generate_series"}
	}
	return nil
}

// hasDefaultFunctionsColumnName mirrors `type(...) in DEFAULT_FUNCTIONS_COLUMN_NAMES`.
func (d *qualifyDialect) hasDefaultFunctionsColumnName(kind exp.Kind) bool {
	return postgresLike[d.name] && kind == exp.ExplodingGenerateSeries
}

// metaTruthy mirrors `bool(node.meta_get(key))`.
func metaTruthy(e *exp.Expression, key string) bool {
	if e == nil {
		return false
	}
	return truthy(e.MetaGet(key))
}

// safeIdentifierName mirrors SAFE_IDENTIFIER_RE: ^[_a-zA-Z][\w]*$ with
// unicode \w semantics.
func safeIdentifierName(name string) bool {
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
