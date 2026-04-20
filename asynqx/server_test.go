package asynqx

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hibiken/asynq"
	"gitlab.fx696.com/trade/kit/loglevel"
	oteltrace "go.opentelemetry.io/otel/trace"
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

func TestServerEmitLifecycleHooksOnSuccess(t *testing.T) {
	runner := &stubServerRunner{started: make(chan struct{})}
	hook := &taskLifecycleHookRecorder{}
	server := newServerWithRunner("", runner, asynq.HandlerFunc(func(ctx context.Context, task *asynq.Task) error {
		return nil
	}), NoopLogger{}, nil, []TaskLifecycleHook{hook})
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
	if hook.StartedCount() != 1 {
		t.Fatalf("started count = %d, want 1", hook.StartedCount())
	}
	if hook.SucceededCount() != 1 {
		t.Fatalf("succeeded count = %d, want 1", hook.SucceededCount())
	}
	if hook.FailedCount() != 0 {
		t.Fatalf("failed count = %d, want 0", hook.FailedCount())
	}

	cancel()
	<-done
}

func TestServerRestoresTraceAndTaskRefForHooksAndHandler(t *testing.T) {
	runner := &stubServerRunner{started: make(chan struct{})}
	hook := &taskLifecycleHookRecorder{}
	testTracer := installAsynqxTestTelemetry(t)
	upstreamCtx, upstreamSpan := testTracer.Start(context.Background(), "enqueue.request")
	defer upstreamSpan.End()
	upstreamCtx = WithTaskRef(upstreamCtx, TaskRef{BizID: "biz-server"})

	raw, err := wrapTaskPayload(upstreamCtx, []byte(`{"id":1}`))
	if err != nil {
		t.Fatalf("wrapTaskPayload returned error: %v", err)
	}

	var handlerTraceID string
	var handlerTaskRef string
	server := newServerWithRunner("", runner, asynq.HandlerFunc(func(ctx context.Context, task *asynq.Task) error {
		handlerTraceID = oteltrace.SpanContextFromContext(ctx).TraceID().String()
		if ref, ok := TaskRefFromContext(ctx); ok {
			handlerTaskRef = ref.BizID
		}
		return nil
	}), NoopLogger{}, nil, []TaskLifecycleHook{hook})
	server.taskIDFromCtx = func(context.Context) string { return "task-server-1" }
	server.retryMetaFromCtx = func(context.Context) (int, int) { return 0, 3 }

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- server.Run(ctx)
	}()
	<-runner.started

	if err := runner.handler.ProcessTask(context.Background(), asynq.NewTask("mail:send", raw)); err != nil {
		t.Fatalf("ProcessTask returned error: %v", err)
	}

	wantTraceID := upstreamSpan.SpanContext().TraceID().String()
	if handlerTraceID != wantTraceID {
		t.Fatalf("handler trace id = %s, want %s", handlerTraceID, wantTraceID)
	}
	if handlerTaskRef != "biz-server" {
		t.Fatalf("handler task ref = %s, want biz-server", handlerTaskRef)
	}

	startedCtx, ok := hook.LastStartedContext()
	if !ok {
		t.Fatal("expected started context")
	}
	if got := oteltrace.SpanContextFromContext(startedCtx).TraceID().String(); got != wantTraceID {
		t.Fatalf("started trace id = %s, want %s", got, wantTraceID)
	}
	if ref, ok := TaskRefFromContext(startedCtx); !ok || ref.BizID != "biz-server" {
		t.Fatalf("started task ref = %+v, %v", ref, ok)
	}

	successCtx, ok := hook.LastSucceededContext()
	if !ok {
		t.Fatal("expected succeeded context")
	}
	if got := oteltrace.SpanContextFromContext(successCtx).TraceID().String(); got != wantTraceID {
		t.Fatalf("success trace id = %s, want %s", got, wantTraceID)
	}
	if ref, ok := TaskRefFromContext(successCtx); !ok || ref.BizID != "biz-server" {
		t.Fatalf("success task ref = %+v, %v", ref, ok)
	}

	cancel()
	<-done
}

func TestServerSkipSyncOnRetryableFailure(t *testing.T) {
	runner := &stubServerRunner{started: make(chan struct{})}
	hook := &taskLifecycleHookRecorder{}
	server := newServerWithRunner("", runner, asynq.HandlerFunc(func(ctx context.Context, task *asynq.Task) error {
		return errors.New("temporary error")
	}), NoopLogger{}, nil, []TaskLifecycleHook{hook})
	server.taskIDFromCtx = func(context.Context) string { return "task-2" }
	server.retryMetaFromCtx = func(context.Context) (int, int) { return 1, 3 } // 中间重试阶段

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- server.Run(ctx)
	}()
	<-runner.started

	_ = runner.handler.ProcessTask(context.Background(), asynq.NewTask("mail:send", []byte(`{}`)))
	if hook.StartedCount() != 0 {
		t.Fatalf("started count = %d, want 0", hook.StartedCount())
	}
	if hook.FailedCount() != 0 {
		t.Fatalf("failed count = %d, want 0", hook.FailedCount())
	}

	cancel()
	<-done
}

func TestServerEmitFailedHookOnFinalFailure(t *testing.T) {
	runner := &stubServerRunner{started: make(chan struct{})}
	hook := &taskLifecycleHookRecorder{}
	server := newServerWithRunner("", runner, asynq.HandlerFunc(func(ctx context.Context, task *asynq.Task) error {
		return errors.New("still failing")
	}), NoopLogger{}, nil, []TaskLifecycleHook{hook})
	server.taskIDFromCtx = func(context.Context) string { return "task-3" }
	server.retryMetaFromCtx = func(context.Context) (int, int) { return 3, 3 } // 最终失败

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- server.Run(ctx)
	}()
	<-runner.started

	_ = runner.handler.ProcessTask(context.Background(), asynq.NewTask("mail:send", []byte(`{}`)))
	if hook.FailedCount() != 1 {
		t.Fatalf("failed count = %d, want 1", hook.FailedCount())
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
