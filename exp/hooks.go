package exp

import "strings"

// Constructor hooks port the few Python Expr subclasses with custom
// __init__ logic. They run from New (construction with kwargs), mirroring
// Python; serde Load builds bare nodes and then uses Set/Append, which —
// like Python's load path — never re-triggers __init__.

// unabbreviatedUnitName mirrors TimeUnit.UNABBREVIATED_UNIT_NAME.
var unabbreviatedUnitName = map[string]string{
	"D":  "DAY",
	"H":  "HOUR",
	"M":  "MINUTE",
	"MS": "MILLISECOND",
	"NS": "NANOSECOND",
	"Q":  "QUARTER",
	"S":  "SECOND",
	"US": "MICROSECOND",
	"W":  "WEEK",
	"Y":  "YEAR",
}

func applyConstructorHooks(e *Expression) {
	if e.kind.Isa(TimeUnit) {
		timeUnitInit(e)
	} else if e.kind.Isa(DateTrunc) {
		dateTruncInit(e)
	}
}

// columnPartsLen mirrors len(Column.parts): catalog/db/table/this present.
func columnPartsLen(column *Expression) int {
	n := 0
	for _, key := range []string{"this", "table", "db", "catalog"} {
		if v, ok := column.args[key]; ok && v != nil {
			n++
		}
	}
	return n
}

// timeUnitInit mirrors TimeUnit.__init__.
func timeUnitInit(e *Expression) {
	unit := e.GetExpr("unit")
	if unit == nil {
		return
	}
	if unit.IsExactly(Column, Literal, Var) &&
		!(unit.Is(Column) && columnPartsLen(unit) != 1) {
		name := unit.Name()
		if full, ok := unabbreviatedUnitName[name]; ok {
			name = full
		}
		newUnit := New(Var, "this", strings.ToUpper(name))
		e.args["unit"] = newUnit
		e.setParentFor("unit", newUnit, -1)
	} else if unit.IsExactly(Week) {
		unit.Set("this", New(Var, "this", strings.ToUpper(unit.This().Name())))
	}
}

// dateTruncInit mirrors DateTrunc.__init__. The "unabbreviate" pseudo-arg is
// consumed here, like Python's args.pop.
func dateTruncInit(e *Expression) {
	unabbreviate := true
	if v, ok := e.args["unabbreviate"]; ok {
		if b, isBool := v.(bool); isBool {
			unabbreviate = b
		}
		e.Set("unabbreviate", nil)
	}

	unit := e.GetExpr("unit")
	if unit == nil {
		return
	}
	// DateTrunc uses isinstance (unlike TimeUnit's exact-type check).
	if unit.Is(Column, Literal, Var) &&
		!(unit.Is(Column) && columnPartsLen(unit) != 1) {
		unitName := strings.ToUpper(unit.Name())
		if full, ok := unabbreviatedUnitName[unitName]; ok && unabbreviate {
			unitName = full
		}
		newUnit := New(Literal, "this", unitName, "is_string", true)
		e.args["unit"] = newUnit
		e.setParentFor("unit", newUnit, -1)
	}
}
