package asynqx

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gitlab.fx696.com/trade/kit/loglevel"
)

// TaskLifecycle 表示 asynqx 暴露出来的任务生命周期事件。
type TaskLifecycle string

const (
	TaskLifecycleEnqueued  TaskLifecycle = "ENQUEUED"
	TaskLifecycleStarted   TaskLifecycle = "STARTED"
	TaskLifecycleSucceeded TaskLifecycle = "SUCCEEDED"
	TaskLifecycleFailed    TaskLifecycle = "FAILED"
)

type TaskEnqueuedEvent struct {
	TaskID     string
	TaskType   string
	Queue      string
	EnqueuedAt time.Time
	TaskRef    *TaskRef
}

type TaskStartedEvent struct {
	TaskID    string
	TaskType  string
	Queue     string
	StartedAt time.Time
	TaskRef   *TaskRef
}

type TaskSucceededEvent struct {
	TaskID     string
	TaskType   string
	Queue      string
	FinishedAt time.Time
	RetryCount int
	MaxRetry   int
	TaskRef    *TaskRef
}

type TaskFailedEvent struct {
	TaskID     string
	TaskType   string
	Queue      string
	FinishedAt time.Time
	RetryCount int
	MaxRetry   int
	TaskRef    *TaskRef
	Err        error
}

// TaskLifecycleHook 用于监听 asynqx 生命周期事件。
//
// 约束：
// 1) hook 仅用于旁路通知，不是核心状态真源。
// 2) hook 一律 best-effort，返回错误只记日志，不影响主流程。
// 3) Started 只在首次进入处理流程时触发一次，不会在中间重试阶段重复触发。
type TaskLifecycleHook interface {
	OnEnqueued(ctx context.Context, event TaskEnqueuedEvent) error
	OnStarted(ctx context.Context, event TaskStartedEvent) error
	OnSucceeded(ctx context.Context, event TaskSucceededEvent) error
	OnFailed(ctx context.Context, event TaskFailedEvent) error
}

// TaskLifecycleHookFuncs 用函数快速拼一个 hook。
type TaskLifecycleHookFuncs struct {
	OnEnqueuedFunc  func(ctx context.Context, event TaskEnqueuedEvent) error
	OnStartedFunc   func(ctx context.Context, event TaskStartedEvent) error
	OnSucceededFunc func(ctx context.Context, event TaskSucceededEvent) error
	OnFailedFunc    func(ctx context.Context, event TaskFailedEvent) error
}

func (f TaskLifecycleHookFuncs) OnEnqueued(ctx context.Context, event TaskEnqueuedEvent) error {
	if f.OnEnqueuedFunc == nil {
		return nil
	}
	return f.OnEnqueuedFunc(ctx, event)
}

func (f TaskLifecycleHookFuncs) OnStarted(ctx context.Context, event TaskStartedEvent) error {
	if f.OnStartedFunc == nil {
		return nil
	}
	return f.OnStartedFunc(ctx, event)
}

func (f TaskLifecycleHookFuncs) OnSucceeded(ctx context.Context, event TaskSucceededEvent) error {
	if f.OnSucceededFunc == nil {
		return nil
	}
	return f.OnSucceededFunc(ctx, event)
}

func (f TaskLifecycleHookFuncs) OnFailed(ctx context.Context, event TaskFailedEvent) error {
	if f.OnFailedFunc == nil {
		return nil
	}
	return f.OnFailedFunc(ctx, event)
}

func normalizeTaskLifecycleHooks(hooks []TaskLifecycleHook) []TaskLifecycleHook {
	if len(hooks) == 0 {
		return nil
	}
	normalized := make([]TaskLifecycleHook, 0, len(hooks))
	for _, hook := range hooks {
		if hook == nil {
			continue
		}
		normalized = append(normalized, hook)
	}
	if len(normalized) == 0 {
		return nil
	}
	return normalized
}

func taskRefPointerFromContext(ctx context.Context, lookup func(context.Context) (TaskRef, bool)) *TaskRef {
	if lookup == nil {
		lookup = TaskRefFromContext
	}
	ref, ok := lookup(ctx)
	if !ok {
		return nil
	}
	return &TaskRef{BizID: ref.BizID}
}

func logTaskLifecycleHookResult(
	ctx context.Context,
	logger ContextLogger,
	caller string,
	loggerCaller bool,
	fields LogFields,
	hook TaskLifecycleHook,
	err error,
) {
	if err != nil {
		fields.Error = formatTaskLifecycleHookError(hook, err)
		logger.Log(ctx, loglevel.Error, MsgTaskLifecycleHookFail, withRuntimeFields(ctx, fields, caller, loggerCaller))
		return
	}
	logger.Log(ctx, loglevel.Debug, MsgTaskLifecycleHookOK, withRuntimeFields(ctx, fields, caller, loggerCaller))
}

func formatTaskLifecycleHookError(hook TaskLifecycleHook, err error) string {
	if err == nil {
		return ""
	}
	hookName := strings.TrimSpace(fmt.Sprintf("%T", hook))
	if hookName == "" {
		return err.Error()
	}
	return hookName + ": " + err.Error()
}
