package scheduler

import "errors"

var (
	ErrInvalidMode       = errors.New("scheduler: invalid mode")
	ErrMutexRequired     = errors.New("scheduler: redislock mutex is required in redislock mode")
	ErrJobNameRequired   = errors.New("scheduler: job name is required")
	ErrSpecRequired      = errors.New("scheduler: cron spec is required")
	ErrHandlerRequired   = errors.New("scheduler: job handler is required")
	ErrJobAlreadyExists  = errors.New("scheduler: job already exists")
	ErrJobNotFound       = errors.New("scheduler: job not found")
	ErrStrictPeriodMode  = errors.New("scheduler: strict period requires redislock mode")
	ErrStrictPeriodSize  = errors.New("scheduler: strict period requires period > 0")
	ErrAlreadyStarted    = errors.New("scheduler: scheduler already started")
	ErrJobSkippedRunning = errors.New("scheduler: job skipped because previous run is still active")
	ErrJobSkippedLock    = errors.New("scheduler: job skipped because lock not acquired")
	ErrJobSkippedSlot    = errors.New("scheduler: job skipped because slot already consumed")
)
