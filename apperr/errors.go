package apperr

import (
	"errors"
	"fmt"
)

// Code is a typed error code. The first 3 digits of a 6-digit code
// correspond to the HTTP status (e.g. 400001 -> 400, 500001 -> 500).
type Code int

// Int returns the underlying int value.
func (c Code) Int() int { return int(c) }

// Error is the domain/application error model.
// It intentionally carries only code and cause.
type Error struct {
	code  Code
	cause error
}

func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.cause != nil {
		return fmt.Sprintf("code:%d cause:%v", e.code, e.cause)
	}
	return fmt.Sprintf("code:%d", e.code)
}

// Format implements fmt.Formatter so that %+v propagates to the cause,
// preserving stack traces from libraries like cockroachdb/errors.
func (e *Error) Format(s fmt.State, verb rune) {
	if e == nil {
		fmt.Fprint(s, "<nil>")
		return
	}
	switch verb {
	case 'v':
		if s.Flag('+') {
			fmt.Fprintf(s, "code:%d", e.code)
			if e.cause != nil {
				fmt.Fprintf(s, " cause:%+v", e.cause)
			}
			return
		}
		fallthrough
	default:
		fmt.Fprint(s, e.Error())
	}
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

func (e *Error) GetCode() Code {
	if e == nil {
		return 0
	}
	return e.code
}

func (e *Error) Is(target error) bool {
	if e == nil {
		return false
	}
	var t *Error
	if errors.As(target, &t) && t != nil {
		return e.code == t.code
	}
	return false
}

// New creates a coded domain error.
func New(code Code) *Error {
	return &Error{code: code}
}

// Wrap wraps a low-level cause with a coded domain error.
func Wrap(code Code, cause error) *Error {
	return &Error{code: code, cause: cause}
}

func As(err error) (*Error, bool) {
	var target *Error
	if errors.As(err, &target) && target != nil {
		return target, true
	}
	return nil, false
}

// CodeOf extracts the error code from err, if it carries one.
func CodeOf(err error) (Code, bool) {
	e, ok := As(err)
	if !ok {
		return 0, false
	}
	return e.GetCode(), true
}

// MustCodeOf extracts the error code, returning fallback if err has no code.
func MustCodeOf(err error, fallback Code) Code {
	code, ok := CodeOf(err)
	if !ok {
		return fallback
	}
	return code
}
