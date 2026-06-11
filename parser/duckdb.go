// Partial port of Python sqlglot/parsers/duckdb.py (subset needed by the
// conformance fixtures).
package parser

import "github.com/jonathanfulton/sqlglot-go/exp"

// duckdbBuildDateDiff ports duckdb._build_date_diff.
func duckdbBuildDateDiff(p *Parser, args []any) *exp.Expression {
	return exp.New(exp.DateDiff,
		"this", seqGetA(args, 2),
		"expression", seqGetA(args, 1),
		"unit", seqGetA(args, 0),
	)
}

func init() {
	precision18, scale3 := 18, 3
	RegisterDialect("duckdb", &Overrides{
		Functions: map[string]func(p *Parser, args []any) *exp.Expression{
			"DATEDIFF":  duckdbBuildDateDiff,
			"DATE_DIFF": duckdbBuildDateDiff,
			"GET_BIT": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.Getbit,
					"this", seqGetA(args, 0),
					"expression", seqGetA(args, 1),
					"zero_is_msb", true,
				)
			},
			"SHA256": func(p *Parser, args []any) *exp.Expression {
				return exp.New(exp.SHA2, "this", seqGetA(args, 0), "length", literalNumber("256"))
			},
		},
		TypeConverters: map[exp.DType]func(p *Parser, dataType *exp.Expression) *exp.Expression{
			// https://duckdb.org/docs/sql/data_types/numeric
			exp.DTypeDECIMAL: func(p *Parser, dataType *exp.Expression) *exp.Expression {
				return buildDefaultDecimalType(&precision18, &scale3)(dataType)
			},
			// https://duckdb.org/docs/sql/data_types/text
			exp.DTypeTEXT: func(p *Parser, dataType *exp.Expression) *exp.Expression {
				dataType.Set("expressions", nil)
				return dataType
			},
		},
	})
}
