package dialect

import "strings"

// FlagsFor returns the feature flags for a dialect name ("" = base sqlglot
// dialect), or nil if the dialect is unknown.
func FlagsFor(name string) *Flags { return flagsByDialect[name] }

// Resolve mirrors the "name, key=value, ..." settings syntax of Python's
// Dialect.get_or_raise: it returns the base dialect name plus its flags with
// any normalization_strategy override applied (a copy when overridden).
// flags is nil when the base dialect is unknown.
func Resolve(spec string) (base string, flags *Flags) {
	base, rest, hasSettings := strings.Cut(spec, ",")
	base = strings.TrimSpace(base)

	flags = flagsByDialect[base]
	if flags == nil || !hasSettings {
		return base, flags
	}

	for _, kv := range strings.Split(rest, ",") {
		k, v, ok := strings.Cut(kv, "=")
		if ok && strings.TrimSpace(k) == "normalization_strategy" {
			copied := *flags
			copied.NormalizationStrategy = strings.ToUpper(strings.TrimSpace(v))
			flags = &copied
		}
	}
	return base, flags
}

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
