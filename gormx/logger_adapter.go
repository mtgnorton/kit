package gormx

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"time"

	"gitlab.fx696.com/trade/kit/loglevel"
	oteltrace "go.opentelemetry.io/otel/trace"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// LoggerAdapter 实现 gorm/logger.Interface，将日志委托给 ContextLogger
type LoggerAdapter struct {
	logger        ContextLogger
	logLevel      logger.LogLevel
	slowThreshold time.Duration
	enableCaller  bool // 是否打印调用者
	skipCallers   int  // 跳过的调用栈层数
}

// NewLoggerAdapter 创建适配器
func NewLoggerAdapter(l ContextLogger, opts ...LoggerOption) *LoggerAdapter {
	// 防空处理
	if l == nil {
		l = NoopLogger{}
	}

	adapter := &LoggerAdapter{
		logger:        l,
		logLevel:      logger.Info,
		slowThreshold: 200 * time.Millisecond,
		enableCaller:  false,
		skipCallers:   3, // 默认跳过 gorm 内部调用
	}

	// 应用日志特定的选项
	for _, opt := range opts {
		opt(adapter)
	}
	return adapter
}

// LogMode 实现 gorm 接口
func (l *LoggerAdapter) LogMode(level logger.LogLevel) logger.Interface {
	newLogger := *l
	newLogger.logLevel = level
	return &newLogger
}

// Info 实现 gorm 接口
func (l *LoggerAdapter) Info(ctx context.Context, msg string, data ...interface{}) {
	if l.logLevel >= logger.Info {
		formattedMsg := fmt.Sprintf(msg, data...)
		l.logger.Log(ctx, loglevel.Info, formattedMsg, withTraceFields(ctx, LogFields{}))
	}
}

// Warn 实现 gorm 接口
func (l *LoggerAdapter) Warn(ctx context.Context, msg string, data ...interface{}) {
	if l.logLevel >= logger.Warn {
		formattedMsg := fmt.Sprintf(msg, data...)
		l.logger.Log(ctx, loglevel.Warn, formattedMsg, withTraceFields(ctx, LogFields{}))
	}
}

// Error 实现 gorm 接口
func (l *LoggerAdapter) Error(ctx context.Context, msg string, data ...interface{}) {
	if l.logLevel >= logger.Error {
		formattedMsg := fmt.Sprintf(msg, data...)
		l.logger.Log(ctx, loglevel.Error, formattedMsg, withTraceFields(ctx, LogFields{}))
	}
}

// Trace 实现 gorm 接口 - 核心 SQL 记录逻辑
func (l *LoggerAdapter) Trace(ctx context.Context, begin time.Time, fc func() (string, int64), err error) {
	if l.logLevel <= logger.Silent {
		return
	}

	elapsed := time.Since(begin)
	sql, rows := fc()

	// 准备结构化数据
	fields := LogFields{
		SQL:      sql,
		Duration: elapsed.Milliseconds(), // 毫秒数值，便于监控聚合
		Rows:     rows,
	}
	fields = withTraceFields(ctx, fields)

	// 添加 Caller (如果开启)
	if l.enableCaller {
		fields.Caller = l.getCaller()
	}

	switch {
	// ErrRecordNotFound 是正常业务情况，不作为错误记录
	case err != nil && !errors.Is(err, gorm.ErrRecordNotFound):
		fields.Error = err.Error()
		l.logger.Log(ctx, loglevel.Error, MsgSQLFailed, fields)
	case elapsed > l.slowThreshold && l.slowThreshold != 0 && l.logLevel >= logger.Warn:
		l.logger.Log(ctx, loglevel.Warn, MsgSlowSQL, fields)
	case l.logLevel >= logger.Info:
		l.logger.Log(ctx, loglevel.Info, MsgSQLExecuted, fields)
	}
}

// getCaller 获取调用栈
func (l *LoggerAdapter) getCaller() string {
	_, file, line, ok := runtime.Caller(l.skipCallers)
	if !ok {
		return ""
	}
	return fmt.Sprintf("[%s:%d]", filepath.Base(file), line)
}

// LoggerOption 用于配置 LoggerAdapter
type LoggerOption func(*LoggerAdapter)

func WithCaller(enable bool) LoggerOption {
	return func(l *LoggerAdapter) {
		l.enableCaller = enable
	}
}

func WithSlowThreshold(d time.Duration) LoggerOption {
	return func(l *LoggerAdapter) {
		l.slowThreshold = d
	}
}

// WithSkipCallers 配置调用栈跳过层数
func WithSkipCallers(n int) LoggerOption {
	return func(l *LoggerAdapter) {
		l.skipCallers = n
	}
}

// WithLogLevel 配置日志级别
func WithLogLevel(level logger.LogLevel) LoggerOption {
	return func(l *LoggerAdapter) {
		l.logLevel = level
	}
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
