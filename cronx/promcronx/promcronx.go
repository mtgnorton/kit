package promcronx

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"gitlab.fx696.com/trade/kit/cronx"
	"gitlab.fx696.com/trade/kit/redislock"
)

// Options 配置内置 Prometheus 指标行为
type Options struct {
	Namespace string
	Subsystem string
	Buckets   []float64
	Registry  prometheus.Registerer
}

// Option 配置函数
type Option func(*Options)

// WithNamespace 设置指标命名空间
func WithNamespace(ns string) Option {
	return func(o *Options) { o.Namespace = ns }
}

// WithSubsystem 设置指标子系统，默认 cron
func WithSubsystem(sub string) Option {
	return func(o *Options) { o.Subsystem = sub }
}

// WithBuckets 设置耗时 Histogram 桶
func WithBuckets(buckets []float64) Option {
	return func(o *Options) { o.Buckets = buckets }
}

// WithRegistry 设置自定义 Prometheus 注册器
func WithRegistry(reg prometheus.Registerer) Option {
	return func(o *Options) { o.Registry = reg }
}

// DefaultMetrics 返回预配置的 cronx.MetricsFunc，包含以下指标：
//   - cron_job_runs_total{mode, job, status}
//   - cron_job_duration_seconds{mode, job, status}
//   - cron_job_errors_total{mode, job, error_kind}
func DefaultMetrics(opts ...Option) cronx.MetricsFunc {
	o := &Options{
		Subsystem: "cron",
		Buckets:   prometheus.DefBuckets,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(o)
		}
	}

	runsCounterOpts := prometheus.CounterOpts{
		Namespace: o.Namespace,
		Subsystem: o.Subsystem,
		Name:      "job_runs_total",
		Help:      "Cron 任务触发总数",
	}
	durationOpts := prometheus.HistogramOpts{
		Namespace: o.Namespace,
		Subsystem: o.Subsystem,
		Name:      "job_duration_seconds",
		Help:      "Cron 任务触发耗时（秒）",
		Buckets:   o.Buckets,
	}
	errorCounterOpts := prometheus.CounterOpts{
		Namespace: o.Namespace,
		Subsystem: o.Subsystem,
		Name:      "job_errors_total",
		Help:      "Cron 任务错误总数",
	}

	var runsTotal *prometheus.CounterVec
	var durationHist *prometheus.HistogramVec
	var errorsTotal *prometheus.CounterVec

	if o.Registry != nil {
		runsTotal = prometheus.NewCounterVec(runsCounterOpts, []string{"mode", "job", "status"})
		durationHist = prometheus.NewHistogramVec(durationOpts, []string{"mode", "job", "status"})
		errorsTotal = prometheus.NewCounterVec(errorCounterOpts, []string{"mode", "job", "error_kind"})
		o.Registry.MustRegister(runsTotal, durationHist, errorsTotal)
	} else {
		runsTotal = promauto.NewCounterVec(runsCounterOpts, []string{"mode", "job", "status"})
		durationHist = promauto.NewHistogramVec(durationOpts, []string{"mode", "job", "status"})
		errorsTotal = promauto.NewCounterVec(errorCounterOpts, []string{"mode", "job", "error_kind"})
	}

	return func(_ context.Context, mode cronx.Mode, jobName string, status string, duration time.Duration, err error) {
		modeLabel := normalizeLabel(string(mode), "unknown")
		jobLabel := normalizeLabel(jobName, "unknown")
		statusLabel := normalizeLabel(status, "unknown")

		runsTotal.WithLabelValues(modeLabel, jobLabel, statusLabel).Inc()
		durationHist.WithLabelValues(modeLabel, jobLabel, statusLabel).Observe(duration.Seconds())

		if err != nil {
			errorsTotal.WithLabelValues(modeLabel, jobLabel, classifyErrorKind(err)).Inc()
		}
	}
}

func normalizeLabel(v string, fallback string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return fallback
	}
	return v
}

func classifyErrorKind(err error) string {
	switch {
	case err == nil:
		return "none"
	case errors.Is(err, redislock.ErrLockFailed):
		return "lock_failed"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	default:
		return "unknown"
	}
}
