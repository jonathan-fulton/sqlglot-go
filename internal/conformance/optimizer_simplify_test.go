package conformance

import (
	"testing"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/optimizer"
)

// optimizerFixtureSchema mirrors tests/test_optimizer.py TestOptimizer.setUp
// self.schema (the columns the fixtures' annotate_types call resolves).
var optimizerFixtureSchema = map[string]map[string]exp.DType{
	"x":        {"a": exp.DTypeINT, "b": exp.DTypeINT},
	"y":        {"b": exp.DTypeINT, "c": exp.DTypeINT},
	"z":        {"b": exp.DTypeINT, "c": exp.DTypeINT},
	"w":        {"d": exp.DTypeTEXT, "e": exp.DTypeTEXT},
	"temporal": {"d": exp.DTypeDATE, "t": exp.DTypeDATETIME},
	"t_bool":   {"a": exp.DTypeBOOLEAN},
}

// TestOptimizerSimplify mirrors tests/test_optimizer.py test_simplify:
// annotate_types(expression, schema) then simplify(expression,
// constant_propagation=True, coalesce_simplification=True, dialect=dialect).
func TestOptimizerSimplify(t *testing.T) {
	RunOptimizerFixture(t, "simplify", false, func(e *exp.Expression, meta map[string]string, dialectName string) (*exp.Expression, error) {
		optimizer.AnnotateNodeTypesForTest(e, optimizerFixtureSchema)
		return optimizer.Simplify(e, true, true, dialectName)
	})
}

// TestOptimizerNormalize mirrors tests/test_optimizer.py test_normalize:
// normalize(expression, dnf=False), annotate_types, then simplify().
func TestOptimizerNormalize(t *testing.T) {
	RunOptimizerFixture(t, "normalize", false, func(e *exp.Expression, meta map[string]string, dialectName string) (*exp.Expression, error) {
		e = optimizer.Normalize(e, false, 128)
		optimizer.AnnotateNodeTypesForTest(e, optimizerFixtureSchema)
		return optimizer.Simplify(e, false, false, "")
	})
}
