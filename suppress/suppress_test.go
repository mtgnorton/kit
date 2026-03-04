package suppress

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// ── 采样（FirstN）测试 ─────────────────────────────────────────────

func TestDoFirstNDefault(t *testing.T) {
	// 默认 firstN=1，只有第 1 次触发 IsFirst
	s := New(WithWindow(time.Hour)) // 大窗口避免汇总干扰
	var firstCount int

	for i := 0; i < 10; i++ {
		s.Do(func(e Event) {
			if e.IsFirst {
				firstCount++
			}
		})
	}

	if firstCount != 1 {
		t.Fatalf("firstCount = %d, want 1", firstCount)
	}
}

func TestDoFirstNCustom(t *testing.T) {
	s := New(WithWindow(time.Hour), WithFirstN(3))
	var firstCount int
	var lastFirstSeq int64

	for i := 0; i < 20; i++ {
		s.Do(func(e Event) {
			if e.IsFirst {
				firstCount++
				lastFirstSeq = e.Count
			}
		})
	}

	if firstCount != 3 {
		t.Fatalf("firstCount = %d, want 3", firstCount)
	}
	if lastFirstSeq != 3 {
		t.Fatalf("lastFirstSeq = %d, want 3", lastFirstSeq)
	}
}

// ── 窗口汇总测试 ──────────────────────────────────────────────────

func TestDoSummaryAfterWindow(t *testing.T) {
	s := New(WithWindow(50 * time.Millisecond))

	// 在第一个窗口内调用 5 次
	for i := 0; i < 5; i++ {
		s.Do(func(e Event) {})
	}

	// 等待窗口过期
	time.Sleep(80 * time.Millisecond)

	var summaryEvent Event
	var gotSummary bool

	// 触发窗口翻转
	s.Do(func(e Event) {
		if e.IsSummary {
			summaryEvent = e
			gotSummary = true
		}
	})

	if !gotSummary {
		t.Fatal("expected summary event after window expiry")
	}
	if summaryEvent.Count != 5 {
		t.Fatalf("summary count = %d, want 5", summaryEvent.Count)
	}
	if summaryEvent.Window != 50*time.Millisecond {
		t.Fatalf("summary window = %v, want 50ms", summaryEvent.Window)
	}
}

func TestDoNoSummaryWhenCountZero(t *testing.T) {
	s := New(WithWindow(50 * time.Millisecond))

	// 不调用任何 Do，直接等窗口过期
	time.Sleep(80 * time.Millisecond)

	var gotSummary bool
	s.Do(func(e Event) {
		if e.IsSummary {
			gotSummary = true
		}
	})

	// count 为 0 时不应触发汇总
	if gotSummary {
		t.Fatal("should not emit summary when count is 0")
	}
}

// ── 窗口翻转后重新采样 ─────────────────────────────────────────────

func TestDoRestartsFirstNAfterWindowReset(t *testing.T) {
	s := New(WithWindow(50 * time.Millisecond), WithFirstN(1))

	// 第一个窗口
	var firstCount int32
	s.Do(func(e Event) {
		if e.IsFirst {
			firstCount++
		}
	})
	s.Do(func(e Event) {
		if e.IsFirst {
			firstCount++
		}
	})
	if firstCount != 1 {
		t.Fatalf("window 1: firstCount = %d, want 1", firstCount)
	}

	// 等窗口过期
	time.Sleep(80 * time.Millisecond)

	// 新窗口 — 触发翻转后，新的调用应再次 IsFirst
	firstCount = 0
	// 第一次调用会触发翻转和新的 first
	s.Do(func(e Event) {
		if e.IsFirst {
			firstCount++
		}
	})
	if firstCount != 1 {
		t.Fatalf("window 2: firstCount = %d, want 1 (should restart after window flip)", firstCount)
	}
}

// ── 并发安全测试 ──────────────────────────────────────────────────

func TestDoConcurrent(t *testing.T) {
	s := New(WithWindow(100 * time.Millisecond), WithFirstN(3))

	const goroutines = 50
	const callsPerGoroutine = 100

	var totalFirstCalls atomic.Int64
	var totalSummaryCalls atomic.Int64
	var wg sync.WaitGroup

	wg.Add(goroutines)
	for g := 0; g < goroutines; g++ {
		go func() {
			defer wg.Done()
			for i := 0; i < callsPerGoroutine; i++ {
				s.Do(func(e Event) {
					if e.IsFirst {
						totalFirstCalls.Add(1)
					}
					if e.IsSummary {
						totalSummaryCalls.Add(1)
					}
				})
				time.Sleep(time.Millisecond)
			}
		}()
	}
	wg.Wait()

	// 采样调用数 >= firstN（至少第一个窗口的 3 次）
	if got := totalFirstCalls.Load(); got < 3 {
		t.Fatalf("totalFirstCalls = %d, want >= 3", got)
	}
	t.Logf("totalFirstCalls=%d, totalSummaryCalls=%d",
		totalFirstCalls.Load(), totalSummaryCalls.Load())
}

// ── Group 按 key 隔离测试 ──────────────────────────────────────────

func TestGroupKeyIsolation(t *testing.T) {
	g := NewGroup(WithWindow(time.Hour), WithFirstN(1))

	var firstA, firstB int

	for i := 0; i < 5; i++ {
		g.Do("keyA", func(e Event) {
			if e.IsFirst {
				firstA++
			}
		})
		g.Do("keyB", func(e Event) {
			if e.IsFirst {
				firstB++
			}
		})
	}

	if firstA != 1 {
		t.Fatalf("firstA = %d, want 1", firstA)
	}
	if firstB != 1 {
		t.Fatalf("firstB = %d, want 1", firstB)
	}
}

func TestGroupConcurrent(t *testing.T) {
	g := NewGroup(WithWindow(100 * time.Millisecond), WithFirstN(1))

	const goroutines = 20
	var wg sync.WaitGroup

	wg.Add(goroutines)
	for i := 0; i < goroutines; i++ {
		key := "key"
		if i%2 == 0 {
			key = "key-even"
		} else {
			key = "key-odd"
		}
		go func(k string) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				g.Do(k, func(e Event) {})
				time.Sleep(time.Millisecond)
			}
		}(key)
	}
	wg.Wait()
	// 主要验证不 panic，不 race
}

// ── Options 默认值和自定义测试 ─────────────────────────────────────

func TestOptionsDefaults(t *testing.T) {
	cfg := newConfig()
	if cfg.window != defaultWindow {
		t.Fatalf("default window = %v, want %v", cfg.window, defaultWindow)
	}
	if cfg.firstN != int64(defaultFirstN) {
		t.Fatalf("default firstN = %d, want %d", cfg.firstN, defaultFirstN)
	}
}

func TestOptionsCustom(t *testing.T) {
	cfg := newConfig(WithWindow(5*time.Second), WithFirstN(10))
	if cfg.window != 5*time.Second {
		t.Fatalf("window = %v, want 5s", cfg.window)
	}
	if cfg.firstN != 10 {
		t.Fatalf("firstN = %d, want 10", cfg.firstN)
	}
}

func TestOptionsNilSafe(t *testing.T) {
	cfg := newConfig(nil, nil)
	if cfg.window != defaultWindow {
		t.Fatalf("default window = %v, want %v", cfg.window, defaultWindow)
	}
}

func TestWithFirstNZeroBecomesOne(t *testing.T) {
	cfg := newConfig(WithFirstN(0))
	if cfg.firstN != 1 {
		t.Fatalf("firstN = %d, want 1 (should treat 0 as 1)", cfg.firstN)
	}
}

func TestWithWindowZeroKeepsDefault(t *testing.T) {
	cfg := newConfig(WithWindow(0))
	if cfg.window != defaultWindow {
		t.Fatalf("window = %v, want %v (should keep default for zero)", cfg.window, defaultWindow)
	}
}
