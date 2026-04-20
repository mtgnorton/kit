package asynqx

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hibiken/asynq"
	"gitlab.fx696.com/trade/kit/loglevel"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// ClientConfig 存储生产者配置，请通过 ClientOption 自定义。
type ClientConfig struct {
	redisConnOpt       asynq.RedisConnOpt
	logger             ContextLogger
	loggerCaller       bool
	metrics            MetricsFunc
	serializer         Serializer
	taskLifecycleHooks []TaskLifecycleHook
	defaultTaskOptions []asynq.Option
}

// ClientOption 配置一个 asynqx.Client 实例。
type ClientOption func(*ClientConfig)

func newClientConfig(opts ...ClientOption) *ClientConfig {
	cfg := &ClientConfig{}
	for _, opt := range opts {
		if opt != nil {
			opt(cfg)
		}
	}
	return cfg
}

// WithClientRedisConnOpt 设置 asynq Redis 连接参数。
func WithClientRedisConnOpt(opt asynq.RedisConnOpt) ClientOption {
	return func(cfg *ClientConfig) {
		cfg.redisConnOpt = opt
	}
}

// WithClientLogger 设置日志实现。
func WithClientLogger(logger ContextLogger) ClientOption {
	return func(cfg *ClientConfig) {
		cfg.logger = logger
	}
}

// WithClientLoggerCaller 设置客户端日志是否附带 caller。
func WithClientLoggerCaller(enable bool) ClientOption {
	return func(cfg *ClientConfig) {
		cfg.loggerCaller = enable
	}
}

// WithClientMetrics 设置指标回调。
func WithClientMetrics(metrics MetricsFunc) ClientOption {
	return func(cfg *ClientConfig) {
		cfg.metrics = metrics
	}
}

// WithClientSerializer 设置任务序列化实现。
func WithClientSerializer(serializer Serializer) ClientOption {
	return func(cfg *ClientConfig) {
		cfg.serializer = serializer
	}
}

// WithClientLifecycleHooks 设置客户端生命周期 hook（可选）。
func WithClientLifecycleHooks(hooks ...TaskLifecycleHook) ClientOption {
	return func(cfg *ClientConfig) {
		cfg.taskLifecycleHooks = normalizeTaskLifecycleHooks(hooks)
	}
}

// WithClientDefaultTaskOptions 设置默认任务选项（如 Queue、MaxRetry）。
func WithClientDefaultTaskOptions(opts ...asynq.Option) ClientOption {
	return func(cfg *ClientConfig) {
		cfg.defaultTaskOptions = cloneOptions(opts)
	}
}

type clientEnqueuer interface {
	Enqueue(task *asynq.Task, opts ...asynq.Option) (*asynq.TaskInfo, error)
	Close() error
}

// Client 封装 asynq.Client，提供统一日志、指标与序列化能力
type Client struct {
	client             clientEnqueuer
	logger             ContextLogger
	metrics            MetricsFunc
	serializer         Serializer
	taskLifecycleHooks []TaskLifecycleHook
	defaultTaskOpt     []asynq.Option
	loggerCaller       bool
	caller             string
	now                func() time.Time
	taskRefFromCtx     func(context.Context) (TaskRef, bool)
	tracer             trace.Tracer
}

// NewClient 创建生产者
func NewClient(opts ...ClientOption) (*Client, error) {
	cfg := newClientConfig(opts...)
	if cfg.redisConnOpt == nil {
		return nil, ErrNilRedisConnOpt
	}

	c := asynq.NewClient(cfg.redisConnOpt)
	return newClientWithEnqueuer(c, cfg)
}

func newClientWithEnqueuer(c clientEnqueuer, cfg *ClientConfig) (*Client, error) {
	if c == nil {
		return nil, ErrNilClient
	}
	if cfg == nil {
		cfg = &ClientConfig{}
	}

	return &Client{
		client:             c,
		logger:             normalizeLogger(cfg.logger),
		metrics:            cfg.metrics,
		serializer:         normalizeSerializer(cfg.serializer),
		taskLifecycleHooks: normalizeTaskLifecycleHooks(cfg.taskLifecycleHooks),
		defaultTaskOpt:     cloneOptions(cfg.defaultTaskOptions),
		loggerCaller:       cfg.loggerCaller,
		caller:             captureCallerIfEnabled(cfg.loggerCaller),
		now:                time.Now,
		taskRefFromCtx:     TaskRefFromContext,
		tracer:             otel.Tracer("gitlab.fx696.com/trade/kit/asynqx"),
	}, nil
}

// Raw 返回底层 asynq.Client（非 asynq.Client 时返回 nil）
func (c *Client) Raw() *asynq.Client {
	inner, _ := c.client.(*asynq.Client)
	return inner
}

// Close 关闭客户端连接
func (c *Client) Close() error {
	return c.client.Close()
}

// Enqueue 序列化 payload 后入队
func (c *Client) Enqueue(ctx context.Context, taskType string, payload any, opts ...asynq.Option) (*asynq.TaskInfo, error) {
	task, err := MarshalTask(taskType, payload, c.serializer)
	if err != nil {
		return nil, err
	}
	return c.EnqueueTask(ctx, task, opts...)
}

// EnqueueTask 入队已构造的任务
func (c *Client) EnqueueTask(ctx context.Context, task *asynq.Task, opts ...asynq.Option) (*asynq.TaskInfo, error) {
	if task == nil {
		return nil, ErrNilTask
	}
	if ctx == nil {
		ctx = context.Background()
	}

	mergedOpts := mergeOptions(c.defaultTaskOpt, opts)
	queue := queueFromOptions(mergedOpts)
	ctx, span := c.tracer.Start(
		ctx,
		"asynqx.enqueue",
		trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(
			attribute.String("messaging.system", "asynq"),
			attribute.String("messaging.destination", queue),
			attribute.String("messaging.operation", "publish"),
			attribute.String("messaging.message.type", task.Type()),
		),
	)
	defer span.End()

	task, err := c.ensureEnvelopeTask(ctx, task)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}

	startAt := time.Now()
	info, err := c.client.Enqueue(task, mergedOpts...)
	duration := time.Since(startAt)

	fields := LogFields{
		Component:   componentClient,
		Operation:   OperationEnqueue,
		TaskType:    task.Type(),
		Queue:       queue,
		Duration:    duration.Milliseconds(),
		PayloadSize: len(task.Payload()),
	}
	if info != nil {
		fields.TaskID = info.ID
		fields.Queue = normalizeQueueLabel(info.Queue)
	}

	if err != nil {
		fields.Error = err.Error()
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		c.logger.Log(ctx, loglevel.Error, MsgTaskEnqueueFailed, withRuntimeFields(ctx, fields, c.caller, c.loggerCaller))
	} else {
		if info != nil {
			span.SetAttributes(attribute.String("messaging.message.id", info.ID))
		}
		span.SetStatus(codes.Ok, "")
		c.logger.Log(ctx, loglevel.Debug, MsgTaskEnqueued, withRuntimeFields(ctx, fields, c.caller, c.loggerCaller))
		c.emitEnqueuedHooks(ctx, task, info, fields.Queue)
	}
	callMetrics(c.metrics, ctx, OperationEnqueue, task.Type(), fields.Queue, duration, err)
	return info, err
}

// DecodePayload 反序列化任务 payload 到 dst
func (c *Client) DecodePayload(task *asynq.Task, dst any) error {
	return UnmarshalTaskPayload(task, dst, c.serializer)
}

func (c *Client) ensureEnvelopeTask(ctx context.Context, task *asynq.Task) (*asynq.Task, error) {
	if task == nil {
		return nil, ErrNilTask
	}

	if _, _, enveloped, err := unwrapTaskPayload(task.Payload()); err != nil {
		return nil, err
	} else if enveloped {
		return task, nil
	}

	raw, err := wrapTaskPayload(ctx, task.Payload())
	if err != nil {
		return nil, fmt.Errorf("wrap task %q payload: %w", task.Type(), err)
	}
	return asynq.NewTask(task.Type(), raw), nil
}

func (c *Client) emitEnqueuedHooks(ctx context.Context, task *asynq.Task, info *asynq.TaskInfo, queue string) {
	if len(c.taskLifecycleHooks) == 0 || task == nil {
		return
	}
	event := TaskEnqueuedEvent{
		TaskType:   task.Type(),
		Queue:      normalizeQueueLabel(queue),
		EnqueuedAt: c.now(),
		TaskRef:    taskRefPointerFromContext(ctx, c.taskRefFromCtx),
	}
	if info != nil {
		event.TaskID = strings.TrimSpace(info.ID)
	}
	fields := LogFields{
		Component: componentClient,
		Operation: "hook_enqueued",
		TaskType:  event.TaskType,
		Queue:     event.Queue,
		TaskID:    event.TaskID,
		State:     string(TaskLifecycleEnqueued),
	}
	for _, hook := range c.taskLifecycleHooks {
		err := hook.OnEnqueued(ctx, event)
		logTaskLifecycleHookResult(ctx, c.logger, c.caller, c.loggerCaller, LogFields{
			Component: componentClient,
			Operation: fields.Operation,
			TaskType:  fields.TaskType,
			Queue:     fields.Queue,
			TaskID:    fields.TaskID,
			State:     fields.State,
		}, hook, err)
	}
}
