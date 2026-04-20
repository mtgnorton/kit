package scheduler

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
	_, err := NewClustered(nil)
	if !errors.Is(err, ErrMutexRequired) {
		t.Fatalf("err = %v, want ErrMutexRequired", err)
	}
}

func TestRegisterValidation(t *testing.T) {
	s, err := NewLocal()
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	if err := s.Register(Job{}); !errors.Is(err, ErrJobNameRequired) {
		t.Fatalf("err = %v, want ErrJobNameRequired", err)
	}
	if err := s.Register(Job{Name: "job-1"}); !errors.Is(err, ErrSpecRequired) {
		t.Fatalf("err = %v, want ErrSpecRequired", err)
	}
	if err := s.Register(Job{Name: "job-1", Spec: "@every 1s"}); !errors.Is(err, ErrHandlerRequired) {
		t.Fatalf("err = %v, want ErrHandlerRequired", err)
	}
	if err := s.Register(Job{
		Name:    "job-1",
		Spec:    "@every 1s",
		Handler: func(ctx context.Context) error { return nil },
		Options: NewJobOptions(WithJobScheduledDedup(time.Minute)),
	}); !errors.Is(err, ErrScheduledDedupRequiresClustered) {
		t.Fatalf("err = %v, want ErrScheduledDedupRequiresClustered", err)
	}
}

func TestRegisterScheduledDedupWindowSize(t *testing.T) {
	s, err := NewClustered(&fakeMutex{})
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	err = s.Register(Job{
		Name:    "job-1",
		Spec:    "@every 1s",
		Handler: func(ctx context.Context) error { return nil },
		Options: NewJobOptions(WithJobScheduledDedup(0)),
	})
	if !errors.Is(err, ErrScheduledDedupWindowInvalid) {
		t.Fatalf("err = %v, want ErrScheduledDedupWindowInvalid", err)
	}
}

func TestRegisterInvalidLocalConcurrency(t *testing.T) {
	s, err := NewLocal()
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	err = s.Register(Job{
		Name:    "job-1",
		Spec:    "@every 1s",
		Handler: func(ctx context.Context) error { return nil },
		Options: NewJobOptions(WithJobLocalConcurrency(LocalConcurrency("bad"))),
	})
	if !errors.Is(err, ErrInvalidLocalConcurrency) {
		t.Fatalf("err = %v, want ErrInvalidLocalConcurrency", err)
	}
}

func TestRegisterRemoveJobs(t *testing.T) {
	s, err := NewLocal()
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	job := Job{
		Name:    "job-1",
		Spec:    "@every 1s",
		Handler: func(ctx context.Context) error { return nil },
		Options: NewJobOptions(
			WithJobTimeout(2*time.Second),
			WithJobClusterRunLockTTL(5*time.Second),
		),
	}
	if err := s.Register(job); err != nil {
		t.Fatalf("Register returned error: %v", err)
	}
	if err := s.Register(job); !errors.Is(err, ErrJobAlreadyExists) {
		t.Fatalf("err = %v, want ErrJobAlreadyExists", err)
	}

	jobs := s.Jobs()
	if len(jobs) != 1 {
		t.Fatalf("len(jobs) = %d, want 1", len(jobs))
	}
	if jobs[0].Name != "job-1" {
		t.Fatalf("job name = %q, want job-1", jobs[0].Name)
	}
	if jobs[0].Timeout != 2*time.Second {
		t.Fatalf("timeout = %v, want 2s", jobs[0].Timeout)
	}
	if jobs[0].ClusterRunLockTTL != 5*time.Second {
		t.Fatalf("cluster run lock ttl = %v, want 5s", jobs[0].ClusterRunLockTTL)
	}

	if err := s.Remove("job-1"); err != nil {
		t.Fatalf("Remove returned error: %v", err)
	}
	if err := s.Remove("job-1"); !errors.Is(err, ErrJobNotFound) {
		t.Fatalf("err = %v, want ErrJobNotFound", err)
	}
}

func TestTriggerSuccess(t *testing.T) {
	logger := &recordLogger{}
	metrics := &metricsRecorder{}

	s, err := NewLocal(WithLogger(logger), WithMetrics(metrics.Fn))
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}
	if err := s.Register(Job{
		Name:    "success-job",
		Spec:    "@every 1s",
		Handler: func(ctx context.Context) error { return nil },
	}); err != nil {
		t.Fatalf("Register returned error: %v", err)
	}

	if err := s.Trigger(context.Background(), "success-job"); err != nil {
		t.Fatalf("Trigger returned error: %v", err)
	}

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
}

func TestTriggerUsesParentContext(t *testing.T) {
	type ctxKey struct{}

	s, err := NewLocal()
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	var got string
	if err := s.Register(Job{
		Name: "manual-job",
		Spec: "@every 1s",
		Handler: func(ctx context.Context) error {
			got, _ = ctx.Value(ctxKey{}).(string)
			return nil
		},
	}); err != nil {
		t.Fatalf("Register returned error: %v", err)
	}

	ctx := context.WithValue(context.Background(), ctxKey{}, "manual-trace")
	if err := s.Trigger(ctx, "manual-job"); err != nil {
		t.Fatalf("Trigger returned error: %v", err)
	}
	if got != "manual-trace" {
		t.Fatalf("got trace = %q, want manual-trace", got)
	}
}

func TestTriggerSkippedRunning(t *testing.T) {
	metrics := &metricsRecorder{}

	s, err := NewLocal(WithMetrics(metrics.Fn))
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	job := &jobEntry{
		name:              "running-job",
		spec:              "@every 1s",
		handler:           func(ctx context.Context) error { return nil },
		localConcurrency:  LocalSerial,
		clusterRunLockKey: "scheduler:lock:running-job",
		clusterRunLockTTL: time.Second,
	}
	job.running.Store(true)

	err = s.runJob(context.Background(), job, false)
	if !errors.Is(err, ErrJobSkippedRunning) {
		t.Fatalf("err = %v, want ErrJobSkippedRunning", err)
	}

	lastMetric, ok := metrics.Last()
	if !ok {
		t.Fatal("expected metric call")
	}
	if lastMetric.status != StatusSkippedRunning {
		t.Fatalf("status = %q, want %q", lastMetric.status, StatusSkippedRunning)
	}
}

func TestTriggerTimeout(t *testing.T) {
	metrics := &metricsRecorder{}

	s, err := NewLocal(WithMetrics(metrics.Fn))
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}
	if err := s.Register(Job{
		Name: "timeout-job",
		Spec: "@every 1s",
		Handler: func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		},
		Options: NewJobOptions(WithJobTimeout(30 * time.Millisecond)),
	}); err != nil {
		t.Fatalf("Register returned error: %v", err)
	}

	err = s.Trigger(context.Background(), "timeout-job")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}

	lastMetric, ok := metrics.Last()
	if !ok {
		t.Fatal("expected metric call")
	}
	if lastMetric.status != StatusTimeout {
		t.Fatalf("status = %q, want %q", lastMetric.status, StatusTimeout)
	}
}

func TestTriggerPanic(t *testing.T) {
	metrics := &metricsRecorder{}

	s, err := NewLocal(WithMetrics(metrics.Fn), WithRecoverPanics(true))
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}
	if err := s.Register(Job{
		Name: "panic-job",
		Spec: "@every 1s",
		Handler: func(ctx context.Context) error {
			panic("boom")
		},
	}); err != nil {
		t.Fatalf("Register returned error: %v", err)
	}

	err = s.Trigger(context.Background(), "panic-job")
	if err == nil || !strings.Contains(err.Error(), "panic: boom") {
		t.Fatalf("err = %v, want panic error", err)
	}

	lastMetric, ok := metrics.Last()
	if !ok {
		t.Fatal("expected metric call")
	}
	if lastMetric.status != StatusPanic {
		t.Fatalf("status = %q, want %q", lastMetric.status, StatusPanic)
	}
}

func TestTriggerClusteredLockSkipped(t *testing.T) {
	metrics := &metricsRecorder{}
	mutex := &fakeMutex{
		lockFn: func(ctx context.Context, key string, expireTime time.Duration, opts ...redislock.Option) (redislock.Lock, error) {
			return nil, redislock.ErrLockFailed
		},
	}

	s, err := NewClustered(
		mutex,
		WithMetrics(metrics.Fn),
	)
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}
	if err := s.Register(Job{
		Name:    "dist-job",
		Spec:    "@every 1s",
		Handler: func(ctx context.Context) error { return nil },
	}); err != nil {
		t.Fatalf("Register returned error: %v", err)
	}

	err = s.Trigger(context.Background(), "dist-job")
	if !errors.Is(err, ErrJobSkippedLock) {
		t.Fatalf("err = %v, want ErrJobSkippedLock", err)
	}

	lastMetric, ok := metrics.Last()
	if !ok {
		t.Fatal("expected metric call")
	}
	if lastMetric.status != StatusSkippedLock {
		t.Fatalf("status = %q, want %q", lastMetric.status, StatusSkippedLock)
	}
}

func TestExecuteJobScheduledDedup(t *testing.T) {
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

	s, err := NewClustered(
		mutex,
		WithMetrics(metrics.Fn),
	)
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	job := &jobEntry{
		name:                 "strict-job",
		spec:                 "@every 1s",
		clusterRunLockKey:    "scheduler:lock:strict-job",
		clusterRunLockTTL:    time.Second,
		scheduledDedupWindow: time.Hour,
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
	s, err := NewLocal()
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

func TestRunPassesRootContextToScheduledJob(t *testing.T) {
	type ctxKey struct{}

	s, err := NewLocal()
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}
	if err := s.Register(Job{
		Name: "ctx-job",
		Spec: "@every 1h",
		Handler: func(ctx context.Context) error {
			return nil
		},
	}); err != nil {
		t.Fatalf("Register returned error: %v", err)
	}

	ctx := context.WithValue(context.Background(), ctxKey{}, "scheduled-trace")
	s.runMu.Lock()
	s.scheduleCtx = ctx
	s.runMu.Unlock()

	var got string
	job := s.jobs["ctx-job"]
	job.handler = func(ctx context.Context) error {
		got, _ = ctx.Value(ctxKey{}).(string)
		return nil
	}

	s.executeJob(job)

	if got != "scheduled-trace" {
		t.Fatalf("got trace = %q, want scheduled-trace", got)
	}
}

func TestRunContextCancellationReachesJob(t *testing.T) {
	s, err := NewLocal()
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	started := make(chan struct{}, 1)
	canceled := make(chan struct{}, 1)

	if err := s.Register(Job{
		Name: "cancel-job",
		Spec: "@every 100ms",
		Handler: func(ctx context.Context) error {
			select {
			case started <- struct{}{}:
			default:
			}
			<-ctx.Done()
			select {
			case canceled <- struct{}{}:
			default:
			}
			return ctx.Err()
		},
	}); err != nil {
		t.Fatalf("Register returned error: %v", err)
	}

	runCtx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- s.Run(runCtx)
	}()

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("job did not start in time")
	}

	cancel()

	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("job did not observe context cancellation")
	}

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Run did not exit in time")
	}
}

func TestShutdownCancelsRunningJob(t *testing.T) {
	s, err := NewLocal(WithShutdownTimeout(time.Second))
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}
	if err := s.Register(Job{
		Name: "shutdown-job",
		Spec: "@every 1s",
		Handler: func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		},
	}); err != nil {
		t.Fatalf("Register returned error: %v", err)
	}

	started := make(chan struct{}, 1)
	done := make(chan error, 1)
	job := s.jobs["shutdown-job"]
	job.handler = func(ctx context.Context) error {
		select {
		case started <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return ctx.Err()
	}

	go func() {
		done <- s.Trigger(context.Background(), "shutdown-job")
	}()

	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("job did not start in time")
	}

	s.Shutdown()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Trigger did not exit after shutdown")
	}
}

func TestShutdownTimeoutDoesNotBlockForever(t *testing.T) {
	s, err := NewLocal(WithShutdownTimeout(50 * time.Millisecond))
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}
	if err := s.Register(Job{
		Name: "slow-job",
		Spec: "@every 1s",
		Handler: func(ctx context.Context) error {
			time.Sleep(200 * time.Millisecond)
			return nil
		},
	}); err != nil {
		t.Fatalf("Register returned error: %v", err)
	}

	started := make(chan struct{}, 1)
	job := s.jobs["slow-job"]
	job.handler = func(ctx context.Context) error {
		select {
		case started <- struct{}{}:
		default:
		}
		time.Sleep(200 * time.Millisecond)
		return nil
	}

	go func() {
		_ = s.Trigger(context.Background(), "slow-job")
	}()

	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("job did not start in time")
	}

	startAt := time.Now()
	s.Shutdown()
	duration := time.Since(startAt)

	if duration > 150*time.Millisecond {
		t.Fatalf("shutdown took %v, want <= 150ms", duration)
	}
}

func TestTriggerSkipsScheduledDedupByDefault(t *testing.T) {
	var (
		execCount atomic.Int32
		slotCalls atomic.Int32
	)

	mutex := &fakeMutex{
		lockFn: func(ctx context.Context, key string, expireTime time.Duration, opts ...redislock.Option) (redislock.Lock, error) {
			if strings.Contains(key, ":slot:") {
				slotCalls.Add(1)
			}
			return &fakeLock{}, nil
		},
	}

	s, err := NewClustered(mutex)
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}
	if err := s.Register(Job{
		Name: "manual-job",
		Spec: "@every 1s",
		Handler: func(ctx context.Context) error {
			execCount.Add(1)
			return nil
		},
		Options: NewJobOptions(WithJobScheduledDedup(time.Minute)),
	}); err != nil {
		t.Fatalf("Register returned error: %v", err)
	}

	if err := s.Trigger(context.Background(), "manual-job"); err != nil {
		t.Fatalf("Trigger returned error: %v", err)
	}
	if err := s.Trigger(context.Background(), "manual-job"); err != nil {
		t.Fatalf("Trigger returned error: %v", err)
	}

	if execCount.Load() != 2 {
		t.Fatalf("execCount = %d, want 2", execCount.Load())
	}
	if slotCalls.Load() != 0 {
		t.Fatalf("slotCalls = %d, want 0", slotCalls.Load())
	}
}
