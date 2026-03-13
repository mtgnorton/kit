package asynqx

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/hibiken/asynq"
	"gitlab.fx696.com/trade/kit/lifecycle"
	"gitlab.fx696.com/trade/kit/loglevel"
)

// ServerConfig 存储 asynq worker 配置，请通过 ServerOption 自定义。
type ServerConfig struct {
	name         string
	redisConnOpt asynq.RedisConnOpt
	config       asynq.Config
	handler      asynq.Handler
	logger       ContextLogger
	metrics      MetricsFunc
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

// WithServerMetrics 设置指标回调。
func WithServerMetrics(metrics MetricsFunc) ServerOption {
	return func(cfg *ServerConfig) {
		cfg.metrics = metrics
	}
}

type serverRunner interface {
	Start(handler asynq.Handler) error
	Shutdown()
}

// Server 封装 asynq.Server，满足 lifecycle.Runnable/Cleaner
type Server struct {
	name    string
	server  serverRunner
	logger  ContextLogger
	metrics MetricsFunc
	handler asynq.Handler

	shutdownOnce sync.Once
	stopCh       chan struct{}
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
		serverCfg.Logger = newAsynqLoggerAdapter(logger, componentServer)
	}

	runner := asynq.NewServer(cfg.redisConnOpt, serverCfg)
	return newServerWithRunner(cfg.name, runner, cfg.handler, logger, cfg.metrics), nil
}

func newServerWithRunner(name string, runner serverRunner, handler asynq.Handler, logger ContextLogger, metrics MetricsFunc) *Server {
	if strings.TrimSpace(name) == "" {
		name = defaultServerName
	}
	return &Server{
		name:    name,
		server:  runner,
		logger:  normalizeLogger(logger),
		metrics: metrics,
		handler: handler,
		stopCh:  make(chan struct{}),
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
		s.logger.Log(ctx, loglevel.Error, MsgServerStartFailed, LogFields{
			Component: componentServer,
			Operation: "start",
			Error:     err.Error(),
		})
		return err
	}

	s.logger.Log(ctx, loglevel.Info, MsgServerStarted, LogFields{
		Component: componentServer,
		Operation: "start",
	})

	select {
	case <-ctx.Done():
	case <-s.stopCh:
	}
	s.shutdown()

	s.logger.Log(ctx, loglevel.Info, MsgServerStopped, LogFields{
		Component: componentServer,
		Operation: "stop",
	})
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
		startAt := time.Now()
		err := next.ProcessTask(ctx, task)
		duration := time.Since(startAt)

		retried, maxRetry := retryMetaFromContext(ctx)
		fields := LogFields{
			Component:   componentServer,
			Operation:   OperationProcess,
			TaskType:    task.Type(),
			Queue:       queueFromContext(ctx),
			TaskID:      taskIDFromContext(ctx),
			Duration:    duration.Milliseconds(),
			PayloadSize: len(task.Payload()),
			RetryCount:  retried,
			MaxRetry:    maxRetry,
		}

		if err != nil {
			fields.Error = err.Error()
			s.logger.Log(ctx, loglevel.Error, MsgTaskProcessFailed, fields)
		} else {
			s.logger.Log(ctx, loglevel.Debug, MsgTaskProcessed, fields)
		}

		callMetrics(s.metrics, ctx, OperationProcess, task.Type(), fields.Queue, duration, err)
		return err
	})
}
