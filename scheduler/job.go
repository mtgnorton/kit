package scheduler

import (
	"context"
	"strings"
	"sync/atomic"
	"time"

	"github.com/robfig/cron/v3"
)

type Mode string

const (
	ModeLocal     Mode = "local"
	ModeRedisLock Mode = "redislock"
)

type Handler func(ctx context.Context) error

type Job struct {
	Name    string
	Spec    string
	Handler Handler
	Options JobOptions
}

type JobOptions struct {
	Timeout         time.Duration
	AllowConcurrent bool
	LockKey         string
	LockTTL         time.Duration
	StrictPeriod    time.Duration
	StrictSlotTTL   time.Duration

	strictPeriodSet bool
}

type JobOption func(*JobOptions)

func NewJobOptions(opts ...JobOption) JobOptions {
	options := JobOptions{}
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

func WithJobAllowConcurrent(allow bool) JobOption {
	return func(options *JobOptions) {
		options.AllowConcurrent = allow
	}
}

func WithJobLockKey(lockKey string) JobOption {
	return func(options *JobOptions) {
		options.LockKey = strings.TrimSpace(lockKey)
	}
}

func WithJobLockTTL(ttl time.Duration) JobOption {
	return func(options *JobOptions) {
		if ttl > 0 {
			options.LockTTL = ttl
		}
	}
}

func WithJobStrictPeriod(period time.Duration) JobOption {
	return func(options *JobOptions) {
		options.strictPeriodSet = true
		options.StrictPeriod = period
	}
}

func WithJobStrictSlotTTL(ttl time.Duration) JobOption {
	return func(options *JobOptions) {
		if ttl > 0 {
			options.StrictSlotTTL = ttl
		}
	}
}

type JobInfo struct {
	Name            string
	Spec            string
	EntryID         int64
	Timeout         time.Duration
	AllowConcurrent bool
	LockKey         string
	LockTTL         time.Duration
	StrictPeriod    time.Duration
	StrictSlotTTL   time.Duration
}

type jobEntry struct {
	name            string
	spec            string
	handler         Handler
	timeout         time.Duration
	allowConcurrent bool
	lockKey         string
	lockTTL         time.Duration
	strictPeriod    time.Duration
	strictSlotTTL   time.Duration
	cronEntryID     cron.EntryID
	running         atomic.Bool
}

func (j *jobEntry) baseFields(cfg Config) LogFields {
	return LogFields{
		Scheduler:  cfg.name,
		Mode:       string(cfg.mode),
		JobName:    j.name,
		Spec:       j.spec,
		LockKey:    j.lockKey,
		Concurrent: j.allowConcurrent,
		PeriodMs:   j.strictPeriod.Milliseconds(),
	}
}

func (j *jobEntry) info() JobInfo {
	return JobInfo{
		Name:            j.name,
		Spec:            j.spec,
		EntryID:         int64(j.cronEntryID),
		Timeout:         j.timeout,
		AllowConcurrent: j.allowConcurrent,
		LockKey:         j.lockKey,
		LockTTL:         j.lockTTL,
		StrictPeriod:    j.strictPeriod,
		StrictSlotTTL:   j.strictSlotTTL,
	}
}
