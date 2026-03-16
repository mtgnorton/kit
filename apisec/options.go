package apisec

import (
	"crypto/rand"
	"io"
	"time"
)

const (
	defaultTimestampWindow = 5 * time.Minute
	defaultSecretTTL       = 24 * time.Hour
	defaultRotateBefore    = 5 * time.Minute
	defaultOldSecretGrace  = 1 * time.Minute
	defaultL1CacheTTL      = 10 * time.Second
	defaultL1Cleanup       = 10 * time.Second
	defaultNonceSize       = 16
	defaultSecretSize      = 32
)

// Config 保存 apisec 配置，使用 Option 调整。
type Config struct {
	store Store

	timestampWindow time.Duration
	secretTTL       time.Duration
	rotateBefore    time.Duration
	oldSecretGrace  time.Duration

	l1CacheTTL time.Duration
	l1Cleanup  time.Duration

	secretSize int

	publicUserSecret string

	now        func() time.Time
	randReader io.Reader
}

// Option 配置 apisec.Service。
type Option func(*Config)

func newConfig(opts ...Option) *Config {
	cfg := &Config{
		timestampWindow: defaultTimestampWindow,
		secretTTL:       defaultSecretTTL,
		rotateBefore:    defaultRotateBefore,
		oldSecretGrace:  defaultOldSecretGrace,
		l1CacheTTL:      defaultL1CacheTTL,
		l1Cleanup:       defaultL1Cleanup,
		secretSize:      defaultSecretSize,
		now:             time.Now,
		randReader:      rand.Reader,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(cfg)
		}
	}
	return cfg
}

// WithStore 设置二级存储实现（必须）。
func WithStore(store Store) Option {
	return func(c *Config) {
		if store != nil {
			c.store = store
		}
	}
}

// WithTimestampWindow 设置 timestamp 最大允许偏差窗口。
func WithTimestampWindow(d time.Duration) Option {
	return func(c *Config) {
		if d > 0 {
			c.timestampWindow = d
		}
	}
}

// WithSecretTTL 设置 user secret 有效期。
func WithSecretTTL(d time.Duration) Option {
	return func(c *Config) {
		if d > 0 {
			c.secretTTL = d
		}
	}
}

// WithRotateBefore 设置“多久前需要轮换 secret”的阈值。
func WithRotateBefore(d time.Duration) Option {
	return func(c *Config) {
		if d > 0 {
			c.rotateBefore = d
		}
	}
}

// WithOldSecretGrace 设置旧 secret 宽限时间，最小 1 分钟。
func WithOldSecretGrace(d time.Duration) Option {
	return func(c *Config) {
		if d < time.Minute {
			d = time.Minute
		}
		c.oldSecretGrace = d
	}
}

// WithL1CacheTTL 设置一级缓存（cachex）TTL。
func WithL1CacheTTL(d time.Duration) Option {
	return func(c *Config) {
		if d >= 0 {
			c.l1CacheTTL = d
		}
	}
}

// WithL1Cleanup 设置一级缓存后台清理周期。
func WithL1Cleanup(d time.Duration) Option {
	return func(c *Config) {
		if d >= 0 {
			c.l1Cleanup = d
		}
	}
}

// WithSecretSize 设置生成 UserSecret 的随机字节数。
func WithSecretSize(n int) Option {
	return func(c *Config) {
		if n > 0 {
			c.secretSize = n
		}
	}
}

// WithPublicUserSecret 设置 uid=0 场景的固定 secret。
func WithPublicUserSecret(secret string) Option {
	return func(c *Config) {
		c.publicUserSecret = secret
	}
}

// withNow 仅用于测试。
func withNow(nowFn func() time.Time) Option {
	return func(c *Config) {
		if nowFn != nil {
			c.now = nowFn
		}
	}
}

// withRandReader 仅用于测试。
func withRandReader(r io.Reader) Option {
	return func(c *Config) {
		if r != nil {
			c.randReader = r
		}
	}
}
