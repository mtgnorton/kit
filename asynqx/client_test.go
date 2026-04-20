package asynqx

import (
	"context"
	"errors"
	"testing"

	"github.com/hibiken/asynq"
	"gitlab.fx696.com/trade/kit/loglevel"
	oteltrace "go.opentelemetry.io/otel/trace"
)

type stubEnqueuer struct {
	info *asynq.TaskInfo
	err  error

	task *asynq.Task
	opts []asynq.Option
}

func (s *stubEnqueuer) Enqueue(task *asynq.Task, opts ...asynq.Option) (*asynq.TaskInfo, error) {
	s.task = task
	s.opts = cloneOptions(opts)
	return s.info, s.err
}

func (s *stubEnqueuer) Close() error {
	return nil
}

func TestClientEnqueueTaskSuccess(t *testing.T) {
	stub := &stubEnqueuer{
		info: &asynq.TaskInfo{
			ID:    "task-1",
			Queue: "critical",
		},
	}
	logger := &recordLogger{}
	metrics := &metricsRecorder{}

	client, err := newClientWithEnqueuer(stub, newClientConfig(
		WithClientLogger(logger),
		WithClientMetrics(metrics.Fn),
		WithClientSerializer(JSONSerializer{}),
		WithClientDefaultTaskOptions(asynq.Queue("critical")),
	))
	if err != nil {
		t.Fatalf("newClientWithEnqueuer returned error: %v", err)
	}

	task := asynq.NewTask("mail:send", []byte(`{"id":1}`))
	info, err := client.EnqueueTask(context.Background(), task)
	if err != nil {
		t.Fatalf("EnqueueTask returned error: %v", err)
	}
	if info == nil || info.ID != "task-1" {
		t.Fatalf("info = %+v, want ID=task-1", info)
	}
	if queueFromOptions(stub.opts) != "critical" {
		t.Fatalf("queue = %q, want critical", queueFromOptions(stub.opts))
	}

	lastLog, ok := logger.Last()
	if !ok {
		t.Fatal("expected log call")
	}
	if lastLog.level != loglevel.Debug || lastLog.msg != MsgTaskEnqueued {
		t.Fatalf("last log = %+v", lastLog)
	}
	if lastLog.fields.Caller != "" {
		t.Fatalf("caller = %q, want empty by default", lastLog.fields.Caller)
	}

	lastMetric, ok := metrics.Last()
	if !ok {
		t.Fatal("expected metric call")
	}
	if lastMetric.operation != OperationEnqueue || lastMetric.taskType != "mail:send" || lastMetric.queue != "critical" || lastMetric.err != nil {
		t.Fatalf("last metric = %+v", lastMetric)
	}
}

func TestNewClientRequireRedisConnOpt(t *testing.T) {
	_, err := NewClient()
	if !errors.Is(err, ErrNilRedisConnOpt) {
		t.Fatalf("err = %v, want ErrNilRedisConnOpt", err)
	}
}

func TestClientEnqueueTaskError(t *testing.T) {
	enqueueErr := errors.New("redis down")
	stub := &stubEnqueuer{err: enqueueErr}
	logger := &recordLogger{}
	metrics := &metricsRecorder{}

	client, err := newClientWithEnqueuer(stub, newClientConfig(
		WithClientLogger(logger),
		WithClientMetrics(metrics.Fn),
		WithClientSerializer(JSONSerializer{}),
	))
	if err != nil {
		t.Fatalf("newClientWithEnqueuer returned error: %v", err)
	}

	task := asynq.NewTask("mail:send", []byte(`{"id":1}`))
	_, err = client.EnqueueTask(context.Background(), task, asynq.Queue("high"))
	if !errors.Is(err, enqueueErr) {
		t.Fatalf("err = %v, want enqueueErr", err)
	}

	lastLog, ok := logger.Last()
	if !ok {
		t.Fatal("expected log call")
	}
	if lastLog.level != loglevel.Error || lastLog.msg != MsgTaskEnqueueFailed {
		t.Fatalf("last log = %+v", lastLog)
	}
	if lastLog.fields.Queue != "high" {
		t.Fatalf("queue = %q, want high", lastLog.fields.Queue)
	}

	lastMetric, ok := metrics.Last()
	if !ok {
		t.Fatal("expected metric call")
	}
	if !errors.Is(lastMetric.err, enqueueErr) {
		t.Fatalf("metric err = %v, want enqueueErr", lastMetric.err)
	}
}

func TestClientEnqueueSerializesPayload(t *testing.T) {
	stub := &stubEnqueuer{
		info: &asynq.TaskInfo{
			ID:    "task-2",
			Queue: "default",
		},
	}

	client, err := newClientWithEnqueuer(stub, newClientConfig(
		WithClientSerializer(JSONSerializer{}),
	))
	if err != nil {
		t.Fatalf("newClientWithEnqueuer returned error: %v", err)
	}

	_, err = client.Enqueue(context.Background(), "mail:send", testPayload{UserID: 42, Email: "b@example.com"})
	if err != nil {
		t.Fatalf("Enqueue returned error: %v", err)
	}

	if stub.task == nil {
		t.Fatal("enqueue task should not be nil")
	}
	var got testPayload
	if err := UnmarshalTaskPayloadJSON(stub.task, &got); err != nil {
		t.Fatalf("payload unmarshal error: %v", err)
	}
	if got.UserID != 42 || got.Email != "b@example.com" {
		t.Fatalf("decoded payload = %+v", got)
	}
}

func TestClientEnqueueTaskWrapsTraceAndTaskRefIntoEnvelope(t *testing.T) {
	stub := &stubEnqueuer{
		info: &asynq.TaskInfo{
			ID:    "task-envelope",
			Queue: "critical",
		},
	}
	testTracer := installAsynqxTestTelemetry(t)
	ctx, span := testTracer.Start(context.Background(), "http.request")
	defer span.End()
	ctx = WithTaskRef(ctx, TaskRef{BizID: "biz-envelope"})

	client, err := newClientWithEnqueuer(stub, newClientConfig())
	if err != nil {
		t.Fatalf("newClientWithEnqueuer returned error: %v", err)
	}

	if _, err := client.EnqueueTask(ctx, asynq.NewTask("mail:send", []byte(`{"id":1}`))); err != nil {
		t.Fatalf("EnqueueTask returned error: %v", err)
	}

	if stub.task == nil {
		t.Fatal("enqueue task should not be nil")
	}

	body, meta, enveloped, err := unwrapTaskPayload(stub.task.Payload())
	if err != nil {
		t.Fatalf("unwrapTaskPayload returned error: %v", err)
	}
	if !enveloped {
		t.Fatal("expected payload to be enveloped")
	}
	if string(body) != `{"id":1}` {
		t.Fatalf("body = %s, want original payload", string(body))
	}
	if meta.TaskRef == nil || meta.TaskRef.BizID != "biz-envelope" {
		t.Fatalf("task ref = %+v, want biz-envelope", meta.TaskRef)
	}
	if len(meta.Propagation) == 0 {
		t.Fatal("expected propagation metadata to be present")
	}

	restoredCtx := restoreEnvelopeContext(context.Background(), meta)
	if restoredTraceID := oteltrace.SpanContextFromContext(restoredCtx).TraceID().String(); restoredTraceID != span.SpanContext().TraceID().String() {
		t.Fatalf("restored trace id = %s, want %s", restoredTraceID, span.SpanContext().TraceID().String())
	}
	if ref, ok := TaskRefFromContext(restoredCtx); !ok || ref.BizID != "biz-envelope" {
		t.Fatalf("restored task ref = %+v, %v", ref, ok)
	}
}

func TestClientEnqueueTaskEmitEnqueuedHook(t *testing.T) {
	stub := &stubEnqueuer{
		info: &asynq.TaskInfo{
			ID:    "task-100",
			Queue: "critical",
		},
	}
	hook := &taskLifecycleHookRecorder{}
	client, err := newClientWithEnqueuer(stub, newClientConfig(
		WithClientLifecycleHooks(hook),
	))
	if err != nil {
		t.Fatalf("newClientWithEnqueuer returned error: %v", err)
	}

	ctx := WithTaskRef(context.Background(), TaskRef{BizID: "biz-100"})
	_, err = client.EnqueueTask(ctx, asynq.NewTask("mail:send", []byte(`{"id":1}`)))
	if err != nil {
		t.Fatalf("EnqueueTask returned error: %v", err)
	}

	if hook.EnqueuedCount() != 1 {
		t.Fatalf("enqueued count = %d, want 1", hook.EnqueuedCount())
	}
	last, ok := hook.LastEnqueued()
	if !ok {
		t.Fatal("expect enqueued hook call")
	}
	if last.TaskRef == nil || last.TaskRef.BizID != "biz-100" || last.TaskID != "task-100" || last.TaskType != "mail:send" || last.Queue != "critical" {
		t.Fatalf("last enqueued = %+v", last)
	}
}

func TestClientEnqueueTaskEmitEnqueuedHookWithoutTaskRef(t *testing.T) {
	stub := &stubEnqueuer{
		info: &asynq.TaskInfo{
			ID:    "task-100",
			Queue: "critical",
		},
	}
	hook := &taskLifecycleHookRecorder{}
	client, err := newClientWithEnqueuer(stub, newClientConfig(
		WithClientLifecycleHooks(hook),
	))
	if err != nil {
		t.Fatalf("newClientWithEnqueuer returned error: %v", err)
	}
	client.caller = "svc/client_test.go:1"

	_, err = client.EnqueueTask(context.Background(), asynq.NewTask("mail:send", []byte(`{"id":1}`)))
	if err != nil {
		t.Fatalf("EnqueueTask returned error: %v", err)
	}
	if hook.EnqueuedCount() != 1 {
		t.Fatalf("enqueued count = %d, want 1", hook.EnqueuedCount())
	}
	last, ok := hook.LastEnqueued()
	if !ok {
		t.Fatal("expect enqueued hook call")
	}
	if last.TaskRef != nil {
		t.Fatalf("task ref = %+v, want nil", last.TaskRef)
	}
}

func TestClientEnqueueTaskHookErrorShouldNotFailEnqueue(t *testing.T) {
	stub := &stubEnqueuer{
		info: &asynq.TaskInfo{
			ID:    "task-200",
			Queue: "critical",
		},
	}
	hook := &taskLifecycleHookRecorder{}
	hook.enqueuedErr.Store(errors.New("db down"))
	logger := &recordLogger{}

	client, err := newClientWithEnqueuer(stub, newClientConfig(
		WithClientLifecycleHooks(hook),
		WithClientLogger(logger),
	))
	if err != nil {
		t.Fatalf("newClientWithEnqueuer returned error: %v", err)
	}

	ctx := WithTaskRef(context.Background(), TaskRef{BizID: "biz-200"})
	_, err = client.EnqueueTask(ctx, asynq.NewTask("mail:send", []byte(`{"id":1}`)))
	if err != nil {
		t.Fatalf("EnqueueTask returned error: %v", err)
	}

	lastLog, ok := logger.Last()
	if !ok {
		t.Fatal("expected log call")
	}
	if lastLog.msg != MsgTaskLifecycleHookFail {
		t.Fatalf("last log = %+v, want lifecycle hook fail", lastLog)
	}
}

func TestClientEnqueueTaskLoggerCallerEnabled(t *testing.T) {
	stub := &stubEnqueuer{
		info: &asynq.TaskInfo{
			ID:    "task-caller",
			Queue: "critical",
		},
	}
	logger := &recordLogger{}

	client, err := newClientWithEnqueuer(stub, newClientConfig(
		WithClientLogger(logger),
		WithClientLoggerCaller(true),
	))
	if err != nil {
		t.Fatalf("newClientWithEnqueuer returned error: %v", err)
	}

	_, err = client.EnqueueTask(context.Background(), asynq.NewTask("mail:send", []byte(`{"id":1}`)))
	if err != nil {
		t.Fatalf("EnqueueTask returned error: %v", err)
	}

	lastLog, ok := logger.Last()
	if !ok {
		t.Fatal("expected log call")
	}
	if lastLog.fields.Caller != client.caller {
		t.Fatalf("caller = %q, want %q", lastLog.fields.Caller, client.caller)
	}
}
