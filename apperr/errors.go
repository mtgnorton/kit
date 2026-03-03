package apperr

import (
	"errors"
	"fmt"
)

// Code 是强类型的错误码。6位错误码的前3位数字
// 对应于 HTTP 状态码（例如 400001 -> 400, 500001 -> 500）。
type Code int

// Int 返回底层的 int 值。
func (c Code) Int() int { return int(c) }

// Error 是领域/应用级别的错误模型。
// 它有意设计为只携带错误码（code）和错误原因（cause）。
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

// Format 实现了 fmt.Formatter，以便 %+v 能将格式化传播给 cause，
// 从而保留像 cockroachdb/errors 这类库生成的堆栈跟踪。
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

// New 创建一个带错误码的领域错误。
func New(code Code) *Error {
	return &Error{code: code}
}

// Wrap 使用带有错误码的领域错误包裹一个底层的错误原因（cause）。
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

// CodeOf 从 err 中提取错误码（如果它包含错误码）。
func CodeOf(err error) (Code, bool) {
	e, ok := As(err)
	if !ok {
		return 0, false
	}
	return e.GetCode(), true
}

// MustCodeOf 提取错误码，如果 err 不包含错误码则返回提供的 fallback。
func MustCodeOf(err error, fallback Code) Code {
	code, ok := CodeOf(err)
	if !ok {
		return fallback
	}
	return code
}
