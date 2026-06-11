package generator

import (
	"github.com/jonathanfulton/sqlglot-go/exp"
)

// Stubs for methods the family ports will provide.

// function_fallback_sql
func (g *Generator) functionFallbackSQL(expression *exp.Expression) string {
	g.unsupported("not ported: functionFallbackSQL")
	return ""
}

// property_sql
func (g *Generator) propertySQL(expression *exp.Expression) string {
	g.unsupported("not ported: propertySQL")
	return ""
}
