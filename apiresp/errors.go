package apiresp

import (
	"gitlab.fx696.com/trade/kit/apperr"
)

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
