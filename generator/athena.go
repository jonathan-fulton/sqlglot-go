// Port of sqlglot/generators/athena.py: AthenaGenerator routes each
// expression to either a Hive generator (with an Athena-specific Alter
// override) or an AthenaTrino generator (TrinoGenerator plus property
// overrides), mirroring how the Athena service routes queries between its
// Hive and Trino engines.

package generator

import (
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// _is_iceberg_table
func athenaIsIcebergTable(properties *exp.Expression) bool {
	for _, p := range properties.Expressions() {
		if p.Is(exp.Property) && p.Name() == "table_type" {
			return strings.ToLower(p.Text("value")) == "iceberg"
		}
	}

	return false
}

// _location_property_sql: if table_type='iceberg', the LocationProperty is
// called 'location'; otherwise it's called 'external_location'.
// ref: https://docs.aws.amazon.com/athena/latest/ug/create-table-as.html
func athenaLocationPropertySQL(g *Generator, e *exp.Expression) string {
	propName := "external_location"

	if parent := e.Parent(); parent.Is(exp.Properties) && athenaIsIcebergTable(parent) {
		propName = "location"
	}

	return propName + "=" + g.sql(e, "this")
}

// _partitioned_by_property_sql: if table_type='iceberg' then the table
// property for partitioning is called 'partitioning'; if table_type='hive'
// it's called 'partitioned_by'.
// ref: https://docs.aws.amazon.com/athena/latest/ug/create-table-as.html#ctas-table-properties
func athenaPartitionedByPropertySQL(g *Generator, e *exp.Expression) string {
	propName := "partitioned_by"

	if parent := e.Parent(); parent.Is(exp.Properties) && athenaIsIcebergTable(parent) {
		propName = "partitioning"
	}

	return propName + "=" + g.sql(e, "this")
}

// _generate_as_hive
func athenaGenerateAsHive(expression *exp.Expression) bool {
	if expression.Is(exp.Create) {
		if expression.GetString("kind") == "TABLE" {
			properties := expression.GetExpr("properties")

			// CREATE EXTERNAL TABLE is Hive
			if properties != nil && properties.Find(exp.ExternalProperty) != nil {
				return true
			}

			// Any CREATE TABLE other than CREATE TABLE ... As <query> is Hive
			if !expression.Expr().Is(exp.Query) {
				return true
			}
		} else {
			// CREATE VIEW is Trino, but CREATE SCHEMA, CREATE DATABASE, etc, is Hive
			return expression.GetString("kind") != "VIEW"
		}
	} else if expression.Is(exp.Alter, exp.Drop, exp.Describe, exp.Show) {
		if expression.Is(exp.Drop) && expression.GetString("kind") == "VIEW" {
			// DROP VIEW is Trino, because CREATE VIEW is as well
			return false
		}

		// Everything else, e.g., ALTER statements, is Hive
		return true
	}

	return false
}

// athenaSubGenerator mirrors the Python AthenaGenerator.__init__ kwargs
// passthrough: the routed generator gets the user-facing knobs of the outer
// one, plus its own dialect's settings/flags.
func athenaSubGenerator(g *Generator, dialectName string) (*Generator, error) {
	sub, err := New(dialectName, Options{
		Pretty:   g.Pretty,
		Identify: g.Identify == "true",
		Safe:     g.Identify == "safe",
	})
	if err != nil {
		return nil, err
	}
	sub.Normalize = g.Normalize
	sub.Pad = g.Pad
	sub.IndentWidth = g.IndentWidth
	sub.UnsupportedLevel = g.UnsupportedLevel
	sub.MaxUnsupported = g.MaxUnsupported
	sub.LeadingComma = g.LeadingComma
	sub.MaxTextWidth = g.MaxTextWidth
	sub.Comments = g.Comments
	return sub, nil
}

// athenaMergeHandlers gives the sub-generator a private handler map with the
// Athena-specific overrides merged in.
func athenaMergeHandlers(sub *Generator, overrides map[exp.Kind]handler) {
	merged := make(map[exp.Kind]handler, len(sub.handlers)+len(overrides))
	for k, h := range sub.handlers {
		merged[k] = h
	}
	for k, h := range overrides {
		merged[k] = h
	}
	sub.handlers = merged
}

// _HiveGenerator: a Hive generator whose alter_sql wraps leading ColumnDef
// actions in a Schema. If the hive dialect's overrides are not ported yet,
// the generator degrades to base behavior over the generated hive settings.
func athenaHiveGenerator(g *Generator) (*Generator, error) {
	sub, err := athenaSubGenerator(g, "hive")
	if err != nil {
		return nil, err
	}

	super := sub.handlers[exp.Alter]
	if super == nil {
		super = (*Generator).alterSQL
	}
	athenaMergeHandlers(sub, map[exp.Kind]handler{
		exp.Alter: func(gg *Generator, e *exp.Expression) string {
			if e.Is(exp.Alter) && e.GetString("kind") == "TABLE" {
				actions := e.GetList("actions")
				if len(actions) > 0 {
					if first, ok := actions[0].(*exp.Expression); ok && first.Is(exp.ColumnDef) {
						newActions := exp.New(exp.Schema, "expressions", actions)
						e.Set("actions", []any{newActions})
					}
				}
			}
			return super(gg, e)
		},
	})
	return sub, nil
}

// AthenaTrinoGenerator(TrinoGenerator): TRANSFORMS overrides only; its
// PROPERTIES_LOCATION addition matches Trino's generated settings.
func athenaTrinoGenerator(g *Generator) (*Generator, error) {
	sub, err := athenaSubGenerator(g, "trino")
	if err != nil {
		return nil, err
	}

	athenaMergeHandlers(sub, map[exp.Kind]handler{
		exp.PartitionedByProperty: athenaPartitionedByPropertySQL,
		exp.LocationProperty:      athenaLocationPropertySQL,
	})
	return sub, nil
}

// AthenaGenerator.generate
func athenaGenerate(g *Generator, expression *exp.Expression, copy bool) (string, error) {
	var sub *Generator
	var err error
	if athenaGenerateAsHive(expression) {
		sub, err = athenaHiveGenerator(g)
	} else {
		sub, err = athenaTrinoGenerator(g)
	}
	if err != nil {
		return "", err
	}
	return sub.Generate(expression, copy)
}

func init() {
	RegisterDialect("athena", nil, GenVirtual{
		Generate: athenaGenerate,
	})
}
