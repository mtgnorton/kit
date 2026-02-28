// Package apiresp 提供统一的 API 响应结构和错误处理机制。
//
// # 错误处理最佳实践
//
// ## 核心原则
//
//   - 系统错误（DB/网络/第三方）应该被记录日志
//   - 业务错误（用户输入/权限/业务规则）不应该污染日志
//
// ## API 选择指南
//
//   - NewErr / NewErrf: 创建纯业务错误，不会记录日志
//   - WrapErr / WrapErrf: 包装系统错误为业务错误，会记录日志
//
// ## 推荐用法
//
//	| 场景               | 使用方式                                    | 记录日志 |
//	|--------------------|---------------------------------------------|----------|
//	| 用户输入校验失败   | NewErr(40001, "error.invalid_param")        | ❌       |
//	| 业务规则校验失败   | NewErr(40002, "error.balance_insufficient") | ❌       |
//	| DB 查询失败        | WrapErr(50001, "error.db_error", dbErr)     | ✅       |
//	| Redis 超时         | WrapErr(50002, "error.cache_error", err)    | ✅       |
//	| 外部 API 调用失败  | WrapErr(50003, "error.external_api", err)   | ✅       |
//
// ## 分层处理原则
//
// 只在「系统错误 → 业务错误」的边界 Wrap 一次，中间层直接透传：
//
//	// f3: 最底层，接触系统错误
//	func f3() error {
//	    if err := db.Query(...); err != nil {
//	        return apiresp.WrapErr(50001, "error.db_query", err) // ✅ 这里 Wrap
//	    }
//	    return nil
//	}
//
//	// f2: 中间层 - 直接透传
//	func f2() error {
//	    if err := f3(); err != nil {
//	        return err // ✅ 直接透传，不要再 Wrap
//	    }
//	    return nil
//	}
//
//	// 如需添加上下文，使用 errors.Wrap（不是 apiresp.WrapErr）:
//	func f2() error {
//	    if err := f3(); err != nil {
//	        return errors.Wrap(err, "f2: processing request") // ✅ 添加上下文
//	    }
//	    return nil
//	}
package apiresp

import "fmt"

// APIError 定义业务错误接口
type APIError interface {
	error
	GetCode() int
	GetKey() string // 翻译 key（也可作为默认消息）
	GetArgs() []any // 格式化参数
	Unwrap() error  // 支持错误链
}

// defaultError 默认实现
type defaultError struct {
	Code  int
	Key   string // i18n key 或固定消息
	Args  []any  // 格式化参数（延迟格式化）
	cause error  // 包装的原始错误
}

func (e *defaultError) Error() string {
	msg := e.formatMsg()
	if e.cause != nil {
		return fmt.Sprintf("code: %d, msg: %s, cause: %v", e.Code, msg, e.cause)
	}
	return fmt.Sprintf("code: %d, msg: %s", e.Code, msg)
}

func (e *defaultError) GetCode() int {
	return e.Code
}

func (e *defaultError) GetKey() string {
	return e.Key
}

func (e *defaultError) GetArgs() []any {
	return e.Args
}

// Unwrap 返回包装的原始错误，支持 errors.Is 和 errors.As
func (e *defaultError) Unwrap() error {
	return e.cause
}

// formatMsg 内部方法，格式化 key + args
func (e *defaultError) formatMsg() string {
	if len(e.Args) == 0 {
		return e.Key
	}
	return fmt.Sprintf(e.Key, e.Args...)
}

// NewErr 创建纯业务错误。
//
// 适用于：用户输入校验失败、业务规则校验失败等场景。
// 这类错误不会触发日志记录。
//
// 参数：
//   - code: 业务错误码
//   - key: i18n 翻译 key 或固定错误消息
//
// 示例：
//
//	var ErrUserNotFound = apiresp.NewErr(40004, "error.user_not_found")
func NewErr(code int, key string) APIError {
	return &defaultError{
		Code: code,
		Key:  key,
	}
}

// NewErrf 创建纯业务错误（带格式化参数）。
//
// 适用于：需要动态消息的业务错误。
// 这类错误不会触发日志记录。
//
// 参数：
//   - code: 业务错误码
//   - key: i18n 翻译 key（如 "error.balance_insufficient"）
//   - args: 格式化参数（延迟到翻译时格式化）
//
// 示例：
//
//	err := apiresp.NewErrf(40005, "error.balance_insufficient", 99.99)
//	// 翻译后: "余额不足，需要 99.99 元"
func NewErrf(code int, key string, args ...any) APIError {
	return &defaultError{
		Code: code,
		Key:  key,
		Args: args,
	}
}

// WrapErr 将系统错误包装为业务错误。
//
// 适用于：DB 错误、网络错误、第三方 API 错误等系统级错误。
// 这类错误会触发日志记录，保留完整错误链和堆栈信息。
//
// 参数：
//   - code: 业务错误码
//   - key: i18n 翻译 key
//   - cause: 被包装的原始错误
//
// 示例：
//
//	if err := db.Query(...); err != nil {
//	    return apiresp.WrapErr(50001, "error.db_query", err)
//	}
//
// 透传场景：如果中间层需要添加上下文信息但不改变错误码，
// 请使用 errors.Wrap（如 cockroachdb/errors）而不是再次调用 apiresp.WrapErr：
//
//	func f2() error {
//	    if err := f3(); err != nil {
//	        // ✅ 正确：添加上下文，errors.As 仍能找到原始 APIError
//	        return errors.Wrap(err, "f2: processing user request")
//
//	        // ❌ 错误：不要再次包装为 APIError，会丢失原始错误码
//	        // return apiresp.WrapErr(50002, "error.xxx", err)
//	    }
//	    return nil
//	}
func WrapErr(code int, key string, cause error) APIError {
	return &defaultError{
		Code:  code,
		Key:   key,
		cause: cause,
	}
}

// WrapErrf 将系统错误包装为业务错误（带格式化参数）。
//
// 参数：
//   - code: 业务错误码
//   - key: i18n 翻译 key
//   - cause: 被包装的原始错误
//   - args: 格式化参数
func WrapErrf(code int, key string, cause error, args ...any) APIError {
	return &defaultError{
		Code:  code,
		Key:   key,
		Args:  args,
		cause: cause,
	}
}
