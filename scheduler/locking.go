package scheduler

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gitlab.fx696.com/trade/kit/redislock"
)

type slotInfo struct {
	slotKey string
	slotID  int64
}

func (s *Scheduler) acquireRunLock(ctx context.Context, job *jobEntry) (redislock.Lock, error) {
	if s.cfg.mode != ModeRedisLock {
		return nil, nil
	}

	lockCtx, cancel := context.WithTimeout(ctx, s.cfg.lockAcquireTimeout)
	defer cancel()

	return s.cfg.mutex.Lock(
		lockCtx,
		job.lockKey,
		job.lockTTL,
		redislock.WithRetryDelayFunc(nil),
	)
}

func (s *Scheduler) acquireStrictSlot(ctx context.Context, job *jobEntry, now time.Time) (slotInfo, error) {
	if s.cfg.mode != ModeRedisLock || job.strictPeriod <= 0 {
		return slotInfo{}, nil
	}

	slotID := now.UnixNano() / job.strictPeriod.Nanoseconds()
	slotKey := fmt.Sprintf("%s:slot:%d", job.lockKey, slotID)
	slotTTL := normalizeStrictSlotTTL(job.strictSlotTTL, job.strictPeriod)

	lockCtx, cancel := context.WithTimeout(ctx, s.cfg.lockAcquireTimeout)
	defer cancel()

	_, err := s.cfg.mutex.Lock(
		lockCtx,
		slotKey,
		slotTTL,
		redislock.WithRetryDelayFunc(nil),
	)
	if err != nil {
		return slotInfo{slotKey: slotKey, slotID: slotID}, err
	}

	return slotInfo{slotKey: slotKey, slotID: slotID}, nil
}

func normalizeDuration(value time.Duration, fallback time.Duration) time.Duration {
	if value > 0 {
		return value
	}
	return fallback
}

func normalizeJobLockKey(lockKey string, prefix string, name string) string {
	lockKey = strings.TrimSpace(lockKey)
	if lockKey != "" {
		return lockKey
	}
	return prefix + name
}

func normalizeStrictSlotTTL(value time.Duration, period time.Duration) time.Duration {
	if period <= 0 {
		return 0
	}
	if value > 0 {
		return value
	}
	ttl := 2 * period
	if ttl < 3*time.Second {
		ttl = 3 * time.Second
	}
	return ttl
}
