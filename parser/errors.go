package parser

import "fmt"

// ErrorLevel mirrors Python sqlglot.errors.ErrorLevel.
type ErrorLevel int

const (
	// ErrorLevelImmediate raises on the first error (Python IMMEDIATE).
	ErrorLevelImmediate ErrorLevel = iota
	// ErrorLevelIgnore swallows errors entirely.
	ErrorLevelIgnore
	// ErrorLevelWarn logs all errors.
	ErrorLevelWarn
	// ErrorLevelRaise collects errors and raises at the end.
	ErrorLevelRaise
)

// ParseError mirrors Python sqlglot.errors.ParseError.
type ParseError struct {
	Message     string
	Description string
	Line        int
	Col         int
}

func (e *ParseError) Error() string { return e.Message }

// raiseParseError panics with a ParseError; the panic is recovered at the
// Parse entry points and in tryParse, mirroring Python's exception flow.
func raiseParseError(e *ParseError) {
	panic(e)
}

func newParseError(format string, args ...any) *ParseError {
	return &ParseError{Message: fmt.Sprintf(format, args...)}
}
