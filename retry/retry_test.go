package retry

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// ── Do / Run 基础测试 ──────────────────────────────────────────────

func TestDoSuccessOnFirstAttempt(t *testing.T) {
	calls := 0
	result, err := Do(context.Background(), func(ctx context.Context) (string, error) {
		calls++
		return "ok", nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != "ok" {
		t.Fatalf("result = %q, want %q", result, "ok")
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
}

func TestDoRetriesThenSucceeds(t *testing.T) {
	calls := 0
	result, err := Do(context.Background(), func(ctx context.Context) (int, error) {
		calls++
		if calls < 3 {
			return 0, errors.New("fail")
		}
		return 42, nil
	}, WithMaxAttempts(5), WithBackoff(FixedBackoff(time.Millisecond)))

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != 42 {
		t.Fatalf("result = %d, want 42", result)
	}
	if calls != 3 {
		t.Fatalf("calls = %d, want 3", calls)
	}
}

func TestDoExhaustsAttempts(t *testing.T) {
	calls := 0
	_, err := Do(context.Background(), func(ctx context.Context) (struct{}, error) {
		calls++
		return struct{}{}, errors.New("always fail")
	}, WithMaxAttempts(3), WithBackoff(FixedBackoff(time.Millisecond)))

	if err == nil || err.Error() != "always fail" {
		t.Fatalf("err = %v, want 'always fail'", err)
	}
	if calls != 3 {
		t.Fatalf("calls = %d, want 3", calls)
	}
}

func TestRunSuccessOnFirstAttempt(t *testing.T) {
	calls := 0
	err := Run(context.Background(), func(ctx context.Context) error {
		calls++
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
}

func TestRunRetriesThenSucceeds(t *testing.T) {
	calls := 0
	err := Run(context.Background(), func(ctx context.Context) error {
		calls++
		if calls < 2 {
			return errors.New("fail")
		}
		return nil
	}, WithMaxAttempts(3), WithBackoff(FixedBackoff(time.Millisecond)))

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
}

// ── 上下文（Context）取消 ─────────────────────────────────────────

func TestDoRespectsContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0

	_, err := Do(ctx, func(ctx context.Context) (struct{}, error) {
		calls++
		if calls == 1 {
			cancel() // cancel after first attempt
		}
		return struct{}{}, errors.New("fail")
	}, WithMaxAttempts(10), WithBackoff(FixedBackoff(time.Millisecond)))

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

// ── WithRetryIf ──────────────────────────────────────────────────

var errPermanent = errors.New("permanent")

func TestDoStopsOnNonRetryableError(t *testing.T) {
	calls := 0
	_, err := Do(context.Background(), func(ctx context.Context) (struct{}, error) {
		calls++
		return struct{}{}, errPermanent
	}, WithMaxAttempts(5), WithBackoff(FixedBackoff(time.Millisecond)),
		WithRetryIf(func(err error) bool {
			return !errors.Is(err, errPermanent)
		}),
	)

	if !errors.Is(err, errPermanent) {
		t.Fatalf("err = %v, want errPermanent", err)
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1 (should not retry permanent errors)", calls)
	}
}

// ── WithOnRetry 测试 ──────────────────────────────────────────────────

func TestOnRetryCalledCorrectly(t *testing.T) {
	var retryCount int32
	var lastAttempt int32 = -1

	_, err := Do(context.Background(), func(ctx context.Context) (struct{}, error) {
		return struct{}{}, errors.New("fail")
	}, WithMaxAttempts(4), WithBackoff(FixedBackoff(time.Millisecond)),
		WithOnRetry(func(attempt int, err error) {
			atomic.AddInt32(&retryCount, 1)
			atomic.StoreInt32(&lastAttempt, int32(attempt))
		}),
	)

	if err == nil {
		t.Fatal("expected error")
	}
	// 4 次尝试 = 3 次重试，每次重试前都会调用 onRetry
	if got := atomic.LoadInt32(&retryCount); got != 3 {
		t.Fatalf("onRetry count = %d, want 3", got)
	}
	// 最后一次重试的索引必须是 2 (0, 1, 2)
	if got := atomic.LoadInt32(&lastAttempt); got != 2 {
		t.Fatalf("last attempt = %d, want 2", got)
	}
}

// ── WithMaxAttempts 边界情况 ───────────────────────────────────

func TestMaxAttemptsZeroMeansOnce(t *testing.T) {
	calls := 0
	_, err := Do(context.Background(), func(ctx context.Context) (struct{}, error) {
		calls++
		return struct{}{}, errors.New("fail")
	}, WithMaxAttempts(0))

	if err == nil {
		t.Fatal("expected error")
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
}

func TestMaxAttemptsOne(t *testing.T) {
	calls := 0
	_, err := Do(context.Background(), func(ctx context.Context) (struct{}, error) {
		calls++
		return struct{}{}, errors.New("fail")
	}, WithMaxAttempts(1))

	if err == nil {
		t.Fatal("expected error")
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
}

// ── Backoff 退避策略测试 ───────────────────────────────────────

func TestFixedBackoffReturnsConstant(t *testing.T) {
	b := FixedBackoff(500 * time.Millisecond)
	for i := 0; i < 5; i++ {
		if got := b(i); got != 500*time.Millisecond {
			t.Fatalf("attempt %d: got %v, want 500ms", i, got)
		}
	}
}

func TestExponentialBackoffGrowsAndCaps(t *testing.T) {
	b := ExponentialBackoff(100*time.Millisecond, 1*time.Second)

	expects := []time.Duration{
		100 * time.Millisecond,  // 100 * 2^0
		200 * time.Millisecond,  // 100 * 2^1
		400 * time.Millisecond,  // 100 * 2^2
		800 * time.Millisecond,  // 100 * 2^3
		1000 * time.Millisecond, // capped at 1s (would be 1600ms)
		1000 * time.Millisecond, // capped
	}

	for i, want := range expects {
		got := b(i)
		if got != want {
			t.Fatalf("attempt %d: got %v, want %v", i, got, want)
		}
	}
}

func TestWithJitterStaysInRange(t *testing.T) {
	base := FixedBackoff(1000 * time.Millisecond)
	b := WithJitter(base, 0.5)

	for i := 0; i < 100; i++ {
		d := b(0)
		if d < 500*time.Millisecond || d > 1500*time.Millisecond {
			t.Fatalf("jittered delay %v out of range [500ms, 1500ms]", d)
		}
	}
}

func TestWithJitterZeroFactorNoJitter(t *testing.T) {
	base := FixedBackoff(100 * time.Millisecond)
	b := WithJitter(base, 0)

	for i := 0; i < 10; i++ {
		if got := b(0); got != 100*time.Millisecond {
			t.Fatalf("factor=0 should produce no jitter, got %v", got)
		}
	}
}

// ── Nil 选项的安全性 ───────────────────────────────────────────

func TestNilOptionDoesNotPanic(t *testing.T) {
	calls := 0
	_, err := Do(context.Background(), func(ctx context.Context) (struct{}, error) {
		calls++
		return struct{}{}, nil
	}, nil, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
}
