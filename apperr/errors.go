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
// 它有意设计为只携带错误码（code）、错误原因（cause）和消息参数（args）。
type Error struct {
	code  Code
	cause error
	// args 携带面向用户消息的动态参数，由上层（如 apiresp）的翻译模板消费。
	// 例如 apperr.New(CodeInvalidParam, "age") 对应模板 "参数 %s 不合法"。
	// 参数的数量和类型需与对应 MessageKey 的模板占位符保持一致。
	args []any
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

// GetArgs 返回消息参数的防御性拷贝，外部修改不会影响内部状态。
func (e *Error) GetArgs() []any {
	if e == nil || len(e.args) == 0 {
		return nil
	}
	copied := make([]any, len(e.args))
	copy(copied, e.args)
	return copied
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
// args 为可选的消息模板参数，会在上层渲染响应时传递给翻译函数。
func New(code Code, args ...any) *Error {
	return &Error{code: code, args: cloneArgs(args)}
}

// Wrap 使用带有错误码的领域错误包裹一个底层的错误原因（cause）。
// args 为可选的消息模板参数，语义与 [New] 一致。
func Wrap(code Code, cause error, args ...any) *Error {
	return &Error{code: code, cause: cause, args: cloneArgs(args)}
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

// ArgsOf 从 err 中提取消息模板参数。若 err 不含 [Error] 或参数为空则返回 nil。
// 返回值是防御性拷贝，可安全修改。
func ArgsOf(err error) []any {
	e, ok := As(err)
	if !ok {
		return nil
	}
	return e.GetArgs()
}

// MustCodeOf 提取错误码，如果 err 不包含错误码则返回提供的 fallback。
func MustCodeOf(err error, fallback Code) Code {
	code, ok := CodeOf(err)
	if !ok {
		return fallback
	}
	return code
}

func cloneArgs(args []any) []any {
	if len(args) == 0 {
		return nil
	}
	copied := make([]any, len(args))
	copy(copied, args)
	return copied
}
