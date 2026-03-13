package promredisx

import (
	"context"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"gitlab.fx696.com/trade/kit/redisx"
)

// Options 配置内置 Prometheus 指标的行为
type Options struct {
	Namespace string                // 指标命名空间前缀，如 "myapp"
	Subsystem string                // 指标子系统名，默认 "redis"
	Buckets   []float64             // Histogram 桶边界，默认 prometheus.DefBuckets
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

// DefaultMetrics 返回一个预配置的 redisx.MetricsFunc，包含以下内置指标：
//   - redis_commands_total{cmd, status}    — 命令计数 (Counter)
//   - redis_command_duration_seconds{cmd}  — 命令耗时 (Histogram)
//
// 调用方式：
//
//	client, _ := redisx.NewRedisClient(
//	    redisx.WithAddr("localhost:6379"),
//	    redisx.WithMetrics(promredisx.DefaultMetrics()),
//	)
func DefaultMetrics(opts ...Option) redisx.MetricsFunc {
	o := &Options{
		Subsystem: "redis",
		Buckets:   prometheus.DefBuckets,
	}
	for _, opt := range opts {
		opt(o)
	}

	var commandsTotal *prometheus.CounterVec
	var commandDuration *prometheus.HistogramVec

	counterOpts := prometheus.CounterOpts{
		Namespace: o.Namespace,
		Subsystem: o.Subsystem,
		Name:      "commands_total",
		Help:      "Redis 命令执行总数",
	}
	histOpts := prometheus.HistogramOpts{
		Namespace: o.Namespace,
		Subsystem: o.Subsystem,
		Name:      "command_duration_seconds",
		Help:      "Redis 命令执行耗时（秒）",
		Buckets:   o.Buckets,
	}

	if o.Registry != nil {
		commandsTotal = prometheus.NewCounterVec(counterOpts, []string{"cmd", "status"})
		commandDuration = prometheus.NewHistogramVec(histOpts, []string{"cmd"})
		o.Registry.MustRegister(commandsTotal, commandDuration)
	} else {
		commandsTotal = promauto.NewCounterVec(counterOpts, []string{"cmd", "status"})
		commandDuration = promauto.NewHistogramVec(histOpts, []string{"cmd"})
	}

	return func(_ context.Context, cmd string, duration time.Duration, err error) {
		status := "ok"
		if err != nil {
			status = "error"
		}
		commandsTotal.WithLabelValues(cmd, status).Inc()
		commandDuration.WithLabelValues(cmd).Observe(duration.Seconds())
	}
}
