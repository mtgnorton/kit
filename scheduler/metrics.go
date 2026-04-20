package scheduler

import (
	"context"
	"time"
)

const (
	StatusSuccess        = "success"
	StatusError          = "error"
	StatusTimeout        = "timeout"
	StatusPanic          = "panic"
	StatusSkippedLock    = "skipped_lock"
	StatusSkippedSlot    = "skipped_slot"
	StatusSkippedRunning = "skipped_running"
)

type MetricsFunc func(ctx context.Context, mode Mode, jobName string, status string, duration time.Duration, err error)

func callMetrics(metrics MetricsFunc, ctx context.Context, mode Mode, jobName string, status string, duration time.Duration, err error) {
	if metrics == nil {
		return
	}
	metrics(ctx, mode, jobName, status, duration, err)
}
