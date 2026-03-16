package apisec

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type memoryStore struct {
	mu      sync.Mutex
	nowFn   func() time.Time
	secrets map[int64]UserSecretState
	signs   map[string]time.Time
}

func newMemoryStore(nowFn func() time.Time) *memoryStore {
	if nowFn == nil {
		nowFn = time.Now
	}
	return &memoryStore{
		nowFn:   nowFn,
		secrets: make(map[int64]UserSecretState),
		signs:   make(map[string]time.Time),
	}
}

func (m *memoryStore) GetUserSecret(_ context.Context, uid int64) (UserSecretState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	state, ok := m.secrets[uid]
	if !ok {
		return UserSecretState{}, ErrSecretNotFound
	}
	return state, nil
}

func (m *memoryStore) SaveUserSecret(_ context.Context, state UserSecretState) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.secrets[state.UID] = state
	return nil
}

func (m *memoryStore) MarkSignature(_ context.Context, signature string, ttl time.Duration) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := m.nowFn()
	for k, exp := range m.signs {
		if now.After(exp) {
			delete(m.signs, k)
		}
	}

	if _, ok := m.signs[signature]; ok {
		return false, nil
	}
	m.signs[signature] = now.Add(clampTTL(ttl))
	return true, nil
}

func TestBuildAndVerifySignedRequest(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	store := newMemoryStore(func() time.Time { return now })

	svc, err := New(
		WithStore(store),
		withNow(func() time.Time { return now }),
		withRandReader(bytes.NewReader(bytes.Repeat([]byte{0x11}, 256))),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svc.Close()

	session, err := svc.IssueSecret(context.Background(), 1001)
	if err != nil {
		t.Fatalf("IssueSecret() error = %v", err)
	}

	req, err := buildRequest(
		1001,
		session.UserSecret,
		"/v1/order/create",
		map[string]string{"amount": "100", "currency": "USD"},
		ModeSign,
		func() time.Time { return now },
		16,
		bytes.NewReader(bytes.Repeat([]byte{0x22}, 64)),
	)
	if err != nil {
		t.Fatalf("buildRequest() error = %v", err)
	}

	got, err := svc.VerifyAndDecode(context.Background(), req)
	if err != nil {
		t.Fatalf("VerifyAndDecode() error = %v", err)
	}
	if got.Params["amount"] != "100" {
		t.Fatalf("amount = %q, want 100", got.Params["amount"])
	}
	if got.UsedPreviousSecret {
		t.Fatalf("UsedPreviousSecret = true, want false")
	}
}

func TestBuildAndVerifyEncryptedRequest(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	store := newMemoryStore(func() time.Time { return now })

	svc, err := New(
		WithStore(store),
		withNow(func() time.Time { return now }),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svc.Close()

	session, err := svc.IssueSecret(context.Background(), 1002)
	if err != nil {
		t.Fatalf("IssueSecret() error = %v", err)
	}

	req, err := buildRequest(
		1002,
		session.UserSecret,
		"/v1/profile/update",
		map[string]string{"nickname": "alice", "city": "shanghai"},
		ModeEncrypt,
		func() time.Time { return now },
		16,
		bytes.NewReader(bytes.Repeat([]byte{0x33}, 128)),
	)
	if err != nil {
		t.Fatalf("buildRequest() error = %v", err)
	}

	got, err := svc.VerifyAndDecode(context.Background(), req)
	if err != nil {
		t.Fatalf("VerifyAndDecode() error = %v", err)
	}
	if got.Params["nickname"] != "alice" {
		t.Fatalf("nickname = %q, want alice", got.Params["nickname"])
	}
}

func TestTimestampExpired(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	store := newMemoryStore(func() time.Time { return now })

	svc, err := New(
		WithStore(store),
		withNow(func() time.Time { return now }),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svc.Close()

	session, err := svc.IssueSecret(context.Background(), 1003)
	if err != nil {
		t.Fatalf("IssueSecret() error = %v", err)
	}

	req, err := buildRequest(
		1003,
		session.UserSecret,
		"/v1/a",
		map[string]string{"k": "v"},
		ModeSign,
		func() time.Time { return now.Add(-10 * time.Minute) },
		16,
		bytes.NewReader(bytes.Repeat([]byte{0x44}, 64)),
	)
	if err != nil {
		t.Fatalf("buildRequest() error = %v", err)
	}

	_, err = svc.VerifyAndDecode(context.Background(), req)
	if !errors.Is(err, ErrTimestampExpired) {
		t.Fatalf("err = %v, want %v", err, ErrTimestampExpired)
	}
}

func TestDuplicateRequest(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	store := newMemoryStore(func() time.Time { return now })

	svc, err := New(
		WithStore(store),
		withNow(func() time.Time { return now }),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svc.Close()

	session, err := svc.IssueSecret(context.Background(), 1004)
	if err != nil {
		t.Fatalf("IssueSecret() error = %v", err)
	}

	req, err := buildRequest(
		1004,
		session.UserSecret,
		"/v1/pay",
		map[string]string{"order_id": "A1"},
		ModeSign,
		func() time.Time { return now },
		16,
		bytes.NewReader(bytes.Repeat([]byte{0x55}, 64)),
	)
	if err != nil {
		t.Fatalf("buildRequest() error = %v", err)
	}

	if _, err := svc.VerifyAndDecode(context.Background(), req); err != nil {
		t.Fatalf("first VerifyAndDecode() error = %v", err)
	}
	if _, err := svc.VerifyAndDecode(context.Background(), req); !errors.Is(err, ErrDuplicateRequest) {
		t.Fatalf("second VerifyAndDecode() err = %v, want %v", err, ErrDuplicateRequest)
	}
}

func TestOldSecretGraceOneMinute(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	store := newMemoryStore(func() time.Time { return now })

	svc, err := New(
		WithStore(store),
		withNow(func() time.Time { return now }),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svc.Close()

	oldSession, err := svc.IssueSecret(context.Background(), 1005)
	if err != nil {
		t.Fatalf("IssueSecret(old) error = %v", err)
	}

	now = now.Add(10 * time.Second)
	newSession, err := svc.RotateSecret(context.Background(), 1005)
	if err != nil {
		t.Fatalf("RotateSecret() error = %v", err)
	}
	if newSession.UserSecret == oldSession.UserSecret {
		t.Fatalf("new secret should differ from old secret")
	}

	now = now.Add(30 * time.Second)
	reqInGrace, err := buildRequest(
		1005,
		oldSession.UserSecret,
		"/v1/legacy",
		map[string]string{"x": "1"},
		ModeSign,
		func() time.Time { return now },
		16,
		bytes.NewReader(bytes.Repeat([]byte{0x66}, 64)),
	)
	if err != nil {
		t.Fatalf("buildRequest(in grace) error = %v", err)
	}
	got, err := svc.VerifyAndDecode(context.Background(), reqInGrace)
	if err != nil {
		t.Fatalf("VerifyAndDecode(in grace) error = %v", err)
	}
	if !got.UsedPreviousSecret {
		t.Fatalf("UsedPreviousSecret = false, want true")
	}

	now = now.Add(31 * time.Second)
	reqExpired, err := buildRequest(
		1005,
		oldSession.UserSecret,
		"/v1/legacy",
		map[string]string{"x": "2"},
		ModeSign,
		func() time.Time { return now },
		16,
		bytes.NewReader(bytes.Repeat([]byte{0x67}, 64)),
	)
	if err != nil {
		t.Fatalf("buildRequest(after grace) error = %v", err)
	}
	_, err = svc.VerifyAndDecode(context.Background(), reqExpired)
	if !errors.Is(err, ErrInvalidSign) {
		t.Fatalf("err = %v, want %v", err, ErrInvalidSign)
	}
}

func TestUIDZeroWithPublicSecret(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	store := newMemoryStore(func() time.Time { return now })

	svc, err := New(
		WithStore(store),
		WithPublicUserSecret("public-secret"),
		withNow(func() time.Time { return now }),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svc.Close()

	req, err := buildRequest(
		0,
		"public-secret",
		"/v1/public",
		map[string]string{"lang": "zh-CN"},
		ModeEncrypt,
		func() time.Time { return now },
		16,
		bytes.NewReader(bytes.Repeat([]byte{0x88}, 128)),
	)
	if err != nil {
		t.Fatalf("buildRequest() error = %v", err)
	}

	got, err := svc.VerifyAndDecode(context.Background(), req)
	if err != nil {
		t.Fatalf("VerifyAndDecode() error = %v", err)
	}
	if got.UID != 0 {
		t.Fatalf("UID = %d, want 0", got.UID)
	}

	if _, err := svc.IssueSecret(context.Background(), 0); !errors.Is(err, ErrPublicUIDIssueNotAllow) {
		t.Fatalf("IssueSecret(uid=0) err = %v, want %v", err, ErrPublicUIDIssueNotAllow)
	}
}

func TestVerifyReloadsL1WhenSecretChanged(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	store := newMemoryStore(func() time.Time { return now })

	svc, err := New(
		WithStore(store),
		WithL1CacheTTL(time.Minute),
		withNow(func() time.Time { return now }),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer svc.Close()

	first, err := svc.IssueSecret(context.Background(), 2001)
	if err != nil {
		t.Fatalf("IssueSecret(first) error = %v", err)
	}

	req1, err := buildRequest(
		2001,
		first.UserSecret,
		"/v1/cache",
		map[string]string{"n": "1"},
		ModeSign,
		func() time.Time { return now },
		16,
		bytes.NewReader(bytes.Repeat([]byte{0x90}, 64)),
	)
	if err != nil {
		t.Fatalf("buildRequest(req1) error = %v", err)
	}
	if _, err := svc.VerifyAndDecode(context.Background(), req1); err != nil {
		t.Fatalf("VerifyAndDecode(req1) error = %v", err)
	}

	now = now.Add(2 * time.Second)
	second, err := svc.RotateSecret(context.Background(), 2001)
	if err != nil {
		t.Fatalf("RotateSecret() error = %v", err)
	}

	req2, err := buildRequest(
		2001,
		second.UserSecret,
		"/v1/cache",
		map[string]string{"n": "2"},
		ModeSign,
		func() time.Time { return now },
		16,
		bytes.NewReader(bytes.Repeat([]byte{0x91}, 64)),
	)
	if err != nil {
		t.Fatalf("buildRequest(req2) error = %v", err)
	}
	if _, err := svc.VerifyAndDecode(context.Background(), req2); err != nil {
		t.Fatalf("VerifyAndDecode(req2) error = %v", err)
	}
}
