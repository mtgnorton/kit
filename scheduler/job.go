package scheduler

import (
	"context"
	"strings"
	"sync/atomic"
	"time"

	"github.com/robfig/cron/v3"
)

type LocalConcurrency string

const (
	LocalSerial     LocalConcurrency = "serial"
	LocalConcurrent LocalConcurrency = "concurrent"
)

type Handler func(ctx context.Context) error

type Job struct {
	Name    string
	Spec    string
	Handler Handler
	Options JobOptions
}

type JobOptions struct {
	Timeout               time.Duration
	LocalConcurrency      LocalConcurrency
	ClusterRunLockKey     string
	ClusterRunLockTTL     time.Duration
	ScheduledDedupWindow  time.Duration
	ScheduledDedupLockTTL time.Duration

	scheduledDedupSet bool
}

type JobOption func(*JobOptions)

func NewJobOptions(opts ...JobOption) JobOptions {
	options := JobOptions{
		LocalConcurrency: LocalSerial,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&options)
		}
	}
	return options
}

func WithJobTimeout(timeout time.Duration) JobOption {
	return func(options *JobOptions) {
		if timeout > 0 {
			options.Timeout = timeout
		}
	}
}

func WithJobLocalConcurrency(policy LocalConcurrency) JobOption {
	return func(options *JobOptions) {
		if strings.TrimSpace(string(policy)) != "" {
			options.LocalConcurrency = policy
		}
	}
}

func WithJobClusterRunLockKey(lockKey string) JobOption {
	return func(options *JobOptions) {
		options.ClusterRunLockKey = strings.TrimSpace(lockKey)
	}
}

func WithJobClusterRunLockTTL(ttl time.Duration) JobOption {
	return func(options *JobOptions) {
		if ttl > 0 {
			options.ClusterRunLockTTL = ttl
		}
	}
}

func WithJobScheduledDedup(window time.Duration) JobOption {
	return func(options *JobOptions) {
		options.scheduledDedupSet = true
		options.ScheduledDedupWindow = window
	}
}

func WithJobScheduledDedupLockTTL(ttl time.Duration) JobOption {
	return func(options *JobOptions) {
		if ttl > 0 {
			options.ScheduledDedupLockTTL = ttl
		}
	}
}

type JobInfo struct {
	Name                  string
	Spec                  string
	EntryID               int64
	Timeout               time.Duration
	LocalConcurrency      LocalConcurrency
	ClusterRunLockKey     string
	ClusterRunLockTTL     time.Duration
	ScheduledDedupWindow  time.Duration
	ScheduledDedupLockTTL time.Duration
}

type jobEntry struct {
	name                  string
	spec                  string
	handler               Handler
	timeout               time.Duration
	localConcurrency      LocalConcurrency
	clusterRunLockKey     string
	clusterRunLockTTL     time.Duration
	scheduledDedupWindow  time.Duration
	scheduledDedupLockTTL time.Duration
	cronEntryID           cron.EntryID
	running               atomic.Bool
}

func (j *jobEntry) baseFields(cfg Config) LogFields {
	return LogFields{
		Scheduler:  cfg.name,
		Mode:       string(cfg.mode),
		JobName:    j.name,
		Spec:       j.spec,
		LockKey:    j.clusterRunLockKey,
		Concurrent: j.localConcurrency == LocalConcurrent,
		PeriodMs:   j.scheduledDedupWindow.Milliseconds(),
	}
}

func (j *jobEntry) info() JobInfo {
	return JobInfo{
		Name:                  j.name,
		Spec:                  j.spec,
		EntryID:               int64(j.cronEntryID),
		Timeout:               j.timeout,
		LocalConcurrency:      j.localConcurrency,
		ClusterRunLockKey:     j.clusterRunLockKey,
		ClusterRunLockTTL:     j.clusterRunLockTTL,
		ScheduledDedupWindow:  j.scheduledDedupWindow,
		ScheduledDedupLockTTL: j.scheduledDedupLockTTL,
	}
}

func normalizeLocalConcurrency(policy LocalConcurrency) LocalConcurrency {
	switch policy {
	case "", LocalSerial:
		return LocalSerial
	case LocalConcurrent:
		return LocalConcurrent
	default:
		return ""
	}
}
