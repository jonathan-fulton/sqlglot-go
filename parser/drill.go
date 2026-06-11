// Port of sqlglot/parsers/drill.py (DrillParser overrides). Only
// functions/lambdas are ported; all class-level data lives in the generated
// settings tables. REPEATED_COUNT, TO_TIMESTAMP and LEVENSHTEIN_DISTANCE
// resolve through the generated FunctionKinds table.

package parser

import (
	"github.com/jonathan-fulton/sqlglot-go/exp"
)

func init() {
	RegisterDialect("drill", &Overrides{
		// FUNCTIONS
		Functions: map[string]func(p *Parser, args []any) *exp.Expression{
			"TO_CHAR": buildFormattedTime(exp.TimeToStr, "", nil),
		},
	})
}
