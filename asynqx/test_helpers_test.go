package asynqx

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"gitlab.fx696.com/trade/kit/loglevel"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	oteltrace "go.opentelemetry.io/otel/trace"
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

type taskLifecycleHookRecorder struct {
	mu sync.Mutex

	enqueuedCalls  []TaskEnqueuedEvent
	startedCalls   []TaskStartedEvent
	succeededCalls []TaskSucceededEvent
	failedCalls    []TaskFailedEvent
	enqueuedCtxs   []context.Context
	startedCtxs    []context.Context
	succeededCtxs  []context.Context
	failedCtxs     []context.Context

	enqueuedErr  atomic.Value
	startedErr   atomic.Value
	succeededErr atomic.Value
	failedErr    atomic.Value
}

func (s *taskLifecycleHookRecorder) OnEnqueued(ctx context.Context, in TaskEnqueuedEvent) error {
	s.mu.Lock()
	s.enqueuedCalls = append(s.enqueuedCalls, in)
	s.enqueuedCtxs = append(s.enqueuedCtxs, ctx)
	s.mu.Unlock()
	if v := s.enqueuedErr.Load(); v != nil {
		return v.(error)
	}
	return nil
}

func (s *taskLifecycleHookRecorder) OnStarted(ctx context.Context, in TaskStartedEvent) error {
	s.mu.Lock()
	s.startedCalls = append(s.startedCalls, in)
	s.startedCtxs = append(s.startedCtxs, ctx)
	s.mu.Unlock()
	if v := s.startedErr.Load(); v != nil {
		return v.(error)
	}
	return nil
}

func (s *taskLifecycleHookRecorder) OnSucceeded(ctx context.Context, in TaskSucceededEvent) error {
	s.mu.Lock()
	s.succeededCalls = append(s.succeededCalls, in)
	s.succeededCtxs = append(s.succeededCtxs, ctx)
	s.mu.Unlock()
	if v := s.succeededErr.Load(); v != nil {
		return v.(error)
	}
	return nil
}

func (s *taskLifecycleHookRecorder) OnFailed(ctx context.Context, in TaskFailedEvent) error {
	s.mu.Lock()
	s.failedCalls = append(s.failedCalls, in)
	s.failedCtxs = append(s.failedCtxs, ctx)
	s.mu.Unlock()
	if v := s.failedErr.Load(); v != nil {
		return v.(error)
	}
	return nil
}

func (s *taskLifecycleHookRecorder) EnqueuedCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.enqueuedCalls)
}

func (s *taskLifecycleHookRecorder) StartedCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.startedCalls)
}

func (s *taskLifecycleHookRecorder) SucceededCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.succeededCalls)
}

func (s *taskLifecycleHookRecorder) FailedCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.failedCalls)
}

func (s *taskLifecycleHookRecorder) LastEnqueued() (TaskEnqueuedEvent, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.enqueuedCalls) == 0 {
		return TaskEnqueuedEvent{}, false
	}
	return s.enqueuedCalls[len(s.enqueuedCalls)-1], true
}

func (s *taskLifecycleHookRecorder) LastEnqueuedContext() (context.Context, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.enqueuedCtxs) == 0 {
		return nil, false
	}
	return s.enqueuedCtxs[len(s.enqueuedCtxs)-1], true
}

func (s *taskLifecycleHookRecorder) LastStartedContext() (context.Context, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.startedCtxs) == 0 {
		return nil, false
	}
	return s.startedCtxs[len(s.startedCtxs)-1], true
}

func (s *taskLifecycleHookRecorder) LastSucceededContext() (context.Context, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.succeededCtxs) == 0 {
		return nil, false
	}
	return s.succeededCtxs[len(s.succeededCtxs)-1], true
}

func installAsynqxTestTelemetry(t interface {
	Helper()
	Cleanup(func())
}) oteltrace.Tracer {
	t.Helper()

	oldProvider := otel.GetTracerProvider()
	oldPropagator := otel.GetTextMapPropagator()

	provider := sdktrace.NewTracerProvider(sdktrace.WithSampler(sdktrace.AlwaysSample()))
	otel.SetTracerProvider(provider)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	t.Cleanup(func() {
		_ = provider.Shutdown(context.Background())
		otel.SetTracerProvider(oldProvider)
		otel.SetTextMapPropagator(oldPropagator)
	})

	return provider.Tracer("asynqx-test")
}
