// Package suppress 提供高频事件的日志抑制能力。
//
// 在高频执行场景中，每次都打日志会导致日志量暴增。suppress 通过
// "时间窗口 + 采样 + 聚合"三合一的方式解决此问题：
//
//   - 每个时间窗口内，前 N 次调用触发完整回调（采样）
//   - 其余调用仅做原子计数（零开销）
//   - 窗口结束时触发一次汇总回调，携带本窗口的累计次数（聚合）
//
// 用法示例：
//
//	s := suppress.New(suppress.WithWindow(10*time.Second), suppress.WithFirstN(1))
//
//	// 在高频调用路径中：
//	s.Do(func(e suppress.Event) {
//	    if e.IsFirst {
//	        log.Printf("慢查询: sql=%s cost=%v", sql, cost)
//	    }
//	    if e.IsSummary {
//	        log.Printf("过去 %v 内共 %d 次慢查询", e.Window, e.Count)
//	    }
//	})
package suppress

import (
	"sync"
	"sync/atomic"
	"time"
)

// ── 默认值 ─────────────────────────────────────────────────────────

const (
	defaultWindow = 10 * time.Second
	defaultFirstN = 1
)

// ── Config & Options ────────────────────────────────────────────────

// Config 存储抑制参数。请使用 Option 函数进行自定义配置。
type Config struct {
	window time.Duration // 时间窗口
	firstN int64         // 每个窗口内前 N 次触发完整回调
}

// Option 配置一个 Suppressor 或 Group 实例。
type Option func(*Config)

func newConfig(opts ...Option) *Config {
	c := &Config{
		window: defaultWindow,
		firstN: int64(defaultFirstN),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	return c
}

// WithWindow 设置时间窗口长度。零或负值将使用默认值 10s。
func WithWindow(d time.Duration) Option {
	return func(c *Config) {
		if d > 0 {
			c.window = d
		}
	}
}

// WithFirstN 设置每个窗口内前 N 次调用触发完整回调。
// n <= 0 将被视为 1。
func WithFirstN(n int) Option {
	return func(c *Config) {
		if n <= 0 {
			n = 1
		}
		c.firstN = int64(n)
	}
}

// ── Event ───────────────────────────────────────────────────────────

// Event 描述传递给回调函数的事件信息。
type Event struct {
	// Count 是本窗口内的累计调用次数（含当前这次）。
	// 在 IsFirst 为 true 时，Count 是 1~N 的序号。
	// 在 IsSummary 为 true 时，Count 是整个窗口内的总次数。
	Count int64

	// Window 是配置的时间窗口长度。
	Window time.Duration

	// IsFirst 表示当前调用属于窗口内的前 N 条采样。
	// 此时应执行完整的日志记录。
	IsFirst bool

	// IsSummary 表示这是窗口结束时的汇总回调。
	// 此时 Count 包含了整个窗口内的总调用次数。
	IsSummary bool
}

// ── Suppressor（单 key 抑制器）────────────────────────────────────

// window 是一个时间窗口的内部状态。
type window struct {
	count    atomic.Int64 // 本窗口累计调用次数
	deadline atomic.Int64 // 窗口截止时间（UnixNano）
}

// Suppressor 对单一事件源进行日志抑制。
// 它是并发安全的，可在多个 goroutine 间共享。
type Suppressor struct {
	cfg *Config
	w   window
}

// New 使用给定选项创建一个 Suppressor。
func New(opts ...Option) *Suppressor {
	cfg := newConfig(opts...)
	s := &Suppressor{cfg: cfg}
	s.w.deadline.Store(time.Now().Add(cfg.window).UnixNano())
	return s
}

// Do 记录一次事件。根据当前窗口状态，fn 可能会被调用零次、一次或两次：
//   - 如果当前调用是窗口内的前 N 条，fn 被调用且 Event.IsFirst=true
//   - 如果当前调用触发了窗口翻转，fn 被调用且 Event.IsSummary=true
//   - 上述两种情况可能同时发生（前 N 条恰好也触发了窗口翻转）
//   - 其余情况下 fn 不会被调用（仅做原子计数）
func (s *Suppressor) Do(fn func(Event)) {
	now := time.Now().UnixNano()
	deadline := s.w.deadline.Load()

	// 检查窗口是否过期
	if now >= deadline {
		// 尝试通过 CAS 竞争窗口翻转权
		newDeadline := now + int64(s.cfg.window)
		if s.w.deadline.CompareAndSwap(deadline, newDeadline) {
			// 获胜：发出汇总回调，然后重置计数器
			total := s.w.count.Swap(0)
			if total > 0 {
				fn(Event{
					Count:     total,
					Window:    s.cfg.window,
					IsSummary: true,
				})
			}
		}
		// 未获胜的 goroutine 继续往下执行正常逻辑
	}

	// 原子递增计数
	count := s.w.count.Add(1)

	// 前 N 条触发完整回调
	if count <= s.cfg.firstN {
		fn(Event{
			Count:   count,
			Window:  s.cfg.window,
			IsFirst: true,
		})
	}
}

// ── Group（多 key 抑制器）────────────────────────────────────────

// Group 按 key 隔离的抑制器集合。
// 不同 key 各自拥有独立的时间窗口和计数器。
// 它是并发安全的。
type Group struct {
	cfg   *Config
	items sync.Map // map[string]*Suppressor
}

// NewGroup 使用给定选项创建一个 Group。
// 所有通过此 Group 创建的 key 共享相同的配置。
func NewGroup(opts ...Option) *Group {
	return &Group{
		cfg: newConfig(opts...),
	}
}

// Do 记录 key 对应事件源的一次事件。
// 行为与 Suppressor.Do 一致，但按 key 隔离。
func (g *Group) Do(key string, fn func(Event)) {
	v, ok := g.items.Load(key)
	if !ok {
		s := &Suppressor{cfg: g.cfg}
		s.w.deadline.Store(time.Now().Add(g.cfg.window).UnixNano())
		v, _ = g.items.LoadOrStore(key, s)
	}
	v.(*Suppressor).Do(fn)
}
