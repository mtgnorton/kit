package asynqx

import (
	"context"
	"strings"
	"time"
)

// TaskState 表示任务在业务侧持久化表中的状态。
type TaskState string

const (
	// TaskStateCreated 初始状态，由调用方在主业务事务内创建。
	TaskStateCreated TaskState = "CREATED"
	// TaskStateQueued 表示任务已成功入队。
	TaskStateQueued TaskState = "QUEUED"
	// TaskStateRunning 表示任务已进入消费生命周期（含重试等待阶段）。
	TaskStateRunning TaskState = "RUNNING"
	// TaskStateSuccess 表示任务最终成功。
	TaskStateSuccess TaskState = "SUCCESS"
	// TaskStateFailed 表示任务最终失败。
	TaskStateFailed TaskState = "FAILED"
)

// TaskRef 用于将 asynq 任务与调用方的业务任务记录关联。
//
// 推荐做法：调用方在业务事务内先插入 CREATED 记录，提交后再投递异步任务。
// 若投递失败，可由定时任务扫描超时 CREATED 记录进行补投递（Outbox 风格）。
type TaskRef struct {
	// BizID 为业务侧任务记录唯一标识（建议唯一索引）。
	BizID string
}

// MarkQueuedInput 表示将任务状态推进为 QUEUED 的输入。
type MarkQueuedInput struct {
	Ref      TaskRef
	TaskID   string
	TaskType string
	Queue    string
	QueuedAt time.Time
}

// MarkRunningInput 表示将任务状态推进为 RUNNING 的输入。
type MarkRunningInput struct {
	TaskID    string
	RunningAt time.Time
}

// MarkSuccessInput 表示将任务状态推进为 SUCCESS 的输入。
type MarkSuccessInput struct {
	TaskID     string
	FinishedAt time.Time
}

// MarkFailedInput 表示将任务状态推进为 FAILED 的输入。
type MarkFailedInput struct {
	TaskID     string
	LastError  string
	FinishedAt time.Time
}

// TaskStateStore 定义任务状态持久化接口。
//
// 语义约束：
// 1) CREATED 由调用方事务内写入，不由 asynqx 自动创建。
// 2) 中间重试失败不回写 QUEUED，状态保持 RUNNING。
// 3) 仅在最终结果时写 SUCCESS/FAILED。
type TaskStateStore interface {
	MarkQueued(ctx context.Context, in MarkQueuedInput) error
	MarkRunning(ctx context.Context, in MarkRunningInput) error
	MarkSuccess(ctx context.Context, in MarkSuccessInput) error
	MarkFailed(ctx context.Context, in MarkFailedInput) error
}

type taskRefContextKey struct{}

// WithTaskRef 在 context 中注入业务任务关联信息。
func WithTaskRef(ctx context.Context, ref TaskRef) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	ref.BizID = strings.TrimSpace(ref.BizID)
	if ref.BizID == "" {
		return ctx
	}
	return context.WithValue(ctx, taskRefContextKey{}, ref)
}

// TaskRefFromContext 从 context 中提取业务任务关联信息。
func TaskRefFromContext(ctx context.Context) (TaskRef, bool) {
	if ctx == nil {
		return TaskRef{}, false
	}
	ref, ok := ctx.Value(taskRefContextKey{}).(TaskRef)
	if !ok {
		return TaskRef{}, false
	}
	ref.BizID = strings.TrimSpace(ref.BizID)
	if ref.BizID == "" {
		return TaskRef{}, false
	}
	return ref, true
}
