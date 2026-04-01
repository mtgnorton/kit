package asynqx

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/hibiken/asynq"
	"gitlab.fx696.com/trade/kit/lifecycle"
	"gitlab.fx696.com/trade/kit/loglevel"
)

// ServerConfig 存储 asynq worker 配置，请通过 ServerOption 自定义。
type ServerConfig struct {
	name           string
	redisConnOpt   asynq.RedisConnOpt
	config         asynq.Config
	handler        asynq.Handler
	logger         ContextLogger
	loggerCaller   bool
	metrics        MetricsFunc
	taskStateStore TaskStateStore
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

// WithServerTaskStateStore 设置任务状态持久化实现（可选）。
func WithServerTaskStateStore(store TaskStateStore) ServerOption {
	return func(cfg *ServerConfig) {
		cfg.taskStateStore = store
	}
}

type serverRunner interface {
	Start(handler asynq.Handler) error
	Shutdown()
}

// Server 封装 asynq.Server，满足 lifecycle.Runnable/Cleaner
type Server struct {
	name           string
	server         serverRunner
	logger         ContextLogger
	metrics        MetricsFunc
	handler        asynq.Handler
	taskStateStore TaskStateStore
	loggerCaller   bool
	caller         string

	shutdownOnce sync.Once
	stopCh       chan struct{}

	now              func() time.Time
	taskIDFromCtx    func(context.Context) string
	retryMetaFromCtx func(context.Context) (int, int)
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
	server := newServerWithRunner(cfg.name, runner, cfg.handler, logger, cfg.metrics, cfg.taskStateStore)
	server.loggerCaller = cfg.loggerCaller
	server.caller = captureCallerIfEnabled(cfg.loggerCaller)
	return server, nil
}

func newServerWithRunner(name string, runner serverRunner, handler asynq.Handler, logger ContextLogger, metrics MetricsFunc, taskStateStore TaskStateStore) *Server {
	if strings.TrimSpace(name) == "" {
		name = defaultServerName
	}
	return &Server{
		name:             name,
		server:           runner,
		logger:           normalizeLogger(logger),
		metrics:          metrics,
		handler:          handler,
		stopCh:           make(chan struct{}),
		taskStateStore:   taskStateStore,
		now:              time.Now,
		taskIDFromCtx:    taskIDFromContext,
		retryMetaFromCtx: retryMetaFromContext,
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
		taskID := s.taskIDFromCtx(ctx)
		retried, maxRetry := s.retryMetaFromCtx(ctx)
		if retried == 0 {
			s.syncRunningState(ctx, task, taskID)
		}

		startAt := time.Now()
		err := next.ProcessTask(ctx, task)
		duration := time.Since(startAt)

		fields := LogFields{
			Component:   componentServer,
			Operation:   OperationProcess,
			TaskType:    task.Type(),
			Queue:       queueFromContext(ctx),
			TaskID:      taskID,
			Duration:    duration.Milliseconds(),
			PayloadSize: len(task.Payload()),
			RetryCount:  retried,
			MaxRetry:    maxRetry,
		}

		if err != nil {
			fields.Error = err.Error()
			s.logger.Log(ctx, loglevel.Error, MsgTaskProcessFailed, withRuntimeFields(ctx, fields, s.caller, s.loggerCaller))
		} else {
			s.logger.Log(ctx, loglevel.Debug, MsgTaskProcessed, withRuntimeFields(ctx, fields, s.caller, s.loggerCaller))
		}

		s.syncFinalState(ctx, task, taskID, retried, maxRetry, err)
		callMetrics(s.metrics, ctx, OperationProcess, task.Type(), fields.Queue, duration, err)
		return err
	})
}

func (s *Server) syncRunningState(ctx context.Context, task *asynq.Task, taskID string) {
	if s.taskStateStore == nil || task == nil {
		return
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return
	}
	if err := s.taskStateStore.MarkRunning(ctx, MarkRunningInput{
		TaskID:    taskID,
		RunningAt: s.now(),
	}); err != nil {
		s.logger.Log(ctx, loglevel.Error, MsgTaskStateSyncFail, withRuntimeFields(ctx, LogFields{
			Component: componentServer,
			Operation: "mark_running",
			TaskType:  task.Type(),
			Queue:     queueFromContext(ctx),
			TaskID:    taskID,
			State:     string(TaskStateRunning),
			Error:     err.Error(),
		}, s.caller, s.loggerCaller))
		return
	}
	s.logger.Log(ctx, loglevel.Debug, MsgTaskStateSyncOK, withRuntimeFields(ctx, LogFields{
		Component: componentServer,
		Operation: "mark_running",
		TaskType:  task.Type(),
		Queue:     queueFromContext(ctx),
		TaskID:    taskID,
		State:     string(TaskStateRunning),
	}, s.caller, s.loggerCaller))
}

func (s *Server) syncFinalState(ctx context.Context, task *asynq.Task, taskID string, retried, maxRetry int, processErr error) {
	if s.taskStateStore == nil || task == nil {
		return
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return
	}

	if processErr == nil {
		if err := s.taskStateStore.MarkSuccess(ctx, MarkSuccessInput{
			TaskID:     taskID,
			FinishedAt: s.now(),
		}); err != nil {
			s.logger.Log(ctx, loglevel.Error, MsgTaskStateSyncFail, withRuntimeFields(ctx, LogFields{
				Component: componentServer,
				Operation: "mark_success",
				TaskType:  task.Type(),
				Queue:     queueFromContext(ctx),
				TaskID:    taskID,
				State:     string(TaskStateSuccess),
				Error:     err.Error(),
			}, s.caller, s.loggerCaller))
			return
		}
		s.logger.Log(ctx, loglevel.Debug, MsgTaskStateSyncOK, withRuntimeFields(ctx, LogFields{
			Component: componentServer,
			Operation: "mark_success",
			TaskType:  task.Type(),
			Queue:     queueFromContext(ctx),
			TaskID:    taskID,
			State:     string(TaskStateSuccess),
		}, s.caller, s.loggerCaller))
		return
	}

	if !isFinalFailure(processErr, retried, maxRetry) {
		return
	}

	if err := s.taskStateStore.MarkFailed(ctx, MarkFailedInput{
		TaskID:     taskID,
		LastError:  processErr.Error(),
		FinishedAt: s.now(),
	}); err != nil {
		s.logger.Log(ctx, loglevel.Error, MsgTaskStateSyncFail, withRuntimeFields(ctx, LogFields{
			Component: componentServer,
			Operation: "mark_failed",
			TaskType:  task.Type(),
			Queue:     queueFromContext(ctx),
			TaskID:    taskID,
			State:     string(TaskStateFailed),
			Error:     err.Error(),
		}, s.caller, s.loggerCaller))
		return
	}
	s.logger.Log(ctx, loglevel.Debug, MsgTaskStateSyncOK, withRuntimeFields(ctx, LogFields{
		Component: componentServer,
		Operation: "mark_failed",
		TaskType:  task.Type(),
		Queue:     queueFromContext(ctx),
		TaskID:    taskID,
		State:     string(TaskStateFailed),
	}, s.caller, s.loggerCaller))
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
