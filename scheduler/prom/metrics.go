package prom

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"gitlab.fx696.com/trade/kit/redislock"
	"gitlab.fx696.com/trade/kit/scheduler"
)

type Options struct {
	Namespace string
	Subsystem string
	Buckets   []float64
	Registry  prometheus.Registerer
}

type Option func(*Options)

func WithNamespace(namespace string) Option {
	return func(options *Options) {
		options.Namespace = namespace
	}
}

func WithSubsystem(subsystem string) Option {
	return func(options *Options) {
		options.Subsystem = subsystem
	}
}

func WithBuckets(buckets []float64) Option {
	return func(options *Options) {
		options.Buckets = buckets
	}
}

func WithRegistry(registry prometheus.Registerer) Option {
	return func(options *Options) {
		options.Registry = registry
	}
}

func DefaultMetrics(opts ...Option) scheduler.MetricsFunc {
	options := &Options{
		Subsystem: "scheduler",
		Buckets:   prometheus.DefBuckets,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(options)
		}
	}

	runsCounterOpts := prometheus.CounterOpts{
		Namespace: options.Namespace,
		Subsystem: options.Subsystem,
		Name:      "job_runs_total",
		Help:      "Scheduler job trigger count.",
	}
	durationOpts := prometheus.HistogramOpts{
		Namespace: options.Namespace,
		Subsystem: options.Subsystem,
		Name:      "job_duration_seconds",
		Help:      "Scheduler job trigger duration in seconds.",
		Buckets:   options.Buckets,
	}
	errorCounterOpts := prometheus.CounterOpts{
		Namespace: options.Namespace,
		Subsystem: options.Subsystem,
		Name:      "job_errors_total",
		Help:      "Scheduler job error count.",
	}

	var runsTotal *prometheus.CounterVec
	var durationHist *prometheus.HistogramVec
	var errorsTotal *prometheus.CounterVec

	if options.Registry != nil {
		runsTotal = prometheus.NewCounterVec(runsCounterOpts, []string{"mode", "job", "status"})
		durationHist = prometheus.NewHistogramVec(durationOpts, []string{"mode", "job", "status"})
		errorsTotal = prometheus.NewCounterVec(errorCounterOpts, []string{"mode", "job", "error_kind"})
		options.Registry.MustRegister(runsTotal, durationHist, errorsTotal)
	} else {
		runsTotal = promauto.NewCounterVec(runsCounterOpts, []string{"mode", "job", "status"})
		durationHist = promauto.NewHistogramVec(durationOpts, []string{"mode", "job", "status"})
		errorsTotal = promauto.NewCounterVec(errorCounterOpts, []string{"mode", "job", "error_kind"})
	}

	return func(_ context.Context, mode scheduler.Mode, jobName string, status string, duration time.Duration, err error) {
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

func normalizeLabel(value string, fallback string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	return value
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
