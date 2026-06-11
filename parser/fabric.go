// Port of sqlglot/parsers/fabric.py (FabricParser extends TSQLParser).

package parser

import (
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
)

func init() {
	RegisterDialectExtending("fabric", "tsql", &Overrides{
		// _parse_create
		ParseCreate: func(p *Parser) *exp.Expression {
			create := tsqlParseCreate(p) // super()

			if create != nil && create.Is(exp.Create) {
				// Transform VARCHAR/CHAR without precision to VARCHAR(1)/CHAR(1)
				if strings.ToUpper(create.Text("kind")) == "TABLE" && create.This() != nil && create.This().Is(exp.Schema) {
					for _, column := range create.This().Expressions() {
						if !column.Is(exp.ColumnDef) {
							continue
						}
						columnType := column.GetExpr("kind")
						if columnType != nil && columnType.Is(exp.DataType) &&
							(columnType.Get("this") == exp.DTypeVARCHAR || columnType.Get("this") == exp.DTypeCHAR) &&
							len(columnType.Expressions()) == 0 {
							// Add default precision of 1 to VARCHAR/CHAR without precision
							// When n isn't specified in a data definition or variable declaration statement, the default length is 1.
							// https://learn.microsoft.com/en-us/sql/t-sql/data-types/char-and-varchar-transact-sql?view=sql-server-ver17#remarks
							columnType.Set("expressions", []any{literalNumber("1")})
						}
					}
				}
			}

			return create
		},
	})
}
