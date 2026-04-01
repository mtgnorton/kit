package redisx

import (
	"context"
	"errors"
	"net"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
	"gitlab.fx696.com/trade/kit/internal/callerx"
	"gitlab.fx696.com/trade/kit/loglevel"
	oteltrace "go.opentelemetry.io/otel/trace"
)

// MetricsFunc 记录 Redis 命令指标。
// cmd: 命令名 (GET, SET 等); duration: 执行时长; err: 错误 (成功时为 nil, redis.Nil 不算错误)。
type MetricsFunc func(ctx context.Context, cmd string, duration time.Duration, err error)

const (
	maxLogLength         = 500
	defaultSlowThreshold = 100 * time.Millisecond
	defaultPingTimeout   = 3 * time.Second
)

var redisCallerSkipPrefixes = []string{
	"gitlab.fx696.com/trade/kit/redisx",
	"github.com/redis/go-redis/v9",
}

var ErrAddrRequired = errors.New("redisx: addr is required")

// Config 存储 Redis 客户端配置，请通过 Option 自定义。
type Config struct {
	addr          string
	username      string
	password      string
	db            int
	maxRetries    int
	slowThreshold time.Duration
	pingTimeout   time.Duration
	logger        ContextLogger
	loggerCaller  bool
	metrics       MetricsFunc
}

// Option 配置一个 redisx 客户端实例。
type Option func(*Config)

func newConfig(opts ...Option) *Config {
	c := &Config{
		slowThreshold: defaultSlowThreshold,
		pingTimeout:   defaultPingTimeout,
		logger:        NoopLogger{},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	return c
}

// WithAddr 设置 Redis 地址，示例：127.0.0.1:6379。
func WithAddr(addr string) Option {
	return func(c *Config) {
		c.addr = strings.TrimSpace(addr)
	}
}

// WithUsername 设置 Redis 用户名（ACL 模式）。
func WithUsername(username string) Option {
	return func(c *Config) {
		c.username = username
	}
}

// WithPassword 设置 Redis 密码。
func WithPassword(password string) Option {
	return func(c *Config) {
		c.password = password
	}
}

// WithDB 设置 Redis DB 编号。
func WithDB(db int) Option {
	return func(c *Config) {
		c.db = db
	}
}

// WithMaxRetries 设置 Redis 命令最大重试次数。
func WithMaxRetries(n int) Option {
	return func(c *Config) {
		c.maxRetries = n
	}
}

// WithSlowThreshold 设置慢命令阈值。d <= 0 时保持默认值 100ms。
func WithSlowThreshold(d time.Duration) Option {
	return func(c *Config) {
		if d > 0 {
			c.slowThreshold = d
		}
	}
}

// WithPingTimeout 设置初始化 Ping 超时。d <= 0 时保持默认值 3s。
func WithPingTimeout(d time.Duration) Option {
	return func(c *Config) {
		if d > 0 {
			c.pingTimeout = d
		}
	}
}

// WithLogger 注入日志实现；nil 会被忽略。
func WithLogger(logger ContextLogger) Option {
	return func(c *Config) {
		if logger != nil {
			c.logger = logger
		}
	}
}

// WithLoggerCaller 设置是否附带日志 caller。
// 开启后会在每次写日志时解析业务调用位置，存在额外性能开销。
func WithLoggerCaller(enable bool) Option {
	return func(c *Config) {
		c.loggerCaller = enable
	}
}

// WithMetrics 注入指标回调。
func WithMetrics(metrics MetricsFunc) Option {
	return func(c *Config) {
		c.metrics = metrics
	}
}

// NewRedisClient 创建 Redis 客户端
func NewRedisClient(opts ...Option) (*redis.Client, error) {
	cfg := newConfig(opts...)
	if cfg.addr == "" {
		return nil, ErrAddrRequired
	}

	cli := redis.NewClient(&redis.Options{
		Addr:       cfg.addr,
		Username:   cfg.username,
		Password:   cfg.password,
		DB:         cfg.db,
		MaxRetries: cfg.maxRetries,
	})

	cli.AddHook(newRedisHook(cfg.slowThreshold, cfg.logger, cfg.loggerCaller, cfg.metrics))

	// Ping 检测连接
	ctx, cancel := context.WithTimeout(context.Background(), cfg.pingTimeout)
	defer cancel()
	if err := cli.Ping(ctx).Err(); err != nil {
		return nil, err
	}

	return cli, nil
}

type redisHook struct {
	slowThreshold time.Duration
	logger        ContextLogger
	loggerCaller  bool
	metrics       MetricsFunc
}

func newRedisHook(slowThreshold time.Duration, logger ContextLogger, loggerCaller bool, metrics MetricsFunc) *redisHook {
	return &redisHook{
		slowThreshold: slowThreshold,
		logger:        logger,
		loggerCaller:  loggerCaller,
		metrics:       metrics,
	}
}

func (r *redisHook) DialHook(next redis.DialHook) redis.DialHook {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		return next(ctx, network, addr)
	}
}

func (r *redisHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		startTime := time.Now()
		err := next(ctx, cmd)
		duration := time.Since(startTime)

		r.logCmd(ctx, duration, []redis.Cmder{cmd}, err)
		r.recordMetrics(ctx, duration, []redis.Cmder{cmd}, err)
		return err
	}
}

func (r *redisHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []redis.Cmder) error {
		startTime := time.Now()
		err := next(ctx, cmds)
		duration := time.Since(startTime)

		r.logCmd(ctx, duration, cmds, err)
		r.recordMetrics(ctx, duration, cmds, err)
		return err
	}
}

// logCmd 统一的结构化日志处理方法
func (r *redisHook) logCmd(ctx context.Context, duration time.Duration, cmds []redis.Cmder, err error) {
	// 准备结构化字段
	fields := LogFields{
		Command:  formatCmds(cmds),
		Duration: duration.Milliseconds(),
	}
	fields = withRuntimeFields(ctx, fields, r.loggerCaller)

	switch {
	// redis.Nil 是正常业务情况 (Key不存在)，不作为错误记录
	case err != nil && !errors.Is(err, redis.Nil):
		fields.Error = err.Error()
		r.logger.Log(ctx, loglevel.Error, MsgRedisFailed, fields)
	case duration > r.slowThreshold && r.slowThreshold != 0:
		r.logger.Log(ctx, loglevel.Warn, MsgSlowRedis, fields)
	default:
		r.logger.Log(ctx, loglevel.Debug, MsgRedisExecuted, fields)
	}
}

// recordMetrics 调用指标回调
func (r *redisHook) recordMetrics(ctx context.Context, duration time.Duration, cmds []redis.Cmder, err error) {
	if r.metrics == nil {
		return
	}

	// redis.Nil 是正常业务情况，不算错误
	metricsErr := err
	if errors.Is(err, redis.Nil) {
		metricsErr = nil
	}

	// 为每个命令单独记录指标
	for _, cmd := range cmds {
		r.metrics(ctx, extractCmdName(cmd), duration, metricsErr)
	}
}

// extractCmdName 从 Cmder 提取命令名 (如 GET, SET, HGET 等)
func extractCmdName(cmd redis.Cmder) string {
	return strings.ToUpper(cmd.Name())
}

// formatCmds 辅助函数：格式化并截断命令
func formatCmds(cmds []redis.Cmder) string {
	var sb strings.Builder
	for i, cmd := range cmds {
		if i > 0 {
			sb.WriteString("; ")
		}
		sb.WriteString(cmd.String())
		if sb.Len() > maxLogLength {
			sb.WriteString("... (truncated)")
			return sb.String()
		}
	}
	return sb.String()
}

func withTraceFields(ctx context.Context, fields LogFields) LogFields {
	if ctx == nil {
		return fields
	}
	spanCtx := oteltrace.SpanContextFromContext(ctx)
	if spanCtx.HasTraceID() {
		fields.TraceID = spanCtx.TraceID().String()
	}
	if spanCtx.HasSpanID() {
		fields.SpanID = spanCtx.SpanID().String()
	}
	return fields
}

func withRuntimeFields(ctx context.Context, fields LogFields, enableCaller bool) LogFields {
	fields = withTraceFields(ctx, fields)
	if enableCaller {
		fields.Caller = callerx.FirstOutside(0, redisCallerSkipPrefixes...)
	}
	return fields
}
