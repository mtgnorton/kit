package asynqx

import (
	"context"
	"time"
)

const (
	// OperationEnqueue 表示生产者入队动作
	OperationEnqueue = "enqueue"
	// OperationProcess 表示消费者处理动作
	OperationProcess = "process"
)

// MetricsFunc 记录 asynq 关键路径指标
// operation: enqueue/process
// taskType: 任务类型
// queue: 队列名
// duration: 动作耗时
// err: 错误（成功时为 nil）
type MetricsFunc func(ctx context.Context, operation string, taskType string, queue string, duration time.Duration, err error)
