package signalx

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// ── Execute 测试（无需系统信号） ───────────────────────────

func TestExecuteNoHooks(t *testing.T) {
	s := New()
	if err := s.Execute(); err != nil {
		t.Fatalf("no hooks should succeed: %v", err)
	}
}

func TestExecuteRunsHooksInLIFO(t *testing.T) {
	var order []string

	s := New(
		WithHook("first", func(ctx context.Context) error {
			order = append(order, "first")
			return nil
		}),
		WithHook("second", func(ctx context.Context) error {
			order = append(order, "second")
			return nil
		}),
		WithHook("third", func(ctx context.Context) error {
			order = append(order, "third")
			return nil
		}),
	)

	if err := s.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := []string{"third", "second", "first"}
	if len(order) != len(want) {
		t.Fatalf("order = %v, want %v", order, want)
	}
	for i, v := range want {
		if order[i] != v {
			t.Fatalf("order[%d] = %q, want %q", i, order[i], v)
		}
	}
}

func TestExecuteCollectsErrors(t *testing.T) {
	errDB := errors.New("db close failed")
	errRedis := errors.New("redis close failed")

	s := New(
		WithHook("db", func(ctx context.Context) error { return errDB }),
		WithHook("redis", func(ctx context.Context) error { return errRedis }),
		WithHook("http", func(ctx context.Context) error { return nil }),
	)

	err := s.Execute()
	if err == nil {
		t.Fatal("expected combined error")
	}

	// errors.Join 产生的错误包含两者
	if !errors.Is(err, errDB) {
		t.Fatalf("error should contain errDB: %v", err)
	}
	if !errors.Is(err, errRedis) {
		t.Fatalf("error should contain errRedis: %v", err)
	}
}

func TestExecuteRespectsTimeout(t *testing.T) {
	s := New(
		WithTimeout(50*time.Millisecond),
		WithHook("slow", func(ctx context.Context) error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(5 * time.Second):
				return nil
			}
		}),
	)

	err := s.Execute()
	if err == nil {
		t.Fatal("expected timeout error")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
}

// ── Add ──────────────────────────────────────────────────────────

func TestAddHookAtRuntime(t *testing.T) {
	s := New()
	var called int32
	s.Add("runtime-hook", func(ctx context.Context) error {
		atomic.AddInt32(&called, 1)
		return nil
	})

	if err := s.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if atomic.LoadInt32(&called) != 1 {
		t.Fatal("runtime hook should be called")
	}
}

// ── Options 配置 ──────────────────────────────────────────────────────

func TestWithLoggerIsCalled(t *testing.T) {
	var logged int32
	s := New(
		WithLogger(func(format string, args ...any) {
			atomic.AddInt32(&logged, 1)
		}),
		WithHook("a", func(ctx context.Context) error { return nil }),
	)

	_ = s.Execute()
	if atomic.LoadInt32(&logged) == 0 {
		t.Fatal("logger should be called at least once")
	}
}

func TestNilOptionDoesNotPanic(t *testing.T) {
	s := New(nil, nil)
	if err := s.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestNilHookFnIgnored(t *testing.T) {
	s := New(WithHook("nil-hook", nil))
	if len(s.hooks) != 0 {
		t.Fatalf("nil hook fn should be ignored, got %d hooks", len(s.hooks))
	}
}
