//go:build ignore
// +build ignore

//nolint:forbidigo
package main

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"gitlab.fx696.com/trade/kit/redislock"
	"github.com/redis/go-redis/v9"
)

func main() {
	// 创建 Redis 客户端
	client := redis.NewClient(&redis.Options{
		Addr:     "localhost:6379",
		Password: "", // 如果有密码请填写
		DB:       0,  // 使用默认数据库
	})
	defer func() {
		if err := client.Close(); err != nil {
			log.Printf("Failed to close redis client: %v", err)
		}
	}()

	// 测试 Redis 连接
	ctx := context.Background()
	if err := client.Ping(ctx).Err(); err != nil {
		log.Fatalf("Redis 连接失败: %v", err)
	}
	fmt.Println("Redis 连接成功")

	// 运行各种示例
	fmt.Println("\n=== 基本使用示例 ===")
	basicUsageExample(client)

	fmt.Println("\n=== 自动续期示例 ===")
	autoRefreshExample(client)

	fmt.Println("\n=== 自旋锁示例 ===")
	spinLockExample(client)

	fmt.Println("\n=== 并发竞争示例 ===")
	concurrentExample(client)

	fmt.Println("\n=== 错误处理示例 ===")
	errorHandlingExample(client)
}

// basicUsageExample 基本使用示例
func basicUsageExample(client *redis.Client) {
	mutex := redislock.New(client)

	ctx := context.Background()
	key := "basic_lock"
	expireTime := 5 * time.Second

	// 获取锁
	lock, err := mutex.Lock(ctx, key, expireTime)
	if err != nil {
		log.Printf("获取锁失败: %v", err)
		return
	}
	fmt.Println("✓ 成功获取锁")

	// 模拟业务处理
	fmt.Println("  执行业务逻辑...")
	time.Sleep(2 * time.Second)
	fmt.Println("  业务逻辑执行完成")

	// 释放锁
	if err := lock.Unlock(ctx); err != nil {
		log.Printf("释放锁失败: %v", err)
		return
	}
	fmt.Println("✓ 成功释放锁")
}

// autoRefreshExample 自动续期示例
func autoRefreshExample(client *redis.Client) {
	// 创建redis锁
	mutex := redislock.New(client)

	ctx := context.Background()
	key := "auto_refresh_lock"
	expireTime := 3 * time.Second // 较短的过期时间

	lock, err := mutex.Lock(ctx, key, expireTime,
		redislock.WithAutoRefresh(true),     // 启用自动续期
		redislock.WithRefreshContext(false), // 续期使用独立上下文
	)
	if err != nil {
		log.Printf("获取锁失败: %v", err)
		return
	}
	fmt.Println("✓ 成功获取锁（启用自动续期）")

	// 监听锁的错误状态
	go func() {
		for err := range lock.ErrChan() {
			log.Printf("锁发生错误: %v", err)
		}
	}()

	// 模拟长时间业务处理（超过锁的过期时间）
	fmt.Println("  执行长时间业务逻辑...")
	time.Sleep(6 * time.Second) // 超过过期时间，但锁会自动续期
	fmt.Println("  长时间业务逻辑执行完成")

	if err := lock.Unlock(ctx); err != nil {
		log.Printf("释放锁失败: %v", err)
		return
	}
	fmt.Println("✓ 成功释放锁")
}

// spinLockExample 自旋锁示例
func spinLockExample(client *redis.Client) {
	mutex := redislock.New(client)

	// 先获取一个锁，模拟锁被占用的情况
	ctx := context.Background()
	key := "spin_lock"
	expireTime := 3 * time.Second

	firstLock, err := mutex.Lock(ctx, key, expireTime)
	if err != nil {
		log.Printf("获取第一个锁失败: %v", err)
		return
	}
	fmt.Println("✓ 第一个锁获取成功")

	// 在另一个 goroutine 中尝试获取同一把锁（使用自旋）
	go func() {
		time.Sleep(1 * time.Second) // 等待一秒后开始尝试

		retryDelayFunc := func() time.Duration {
			fmt.Println("  自旋等待中...")
			return 200 * time.Millisecond
		}

		// 创建带超时的上下文
		spinCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		fmt.Println("开始自旋获取锁...")
		secondLock, err := mutex.Lock(spinCtx, key, expireTime, redislock.WithRetryDelayFunc(retryDelayFunc))
		if err != nil {
			log.Printf("自旋获取锁失败: %v", err)
			return
		}
		fmt.Println("✓ 自旋获取锁成功")

		time.Sleep(500 * time.Millisecond)

		if err := secondLock.Unlock(context.Background()); err != nil {
			log.Printf("释放第二个锁失败: %v", err)
		} else {
			fmt.Println("✓ 第二个锁释放成功")
		}
	}()

	// 持有锁一段时间后释放
	time.Sleep(2 * time.Second)
	if err := firstLock.Unlock(ctx); err != nil {
		log.Printf("释放第一个锁失败: %v", err)
	} else {
		fmt.Println("✓ 第一个锁释放成功")
	}

	time.Sleep(2 * time.Second) // 等待第二个锁的操作完成
}

// concurrentExample 并发竞争示例
func concurrentExample(client *redis.Client) {
	mutex := redislock.New(client)

	key := "concurrent_lock"
	expireTime := 2 * time.Second
	var wg sync.WaitGroup
	workerCount := 5

	fmt.Printf("启动 %d 个 worker 竞争同一把锁\n", workerCount)

	for i := 0; i < workerCount; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()

			ctx := context.Background()
			lock, err := mutex.Lock(ctx, key, expireTime)
			if err != nil {
				fmt.Printf("  Worker %d: 获取锁失败 - %v\n", id, err)
				return
			}

			fmt.Printf("  Worker %d: ✓ 成功获取锁\n", id)

			// 模拟业务处理
			time.Sleep(300 * time.Millisecond)

			if err := lock.Unlock(ctx); err != nil {
				fmt.Printf("  Worker %d: 释放锁失败 - %v\n", id, err)
			} else {
				fmt.Printf("  Worker %d: ✓ 成功释放锁\n", id)
			}
		}(i)
	}

	wg.Wait()
	fmt.Println("✓ 所有 worker 执行完成")
}

// errorHandlingExample 错误处理示例
func errorHandlingExample(client *redis.Client) {
	mutex := redislock.New(client)

	ctx := context.Background()
	key := "error_handling_lock"

	// 1. 测试过期时间过短的错误
	fmt.Println("测试过期时间过短的错误...")
	shortExpireTime := 100 * time.Millisecond
	_, err := mutex.Lock(ctx, key, shortExpireTime)
	if err == redislock.ErrExpireTimeTooShort {
		fmt.Println("✓ 正确捕获到过期时间过短错误")
	}

	// 2. 正常获取锁
	normalExpireTime := 5 * time.Second
	lock, err := mutex.Lock(ctx, key, normalExpireTime)
	if err != nil {
		log.Printf("获取锁失败: %v", err)
		return
	}
	fmt.Println("✓ 成功获取锁")

	// 3. 正常释放锁
	if err := lock.Unlock(ctx); err != nil {
		log.Printf("释放锁失败: %v", err)
		return
	}
	fmt.Println("✓ 成功释放锁")

	// 4. 测试重复释放锁的错误
	fmt.Println("测试重复释放锁的错误...")
	if err := lock.Unlock(ctx); err == redislock.ErrAlreadyUnlocked {
		fmt.Println("✓ 正确捕获到重复释放锁错误")
	}

	// 5. 测试上下文取消
	fmt.Println("测试上下文取消...")
	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel() // 立即取消

	_, err = mutex.Lock(cancelCtx, "cancelled_lock", normalExpireTime)
	if err == context.Canceled {
		fmt.Println("✓ 正确处理上下文取消")
	}
}
