package scheduler

import (
	"strings"
	"time"

	"github.com/robfig/cron/v3"
	"gitlab.fx696.com/trade/kit/redislock"
)

const (
	defaultSchedulerName      = "scheduler"
	defaultLockPrefix         = "scheduler:lock:"
	defaultLockTTL            = 30 * time.Second
	defaultLockAcquireTimeout = 1 * time.Second
	defaultShutdownTimeout    = 30 * time.Second
)

type Config struct {
	name               string
	mode               Mode
	location           *time.Location
	logger             ContextLogger
	metrics            MetricsFunc
	mutex              redislock.Mutex
	lockPrefix         string
	lockTTL            time.Duration
	lockAcquireTimeout time.Duration
	parser             cron.Parser
	recoverPanics      bool
	shutdownTimeout    time.Duration
}

type Option func(*Config)

func newConfig(opts ...Option) *Config {
	cfg := &Config{
		name:               defaultSchedulerName,
		mode:               ModeLocal,
		location:           time.Local,
		logger:             NoopLogger{},
		lockPrefix:         defaultLockPrefix,
		lockTTL:            defaultLockTTL,
		lockAcquireTimeout: defaultLockAcquireTimeout,
		shutdownTimeout:    defaultShutdownTimeout,
		recoverPanics:      true,
		parser: cron.NewParser(
			cron.SecondOptional |
				cron.Minute |
				cron.Hour |
				cron.Dom |
				cron.Month |
				cron.Dow |
				cron.Descriptor,
		),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(cfg)
		}
	}
	return cfg
}

func WithName(name string) Option {
	return func(cfg *Config) {
		name = strings.TrimSpace(name)
		if name != "" {
			cfg.name = name
		}
	}
}

func WithMode(mode Mode) Option {
	return func(cfg *Config) {
		cfg.mode = mode
	}
}

func WithLocation(loc *time.Location) Option {
	return func(cfg *Config) {
		if loc != nil {
			cfg.location = loc
		}
	}
}

func WithMutex(mutex redislock.Mutex) Option {
	return func(cfg *Config) {
		cfg.mutex = mutex
	}
}

func WithLockPrefix(prefix string) Option {
	return func(cfg *Config) {
		prefix = strings.TrimSpace(prefix)
		if prefix != "" {
			cfg.lockPrefix = prefix
		}
	}
}

func WithLockTTL(ttl time.Duration) Option {
	return func(cfg *Config) {
		if ttl > 0 {
			cfg.lockTTL = ttl
		}
	}
}

func WithLockAcquireTimeout(timeout time.Duration) Option {
	return func(cfg *Config) {
		if timeout > 0 {
			cfg.lockAcquireTimeout = timeout
		}
	}
}

func WithShutdownTimeout(timeout time.Duration) Option {
	return func(cfg *Config) {
		if timeout > 0 {
			cfg.shutdownTimeout = timeout
		}
	}
}

func WithRecoverPanics(enable bool) Option {
	return func(cfg *Config) {
		cfg.recoverPanics = enable
	}
}

func WithLogger(logger ContextLogger) Option {
	return func(cfg *Config) {
		if logger != nil {
			cfg.logger = logger
		}
	}
}

func WithMetrics(metrics MetricsFunc) Option {
	return func(cfg *Config) {
		cfg.metrics = metrics
	}
}
