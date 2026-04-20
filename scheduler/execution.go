package scheduler

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gitlab.fx696.com/trade/kit/loglevel"
	"gitlab.fx696.com/trade/kit/redislock"
)

func (s *Scheduler) Trigger(ctx context.Context, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return ErrJobNameRequired
	}

	s.mu.RLock()
	job, ok := s.jobs[name]
	s.mu.RUnlock()
	if !ok {
		return ErrJobNotFound
	}

	return s.runJob(ctx, job, false)
}

func (s *Scheduler) executeJob(job *jobEntry) {
	_ = s.runJob(s.scheduleContext(), job, true)
}

func (s *Scheduler) runJob(parent context.Context, job *jobEntry, applyScheduledDedup bool) (err error) {
	if job == nil {
		return ErrJobNotFound
	}

	startAt := time.Now()
	ctx, release := s.newJobContext(parent)
	defer release()

	s.wg.Add(1)
	defer s.wg.Done()

	if job.localConcurrency != LocalConcurrent {
		if !job.running.CompareAndSwap(false, true) {
			duration := time.Since(startAt)
			fields := job.baseFields(s.cfg)
			fields.Status = StatusSkippedRunning
			fields.Duration = duration.Milliseconds()
			s.cfg.logger.Log(ctx, loglevel.Warn, MsgJobSkippedRunning, fields)
			callMetrics(s.cfg.metrics, ctx, s.cfg.mode, job.name, StatusSkippedRunning, duration, nil)
			return ErrJobSkippedRunning
		}
		defer job.running.Store(false)
	}

	runLock, lockErr := s.acquireRunLock(ctx, job)
	if lockErr != nil {
		return s.handleLockFailure(ctx, startAt, job, slotInfo{}, lockErr, false)
	}

	if runLock != nil {
		defer func() {
			if unlockErr := runLock.Unlock(ctx); unlockErr != nil {
				fields := job.baseFields(s.cfg)
				fields.Status = StatusError
				fields.Error = unlockErr.Error()
				s.cfg.logger.Log(ctx, loglevel.Error, MsgJobUnlockFailed, fields)
				err = errors.Join(err, unlockErr)
			}
		}()
	}

	slot := slotInfo{}
	if applyScheduledDedup {
		slot, lockErr = s.acquireScheduledDedupSlot(ctx, job, startAt)
		if lockErr != nil {
			return s.handleLockFailure(ctx, startAt, job, slot, lockErr, true)
		}
	}

	runCtx := ctx
	cancel := func() {}
	if job.timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, job.timeout)
	}
	defer cancel()

	if s.cfg.recoverPanics {
		defer func() {
			recovered := recover()
			if recovered == nil {
				return
			}

			panicErr := fmt.Errorf("scheduler: panic: %v", recovered)
			duration := time.Since(startAt)
			fields := job.baseFields(s.cfg)
			fields.Status = StatusPanic
			fields.Duration = duration.Milliseconds()
			fields.SlotKey = slot.slotKey
			fields.SlotID = slot.slotID
			fields.Error = fmt.Sprint(recovered)
			s.cfg.logger.Log(runCtx, loglevel.Error, MsgJobPanicked, fields)
			callMetrics(s.cfg.metrics, runCtx, s.cfg.mode, job.name, StatusPanic, duration, panicErr)
			err = errors.Join(err, panicErr)
		}()
	}

	runErr := job.handler(runCtx)
	status := statusFromError(runErr)
	duration := time.Since(startAt)

	fields := job.baseFields(s.cfg)
	fields.Status = status
	fields.Duration = duration.Milliseconds()
	fields.SlotKey = slot.slotKey
	fields.SlotID = slot.slotID
	if runErr != nil {
		fields.Error = runErr.Error()
	}

	switch status {
	case StatusSuccess:
		s.cfg.logger.Log(runCtx, loglevel.Info, MsgJobSucceeded, fields)
	case StatusTimeout:
		s.cfg.logger.Log(runCtx, loglevel.Error, MsgJobFailed, fields)
	default:
		s.cfg.logger.Log(runCtx, loglevel.Error, MsgJobFailed, fields)
	}

	callMetrics(s.cfg.metrics, runCtx, s.cfg.mode, job.name, status, duration, runErr)
	return errors.Join(err, runErr)
}

func (s *Scheduler) newJobContext(parent context.Context) (context.Context, func()) {
	if parent == nil {
		parent = context.Background()
	}

	ctx, cancel := context.WithCancel(parent)
	stop := context.AfterFunc(s.shutdownCtx, cancel)
	return ctx, func() {
		stop()
		cancel()
	}
}

func (s *Scheduler) handleLockFailure(ctx context.Context, startAt time.Time, job *jobEntry, slot slotInfo, lockErr error, slotFailure bool) error {
	duration := time.Since(startAt)
	fields := job.baseFields(s.cfg)
	fields.Duration = duration.Milliseconds()
	fields.SlotKey = slot.slotKey
	fields.SlotID = slot.slotID

	if errors.Is(lockErr, redislock.ErrLockFailed) {
		status := StatusSkippedLock
		msg := MsgJobSkippedLock
		err := ErrJobSkippedLock
		if slotFailure {
			status = StatusSkippedSlot
			msg = MsgJobSkippedSlot
			err = ErrJobSkippedSlot
		}
		fields.Status = status
		s.cfg.logger.Log(ctx, loglevel.Warn, msg, fields)
		callMetrics(s.cfg.metrics, ctx, s.cfg.mode, job.name, status, duration, nil)
		return err
	}

	fields.Status = StatusError
	fields.Error = lockErr.Error()
	s.cfg.logger.Log(ctx, loglevel.Error, MsgJobLockAcquireFailed, fields)
	callMetrics(s.cfg.metrics, ctx, s.cfg.mode, job.name, StatusError, duration, lockErr)
	return lockErr
}

func statusFromError(err error) string {
	switch {
	case err == nil:
		return StatusSuccess
	case errors.Is(err, context.DeadlineExceeded):
		return StatusTimeout
	default:
		return StatusError
	}
}
