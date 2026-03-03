package apiresp

import (
	"fmt"
	"reflect"

	"gitlab.fx696.com/trade/kit/apperr"
)

// messageCarrier carries API-facing message metadata in apiresp layer.
type messageCarrier interface {
	GetMessageKey() string
	GetMessageArgs() []any
}

// messageError binds message metadata to an error.
type messageError struct {
	base error
	key  string
	args []any
}

func (e *messageError) Error() string {
	if e == nil || isNilError(e.base) {
		return ""
	}
	if e.base != nil {
		return e.base.Error()
	}
	return ""
}

func (e *messageError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.base
}

func (e *messageError) GetMessageKey() string {
	if e == nil {
		return ""
	}
	return e.key
}

func (e *messageError) GetMessageArgs() []any {
	if e == nil || len(e.args) == 0 {
		return nil
	}
	copied := make([]any, len(e.args))
	copy(copied, e.args)
	return copied
}

// Format preserves formatting behavior of the wrapped error, especially %+v.
func (e *messageError) Format(s fmt.State, verb rune) {
	if e == nil || isNilError(e.base) {
		fmt.Fprint(s, "")
		return
	}
	if formatter, ok := e.base.(fmt.Formatter); ok {
		formatter.Format(s, verb)
		return
	}
	switch verb {
	case 'q':
		fmt.Fprintf(s, "%q", e.base.Error())
	default:
		fmt.Fprint(s, e.base.Error())
	}
}

// WithMessage binds response message metadata to an existing error.
func WithMessage(err error, key string, args ...any) error {
	if isNilError(err) {
		return nil
	}
	return &messageError{base: err, key: key, args: cloneArgs(args)}
}

// IsSystemError reports whether err is a system-level error (HTTP 5xx).
// Non-coded errors (without apperr.Code) are also treated as system errors,
// consistent with Result() which maps them to the unknown/500 path.
func IsSystemError(err error) bool {
	if err == nil {
		return false
	}
	code, ok := apperr.CodeOf(err)
	if !ok {
		return true // 无 code 的错误视为系统错误
	}
	status := StatusFromCode(code, 500)
	return status >= 500
}

// IsBusinessError reports whether err is a business-level error (HTTP 4xx).
// Returns false for nil and non-coded errors.
func IsBusinessError(err error) bool {
	code, ok := apperr.CodeOf(err)
	if !ok {
		return false
	}
	status := StatusFromCode(code, 500)
	return status < 500
}

func cloneArgs(args []any) []any {
	if len(args) == 0 {
		return nil
	}
	copied := make([]any, len(args))
	copy(copied, args)
	return copied
}

func isNilError(err error) bool {
	if err == nil {
		return true
	}
	v := reflect.ValueOf(err)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	default:
		return false
	}
}
