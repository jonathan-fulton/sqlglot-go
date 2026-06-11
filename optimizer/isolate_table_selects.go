// Port of Python sqlglot/optimizer/isolate_table_selects.py.
package optimizer

import (
	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/schema"
)

// IsolateTableSelects mirrors isolate_table_selects.isolate_table_selects:
// every table with known columns that shares a scope with other sources is
// wrapped in a `(SELECT * FROM table AS table) AS table` subquery. sch is a
// schema.Schema or a nested map[string]any (nil = empty schema).
func IsolateTableSelects(expression *exp.Expression, sch any, dialectName string) (result *exp.Expression, err error) {
	defer catchOptimizeError(&err)

	ensured, err := schema.EnsureSchema(sch, dialectName)
	if err != nil {
		return nil, err
	}

	for _, scope := range TraverseScope(expression) {
		if len(scope.SelectedSources()) == 1 {
			continue
		}

		for _, name := range scope.SelectedSourceNames() {
			selected := scope.SelectedSources()[name]
			source := selected.Source
			if source.Table == nil {
				continue
			}

			columns, err := ensured.ColumnNames(source.Table, false, "", nil)
			if err != nil {
				return nil, err
			}
			parent := source.Table.Parent()
			if len(columns) == 0 ||
				parent.Is(exp.Subquery) ||
				(parent != nil && parent.Parent().Is(exp.Table)) {
				continue
			}

			if source.Table.Alias() == "" {
				return nil, &OptimizeError{Message: "Tables require an alias. Run qualify_tables optimization."}
			}

			// Python: source.replace(exp.select("*").from_(
			//   alias(source, source.alias_or_name, table=True), copy=False
			// ).subquery(source.alias, copy=False)); alias_ copies the source.
			inner := aliasExpr(source.Table.Copy(), source.Table.AliasOrName(), true)
			source.Table.Replace(subqueryWrap(selectStarFrom(inner), source.Table.Alias()))
		}
	}

	return expression, nil
}
