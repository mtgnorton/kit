package promgormx

import (
	"context"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"gitlab.fx696.com/trade/kit/gormx"
)

// Options 配置内置 Prometheus 指标的行为
type Options struct {
	Namespace string             // 指标命名空间前缀，如 "myapp"
	Subsystem string             // 指标子系统名，默认 "db"
	Buckets   []float64          // Histogram 桶边界，默认 prometheus.DefBuckets
	Registry  prometheus.Registerer // 自定义注册器，默认使用 promauto (全局 DefaultRegisterer)
}

// Option 配置函数
type Option func(*Options)

// WithNamespace 设置指标命名空间前缀
func WithNamespace(ns string) Option {
	return func(o *Options) { o.Namespace = ns }
}

// WithSubsystem 设置指标子系统名
func WithSubsystem(sub string) Option {
	return func(o *Options) { o.Subsystem = sub }
}

// WithBuckets 设置 Histogram 桶边界
func WithBuckets(buckets []float64) Option {
	return func(o *Options) { o.Buckets = buckets }
}

// WithRegistry 设置自定义 Prometheus 注册器
func WithRegistry(reg prometheus.Registerer) Option {
	return func(o *Options) { o.Registry = reg }
}

// DefaultMetrics 返回一个预配置的 gormx.MetricsFunc，包含以下内置指标：
//   - db_queries_total{table, operation, status}    — 查询计数 (Counter)
//   - db_query_duration_seconds{table, operation}    — 查询耗时 (Histogram)
//
// 调用方式：
//
//	db, _ := gormx.Open(gormx.MySQL, dsn,
//	    gormx.WithMetrics(promgormx.DefaultMetrics()),
//	)
func DefaultMetrics(opts ...Option) gormx.MetricsFunc {
	o := &Options{
		Subsystem: "db",
		Buckets:   prometheus.DefBuckets,
	}
	for _, opt := range opts {
		opt(o)
	}

	var queriesTotal *prometheus.CounterVec
	var queryDuration *prometheus.HistogramVec

	counterOpts := prometheus.CounterOpts{
		Namespace: o.Namespace,
		Subsystem: o.Subsystem,
		Name:      "queries_total",
		Help:      "数据库查询执行总数",
	}
	histOpts := prometheus.HistogramOpts{
		Namespace: o.Namespace,
		Subsystem: o.Subsystem,
		Name:      "query_duration_seconds",
		Help:      "数据库查询执行耗时（秒）",
		Buckets:   o.Buckets,
	}

	if o.Registry != nil {
		queriesTotal = prometheus.NewCounterVec(counterOpts, []string{"table", "operation", "status"})
		queryDuration = prometheus.NewHistogramVec(histOpts, []string{"table", "operation"})
		o.Registry.MustRegister(queriesTotal, queryDuration)
	} else {
		queriesTotal = promauto.NewCounterVec(counterOpts, []string{"table", "operation", "status"})
		queryDuration = promauto.NewHistogramVec(histOpts, []string{"table", "operation"})
	}

	return func(_ context.Context, table, operation string, duration time.Duration, _ int64, err error) {
		status := "ok"
		if err != nil {
			status = "error"
		}
		queriesTotal.WithLabelValues(table, operation, status).Inc()
		queryDuration.WithLabelValues(table, operation).Observe(duration.Seconds())
	}
}
