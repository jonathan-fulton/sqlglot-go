// Port of Python sqlglot/optimizer/normalize.py: conversion of boolean
// connectors into conjunctive/disjunctive normal form.
package optimizer

import (
	"fmt"

	"github.com/jonathan-fulton/sqlglot-go/dialect"
	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// Normalize mirrors normalize.normalize(expression, dnf, max_distance):
// rewrite the AST into conjunctive normal form (or disjunctive when dnf is
// true), giving up (and returning the input unchanged) past maxDistance.
func Normalize(expression *exp.Expression, dnf bool, maxDistance int) *exp.Expression {
	simplifier := &Simplifier{flags: dialect.FlagsFor(""), annotateNewExpressions: false}

	var nodes []*exp.Expression
	expression.BFS(func(e *exp.Expression) bool {
		return e.Is(exp.Connector)
	}, func(node *exp.Expression) bool {
		nodes = append(nodes, node)
		return true
	})

	for _, node := range nodes {
		if !node.Is(exp.Connector) {
			continue
		}
		if Normalized(node, dnf) {
			continue
		}
		root := node == expression
		original := node.Copy()

		node.Transform(func(e *exp.Expression) *exp.Expression {
			return simplifier.rewriteBetween(e)
		}, false)
		distance := NormalizationDistance(node, dnf, float64(maxDistance))

		if distance > maxDistance {
			// Python logs and gives up on the whole expression.
			return expression
		}

		result, err := tryDistribute(node, dnf, float64(maxDistance), simplifier)
		if err != nil {
			node.Replace(original)
			if root {
				return original
			}
			return expression
		}

		node = node.Replace(result)
		if root {
			expression = node
		}
	}

	return expression
}

// tryDistribute runs while_changing(distributive_law) and converts the
// OptimizeError panic into an error, mirroring Python's try/except.
func tryDistribute(node *exp.Expression, dnf bool, maxDistance float64, simplifier *Simplifier) (result *exp.Expression, err error) {
	defer func() {
		if r := recover(); r != nil {
			if optimizeErr, ok := r.(*OptimizeError); ok {
				err = optimizeErr
				return
			}
			panic(r)
		}
	}()
	result = whileChanging(node, func(e *exp.Expression) *exp.Expression {
		return distributiveLaw(e, dnf, maxDistance, simplifier)
	})
	return result, nil
}

// Normalized mirrors normalize.normalized: whether the expression is already
// in conjunctive normal form (or disjunctive when dnf is true).
func Normalized(expression *exp.Expression, dnf bool) bool {
	ancestor, root := exp.Or, exp.And
	if dnf {
		ancestor, root = exp.And, exp.Or
	}
	normalized := true
	WalkInScope(expression, nil, func(connector *exp.Expression) bool {
		if connector.Is(root) && connector.FindAncestor(ancestor) != nil {
			normalized = false
			return false
		}
		return true
	})
	return normalized
}

// NormalizationDistance mirrors normalize.normalization_distance: the
// difference in the number of predicates between the expression and its
// normalized form. Pass math.Inf(1) as max for no early exit.
func NormalizationDistance(expression *exp.Expression, dnf bool, max float64) int {
	total := -(len(expression.FindAll(exp.Connector)) + 1)

	predicateLengths(expression, dnf, max, 0, func(length int) bool {
		total += length
		return float64(total) <= max
	})

	return total
}

// predicateLengths mirrors normalize._predicate_lengths: yields the lengths
// of the predicates when expanded to normalized form; returns false when the
// consumer stopped early.
func predicateLengths(expression *exp.Expression, dnf bool, max float64, depth int, yield func(int) bool) bool {
	if float64(depth) > max {
		return yield(depth)
	}

	expression = expression.Unnest()

	if !expression.Is(exp.Connector) {
		return yield(1)
	}

	depth++
	left, right := expression.This(), expression.Expr()

	crossKind := exp.Or
	if dnf {
		crossKind = exp.And
	}
	if expression.Is(crossKind) {
		return predicateLengths(left, dnf, max, depth, func(a int) bool {
			return predicateLengths(right, dnf, max, depth, func(b int) bool {
				return yield(a + b)
			})
		})
	}
	if !predicateLengths(left, dnf, max, depth, yield) {
		return false
	}
	return predicateLengths(right, dnf, max, depth, yield)
}

// distributiveLaw mirrors normalize.distributive_law:
// x OR (y AND z) -> (x OR y) AND (x OR z).
func distributiveLaw(expression *exp.Expression, dnf bool, maxDistance float64, simplifier *Simplifier) *exp.Expression {
	if Normalized(expression, dnf) {
		return expression
	}

	distance := NormalizationDistance(expression, dnf, maxDistance)

	if float64(distance) > maxDistance {
		panic(&OptimizeError{Message: fmt.Sprintf("Normalization distance %d exceeds max %v", distance, maxDistance)})
	}

	replaceChildren(expression, func(e *exp.Expression) *exp.Expression {
		return distributiveLaw(e, dnf, maxDistance, simplifier)
	})

	toKind, fromKind := exp.And, exp.Or
	if dnf {
		toKind, fromKind = exp.Or, exp.And
	}

	if expression.Is(fromKind) {
		a, b := unnestOperands(expression)

		fromFunc, toFunc := oAnd, oOr
		if fromKind == exp.Or {
			fromFunc, toFunc = oOr, oAnd
		}

		if simplifier == nil {
			simplifier = &Simplifier{flags: dialect.FlagsFor(""), annotateNewExpressions: false}
		}

		if a.Is(toKind) && b.Is(toKind) {
			if len(a.FindAll(exp.Connector)) > len(b.FindAll(exp.Connector)) {
				return distribute(a, b, fromFunc, toFunc, simplifier)
			}
			return distribute(b, a, fromFunc, toFunc, simplifier)
		}
		if a.Is(toKind) {
			return distribute(b, a, fromFunc, toFunc, simplifier)
		}
		if b.Is(toKind) {
			return distribute(a, b, fromFunc, toFunc, simplifier)
		}
	}

	return expression
}

// distribute mirrors normalize._distribute.
func distribute(
	a, b *exp.Expression,
	fromFunc, toFunc func(bool, ...*exp.Expression) *exp.Expression,
	simplifier *Simplifier,
) *exp.Expression {
	// When `a` and `b` are connectors of the SAME polarity, `b` is
	// distributed across `a`'s children so the existing cross-product
	// handling can simplify them.
	if a.Is(exp.Connector) && a.Kind() == b.Kind() {
		replaceChildren(a, func(c *exp.Expression) *exp.Expression {
			return toFunc(false,
				simplifier.uniqSort(flatten(fromFunc(true, c, b.This())), true),
				simplifier.uniqSort(flatten(fromFunc(true, c, b.Expr())), true),
			)
		})
		return a
	}

	// Otherwise apply the textbook rule
	// a OR (b.left AND b.right) -> (a OR b.left) AND (a OR b.right).
	return toFunc(false,
		simplifier.uniqSort(flatten(fromFunc(true, a, b.This())), true),
		simplifier.uniqSort(flatten(fromFunc(true, a, b.Expr())), true),
	)
}
