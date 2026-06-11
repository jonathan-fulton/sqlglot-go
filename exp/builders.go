package exp

import (
	"unicode"
)

// safeIdentifier mirrors Python SAFE_IDENTIFIER_RE: ^[_a-zA-Z][\w]*$ with
// unicode \w semantics.
func safeIdentifier(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		if i == 0 {
			if r != '_' && !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') {
				return false
			}
		} else if r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// ToIdentifier mirrors exp.to_identifier for string names: quoted defaults
// to "name is not a safe identifier".
func ToIdentifier(name string, quoted *bool) *Expression {
	q := !safeIdentifier(name)
	if quoted != nil {
		q = *quoted
	}
	return New(Identifier, "this", name, "quoted", q)
}

// ToIdentifierExpr mirrors exp.to_identifier for values that may already be
// identifiers (returned as-is, optionally copied) or strings.
func ToIdentifierExpr(name any, quoted *bool, copy bool) *Expression {
	switch v := name.(type) {
	case nil:
		return nil
	case *Expression:
		if v == nil {
			return nil
		}
		if copy {
			return v.Copy()
		}
		return v
	case string:
		return ToIdentifier(v, quoted)
	}
	panic("exp.ToIdentifierExpr: name must be a string or identifier")
}

// NewVar mirrors exp.var for string names.
func NewVar(name string) *Expression {
	if name == "" {
		panic("exp.NewVar: cannot convert empty name into var")
	}
	return New(Var, "this", name)
}

// NewColumn mirrors exp.column(col, table, db, catalog): each part is a
// string, *Expression, or nil.
func NewColumn(col any, table, db, catalog any) *Expression {
	colExpr, _ := col.(*Expression)
	if colExpr == nil || !colExpr.Is(Star) {
		colExpr = ToIdentifierExpr(col, nil, true)
	}
	return New(Column,
		"this", colExpr,
		"table", ToIdentifierExpr(table, nil, true),
		"db", ToIdentifierExpr(db, nil, true),
		"catalog", ToIdentifierExpr(catalog, nil, true),
	)
}

// DotBuild mirrors Dot.build: folds expressions into a left-deep Dot chain.
func DotBuild(expressions ...*Expression) *Expression {
	if len(expressions) < 2 {
		panic("exp.DotBuild: requires >= 2 expressions")
	}
	this := expressions[0]
	for _, e := range expressions[1:] {
		this = New(Dot, "this", this, "expression", e)
	}
	return this
}

// NewCast builds Cast(this=..., to=...).
func NewCast(this *Expression, to *Expression) *Expression {
	return New(Cast, "this", this, "to", to)
}

// NewTrue / NewFalse / NewNull mirror exp.true/false/null builders.
func NewTrue() *Expression  { return New(Boolean, "this", true) }
func NewFalse() *Expression { return New(Boolean, "this", false) }
func NewNull() *Expression  { return New(Null) }

// FromArgList mirrors Func.from_arg_list: assigns positional args to the
// kind's declared arg names; a var-len last arg receives the remainder as a
// list.
func FromArgList(kind Kind, args []any) *Expression {
	types := argTypes[kind]
	var pairs []any

	if varLenArgKinds[kind] && len(types) > 0 {
		nonVarLen := len(types) - 1
		for i := 0; i < nonVarLen && i < len(args); i++ {
			pairs = append(pairs, types[i].Name, args[i])
		}
		rest := make([]any, 0)
		if len(args) > nonVarLen {
			for _, a := range args[nonVarLen:] {
				rest = append(rest, normalizeArg(a))
			}
		}
		pairs = append(pairs, types[len(types)-1].Name, rest)
	} else {
		for i, a := range args {
			if i >= len(types) {
				break
			}
			pairs = append(pairs, types[i].Name, a)
		}
	}
	return New(kind, pairs...)
}
