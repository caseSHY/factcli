// Package errs defines the stable error codes and the error type carrying them.
package errs

import (
	"errors"
	"fmt"
)

// Stable error codes. Every failure maps to exactly one of them.
const (
	EConfig    = "E_CONFIG"
	EArgs      = "E_ARGS"
	ENotFound  = "E_NOT_FOUND"
	EDuplicate = "E_DUPLICATE"
	EInUse     = "E_IN_USE"
	EFormat    = "E_FORMAT"
	EEnv       = "E_ENV"
	EIO        = "E_IO"
)

// Error is an error with a stable code.
type Error struct {
	Code string
	Msg  string
}

// Error implements the error interface.
func (e *Error) Error() string { return e.Msg }

// New builds an Error with a formatted message.
func New(code, format string, args ...any) *Error {
	return &Error{Code: code, Msg: fmt.Sprintf(format, args...)}
}

// CodeOf returns the stable code of err, defaulting to E_IO.
func CodeOf(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return EIO
}

// Blocked codes are the reasons a slot cannot be handled safely.
const (
	BlockMissing   = "missing"
	BlockAmbiguous = "ambiguous"
	BlockTampered  = "tampered"
	BlockProtected = "protected"
	BlockEncoding  = "encoding"
	BlockTooLarge  = "too_large"
)
