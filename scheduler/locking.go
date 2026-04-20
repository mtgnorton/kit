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
	if s.cfg.mode != ModeClustered {
		return nil, nil
	}

	lockCtx, cancel := context.WithTimeout(ctx, s.cfg.clusterLockAcquireTimeout)
	defer cancel()

	return s.cfg.mutex.Lock(
		lockCtx,
		job.clusterRunLockKey,
		job.clusterRunLockTTL,
		redislock.WithRetryDelayFunc(nil),
	)
}

func (s *Scheduler) acquireScheduledDedupSlot(ctx context.Context, job *jobEntry, now time.Time) (slotInfo, error) {
	if s.cfg.mode != ModeClustered || job.scheduledDedupWindow <= 0 {
		return slotInfo{}, nil
	}

	slotID := now.UnixNano() / job.scheduledDedupWindow.Nanoseconds()
	slotKey := fmt.Sprintf("%s:slot:%d", job.clusterRunLockKey, slotID)
	slotTTL := normalizeScheduledDedupTTL(job.scheduledDedupLockTTL, job.scheduledDedupWindow)

	lockCtx, cancel := context.WithTimeout(ctx, s.cfg.clusterLockAcquireTimeout)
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

func normalizeClusterRunLockKey(lockKey string, prefix string, name string) string {
	lockKey = strings.TrimSpace(lockKey)
	if lockKey != "" {
		return lockKey
	}
	return prefix + name
}

func normalizeScheduledDedupTTL(value time.Duration, window time.Duration) time.Duration {
	if window <= 0 {
		return 0
	}
	if value > 0 {
		return value
	}
	ttl := 2 * window
	if ttl < 3*time.Second {
		ttl = 3 * time.Second
	}
	return ttl
}
