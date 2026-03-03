package retry

import (
	"math"
	"math/rand/v2"
	"time"
)

// Backoff 计算第 n 次重试（从0开始）之前的延迟时间。
type Backoff func(attempt int) time.Duration

// FixedBackoff 为每次重试返回一个恒定的延迟时间。
func FixedBackoff(d time.Duration) Backoff {
	return func(int) time.Duration {
		return d
	}
}

// ExponentialBackoff 返回一个指数增长的延迟时间，
// 从 base 开始，最大不超过 maxDelay。
//
//	attempt 0 → base
//	attempt 1 → base * 2
//	attempt 2 → base * 4
//	...
func ExponentialBackoff(base, maxDelay time.Duration) Backoff {
	return func(attempt int) time.Duration {
		d := time.Duration(float64(base) * math.Pow(2, float64(attempt)))
		if d > maxDelay {
			d = maxDelay
		}
		return d
	}
}

// WithJitter 包装一个 Backoff 并应用随机抖动。
// factor 控制抖动范围：最终延迟均匀分布在
// [d*(1-factor), d*(1+factor)] 范围内。
//
// 典型的 factor 为 0.5，产生的延迟在 [0.5d, 1.5d] 之间。
// factor 的值会被限制在 [0, 1] 之间。
func WithJitter(b Backoff, factor float64) Backoff {
	if factor < 0 {
		factor = 0
	}
	if factor > 1 {
		factor = 1
	}
	return func(attempt int) time.Duration {
		d := b(attempt)
		if d <= 0 || factor == 0 {
			return d
		}
		// 均匀分布在 [d*(1-factor), d*(1+factor)] 内
		minD := float64(d) * (1 - factor)
		maxD := float64(d) * (1 + factor)
		jittered := minD + rand.Float64()*(maxD-minD)
		return time.Duration(jittered)
	}
}
