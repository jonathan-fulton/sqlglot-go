// Port of sqlglot/parsers/dune.py (DuneParser is an empty TrinoParser
// subclass; registration only wires the inheritance chain).

package parser

func init() {
	RegisterDialectExtending("dune", "trino", &Overrides{})
}
