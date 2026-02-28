package redislock

import (
	"context"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
)

// minExpireTime 最小过期时间,过期时间不能小于该值
const minExpireTime = 900 * time.Millisecond

// minRetryWindow 最小重试时间窗口,小于该值,会使用 expireTime/2 * fallbackWindowRatio 作唯一一次重试
const minRetryWindow = 300 * time.Millisecond

// fallbackRetryInterval 当设置的 expireTime过小时, 会使用 fallbackRetryInterval 作为重试间隔
const fallbackRetryInterval = 30 * time.Millisecond
const fallbackWindowRatio = 9.0 / 10.0

const (
	// DefaultAutoRefresh 是否自动续期,对于不确定执行时间的任务,建议设置为true
	DefaultAutoRefresh = false
	// DefaultRefreshWithLockContext 锁续期的上下文对象是否跟随lock时传递的对象,对于长时间运行的任务,建议设置为false,会使用background context
	DefaultRefreshWithLockContext = true
	// DefaultRetryDelay 自旋等待时间，默认为200毫秒
	DefaultRetryDelay = 200 * time.Millisecond
)

var (
	ErrLockFailed         = errors.New("lock failed")
	ErrLockLost           = errors.New("lock lost")
	ErrAlreadyUnlocked    = errors.New("lock already unlocked")
	ErrExpireTimeTooShort = errors.New("expire time too short")
)

// RetryDelayFunc 返回的时间作为自旋等待时间,可使用固定时间或实现指数退避算法
type RetryDelayFunc func() time.Duration

// Option Lock方法的选项
type Option func(*Options)

// Options Lock方法的选项配置
type Options struct {
	AutoRefresh            bool           // 是否自动续期
	RefreshWithLockContext bool           // 锁续期的上下文对象是否跟随lock时传递的对象
	RetryDelayFunc         RetryDelayFunc // 自旋等待时间函数
}

// NewOptions 创建Options实例
func NewOptions(opts ...Option) *Options {
	o := &Options{
		AutoRefresh:            DefaultAutoRefresh,
		RefreshWithLockContext: DefaultRefreshWithLockContext,
		RetryDelayFunc:         func() time.Duration { return DefaultRetryDelay },
	}
	for _, opt := range opts {
		opt(o)
	}
	return o
}

// WithAutoRefresh 设置是否自动续期
func WithAutoRefresh(refresh bool) Option {
	return func(o *Options) {
		o.AutoRefresh = refresh
	}
}

// WithRefreshContext 设置锁续期的上下文对象是否跟随lock时传递的对象
func WithRefreshContext(inherit bool) Option {
	return func(o *Options) {
		o.RefreshWithLockContext = inherit
	}
}

// WithRetryDelayFunc 设置自旋等待时间函数
func WithRetryDelayFunc(fn RetryDelayFunc) Option {
	return func(o *Options) {
		o.RetryDelayFunc = fn
	}
}

// WithRetryDelay 设置固定的自旋等待时间
func WithRetryDelay(duration time.Duration) Option {
	return func(o *Options) {
		o.RetryDelayFunc = func() time.Duration { return duration }
	}
}

// Mutex 分布式互斥锁接口
//
//	ctx 如果开启了上下文的超时或取消控制,则 Lock方法会被影响,如果设置了RefreshWithLockContext为true,则续期协程也会受到影响
//	key 分布式key,建议统一使用prefix+业务key,便于管理
//	expireTime 锁的过期时间,不能小于 minExpireTime, 如果开启了自动续期,则续期时间为 expireTime/2
//	opts Lock方法的选项
type Mutex interface {
	Lock(ctx context.Context, key string, expireTime time.Duration, opts ...Option) (Lock, error)
	Exists(ctx context.Context, key string) (bool, error)
}

// Lock 已获取的锁
type Lock interface {
	// Unlock 解锁
	Unlock(ctx context.Context) error
	// ErrChan 在开启锁续期时,监听 ErrChan() 来监控锁续期的情况
	ErrChan() <-chan error
}

// New 创建基于Redis的分布式锁
func New(client *redis.Client) Mutex {
	return &redisMutex{
		client: client,
	}
}
