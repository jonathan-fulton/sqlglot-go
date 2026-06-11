// Package sqlglot is a Go port of the Python sqlglot SQL parser, transpiler,
// and optimizer.
package sqlglot

import "errors"

// ErrNotImplemented is returned by API surface that has not been ported yet.
var ErrNotImplemented = errors.New("sqlglot: not implemented")
