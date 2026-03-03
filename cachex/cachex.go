package cachex

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// LoadFunc 在 GetOrLoad 未命中缓存时被调用，用于填充缓存项。
type LoadFunc[K comparable, V any] func(ctx context.Context, key K) (V, error)

// entry 包装了缓存值及其过期时间戳。
type entry[V any] struct {
	value     V
	expiresAt int64 // unix nano; 0 表示永不过期
}

func (e *entry[V]) expired(now int64) bool {
	return e.expiresAt > 0 && now > e.expiresAt
}

// ── Config & Options ─────────────────────────────────────────────

const (
	defaultTTL             = 0 // no expiration
	defaultCleanupInterval = 0 // no background cleanup
)

// Config 保存缓存参数。使用 Option 函数来自定义配置。
type Config struct {
	ttl             time.Duration
	cleanupInterval time.Duration
}

// Option 配置一个 Cache 实例。
type Option func(*Config)

func newConfig(opts ...Option) *Config {
	c := &Config{
		ttl:             defaultTTL,
		cleanupInterval: defaultCleanupInterval,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	return c
}

// WithTTL 设置缓存项的默认存活时间（TTL）。
// 零或负数意味着缓存项永不过期。
func WithTTL(d time.Duration) Option {
	return func(c *Config) {
		if d < 0 {
			d = 0
		}
		c.ttl = d
	}
}

// WithCleanupInterval 设置后台协程扫描并移除过期缓存项的频率。
// 零或负数会禁用后台清理特性（过期的缓存项仍会在执行 Get 时被惰性驱逐）。
func WithCleanupInterval(d time.Duration) Option {
	return func(c *Config) {
		if d < 0 {
			d = 0
		}
		c.cleanupInterval = d
	}
}

// ── Cache ────────────────────────────────────────────────────────

// Cache 是一个支持并发安全、基于 sync.Map 的泛型本地缓存。
type Cache[K comparable, V any] struct {
	m    sync.Map
	cfg  *Config
	stop chan struct{} // signals the cleanup goroutine to exit
	done chan struct{} // closed when the cleanup goroutine has exited
}

// New 使用给定选项创建一个 Cache。
// 如果设置了 WithCleanupInterval，将会启动一个后台协程，
// 定期移除过期的缓存项。调用 Close 以停止它。
func New[K comparable, V any](opts ...Option) *Cache[K, V] {
	cfg := newConfig(opts...)
	c := &Cache[K, V]{
		cfg:  cfg,
		stop: make(chan struct{}),
		done: make(chan struct{}),
	}
	if cfg.cleanupInterval > 0 {
		go c.cleanupLoop()
	} else {
		close(c.done) // no goroutine to wait for
	}
	return c
}

// ── Public methods ───────────────────────────────────────────────

// Set 使用默认 TTL 存储一个键值对。
func (c *Cache[K, V]) Set(key K, value V) {
	c.setEntry(key, value, c.cfg.ttl)
}

// SetWithTTL 使用自定义 TTL 存储一个键值对。
// 零或负的 TTL 意味着缓存永不过期。
func (c *Cache[K, V]) SetWithTTL(key K, value V, ttl time.Duration) {
	c.setEntry(key, value, ttl)
}

// Get 通过 key 获取值。命中时返回 (value, true)，
// 未命中或已过期则返回 (zero, false)。过期的缓存项会在访问时被惰性删除。
func (c *Cache[K, V]) Get(key K) (V, bool) {
	raw, ok := c.m.Load(key)
	if !ok {
		var zero V
		return zero, false
	}
	e := raw.(*entry[V])
	if e.expired(time.Now().UnixNano()) {
		c.m.Delete(key)
		var zero V
		return zero, false
	}
	return e.value, true
}

// GetOrLoad 返回对应 key 的缓存值，或者在未命中时调用 load
// 函数来填充缓存。加载出的值使用默认的 TTL。
// 如果 load 返回错误，缓存将不会更新，并且错误会返回给调用者。
func (c *Cache[K, V]) GetOrLoad(ctx context.Context, key K, load LoadFunc[K, V]) (V, error) {
	if v, ok := c.Get(key); ok {
		return v, nil
	}
	v, err := load(ctx, key)
	if err != nil {
		return v, err
	}
	c.Set(key, v)
	return v, nil
}

// Delete 通过 key 将对应条目移除（如果 key 不存在则无操作）。
func (c *Cache[K, V]) Delete(key K) {
	c.m.Delete(key)
}

// Clear 移除缓存中的所有项。
func (c *Cache[K, V]) Clear() {
	c.m.Range(func(key, _ any) bool {
		c.m.Delete(key)
		return true
	})
}

// Len 返回缓存中未过期的缓存项数量。
func (c *Cache[K, V]) Len() int {
	var n int64
	now := time.Now().UnixNano()
	c.m.Range(func(key, raw any) bool {
		e := raw.(*entry[V])
		if !e.expired(now) {
			atomic.AddInt64(&n, 1)
		}
		return true
	})
	return int(n)
}

// Close 停止后台的清理协程，并等待它退出。
// 在 Close 被调用后，缓存依然可用但不再自动清理。
func (c *Cache[K, V]) Close() {
	select {
	case <-c.stop:
		// 已经关闭
	default:
		close(c.stop)
	}
	<-c.done
}

// ── Internal ─────────────────────────────────────────────────────

func (c *Cache[K, V]) setEntry(key K, value V, ttl time.Duration) {
	var expiresAt int64
	if ttl > 0 {
		expiresAt = time.Now().Add(ttl).UnixNano()
	}
	c.m.Store(key, &entry[V]{value: value, expiresAt: expiresAt})
}

func (c *Cache[K, V]) cleanupLoop() {
	defer close(c.done)
	ticker := time.NewTicker(c.cfg.cleanupInterval)
	defer ticker.Stop()

	for {
		select {
		case <-c.stop:
			return
		case <-ticker.C:
			c.evictExpired()
		}
	}
}

func (c *Cache[K, V]) evictExpired() {
	now := time.Now().UnixNano()
	c.m.Range(func(key, raw any) bool {
		e := raw.(*entry[V])
		if e.expired(now) {
			c.m.Delete(key)
		}
		return true
	})
}
