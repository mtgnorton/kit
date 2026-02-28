package apiresp

import (
	"context"
	"fmt"
	"sync/atomic"
)

type (
	// TraceIDFunc 用于获取上下文中的 TraceID
	TraceIDFunc func(ctx context.Context) string

	// LogFunc 用于记录系统级错误日志
	LogFunc func(ctx context.Context, err error)

	// TranslateFunc 用于翻译 i18n key
	// ctx: 请求上下文（可从中提取语言）
	// key: 翻译 key
	// args: 格式化参数
	// 返回翻译后的消息
	TranslateFunc func(ctx context.Context, key string, args ...any) string
)

// 使用 atomic.Value 确保并发安全
var (
	traceIDFetcher atomic.Value // TraceIDFunc
	errorLogger    atomic.Value // LogFunc
	translator     atomic.Value // TranslateFunc
)

func init() {
	// 初始化默认值
	traceIDFetcher.Store(TraceIDFunc(func(ctx context.Context) string { return "" }))
	errorLogger.Store(LogFunc(func(ctx context.Context, err error) {}))
	// 默认翻译器：直接格式化 key + args（无翻译）
	translator.Store(TranslateFunc(func(ctx context.Context, key string, args ...any) string {
		if len(args) == 0 {
			return key
		}
		return fmt.Sprintf(key, args...)
	}))
}

// SetTraceIDFetcher 设置如何获取 TraceID
func SetTraceIDFetcher(fn TraceIDFunc) {
	if fn != nil {
		traceIDFetcher.Store(fn)
	}
}

// SetErrorLogger 设置如何记录日志
func SetErrorLogger(fn LogFunc) {
	if fn != nil {
		errorLogger.Store(fn)
	}
}

// SetTranslator 设置翻译器
// 推荐传入 i18n.Store.T 方法
func SetTranslator(fn TranslateFunc) {
	if fn != nil {
		translator.Store(fn)
	}
}

// getTraceID 内部使用
func getTraceID(ctx context.Context) string {
	if fn, ok := traceIDFetcher.Load().(TraceIDFunc); ok && fn != nil {
		return fn(ctx)
	}
	return ""
}

// logError 内部使用
func logError(ctx context.Context, err error) {
	if fn, ok := errorLogger.Load().(LogFunc); ok && fn != nil {
		fn(ctx, err)
	}
}

// translate 内部使用
func translate(ctx context.Context, key string, args ...any) string {
	if fn, ok := translator.Load().(TranslateFunc); ok && fn != nil {
		return fn(ctx, key, args...)
	}
	// 兜底：直接格式化
	if len(args) == 0 {
		return key
	}
	return fmt.Sprintf(key, args...)
}
