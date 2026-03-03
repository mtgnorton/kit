package main

import (
	"context"
	"fmt"
	"time"

	"gitlab.fx696.com/trade/kit/cachex"
)

type User struct {
	ID   int
	Name string
}

func main() {
	ctx := context.Background()

	// ── 示例 1: 基本 CRUD ──────────────────────────────────────────
	fmt.Println("=== 示例 1: 基本 CRUD ===")

	c := cachex.New[string, *User](cachex.WithTTL(5 * time.Second))
	defer c.Close()

	c.Set("user:1", &User{ID: 1, Name: "Alice"})
	c.SetWithTTL("user:2", &User{ID: 2, Name: "Bob"}, 30*time.Second)

	if u, ok := c.Get("user:1"); ok {
		fmt.Printf("  命中: %+v\n", u)
	}
	fmt.Printf("  缓存条目数: %d\n\n", c.Len())

	// ── 示例 2: TTL 过期 ───────────────────────────────────────────
	fmt.Println("=== 示例 2: TTL 过期 ===")

	short := cachex.New[string, string](cachex.WithTTL(100 * time.Millisecond))
	defer short.Close()

	short.Set("temp", "这条数据很快会过期")
	fmt.Printf("  写入后: %v\n", mustGet(short, "temp"))

	time.Sleep(150 * time.Millisecond)
	if _, ok := short.Get("temp"); !ok {
		fmt.Println("  150ms 后: 已过期 ✓")
	}
	fmt.Println()

	// ── 示例 3: GetOrLoad ──────────────────────────────────────────
	fmt.Println("=== 示例 3: GetOrLoad (Cache-Aside) ===")

	db := cachex.New[int, *User](cachex.WithTTL(10 * time.Second))
	defer db.Close()

	loader := func(_ context.Context, id int) (*User, error) {
		fmt.Printf("  [loader] 从数据库加载 id=%d\n", id)
		return &User{ID: id, Name: fmt.Sprintf("User-%d", id)}, nil
	}

	u1, _ := db.GetOrLoad(ctx, 100, loader) // miss → 调用 loader
	fmt.Printf("  第一次: %+v\n", u1)

	u2, _ := db.GetOrLoad(ctx, 100, loader) // hit → 直接返回
	fmt.Printf("  第二次: %+v （loader 未被调用）\n\n", u2)

	// ── 示例 4: 后台清理 ───────────────────────────────────────────
	fmt.Println("=== 示例 4: 后台清理 ===")

	auto := cachex.New[string, int](
		cachex.WithTTL(100*time.Millisecond),
		cachex.WithCleanupInterval(50*time.Millisecond),
	)

	auto.Set("a", 1)
	auto.Set("b", 2)
	fmt.Printf("  写入后条目数: %d\n", auto.Len())

	time.Sleep(200 * time.Millisecond)
	fmt.Printf("  200ms 后条目数: %d （已被后台清理）\n", auto.Len())
	auto.Close()
}

func mustGet[K comparable, V any](c *cachex.Cache[K, V], key K) V {
	v, _ := c.Get(key)
	return v
}
