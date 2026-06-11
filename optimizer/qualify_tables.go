// Port of Python sqlglot/optimizer/qualify_tables.py.
package optimizer

import (
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// QualifyTables mirrors qualify_tables.qualify_tables: rewrites the AST to
// have fully qualified tables. Join constructs such as (t1 JOIN t2) AS t are
// expanded into (SELECT * FROM t1 AS t1, t2 AS t2) AS t. db and catalog may
// be "" (Python None); onQualify may be nil.
func QualifyTables(
	expression *exp.Expression,
	db string,
	catalog string,
	onQualify func(*exp.Expression),
	dialectName string,
	canonicalizeTableAliases bool,
) (result *exp.Expression, err error) {
	defer catchOptimizeError(&err)

	d, err := getDialect(dialectName)
	if err != nil {
		return nil, err
	}
	nextAliasName := nameSequence("_")

	var dbIdent, catalogIdent *exp.Expression
	if db != "" {
		dbIdent = parseIdentifierName(db, d)
		dbIdent.Meta()["is_table"] = true
		dbIdent = normalizeIdentifiersExpr(dbIdent, d, false)
	}
	if catalog != "" {
		catalogIdent = parseIdentifierName(catalog, d)
		catalogIdent.Meta()["is_table"] = true
		catalogIdent = normalizeIdentifiersExpr(catalogIdent, d, false)
	}

	qualify := func(table *exp.Expression) {
		if table.This().Is(exp.Identifier) {
			if dbIdent != nil && !truthy(table.Get("db")) {
				table.Set("db", dbIdent.Copy())
			}
			if catalogIdent != nil && !truthy(table.Get("catalog")) && truthy(table.Get("db")) {
				table.Set("catalog", catalogIdent.Copy())
			}
		}
	}

	if (dbIdent != nil || catalogIdent != nil) && !expression.Is(exp.Query) {
		cteNames := map[string]bool{}
		if with_ := expression.GetExpr("with_"); with_ != nil {
			for _, cte := range with_.Expressions() {
				cteNames[cte.AliasOrName()] = true
			}
		}

		expression.BFS(func(n *exp.Expression) bool {
			return n.Is(exp.Query)
		}, func(node *exp.Expression) bool {
			if node.Is(exp.Table) && !cteNames[node.Name()] {
				qualify(node)
			}
			return true
		})
	}

	// setAlias mirrors the local _set_alias helper. columns entries are
	// strings or expressions (Identifier / ColumnDef).
	setAlias := func(
		expression *exp.Expression,
		canonicalAliases map[string]string,
		targetAlias string,
		scope *Scope,
		normalize bool,
		columns []any,
	) {
		aliasNode := expression.GetExpr("alias")
		if aliasNode == nil {
			aliasNode = exp.New(exp.TableAlias)
		}

		var newAliasName string
		if canonicalizeTableAliases {
			newAliasName = nextAliasName()
			key := aliasNode.Name()
			if key == "" {
				key = targetAlias
			}
			canonicalAliases[key] = newAliasName
		} else if aliasNode.Name() == "" {
			newAliasName = targetAlias
			if newAliasName == "" {
				newAliasName = nextAliasName()
			} else if normalize {
				newAliasName = normalizeIdentifiersExpr(parseIdentifierName(newAliasName, d), d, false).Name()
			}
		} else {
			return
		}

		aliasNode.Set("this", exp.ToIdentifier(newAliasName, nil))

		if len(columns) > 0 {
			var list []any
			for _, c := range columns {
				switch v := c.(type) {
				case string:
					list = append(list, exp.ToIdentifier(v, nil))
				case *exp.Expression:
					list = append(list, v.Copy())
				}
			}
			aliasNode.Set("columns", list)
		}

		expression.Set("alias", aliasNode)

		if scope != nil {
			scope.RenameSource("", newAliasName)
		}
	}

	for _, scope := range TraverseScope(expression) {
		localColumns := scope.LocalColumns()
		canonicalAliases := map[string]string{}

		for _, query := range scope.Subqueries() {
			subquery := query.Parent()
			if subquery.Is(exp.Subquery) {
				subqueryUnwrap(subquery).Replace(subquery)
			}
		}

		for _, derivedTable := range scope.DerivedTables() {
			unnested := unnestNode(derivedTable)
			if unnested.Is(exp.Table) {
				joins := unnested.Get("joins")
				unnested.Set("joins", nil)
				derivedTable.This().Replace(selectStarFrom(unnested.Copy()))
				derivedTable.This().Set("joins", joins)
			}

			setAlias(derivedTable, canonicalAliases, "", scope, false, nil)
			if pivot := qSeqGet(exp.ExprList(derivedTable.GetList("pivots")), 0); pivot != nil {
				setAlias(pivot, canonicalAliases, "", nil, false, nil)
			}
		}

		tableAliases := map[string]*exp.Expression{}

		for _, name := range scope.Sources.Names() {
			source, _ := scope.Sources.Get(name)
			switch {
			case source.Table != nil:
				src := source.Table

				// When the name is empty, it means that we have a non-table source,
				// e.g. a pivoted cte
				isRealTableSource := name != ""

				pivot := qSeqGet(exp.ExprList(src.GetList("pivots")), 0)
				if pivot != nil {
					name = src.Name()
				}

				tableThis := src.This()
				tableAlias := src.GetExpr("alias")
				var functionColumns []any
				if tableThis.Is(exp.Func) {
					if tableAlias == nil {
						for _, c := range d.defaultFunctionsColumnNames(tableThis.Kind()) {
							functionColumns = append(functionColumns, c)
						}
					} else if columns := exp.ExprList(tableAlias.GetList("columns")); len(columns) > 0 {
						for _, c := range columns {
							functionColumns = append(functionColumns, c)
						}
					} else if d.hasDefaultFunctionsColumnName(tableThis.Kind()) {
						functionColumns = []any{src.AliasOrName()}
						src.Set("alias", nil)
						name = ""
					}
				}

				targetAlias := name
				if targetAlias == "" {
					targetAlias = src.Name()
				}
				setAlias(src, canonicalAliases, targetAlias, nil, true, functionColumns)

				var fqnParts []string
				for _, p := range qTableParts(src) {
					fqnParts = append(fqnParts, p.Name())
				}
				sourceFQN := strings.Join(fqnParts, ".")
				hadExplicitAlias := tableAlias != nil && tableAlias.Name() != ""
				if _, ok := tableAliases[sourceFQN]; !hadExplicitAlias || !ok {
					tableAliases[sourceFQN] = src.GetExpr("alias").This().Copy()
				}

				if pivot != nil {
					pivotTarget := ""
					if pivotIsUnpivot(pivot) {
						pivotTarget = src.Alias()
					}
					setAlias(pivot, canonicalAliases, pivotTarget, nil, true, nil)

					// This case corresponds to a pivoted CTE, we don't want to qualify that
					if pivotedSource, ok := scope.Sources.Get(src.AliasOrName()); ok && pivotedSource.IsScope() {
						continue
					}
				}

				if isRealTableSource {
					qualify(src)

					if onQualify != nil {
						onQualify(src)
					}
				}
			case source.Scope != nil && source.Scope.IsUDTF():
				udtf := source.Scope.Expression
				setAlias(udtf, canonicalAliases, "", nil, false, nil)

				tableAlias := udtf.GetExpr("alias")

				if udtf.Is(exp.Values) && len(exp.ExprList(tableAlias.GetList("columns"))) == 0 {
					var columnAliases []any
					for _, i := range d.generateValuesAliases(udtf) {
						columnAliases = append(columnAliases, normalizeIdentifiersExpr(i, d, false))
					}
					tableAlias.Set("columns", columnAliases)
				}
			}
		}

		for _, table := range scope.Tables() {
			if table.Alias() == "" && table.Parent().Is(exp.From, exp.Join) {
				setAlias(table, canonicalAliases, table.Name(), nil, false, nil)
			}
		}

		for _, column := range localColumns {
			columnTable := column.Text("table")

			if column.Text("db") != "" {
				parts := qColumnParts(column)
				var prefix []string
				for _, p := range parts[:len(parts)-1] {
					prefix = append(prefix, p.Name())
				}
				tableAlias := tableAliases[strings.Join(prefix, ".")]

				if tableAlias != nil {
					// exp.COLUMN_PARTS[1:]
					for _, p := range []string{"table", "db", "catalog"} {
						column.Set(p, nil)
					}

					column.Set("table", tableAlias.Copy())
				}
			} else if len(canonicalAliases) > 0 && columnTable != "" {
				if canonicalTable := canonicalAliases[columnTable]; canonicalTable != columnTable {
					// Amend existing aliases, e.g. t.c -> _0.c if t is aliased to _0
					column.Set("table", exp.ToIdentifier(canonicalTable, nil))
				}
			}
		}
	}

	return expression, nil
}

// catchOptimizeError converts the *OptimizeError (and error) panics the
// internal rule helpers use, mirroring Python's raised OptimizeError.
func catchOptimizeError(err *error) {
	if r := recover(); r != nil {
		switch e := r.(type) {
		case *OptimizeError:
			*err = e
		case error:
			*err = e
		default:
			panic(r)
		}
	}
}
