package asynqx

import (
	"context"
	"strings"
)

// TaskRef 用于将 asynq 任务与调用方的业务记录关联。
type TaskRef struct {
	// BizID 为业务侧任务记录唯一标识（建议唯一索引）。
	BizID string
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
