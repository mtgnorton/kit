package asynqx

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/hibiken/asynq"
	"gitlab.fx696.com/trade/kit/loglevel"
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
	if err := json.Unmarshal(stub.task.Payload(), &got); err != nil {
		t.Fatalf("payload unmarshal error: %v", err)
	}
	if got.UserID != 42 || got.Email != "b@example.com" {
		t.Fatalf("decoded payload = %+v", got)
	}
}
