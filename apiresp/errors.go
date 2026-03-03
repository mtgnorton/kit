package apiresp

import (
	"fmt"
	"reflect"

	"gitlab.fx696.com/trade/kit/apperr"
)

// messageCarrier 在 apiresp 层承载面向 API 的消息元数据。
type messageCarrier interface {
	GetMessageKey() string
	GetMessageArgs() []any
}

// messageError 将消息元数据绑定到一个错误上。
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

// Format 保留了所包装错误的格式化行为，特别是 %+v。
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

// WithMessage 将响应消息元数据绑定到一个现存的错误上。
func WithMessage(err error, key string, args ...any) error {
	if isNilError(err) {
		return nil
	}
	return &messageError{base: err, key: key, args: cloneArgs(args)}
}

// IsSystemError 报告 err 是否为系统级错误 (HTTP 5xx)。
// 没有错误码 (没有 apperr.Code) 的错误也会被视为系统级错误，
// 这与 Result() 中把它们映射为 unknown/500 的逻辑是一致的。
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

// IsBusinessError 报告 err 是否为业务级错误 (HTTP 4xx)。
// 如果 err 为 nil 或是不含错误码的普通错误，均返回 false。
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
