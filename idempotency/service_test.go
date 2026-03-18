package idempotency

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type memoryStore struct {
	mu    sync.Mutex
	nowFn func() time.Time
	items map[string]*memoryRecord
}

type memoryRecord struct {
	status      string
	fingerprint string
	token       string
	replay      StoredReplay
	expireAt    time.Time
}

func newMemoryStore(nowFn func() time.Time) *memoryStore {
	if nowFn == nil {
		nowFn = time.Now
	}
	return &memoryStore{
		nowFn: nowFn,
		items: make(map[string]*memoryRecord),
	}
}

func (m *memoryStore) Acquire(_ context.Context, in StoreAcquireInput) (*StoreAcquireResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.cleanupExpired()
	k := storeKey(in.Scope, in.Key)
	record, ok := m.items[k]
	if !ok {
		now := time.Unix(in.NowUnix, 0)
		m.items[k] = &memoryRecord{
			status:      "processing",
			fingerprint: in.Fingerprint,
			token:       in.Token,
			expireAt:    now.Add(clampTTL(in.ProcessingTTL)),
		}
		return &StoreAcquireResult{Outcome: StoreAcquireStarted}, nil
	}

	if record.fingerprint != in.Fingerprint {
		return &StoreAcquireResult{Outcome: StoreAcquireConflict}, nil
	}
	if record.status == "done" {
		return &StoreAcquireResult{Outcome: StoreAcquireReplay, Replay: record.replay}, nil
	}
	return &StoreAcquireResult{Outcome: StoreAcquireProcessing}, nil
}

func (m *memoryStore) Complete(_ context.Context, in StoreCompleteInput) (StoreCompleteOutcome, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.cleanupExpired()
	k := storeKey(in.Scope, in.Key)
	record, ok := m.items[k]
	if !ok {
		return StoreCompleteNotFound, nil
	}
	if record.status == "done" {
		return StoreCompleteDone, nil
	}
	if record.fingerprint != in.Fingerprint || record.token != in.Token {
		return StoreCompleteConflict, nil
	}

	now := time.Unix(in.CompletedAt, 0)
	record.status = "done"
	record.token = ""
	record.replay = StoredReplay{
		StatusCode:  in.StatusCode,
		Body:        in.Body,
		Headers:     cloneHeaders(in.Headers),
		CompletedAt: in.CompletedAt,
	}
	record.expireAt = now.Add(clampTTL(in.ResultTTL))
	return StoreCompleteOK, nil
}

func (m *memoryStore) Abort(_ context.Context, in StoreAbortInput) (StoreAbortOutcome, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.cleanupExpired()
	k := storeKey(in.Scope, in.Key)
	record, ok := m.items[k]
	if !ok {
		return StoreAbortNotFound, nil
	}
	if record.status == "done" {
		return StoreAbortDone, nil
	}
	if record.fingerprint != in.Fingerprint || record.token != in.Token {
		return StoreAbortConflict, nil
	}
	delete(m.items, k)
	return StoreAbortDeleted, nil
}

func (m *memoryStore) cleanupExpired() {
	now := m.nowFn()
	for k, item := range m.items {
		if !item.expireAt.IsZero() && now.After(item.expireAt) {
			delete(m.items, k)
		}
	}
}

func storeKey(scope string, key string) string {
	return scope + ":" + key
}

func TestAcquireCompleteReplay(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	store := newMemoryStore(func() time.Time { return now })

	svc, err := New(
		WithStore(store),
		withNow(func() time.Time { return now }),
		withRandReader(bytes.NewReader(bytes.Repeat([]byte{0x11}, 2048))),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	res, err := svc.Acquire(context.Background(), &AcquireRequest{
		Scope:       "order",
		Key:         "create:1001",
		Fingerprint: "uid=1&amount=99",
	})
	if err != nil {
		t.Fatalf("Acquire(first) error = %v", err)
	}
	if res.Token == "" {
		t.Fatalf("Acquire(first).Token is empty")
	}
	if res.Replay != nil {
		t.Fatalf("Acquire(first).Replay should be nil")
	}

	_, err = svc.Acquire(context.Background(), &AcquireRequest{
		Scope:       "order",
		Key:         "create:1001",
		Fingerprint: "uid=1&amount=99",
	})
	if !errors.Is(err, ErrRequestInProgress) {
		t.Fatalf("Acquire(second) err = %v, want %v", err, ErrRequestInProgress)
	}

	err = svc.Complete(context.Background(), &CompleteRequest{
		Scope:       "order",
		Key:         "create:1001",
		Fingerprint: "uid=1&amount=99",
		Token:       res.Token,
		StatusCode:  200,
		Body:        `{"ok":true}`,
		Headers: map[string]string{
			"Content-Type": "application/json",
		},
	})
	if err != nil {
		t.Fatalf("Complete() error = %v", err)
	}

	replay, err := svc.Acquire(context.Background(), &AcquireRequest{
		Scope:       "order",
		Key:         "create:1001",
		Fingerprint: "uid=1&amount=99",
	})
	if err != nil {
		t.Fatalf("Acquire(replay) error = %v", err)
	}
	if replay.Replay == nil {
		t.Fatalf("Acquire(replay).Replay is nil")
	}
	if replay.Replay.StatusCode != 200 {
		t.Fatalf("Replay.StatusCode = %d, want 200", replay.Replay.StatusCode)
	}
	if replay.Replay.Body != `{"ok":true}` {
		t.Fatalf("Replay.Body = %q", replay.Replay.Body)
	}
}

func TestAcquireConflict(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	store := newMemoryStore(func() time.Time { return now })

	svc, err := New(
		WithStore(store),
		withNow(func() time.Time { return now }),
		withRandReader(bytes.NewReader(bytes.Repeat([]byte{0x22}, 2048))),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	_, err = svc.Acquire(context.Background(), &AcquireRequest{
		Scope:       "pay",
		Key:         "order:9",
		Fingerprint: "a=1",
	})
	if err != nil {
		t.Fatalf("Acquire(first) error = %v", err)
	}

	_, err = svc.Acquire(context.Background(), &AcquireRequest{
		Scope:       "pay",
		Key:         "order:9",
		Fingerprint: "a=2",
	})
	if !errors.Is(err, ErrKeyConflict) {
		t.Fatalf("Acquire(conflict) err = %v, want %v", err, ErrKeyConflict)
	}
}

func TestAbortAllowsRetry(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	store := newMemoryStore(func() time.Time { return now })

	svc, err := New(
		WithStore(store),
		withNow(func() time.Time { return now }),
		withRandReader(bytes.NewReader(bytes.Repeat([]byte{0x33}, 2048))),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	first, err := svc.Acquire(context.Background(), &AcquireRequest{
		Scope:       "trade",
		Key:         "submit:1",
		Fingerprint: "f1",
	})
	if err != nil {
		t.Fatalf("Acquire(first) error = %v", err)
	}

	err = svc.Abort(context.Background(), &AbortRequest{
		Scope:       "trade",
		Key:         "submit:1",
		Fingerprint: "f1",
		Token:       first.Token,
	})
	if err != nil {
		t.Fatalf("Abort() error = %v", err)
	}

	second, err := svc.Acquire(context.Background(), &AcquireRequest{
		Scope:       "trade",
		Key:         "submit:1",
		Fingerprint: "f1",
	})
	if err != nil {
		t.Fatalf("Acquire(second) error = %v", err)
	}
	if second.Token == "" {
		t.Fatalf("Acquire(second).Token is empty")
	}
}

func TestCompleteOwnerMismatch(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	store := newMemoryStore(func() time.Time { return now })

	svc, err := New(
		WithStore(store),
		withNow(func() time.Time { return now }),
		withRandReader(bytes.NewReader(bytes.Repeat([]byte{0x44}, 2048))),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	res, err := svc.Acquire(context.Background(), &AcquireRequest{
		Scope:       "order",
		Key:         "k1",
		Fingerprint: "fp1",
	})
	if err != nil {
		t.Fatalf("Acquire() error = %v", err)
	}
	if res.Token == "" {
		t.Fatalf("token should not be empty")
	}

	err = svc.Complete(context.Background(), &CompleteRequest{
		Scope:       "order",
		Key:         "k1",
		Fingerprint: "fp1",
		Token:       "wrong-token",
		StatusCode:  200,
	})
	if !errors.Is(err, ErrOwnerMismatch) {
		t.Fatalf("Complete() err = %v, want %v", err, ErrOwnerMismatch)
	}
}

func TestProcessingTTLExpire(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	store := newMemoryStore(func() time.Time { return now })

	svc, err := New(
		WithStore(store),
		WithProcessingTTL(time.Second),
		withNow(func() time.Time { return now }),
		withRandReader(bytes.NewReader(bytes.Repeat([]byte{0x55}, 2048))),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	_, err = svc.Acquire(context.Background(), &AcquireRequest{
		Scope:       "s",
		Key:         "k",
		Fingerprint: "f",
	})
	if err != nil {
		t.Fatalf("Acquire(first) error = %v", err)
	}

	now = now.Add(2 * time.Second)
	res, err := svc.Acquire(context.Background(), &AcquireRequest{
		Scope:       "s",
		Key:         "k",
		Fingerprint: "f",
	})
	if err != nil {
		t.Fatalf("Acquire(after expire) error = %v", err)
	}
	if res.Token == "" {
		t.Fatalf("Acquire(after expire).Token is empty")
	}
}

func TestValidation(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	store := newMemoryStore(func() time.Time { return now })

	svc, err := New(
		WithStore(store),
		withNow(func() time.Time { return now }),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	_, err = svc.Acquire(context.Background(), nil)
	if !errors.Is(err, ErrAcquireRequestRequired) {
		t.Fatalf("Acquire(nil) err = %v", err)
	}

	err = svc.Complete(context.Background(), &CompleteRequest{
		Scope:       "x",
		Key:         "k",
		Fingerprint: "f",
		Token:       "t",
		StatusCode:  0,
	})
	if !errors.Is(err, ErrInvalidStatusCode) {
		t.Fatalf("Complete(invalid status) err = %v", err)
	}

	err = svc.Abort(context.Background(), &AbortRequest{
		Scope:       "x",
		Key:         "k",
		Fingerprint: "f",
		Token:       "",
	})
	if !errors.Is(err, ErrTokenRequired) {
		t.Fatalf("Abort(no token) err = %v", err)
	}
}
