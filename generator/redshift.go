// Partial port of Python sqlglot/generators/redshift.py: only the overrides
// the qualification conformance fixtures exercise are ported so far
// (Select preprocess transforms and unnest_sql). Extend this file when
// porting the rest of the Redshift generator.
package generator

import (
	"fmt"

	"github.com/jonathanfulton/sqlglot-go/exp"
	"github.com/jonathanfulton/sqlglot-go/transforms"
)

// applyDialectTransforms mirrors the transform-application half of
// transforms.preprocess for dialect override handlers (UnsupportedError
// panics surface as g.unsupported warnings).
func applyDialectTransforms(g *Generator, e *exp.Expression, fns ...transforms.Transform) (out *exp.Expression) {
	out = e
	defer func() {
		if r := recover(); r != nil {
			if uerr, ok := r.(*UnsupportedError); ok {
				g.unsupported(uerr.Message)
				return
			}
			panic(r)
		}
	}()
	for _, fn := range fns {
		out = fn(out)
	}
	return out
}

func init() {
	RegisterDialect("redshift", map[exp.Kind]handler{
		// exp.Select: transforms.preprocess([eliminate_window_clause,
		// eliminate_distinct_on, eliminate_semi_and_anti_joins,
		// unqualify_unnest, unnest_generate_date_array_using_recursive_cte])
		exp.Select: func(g *Generator, e *exp.Expression) string {
			e = applyDialectTransforms(g, e,
				transforms.EliminateWindowClause,
				transforms.EliminateDistinctOn,
				transforms.EliminateSemiAndAntiJoins,
				transforms.UnqualifyUnnest,
				transforms.UnnestGenerateDateArrayUsingRecursiveCte,
			)
			return g.selectSQL(e)
		},
		exp.Unnest: redshiftUnnestSQL,
	}, GenVirtual{})
}

// unnest_sql
func redshiftUnnestSQL(g *Generator, e *exp.Expression) string {
	args := e.Expressions()
	numArgs := len(args)

	if numArgs != 1 {
		g.unsupported(fmt.Sprintf("Unsupported number of arguments in UNNEST: %d", numArgs))
		return ""
	}

	if e.FindAncestor(exp.From, exp.Join, exp.Select).Is(exp.Select) {
		g.unsupported("Unsupported UNNEST when not used in FROM/JOIN clauses")
		return ""
	}

	var arg string
	if numArgs > 0 {
		arg = g.sql(args[0])
	}

	alias := g.expressions(e.GetExpr("alias"), exprsOpts{Key: "columns", Flat: true})
	if alias != "" {
		return arg + " AS " + alias
	}
	return arg
}
