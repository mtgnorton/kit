package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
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
		"trace_id", fields.TraceID,
		"span_id", fields.SpanID,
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
	// 运行方式：
	// 1) 最简示例（默认）：go run ./asynqx/example
	// 2) 最简示例（显式）：ASYNQX_DEMO_PROFILE=simple go run ./asynqx/example
	// 3) 全量配置示例：ASYNQX_DEMO_PROFILE=full go run ./asynqx/example
	profile := strings.TrimSpace(strings.ToLower(os.Getenv("ASYNQX_DEMO_PROFILE")))
	if profile == "" {
		profile = "simple"
	}
	if profile == "full" {
		runFullDemo()
		return
	}
	runSimpleDemo()
}

func runSimpleDemo() {
	redisOpt := asynq.RedisClientOpt{Addr: "127.0.0.1:6379"}

	// 最简 worker：只保留必填项
	mux := asynq.NewServeMux()
	mux.HandleFunc(taskOrderCreate, func(ctx context.Context, task *asynq.Task) error {
		var payload createOrderPayload
		if err := asynqx.UnmarshalTaskPayloadJSON(task, &payload); err != nil {
			return fmt.Errorf("%w: bad payload", asynq.SkipRetry)
		}
		slog.InfoContext(ctx, "simple demo: order created", "order_id", payload.OrderID, "amount_cents", payload.AmountCents)
		return nil
	})

	worker, err := asynqx.NewServer(
		asynqx.WithServerRedisConnOpt(redisOpt), // 必填：asynq Redis 连接参数
		asynqx.WithServerHandler(mux),           // 必填：任务处理器（ServeMux 或任意 asynq.Handler）
	)
	if err != nil {
		panic(err)
	}

	// 最简 producer：只保留必填项
	client, err := asynqx.NewClient(
		asynqx.WithClientRedisConnOpt(redisOpt), // 必填：asynq Redis 连接参数
	)
	if err != nil {
		panic(err)
	}
	defer client.Close()

	// 不传入 Enqueue 选项时，走 asynq 默认行为：
	// - 默认队列 "default"
	// - 默认重试策略
	_, err = client.Enqueue(
		context.Background(),
		taskOrderCreate,
		createOrderPayload{
			OrderID:        1001,
			AmountCents:    9988,
			ForceRetryOnce: false,
		},
	)
	if err != nil {
		panic(err)
	}

	// 使用 lifecycle 托管 worker 生命周期
	manager := lifecycle.NewManager()
	manager.Register(worker)
	if err := manager.Start(context.Background()); err != nil {
		panic(err)
	}
}

func runFullDemo() {
	adapter := NewSlogAdapter()
	redisOpt := asynq.RedisClientOpt{Addr: "127.0.0.1:6379"}
	metrics := promasynqx.DefaultMetrics(promasynqx.WithNamespace("demo"))
	lifecycleHook := newDemoLifecycleHook(adapter.logger)

	// 1) Worker（全量配置）：
	// - 覆盖命名、连接、并发、队列权重、重试策略、失败判定、错误处理、日志、指标和 lifecycle hook
	mux := buildServeMux(adapter.logger)
	worker, err := asynqx.NewServer(
		asynqx.WithServerName("order-worker"),   // Worker 名称（用于 lifecycle/日志定位）
		asynqx.WithServerRedisConnOpt(redisOpt), // Redis 连接参数（必填）
		asynqx.WithServerConfig(asynq.Config{
			Concurrency: 10, // 并发 worker 数
			Queues: map[string]int{
				"critical": 6,
				"default":  3,
				"low":      1,
			}, // 队列权重；值越大，分配到该队列的处理机会越多
			StrictPriority: false, // false=按权重轮询，true=高优先级队列优先吃满
			RetryDelayFunc: func(n int, e error, t *asynq.Task) time.Duration {
				// 自定义重试退避：这里使用线性退避（默认是指数退避）
				return time.Duration(n) * 5 * time.Second
			},
			IsFailure: func(err error) bool {
				// 自定义失败判定：SkipRetry/RevokeTask 不计入失败率
				if err == nil || errors.Is(err, asynq.SkipRetry) || errors.Is(err, asynq.RevokeTask) {
					return false
				}
				return true
			},
			ErrorHandler: asynq.ErrorHandlerFunc(func(ctx context.Context, task *asynq.Task, err error) {
				// 自定义错误回调：可做告警、审计、额外打点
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
		asynqx.WithServerHandler(mux),                  // 任务处理器（必填）
		asynqx.WithServerLogger(adapter),               // 注入业务日志适配器
		asynqx.WithServerLoggerCaller(true),            // 开启日志 caller（有额外性能开销）
		asynqx.WithServerMetrics(metrics),              // 注入指标回调（如 Prometheus）
		asynqx.WithServerLifecycleHooks(lifecycleHook), // 监听任务生命周期
	)
	if err != nil {
		panic(err)
	}

	// 2) Producer（全量配置）：
	// - 覆盖默认重试、日志、指标、lifecycle hook 以及任务级别选项
	client, err := asynqx.NewClient(
		asynqx.WithClientRedisConnOpt(redisOpt),        // Redis 连接参数（必填）
		asynqx.WithClientLogger(adapter),               // 注入业务日志适配器
		asynqx.WithClientLoggerCaller(true),            // 开启日志 caller（有额外性能开销）
		asynqx.WithClientMetrics(metrics),              // 注入指标回调
		asynqx.WithClientLifecycleHooks(lifecycleHook), // 监听任务成功入队
		asynqx.WithClientDefaultTaskOptions(
			asynq.MaxRetry(8), // 默认重试次数；可被单次 Enqueue 的 MaxRetry 覆盖
		),
	)
	if err != nil {
		panic(err)
	}
	defer client.Close()

	ctx := context.Background()
	if err := enqueueDemoTasks(ctx, client, adapter.logger); err != nil {
		panic(err)
	}

	// 3) lifecycle 托管 worker（统一启动与优雅关闭）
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

func newDemoLifecycleHook(logger *slog.Logger) asynqx.TaskLifecycleHook {
	return asynqx.TaskLifecycleHookFuncs{
		OnEnqueuedFunc: func(ctx context.Context, event asynqx.TaskEnqueuedEvent) error {
			logger.InfoContext(ctx, "hook: task enqueued",
				"task_type", event.TaskType,
				"task_id", event.TaskID,
				"queue", event.Queue,
				"biz_id", taskRefBizID(event.TaskRef),
				"enqueued_at", event.EnqueuedAt.Format(time.RFC3339),
			)
			return nil
		},
		OnStartedFunc: func(ctx context.Context, event asynqx.TaskStartedEvent) error {
			logger.InfoContext(ctx, "hook: task started",
				"task_type", event.TaskType,
				"task_id", event.TaskID,
				"queue", event.Queue,
				"biz_id", taskRefBizID(event.TaskRef),
				"started_at", event.StartedAt.Format(time.RFC3339),
			)
			return nil
		},
		OnSucceededFunc: func(ctx context.Context, event asynqx.TaskSucceededEvent) error {
			logger.InfoContext(ctx, "hook: task succeeded",
				"task_type", event.TaskType,
				"task_id", event.TaskID,
				"queue", event.Queue,
				"biz_id", taskRefBizID(event.TaskRef),
				"retry_count", event.RetryCount,
				"max_retry", event.MaxRetry,
				"finished_at", event.FinishedAt.Format(time.RFC3339),
			)
			return nil
		},
		OnFailedFunc: func(ctx context.Context, event asynqx.TaskFailedEvent) error {
			logger.ErrorContext(ctx, "hook: task failed",
				"task_type", event.TaskType,
				"task_id", event.TaskID,
				"queue", event.Queue,
				"biz_id", taskRefBizID(event.TaskRef),
				"retry_count", event.RetryCount,
				"max_retry", event.MaxRetry,
				"finished_at", event.FinishedAt.Format(time.RFC3339),
				"error", event.Err,
			)
			return nil
		},
	}
}

func taskRefBizID(ref *asynqx.TaskRef) string {
	if ref == nil {
		return ""
	}
	return ref.BizID
}

func enqueueDemoTasks(ctx context.Context, client *asynqx.Client, logger *slog.Logger) error {
	// 立即投递：演示任务级别配置
	_, err := client.Enqueue(
		asynqx.WithTaskRef(ctx, asynqx.TaskRef{BizID: "order-1001:create"}),
		taskOrderCreate,
		createOrderPayload{
			OrderID:        1001,
			AmountCents:    9988,
			ForceRetryOnce: true,
		},
		asynq.Queue("critical"),           // 指定队列
		asynq.TaskID("order-create-1001"), // 自定义任务 ID（用于幂等控制）
		asynq.Timeout(20*time.Second),     // 任务执行超时上限
		asynq.Unique(3*time.Minute),       // 去重窗口期内相同 payload + type 只接收一次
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
		asynqx.WithTaskRef(ctx, asynqx.TaskRef{BizID: "order-1001:reminder"}),
		taskOrderReminder,
		reminderPayload{
			OrderID: 1001,
			Message: "请尽快完成支付",
		},
		asynq.Queue("default"),          // 目标队列
		asynq.ProcessIn(30*time.Second), // 相对当前时间延迟执行
		asynq.MaxRetry(5),               // 覆盖 client 默认重试次数
	); err != nil {
		return err
	}

	// 定点投递：2 分钟后做一次低优先级同步
	if _, err := client.Enqueue(
		asynqx.WithTaskRef(ctx, asynqx.TaskRef{BizID: "order-1001:sync"}),
		taskOrderSync,
		syncPayload{Source: "manual"},
		asynq.Queue("low"), // 低优先级队列
		asynq.ProcessAt(time.Now().Add(2*time.Minute)), // 在指定时间点执行
		asynq.MaxRetry(2), // 仅重试 2 次
	); err != nil {
		return err
	}

	logger.InfoContext(ctx, "demo tasks enqueued")
	return nil
}
