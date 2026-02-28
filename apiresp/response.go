package apiresp

import (
	"context"
	"errors"
	"net/http"
)

// Response 标准响应结构 (使用泛型)
type Response[T any] struct {
	Code    int    `json:"code"`
	Msg     string `json:"msg"`
	Data    T      `json:"data,omitempty"`
	TraceID string `json:"trace_id,omitempty"`
}

// Result 返回结构体，适用于 Gin/Echo/Fiber 等框架直接返回 JSON
// 返回值: (HTTP状态码, 响应Body结构体)
func Result[T any](ctx context.Context, data T, err error) (int, *Response[T]) {
	traceID := getTraceID(ctx)

	// Case 1: 成功
	if err == nil {
		return http.StatusOK, &Response[T]{
			Code:    0,
			Msg:     "success",
			Data:    data,
			TraceID: traceID,
		}
	}

	// Case 2: 失败
	var (
		code = 50000 // 默认系统错误码
		msg  = "server internal error"
	)

	// 使用 errors.As 进行类型断言，支持 wrapped error
	var apiErr APIError
	if errors.As(err, &apiErr) {
		code = apiErr.GetCode()
		// 使用翻译器翻译 key + args
		msg = translate(ctx, apiErr.GetKey(), apiErr.GetArgs()...)
		// 如果 APIError 包含底层错误（cause），也记录日志以便排查
		if cause := apiErr.Unwrap(); cause != nil {
			logError(ctx, err) // 传完整的 err，包含业务信息和底层堆栈
		}
	} else {
		// 非业务错误（系统Crash/DB错误）记录日志
		logError(ctx, err)
	}

	// 失败时 Data 通常为零值
	var zero T
	return http.StatusOK, &Response[T]{
		Code:    code,
		Msg:     msg,
		Data:    zero,
		TraceID: traceID,
	}
}
