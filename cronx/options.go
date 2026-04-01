package cronx

import (
	"context"
	"strings"
	"sync/atomic"
	"time"

	"github.com/robfig/cron/v3"
	"gitlab.fx696.com/trade/kit/redislock"
)

// === 核心数据结构 ===

// Config 存储 Scheduler 配置，请通过 Option 自定义。
// 所有字段均为私有，仅通过 functional options 赋值，防止构造后被外部篡改。
type Config struct {
	name               string         // 调度器实例名，用于日志和指标区分
	mode               Mode           // local 或 redislock
	location           *time.Location // cron 表达式解析时区
	logger             ContextLogger  // 结构化日志实现
	loggerCaller       bool           // 是否计算日志 caller
	metrics            MetricsFunc    // 指标上报回调
	execCtxBuilder     ExecutionContextBuilder
	mutex              redislock.Mutex // 分布式锁底层实现（仅 redislock 模式必填）
	lockPrefix         string          // Redis 锁 key 前缀
	lockTTL            time.Duration   // 默认执行锁 TTL
	lockAcquireTimeout time.Duration   // 单次抢锁超时
	lockAutoRefresh    bool            // 是否自动续期（防长任务锁过期）
	lockRefreshWithCtx bool            // 续期是否跟随任务 ctx（通常 false，避免任务超时导致锁提前释放）
	parser             cron.Parser     // cron 表达式解析器（默认支持可选秒）
	recoverPanics      bool            // 是否拦截 handler panic
	shutdownTimeout    time.Duration   // 优雅关闭等待超时
}

// Option 配置一个 Scheduler 实例。
type Option func(*Config)

// JobMeta 描述一次任务触发的元信息。
// 可用于构建任务执行上下文（例如注入 trace、统一标签等）。
type JobMeta struct {
	Scheduler  string
	Mode       Mode
	JobName    string
	Spec       string
	EntryID    int64
	LockKey    string
	Concurrent bool
	Period     time.Duration
}

// ExecutionContextBuilder 构建一次任务执行的上下文。
// 返回值：
//   - ctx: 本次任务全链路使用的根上下文（nil 时回退到 context.Background）
//   - finish: 任务结束回调（可选），会在 executeJob 收敛路径上收到最终 status/err
//
// status 取值见 status 常量（StatusSuccess/StatusError/StatusTimeout/...）。
// err 在成功和被动跳过场景下通常为 nil。
type ExecutionContextBuilder func(meta JobMeta) (ctx context.Context, finish func(status string, err error))

// newConfig 构造默认配置并应用用户 options。
// 核心职责：提供安全的默认值，确保零配置即可运行（ModeLocal）。
func newConfig(opts ...Option) *Config {
	c := &Config{
		name:               defaultSchedulerName,
		mode:               ModeLocal,
		location:           time.Local,
		logger:             NoopLogger{},
		lockPrefix:         defaultLockPrefix,
		lockTTL:            defaultLockTTL,
		lockAcquireTimeout: defaultLockAcquireTimeout,
		lockAutoRefresh:    true,
		lockRefreshWithCtx: false,
		shutdownTimeout:    defaultShutdownTimeout,
		// [注意] SecondOptional 让 cron 表达式的秒字段可选：
		// "*/5 * * * *" → 五分钟一次；"*/5 * * * * *" → 五秒一次。
		parser: cron.NewParser(
			cron.SecondOptional |
				cron.Minute |
				cron.Hour |
				cron.Dom |
				cron.Month |
				cron.Dow |
				cron.Descriptor,
		),
		recoverPanics: true,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	return c
}

// === Scheduler 级 Options ===

// WithName 设置调度器名称，体现在日志和指标的 scheduler 标签中。
func WithName(name string) Option {
	return func(c *Config) {
		name = strings.TrimSpace(name)
		if name != "" {
			c.name = name
		}
	}
}

// WithMode 设置运行模式。
func WithMode(mode Mode) Option {
	return func(c *Config) {
		c.mode = mode
	}
}

// WithLocation 设置 cron 时区，影响 cron 表达式中时间字段的解析。
func WithLocation(loc *time.Location) Option {
	return func(c *Config) {
		if loc != nil {
			c.location = loc
		}
	}
}

// WithLogger 设置日志实现。
func WithLogger(logger ContextLogger) Option {
	return func(c *Config) {
		if logger != nil {
			c.logger = logger
		}
	}
}

// WithLoggerCaller 设置日志是否附带 caller。
func WithLoggerCaller(enable bool) Option {
	return func(c *Config) {
		c.loggerCaller = enable
	}
}

// WithMetrics 设置指标回调，每次任务触发（含跳过）都会调用。
func WithMetrics(metrics MetricsFunc) Option {
	return func(c *Config) {
		c.metrics = metrics
	}
}

// WithExecutionContextBuilder 设置任务执行上下文构建器。
// 典型用途：为每次 cron 触发创建新的 trace root、注入统一上下文字段。
func WithExecutionContextBuilder(builder ExecutionContextBuilder) Option {
	return func(c *Config) {
		if builder != nil {
			c.execCtxBuilder = builder
		}
	}
}

// WithMutex 设置 redislock 实现（仅 redislock 模式必填）。
// 副作用：传入的 Mutex 将被 Scheduler 内部持有并在每次任务触发时调用 Lock。
func WithMutex(mutex redislock.Mutex) Option {
	return func(c *Config) {
		c.mutex = mutex
	}
}

// WithLockPrefix 设置分布式锁 key 前缀。
// 若任务未通过 WithJobLockKey 显式指定 key，则自动拼接为 prefix + jobName。
func WithLockPrefix(prefix string) Option {
	return func(c *Config) {
		prefix = strings.TrimSpace(prefix)
		if prefix != "" {
			c.lockPrefix = prefix
		}
	}
}

// WithLockTTL 设置默认执行锁 TTL，可被 WithJobLockTTL 覆盖。
func WithLockTTL(ttl time.Duration) Option {
	return func(c *Config) {
		if ttl > 0 {
			c.lockTTL = ttl
		}
	}
}

// WithLockAcquireTimeout 设置单次抢锁超时。
// [防御点] 超时后直接放弃，不阻塞下一个 cron tick。
func WithLockAcquireTimeout(timeout time.Duration) Option {
	return func(c *Config) {
		if timeout > 0 {
			c.lockAcquireTimeout = timeout
		}
	}
}

// WithLockAutoRefresh 设置锁是否自动续期（默认 true）。
// 开启后 redislock 内部会在锁快过期时自动续期，防止长任务执行期间锁过期导致其他实例误入。
func WithLockAutoRefresh(enable bool) Option {
	return func(c *Config) {
		c.lockAutoRefresh = enable
	}
}

// WithLockRefreshWithContext 设置续期是否跟随任务 context（默认 false）。
// 设为 true 时，任务 ctx 取消后续期也会停止；长任务场景通常保持 false。
func WithLockRefreshWithContext(enable bool) Option {
	return func(c *Config) {
		c.lockRefreshWithCtx = enable
	}
}

// WithRecoverPanics 设置是否捕获任务 panic（默认 true）。
// 开启后 panic 会被转为 StatusPanic 上报，不会导致整个 goroutine 崩溃。
func WithRecoverPanics(enable bool) Option {
	return func(c *Config) {
		c.recoverPanics = enable
	}
}

// WithShutdownTimeout 设置优雅关闭等待超时（默认 30s）。
// shutdown 时等待正在执行的任务完成，超过此时间强制退出。
func WithShutdownTimeout(timeout time.Duration) Option {
	return func(c *Config) {
		if timeout > 0 {
			c.shutdownTimeout = timeout
		}
	}
}

// === 任务级 Options ===

// JobOption 配置单个任务的行为。
type JobOption func(*jobConfig)

// jobConfig 任务级配置中间体，由 JobOption 填充后在 Register 时合并到 jobEntry。
type jobConfig struct {
	timeout         time.Duration // 单次执行超时
	allowConcurrent bool          // 是否允许单实例内并发
	lockKey         string        // 自定义 Redis 锁 key
	lockTTL         time.Duration // 自定义执行锁 TTL
	strictPeriodSet bool          // 标记用户是否显式设置了严格周期（区分零值）
	strictPeriod    time.Duration // 严格周期长度
	strictSlotTTL   time.Duration // 严格周期 slot 去重标记 TTL
}

// newJobConfig 构造并应用任务级 options。
func newJobConfig(opts ...JobOption) *jobConfig {
	c := &jobConfig{}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	return c
}

// WithJobTimeout 设置任务超时；<=0 表示不设置超时。
// 超时后 handler 收到的 ctx 会被取消，返回 context.DeadlineExceeded。
func WithJobTimeout(timeout time.Duration) JobOption {
	return func(c *jobConfig) {
		if timeout > 0 {
			c.timeout = timeout
		}
	}
}

// WithJobAllowConcurrent 设置任务是否允许并发执行（默认 false）。
// false 时使用 atomic.Bool 做单实例内并发护栏，上一次未完成则跳过本次触发。
func WithJobAllowConcurrent(allow bool) JobOption {
	return func(c *jobConfig) {
		c.allowConcurrent = allow
	}
}

// WithJobLockKey 设置任务分布式锁 key（仅 redislock 模式使用）。
// 未设置时自动拼接为 lockPrefix + jobName。
// 生产环境推荐显式指定，避免任务重命名导致锁 key 变更。
func WithJobLockKey(lockKey string) JobOption {
	return func(c *jobConfig) {
		c.lockKey = strings.TrimSpace(lockKey)
	}
}

// WithJobLockTTL 设置任务分布式锁时长（仅 redislock 模式使用），覆盖全局 WithLockTTL。
func WithJobLockTTL(ttl time.Duration) JobOption {
	return func(c *jobConfig) {
		if ttl > 0 {
			c.lockTTL = ttl
		}
	}
}

// WithJobStrictPeriod 开启严格周期模式（全局按时间槽去重）。
//
// 设计语义（关键边界）：
// 1. 它保证的是"每个周期槽最多执行一次"（at-most-once），不是 exactly-once。
// 2. 如果实例全挂、Redis 异常或抢锁超时，该周期可能丢失，不会自动补跑。
// 3. 该模式依赖 redislock（需要 ModeRedisLock + WithMutex）。
// 4. period 不强制与 cron spec 对齐，但生产建议尽量对齐：
//   - period == spec 间隔：语义最直观，通常首选。
//   - period > spec 间隔：会主动降频，多个触发会落到同一槽被跳过。
//   - period < spec 间隔：去重收益通常较小，且在多实例触发抖动时更容易跨槽。
//
// 例子：period=1m 时，同一 job 在同一个分钟槽内，最多只有一个实例能执行一次。
func WithJobStrictPeriod(period time.Duration) JobOption {
	return func(c *jobConfig) {
		c.strictPeriodSet = true
		c.strictPeriod = period
	}
}

// WithJobStrictSlotTTL 设置严格周期模式下 slot 去重标记的 TTL。
//
// 默认值是 max(2*period, 3s)。
// TTL 越大，越不容易因为时钟偏差导致同槽重复；但 Redis 中临时 key 保留时间会更长。
func WithJobStrictSlotTTL(ttl time.Duration) JobOption {
	return func(c *jobConfig) {
		if ttl > 0 {
			c.strictSlotTTL = ttl
		}
	}
}

// === 任务运行时结构 ===

// jobEntry 是注册后的任务运行时表示，包含配置快照和运行状态。
type jobEntry struct {
	name            string        // 任务唯一标识
	spec            string        // cron 表达式
	handler         Handler       // 业务回调
	timeout         time.Duration // 单次超时
	allowConcurrent bool          // 单实例内是否允许并发
	caller          string        // 任务注册位置
	lockKey         string        // 完整的 Redis 锁 key（已拼接前缀）
	lockTTL         time.Duration // 执行锁 TTL
	strictPeriod    time.Duration // 严格周期长度（0 表示未启用）
	strictSlotTTL   time.Duration // 严格周期 slot 标记 TTL
	cronEntryID     cron.EntryID  // robfig/cron 返回的条目 ID，用于 Remove
	running         atomic.Bool   // 单实例内并发护栏，CompareAndSwap 实现无锁互斥
}

// baseFields 构造包含通用字段的 LogFields 模板，减少 executeJob 中的日志构造重复。
func (j *jobEntry) baseFields(cfg *Config) LogFields {
	return LogFields{
		Scheduler:  cfg.name,
		Mode:       string(cfg.mode),
		JobName:    j.name,
		Spec:       j.spec,
		LockKey:    j.lockKey,
		Concurrent: j.allowConcurrent,
		PeriodMs:   j.strictPeriod.Milliseconds(),
		Caller:     j.caller,
	}
}

// JobInfo 供外部观察当前已注册任务的只读快照。
type JobInfo struct {
	Name            string
	Spec            string
	EntryID         int64
	Timeout         time.Duration
	AllowConcurrent bool
	LockKey         string
	LockTTL         time.Duration
	StrictPeriod    time.Duration
	StrictSlotTTL   time.Duration
}
