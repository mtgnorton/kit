package scheduler

import (
	"strings"
	"time"

	"github.com/robfig/cron/v3"
	"gitlab.fx696.com/trade/kit/redislock"
)

const (
	defaultSchedulerName           = "scheduler"
	defaultClusterRunLockPrefix    = "scheduler:lock:"
	defaultClusterRunLockTTL       = 30 * time.Second
	defaultClusterLockAcquireDelay = 1 * time.Second
	defaultShutdownTimeout         = 30 * time.Second
)

type Mode string

const (
	ModeLocal     Mode = "local"
	ModeClustered Mode = "clustered"
)

type Config struct {
	name                      string
	mode                      Mode
	location                  *time.Location
	logger                    ContextLogger
	metrics                   MetricsFunc
	mutex                     redislock.Mutex
	clusterRunLockPrefix      string
	clusterRunLockTTL         time.Duration
	clusterLockAcquireTimeout time.Duration
	parser                    cron.Parser
	recoverPanics             bool
	shutdownTimeout           time.Duration
}

type Option func(*Config)

func newConfig(opts ...Option) *Config {
	cfg := &Config{
		name:                      defaultSchedulerName,
		mode:                      ModeLocal,
		location:                  time.Local,
		logger:                    NoopLogger{},
		clusterRunLockPrefix:      defaultClusterRunLockPrefix,
		clusterRunLockTTL:         defaultClusterRunLockTTL,
		clusterLockAcquireTimeout: defaultClusterLockAcquireDelay,
		shutdownTimeout:           defaultShutdownTimeout,
		recoverPanics:             true,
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

func NewLocal(opts ...Option) (*Scheduler, error) {
	cfg := newConfig(opts...)
	cfg.mode = ModeLocal
	return newScheduler(cfg)
}

func NewClustered(mutex redislock.Mutex, opts ...Option) (*Scheduler, error) {
	cfg := newConfig(opts...)
	cfg.mode = ModeClustered
	cfg.mutex = mutex
	return newScheduler(cfg)
}

func WithName(name string) Option {
	return func(cfg *Config) {
		name = strings.TrimSpace(name)
		if name != "" {
			cfg.name = name
		}
	}
}

func WithLocation(loc *time.Location) Option {
	return func(cfg *Config) {
		if loc != nil {
			cfg.location = loc
		}
	}
}

func WithClusterRunLockPrefix(prefix string) Option {
	return func(cfg *Config) {
		prefix = strings.TrimSpace(prefix)
		if prefix != "" {
			cfg.clusterRunLockPrefix = prefix
		}
	}
}

func WithClusterRunLockTTL(ttl time.Duration) Option {
	return func(cfg *Config) {
		if ttl > 0 {
			cfg.clusterRunLockTTL = ttl
		}
	}
}

func WithClusterLockAcquireTimeout(timeout time.Duration) Option {
	return func(cfg *Config) {
		if timeout > 0 {
			cfg.clusterLockAcquireTimeout = timeout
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
