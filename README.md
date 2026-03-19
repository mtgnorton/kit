# kit

内部 Go 工具库，提供项目开发中常用的基础组件。

## 包含组件

| 包 | 说明 |
|---|------|
| `apperr` | 业务错误模型，支持错误码 + 原因链 |
| `apiresp` | 统一 API 响应结构，自动映射错误码到 HTTP 状态码，支持 i18n |
| `apisec` | API 安全组件，支持签名验签、参数加解密、时间戳防重放、用户 Secret 轮换 |
| `cachex` | 基于 sync.Map 的泛型本地缓存，支持 TTL、后台清理、GetOrLoad |
| `chain` | 中间件链，类似 HTTP middleware 的通用实现 |
| `loglevel` | 统一日志级别定义与解析（Debug / Info / Warn / Error） |
| `gormx` | GORM 连接封装，支持 MySQL / PostgreSQL / SQLite，内置日志适配 |
| `redisx` | Redis 客户端封装，内置日志 Hook |
| `asynqx` | Asynq 异步任务封装，内置 lifecycle/日志/指标/序列化能力 |
| `redislock` | 基于 Redis 的分布式锁，支持自动续期、自旋等待 |
| `idempotency` | 接口幂等组件，支持 processing/completed 状态流转与结果回放 |
| `cronx` | 定时任务封装，支持本地模式与基于 redislock 的分布式互斥执行，内置日志与 Prometheus 指标 |
| `i18n` | 国际化支持，基于 JSON 文件的多语言翻译 |
| `convx` | 类型转换工具，支持安全地将任意类型转换为目标类型 |
| `retry` | 函数重试机制，支持指数退避、随机抖动等策略 |
| `lifecycle` | 后台任务生命周期管理，统一启动、信号监听与优雅关闭 |
| `notify` | 通知抽象层，支持飞书等多渠道告警，可组合广播 |
| `suppress` | 高频日志抑制，整合采样 + 限频 + 聚合，零后台 goroutine |

## 引入方式

### 1. 配置 GOPRIVATE

将 `gitlab.fx696.com` 加入 `GOPRIVATE`，跳过公共代理和校验：

```bash
go env -w GOPRIVATE=gitlab.fx696.com
```

### 2. 配置 Git 认证

**SSH 方式（推荐）：**

确保本机已添加 GitLab SSH Key，然后修改 `~/.gitconfig`：

```ini
[url "git@gitlab.fx696.com:"]
    insteadOf = https://gitlab.fx696.com/
```

**HTTPS + Token 方式：**

在 GitLab 生成 Personal Access Token（勾选 `read_repository`），写入 `~/.gitconfig`：

```ini
[url "https://oauth2:<your-token>@gitlab.fx696.com/"]
    insteadOf = https://gitlab.fx696.com/
```

### 3. 安装

```bash
go get gitlab.fx696.com/trade/kit@latest
```

按需引入子包：

```go
import (
    "gitlab.fx696.com/trade/kit/apperr"
    "gitlab.fx696.com/trade/kit/apiresp"
    "gitlab.fx696.com/trade/kit/apisec"
    "gitlab.fx696.com/trade/kit/cachex"
    "gitlab.fx696.com/trade/kit/chain"
    "gitlab.fx696.com/trade/kit/loglevel"
    "gitlab.fx696.com/trade/kit/gormx"
    "gitlab.fx696.com/trade/kit/redisx"
    "gitlab.fx696.com/trade/kit/asynqx"
    "gitlab.fx696.com/trade/kit/redislock"
    "gitlab.fx696.com/trade/kit/idempotency"
    "gitlab.fx696.com/trade/kit/cronx"
    "gitlab.fx696.com/trade/kit/i18n"
    "gitlab.fx696.com/trade/kit/convx"
    "gitlab.fx696.com/trade/kit/retry"
    "gitlab.fx696.com/trade/kit/lifecycle"
    "gitlab.fx696.com/trade/kit/notify"
    "gitlab.fx696.com/trade/kit/suppress"
)
```

## 快速上手

### apperr — 业务错误

```go
// 定义错误码，前三位对应 HTTP 状态码
const (
    CodeNotFound   apperr.Code = 404001
    CodeBadRequest apperr.Code = 400001
)

// 创建带错误码的错误（可选携带动态参数）
err := apperr.New(CodeNotFound)
err = apperr.New(CodeBadRequest, "name")

// 包装底层错误（同样支持动态参数）
err = apperr.Wrap(CodeBadRequest, fmt.Errorf("missing field: name"), "name")

// 提取错误码
code, ok := apperr.CodeOf(err)

// 提取动态参数
args := apperr.ArgsOf(err)
```

### apiresp — 统一响应

```go
r := apiresp.NewRenderer()

// 在 HTTP handler 中使用
func handler(w http.ResponseWriter, req *http.Request) {
    data, err := service.Do(req.Context())
    status, resp := apiresp.Result(r, req.Context(), data, err)
    w.WriteHeader(status)
    json.NewEncoder(w).Encode(resp)
}
```

### apisec — API 安全（签名 / 加密 / 防重放）

```go
store, err := apisec.NewRedisStore(redisClient) // 默认 Redis 存储实现
if err != nil {
    panic(err)
}

svc, err := apisec.New(
    apisec.WithStore(store),
    apisec.WithTimestampWindow(5*time.Minute),
    apisec.WithSecretTTL(30*time.Minute),
)
if err != nil {
    panic(err)
}
defer svc.Close()

// 登录时签发 UserSecret 给客户端
session, err := svc.IssueSecret(ctx, 1001)
if err != nil {
    panic(err)
}

// 前端构造“加密 + 签名”请求
req, err := apisec.BuildEncryptedRequest(1001, session.UserSecret, "/v1/order/create", map[string]string{
    "order_id": "SO-1001",
    "amount":   "99.00",
})
if err != nil {
    panic(err)
}

// 服务端验签 + 解密 + 防重复提交
result, err := svc.VerifyAndDecode(ctx, req)
if err != nil {
    panic(err)
}
fmt.Println(result.Params["amount"])
```

完整前后端闭环示例（前端 TypeScript + 后端 Go）见：
[apisec/example/README.md](apisec/example/README.md)
启动后访问 `http://127.0.0.1:18080/` 可直接使用浏览器版页面。

响应格式：

```json
{
    "code": 0,
    "msg": "success",
    "data": {}
}
```

### redislock — 分布式锁

```go
mutex := redislock.NewMutex(redisClient)

lock, err := mutex.Lock(ctx, "order:123", 10*time.Second,
    redislock.WithAutoRefresh(),            // 自动续期
    redislock.WithRetryDelay(time.Second),  // 自旋等待
)
if err != nil {
    // 获取锁失败
}
defer lock.Unlock(ctx)

// 执行业务逻辑 ...
```

### idempotency — 接口幂等

```go
store, err := idempotency.NewRedisStore(redisClient)
if err != nil {
    panic(err)
}

svc, err := idempotency.New(
    idempotency.WithStore(store),
    idempotency.WithProcessingTTL(30*time.Second), // 处理中占位
    idempotency.WithResultTTL(24*time.Hour),       // 结果回放窗口
)
if err != nil {
    panic(err)
}

acq, err := svc.Acquire(ctx, &idempotency.AcquireRequest{
    Scope:       "order",
    Key:         "create:1001",
    Fingerprint: "uid=1001&amount=99",
})
if err != nil {
    switch {
    case errors.Is(err, idempotency.ErrRequestInProgress):
        // 同 key 同 fingerprint 正在处理中（可返回 202/409）
    case errors.Is(err, idempotency.ErrKeyConflict):
        // 同 key 被不同请求体复用（应返回 409）
    default:
        panic(err)
    }
}

if acq.Replay != nil {
    // 直接回放历史结果，避免重复执行业务
    _ = acq.Replay.StatusCode
    _ = acq.Replay.Body
    return
}

// 首次请求，执行业务成功后写入可回放结果
if err := svc.Complete(ctx, &idempotency.CompleteRequest{
    Scope:       "order",
    Key:         "create:1001",
    Fingerprint: "uid=1001&amount=99",
    Token:       acq.Token, // 必须原样回传，防止串写
    StatusCode:  200,
    Body:        `{"order_id":"1001","status":"created"}`,
    Headers: map[string]string{
        "Content-Type": "application/json",
    },
}); err != nil {
    panic(err)
}
```

### chain — 中间件链

```go
logging := func(next chain.Job) chain.Job {
    return func(ctx context.Context) error {
        log.Println("start")
        err := next(ctx)
        log.Println("end", err)
        return err
    }
}

pipeline := chain.New(logging, authMiddleware)
execute := pipeline.Finally(func(ctx context.Context) error {
    // 核心业务
    return nil
})
execute(ctx)
```

### cachex — 本地缓存

```go
// 创建带 TTL 和后台清理的缓存
c := cachex.New[string, *User](
    cachex.WithTTL(5 * time.Minute),
    cachex.WithCleanupInterval(10 * time.Minute),
)
defer c.Close()

// 基本操作
c.Set("user:1", &User{Name: "Alice"})
c.SetWithTTL("user:2", &User{Name: "Bob"}, 30*time.Second)
val, ok := c.Get("user:1")
c.Delete("user:1")

// Cache-aside: 未命中时自动加载
user, err := c.GetOrLoad(ctx, "user:3", func(ctx context.Context, key string) (*User, error) {
    return db.FindUser(ctx, key)
})
```

### convx — 类型转换

```go
// 将任意类型安全转换为目标类型
n, err := convx.ToInt64("42")
d, err := convx.ToDuration("5s")
b, err := convx.ToBool("yes")

// 带有 Panic 机制的 Must 系列
f := convx.MustFloat64("1.23")
```

### retry — 重试机制

```go
err := retry.Run(ctx, func(ctx context.Context) error {
    // 执行不稳定操作
    return doSomething(ctx)
}, 
    retry.WithMaxAttempts(3), 
    retry.WithBackoff(retry.ExponentialBackoff(time.Second, 10*time.Second)),
)
```

### loglevel — 统一日志级别

```go
lv, err := loglevel.Parse("info")
if err != nil {
    // 非法级别
}

if loglevel.Warn.Enabled(lv) {
    // warn 及以上级别会输出
}
```

### lifecycle — 任务生命周期管理

```go
// 创建一个管理器，默认关闭超时 30s
m := lifecycle.NewManager(
    lifecycle.WithShutdownTimeout(10 * time.Second),
)

// 注册后台任务（实现 lifecycle.Runnable）
// 如需关闭阶段清理，可额外实现 lifecycle.Cleaner（按注册逆序执行）
m.Register(httpServerRunnable)
m.Register(metricsWorkerRunnable)

// 启动并阻塞：收到 SIGINT/SIGTERM 或任务异常后开始关闭
if err := m.Start(context.Background()); err != nil {
    log.Printf("lifecycle exited with error: %v", err)
}
```

### asynqx — Asynq 任务封装

`asynqx` 提供统一的异步任务生产/消费封装（日志、指标、序列化、`lifecycle` 托管），并支持可选任务状态持久化。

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

// 3) lifecycle 托管 worker
m := lifecycle.NewManager()
m.Register(worker)
_ = m.Start(context.Background())
```

状态持久化状态机语义：
- `CREATED`（调用方事务内写入）
- `QUEUED`（成功入队）
- `RUNNING`（进入消费生命周期，含重试等待）
- `SUCCESS | FAILED`（最终态，`FAILED` 表示最终失败）

详细文档见：
- [asynqx/README.md](asynqx/README.md)
- [asynqx/example/main.go](asynqx/example/main.go)
- [asynqx/gormasynqx/example/main.go](asynqx/gormasynqx/example/main.go)

### cronx — 定时任务（本地 + 分布式）

```go
tracer := otel.Tracer("cronx")

// 本地模式：每个实例独立触发
s, _ := cronx.New(
    cronx.WithMode(cronx.ModeLocal),
    cronx.WithLogger(myLogger),
    cronx.WithMetrics(promcronx.DefaultMetrics()),
    cronx.WithExecutionContextBuilder(func(meta cronx.JobMeta) (context.Context, func(string, error)) {
        // 每次任务触发创建新的执行上下文（可作为 trace root）
        ctx, span := tracer.Start(context.Background(), "cron."+meta.JobName)
        return ctx, func(status string, err error) {
            if err != nil {
                span.RecordError(err)
            }
            span.SetAttributes(attribute.String("cron.status", status))
            span.End()
        }
    }),
)

s.Register("heartbeat", "*/10 * * * * *", func(ctx context.Context) error {
    return nil
})

// 分布式模式：触发前先抢 redis 锁，抢到才执行
mutex := redislock.New(redisClient)
dist, _ := cronx.New(
    cronx.WithMode(cronx.ModeRedisLock),
    cronx.WithMutex(mutex),
)
dist.Register("settle", "0 */1 * * * *", settleFn,
    cronx.WithJobStrictPeriod(time.Minute), // 每个分钟槽最多执行一次（at-most-once）
)
```

完整可运行示例见 [cronx/example/main.go](cronx/example/main.go)。
示例中 `newTraceExecutionContextBuilder` 演示了如何把 trace/span 放进 `ctx`，并在 `SlogAdapter.Log` 里从 `ctx` 提取 `trace_id` / `span_id` 输出。

说明：`WithJobStrictPeriod` 的取舍是“宁可丢，不重跑”。
它解决重复执行问题，但在 Redis 不可用、抢锁超时、实例异常等情况下，某些周期可能被跳过，默认不会自动补偿。

如果你使用 go-zero：
- HTTP/RPC 入口链路的 `trace_id` 由 go-zero 中间件创建。
- cron 任务没有请求入口，建议通过 `WithExecutionContextBuilder` 在触发点创建 trace root。
- 后续只要 `ctx` 不中断，`cronx`/`gormx`/`redisx`/`asynqx` 的日志与指标都能拿到同一条链路的 trace 信息。

`promasynqx.DefaultMetrics()` 默认提供：
- `asynq_tasks_total{operation,task_type,queue,status}`
- `asynq_task_duration_seconds{operation,task_type,queue}`
- `asynq_task_errors_total{operation,task_type,queue,error_kind}`

其中 `error_kind` 默认分类：`retryable` / `skip_retry` / `revoke_task` / `panic` / `duplicate_task` / `task_id_conflict` / `timeout` / `canceled`。

自定义 `gormx` / `redisx` / `asynqx` / `lifecycle` 的 logger 时，`level` 参数统一使用 `loglevel.Level`，常量为 `loglevel.Debug` / `loglevel.Info` / `loglevel.Warn` / `loglevel.Error`。

### notify — 通知告警

```go
// 创建飞书机器人通知器
feishu := notify.NewFeishu("https://open.feishu.cn/open-apis/bot/v2/hook/YOUR_TOKEN")

// 发送告警
feishu.Send(ctx, notify.Message{
    Title:   "任务失败",
    Content: "订单同步重试 3 次后失败: connection refused",
    Level:   notify.LevelError,
})

// 多渠道广播
multi := notify.Multi(feishu1, feishu2)
multi.Send(ctx, notify.Message{
    Title:   "系统告警",
    Content: "数据库连接池使用率超过 90%",
    Level:   notify.LevelWarning,
})
```

### suppress — 高频日志抑制

```go
// 创建抑制器：10s 窗口，每窗口前 1 条打完整日志
s := suppress.New(
    suppress.WithWindow(10*time.Second),
    suppress.WithFirstN(1),
)

// 在高频调用路径中
s.Do(func(e suppress.Event) {
    if e.IsFirst {
        log.Printf("慢查询: sql=%s cost=%v", sql, cost)
    }
    if e.IsSummary {
        log.Printf("过去 %v 内共 %d 次慢查询", e.Window, e.Count)
    }
})

// 按 key 隔离的多事件源抑制
g := suppress.NewGroup(suppress.WithWindow(5 * time.Second))
g.Do("user-query", func(e suppress.Event) { /* ... */ })
g.Do("order-sync", func(e suppress.Event) { /* ... */ })
```

## 版本管理

推送代码后打 tag 发版：

```bash
git tag v0.1.0
git push origin v0.1.0
```

其他项目指定版本引入：

```bash
go get gitlab.fx696.com/trade/kit@v0.1.0
```
