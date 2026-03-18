package asynqx

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"gitlab.fx696.com/trade/kit/loglevel"
)

type logCall struct {
	level  loglevel.Level
	msg    string
	fields LogFields
}

type recordLogger struct {
	mu    sync.Mutex
	calls []logCall
}

func (l *recordLogger) Log(ctx context.Context, level loglevel.Level, msg string, fields LogFields) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls = append(l.calls, logCall{level: level, msg: msg, fields: fields})
}

func (l *recordLogger) Count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.calls)
}

func (l *recordLogger) Last() (logCall, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.calls) == 0 {
		return logCall{}, false
	}
	return l.calls[len(l.calls)-1], true
}

type metricCall struct {
	operation string
	taskType  string
	queue     string
	duration  time.Duration
	err       error
}

type metricsRecorder struct {
	mu    sync.Mutex
	calls []metricCall
}

func (m *metricsRecorder) Fn(ctx context.Context, operation string, taskType string, queue string, duration time.Duration, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, metricCall{
		operation: operation,
		taskType:  taskType,
		queue:     queue,
		duration:  duration,
		err:       err,
	})
}

func (m *metricsRecorder) Count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.calls)
}

func (m *metricsRecorder) Last() (metricCall, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.calls) == 0 {
		return metricCall{}, false
	}
	return m.calls[len(m.calls)-1], true
}

type taskStateStoreRecorder struct {
	mu sync.Mutex

	queuedCalls  []MarkQueuedInput
	runningCalls []MarkRunningInput
	successCalls []MarkSuccessInput
	failedCalls  []MarkFailedInput

	queuedErr  atomic.Value
	runningErr atomic.Value
	successErr atomic.Value
	failedErr  atomic.Value
}

func (s *taskStateStoreRecorder) MarkQueued(ctx context.Context, in MarkQueuedInput) error {
	s.mu.Lock()
	s.queuedCalls = append(s.queuedCalls, in)
	s.mu.Unlock()
	if v := s.queuedErr.Load(); v != nil {
		return v.(error)
	}
	return nil
}

func (s *taskStateStoreRecorder) MarkRunning(ctx context.Context, in MarkRunningInput) error {
	s.mu.Lock()
	s.runningCalls = append(s.runningCalls, in)
	s.mu.Unlock()
	if v := s.runningErr.Load(); v != nil {
		return v.(error)
	}
	return nil
}

func (s *taskStateStoreRecorder) MarkSuccess(ctx context.Context, in MarkSuccessInput) error {
	s.mu.Lock()
	s.successCalls = append(s.successCalls, in)
	s.mu.Unlock()
	if v := s.successErr.Load(); v != nil {
		return v.(error)
	}
	return nil
}

func (s *taskStateStoreRecorder) MarkFailed(ctx context.Context, in MarkFailedInput) error {
	s.mu.Lock()
	s.failedCalls = append(s.failedCalls, in)
	s.mu.Unlock()
	if v := s.failedErr.Load(); v != nil {
		return v.(error)
	}
	return nil
}

func (s *taskStateStoreRecorder) QueuedCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.queuedCalls)
}

func (s *taskStateStoreRecorder) RunningCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.runningCalls)
}

func (s *taskStateStoreRecorder) SuccessCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.successCalls)
}

func (s *taskStateStoreRecorder) FailedCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.failedCalls)
}

func (s *taskStateStoreRecorder) LastQueued() (MarkQueuedInput, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.queuedCalls) == 0 {
		return MarkQueuedInput{}, false
	}
	return s.queuedCalls[len(s.queuedCalls)-1], true
}
