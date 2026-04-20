package scheduler

import (
	"context"

	"gitlab.fx696.com/trade/kit/loglevel"
)

const (
	MsgSchedulerStarted     = "scheduler started"
	MsgSchedulerStopped     = "scheduler stopped"
	MsgJobRegistered        = "job registered"
	MsgJobRemoved           = "job removed"
	MsgJobSkippedRunning    = "job skipped (already running)"
	MsgJobSkippedLock       = "job skipped (lock not acquired)"
	MsgJobSkippedSlot       = "job skipped (slot already consumed)"
	MsgJobLockAcquireFailed = "job lock acquire failed"
	MsgJobSucceeded         = "job executed"
	MsgJobFailed            = "job execute failed"
	MsgJobPanicked          = "job panic"
	MsgJobUnlockFailed      = "job unlock failed"
)

type LogFields struct {
	Scheduler  string
	Mode       string
	JobName    string
	Spec       string
	Status     string
	Duration   int64
	LockKey    string
	SlotKey    string
	SlotID     int64
	PeriodMs   int64
	EntryID    int64
	Concurrent bool
	Error      string
}

type ContextLogger interface {
	Log(ctx context.Context, level loglevel.Level, msg string, fields LogFields)
}

type NoopLogger struct{}

func (NoopLogger) Log(ctx context.Context, level loglevel.Level, msg string, fields LogFields) {
}
