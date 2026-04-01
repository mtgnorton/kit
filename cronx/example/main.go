package main

import (
	"context"
	cryptorand "crypto/rand"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
	"gitlab.fx696.com/trade/kit/cronx"
	"gitlab.fx696.com/trade/kit/cronx/promcronx"
	"gitlab.fx696.com/trade/kit/lifecycle"
	"gitlab.fx696.com/trade/kit/loglevel"
	"gitlab.fx696.com/trade/kit/redislock"
	oteltrace "go.opentelemetry.io/otel/trace"
)

// SlogAdapter 使用 slog 实现 cronx.ContextLogger
type SlogAdapter struct {
	logger *slog.Logger
}

func NewSlogAdapter() *SlogAdapter {
	handler := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelDebug,
	})
	return &SlogAdapter{logger: slog.New(handler)}
}

func (s *SlogAdapter) Log(ctx context.Context, level loglevel.Level, msg string, fields cronx.LogFields) {
	attrs := []any{
		"scheduler", fields.Scheduler,
		"mode", fields.Mode,
		"job_name", fields.JobName,
		"spec", fields.Spec,
		"status", fields.Status,
		"duration_ms", fields.Duration,
		"entry_id", fields.EntryID,
		"lock_key", fields.LockKey,
		"slot_key", fields.SlotKey,
		"slot_id", fields.SlotID,
		"period_ms", fields.PeriodMs,
		"concurrent", fields.Concurrent,
		"error", fields.Error,
	}
	spanCtx := oteltrace.SpanContextFromContext(ctx)
	if spanCtx.HasTraceID() {
		attrs = append(attrs, "trace_id", spanCtx.TraceID().String())
	}
	if spanCtx.HasSpanID() {
		attrs = append(attrs, "span_id", spanCtx.SpanID().String())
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
	// 1) 最简本地模式（默认）:
	//    CRONX_DEMO_MODE=local CRONX_DEMO_PROFILE=simple go run ./cronx/example
	// 2) 全量本地模式:
	//    CRONX_DEMO_MODE=local CRONX_DEMO_PROFILE=full go run ./cronx/example
	// 3) 最简分布式模式:
	//    CRONX_DEMO_MODE=redislock CRONX_DEMO_PROFILE=simple go run ./cronx/example
	// 4) 全量分布式模式:
	//    CRONX_DEMO_MODE=redislock CRONX_DEMO_PROFILE=full go run ./cronx/example
	mode := strings.TrimSpace(os.Getenv("CRONX_DEMO_MODE"))
	if mode == "" {
		mode = "local"
	}
	profile := strings.TrimSpace(os.Getenv("CRONX_DEMO_PROFILE"))
	if profile == "" {
		profile = "simple"
	}

	switch mode {
	case "redislock":
		if profile == "full" {
			runRedisLockFullDemo()
		} else {
			runRedisLockSimpleDemo()
		}
	default:
		if profile == "full" {
			runLocalFullDemo()
		} else {
			runLocalSimpleDemo()
		}
	}
}

func runLocalSimpleDemo() {
	// 最简用法（本地模式）：
	// - 使用默认配置：ModeLocal + 本地时区 + 空日志 + 无指标
	scheduler, err := cronx.New()
	if err != nil {
		panic(err)
	}

	err = scheduler.Register(
		"local-simple-heartbeat",
		"*/3 * * * * *",
		func(ctx context.Context) error {
			fmt.Println("[local-simple-heartbeat] running")
			return nil
		},
	)
	if err != nil {
		panic(err)
	}

	runWithLifecycle(scheduler, 10*time.Second)
}

func runLocalFullDemo() {
	logger := NewSlogAdapter()
	metrics := promcronx.DefaultMetrics(promcronx.WithNamespace("demo"))
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		panic(err)
	}

	// 全量配置（本地模式）：
	// - WithName: 调度器实例名，方便日志和观测区分
	// - WithMode: 明确声明使用本地模式（默认也是 local）
	// - WithLocation: 解析 cron 表达式时使用的时区
	// - WithLogger: 注入结构化日志
	// - WithMetrics: 注入 Prometheus 指标回调
	// - WithRecoverPanics: 任务 panic 时拦截并上报，不让 goroutine 直接崩
	// - WithExecutionContextBuilder: 为每次 cron 触发创建执行上下文（可作为 trace root）
	scheduler, err := cronx.New(
		cronx.WithName("local-full-cron"),
		cronx.WithMode(cronx.ModeLocal),
		cronx.WithLocation(loc),
		cronx.WithLogger(logger),
		cronx.WithLoggerCaller(true),
		cronx.WithMetrics(metrics),
		cronx.WithRecoverPanics(true),
		cronx.WithExecutionContextBuilder(newTraceExecutionContextBuilder(logger.logger)),
	)
	if err != nil {
		panic(err)
	}

	// 任务配置（本地模式常用）：
	// - WithJobTimeout: 单次执行超时上限（超时会返回 context deadline exceeded）
	// - WithJobAllowConcurrent(false): 禁止同任务并发，防止重叠执行
	err = scheduler.Register(
		"local-full-heartbeat",
		"*/3 * * * * *",
		func(ctx context.Context) error {
			fmt.Println("[local-full-heartbeat] start")
			time.Sleep(1200 * time.Millisecond)
			fmt.Println("[local-full-heartbeat] done")
			return nil
		},
		cronx.WithJobTimeout(2*time.Second),
		cronx.WithJobAllowConcurrent(false),
	)
	if err != nil {
		panic(err)
	}

	runWithLifecycle(scheduler, 12*time.Second)
}

func runRedisLockSimpleDemo() {
	// 最简用法（分布式模式）：
	// 只需要两项：
	// - WithMode(cronx.ModeRedisLock)
	// - WithMutex(redislock.New(redisClient))
	redisClient := newRedisClient()
	defer redisClient.Close()

	scheduler, err := cronx.New(
		cronx.WithMode(cronx.ModeRedisLock),
		cronx.WithMutex(redislock.New(redisClient)),
	)
	if err != nil {
		panic(err)
	}

	err = scheduler.Register(
		"redislock-simple-heartbeat",
		"*/5 * * * * *",
		func(ctx context.Context) error {
			fmt.Printf("[redislock-simple-heartbeat] %s\n", time.Now().Format("15:04:05"))
			return nil
		},
	)
	if err != nil {
		panic(err)
	}

	runWithLifecycle(scheduler, 15*time.Second)
}

func runRedisLockFullDemo() {
	logger := NewSlogAdapter()
	metrics := promcronx.DefaultMetrics(promcronx.WithNamespace("demo"))
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		panic(err)
	}

	redisClient := newRedisClient()
	defer redisClient.Close()

	mutex := redislock.New(redisClient)

	// 全量配置（分布式模式）：
	// - WithName: 调度器实例名
	// - WithMode: 必须设为 ModeRedisLock
	// - WithLocation: cron 时区
	// - WithMutex: 分布式锁底层实现（必填）
	// - WithLogger: 结构化日志
	// - WithMetrics: 指标上报
	// - WithLockPrefix: 默认锁前缀（未显式配置任务 lock key 时使用）
	// - WithLockTTL: 默认执行锁 TTL（任务未配置时使用）
	// - WithLockAcquireTimeout: 单次抢锁超时
	// - WithLockAutoRefresh: 长任务自动续期，避免执行中锁过期
	// - WithLockRefreshWithContext: 续期是否跟随任务 ctx（长任务通常 false）
	// - WithRecoverPanics: 捕获任务 panic
	// - WithExecutionContextBuilder: 为每次 cron 触发创建执行上下文（可作为 trace root）
	scheduler, err := cronx.New(
		cronx.WithName("redislock-full-cron"),
		cronx.WithMode(cronx.ModeRedisLock),
		cronx.WithLocation(loc),
		cronx.WithMutex(mutex),
		cronx.WithLogger(logger),
		cronx.WithLoggerCaller(true),
		cronx.WithMetrics(metrics),
		cronx.WithLockPrefix("demo:cron:"),
		cronx.WithLockTTL(10*time.Second),
		cronx.WithLockAcquireTimeout(800*time.Millisecond),
		cronx.WithLockAutoRefresh(true),
		cronx.WithLockRefreshWithContext(false),
		cronx.WithRecoverPanics(true),
		cronx.WithExecutionContextBuilder(newTraceExecutionContextBuilder(logger.logger)),
	)
	if err != nil {
		panic(err)
	}

	// 严格模式最佳实践（生产建议）：
	// 1) 应该使用严格模式（WithJobStrictPeriod）：
	//    - 重复执行代价高于漏执行：如结算、扣费、发券、状态推进、外部副作用不可重放。
	//    - 业务能接受 at-most-once，并且有离线补偿/对账链路兜底漏执行。
	// 2) 不需要使用严格模式：
	//    - 漏执行代价高于重复执行：如缓存预热、心跳、指标采集、增量拉取等可重试任务。
	//    - 任务本身已幂等，且希望尽量不漏跑。
	// 3) strictPeriod 与 spec 的关系：
	//    - 不强制对齐，但建议与 spec 间隔对齐，便于理解和排障。
	//    - strictPeriod > spec：会降频（多次触发共享同一槽，后续触发被跳过）。
	//    - strictPeriod < spec：去重收益通常有限，且实例触发抖动较大时更容易跨槽。
	//
	// 注意：严格模式只保证“同一个 strictPeriod 时间槽最多一次”，不是 exactly-once。
	// 发生 Redis 异常/抢锁超时/实例故障时，当前槽可能丢失，不会自动补跑。

	// 示例 A：结算任务（建议开启严格模式）。
	err = scheduler.Register(
		"redislock-full-settle",
		"*/5 * * * * *",
		func(ctx context.Context) error {
			fmt.Printf("[redislock-full-settle][strict] executed at %s\n", time.Now().Format("15:04:05"))
			return nil
		},
		cronx.WithJobLockKey("demo:cron:redislock-full-settle"),
		cronx.WithJobLockTTL(10*time.Second),
		cronx.WithJobTimeout(4*time.Second),
		cronx.WithJobAllowConcurrent(false),
		cronx.WithJobStrictPeriod(5*time.Second),
		cronx.WithJobStrictSlotTTL(12*time.Second),
	)
	if err != nil {
		panic(err)
	}

	// 示例 B：缓存刷新任务（通常不建议开启严格模式）。
	// 该类任务更看重“尽量执行”，重复执行代价低，通常不需要 strict period。
	err = scheduler.Register(
		"redislock-full-cache-refresh",
		"*/5 * * * * *",
		func(ctx context.Context) error {
			fmt.Printf("[redislock-full-cache-refresh][non-strict] executed at %s\n", time.Now().Format("15:04:05"))
			return nil
		},
		cronx.WithJobLockKey("demo:cron:redislock-full-cache-refresh"),
		cronx.WithJobLockTTL(10*time.Second),
		cronx.WithJobTimeout(4*time.Second),
		cronx.WithJobAllowConcurrent(false),
		// 故意不配置 WithJobStrictPeriod
	)
	if err != nil {
		panic(err)
	}

	runWithLifecycle(scheduler, 18*time.Second)
}

func newRedisClient() *redis.Client {
	client := redis.NewClient(&redis.Options{
		Addr: "127.0.0.1:6379", // 改成你的 Redis 地址
		DB:   0,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		panic(err)
	}
	return client
}

func runWithLifecycle(s *cronx.Scheduler, duration time.Duration) {
	// 示例里使用 lifecycle 托管 cronx：
	// 1) Register: 注册 runnable（cronx.Scheduler）
	// 2) Start: 统一管理启动、退出、清理
	// 3) context timeout: 为了示例可自动退出，避免一直阻塞
	m := lifecycle.NewManager(
		lifecycle.WithShutdownTimeout(5 * time.Second),
	)
	m.Register(s)

	ctx, cancel := context.WithTimeout(context.Background(), duration)
	defer cancel()
	if err := m.Start(ctx); err != nil {
		panic(err)
	}
}

// newTraceExecutionContextBuilder 演示 cronx.WithExecutionContextBuilder 的典型接法：
// 1) 每次触发生成新的 trace/span
// 2) 把 trace/span 写入 context，后续 logger/metrics/handler 共享同一个 ctx
// 3) 在 finish 回调里收口状态和错误
//
// 在 go-zero 场景下，如果你已经有全局 otel TracerProvider，可以把这里替换成 otel.Tracer(...).Start(...)
// 并在 finish 里 span.End()，即可和已有 tracing 基建打通。
func newTraceExecutionContextBuilder(logger *slog.Logger) cronx.ExecutionContextBuilder {
	return func(meta cronx.JobMeta) (context.Context, func(status string, err error)) {
		traceID, traceOK := newTraceID()
		spanID, spanOK := newSpanID()
		if !traceOK || !spanOK {
			return context.Background(), func(string, error) {}
		}

		spanCtx := oteltrace.NewSpanContext(oteltrace.SpanContextConfig{
			TraceID:    traceID,
			SpanID:     spanID,
			TraceFlags: oteltrace.FlagsSampled,
		})
		ctx := oteltrace.ContextWithSpanContext(context.Background(), spanCtx)

		return ctx, func(status string, err error) {
			logAttrs := []any{
				"job_name", meta.JobName,
				"status", status,
				"trace_id", traceID.String(),
				"span_id", spanID.String(),
			}
			if err != nil {
				logAttrs = append(logAttrs, "error", err.Error())
			}
			logger.InfoContext(ctx, "cron execution finished", logAttrs...)
		}
	}
}

func newTraceID() (oteltrace.TraceID, bool) {
	var id oteltrace.TraceID
	if _, err := cryptorand.Read(id[:]); err != nil {
		return oteltrace.TraceID{}, false
	}
	return id, true
}

func newSpanID() (oteltrace.SpanID, bool) {
	var id oteltrace.SpanID
	if _, err := cryptorand.Read(id[:]); err != nil {
		return oteltrace.SpanID{}, false
	}
	return id, true
}
