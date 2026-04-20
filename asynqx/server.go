package asynqx

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/hibiken/asynq"
	"gitlab.fx696.com/trade/kit/lifecycle"
	"gitlab.fx696.com/trade/kit/loglevel"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// ServerConfig 存储 asynq worker 配置，请通过 ServerOption 自定义。
type ServerConfig struct {
	name               string
	redisConnOpt       asynq.RedisConnOpt
	config             asynq.Config
	handler            asynq.Handler
	logger             ContextLogger
	loggerCaller       bool
	metrics            MetricsFunc
	taskLifecycleHooks []TaskLifecycleHook
}

// ServerOption 配置一个 asynqx.Server 实例。
type ServerOption func(*ServerConfig)

func newServerConfig(opts ...ServerOption) *ServerConfig {
	cfg := &ServerConfig{
		name: defaultServerName,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(cfg)
		}
	}
	return cfg
}

// WithServerName 设置 worker 名称。
func WithServerName(name string) ServerOption {
	return func(cfg *ServerConfig) {
		cfg.name = strings.TrimSpace(name)
	}
}

// WithServerRedisConnOpt 设置 asynq Redis 连接参数。
func WithServerRedisConnOpt(opt asynq.RedisConnOpt) ServerOption {
	return func(cfg *ServerConfig) {
		cfg.redisConnOpt = opt
	}
}

// WithServerConfig 设置 asynq.Server 配置。
func WithServerConfig(c asynq.Config) ServerOption {
	return func(cfg *ServerConfig) {
		cfg.config = c
	}
}

// WithServerHandler 设置任务处理器。
func WithServerHandler(handler asynq.Handler) ServerOption {
	return func(cfg *ServerConfig) {
		cfg.handler = handler
	}
}

// WithServerLogger 设置日志实现。
func WithServerLogger(logger ContextLogger) ServerOption {
	return func(cfg *ServerConfig) {
		cfg.logger = logger
	}
}

// WithServerLoggerCaller 设置服务端日志是否附带 caller。
func WithServerLoggerCaller(enable bool) ServerOption {
	return func(cfg *ServerConfig) {
		cfg.loggerCaller = enable
	}
}

// WithServerMetrics 设置指标回调。
func WithServerMetrics(metrics MetricsFunc) ServerOption {
	return func(cfg *ServerConfig) {
		cfg.metrics = metrics
	}
}

// WithServerLifecycleHooks 设置服务端生命周期 hook（可选）。
func WithServerLifecycleHooks(hooks ...TaskLifecycleHook) ServerOption {
	return func(cfg *ServerConfig) {
		cfg.taskLifecycleHooks = normalizeTaskLifecycleHooks(hooks)
	}
}

type serverRunner interface {
	Start(handler asynq.Handler) error
	Shutdown()
}

// Server 封装 asynq.Server，满足 lifecycle.Runnable/Cleaner
type Server struct {
	name               string
	server             serverRunner
	logger             ContextLogger
	metrics            MetricsFunc
	handler            asynq.Handler
	taskLifecycleHooks []TaskLifecycleHook
	loggerCaller       bool
	caller             string

	shutdownOnce sync.Once
	stopCh       chan struct{}

	now              func() time.Time
	taskIDFromCtx    func(context.Context) string
	retryMetaFromCtx func(context.Context) (int, int)
	tracer           trace.Tracer
}

var (
	_ lifecycle.Runnable = (*Server)(nil)
	_ lifecycle.Cleaner  = (*Server)(nil)
)

// NewServer 创建 worker 生命周期组件
func NewServer(opts ...ServerOption) (*Server, error) {
	cfg := newServerConfig(opts...)
	if cfg.redisConnOpt == nil {
		return nil, ErrNilRedisConnOpt
	}
	if cfg.handler == nil {
		return nil, ErrNilHandler
	}

	logger := normalizeLogger(cfg.logger)
	serverCfg := cfg.config
	if serverCfg.Logger == nil {
		serverCfg.Logger = newAsynqLoggerAdapter(logger, componentServer, cfg.loggerCaller)
	}

	runner := asynq.NewServer(cfg.redisConnOpt, serverCfg)
	server := newServerWithRunner(cfg.name, runner, cfg.handler, logger, cfg.metrics, cfg.taskLifecycleHooks)
	server.loggerCaller = cfg.loggerCaller
	server.caller = captureCallerIfEnabled(cfg.loggerCaller)
	return server, nil
}

func newServerWithRunner(name string, runner serverRunner, handler asynq.Handler, logger ContextLogger, metrics MetricsFunc, taskLifecycleHooks []TaskLifecycleHook) *Server {
	if strings.TrimSpace(name) == "" {
		name = defaultServerName
	}
	return &Server{
		name:               name,
		server:             runner,
		logger:             normalizeLogger(logger),
		metrics:            metrics,
		handler:            handler,
		stopCh:             make(chan struct{}),
		taskLifecycleHooks: normalizeTaskLifecycleHooks(taskLifecycleHooks),
		now:                time.Now,
		taskIDFromCtx:      taskIDFromContext,
		retryMetaFromCtx:   retryMetaFromContext,
		tracer:             otel.Tracer("gitlab.fx696.com/trade/kit/asynqx"),
	}
}

// Name 返回 lifecycle 组件名
func (s *Server) Name() string {
	return s.name
}

// Raw 返回底层 asynq.Server（非 *asynq.Server 时返回 nil）
func (s *Server) Raw() *asynq.Server {
	raw, _ := s.server.(*asynq.Server)
	return raw
}

// Run 启动 worker 并阻塞到 ctx 结束
func (s *Server) Run(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}

	if err := s.server.Start(s.wrapHandler(s.handler)); err != nil {
		s.logger.Log(ctx, loglevel.Error, MsgServerStartFailed, withRuntimeFields(ctx, LogFields{
			Component: componentServer,
			Operation: "start",
			Error:     err.Error(),
		}, s.caller, s.loggerCaller))
		return err
	}

	s.logger.Log(ctx, loglevel.Info, MsgServerStarted, withRuntimeFields(ctx, LogFields{
		Component: componentServer,
		Operation: "start",
	}, s.caller, s.loggerCaller))

	select {
	case <-ctx.Done():
	case <-s.stopCh:
	}
	s.shutdown()

	s.logger.Log(ctx, loglevel.Info, MsgServerStopped, withRuntimeFields(ctx, LogFields{
		Component: componentServer,
		Operation: "stop",
	}, s.caller, s.loggerCaller))
	return nil
}

// Cleanup 满足 lifecycle.Cleaner，触发优雅关闭
func (s *Server) Cleanup(ctx context.Context) error {
	s.shutdown()
	return nil
}

// Shutdown 主动触发关闭
func (s *Server) Shutdown() {
	s.shutdown()
}

func (s *Server) shutdown() {
	s.shutdownOnce.Do(func() {
		close(s.stopCh)
		s.server.Shutdown()
	})
}

func (s *Server) wrapHandler(next asynq.Handler) asynq.Handler {
	return asynq.HandlerFunc(func(ctx context.Context, task *asynq.Task) error {
		processCtx, err := s.buildProcessContext(ctx, task)
		if err != nil {
			return fmt.Errorf("%w: %v", asynq.SkipRetry, err)
		}

		queue := queueFromContext(processCtx)
		processCtx, span := s.tracer.Start(
			processCtx,
			"asynqx.process",
			trace.WithSpanKind(trace.SpanKindConsumer),
			trace.WithAttributes(
				attribute.String("messaging.system", "asynq"),
				attribute.String("messaging.destination", queue),
				attribute.String("messaging.operation", "process"),
				attribute.String("messaging.message.type", task.Type()),
			),
		)
		defer span.End()

		taskID := s.taskIDFromCtx(processCtx)
		retried, maxRetry := s.retryMetaFromCtx(processCtx)
		if taskID != "" {
			span.SetAttributes(attribute.String("messaging.message.id", taskID))
		}
		if retried == 0 {
			s.emitStartedHooks(processCtx, task, taskID)
		}

		startAt := time.Now()
		err = next.ProcessTask(processCtx, task)
		duration := time.Since(startAt)

		fields := LogFields{
			Component:   componentServer,
			Operation:   OperationProcess,
			TaskType:    task.Type(),
			Queue:       queue,
			TaskID:      taskID,
			Duration:    duration.Milliseconds(),
			PayloadSize: len(task.Payload()),
			RetryCount:  retried,
			MaxRetry:    maxRetry,
		}

		if err != nil {
			fields.Error = err.Error()
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			s.logger.Log(processCtx, loglevel.Error, MsgTaskProcessFailed, withRuntimeFields(processCtx, fields, s.caller, s.loggerCaller))
		} else {
			span.SetStatus(codes.Ok, "")
			s.logger.Log(processCtx, loglevel.Debug, MsgTaskProcessed, withRuntimeFields(processCtx, fields, s.caller, s.loggerCaller))
		}

		s.emitFinalHooks(processCtx, task, taskID, retried, maxRetry, err)
		callMetrics(s.metrics, processCtx, OperationProcess, task.Type(), fields.Queue, duration, err)
		return err
	})
}

func (s *Server) buildProcessContext(ctx context.Context, task *asynq.Task) (context.Context, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if task == nil {
		return nil, ErrNilTask
	}

	_, meta, _, err := unwrapTaskPayload(task.Payload())
	if err != nil {
		return nil, err
	}
	return restoreEnvelopeContext(ctx, meta), nil
}

func (s *Server) emitStartedHooks(ctx context.Context, task *asynq.Task, taskID string) {
	if len(s.taskLifecycleHooks) == 0 || task == nil {
		return
	}
	event := TaskStartedEvent{
		TaskID:    strings.TrimSpace(taskID),
		TaskType:  task.Type(),
		Queue:     queueFromContext(ctx),
		StartedAt: s.now(),
		TaskRef:   taskRefPointerFromContext(ctx, TaskRefFromContext),
	}
	for _, hook := range s.taskLifecycleHooks {
		err := hook.OnStarted(ctx, event)
		logTaskLifecycleHookResult(ctx, s.logger, s.caller, s.loggerCaller, LogFields{
			Component: componentServer,
			Operation: "hook_started",
			TaskType:  event.TaskType,
			Queue:     event.Queue,
			TaskID:    event.TaskID,
			State:     string(TaskLifecycleStarted),
		}, hook, err)
	}
}

func (s *Server) emitFinalHooks(ctx context.Context, task *asynq.Task, taskID string, retried, maxRetry int, processErr error) {
	if len(s.taskLifecycleHooks) == 0 || task == nil {
		return
	}
	taskID = strings.TrimSpace(taskID)
	queue := queueFromContext(ctx)
	taskRef := taskRefPointerFromContext(ctx, TaskRefFromContext)
	if processErr == nil {
		event := TaskSucceededEvent{
			TaskID:     taskID,
			TaskType:   task.Type(),
			Queue:      queue,
			FinishedAt: s.now(),
			RetryCount: retried,
			MaxRetry:   maxRetry,
			TaskRef:    taskRef,
		}
		for _, hook := range s.taskLifecycleHooks {
			err := hook.OnSucceeded(ctx, event)
			logTaskLifecycleHookResult(ctx, s.logger, s.caller, s.loggerCaller, LogFields{
				Component: componentServer,
				Operation: "hook_succeeded",
				TaskType:  event.TaskType,
				Queue:     event.Queue,
				TaskID:    taskID,
				State:     string(TaskLifecycleSucceeded),
			}, hook, err)
		}
		return
	}

	if !isFinalFailure(processErr, retried, maxRetry) {
		return
	}

	event := TaskFailedEvent{
		TaskID:     taskID,
		TaskType:   task.Type(),
		Queue:      queue,
		FinishedAt: s.now(),
		RetryCount: retried,
		MaxRetry:   maxRetry,
		TaskRef:    taskRef,
		Err:        processErr,
	}
	for _, hook := range s.taskLifecycleHooks {
		err := hook.OnFailed(ctx, event)
		logTaskLifecycleHookResult(ctx, s.logger, s.caller, s.loggerCaller, LogFields{
			Component: componentServer,
			Operation: "hook_failed",
			TaskType:  event.TaskType,
			Queue:     event.Queue,
			TaskID:    taskID,
			State:     string(TaskLifecycleFailed),
		}, hook, err)
	}
}

func isFinalFailure(err error, retried int, maxRetry int) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, asynq.SkipRetry) || errors.Is(err, asynq.RevokeTask) {
		return true
	}
	return retried >= maxRetry
}
