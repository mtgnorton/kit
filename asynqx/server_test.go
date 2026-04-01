package asynqx

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hibiken/asynq"
	"gitlab.fx696.com/trade/kit/loglevel"
)

type stubServerRunner struct {
	startErr error
	started  chan struct{}
	handler  asynq.Handler

	shutdownCalls int
}

func (s *stubServerRunner) Start(handler asynq.Handler) error {
	s.handler = handler
	if s.started != nil {
		close(s.started)
	}
	return s.startErr
}

func (s *stubServerRunner) Shutdown() {
	s.shutdownCalls++
}

func TestServerRunAndCleanup(t *testing.T) {
	runner := &stubServerRunner{started: make(chan struct{})}
	logger := &recordLogger{}
	metrics := &metricsRecorder{}

	server := newServerWithRunner("", runner, asynq.HandlerFunc(func(ctx context.Context, task *asynq.Task) error {
		return nil
	}), logger, metrics.Fn, nil)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- server.Run(ctx)
	}()

	select {
	case <-runner.started:
	case <-time.After(time.Second):
		t.Fatal("server did not start in time")
	}

	if runner.handler == nil {
		t.Fatal("wrapped handler should be set")
	}
	if err := runner.handler.ProcessTask(context.Background(), asynq.NewTask("mail:send", []byte(`{}`))); err != nil {
		t.Fatalf("wrapped handler returned error: %v", err)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Run should return after cancel")
	}

	if runner.shutdownCalls != 1 {
		t.Fatalf("shutdownCalls = %d, want 1", runner.shutdownCalls)
	}

	lastMetric, ok := metrics.Last()
	if !ok {
		t.Fatal("expected metric call")
	}
	if lastMetric.operation != OperationProcess || lastMetric.taskType != "mail:send" || lastMetric.err != nil {
		t.Fatalf("last metric = %+v", lastMetric)
	}
}

func TestNewServerRequireRedisConnOpt(t *testing.T) {
	_, err := NewServer(
		WithServerHandler(asynq.HandlerFunc(func(ctx context.Context, task *asynq.Task) error {
			return nil
		})),
	)
	if !errors.Is(err, ErrNilRedisConnOpt) {
		t.Fatalf("err = %v, want ErrNilRedisConnOpt", err)
	}
}

func TestNewServerRequireHandler(t *testing.T) {
	_, err := NewServer(WithServerRedisConnOpt(asynq.RedisClientOpt{Addr: "127.0.0.1:6379"}))
	if !errors.Is(err, ErrNilHandler) {
		t.Fatalf("err = %v, want ErrNilHandler", err)
	}
}

func TestServerWrappedHandlerError(t *testing.T) {
	runner := &stubServerRunner{started: make(chan struct{})}
	logger := &recordLogger{}
	metrics := &metricsRecorder{}
	processErr := errors.New("biz failed")

	server := newServerWithRunner("", runner, asynq.HandlerFunc(func(ctx context.Context, task *asynq.Task) error {
		return processErr
	}), logger, metrics.Fn, nil)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- server.Run(ctx)
	}()
	<-runner.started

	err := runner.handler.ProcessTask(context.Background(), asynq.NewTask("mail:send", []byte(`{}`)))
	if !errors.Is(err, processErr) {
		t.Fatalf("err = %v, want processErr", err)
	}

	lastLog, ok := logger.Last()
	if !ok {
		t.Fatal("expected log call")
	}
	if lastLog.level != loglevel.Error || lastLog.msg != MsgTaskProcessFailed {
		t.Fatalf("last log = %+v", lastLog)
	}
	if lastLog.fields.Caller != "" {
		t.Fatalf("caller = %q, want empty by default", lastLog.fields.Caller)
	}

	cancel()
	<-done
}

func TestServerRunStartError(t *testing.T) {
	startErr := errors.New("start failed")
	runner := &stubServerRunner{startErr: startErr}
	logger := &recordLogger{}
	server := newServerWithRunner("", runner, asynq.HandlerFunc(func(ctx context.Context, task *asynq.Task) error {
		return nil
	}), logger, nil, nil)

	err := server.Run(context.Background())
	if !errors.Is(err, startErr) {
		t.Fatalf("err = %v, want startErr", err)
	}
	if runner.shutdownCalls != 0 {
		t.Fatalf("shutdownCalls = %d, want 0", runner.shutdownCalls)
	}
}

func TestServerCleanupIdempotent(t *testing.T) {
	runner := &stubServerRunner{}
	server := newServerWithRunner("", runner, asynq.HandlerFunc(func(ctx context.Context, task *asynq.Task) error {
		return nil
	}), NoopLogger{}, nil, nil)

	_ = server.Cleanup(context.Background())
	server.Shutdown()
	_ = server.Cleanup(context.Background())

	if runner.shutdownCalls != 1 {
		t.Fatalf("shutdownCalls = %d, want 1", runner.shutdownCalls)
	}
}

func TestServerSyncTaskStateOnSuccess(t *testing.T) {
	runner := &stubServerRunner{started: make(chan struct{})}
	store := &taskStateStoreRecorder{}
	server := newServerWithRunner("", runner, asynq.HandlerFunc(func(ctx context.Context, task *asynq.Task) error {
		return nil
	}), NoopLogger{}, nil, store)
	server.taskIDFromCtx = func(context.Context) string { return "task-1" }
	server.retryMetaFromCtx = func(context.Context) (int, int) { return 0, 3 }

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- server.Run(ctx)
	}()
	<-runner.started

	if err := runner.handler.ProcessTask(context.Background(), asynq.NewTask("mail:send", []byte(`{}`))); err != nil {
		t.Fatalf("ProcessTask returned error: %v", err)
	}
	if store.RunningCount() != 1 {
		t.Fatalf("running count = %d, want 1", store.RunningCount())
	}
	if store.SuccessCount() != 1 {
		t.Fatalf("success count = %d, want 1", store.SuccessCount())
	}
	if store.FailedCount() != 0 {
		t.Fatalf("failed count = %d, want 0", store.FailedCount())
	}

	cancel()
	<-done
}

func TestServerSkipSyncOnRetryableFailure(t *testing.T) {
	runner := &stubServerRunner{started: make(chan struct{})}
	store := &taskStateStoreRecorder{}
	server := newServerWithRunner("", runner, asynq.HandlerFunc(func(ctx context.Context, task *asynq.Task) error {
		return errors.New("temporary error")
	}), NoopLogger{}, nil, store)
	server.taskIDFromCtx = func(context.Context) string { return "task-2" }
	server.retryMetaFromCtx = func(context.Context) (int, int) { return 1, 3 } // 中间重试阶段

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- server.Run(ctx)
	}()
	<-runner.started

	_ = runner.handler.ProcessTask(context.Background(), asynq.NewTask("mail:send", []byte(`{}`)))
	if store.RunningCount() != 0 {
		t.Fatalf("running count = %d, want 0", store.RunningCount())
	}
	if store.FailedCount() != 0 {
		t.Fatalf("failed count = %d, want 0", store.FailedCount())
	}

	cancel()
	<-done
}

func TestServerMarkFinalFailed(t *testing.T) {
	runner := &stubServerRunner{started: make(chan struct{})}
	store := &taskStateStoreRecorder{}
	server := newServerWithRunner("", runner, asynq.HandlerFunc(func(ctx context.Context, task *asynq.Task) error {
		return errors.New("still failing")
	}), NoopLogger{}, nil, store)
	server.taskIDFromCtx = func(context.Context) string { return "task-3" }
	server.retryMetaFromCtx = func(context.Context) (int, int) { return 3, 3 } // 最终失败

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- server.Run(ctx)
	}()
	<-runner.started

	_ = runner.handler.ProcessTask(context.Background(), asynq.NewTask("mail:send", []byte(`{}`)))
	if store.FailedCount() != 1 {
		t.Fatalf("failed count = %d, want 1", store.FailedCount())
	}

	cancel()
	<-done
}

func TestIsFinalFailure(t *testing.T) {
	if isFinalFailure(nil, 0, 3) {
		t.Fatal("nil error should not be final failure")
	}
	if !isFinalFailure(asynq.SkipRetry, 0, 3) {
		t.Fatal("SkipRetry should be final failure")
	}
	if !isFinalFailure(asynq.RevokeTask, 0, 3) {
		t.Fatal("RevokeTask should be final failure")
	}
	if !isFinalFailure(errors.New("x"), 3, 3) {
		t.Fatal("retried >= maxRetry should be final failure")
	}
	if isFinalFailure(errors.New("x"), 1, 3) {
		t.Fatal("middle retry should not be final failure")
	}
}

func TestServerWrappedHandlerLoggerCallerEnabled(t *testing.T) {
	runner := &stubServerRunner{started: make(chan struct{})}
	logger := &recordLogger{}

	server := newServerWithRunner("", runner, asynq.HandlerFunc(func(ctx context.Context, task *asynq.Task) error {
		return errors.New("biz failed")
	}), logger, nil, nil)
	server.loggerCaller = true
	server.caller = "svc/server_test.go:1"

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- server.Run(ctx)
	}()
	<-runner.started

	_ = runner.handler.ProcessTask(context.Background(), asynq.NewTask("mail:send", []byte(`{}`)))

	lastLog, ok := logger.Last()
	if !ok {
		t.Fatal("expected log call")
	}
	if lastLog.fields.Caller != server.caller {
		t.Fatalf("caller = %q, want %q", lastLog.fields.Caller, server.caller)
	}

	cancel()
	<-done
}
