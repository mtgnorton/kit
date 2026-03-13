package lifecycle

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gitlab.fx696.com/trade/kit/loglevel"
)

type testRunnable struct {
	name string
	run  func(ctx context.Context) error
}

func (r testRunnable) Name() string {
	return r.name
}

func (r testRunnable) Run(ctx context.Context) error {
	if r.run == nil {
		return nil
	}
	return r.run(ctx)
}

type testCleanRunnable struct {
	testRunnable
	cleanup func(ctx context.Context) error
}

func (r testCleanRunnable) Cleanup(ctx context.Context) error {
	if r.cleanup == nil {
		return nil
	}
	return r.cleanup(ctx)
}

type testLogger struct {
	calls atomic.Int32
}

func (l *testLogger) Log(ctx context.Context, level loglevel.Level, msg string) {
	l.calls.Add(1)
}

func TestStartNoRunnable(t *testing.T) {
	m := NewManager()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- m.Start(ctx)
	}()

	time.Sleep(10 * time.Millisecond)
	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Start should return after context cancel")
	}
}

func TestStartRunsRegisteredRunnables(t *testing.T) {
	m := NewManager()
	started := make(chan struct{}, 2)
	var stopped atomic.Int32

	m.RegisterMultiple(
		testRunnable{
			name: "r1",
			run: func(ctx context.Context) error {
				started <- struct{}{}
				<-ctx.Done()
				stopped.Add(1)
				return nil
			},
		},
		testRunnable{
			name: "r2",
			run: func(ctx context.Context) error {
				started <- struct{}{}
				<-ctx.Done()
				stopped.Add(1)
				return nil
			},
		},
	)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- m.Start(ctx)
	}()

	for i := 0; i < 2; i++ {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("runnable did not start in time")
		}
	}

	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Start should return after context cancel")
	}

	if stopped.Load() != 2 {
		t.Fatalf("stopped = %d, want 2", stopped.Load())
	}
}

func TestStartReturnsRunnableError(t *testing.T) {
	errBoom := errors.New("boom")
	m := NewManager()
	m.Register(testRunnable{
		name: "bad",
		run: func(ctx context.Context) error {
			return errBoom
		},
	})

	err := m.Start(context.Background())
	if err == nil {
		t.Fatal("expected error")
	}
	if !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want contains boom", err)
	}
}

func TestStartReturnsErrAlreadyStarted(t *testing.T) {
	m := NewManager()
	started := make(chan struct{}, 1)
	m.Register(testRunnable{
		name: "blocker",
		run: func(ctx context.Context) error {
			started <- struct{}{}
			<-ctx.Done()
			return nil
		},
	})

	done := make(chan error, 1)
	go func() {
		done <- m.Start(context.Background())
	}()

	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("first Start did not run in time")
	}

	if err := m.Start(context.Background()); !errors.Is(err, ErrAlreadyStarted) {
		t.Fatalf("err = %v, want ErrAlreadyStarted", err)
	}

	m.Shutdown()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("unexpected first Start error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("first Start should return after Shutdown")
	}
}

func TestStartReturnsShutdownTimeout(t *testing.T) {
	errBoom := errors.New("boom")
	block := make(chan struct{})

	m := NewManager(WithShutdownTimeout(50 * time.Millisecond))
	m.RegisterMultiple(
		testRunnable{
			name: "stuck",
			run: func(ctx context.Context) error {
				<-block
				return nil
			},
		},
		testRunnable{
			name: "bad",
			run: func(ctx context.Context) error {
				return errBoom
			},
		},
	)

	err := m.Start(context.Background())
	if err == nil {
		t.Fatal("expected joined error")
	}
	if !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want contains boom", err)
	}
	if !errors.Is(err, ErrShutdownTimeout) {
		t.Fatalf("err = %v, want contains ErrShutdownTimeout", err)
	}

	close(block)
}

func TestCleanupRunsInReverseOrder(t *testing.T) {
	m := NewManager()
	started := make(chan struct{}, 2)

	var mu sync.Mutex
	order := make([]string, 0, 2)

	m.RegisterMultiple(
		testCleanRunnable{
			testRunnable: testRunnable{
				name: "first",
				run: func(ctx context.Context) error {
					started <- struct{}{}
					<-ctx.Done()
					return nil
				},
			},
			cleanup: func(ctx context.Context) error {
				mu.Lock()
				order = append(order, "first")
				mu.Unlock()
				return nil
			},
		},
		testCleanRunnable{
			testRunnable: testRunnable{
				name: "second",
				run: func(ctx context.Context) error {
					started <- struct{}{}
					<-ctx.Done()
					return nil
				},
			},
			cleanup: func(ctx context.Context) error {
				mu.Lock()
				order = append(order, "second")
				mu.Unlock()
				return nil
			},
		},
	)

	done := make(chan error, 1)
	go func() {
		done <- m.Start(context.Background())
	}()

	for i := 0; i < 2; i++ {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("runnable did not start in time")
		}
	}

	m.Shutdown()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Start should return after Shutdown")
	}

	want := []string{"second", "first"}
	if len(order) != len(want) {
		t.Fatalf("cleanup order = %v, want %v", order, want)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("cleanup order = %v, want %v", order, want)
		}
	}
}

func TestStartReturnsCleanupError(t *testing.T) {
	errCleanup := errors.New("cleanup failed")
	m := NewManager()
	started := make(chan struct{}, 1)

	m.Register(testCleanRunnable{
		testRunnable: testRunnable{
			name: "worker",
			run: func(ctx context.Context) error {
				started <- struct{}{}
				<-ctx.Done()
				return nil
			},
		},
		cleanup: func(ctx context.Context) error {
			return errCleanup
		},
	})

	done := make(chan error, 1)
	go func() {
		done <- m.Start(context.Background())
	}()

	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("runnable did not start in time")
	}

	m.Shutdown()

	select {
	case err := <-done:
		if !errors.Is(err, errCleanup) {
			t.Fatalf("err = %v, want contains cleanup error", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Start should return after Shutdown")
	}
}

func TestCleanupTimeoutReturnsShutdownTimeout(t *testing.T) {
	m := NewManager(WithShutdownTimeout(60 * time.Millisecond))
	started := make(chan struct{}, 1)

	m.Register(testCleanRunnable{
		testRunnable: testRunnable{
			name: "worker",
			run: func(ctx context.Context) error {
				started <- struct{}{}
				<-ctx.Done()
				return nil
			},
		},
		cleanup: func(ctx context.Context) error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(5 * time.Second):
				return nil
			}
		},
	})

	done := make(chan error, 1)
	go func() {
		done <- m.Start(context.Background())
	}()

	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("runnable did not start in time")
	}

	m.Shutdown()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected timeout error")
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v, want contains context deadline exceeded", err)
		}
		if !errors.Is(err, ErrShutdownTimeout) {
			t.Fatalf("err = %v, want contains ErrShutdownTimeout", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Start should return after Shutdown")
	}
}

func TestWithLogger(t *testing.T) {
	logger := &testLogger{}
	m := NewManager(WithLogger(logger))
	started := make(chan struct{}, 1)

	m.Register(testRunnable{
		name: "r1",
		run: func(ctx context.Context) error {
			started <- struct{}{}
			<-ctx.Done()
			return nil
		},
	})

	done := make(chan error, 1)
	go func() {
		done <- m.Start(context.Background())
	}()

	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("runnable did not start in time")
	}

	m.Shutdown()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Start should return after Shutdown")
	}

	if logger.calls.Load() == 0 {
		t.Fatal("logger should be called")
	}
}
