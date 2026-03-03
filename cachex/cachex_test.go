package cachex

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// ── 基础增删改查 (CRUD) ───────────────────────────────────────────────────

func TestSetAndGet(t *testing.T) {
	c := New[string, int]()
	defer c.Close()

	c.Set("a", 1)
	v, ok := c.Get("a")
	if !ok || v != 1 {
		t.Fatalf("Get(a) = (%d, %v), want (1, true)", v, ok)
	}
}

func TestGetMissReturnsZero(t *testing.T) {
	c := New[string, string]()
	defer c.Close()

	v, ok := c.Get("missing")
	if ok || v != "" {
		t.Fatalf("Get(missing) = (%q, %v), want (\"\", false)", v, ok)
	}
}

func TestDelete(t *testing.T) {
	c := New[string, int]()
	defer c.Close()

	c.Set("x", 42)
	c.Delete("x")
	_, ok := c.Get("x")
	if ok {
		t.Fatal("Get(x) should miss after Delete")
	}
}

func TestDeleteNonExistentKeyNoOp(t *testing.T) {
	c := New[string, int]()
	defer c.Close()
	c.Delete("nothing") // must not panic
}

func TestOverwrite(t *testing.T) {
	c := New[string, int]()
	defer c.Close()

	c.Set("k", 1)
	c.Set("k", 2)
	v, ok := c.Get("k")
	if !ok || v != 2 {
		t.Fatalf("Get(k) = (%d, %v), want (2, true)", v, ok)
	}
}

// ── TTL 与惰性淘汰 ──────────────────────────────────────────

func TestDefaultTTLExpires(t *testing.T) {
	c := New[string, int](WithTTL(50 * time.Millisecond))
	defer c.Close()

	c.Set("k", 1)
	time.Sleep(80 * time.Millisecond)

	_, ok := c.Get("k")
	if ok {
		t.Fatal("entry should have expired")
	}
}

func TestSetWithTTLOverridesDefault(t *testing.T) {
	c := New[string, int](WithTTL(10 * time.Second))
	defer c.Close()

	c.SetWithTTL("short", 1, 50*time.Millisecond)
	time.Sleep(80 * time.Millisecond)

	_, ok := c.Get("short")
	if ok {
		t.Fatal("entry with short TTL should have expired")
	}
}

func TestNoTTLNeverExpires(t *testing.T) {
	c := New[string, int]() // default TTL = 0
	defer c.Close()

	c.Set("forever", 99)
	// 不能一直等待，只需验证它不会立即过期。
	v, ok := c.Get("forever")
	if !ok || v != 99 {
		t.Fatalf("entry with no TTL should persist, got (%d, %v)", v, ok)
	}
}

// ── 后台清理循环 ──────────────────────────────────────────

func TestCleanupRemovesExpired(t *testing.T) {
	c := New[string, int](
		WithTTL(50*time.Millisecond),
		WithCleanupInterval(30*time.Millisecond),
	)
	defer c.Close()

	c.Set("a", 1)
	c.Set("b", 2)
	time.Sleep(120 * time.Millisecond) // enough for TTL + at least one cleanup tick

	// 清理后，所属的 sync.Map 理应会变成空。
	count := 0
	c.m.Range(func(_, _ any) bool {
		count++
		return true
	})
	if count != 0 {
		t.Fatalf("expected 0 entries in sync.Map after cleanup, got %d", count)
	}
}

// ── GetOrLoad ────────────────────────────────────────────────────

func TestGetOrLoadOnMiss(t *testing.T) {
	c := New[string, string](WithTTL(time.Minute))
	defer c.Close()

	v, err := c.GetOrLoad(context.Background(), "k", func(_ context.Context, key string) (string, error) {
		return "loaded:" + key, nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if v != "loaded:k" {
		t.Fatalf("GetOrLoad = %q, want %q", v, "loaded:k")
	}

	// 后续 Get 操作应该会命中缓存
	v2, ok := c.Get("k")
	if !ok || v2 != "loaded:k" {
		t.Fatalf("Get after GetOrLoad = (%q, %v), want (%q, true)", v2, ok, "loaded:k")
	}
}

func TestGetOrLoadOnHit(t *testing.T) {
	c := New[string, int](WithTTL(time.Minute))
	defer c.Close()

	c.Set("k", 42)
	loaded := false
	v, err := c.GetOrLoad(context.Background(), "k", func(_ context.Context, _ string) (int, error) {
		loaded = true
		return 0, nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if v != 42 {
		t.Fatalf("GetOrLoad = %d, want 42", v)
	}
	if loaded {
		t.Fatal("loader should not be called on cache hit")
	}
}

func TestGetOrLoadErrorDoesNotCache(t *testing.T) {
	c := New[string, int](WithTTL(time.Minute))
	defer c.Close()

	loadErr := errors.New("db down")
	_, err := c.GetOrLoad(context.Background(), "k", func(_ context.Context, _ string) (int, error) {
		return 0, loadErr
	})
	if !errors.Is(err, loadErr) {
		t.Fatalf("err = %v, want %v", err, loadErr)
	}
	// 必须没有被缓存
	_, ok := c.Get("k")
	if ok {
		t.Fatal("failed load should not populate cache")
	}
}

// ── Len ──────────────────────────────────────────────────────────

func TestLenExcludesExpired(t *testing.T) {
	c := New[string, int](WithTTL(50 * time.Millisecond))
	defer c.Close()

	c.Set("a", 1)
	c.SetWithTTL("b", 2, time.Hour)
	c.Set("c", 3)

	if n := c.Len(); n != 3 {
		t.Fatalf("Len = %d, want 3", n)
	}

	time.Sleep(80 * time.Millisecond)

	// "a" 和 "c" 已过期 (50ms TTL)，"b" 仍然可用 (1h TTL)
	if n := c.Len(); n != 1 {
		t.Fatalf("Len after expiry = %d, want 1", n)
	}
}

func TestLenEmpty(t *testing.T) {
	c := New[string, int]()
	defer c.Close()
	if n := c.Len(); n != 0 {
		t.Fatalf("Len = %d, want 0", n)
	}
}

// ── Clear ────────────────────────────────────────────────────────

func TestClear(t *testing.T) {
	c := New[string, int]()
	defer c.Close()

	c.Set("a", 1)
	c.Set("b", 2)
	c.Clear()

	if n := c.Len(); n != 0 {
		t.Fatalf("Len after Clear = %d, want 0", n)
	}
	_, ok := c.Get("a")
	if ok {
		t.Fatal("Get(a) should miss after Clear")
	}
}

// ── Close 的幂等测试 ─────────────────────────────────────────────

func TestCloseIdempotent(t *testing.T) {
	c := New[string, int](WithCleanupInterval(time.Millisecond))
	c.Close()
	c.Close() // must not panic
}

func TestCloseWithoutCleanup(t *testing.T) {
	c := New[string, int]()
	c.Close() // must not block
}

// ── 并发安全性测试 ──────────────────────────────────────────

func TestConcurrentReadWrite(t *testing.T) {
	c := New[int, int](WithTTL(time.Minute))
	defer c.Close()

	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			c.Set(n, n*10)
			c.Get(n)
			c.Delete(n)
		}(i)
	}
	wg.Wait()
}

func TestConcurrentGetOrLoad(t *testing.T) {
	c := New[string, int](WithTTL(time.Minute))
	defer c.Close()

	var calls int64
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, err := c.GetOrLoad(context.Background(), "shared", func(_ context.Context, _ string) (int, error) {
				atomic.AddInt64(&calls, 1)
				return 42, nil
			})
			if err != nil {
				t.Errorf("unexpected error: %v", err)
			}
			if v != 42 {
				t.Errorf("value = %d, want 42", v)
			}
		}()
	}
	wg.Wait()
}

// ── Nil 选项安全性 ────────────────────────────────────────────

func TestNilOptionDoesNotPanic(t *testing.T) {
	c := New[string, int](nil, nil)
	defer c.Close()
	c.Set("k", 1)
	v, ok := c.Get("k")
	if !ok || v != 1 {
		t.Fatalf("unexpected result: (%d, %v)", v, ok)
	}
}
