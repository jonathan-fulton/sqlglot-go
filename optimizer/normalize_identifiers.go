// Port of Python sqlglot/optimizer/normalize_identifiers.py.
package optimizer

import (
	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// NormalizeIdentifiers mirrors normalize_identifiers.normalize_identifiers
// for expression inputs: identifiers are converted to lower or upper case,
// preserving the semantics of each dialect (e.g. respecting
// case-sensitivity). A `/* sqlglot.meta case_sensitive */` comment makes
// this a no-op for the annotated identifier.
func NormalizeIdentifiers(expression *exp.Expression, dialectName string) (*exp.Expression, error) {
	d, err := getDialect(dialectName)
	if err != nil {
		return nil, err
	}
	return normalizeIdentifiersExpr(expression, d, false), nil
}

// NormalizeIdentifiersName mirrors normalize_identifiers for string inputs:
// the name is parsed into an identifier and normalized.
func NormalizeIdentifiersName(name, dialectName string) (*exp.Expression, error) {
	d, err := getDialect(dialectName)
	if err != nil {
		return nil, err
	}
	return normalizeIdentifiersExpr(parseIdentifierName(name, d), d, false), nil
}

// normalizeIdentifiersExpr is the body of normalize_identifiers; when
// storeOriginalColumnIdentifiers is set, the original (dotted) column parts
// are stored in the columns' meta so qualification can undo normalization.
func normalizeIdentifiersExpr(expression *exp.Expression, d *qualifyDialect, storeOriginalColumnIdentifiers bool) *exp.Expression {
	expression.BFS(func(n *exp.Expression) bool {
		return metaTruthy(n, "case_sensitive")
	}, func(node *exp.Expression) bool {
		if !metaTruthy(node, "case_sensitive") {
			if storeOriginalColumnIdentifiers && node.Is(exp.Column) {
				// TODO (upstream): this does not handle non-column cases, e.g.
				// PARSE_JSON(...).key
				parent := node
				for parent != nil && parent.Parent().Is(exp.Dot) {
					parent = parent.Parent()
				}

				var names []string
				for _, p := range partsOf(parent) {
					names = append(names, p.Name())
				}
				node.Meta()["dot_parts"] = names
			}

			if node.Is(exp.Identifier) {
				d.normalizeIdentifier(node)
			}
		}
		return true
	})

	return expression
}
