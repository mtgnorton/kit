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
	}), logger, metrics.Fn)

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
	}), logger, metrics.Fn)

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

	cancel()
	<-done
}

func TestServerRunStartError(t *testing.T) {
	startErr := errors.New("start failed")
	runner := &stubServerRunner{startErr: startErr}
	logger := &recordLogger{}
	server := newServerWithRunner("", runner, asynq.HandlerFunc(func(ctx context.Context, task *asynq.Task) error {
		return nil
	}), logger, nil)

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
	}), NoopLogger{}, nil)

	_ = server.Cleanup(context.Background())
	server.Shutdown()
	_ = server.Cleanup(context.Background())

	if runner.shutdownCalls != 1 {
		t.Fatalf("shutdownCalls = %d, want 1", runner.shutdownCalls)
	}
}
