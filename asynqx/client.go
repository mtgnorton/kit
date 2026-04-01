package asynqx

import (
	"context"
	"strings"
	"time"

	"github.com/hibiken/asynq"
	"gitlab.fx696.com/trade/kit/loglevel"
)

// ClientConfig 存储生产者配置，请通过 ClientOption 自定义。
type ClientConfig struct {
	redisConnOpt       asynq.RedisConnOpt
	logger             ContextLogger
	loggerCaller       bool
	metrics            MetricsFunc
	serializer         Serializer
	taskStateStore     TaskStateStore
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

// WithClientTaskStateStore 设置任务状态持久化实现（可选）。
func WithClientTaskStateStore(store TaskStateStore) ClientOption {
	return func(cfg *ClientConfig) {
		cfg.taskStateStore = store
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
	client         clientEnqueuer
	logger         ContextLogger
	metrics        MetricsFunc
	serializer     Serializer
	taskStateStore TaskStateStore
	defaultTaskOpt []asynq.Option
	loggerCaller   bool
	caller         string
	now            func() time.Time
	taskRefFromCtx func(context.Context) (TaskRef, bool)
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
		client:         c,
		logger:         normalizeLogger(cfg.logger),
		metrics:        cfg.metrics,
		serializer:     normalizeSerializer(cfg.serializer),
		taskStateStore: cfg.taskStateStore,
		defaultTaskOpt: cloneOptions(cfg.defaultTaskOptions),
		loggerCaller:   cfg.loggerCaller,
		caller:         captureCallerIfEnabled(cfg.loggerCaller),
		now:            time.Now,
		taskRefFromCtx: TaskRefFromContext,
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
		c.logger.Log(ctx, loglevel.Error, MsgTaskEnqueueFailed, withRuntimeFields(ctx, fields, c.caller, c.loggerCaller))
	} else {
		c.logger.Log(ctx, loglevel.Debug, MsgTaskEnqueued, withRuntimeFields(ctx, fields, c.caller, c.loggerCaller))
		c.syncQueuedState(ctx, task, info, fields.Queue)
	}
	callMetrics(c.metrics, ctx, OperationEnqueue, task.Type(), fields.Queue, duration, err)
	return info, err
}

// DecodePayload 反序列化任务 payload 到 dst
func (c *Client) DecodePayload(task *asynq.Task, dst any) error {
	return UnmarshalTaskPayload(task, dst, c.serializer)
}

func (c *Client) syncQueuedState(ctx context.Context, task *asynq.Task, info *asynq.TaskInfo, queue string) {
	if c.taskStateStore == nil || task == nil || info == nil {
		return
	}
	taskID := strings.TrimSpace(info.ID)
	if taskID == "" {
		return
	}

	ref, ok := c.taskRefFromCtx(ctx)
	if !ok {
		return
	}

	input := MarkQueuedInput{
		Ref:      ref,
		TaskID:   taskID,
		TaskType: task.Type(),
		Queue:    normalizeQueueLabel(queue),
		QueuedAt: c.now(),
	}
	if err := c.taskStateStore.MarkQueued(ctx, input); err != nil {
		c.logger.Log(ctx, loglevel.Error, MsgTaskStateSyncFail, withRuntimeFields(ctx, LogFields{
			Component: componentClient,
			Operation: "mark_queued",
			TaskType:  task.Type(),
			Queue:     normalizeQueueLabel(queue),
			TaskID:    taskID,
			State:     string(TaskStateQueued),
			Error:     err.Error(),
		}, c.caller, c.loggerCaller))
		return
	}

	c.logger.Log(ctx, loglevel.Debug, MsgTaskStateSyncOK, withRuntimeFields(ctx, LogFields{
		Component: componentClient,
		Operation: "mark_queued",
		TaskType:  task.Type(),
		Queue:     normalizeQueueLabel(queue),
		TaskID:    taskID,
		State:     string(TaskStateQueued),
	}, c.caller, c.loggerCaller))
}
