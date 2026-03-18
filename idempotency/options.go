/*
核心功能：定义 idempotency 模块的配置模型与 Option 注入机制。
系统定位：调用方构造 Service 时，先通过 [idempotency/options] 生成 Config，再交给 Service/Store 执行。
调用链：业务初始化代码 → [idempotency.WithXxx] → newConfig → idempotency.New。
输入/输出：
  - 输入：若干 Option。
  - 输出：带默认值且可覆盖的 Config。
  - 配置语义：
    1) defaultScope=default：避免空作用域造成 key 混用。
    2) processingTTL=30s：限制“处理中”占位时长，防止故障时长期卡死。
    3) resultTTL=24h：定义回放窗口，平衡幂等一致性与存储成本。
    4) tokenSize=16：owner token 随机字节数，兼顾冲突概率与长度成本。
*/
package idempotency

import (
	"crypto/rand"
	"io"
	"strings"
	"time"
)

// === 默认值常量 ===

const (
	defaultScope         = "default"
	defaultProcessingTTL = 30 * time.Second
	defaultResultTTL     = 24 * time.Hour
	defaultTokenSize     = 16
)

// === 核心数据结构 ===

// Config 保存 idempotency 配置，使用 Option 调整。
type Config struct {
	store Store

	defaultScope  string
	processingTTL time.Duration
	resultTTL     time.Duration
	tokenSize     int

	now        func() time.Time
	randReader io.Reader
}

// Option 配置 idempotency.Service。
type Option func(*Config)

// === 配置初始化 ===

// newConfig 聚合默认值与外部 Option。
// 核心职责：产出一个可直接被 Service 使用的完整配置对象。
// 副作用：无外部 I/O；会就地修改 cfg 指针字段。
func newConfig(opts ...Option) *Config {
	cfg := &Config{
		defaultScope:  defaultScope,
		processingTTL: defaultProcessingTTL,
		resultTTL:     defaultResultTTL,
		tokenSize:     defaultTokenSize,
		now:           time.Now,
		randReader:    rand.Reader,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(cfg)
		}
	}
	return cfg
}

// === 导出 Option ===

// WithStore 设置存储实现（必须）。
// 核心职责：注入状态存储能力，承接幂等状态读写。
// 副作用：修改 Config.store。
func WithStore(store Store) Option {
	return func(c *Config) {
		if store != nil {
			c.store = store
		}
	}
}

// WithDefaultScope 设置默认作用域。
// 核心职责：为未显式传 scope 的请求提供统一命名空间。
// 副作用：修改 Config.defaultScope。
func WithDefaultScope(scope string) Option {
	return func(c *Config) {
		scope = strings.TrimSpace(scope)
		if scope != "" {
			c.defaultScope = scope
		}
	}
}

// WithProcessingTTL 设置 processing 状态过期时间。
// 核心职责：限制“处理中占位”生命周期，避免故障请求永久占坑。
// 副作用：修改 Config.processingTTL。
func WithProcessingTTL(d time.Duration) Option {
	return func(c *Config) {
		if d > 0 {
			c.processingTTL = d
		}
	}
}

// WithResultTTL 设置 completed 状态回放时间。
// 核心职责：定义幂等回放窗口长度。
// 副作用：修改 Config.resultTTL。
func WithResultTTL(d time.Duration) Option {
	return func(c *Config) {
		if d > 0 {
			c.resultTTL = d
		}
	}
}

// WithTokenSize 设置 processing token 随机字节数。
// 核心职责：控制 owner token 长度，影响冲突概率与存储体积。
// 副作用：修改 Config.tokenSize。
func WithTokenSize(n int) Option {
	return func(c *Config) {
		if n > 0 {
			c.tokenSize = n
		}
	}
}

// === 测试专用 Option ===

// withNow 仅用于测试。
// 核心职责：注入可控时间源，便于测试 TTL 与时间边界。
// 副作用：修改 Config.now。
func withNow(nowFn func() time.Time) Option {
	return func(c *Config) {
		if nowFn != nil {
			c.now = nowFn
		}
	}
}

// withRandReader 仅用于测试。
// 核心职责：注入可预测随机源，便于断言 token 行为。
// 副作用：修改 Config.randReader。
func withRandReader(r io.Reader) Option {
	return func(c *Config) {
		if r != nil {
			c.randReader = r
		}
	}
}
