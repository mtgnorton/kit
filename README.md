# kit

Go 后端基础工具库，覆盖统一错误模型、API 响应、安全校验、缓存、数据库与 Redis 接入、分布式锁、接口幂等、异步任务、定时调度、生命周期管理与观测扩展。

## 当前包结构

| 包 | 作用 | 常用入口 |
| --- | --- | --- |
| `apperr` | 业务错误码与错误链 | `apperr.New`、`apperr.Wrap`、`apperr.CodeOf` |
| `apiresp` | 统一 API 响应、错误码映射、日志与翻译 | `apiresp.NewRenderer`、`apiresp.Result` |
| `apiresp/promapiresp` | API 响应指标 | `promapiresp.DefaultMetrics` |
| `apisec` | API 签名、加密、防重放、用户 secret 轮换 | `apisec.NewRedisStore`、`apisec.New`、`IssueSecret`、`VerifyAndDecode` |
| `asynqx` | Asynq 生产者/消费者封装，接入日志、指标与 trace | `asynqx.NewClient`、`asynqx.NewServer`、`Enqueue` |
| `asynqx/promasynqx` | Asynq 指标 | `promasynqx.DefaultMetrics` |
| `cachex` | 泛型本地缓存，支持 TTL、后台清理与 `GetOrLoad` | `cachex.New` |
| `chain` | 通用中间件链 | `chain.New(...).Finally(...)` |
| `convx` | 类型转换工具 | `convx.ToXxx`、`convx.MustXxx` |
| `gormx` | GORM 初始化与日志/指标封装 | `gormx.Open` |
| `gormx/promgormx` | GORM 指标 | `promgormx.DefaultMetrics` |
| `i18n` | 基于 JSON 的多语言翻译 | `i18n.New`、`Load`、`WithLang` |
| `idempotency` | 接口幂等，支持 processing / completed / replay | `idempotency.NewRedisStore`、`idempotency.New`、`Acquire`、`Complete`、`Abort` |
| `lifecycle` | 后台组件统一启动与优雅关闭 | `lifecycle.NewManager` |
| `loglevel` | 日志级别统一定义 | `loglevel.Parse` |
| `notify` | 通知抽象与多路广播 | `notify.NewFeishu`、`notify.Multi` |
| `redislock` | Redis 分布式锁，支持自动续期与自旋等待 | `redislock.New` |
| `redisx` | Redis 客户端封装，支持日志与指标 | `redisx.NewRedisClient` |
| `redisx/promredisx` | Redis 指标 | `promredisx.DefaultMetrics` |
| `retry` | 带退避与重试条件的重试执行器 | `retry.Do`、`retry.Run` |
| `scheduler` | 定时任务调度，支持本地与集群模式 | `scheduler.NewLocal`、`scheduler.NewClustered`、`Register` |
| `scheduler/prom` | 调度指标 | `schedulerprom.DefaultMetrics` |
| `suppress` | 高频日志抑制与聚合 | `suppress.New`、`suppress.NewGroup` |

## 安装

先配置私有仓库：

```bash
go env -w GOPRIVATE=gitlab.fx696.com
```

然后安装：

```bash
go get gitlab.fx696.com/trade/kit@latest
```

按需引入子包即可，不需要一次性全部导入。

## 快速接入

### 1. 业务错误 + 统一响应

```go
func handler(w http.ResponseWriter, req *http.Request) {
	renderer := apiresp.NewRenderer()

	data, err := svc.Do(req.Context())
	if err != nil {
		err = apperr.Wrap(400001, err, "name")
	}

	status, resp := apiresp.Result(renderer, req.Context(), data, err)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(resp)
}
```

### 2. Redis 客户端 + 分布式锁

```go
rdb, err := redisx.NewRedisClient(
	redisx.WithAddr("127.0.0.1:6379"),
)
if err != nil {
	return err
}

mutex := redislock.New(rdb)
lock, err := mutex.Lock(ctx, "order:123", 10*time.Second,
	redislock.WithAutoRefresh(true),
	redislock.WithRetryDelay(time.Second),
)
if err != nil {
	return err
}
defer lock.Unlock(ctx)
```

### 3. 接口幂等

```go
store, err := idempotency.NewRedisStore(rdb)
if err != nil {
	return err
}

svc, err := idempotency.New(
	idempotency.WithStore(store),
	idempotency.WithProcessingTTL(30*time.Second),
	idempotency.WithResultTTL(24*time.Hour),
)
if err != nil {
	return err
}

acq, err := svc.Acquire(ctx, &idempotency.AcquireRequest{
	Scope:       "order",
	Key:         "create:1001",
	Fingerprint: "uid=1001&amount=99",
})
if err != nil {
	return err
}
if acq.Replay != nil {
	return writeReplay(acq.Replay)
}

return svc.Complete(ctx, &idempotency.CompleteRequest{
	Scope:       "order",
	Key:         "create:1001",
	Fingerprint: "uid=1001&amount=99",
	Token:       acq.Token,
	StatusCode:  200,
	Body:        `{"ok":true}`,
})
```

### 4. API 安全

```go
store, err := apisec.NewRedisStore(rdb)
if err != nil {
	return err
}

sec, err := apisec.New(
	apisec.WithStore(store),
	apisec.WithTimestampWindow(5*time.Minute),
)
if err != nil {
	return err
}
defer sec.Close()

session, err := sec.IssueSecret(ctx, userID)
if err != nil {
	return err
}

req, err := apisec.BuildEncryptedRequest(userID, session.UserSecret, "/v1/order/create", params)
if err != nil {
	return err
}

_, err = sec.VerifyAndDecode(ctx, req)
return err
```

### 5. Asynq 任务

```go
redisOpt := asynq.RedisClientOpt{Addr: "127.0.0.1:6379"}
metrics := promasynqx.DefaultMetrics()

mux := asynq.NewServeMux()
mux.HandleFunc("order:create", func(ctx context.Context, task *asynq.Task) error {
	return nil
})

worker, err := asynqx.NewServer(
	asynqx.WithServerRedisConnOpt(redisOpt),
	asynqx.WithServerHandler(mux),
	asynqx.WithServerMetrics(metrics),
)
if err != nil {
	return err
}

client, err := asynqx.NewClient(
	asynqx.WithClientRedisConnOpt(redisOpt),
	asynqx.WithClientMetrics(metrics),
)
if err != nil {
	return err
}
defer client.Close()

_, err = client.Enqueue(ctx, "order:create", payload, asynq.Queue("critical"))
if err != nil {
	return err
}

m := lifecycle.NewManager()
m.Register(worker)
return m.Start(ctx)
```

### 6. 定时任务

```go
s, err := scheduler.NewLocal(
	scheduler.WithName("demo-scheduler"),
	scheduler.WithMetrics(schedulerprom.DefaultMetrics()),
)
if err != nil {
	return err
}

err = s.Register(scheduler.Job{
	Name: "cache-refresh",
	Spec: "@every 30s",
	Handler: func(ctx context.Context) error {
		return refreshCache(ctx)
	},
	Options: scheduler.NewJobOptions(
		scheduler.WithJobTimeout(10 * time.Second),
	),
})
if err != nil {
	return err
}

m := lifecycle.NewManager()
m.Register(s)
return m.Start(ctx)
```

集群单实例执行场景使用 `scheduler.NewClustered(redislock.New(rdb), ...)`。

## 示例目录

当前仓库包含以下可运行示例：

- `apiresp/example/main.go`
- `apisec/example/main.go`
- `asynqx/example/main.go`
- `cachex/example/main.go`
- `convx/example/main.go`
- `gormx/example/main.go`
- `i18n/example/main.go`
- `idempotency/example/main.go`
- `lifecycle/example/main.go`
- `notify/example/main.go`
- `redislock/example/main.go`
- `redisx/example/main.go`
- `retry/example/main.go`
- `scheduler/example/main.go`
- `suppress/example/main.go`

## 接入约定

- 以当前源码导出 API 为准，文档与源码冲突时以源码为准。
- 统一业务错误优先使用 `apperr`，HTTP 输出优先使用 `apiresp`。
- 长生命周期组件如 `asynqx.Server`、`scheduler.Scheduler` 优先交给 `lifecycle.Manager` 托管。
- 需要观测时，优先接对应的 `prom*` 子包，不要在业务层重复造指标轮子。
- 当前定时任务包是 `scheduler`，不是 `cronx`。
- 当前分布式锁入口是 `redislock.New(*redis.Client)`，不是 `redislock.NewMutex(...)`。
- 当前数据库入口是 `gormx.Open(...)`，Redis 入口是 `redisx.NewRedisClient(...)`。
