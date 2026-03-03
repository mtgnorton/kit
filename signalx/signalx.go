// Package signalx 提供优雅的关机编排。
//
// 它监听操作系统终止信号，然后在可配置的超时时间内，
// 按 LIFO 顺序（后添加、先关闭）运行已注册的清理钩子。
package signalx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"
)

const (
	defaultTimeout = 30 * time.Second
)

// LogFunc 是用于关闭事件的可选日志记录器。
type LogFunc func(format string, args ...any)

type hook struct {
	name string
	fn   func(ctx context.Context) error
}

// Shutdown 管理优雅关机的生命周期。
type Shutdown struct {
	signals []os.Signal
	timeout time.Duration
	hooks   []hook
	logger  LogFunc
}

type Option func(*Shutdown)

// New 使用给定的选项创建一个 Shutdown 实例。
func New(opts ...Option) *Shutdown {
	s := &Shutdown{
		signals: []os.Signal{syscall.SIGTERM, syscall.SIGINT},
		timeout: defaultTimeout,
		logger:  func(string, ...any) {},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// WithSignals 覆盖默认信号 (SIGTERM, SIGINT)。
func WithSignals(sigs ...os.Signal) Option {
	return func(s *Shutdown) {
		if len(sigs) > 0 {
			s.signals = sigs
		}
	}
}

// WithTimeout 设置所有钩子完成的最大允许时间。
// 默认值为 30 秒。
func WithTimeout(d time.Duration) Option {
	return func(s *Shutdown) {
		if d > 0 {
			s.timeout = d
		}
	}
}

// WithHook 注册一个具名的清理函数。
// 钩子按 LIFO 的顺序执行（最后添加 = 最先执行）。
func WithHook(name string, fn func(ctx context.Context) error) Option {
	return func(s *Shutdown) {
		if fn != nil {
			s.hooks = append(s.hooks, hook{name: name, fn: fn})
		}
	}
}

// WithLogger 为关闭事件设置日志记录器。
func WithLogger(fn LogFunc) Option {
	return func(s *Shutdown) {
		if fn != nil {
			s.logger = fn
		}
	}
}

// Add 在运行时注册一个具名的清理钩子。
// 钩子按 LIFO 顺序执行。
func (s *Shutdown) Add(name string, fn func(ctx context.Context) error) {
	if fn != nil {
		s.hooks = append(s.hooks, hook{name: name, fn: fn})
	}
}

// Wait 阻塞直到接收到终止信号（或 ctx 被取消），
// 然后在配置的超时时间内按 LIFO 顺序执行所有钩子。
// 所有的钩子执行失败错误会被组合返回。
func (s *Shutdown) Wait(ctx context.Context) error {
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, s.signals...)
	defer signal.Stop(sigCh)

	select {
	case sig := <-sigCh:
		s.logger("received signal: %v, starting graceful shutdown...", sig)
	case <-ctx.Done():
		s.logger("context canceled, starting graceful shutdown...")
	}

	return s.Execute()
}

// Execute 在配置的超时时间内按 LIFO 顺序运行所有钩子。
// 从 Wait 分离出来是为了更方便测试。
func (s *Shutdown) Execute() error {
	if len(s.hooks) == 0 {
		s.logger("no hooks registered, shutdown complete")
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), s.timeout)
	defer cancel()

	var errs []error

	// LIFO 顺序 — 最后注册的钩子最先执行
	for i := len(s.hooks) - 1; i >= 0; i-- {
		h := s.hooks[i]
		s.logger("executing hook: %s", h.name)

		if err := h.fn(ctx); err != nil {
			s.logger("hook %q failed: %v", h.name, err)
			errs = append(errs, fmt.Errorf("hook %q: %w", h.name, err))
		} else {
			s.logger("hook %q completed", h.name)
		}
	}

	if len(errs) > 0 {
		return errors.Join(errs...)
	}

	s.logger("graceful shutdown complete")
	return nil
}
