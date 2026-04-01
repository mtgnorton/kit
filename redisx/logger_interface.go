package redisx

import (
	"context"

	"gitlab.fx696.com/trade/kit/loglevel"
)

// 日志消息常量
const (
	MsgRedisExecuted = "redis executed"
	MsgSlowRedis     = "slow redis command"
	MsgRedisFailed   = "redis command failed"
)

// LogFields 结构化日志字段
type LogFields struct {
	Command  string // 执行的命令
	Duration int64  // 执行时长 (毫秒)
	Error    string // 错误信息 (可选，可能为空)
	TraceID  string // Trace ID (可选，可能为空)
	SpanID   string // Span ID (可选，可能为空)
	Caller   string // 业务调用位置（可选）
}

// ContextLogger 是 redisx 唯一需要的日志接口
// 实现者可以将其适配到任何日志库 (logx, slog, zap, zerolog 等)
type ContextLogger interface {
	// Log 统一处理日志
	// level: 日志级别
	// msg: 消息主体 (不带格式化参数)
	// fields: 结构化字段
	Log(ctx context.Context, level loglevel.Level, msg string, fields LogFields)
}

// NoopLogger 默认的空日志实现，防止未注入时 panic
type NoopLogger struct{}

func (n NoopLogger) Log(ctx context.Context, level loglevel.Level, msg string, fields LogFields) {
}
