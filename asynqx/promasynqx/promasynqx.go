package promasynqx

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/hibiken/asynq"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"gitlab.fx696.com/trade/kit/asynqx"
)

// Options 配置内置 Prometheus 指标的行为
type Options struct {
	Namespace string                // 指标命名空间前缀，如 "myapp"
	Subsystem string                // 指标子系统名，默认 "asynq"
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

// DefaultMetrics 返回一个预配置的 asynqx.MetricsFunc，包含以下内置指标：
//   - asynq_tasks_total{operation, task_type, queue, status}       — 任务动作计数（Counter）
//   - asynq_task_duration_seconds{operation, task_type, queue}      — 任务动作耗时（Histogram）
//   - asynq_task_errors_total{operation, task_type, queue, error_kind} — 错误计数（Counter）
func DefaultMetrics(opts ...Option) asynqx.MetricsFunc {
	o := &Options{
		Subsystem: "asynq",
		Buckets:   prometheus.DefBuckets,
	}
	for _, opt := range opts {
		opt(o)
	}

	var tasksTotal *prometheus.CounterVec
	var taskDuration *prometheus.HistogramVec
	var taskErrorsTotal *prometheus.CounterVec

	counterOpts := prometheus.CounterOpts{
		Namespace: o.Namespace,
		Subsystem: o.Subsystem,
		Name:      "tasks_total",
		Help:      "Asynq 任务动作总数",
	}
	histOpts := prometheus.HistogramOpts{
		Namespace: o.Namespace,
		Subsystem: o.Subsystem,
		Name:      "task_duration_seconds",
		Help:      "Asynq 任务动作耗时（秒）",
		Buckets:   o.Buckets,
	}
	errorCounterOpts := prometheus.CounterOpts{
		Namespace: o.Namespace,
		Subsystem: o.Subsystem,
		Name:      "task_errors_total",
		Help:      "Asynq 任务动作错误总数",
	}

	labels := []string{"operation", "task_type", "queue", "status"}
	durationLabels := []string{"operation", "task_type", "queue"}
	errorLabels := []string{"operation", "task_type", "queue", "error_kind"}

	if o.Registry != nil {
		tasksTotal = prometheus.NewCounterVec(counterOpts, labels)
		taskDuration = prometheus.NewHistogramVec(histOpts, durationLabels)
		taskErrorsTotal = prometheus.NewCounterVec(errorCounterOpts, errorLabels)
		o.Registry.MustRegister(tasksTotal, taskDuration, taskErrorsTotal)
	} else {
		tasksTotal = promauto.NewCounterVec(counterOpts, labels)
		taskDuration = promauto.NewHistogramVec(histOpts, durationLabels)
		taskErrorsTotal = promauto.NewCounterVec(errorCounterOpts, errorLabels)
	}

	return func(_ context.Context, operation string, taskType string, queue string, duration time.Duration, err error) {
		status := "ok"
		if err != nil {
			status = "error"
		}

		op := normalizeLabel(operation, "unknown")
		tt := normalizeLabel(taskType, "unknown")
		q := normalizeLabel(queue, "default")

		tasksTotal.WithLabelValues(op, tt, q, status).Inc()
		taskDuration.WithLabelValues(op, tt, q).Observe(duration.Seconds())
		if err != nil {
			taskErrorsTotal.WithLabelValues(op, tt, q, classifyErrorKind(err)).Inc()
		}
	}
}

func classifyErrorKind(err error) string {
	switch {
	case err == nil:
		return "none"
	case asynq.IsPanicError(err):
		return "panic"
	case errors.Is(err, asynq.SkipRetry):
		return "skip_retry"
	case errors.Is(err, asynq.RevokeTask):
		return "revoke_task"
	case errors.Is(err, asynq.ErrDuplicateTask):
		return "duplicate_task"
	case errors.Is(err, asynq.ErrTaskIDConflict):
		return "task_id_conflict"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	default:
		return "retryable"
	}
}

func normalizeLabel(v string, fallback string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return fallback
	}
	return v
}
