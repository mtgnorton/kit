package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/hibiken/asynq"
	"gitlab.fx696.com/trade/kit/asynqx"
	"gitlab.fx696.com/trade/kit/asynqx/promasynqx"
	"gitlab.fx696.com/trade/kit/lifecycle"
	"gitlab.fx696.com/trade/kit/loglevel"
)

const (
	taskOrderCreate   = "order:create"
	taskOrderReminder = "order:reminder"
	taskOrderSync     = "order:sync"
)

type createOrderPayload struct {
	OrderID        int64 `json:"order_id"`
	AmountCents    int64 `json:"amount_cents"`
	ForceRetryOnce bool  `json:"force_retry_once"`
}

type reminderPayload struct {
	OrderID int64  `json:"order_id"`
	Message string `json:"message"`
}

type syncPayload struct {
	Source string `json:"source"`
}

// SlogAdapter 使用 slog 实现 asynqx.ContextLogger 接口
type SlogAdapter struct {
	logger *slog.Logger
}

func NewSlogAdapter() *SlogAdapter {
	handler := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelDebug,
	})
	return &SlogAdapter{logger: slog.New(handler)}
}

func (s *SlogAdapter) Log(ctx context.Context, level loglevel.Level, msg string, fields asynqx.LogFields) {
	attrs := []any{
		"component", fields.Component,
		"operation", fields.Operation,
		"task_type", fields.TaskType,
		"queue", fields.Queue,
		"task_id", fields.TaskID,
		"duration_ms", fields.Duration,
		"payload_size", fields.PayloadSize,
		"retry_count", fields.RetryCount,
		"max_retry", fields.MaxRetry,
		"error", fields.Error,
	}

	switch level {
	case loglevel.Debug:
		s.logger.DebugContext(ctx, msg, attrs...)
	case loglevel.Info:
		s.logger.InfoContext(ctx, msg, attrs...)
	case loglevel.Warn:
		s.logger.WarnContext(ctx, msg, attrs...)
	default:
		s.logger.ErrorContext(ctx, msg, attrs...)
	}
}

func main() {
	adapter := NewSlogAdapter()
	redisOpt := asynq.RedisClientOpt{Addr: "127.0.0.1:6379"}
	metrics := promasynqx.DefaultMetrics(promasynqx.WithNamespace("demo"))

	// 1) Worker: 体现 asynq 的 ServeMux/Middleware/ErrorHandler/Retry 配置能力
	mux := buildServeMux(adapter.logger)
	worker, err := asynqx.NewServer(
		asynqx.WithServerName("order-worker"),
		asynqx.WithServerRedisConnOpt(redisOpt),
		asynqx.WithServerConfig(asynq.Config{
			Concurrency: 10,
			Queues: map[string]int{
				"critical": 6,
				"default":  3,
				"low":      1,
			},
			StrictPriority: false,
			RetryDelayFunc: func(n int, e error, t *asynq.Task) time.Duration {
				// 示例：自定义线性退避（默认是指数退避）
				return time.Duration(n) * 5 * time.Second
			},
			IsFailure: func(err error) bool {
				// SkipRetry/RevokeTask 不计失败率
				if err == nil || errors.Is(err, asynq.SkipRetry) || errors.Is(err, asynq.RevokeTask) {
					return false
				}
				return true
			},
			ErrorHandler: asynq.ErrorHandlerFunc(func(ctx context.Context, task *asynq.Task, err error) {
				retried, _ := asynq.GetRetryCount(ctx)
				maxRetry, _ := asynq.GetMaxRetry(ctx)
				queue, _ := asynq.GetQueueName(ctx)
				taskID, _ := asynq.GetTaskID(ctx)
				adapter.logger.ErrorContext(ctx, "task handle failed",
					"task_type", task.Type(),
					"task_id", taskID,
					"queue", queue,
					"retried", retried,
					"max_retry", maxRetry,
					"error", err,
				)
			}),
		}),
		asynqx.WithServerHandler(mux),
		asynqx.WithServerLogger(adapter),
		asynqx.WithServerMetrics(metrics),
	)
	if err != nil {
		panic(err)
	}

	// 2) Producer: 体现 asynq 的 Queue/MaxRetry/Timeout/ProcessIn/ProcessAt/Unique/TaskID 能力
	client, err := asynqx.NewClient(
		asynqx.WithClientRedisConnOpt(redisOpt),
		asynqx.WithClientLogger(adapter),
		asynqx.WithClientMetrics(metrics),
		asynqx.WithClientDefaultTaskOptions(asynq.MaxRetry(8)),
	)
	if err != nil {
		panic(err)
	}
	defer client.Close()

	ctx := context.Background()
	if err := enqueueDemoTasks(ctx, client, adapter.logger); err != nil {
		panic(err)
	}

	// 3) lifecycle 统一托管 worker
	manager := lifecycle.NewManager(lifecycle.WithShutdownTimeout(10 * time.Second))
	manager.Register(worker)

	if err := manager.Start(context.Background()); err != nil {
		adapter.logger.Error("lifecycle exited", "error", err)
	}
}

func buildServeMux(logger *slog.Logger) *asynq.ServeMux {
	mux := asynq.NewServeMux()

	// asynq middleware 示例：统一打点/日志
	mux.Use(func(next asynq.Handler) asynq.Handler {
		return asynq.HandlerFunc(func(ctx context.Context, task *asynq.Task) error {
			start := time.Now()
			err := next.ProcessTask(ctx, task)

			queue, _ := asynq.GetQueueName(ctx)
			taskID, _ := asynq.GetTaskID(ctx)
			retried, _ := asynq.GetRetryCount(ctx)
			logger.InfoContext(ctx, "task finished",
				"task_type", task.Type(),
				"task_id", taskID,
				"queue", queue,
				"retried", retried,
				"duration_ms", time.Since(start).Milliseconds(),
				"error", err,
			)
			return err
		})
	})

	mux.HandleFunc(taskOrderCreate, func(ctx context.Context, task *asynq.Task) error {
		var payload createOrderPayload
		if err := asynqx.UnmarshalTaskPayloadJSON(task, &payload); err != nil {
			// 反序列化错误通常无需重试，直接归档
			return fmt.Errorf("%w: bad payload", asynq.SkipRetry)
		}
		if payload.OrderID <= 0 || payload.AmountCents <= 0 {
			return fmt.Errorf("%w: invalid business input", asynq.SkipRetry)
		}

		retried, _ := asynq.GetRetryCount(ctx)
		if payload.ForceRetryOnce && retried == 0 {
			// 示例：模拟临时故障，触发一次重试
			return errors.New("temporary upstream failure")
		}

		logger.InfoContext(ctx, "order created", "order_id", payload.OrderID, "amount_cents", payload.AmountCents)
		return nil
	})

	mux.HandleFunc(taskOrderReminder, func(ctx context.Context, task *asynq.Task) error {
		var payload reminderPayload
		if err := asynqx.UnmarshalTaskPayloadJSON(task, &payload); err != nil {
			return fmt.Errorf("%w: bad payload", asynq.SkipRetry)
		}
		if payload.Message == "" {
			// 示例：空消息直接撤销，不重试不归档
			return asynq.RevokeTask
		}
		logger.InfoContext(ctx, "send reminder", "order_id", payload.OrderID, "message", payload.Message)
		return nil
	})

	mux.HandleFunc(taskOrderSync, func(ctx context.Context, task *asynq.Task) error {
		var payload syncPayload
		if err := asynqx.UnmarshalTaskPayloadJSON(task, &payload); err != nil {
			return fmt.Errorf("%w: bad payload", asynq.SkipRetry)
		}
		logger.InfoContext(ctx, "sync order status", "source", payload.Source)
		return nil
	})

	return mux
}

func enqueueDemoTasks(ctx context.Context, client *asynqx.Client, logger *slog.Logger) error {
	// 立即投递：高优先级 + 自定义 TaskID + 超时 + 去重
	_, err := client.Enqueue(
		ctx,
		taskOrderCreate,
		createOrderPayload{
			OrderID:        1001,
			AmountCents:    9988,
			ForceRetryOnce: true,
		},
		asynq.Queue("critical"),
		asynq.TaskID("order-create-1001"),
		asynq.Timeout(20*time.Second),
		asynq.Unique(3*time.Minute),
	)
	if err != nil {
		if errors.Is(err, asynq.ErrDuplicateTask) || errors.Is(err, asynq.ErrTaskIDConflict) {
			logger.WarnContext(ctx, "order:create duplicated", "error", err)
		} else {
			return err
		}
	}

	// 延迟投递：30 秒后发送提醒
	if _, err := client.Enqueue(
		ctx,
		taskOrderReminder,
		reminderPayload{
			OrderID: 1001,
			Message: "请尽快完成支付",
		},
		asynq.Queue("default"),
		asynq.ProcessIn(30*time.Second),
		asynq.MaxRetry(5),
	); err != nil {
		return err
	}

	// 定点投递：2 分钟后做一次低优先级同步
	if _, err := client.Enqueue(
		ctx,
		taskOrderSync,
		syncPayload{Source: "manual"},
		asynq.Queue("low"),
		asynq.ProcessAt(time.Now().Add(2*time.Minute)),
		asynq.MaxRetry(2),
	); err != nil {
		return err
	}

	logger.InfoContext(ctx, "demo tasks enqueued")
	return nil
}
