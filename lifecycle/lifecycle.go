// Package lifecycle 提供后台任务生命周期管理。
//
// 它负责统一注册、启动和关闭 Runnable：
// 1. Start 启动所有已注册任务
// 2. 监听 SIGINT/SIGTERM（可配置）或任务错误触发关闭
// 3. 触发 cancel 后按逆序执行 Cleanup（若实现了 Cleaner）
// 4. 在超时时间内等待任务退出
package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

const (
	defaultShutdownTimeout = 30 * time.Second
)

var (
	// ErrAlreadyStarted 表示 Manager 已经处于运行状态。
	ErrAlreadyStarted = errors.New("lifecycle: manager already started")
	// ErrShutdownTimeout 表示关闭等待超时。
	ErrShutdownTimeout = errors.New("lifecycle: shutdown timeout")
)

// LogLevel 定义日志级别。
type LogLevel string

const (
	LevelInfo  LogLevel = "info"
	LevelWarn  LogLevel = "warn"
	LevelError LogLevel = "error"
)

// Logger 是 lifecycle 需要的最小日志接口。
// 未注入时默认使用 NoopLogger。
type Logger interface {
	Log(ctx context.Context, level LogLevel, msg string)
}

// NoopLogger 默认空日志实现。
type NoopLogger struct{}

func (NoopLogger) Log(ctx context.Context, level LogLevel, msg string) {
}

// Runnable 表示一个可由 Manager 托管的后台任务。
type Runnable interface {
	Name() string
	Run(ctx context.Context) error
}

// Cleaner 是可选清理接口。
// Manager 关闭时会按注册逆序调用 Cleanup。
type Cleaner interface {
	Cleanup(ctx context.Context) error
}

// Options 定义 Manager 配置。
type Options struct {
	signals         []os.Signal
	shutdownTimeout time.Duration
	logger          Logger
}

// Option 用于配置 Manager。
type Option func(*Options)

// DefaultOptions 返回默认配置。
func DefaultOptions() *Options {
	return &Options{
		signals:         []os.Signal{syscall.SIGTERM, syscall.SIGINT},
		shutdownTimeout: defaultShutdownTimeout,
		logger:          NoopLogger{},
	}
}

// WithSignals 覆盖默认监听信号（默认 SIGTERM/SIGINT）。
func WithSignals(sigs ...os.Signal) Option {
	return func(o *Options) {
		if len(sigs) == 0 {
			return
		}
		copied := make([]os.Signal, len(sigs))
		copy(copied, sigs)
		o.signals = copied
	}
}

// WithShutdownTimeout 设置关闭等待超时。
func WithShutdownTimeout(d time.Duration) Option {
	return func(o *Options) {
		if d > 0 {
			o.shutdownTimeout = d
		}
	}
}

// WithLogger 设置日志实现。
func WithLogger(l Logger) Option {
	return func(o *Options) {
		if l != nil {
			o.logger = l
		}
	}
}

// Manager 协程生命周期管理器。
// 它是并发安全的。
type Manager struct {
	opts *Options

	mu        sync.Mutex
	runnables []Runnable
	started   bool
	cancel    context.CancelFunc
}

// NewManager 创建新的生命周期管理器。
func NewManager(opts ...Option) *Manager {
	options := DefaultOptions()
	for _, opt := range opts {
		if opt != nil {
			opt(options)
		}
	}
	return &Manager{
		opts:      options,
		runnables: make([]Runnable, 0),
	}
}

// Register 注册一个任务。
func (m *Manager) Register(r Runnable) {
	if r == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.runnables = append(m.runnables, r)
}

// RegisterMultiple 批量注册任务。
func (m *Manager) RegisterMultiple(rs ...Runnable) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range rs {
		if r != nil {
			m.runnables = append(m.runnables, r)
		}
	}
}

// Start 启动所有已注册任务，并阻塞直到关闭完成。
// 返回值语义：
// 1. 返回 nil: 正常关闭且无任务错误
// 2. 返回任务错误: 至少一个任务异常退出
// 3. 包含 ErrShutdownTimeout: 清理或等待退出超时
func (m *Manager) Start(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}

	m.mu.Lock()
	if m.started {
		m.mu.Unlock()
		return ErrAlreadyStarted
	}
	m.started = true

	runnables := make([]Runnable, len(m.runnables))
	copy(runnables, m.runnables)

	baseCtx, cancel := context.WithCancel(ctx)
	m.cancel = cancel

	opts := *m.opts
	m.mu.Unlock()

	defer func() {
		cancel()
		m.mu.Lock()
		m.cancel = nil
		m.started = false
		m.mu.Unlock()
	}()

	runCtx, stopSignal := signal.NotifyContext(baseCtx, opts.signals...)
	defer stopSignal()

	logger := opts.logger
	logf(logger, runCtx, LevelInfo, "[lifecycle] all %d runnables starting", len(runnables))

	var wg sync.WaitGroup
	var (
		errMu     sync.Mutex
		runErrs   []error
		shutOnce  sync.Once
		shutdownC = make(chan struct{})
	)

	for _, r := range runnables {
		wg.Add(1)
		go func() {
			defer wg.Done()

			logf(logger, runCtx, LevelInfo, "[lifecycle] starting runnable: %s", r.Name())
			err := r.Run(runCtx)
			if err == nil || errors.Is(err, context.Canceled) {
				logf(logger, runCtx, LevelInfo, "[lifecycle] runnable stopped: %s", r.Name())
				return
			}

			wrapped := fmt.Errorf("runnable %q failed: %w", r.Name(), err)
			logf(logger, runCtx, LevelError, "[lifecycle] %v", wrapped)

			errMu.Lock()
			runErrs = append(runErrs, wrapped)
			errMu.Unlock()

			// 第一个错误触发关闭
			shutOnce.Do(func() { close(shutdownC) })
		}()
	}

	logf(logger, runCtx, LevelInfo, "[lifecycle] all %d runnables started, waiting for shutdown signal", len(runnables))

	select {
	case <-runCtx.Done():
		logf(logger, runCtx, LevelInfo, "[lifecycle] shutdown signal received")
	case <-shutdownC:
		logf(logger, runCtx, LevelError, "[lifecycle] critical error received, initiating shutdown")
		cancel()
	}

	deadline := time.Now().Add(opts.shutdownTimeout)
	cleanupCtx, cleanupCancel := context.WithDeadline(context.Background(), deadline)
	defer cleanupCancel()
	cleanupErr := m.runCleanups(cleanupCtx, logger, runnables)
	errMu.Lock()
	runErrJoined := errors.Join(runErrs...)
	errMu.Unlock()

	var retErr error
	retErr = errors.Join(runErrJoined, cleanupErr)
	if errors.Is(cleanupErr, context.DeadlineExceeded) {
		retErr = errors.Join(retErr, ErrShutdownTimeout)
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	waitTimeout := time.Until(deadline)
	if waitTimeout < 0 {
		waitTimeout = 0
	}

	timer := time.NewTimer(waitTimeout)
	defer timer.Stop()

	select {
	case <-done:
		logf(logger, runCtx, LevelInfo, "[lifecycle] all runnables stopped")
	case <-timer.C:
		logf(logger, runCtx, LevelWarn, "[lifecycle] shutdown timeout after %v", opts.shutdownTimeout)
		retErr = errors.Join(retErr, ErrShutdownTimeout)
	}

	return retErr
}

// Shutdown 主动触发关闭。
// 若 Manager 未运行，则为空操作。
func (m *Manager) Shutdown() {
	m.mu.Lock()
	cancel := m.cancel
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}
}

func (m *Manager) runCleanups(ctx context.Context, logger Logger, runnables []Runnable) error {
	var errs []error

	for i := len(runnables) - 1; i >= 0; i-- {
		r := runnables[i]
		c, ok := r.(Cleaner)
		if !ok {
			continue
		}

		logf(logger, ctx, LevelInfo, "[lifecycle] cleanup runnable: %s", r.Name())
		if err := c.Cleanup(ctx); err != nil {
			wrapped := fmt.Errorf("cleanup runnable %q failed: %w", r.Name(), err)
			logf(logger, ctx, LevelError, "[lifecycle] %v", wrapped)
			errs = append(errs, wrapped)
		}
	}

	return errors.Join(errs...)
}

func logf(logger Logger, ctx context.Context, level LogLevel, format string, args ...any) {
	if len(args) == 0 {
		logger.Log(ctx, level, format)
		return
	}
	logger.Log(ctx, level, fmt.Sprintf(format, args...))
}
