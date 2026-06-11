// Partial port of Python sqlglot/generators/hive.py: the datatype_sql
// override (shared, via class inheritance, by spark2, spark and databricks).
// The remaining generator overrides are still pending.
package generator

import (
	"strconv"

	"github.com/jonathanfulton/sqlglot-go/exp"
)

// hiveTemporalTypes mirrors exp.DataType.TEMPORAL_TYPES.
var hiveTemporalTypes = map[exp.DType]bool{
	exp.DTypeDATE: true, exp.DTypeDATE32: true, exp.DTypeDATETIME: true,
	exp.DTypeDATETIME2: true, exp.DTypeDATETIME64: true,
	exp.DTypeSMALLDATETIME: true, exp.DTypeTIME: true, exp.DTypeTIMESTAMP: true,
	exp.DTypeTIMESTAMPNTZ: true, exp.DTypeTIMESTAMPLTZ: true,
	exp.DTypeTIMESTAMPTZ: true, exp.DTypeTIMESTAMP_MS: true,
	exp.DTypeTIMESTAMP_NS: true, exp.DTypeTIMESTAMP_S: true,
	exp.DTypeTIMETZ: true,
}

// hiveDatatypeSQL ports HiveGenerator.datatype_sql: unsized text types
// render as STRING, sized TEXT as VARCHAR, temporal types drop their
// parameters, and FLOAT(n) resolves to FLOAT or DOUBLE.
func hiveDatatypeSQL(g *Generator, e *exp.Expression) string {
	dt, _ := e.Get("this").(exp.DType)
	expressions := e.Expressions()

	if g.settings.ParameterizableTextTypes[dt] &&
		(len(expressions) == 0 || expressions[0].Name() == "MAX") {
		e.Set("this", exp.DTypeTEXT)
		e.Set("expressions", nil)
	} else if dt == exp.DTypeTEXT && len(expressions) > 0 {
		e.Set("this", exp.DTypeVARCHAR)
	} else if hiveTemporalTypes[dt] {
		e.Set("expressions", nil)
	} else if dt == exp.DTypeFLOAT {
		if sizeExpression := e.Find(exp.DataTypeParam); sizeExpression != nil {
			if size, err := strconv.Atoi(sizeExpression.Name()); err == nil {
				if size <= 32 {
					e.Set("this", exp.DTypeFLOAT)
				} else {
					e.Set("this", exp.DTypeDOUBLE)
				}
				e.Set("expressions", nil)
			}
		}
	}
	return g.datatypeSQL(e)
}

func init() {
	hiveHandlers := map[exp.Kind]handler{
		exp.DataType: hiveDatatypeSQL,
	}
	// Spark2, Spark and Databricks inherit Hive's datatype_sql in Python.
	RegisterDialect("hive", hiveHandlers, GenVirtual{})
	RegisterDialect("spark2", hiveHandlers, GenVirtual{})
	RegisterDialect("spark", hiveHandlers, GenVirtual{})
	RegisterDialect("databricks", hiveHandlers, GenVirtual{})
}
