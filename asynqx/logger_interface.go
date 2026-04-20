package asynqx

import (
	"context"

	"gitlab.fx696.com/trade/kit/loglevel"
)

// 日志消息常量
const (
	MsgTaskEnqueued          = "asynq task enqueued"
	MsgTaskEnqueueFailed     = "asynq task enqueue failed"
	MsgTaskProcessed         = "asynq task processed"
	MsgTaskProcessFailed     = "asynq task process failed"
	MsgTaskLifecycleHookOK   = "asynq task lifecycle hook completed"
	MsgTaskLifecycleHookFail = "asynq task lifecycle hook failed"
	MsgServerStarted         = "asynq server started"
	MsgServerStartFailed     = "asynq server start failed"
	MsgServerStopped         = "asynq server stopped"
)

// LogFields 结构化日志字段
type LogFields struct {
	Component   string // client/server
	Operation   string // enqueue/process/start/stop
	TaskType    string // 任务类型
	Queue       string // 队列名
	TaskID      string // 任务 ID（可选）
	State       string // 状态（可选）
	Duration    int64  // 耗时（毫秒，可选）
	PayloadSize int    // payload 字节数（可选）
	RetryCount  int    // 当前重试次数（可选）
	MaxRetry    int    // 最大重试次数（可选）
	Error       string // 错误信息（可选）
	TraceID     string // Trace ID (可选，可能为空)
	SpanID      string // Span ID (可选，可能为空)
	Caller      string // 业务调用位置（可选）
}

// ContextLogger 是 asynqx 唯一需要的日志接口
// 实现者可适配到任意日志库（slog/logx/zap/zerolog 等）
type ContextLogger interface {
	Log(ctx context.Context, level loglevel.Level, msg string, fields LogFields)
}

// NoopLogger 默认空日志实现
type NoopLogger struct{}

func (NoopLogger) Log(ctx context.Context, level loglevel.Level, msg string, fields LogFields) {
}
