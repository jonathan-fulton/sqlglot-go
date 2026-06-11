package dialect

// FlagsFor returns the feature flags for a dialect name ("" = base sqlglot
// dialect), or nil if the dialect is unknown.
func FlagsFor(name string) *Flags { return flagsByDialect[name] }

// Exists reports whether a dialect name is known.
func Exists(name string) bool { return flagsByDialect[name] != nil }

// Names returns all known dialect names (including "" for the base dialect).
func Names() []string {
	names := make([]string, 0, len(flagsByDialect))
	for name := range flagsByDialect {
		names = append(names, name)
	}
	return names
}
