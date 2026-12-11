// Package locate resolves targets to byte ranges. It locates; it never parses
// a document into an AST and never writes.
package locate

import (
	"fmt"

	"facts/internal/errs"
	"facts/internal/model"
)

// Locator returns the byte ranges of a target's value inside content.
type Locator interface {
	Locate(content []byte, target model.Target) ([]model.Span, error)
}

// Blocked codes produced by locators.
const (
	CodeMissing   = "missing"
	CodeAmbiguous = "ambiguous"
)

// Error is a locating failure that maps to a blocked code.
type Error struct {
	Code string
	Msg  string
}

// Error implements the error interface.
func (e *Error) Error() string { return e.Msg }

func missingMsg(format string, args ...any) *Error {
	return &Error{Code: CodeMissing, Msg: fmt.Sprintf(format, args...)}
}

func ambiguousMsg(format string, args ...any) *Error {
	return &Error{Code: CodeAmbiguous, Msg: fmt.Sprintf(format, args...)}
}

// Locate dispatches to the locator selected by target.Format.
func Locate(content []byte, target model.Target) ([]model.Span, error) {
	switch target.Format {
	case model.FormatJSON, model.FormatJSON5:
		return jsonLocator{}.Locate(content, target)
	case model.FormatMarker:
		return markerLocator{}.Locate(content, target)
	case model.FormatPattern:
		return patternLocator{}.Locate(content, target)
	default:
		return nil, errs.New(errs.EFormat, "format %q is not supported", target.Format)
	}
}
