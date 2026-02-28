package redislock

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

type redisMutex struct {
	client *redis.Client
}

type redisLock struct {
	client     *redis.Client
	key        string
	token      string
	expireTime time.Duration
	unlocked   atomic.Bool
	stopCh     chan struct{} // 用于解锁时通知取消后台续期协程
	errChan    chan error    // 用于返回后台续期协程的错误
	opts       *Options
}

var luaReleaseScript = `
if redis.call("get", KEYS[1]) == ARGV[1] then
    return redis.call("del", KEYS[1])
else
    return 0
end
`

var luaRefreshScript = `
if redis.call("get", KEYS[1]) == ARGV[1] then
    return redis.call("pexpire", KEYS[1], ARGV[2])
else
    return 0
end
`

func (m *redisMutex) Lock(ctx context.Context, key string, expireTime time.Duration, opts ...Option) (Lock, error) {
	if ctx == nil {
		return nil, errors.New("context is essential")
	}
	if expireTime != 0 && expireTime < minExpireTime {
		return nil, ErrExpireTimeTooShort
	}

	// 解析Lock选项
	lockOpts := NewOptions(opts...)

	token := uuid.NewString()
	for {
		raw, err := m.client.Do(ctx, "set", key, token, "nx", "px", expireTime.Milliseconds()).Result()
		// 注意：set命令传nx参数时，如果key已存在也会返回(nil)
		if err != nil && !errors.Is(err, redis.Nil) {
			return nil, err
		}
		if s, ok := raw.(string); ok && s == "OK" {
			break
		}

		// 如果没有设置自旋函数，则直接返回错误
		if lockOpts.RetryDelayFunc == nil {
			return nil, ErrLockFailed
		}

		waitTime := lockOpts.RetryDelayFunc()
		if waitTime < 0 {
			waitTime = 0
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(waitTime):
			continue
		}
	}

	lock := &redisLock{
		client:     m.client,
		key:        key,
		token:      token,
		expireTime: expireTime,
		opts:       lockOpts,
		errChan:    make(chan error),
	}
	close(lock.errChan)
	if lockOpts.AutoRefresh {
		lock.stopCh = make(chan struct{})
		lock.errChan = make(chan error, 1)
		refreshCtx := ctx
		if !lockOpts.RefreshWithLockContext {
			refreshCtx = context.Background()
		}
		go m.refresh(refreshCtx, lock)
	}
	return lock, nil
}

func (m *redisMutex) Exists(ctx context.Context, key string) (bool, error) {
	result, err := m.client.Exists(ctx, key).Result()
	if err != nil {
		return false, err
	}
	return result > 0, nil
}

const (
	refreshRatio       = 2 // 刷新间隔是过期时间的1/2
	desiredWindowRatio = 3 // 期望的重试窗口是过期时间的1/3
	retryIntervalRatio = 5 // 重试间隔是期望窗口的1/5
)

func (m *redisMutex) refresh(ctx context.Context, lock *redisLock) {
	defer close(lock.errChan)
	tickDuration := lock.expireTime / refreshRatio
	if tickDuration <= 0 {
		return
	}
	desiredWindow := lock.expireTime / desiredWindowRatio
	if desiredWindow < minRetryWindow {
		desiredWindow = minRetryWindow
	}
	var finalWindow time.Duration
	canRetry := true
	// 如果续期的时间窗口大于了剩余的时间,则续期时间窗口根据剩余时间来,并且只会尝试一次
	if desiredWindow >= tickDuration {
		canRetry = false // 只尝试这一次
		finalWindow = time.Duration(float64(tickDuration) * fallbackWindowRatio)
	} else {
		finalWindow = desiredWindow
	}
	ticker := time.NewTicker(tickDuration)
	defer ticker.Stop()
	for {
		select {
		case <-lock.stopCh:
			return
		case <-ctx.Done():
			return
		case <-ticker.C:
			retryCtx, cancel := context.WithTimeout(ctx, finalWindow)
			var success bool
			var finalErr error
			for {
				raw, err := m.client.Eval(
					retryCtx,
					luaRefreshScript,
					[]string{lock.key},
					[]any{lock.token, lock.expireTime.Milliseconds()},
				).Result()
				if err != nil {
					finalErr = err
					if !canRetry || errors.Is(err, context.DeadlineExceeded) {
						break
					}
					t := desiredWindow / retryIntervalRatio
					if t <= 0 {
						t = fallbackRetryInterval
					}
					time.Sleep(t)
					continue
				}
				if r, ok := raw.(int64); ok && r == 1 {
					success = true
				} else {
					finalErr = ErrLockLost
				}
				break
			}
			cancel()
			if !success {
				lock.errChan <- finalErr
				return
			}
			// 成功,继续等待下次ticker
		}
	}
}

func (l *redisLock) Unlock(ctx context.Context) error {
	if !l.unlocked.CompareAndSwap(false, true) {
		return ErrAlreadyUnlocked
	}
	if l.opts.AutoRefresh {
		close(l.stopCh)
	}
	raw, err := l.client.Eval(ctx, luaReleaseScript, []string{l.key}, []any{l.token}).Result()
	if err != nil {
		return err
	}
	if v, ok := raw.(int64); !ok || v != 1 {
		return ErrLockLost
	}
	return nil
}

func (l *redisLock) ErrChan() <-chan error {
	return l.errChan
}
