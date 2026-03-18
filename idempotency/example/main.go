package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"gitlab.fx696.com/trade/kit/idempotency"
)

func main() {
	store := newMemoryStore()
	svc, err := idempotency.New(idempotency.WithStore(store))
	if err != nil {
		panic(err)
	}

	ctx := context.Background()
	req := &idempotency.AcquireRequest{
		Scope:       "order",
		Key:         "create:1001",
		Fingerprint: "uid=1001&amount=99",
	}

	first, err := svc.Acquire(ctx, req)
	if err != nil {
		panic(err)
	}

	if first.Replay != nil {
		fmt.Printf("直接回放: status=%d body=%s\n", first.Replay.StatusCode, first.Replay.Body)
		return
	}

	fmt.Printf("拿到执行权, token=%s\n", first.Token)

	// 模拟业务执行成功
	err = svc.Complete(ctx, &idempotency.CompleteRequest{
		Scope:       req.Scope,
		Key:         req.Key,
		Fingerprint: req.Fingerprint,
		Token:       first.Token,
		StatusCode:  200,
		Body:        `{"order_id":"1001","status":"created"}`,
		Headers: map[string]string{
			"Content-Type": "application/json",
		},
	})
	if err != nil {
		panic(err)
	}

	second, err := svc.Acquire(ctx, req)
	if err != nil {
		if errors.Is(err, idempotency.ErrRequestInProgress) {
			fmt.Println("请求处理中，请稍后重试")
			return
		}
		panic(err)
	}

	if second.Replay != nil {
		fmt.Printf("幂等回放: status=%d body=%s at=%s\n",
			second.Replay.StatusCode,
			second.Replay.Body,
			second.Replay.CompletedAt.Format(time.RFC3339),
		)
	}
}

type memoryStore struct {
	mu    sync.Mutex
	items map[string]entry
}

type entry struct {
	fingerprint string
	token       string
	done        bool
	replay      idempotency.StoredReplay
}

func newMemoryStore() *memoryStore {
	return &memoryStore{items: make(map[string]entry)}
}

func (m *memoryStore) Acquire(_ context.Context, in idempotency.StoreAcquireInput) (*idempotency.StoreAcquireResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	k := in.Scope + ":" + in.Key
	e, ok := m.items[k]
	if !ok {
		m.items[k] = entry{fingerprint: in.Fingerprint, token: in.Token}
		return &idempotency.StoreAcquireResult{Outcome: idempotency.StoreAcquireStarted}, nil
	}
	if e.fingerprint != in.Fingerprint {
		return &idempotency.StoreAcquireResult{Outcome: idempotency.StoreAcquireConflict}, nil
	}
	if e.done {
		return &idempotency.StoreAcquireResult{Outcome: idempotency.StoreAcquireReplay, Replay: e.replay}, nil
	}
	return &idempotency.StoreAcquireResult{Outcome: idempotency.StoreAcquireProcessing}, nil
}

func (m *memoryStore) Complete(_ context.Context, in idempotency.StoreCompleteInput) (idempotency.StoreCompleteOutcome, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	k := in.Scope + ":" + in.Key
	e, ok := m.items[k]
	if !ok {
		return idempotency.StoreCompleteNotFound, nil
	}
	if e.done {
		return idempotency.StoreCompleteDone, nil
	}
	if e.fingerprint != in.Fingerprint || e.token != in.Token {
		return idempotency.StoreCompleteConflict, nil
	}
	e.done = true
	e.token = ""
	e.replay = idempotency.StoredReplay{
		StatusCode:  in.StatusCode,
		Body:        in.Body,
		Headers:     in.Headers,
		CompletedAt: in.CompletedAt,
	}
	m.items[k] = e
	return idempotency.StoreCompleteOK, nil
}

func (m *memoryStore) Abort(_ context.Context, in idempotency.StoreAbortInput) (idempotency.StoreAbortOutcome, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	k := in.Scope + ":" + in.Key
	e, ok := m.items[k]
	if !ok {
		return idempotency.StoreAbortNotFound, nil
	}
	if e.done {
		return idempotency.StoreAbortDone, nil
	}
	if e.fingerprint != in.Fingerprint || e.token != in.Token {
		return idempotency.StoreAbortConflict, nil
	}
	delete(m.items, k)
	return idempotency.StoreAbortDeleted, nil
}
