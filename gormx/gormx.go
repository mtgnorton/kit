package gormx

import (
	"context"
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

// MetricsFunc 记录数据库查询指标。
// table: 表名; operation: 操作类型 (create/query/update/delete/raw);
// duration: 执行时长; rowsAffected: 影响行数; err: 错误 (成功时为 nil)。
type MetricsFunc func(ctx context.Context, table string, operation string, duration time.Duration, rowsAffected int64, err error)

// metricsStartTimeKey 用于在 context 中存储查询开始时间
type metricsStartTimeKey struct{}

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
	gormLogger      logger.Interface // 最终传给 gorm 的 logger
	metricsRecorder MetricsFunc      // 按次查询的指标回调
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

// WithMetrics 注入按次查询的指标回调
func WithMetrics(fn MetricsFunc) Option {
	return func(c *Config) {
		if fn != nil {
			c.metricsRecorder = fn
		}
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

	// 注册按次查询的指标回调
	if conf.metricsRecorder != nil {
		registerMetricsCallbacks(db, conf.metricsRecorder)
	}

	return db, nil
}

// registerMetricsCallbacks 为 GORM 的 create/query/update/delete/row/raw 操作注册指标回调。
// GORM 的 callback 按操作类型分组，每种类型需要通过各自的 processor 注册。
func registerMetricsCallbacks(db *gorm.DB, metrics MetricsFunc) {
	beforeFn := func(d *gorm.DB) {
		d.Statement.Context = context.WithValue(d.Statement.Context, metricsStartTimeKey{}, time.Now())
	}

	// Create
	db.Callback().Create().Before("gorm:create").Register("metrics:before_create", beforeFn)
	db.Callback().Create().After("gorm:create").Register("metrics:after_create", func(d *gorm.DB) {
		metricsCallback(d, "create", metrics)
	})

	// Query
	db.Callback().Query().Before("gorm:query").Register("metrics:before_query", beforeFn)
	db.Callback().Query().After("gorm:query").Register("metrics:after_query", func(d *gorm.DB) {
		metricsCallback(d, "query", metrics)
	})

	// Update
	db.Callback().Update().Before("gorm:update").Register("metrics:before_update", beforeFn)
	db.Callback().Update().After("gorm:update").Register("metrics:after_update", func(d *gorm.DB) {
		metricsCallback(d, "update", metrics)
	})

	// Delete
	db.Callback().Delete().Before("gorm:delete").Register("metrics:before_delete", beforeFn)
	db.Callback().Delete().After("gorm:delete").Register("metrics:after_delete", func(d *gorm.DB) {
		metricsCallback(d, "delete", metrics)
	})

	// Row
	db.Callback().Row().Before("gorm:row").Register("metrics:before_row", beforeFn)
	db.Callback().Row().After("gorm:row").Register("metrics:after_row", func(d *gorm.DB) {
		metricsCallback(d, "raw", metrics)
	})

	// Raw
	db.Callback().Raw().Before("gorm:raw").Register("metrics:before_raw", beforeFn)
	db.Callback().Raw().After("gorm:raw").Register("metrics:after_raw", func(d *gorm.DB) {
		metricsCallback(d, "raw", metrics)
	})
}

// metricsCallback 从 context 中提取开始时间，计算耗时并调用指标回调
func metricsCallback(db *gorm.DB, operation string, metrics MetricsFunc) {
	startTime, ok := db.Statement.Context.Value(metricsStartTimeKey{}).(time.Time)
	if !ok {
		return
	}
	duration := time.Since(startTime)
	table := db.Statement.Table
	metrics(db.Statement.Context, table, operation, duration, db.RowsAffected, db.Error)
}
