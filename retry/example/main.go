package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gitlab.fx696.com/trade/kit/retry"
)

func main() {
	ctx := context.Background()

	// ── 示例 1: 基本重试 ────────────────────────────────────────────
	fmt.Println("=== 示例 1: 基本重试 ===")
	calls := 0
	err := retry.Run(ctx, func(ctx context.Context) error {
		calls++
		fmt.Printf("  第 %d 次尝试\n", calls)
		if calls < 3 {
			return errors.New("暂时失败")
		}
		return nil
	}, retry.WithMaxAttempts(5), retry.WithBackoff(retry.FixedBackoff(100*time.Millisecond)))

	fmt.Printf("  结果: err=%v (共尝试 %d 次)\n\n", err, calls)

	// ── 示例 2: 带返回值的泛型重试 ──────────────────────────────────
	fmt.Println("=== 示例 2: Do 泛型重试 ===")
	attempt := 0
	result, err := retry.Do(ctx, func(ctx context.Context) (string, error) {
		attempt++
		if attempt < 2 {
			return "", errors.New("服务暂不可用")
		}
		return "数据加载成功", nil
	},
		retry.WithMaxAttempts(3),
		retry.WithBackoff(retry.ExponentialBackoff(50*time.Millisecond, 1*time.Second)),
		retry.WithOnRetry(func(n int, err error) {
			fmt.Printf("  重试 #%d, 上次错误: %v\n", n, err)
		}),
	)
	fmt.Printf("  结果: %q, err=%v\n\n", result, err)

	// ── 示例 3: 不可重试错误 ────────────────────────────────────────
	fmt.Println("=== 示例 3: 不可重试错误立即返回 ===")
	errAuth := errors.New("认证失败")
	calls = 0
	err = retry.Run(ctx, func(ctx context.Context) error {
		calls++
		return errAuth
	},
		retry.WithMaxAttempts(5),
		retry.WithBackoff(retry.FixedBackoff(time.Millisecond)),
		retry.WithRetryIf(func(err error) bool {
			return !errors.Is(err, errAuth) // 认证错误不重试
		}),
	)
	fmt.Printf("  结果: err=%v (仅尝试 %d 次)\n\n", err, calls)

	// ── 示例 4: 指数退避 + 抖动 ─────────────────────────────────────
	fmt.Println("=== 示例 4: 指数退避 + 抖动 ===")
	b := retry.WithJitter(
		retry.ExponentialBackoff(100*time.Millisecond, 2*time.Second),
		0.5,
	)
	for i := 0; i < 5; i++ {
		fmt.Printf("  attempt %d → delay %v\n", i, b(i))
	}

	// ── 示例 5: 自定义每次重试等待时间 ─────────────────────────────
	fmt.Println("\n=== 示例 5: 自定义每次重试等待时间 ===")
	calls = 0
	err = retry.Run(ctx, func(ctx context.Context) error {
		calls++
		fmt.Printf("  第 %d 次尝试\n", calls)
		if calls < 4 {
			return errors.New("暂时失败")
		}
		return nil
	},
		retry.WithMaxAttempts(5),
		retry.WithBackoff(func(attempt int) time.Duration {
			delays := []time.Duration{1 * time.Second, 3 * time.Second, 10 * time.Second}
			if attempt < len(delays) {
				return delays[attempt]
			}
			return delays[len(delays)-1]
		}),
	)
	fmt.Printf("  结果: err=%v (共尝试 %d 次)\n", err, calls)
}
