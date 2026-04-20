# asynqx

`asynqx` 是对 [asynq](https://github.com/hibiken/asynq) 的轻量封装，目标是把生产环境常见需求放到统一入口：

- `Client`：统一入队、序列化、日志、指标
- `Server`：统一消费、日志、指标、`lifecycle` 生命周期托管
- `TaskRef`：把业务任务标识透传到 worker
- lifecycle hook：监听 `ENQUEUED / STARTED / SUCCEEDED / FAILED`

从当前版本开始，`asynqx` 会在消息体外层自动包一层内部 envelope，用于统一承载：

- `TaskRef`
- OpenTelemetry propagation headers

worker 侧会在进入任务生命周期前先恢复这层元数据，构造统一的 `processCtx`。因此 lifecycle hook 和业务 handler 会共享同一个 trace 链路与任务关联信息，调用方不需要再把 trace 字段手动塞进业务 payload。

## 安装

```bash
go get gitlab.fx696.com/trade/kit@latest
```

```go
import "gitlab.fx696.com/trade/kit/asynqx"
```

## 快速开始

```go
metrics := promasynqx.DefaultMetrics()

worker, _ := asynqx.NewServer(
    asynqx.WithServerName("order-worker"),
    asynqx.WithServerRedisConnOpt(asynq.RedisClientOpt{Addr: "127.0.0.1:6379"}),
    asynqx.WithServerConfig(asynq.Config{
        Concurrency: 10,
        Queues: map[string]int{
            "critical": 6,
            "default":  3,
        },
    }),
    asynqx.WithServerHandler(mux),
    asynqx.WithServerMetrics(metrics),
)

producer, _ := asynqx.NewClient(
    asynqx.WithClientRedisConnOpt(asynq.RedisClientOpt{Addr: "127.0.0.1:6379"}),
    asynqx.WithClientMetrics(metrics),
)
defer producer.Close()

_, _ = producer.Enqueue(context.Background(),
    "order:create",
    map[string]any{"order_id": 1001},
    asynq.Queue("critical"),
)

m := lifecycle.NewManager()
m.Register(worker)
_ = m.Start(context.Background())
```

完整示例见：

- [asynqx/example/main.go](example/main.go)
- `go run ./asynqx/example`
- `ASYNQX_DEMO_PROFILE=full go run ./asynqx/example`

## 可选能力：生命周期 Hook

`asynqx` 不再内置任务状态存储，也不再提供默认数据库表。

如果你需要在任务入队、开始执行、最终成功、最终失败时做旁路动作，可以接 lifecycle hook：

```go
hook := asynqx.TaskLifecycleHookFuncs{
    OnEnqueuedFunc: func(ctx context.Context, event asynqx.TaskEnqueuedEvent) error {
        return audit.RecordQueued(ctx, event.TaskID, event.TaskType, event.TaskRef)
    },
    OnStartedFunc: func(ctx context.Context, event asynqx.TaskStartedEvent) error {
        return audit.RecordStarted(ctx, event.TaskID)
    },
    OnSucceededFunc: func(ctx context.Context, event asynqx.TaskSucceededEvent) error {
        return audit.RecordSucceeded(ctx, event.TaskID)
    },
    OnFailedFunc: func(ctx context.Context, event asynqx.TaskFailedEvent) error {
        return audit.RecordFailed(ctx, event.TaskID, event.Err)
    },
}

client, _ := asynqx.NewClient(
    asynqx.WithClientRedisConnOpt(redisOpt),
    asynqx.WithClientLifecycleHooks(hook),
)

worker, _ := asynqx.NewServer(
    asynqx.WithServerRedisConnOpt(redisOpt),
    asynqx.WithServerHandler(mux),
    asynqx.WithServerLifecycleHooks(hook),
)
```

### 事件语义

- `ENQUEUED`：任务成功入队后触发
- `STARTED`：任务首次进入处理流程时触发一次
- `SUCCEEDED`：任务最终成功时触发
- `FAILED`：任务最终失败时触发

中间重试阶段不会重复触发 `STARTED`，也不会触发 `FAILED`。

### 关键约束

1. hook 只适合做旁路通知，不适合当核心状态真源。
2. hook 一律 best-effort，返回错误只记日志，不影响主流程。
3. 如果你有自己的任务状态表，应该由业务自己维护状态机，再按需订阅这些 hook。
4. 投递任务时可以通过 `WithTaskRef` 绑定业务记录：

```go
ctx := asynqx.WithTaskRef(context.Background(), asynqx.TaskRef{BizID: "order-1001:create"})
_, _ = client.Enqueue(ctx, "order:create", payload, asynq.Queue("critical"))
```

### Trace 透传

如果上游 `ctx` 已带有效 OTel span：

- `Client.Enqueue(...)` 会自动把 propagation headers 写入 envelope
- `Server` 在消费任务前会自动恢复 trace，并创建 consumer span
- lifecycle hook 与业务 handler 默认共享同一个恢复后的 `processCtx`

也就是说，跨队列 trace 透传属于 `asynqx` 基础设施能力，而不是业务 payload 契约。

## Prometheus 指标

`promasynqx.DefaultMetrics()` 默认提供：

- `asynq_tasks_total{operation,task_type,queue,status}`
- `asynq_task_duration_seconds{operation,task_type,queue}`
- `asynq_task_errors_total{operation,task_type,queue,error_kind}`

其中 `error_kind` 默认分类：
`retryable` / `skip_retry` / `revoke_task` / `panic` / `duplicate_task` / `task_id_conflict` / `timeout` / `canceled`。
