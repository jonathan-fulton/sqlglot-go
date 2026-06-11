// Port of Python sqlglot/optimizer/qualify.py: the qualification
// orchestrator.
package optimizer

import (
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/schema"
)

// QualifyOptions mirrors the keyword arguments of qualify.qualify. *bool
// fields default to true when nil (mirroring the Python defaults);
// InferSchema nil means "infer when the schema is empty".
type QualifyOptions struct {
	Dialect                   string
	DB                        string
	Catalog                   string
	Schema                    any // schema.Schema or nested map[string]any
	ExpandAliasRefs           *bool
	ExpandStars               *bool
	InferSchema               *bool
	IsolateTables             bool
	QualifyColumns            *bool
	AllowPartialQualification bool
	ValidateQualifyColumns    *bool
	QuoteIdentifiers          *bool
	Identify                  *bool
	CanonicalizeTableAliases  bool
	OnQualify                 func(*exp.Expression)
	SQL                       string
}

func boolOpt(v *bool, missing bool) bool {
	if v == nil {
		return missing
	}
	return *v
}

// Qualify mirrors qualify.qualify: rewrite the AST to have normalized and
// qualified tables and columns. This step is necessary for all further
// optimizations.
func Qualify(expression *exp.Expression, opts QualifyOptions) (result *exp.Expression, err error) {
	defer catchOptimizeError(&err)

	sch, err := schema.EnsureSchema(opts.Schema, opts.Dialect)
	if err != nil {
		return nil, err
	}
	d, err := getDialect(opts.Dialect)
	if err != nil {
		return nil, err
	}

	expression = normalizeIdentifiersExpr(expression, d, true)

	expression, err = QualifyTables(
		expression,
		opts.DB,
		opts.Catalog,
		opts.OnQualify,
		opts.Dialect,
		opts.CanonicalizeTableAliases,
	)
	if err != nil {
		return nil, err
	}

	if opts.IsolateTables {
		expression, err = IsolateTableSelects(expression, sch, "")
		if err != nil {
			return nil, err
		}
	}

	if boolOpt(opts.QualifyColumns, true) {
		expression, err = QualifyColumns(
			expression,
			sch,
			boolOpt(opts.ExpandAliasRefs, true),
			boolOpt(opts.ExpandStars, true),
			opts.InferSchema,
			opts.AllowPartialQualification,
			"",
		)
		if err != nil {
			return nil, err
		}
	}

	if boolOpt(opts.QuoteIdentifiers, true) {
		expression, err = QuoteIdentifiers(expression, opts.Dialect, boolOpt(opts.Identify, true))
		if err != nil {
			return nil, err
		}
	}

	if boolOpt(opts.ValidateQualifyColumns, true) {
		if _, err := ValidateQualifyColumns(expression, opts.SQL); err != nil {
			return nil, err
		}
	}

	return expression, nil
}
