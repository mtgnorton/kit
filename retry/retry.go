package retry

import (
	"context"
	"time"
)

const (
	defaultMaxAttempts = 3
)

// OnRetryFunc 在每次重试休眠前被调用。
// attempt 从 0 开始（即 attempt 0 = 第一次重试，也就是总共第二次调用）。
type OnRetryFunc func(attempt int, err error)

// Config 存储重试参数。请使用 Option 函数进行自定义配置。
type Config struct {
	maxAttempts int
	backoff     Backoff
	retryIf     func(error) bool
	onRetry     OnRetryFunc
}

type Option func(*Config)

func newConfig(opts ...Option) *Config {
	c := &Config{
		maxAttempts: defaultMaxAttempts,
		backoff:     ExponentialBackoff(100*time.Millisecond, 10*time.Second),
		retryIf:     func(error) bool { return true },
		onRetry:     func(int, error) {},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	return c
}

// WithMaxAttempts 设置最大尝试次数（包括第一次调用）。
// 如果 n <= 0 将被视为 1（即不进行重试）。
func WithMaxAttempts(n int) Option {
	return func(c *Config) {
		if n <= 0 {
			n = 1
		}
		c.maxAttempts = n
	}
}

// WithBackoff 设置重试之间的延迟退避策略。
func WithBackoff(b Backoff) Option {
	return func(c *Config) {
		if b != nil {
			c.backoff = b
		}
	}
}

// WithRetryIf 设置判断错误是否可重试的条件函数。
// 如果 fn 返回 false，Do/Run 就不再进行后续重试，立即返回。
func WithRetryIf(fn func(error) bool) Option {
	return func(c *Config) {
		if fn != nil {
			c.retryIf = fn
		}
	}
}

// WithOnRetry 注册在每次休眠重试前触发的回调函数。
// 通常用于记录日志或打点监控。
func WithOnRetry(fn OnRetryFunc) Option {
	return func(c *Config) {
		if fn != nil {
			c.onRetry = fn
		}
	}
}

// Do 执行带有重试逻辑的 fn，返回最后一次成功或最终失败调用的结果。
// 在 OnRetry 中的尝试次数从 0 开始计数（即第一次重试）。
func Do[T any](ctx context.Context, fn func(context.Context) (T, error), opts ...Option) (T, error) {
	cfg := newConfig(opts...)

	var lastResult T
	var lastErr error

	for i := 0; i < cfg.maxAttempts; i++ {
		lastResult, lastErr = fn(ctx)
		if lastErr == nil {
			return lastResult, nil
		}

		// 最后一次尝试 —— 不再休眠，也不需要再检查 retryIf。
		if i == cfg.maxAttempts-1 {
			break
		}

		if !cfg.retryIf(lastErr) {
			break
		}

		cfg.onRetry(i, lastErr)

		delay := cfg.backoff(i)
		if delay > 0 {
			select {
			case <-ctx.Done():
				return lastResult, ctx.Err()
			case <-time.After(delay):
			}
		}
	}

	return lastResult, lastErr
}

// Run 执行带有重试逻辑的 fn。
// 它是对 Do 的一个便利包装，用于那些没有返回值的包装函数。
func Run(ctx context.Context, fn func(context.Context) error, opts ...Option) error {
	_, err := Do(ctx, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, fn(ctx)
	}, opts...)
	return err
}
