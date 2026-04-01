package cronx

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gitlab.fx696.com/trade/kit/redislock"
)

func TestNewInvalidMode(t *testing.T) {
	_, err := New(WithMode(Mode("bad")))
	if !errors.Is(err, ErrInvalidMode) {
		t.Fatalf("err = %v, want ErrInvalidMode", err)
	}
}

func TestNewRedislockModeNeedMutex(t *testing.T) {
	_, err := New(WithMode(ModeRedisLock))
	if !errors.Is(err, ErrMutexRequired) {
		t.Fatalf("err = %v, want ErrMutexRequired", err)
	}
}

func TestRegisterValidation(t *testing.T) {
	s, err := New()
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	if err := s.Register("", "@every 1s", func(ctx context.Context) error { return nil }); !errors.Is(err, ErrJobNameRequired) {
		t.Fatalf("err = %v, want ErrJobNameRequired", err)
	}
	if err := s.Register("job-1", "", func(ctx context.Context) error { return nil }); !errors.Is(err, ErrSpecRequired) {
		t.Fatalf("err = %v, want ErrSpecRequired", err)
	}
	if err := s.Register("job-1", "@every 1s", nil); !errors.Is(err, ErrHandlerRequired) {
		t.Fatalf("err = %v, want ErrHandlerRequired", err)
	}
	if err := s.Register("job-1", "@every 1s", func(ctx context.Context) error { return nil }, WithJobStrictPeriod(time.Minute)); !errors.Is(err, ErrStrictPeriodMode) {
		t.Fatalf("err = %v, want ErrStrictPeriodMode", err)
	}
}

func TestRegisterStrictPeriodSize(t *testing.T) {
	s, err := New(
		WithMode(ModeRedisLock),
		WithMutex(&fakeMutex{}),
	)
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	if err := s.Register("job-1", "@every 1s", func(ctx context.Context) error { return nil }, WithJobStrictPeriod(0)); !errors.Is(err, ErrStrictPeriodSize) {
		t.Fatalf("err = %v, want ErrStrictPeriodSize", err)
	}
}

func TestRegisterRemoveJobs(t *testing.T) {
	s, err := New()
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	h := func(ctx context.Context) error { return nil }
	if err := s.Register("job-1", "@every 1s", h, WithJobTimeout(2*time.Second), WithJobLockTTL(5*time.Second)); err != nil {
		t.Fatalf("Register returned error: %v", err)
	}
	if err := s.Register("job-1", "@every 1s", h); !errors.Is(err, ErrJobAlreadyExists) {
		t.Fatalf("err = %v, want ErrJobAlreadyExists", err)
	}

	jobs := s.Jobs()
	if len(jobs) != 1 {
		t.Fatalf("len(jobs) = %d, want 1", len(jobs))
	}
	if jobs[0].Name != "job-1" {
		t.Fatalf("job name = %q, want job-1", jobs[0].Name)
	}

	if err := s.Remove("job-1"); err != nil {
		t.Fatalf("Remove returned error: %v", err)
	}
	if err := s.Remove("job-1"); !errors.Is(err, ErrJobNotFound) {
		t.Fatalf("err = %v, want ErrJobNotFound", err)
	}
}

func TestExecuteJobSuccess(t *testing.T) {
	logger := &recordLogger{}
	metrics := &metricsRecorder{}

	s, err := New(WithLogger(logger), WithMetrics(metrics.Fn))
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	s.executeJob(&jobEntry{
		name:    "success-job",
		spec:    "@every 1s",
		handler: func(ctx context.Context) error { return nil },
		lockKey: "cronx:lock:success-job",
		lockTTL: time.Second,
	})

	lastMetric, ok := metrics.Last()
	if !ok {
		t.Fatal("expected metric call")
	}
	if lastMetric.status != StatusSuccess {
		t.Fatalf("status = %q, want %q", lastMetric.status, StatusSuccess)
	}

	lastLog, ok := logger.Last()
	if !ok {
		t.Fatal("expected log call")
	}
	if lastLog.msg != MsgJobSucceeded {
		t.Fatalf("msg = %q, want %q", lastLog.msg, MsgJobSucceeded)
	}
	if lastLog.fields.Caller != "" {
		t.Fatalf("caller = %q, want empty by default", lastLog.fields.Caller)
	}
}

func TestExecuteJobSkippedRunning(t *testing.T) {
	metrics := &metricsRecorder{}

	s, err := New(WithMetrics(metrics.Fn))
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	job := &jobEntry{
		name:            "running-job",
		spec:            "@every 1s",
		handler:         func(ctx context.Context) error { return nil },
		allowConcurrent: false,
		lockKey:         "cronx:lock:running-job",
		lockTTL:         time.Second,
	}
	job.running.Store(true)

	s.executeJob(job)

	lastMetric, ok := metrics.Last()
	if !ok {
		t.Fatal("expected metric call")
	}
	if lastMetric.status != StatusSkippedRunning {
		t.Fatalf("status = %q, want %q", lastMetric.status, StatusSkippedRunning)
	}
}

func TestExecuteJobTimeout(t *testing.T) {
	metrics := &metricsRecorder{}

	s, err := New(WithMetrics(metrics.Fn))
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	s.executeJob(&jobEntry{
		name:    "timeout-job",
		spec:    "@every 1s",
		timeout: 30 * time.Millisecond,
		handler: func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		},
		lockKey: "cronx:lock:timeout-job",
		lockTTL: time.Second,
	})

	lastMetric, ok := metrics.Last()
	if !ok {
		t.Fatal("expected metric call")
	}
	if lastMetric.status != StatusTimeout {
		t.Fatalf("status = %q, want %q", lastMetric.status, StatusTimeout)
	}
}

func TestExecuteJobPanic(t *testing.T) {
	metrics := &metricsRecorder{}

	s, err := New(WithMetrics(metrics.Fn), WithRecoverPanics(true))
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	s.executeJob(&jobEntry{
		name: "panic-job",
		spec: "@every 1s",
		handler: func(ctx context.Context) error {
			panic("boom")
		},
		lockKey: "cronx:lock:panic-job",
		lockTTL: time.Second,
	})

	lastMetric, ok := metrics.Last()
	if !ok {
		t.Fatal("expected metric call")
	}
	if lastMetric.status != StatusPanic {
		t.Fatalf("status = %q, want %q", lastMetric.status, StatusPanic)
	}
}

func TestExecuteJobRedislockSkipped(t *testing.T) {
	metrics := &metricsRecorder{}
	mutex := &fakeMutex{
		lockFn: func(ctx context.Context, key string, expireTime time.Duration, opts ...redislock.Option) (redislock.Lock, error) {
			return nil, redislock.ErrLockFailed
		},
	}

	s, err := New(
		WithMode(ModeRedisLock),
		WithMutex(mutex),
		WithMetrics(metrics.Fn),
	)
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	s.executeJob(&jobEntry{
		name:    "dist-job",
		spec:    "@every 1s",
		handler: func(ctx context.Context) error { return nil },
		lockKey: "cronx:lock:dist-job",
		lockTTL: time.Second,
	})

	lastMetric, ok := metrics.Last()
	if !ok {
		t.Fatal("expected metric call")
	}
	if lastMetric.status != StatusSkippedLock {
		t.Fatalf("status = %q, want %q", lastMetric.status, StatusSkippedLock)
	}
}

func TestExecuteJobStrictPeriodSlotDedup(t *testing.T) {
	metrics := &metricsRecorder{}

	var (
		mu        sync.Mutex
		slotSeen  = make(map[string]struct{})
		execCount atomic.Int32
	)

	mutex := &fakeMutex{
		lockFn: func(ctx context.Context, key string, expireTime time.Duration, opts ...redislock.Option) (redislock.Lock, error) {
			if strings.Contains(key, ":slot:") {
				mu.Lock()
				defer mu.Unlock()
				if _, ok := slotSeen[key]; ok {
					return nil, redislock.ErrLockFailed
				}
				slotSeen[key] = struct{}{}
				return &fakeLock{}, nil
			}
			return &fakeLock{}, nil
		},
	}

	s, err := New(
		WithMode(ModeRedisLock),
		WithMutex(mutex),
		WithMetrics(metrics.Fn),
	)
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	job := &jobEntry{
		name:         "strict-job",
		spec:         "@every 1s",
		lockKey:      "cronx:lock:strict-job",
		lockTTL:      time.Second,
		strictPeriod: time.Hour, // 连续两次调用必然落在同一个 slot
		handler: func(ctx context.Context) error {
			execCount.Add(1)
			return nil
		},
	}

	s.executeJob(job)
	s.executeJob(job)

	if got := execCount.Load(); got != 1 {
		t.Fatalf("execCount = %d, want 1", got)
	}

	lastMetric, ok := metrics.Last()
	if !ok {
		t.Fatal("expected metric call")
	}
	if lastMetric.status != StatusSkippedSlot {
		t.Fatalf("status = %q, want %q", lastMetric.status, StatusSkippedSlot)
	}
}

func TestRunStopByContext(t *testing.T) {
	s, err := New()
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- s.Run(ctx)
	}()

	time.Sleep(20 * time.Millisecond)
	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Run did not return in time")
	}
}

func TestExecuteJobUsesExecutionContextBuilder(t *testing.T) {
	type ctxKey struct{}

	logger := &recordLogger{}
	metrics := &metricsRecorder{}

	var (
		buildCalls     atomic.Int32
		finishCalls    atomic.Int32
		builderMeta    JobMeta
		finishStatus   string
		finishErr      error
		handlerTraceID string
	)

	s, err := New(
		WithLogger(logger),
		WithMetrics(metrics.Fn),
		WithExecutionContextBuilder(func(meta JobMeta) (context.Context, func(status string, err error)) {
			buildCalls.Add(1)
			builderMeta = meta
			ctx := context.WithValue(context.Background(), ctxKey{}, "trace-cron-1")
			return ctx, func(status string, err error) {
				finishCalls.Add(1)
				finishStatus = status
				finishErr = err
			}
		}),
	)
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	s.executeJob(&jobEntry{
		name:    "trace-job",
		spec:    "@every 1s",
		lockKey: "cronx:lock:trace-job",
		lockTTL: time.Second,
		handler: func(ctx context.Context) error {
			v, _ := ctx.Value(ctxKey{}).(string)
			handlerTraceID = v
			return nil
		},
	})

	if buildCalls.Load() != 1 {
		t.Fatalf("buildCalls = %d, want 1", buildCalls.Load())
	}
	if finishCalls.Load() != 1 {
		t.Fatalf("finishCalls = %d, want 1", finishCalls.Load())
	}
	if finishStatus != StatusSuccess || finishErr != nil {
		t.Fatalf("finish = (%q, %v), want (%q, nil)", finishStatus, finishErr, StatusSuccess)
	}
	if handlerTraceID != "trace-cron-1" {
		t.Fatalf("handler trace id = %q, want trace-cron-1", handlerTraceID)
	}
	if builderMeta.JobName != "trace-job" || builderMeta.Scheduler != defaultSchedulerName || builderMeta.Mode != ModeLocal {
		t.Fatalf("builder meta = %+v", builderMeta)
	}

	lastLog, ok := logger.Last()
	if !ok {
		t.Fatal("expected log call")
	}
	if got, _ := lastLog.ctx.Value(ctxKey{}).(string); got != "trace-cron-1" {
		t.Fatalf("log ctx trace = %q, want trace-cron-1", got)
	}

	lastMetric, ok := metrics.Last()
	if !ok {
		t.Fatal("expected metric call")
	}
	if got, _ := lastMetric.ctx.Value(ctxKey{}).(string); got != "trace-cron-1" {
		t.Fatalf("metric ctx trace = %q, want trace-cron-1", got)
	}
}

func TestExecuteJobContextBuilderFinishOnSkipped(t *testing.T) {
	var (
		finishStatus string
		finishErr    error
	)

	s, err := New(
		WithExecutionContextBuilder(func(meta JobMeta) (context.Context, func(status string, err error)) {
			return context.Background(), func(status string, err error) {
				finishStatus = status
				finishErr = err
			}
		}),
	)
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	job := &jobEntry{
		name:            "skip-job",
		spec:            "@every 1s",
		allowConcurrent: false,
		lockKey:         "cronx:lock:skip-job",
		lockTTL:         time.Second,
		handler: func(ctx context.Context) error {
			t.Fatal("handler should not be called when skipped")
			return nil
		},
	}
	job.running.Store(true)

	s.executeJob(job)

	if finishStatus != StatusSkippedRunning {
		t.Fatalf("finish status = %q, want %q", finishStatus, StatusSkippedRunning)
	}
	if finishErr != nil {
		t.Fatalf("finish err = %v, want nil", finishErr)
	}
}

func TestExecuteJobLoggerCallerEnabled(t *testing.T) {
	logger := &recordLogger{}

	s, err := New(
		WithLogger(logger),
		WithLoggerCaller(true),
	)
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	s.executeJob(&jobEntry{
		name:    "caller-job",
		spec:    "@every 1s",
		caller:  "svc/cron_test.go:1",
		lockKey: "cronx:lock:caller-job",
		lockTTL: time.Second,
		handler: func(ctx context.Context) error { return nil },
	})

	lastLog, ok := logger.Last()
	if !ok {
		t.Fatal("expected log call")
	}
	if lastLog.fields.Caller != "svc/cron_test.go:1" {
		t.Fatalf("caller = %q, want %q", lastLog.fields.Caller, "svc/cron_test.go:1")
	}
}

func TestExecuteJobContextBuilderNilFallback(t *testing.T) {
	s, err := New(
		WithExecutionContextBuilder(func(meta JobMeta) (context.Context, func(status string, err error)) {
			return nil, nil
		}),
	)
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	var handlerCtxNil bool
	s.executeJob(&jobEntry{
		name:    "nil-builder-job",
		spec:    "@every 1s",
		lockKey: "cronx:lock:nil-builder-job",
		lockTTL: time.Second,
		handler: func(ctx context.Context) error {
			handlerCtxNil = (ctx == nil)
			return nil
		},
	})

	if handlerCtxNil {
		t.Fatal("handler ctx should not be nil")
	}
}
