package main

import (
	"fmt"
	"sync"
	"time"

	"gitlab.fx696.com/trade/kit/suppress"
)

func main() {
	exampleSingleKey()
	fmt.Println()
	exampleMultiKey()
}

// exampleSingleKey 演示单 key 的日志抑制。
func exampleSingleKey() {
	fmt.Println("=== 单 key 抑制示例 ===")

	// 创建抑制器：500ms 窗口，每窗口前 2 条打完整日志
	s := suppress.New(
		suppress.WithWindow(500*time.Millisecond),
		suppress.WithFirstN(2),
	)

	// 模拟高频调用
	for i := 0; i < 20; i++ {
		iteration := i
		s.Do(func(e suppress.Event) {
			if e.IsFirst {
				fmt.Printf("  [采样 #%d] 第 %d 次调用的完整日志\n", e.Count, iteration)
			}
			if e.IsSummary {
				fmt.Printf("  [汇总] 过去 %v 内共发生 %d 次\n", e.Window, e.Count)
			}
		})
		time.Sleep(50 * time.Millisecond)
	}

	// 等最后一个窗口过期后再触发一次汇总
	time.Sleep(600 * time.Millisecond)
	s.Do(func(e suppress.Event) {
		if e.IsSummary {
			fmt.Printf("  [汇总] 过去 %v 内共发生 %d 次\n", e.Window, e.Count)
		}
	})
}

// exampleMultiKey 演示按 key 隔离的日志抑制。
func exampleMultiKey() {
	fmt.Println("=== 多 key 抑制示例 ===")

	g := suppress.NewGroup(
		suppress.WithWindow(300*time.Millisecond),
		suppress.WithFirstN(1),
	)

	var wg sync.WaitGroup
	keys := []string{"用户查询", "订单查询", "行情推送"}

	for _, key := range keys {
		wg.Add(1)
		go func(k string) {
			defer wg.Done()
			for i := 0; i < 10; i++ {
				g.Do(k, func(e suppress.Event) {
					if e.IsFirst {
						fmt.Printf("  [%s] 采样: 第 %d 次\n", k, e.Count)
					}
					if e.IsSummary {
						fmt.Printf("  [%s] 汇总: %v 内共 %d 次\n", k, e.Window, e.Count)
					}
				})
				time.Sleep(50 * time.Millisecond)
			}
		}(key)
	}
	wg.Wait()
}
