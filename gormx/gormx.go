package gormx

import (
	"fmt"
	"time"

	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// DriverType 数据库驱动
type DriverType string

const (
	MySQL    DriverType = "mysql"
	Postgres DriverType = "postgres"
	SQLite   DriverType = "sqlite"
)

// Config 数据库配置
type Config struct {
	// 连接池配置
	MaxIdleConns    int
	MaxOpenConns    int
	ConnMaxLifetime time.Duration
	ConnMaxIdleTime time.Duration

	// GORM 核心行为配置
	DefaultStringSize         uint
	DisableDatetimePrecision  bool
	DontSupportRenameIndex    bool
	DontSupportRenameColumn   bool
	SkipInitializeWithVersion bool

	// GORM 高级配置
	PrepareStmt              bool // 预编译语句缓存
	DisableNestedTransaction bool // 禁用嵌套事务
	PingOnOpen               bool // 连接时执行 Ping 检查

	// 日志与监控
	gormLogger  logger.Interface    // 最终传给 gorm 的 logger
	metricHooks []func(db *gorm.DB) // 监控钩子
}

type Option func(*Config)

// NewConfig 创建默认配置
func NewConfig() *Config {
	return &Config{
		MaxIdleConns:              10,
		MaxOpenConns:              100,
		ConnMaxLifetime:           time.Hour,
		ConnMaxIdleTime:           10 * time.Minute,
		DefaultStringSize:         256,
		DisableDatetimePrecision:  true,
		DontSupportRenameIndex:    true,
		DontSupportRenameColumn:   true,
		SkipInitializeWithVersion: false,
		PrepareStmt:               false,
		DisableNestedTransaction:  false,
		PingOnOpen:                true, // 默认开启连接检查
		gormLogger:                logger.Default,
		metricHooks:               make([]func(db *gorm.DB), 0),
	}
}

// WithLogger 注入自定义的 ContextLogger (推荐)
// 示例: WithLogger(logxAdapter, WithCaller(true))
func WithLogger(l ContextLogger, logOpts ...LoggerOption) Option {
	return func(c *Config) {
		c.gormLogger = NewLoggerAdapter(l, logOpts...)
	}
}

// WithGormLogger 直接注入一个现成的 gorm.logger.Interface (高级用法)
// 如果使用了这个，WithCaller 等针对 LoggerAdapter 的配置将失效
func WithGormLogger(l logger.Interface) Option {
	return func(c *Config) {
		c.gormLogger = l
	}
}

// WithPool 配置连接池
func WithPool(maxIdle, maxOpen int, maxLife, maxIdleTime time.Duration) Option {
	return func(c *Config) {
		c.MaxIdleConns = maxIdle
		c.MaxOpenConns = maxOpen
		c.ConnMaxLifetime = maxLife
		c.ConnMaxIdleTime = maxIdleTime
	}
}

// WithMetricHook 注入监控回调
func WithMetricHook(f func(db *gorm.DB)) Option {
	return func(c *Config) {
		c.metricHooks = append(c.metricHooks, f)
	}
}

// WithPrepareStmt 开启预编译语句缓存 (提升性能，但占用更多内存)
func WithPrepareStmt(enable bool) Option {
	return func(c *Config) {
		c.PrepareStmt = enable
	}
}

// WithDisableNestedTransaction 禁用嵌套事务
func WithDisableNestedTransaction(disable bool) Option {
	return func(c *Config) {
		c.DisableNestedTransaction = disable
	}
}

// WithPingOnOpen 连接时执行 Ping 检查
func WithPingOnOpen(enable bool) Option {
	return func(c *Config) {
		c.PingOnOpen = enable
	}
}

// Open 初始化数据库连接
func Open(driver DriverType, dsn string, opts ...Option) (*gorm.DB, error) {
	conf := NewConfig()
	for _, opt := range opts {
		opt(conf)
	}

	gormConfig := &gorm.Config{
		Logger:                   conf.gormLogger,
		TranslateError:           true,
		PrepareStmt:              conf.PrepareStmt,
		DisableNestedTransaction: conf.DisableNestedTransaction,
	}

	var db *gorm.DB
	var err error

	switch driver {
	case MySQL:
		db, err = gorm.Open(mysql.New(mysql.Config{
			DSN:                       dsn,
			DefaultStringSize:         conf.DefaultStringSize,
			DisableDatetimePrecision:  conf.DisableDatetimePrecision,
			DontSupportRenameIndex:    conf.DontSupportRenameIndex,
			DontSupportRenameColumn:   conf.DontSupportRenameColumn,
			SkipInitializeWithVersion: conf.SkipInitializeWithVersion,
		}), gormConfig)
	case Postgres:
		db, err = gorm.Open(postgres.Open(dsn), gormConfig)
	case SQLite:
		db, err = gorm.Open(sqlite.Open(dsn), gormConfig)
	default:
		return nil, fmt.Errorf("unsupported driver: %s", driver)
	}

	if err != nil {
		return nil, err
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxIdleConns(conf.MaxIdleConns)
	sqlDB.SetMaxOpenConns(conf.MaxOpenConns)
	sqlDB.SetConnMaxLifetime(conf.ConnMaxLifetime)
	sqlDB.SetConnMaxIdleTime(conf.ConnMaxIdleTime)

	// 执行连接检查
	if conf.PingOnOpen {
		if err := sqlDB.Ping(); err != nil {
			return nil, fmt.Errorf("database ping failed: %w", err)
		}
	}

	// 执行监控钩子
	for _, hook := range conf.metricHooks {
		hook(db)
	}

	return db, nil
}
