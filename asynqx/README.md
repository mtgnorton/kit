# asynqx

`asynqx` 是对 [asynq](https://github.com/hibiken/asynq) 的轻量封装，目标是把生产环境常见需求放到统一入口：

- `Client`：统一入队、序列化、日志、指标
- `Server`：统一消费、日志、指标、`lifecycle` 生命周期托管
- 可选任务状态持久化：`CREATED -> QUEUED -> RUNNING -> SUCCESS|FAILED`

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

## 可选能力：任务状态持久化

`asynqx` 支持可选的任务状态存储接口 `TaskStateStore`，用于把异步任务状态落到数据库（或你的自定义存储）。

### 状态机语义

- `CREATED`：调用方在主业务事务内创建（`asynqx` 不自动创建）
- `QUEUED`：任务成功入队后写入
- `RUNNING`：任务首次进入消费生命周期时写入（中间重试失败不回写 `QUEUED`）
- `SUCCESS`：任务最终成功
- `FAILED`：任务最终失败（重试耗尽 / `SkipRetry` / `RevokeTask`）

### 接入方式

```go
store := yourTaskStateStore // 实现 asynqx.TaskStateStore

client, _ := asynqx.NewClient(
    asynqx.WithClientRedisConnOpt(redisOpt),
    asynqx.WithClientTaskStateStore(store),
)

worker, _ := asynqx.NewServer(
    asynqx.WithServerRedisConnOpt(redisOpt),
    asynqx.WithServerHandler(mux),
    asynqx.WithServerTaskStateStore(store),
)
```

### 关键约束（建议按 Outbox 模式）

1. `CREATED` 必须由调用方在主业务事务内创建。
2. 投递任务时通过 `WithTaskRef` 绑定业务记录：

```go
ctx := asynqx.WithTaskRef(context.Background(), asynqx.TaskRef{BizID: "order-1001:create"})
_, _ = client.Enqueue(ctx, "order:create", payload, asynq.Queue("critical"))
```

3. 如果投递失败，可由定时任务扫描超时 `CREATED` 记录补投递，避免主业务数据与异步任务不一致。

## 默认 gormx 实现：gormasynqx

`asynqx/gormasynqx` 提供：

- 默认任务表模型 `asynqx_tasks`（`TaskRecord`）
- `AutoMigrate` 自动建表
- `NewStore` 默认 `TaskStateStore` 实现

```go
db, _ := gormx.Open(gormx.MySQL, dsn)
_ = gormasynqx.AutoMigrate(db)
store, _ := gormasynqx.NewStore(db)
```

示例见 [asynqx/gormasynqx/example/main.go](gormasynqx/example/main.go)。

## Prometheus 指标

`promasynqx.DefaultMetrics()` 默认提供：

- `asynq_tasks_total{operation,task_type,queue,status}`
- `asynq_task_duration_seconds{operation,task_type,queue}`
- `asynq_task_errors_total{operation,task_type,queue,error_kind}`

其中 `error_kind` 默认分类：
`retryable` / `skip_retry` / `revoke_task` / `panic` / `duplicate_task` / `task_id_conflict` / `timeout` / `canceled`。
