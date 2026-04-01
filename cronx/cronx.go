// Package cronx 提供可观测的定时任务调度器，支持本地与 Redis 分布式两种运行模式。
//
// 核心功能：封装 robfig/cron/v3，在其之上叠加：
//   - 两层分布式互斥（RunLock + StrictSlot）解决跨实例并发与同周期去重
//   - 单实例内 atomic 并发护栏，防止同任务重叠执行
//   - 结构化日志 + MetricsFunc 回调，打通可观测全链路
//   - lifecycle.Runnable / Cleaner 接口，与进程生命周期管理器无缝集成
//
// 系统定位：
//
//	调用方 → [cronx.Scheduler] → robfig/cron (时间调度)
//	                            → redislock.Mutex (分布式锁)
//	                            → ContextLogger (日志)
//	                            → MetricsFunc (指标)
//	                            → lifecycle.Manager (进程托管)
//
// 数据流：
//
//	New(opts) 创建 Scheduler
//	→ Register(name, spec, handler) 注册任务到底层 cron
//	→ Run(ctx) 启动 cron 循环并阻塞
//	→ cron 触发 → executeJob 执行决策链（并发检查 → 抢锁 → 槽去重 → handler 执行）
//	→ shutdown() 优雅关闭，等待正在执行的任务完成或超时
package cronx

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/robfig/cron/v3"
	"gitlab.fx696.com/trade/kit/internal/callerx"
	"gitlab.fx696.com/trade/kit/lifecycle"
	"gitlab.fx696.com/trade/kit/loglevel"
	"gitlab.fx696.com/trade/kit/redislock"
)

// === 默认常量 ===

const (
	defaultSchedulerName      = "cron-scheduler"
	defaultLockPrefix         = "cronx:lock:"    // Redis key 默认前缀，生产上建议通过 WithLockPrefix 覆盖以区分业务线
	defaultLockTTL            = 30 * time.Second // 执行锁默认 TTL，配合 AutoRefresh 可覆盖长任务场景
	defaultLockAcquireTimeout = 1 * time.Second  // 抢锁等待上限，超过即放弃本次触发
	defaultShutdownTimeout    = 30 * time.Second // 优雅关闭最长等待
)

var cronCallerSkipPrefixes = []string{
	"gitlab.fx696.com/trade/kit/cronx",
	"gitlab.fx696.com/trade/kit/lifecycle",
	"github.com/robfig/cron/v3",
}

// === 运行模式 ===

// Mode 定义 cronx 的运行模式，决定任务触发后的互斥策略。
type Mode string

const (
	// ModeLocal 本地模式：每个进程独立执行，不涉及分布式协调。
	// 适用于单实例部署或任务天然幂等的场景。
	ModeLocal Mode = "local"

	// ModeRedisLock 分布式模式：触发后先通过 Redis 分布式锁竞争执行权。
	// 多实例部署时，同一时刻仅一个实例执行同一任务。
	ModeRedisLock Mode = "redislock"
)

// Handler 表示一个定时任务回调。
// ctx 在设置了 WithJobTimeout 时会携带 deadline。
type Handler func(ctx context.Context) error

// === 调度器 ===

// Scheduler 封装 robfig/cron，支持本地与 redislock 分布式模式。
// 并发安全：Register/Remove/Jobs 通过 RWMutex 保护，Run/Shutdown 通过 atomic+sync.Once 保护。
type Scheduler struct {
	cfg *Config

	cron   *cron.Cron // 底层时间调度引擎
	caller string

	mu      sync.RWMutex         // 保护 jobs map 的读写
	jobs    map[string]*jobEntry // name → jobEntry 映射
	stopCh  chan struct{}        // Run 阻塞的退出信号，由 shutdown 触发 close
	runOnce sync.Once            // 保证 shutdown 逻辑只执行一次
	started atomic.Bool          // 防止 Run 被重复调用
}

// 编译期断言：Scheduler 必须满足 lifecycle 的 Runnable 和 Cleaner 接口。
var (
	_ lifecycle.Runnable = (*Scheduler)(nil)
	_ lifecycle.Cleaner  = (*Scheduler)(nil)
)

// === 导出接口/门面入口 ===

// New 创建调度器。
// 核心职责：校验配置合法性，初始化底层 cron 引擎。
// 副作用：无（不会启动任何 goroutine）。
func New(opts ...Option) (*Scheduler, error) {
	cfg := newConfig(opts...)
	if err := validateConfig(cfg); err != nil {
		return nil, err
	}

	c := cron.New(
		cron.WithLocation(cfg.location),
		cron.WithParser(cfg.parser),
	)

	return &Scheduler{
		cfg:    cfg,
		cron:   c,
		caller: runtimeLoggerCaller(cfg.loggerCaller),
		jobs:   make(map[string]*jobEntry),
		stopCh: make(chan struct{}),
	}, nil
}

// validateConfig 校验配置合法性并修正零值为默认值。
// 副作用：会就地修改 cfg 中不合法的字段为默认值（lockTTL、lockAcquireTimeout、lockPrefix）。
func validateConfig(cfg *Config) error {
	switch cfg.mode {
	case ModeLocal, ModeRedisLock:
	default:
		return ErrInvalidMode
	}

	// [防御点] redislock 模式必须提供 Mutex 实现，否则运行时会 nil panic
	if cfg.mode == ModeRedisLock && cfg.mutex == nil {
		return ErrMutexRequired
	}

	if cfg.lockTTL <= 0 {
		cfg.lockTTL = defaultLockTTL
	}
	if cfg.lockAcquireTimeout <= 0 {
		cfg.lockAcquireTimeout = defaultLockAcquireTimeout
	}
	if strings.TrimSpace(cfg.lockPrefix) == "" {
		cfg.lockPrefix = defaultLockPrefix
	}
	return nil
}

// Name 返回 lifecycle 组件名，用于 lifecycle.Manager 日志中标识该调度器。
func (s *Scheduler) Name() string {
	return s.cfg.name
}

// Register 注册一个定时任务。
// 核心职责：校验参数 → 构建 jobEntry → 注册到底层 cron → 写入 jobs map。
// 副作用：修改 s.jobs（写锁保护）、向底层 cron 添加调度条目。
// [防御点] 同名任务不允许重复注册，返回 ErrJobAlreadyExists。
func (s *Scheduler) Register(name string, spec string, handler Handler, opts ...JobOption) error {
	name = strings.TrimSpace(name)
	spec = strings.TrimSpace(spec)

	if name == "" {
		return ErrJobNameRequired
	}
	if spec == "" {
		return ErrSpecRequired
	}
	if handler == nil {
		return ErrHandlerRequired
	}

	jobCfg := newJobConfig(opts...)

	// [防御点] 严格周期模式依赖 Redis，在 local 模式下拒绝注册
	if jobCfg.strictPeriodSet {
		if s.cfg.mode != ModeRedisLock {
			return ErrStrictPeriodMode
		}
		if jobCfg.strictPeriod <= 0 {
			return ErrStrictPeriodSize
		}
	}
	entry := &jobEntry{
		name:            name,
		spec:            spec,
		handler:         handler,
		timeout:         jobCfg.timeout,
		allowConcurrent: jobCfg.allowConcurrent,
		caller:          runtimeLoggerCaller(s.cfg.loggerCaller),
		lockKey:         normalizeJobLockKey(jobCfg.lockKey, s.cfg.lockPrefix, name),
		lockTTL:         normalizeDuration(jobCfg.lockTTL, s.cfg.lockTTL),
		strictPeriod:    jobCfg.strictPeriod,
		strictSlotTTL:   normalizeStrictSlotTTL(jobCfg.strictSlotTTL, jobCfg.strictPeriod),
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.jobs[name]; exists {
		return ErrJobAlreadyExists
	}

	// 将 executeJob 闭包注册到底层 cron，cron 触发时会在独立 goroutine 中调用
	cronID, err := s.cron.AddFunc(spec, func() {
		s.executeJob(entry)
	})
	if err != nil {
		return err
	}
	entry.cronEntryID = cronID
	s.jobs[name] = entry

	s.cfg.logger.Log(context.Background(), loglevel.Info, MsgJobRegistered, LogFields{
		Scheduler:  s.cfg.name,
		Mode:       string(s.cfg.mode),
		JobName:    entry.name,
		Spec:       entry.spec,
		EntryID:    int64(entry.cronEntryID),
		Concurrent: entry.allowConcurrent,
		LockKey:    entry.lockKey,
		PeriodMs:   entry.strictPeriod.Milliseconds(),
		Caller:     entry.caller,
	})
	return nil
}

// Remove 按任务名移除任务。
// 副作用：从 s.jobs 删除条目、从底层 cron 移除调度。
// [注意] 正在执行中的任务不会被中断，只是不再被后续触发。
func (s *Scheduler) Remove(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return ErrJobNameRequired
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	job, ok := s.jobs[name]
	if !ok {
		return ErrJobNotFound
	}
	delete(s.jobs, name)
	s.cron.Remove(job.cronEntryID)

	s.cfg.logger.Log(context.Background(), loglevel.Info, MsgJobRemoved, LogFields{
		Scheduler: s.cfg.name,
		Mode:      string(s.cfg.mode),
		JobName:   job.name,
		Spec:      job.spec,
		EntryID:   int64(job.cronEntryID),
		LockKey:   job.lockKey,
		Caller:    fallbackCaller(runtimeLoggerCaller(s.cfg.loggerCaller), job.caller, s.caller),
	})
	return nil
}

// Jobs 返回当前任务快照（只读副本，不持有锁引用）。
func (s *Scheduler) Jobs() []JobInfo {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]JobInfo, 0, len(s.jobs))
	for _, job := range s.jobs {
		out = append(out, JobInfo{
			Name:            job.name,
			Spec:            job.spec,
			EntryID:         int64(job.cronEntryID),
			Timeout:         job.timeout,
			AllowConcurrent: job.allowConcurrent,
			LockKey:         job.lockKey,
			LockTTL:         job.lockTTL,
			StrictPeriod:    job.strictPeriod,
			StrictSlotTTL:   job.strictSlotTTL,
		})
	}
	return out
}

// === 生命周期管理 ===

// Run 启动调度器并阻塞到 ctx 结束或 Shutdown 被调用。
// 核心职责：启动底层 cron 引擎 → 阻塞等待退出信号 → 优雅关闭。
// [防御点] 同一个 Scheduler 只能调用一次 Run，重复调用返回 ErrAlreadyStarted。
func (s *Scheduler) Run(ctx context.Context) error {
	if !s.started.CompareAndSwap(false, true) {
		return ErrAlreadyStarted
	}
	if ctx == nil {
		ctx = context.Background()
	}

	s.cron.Start()
	s.cfg.logger.Log(ctx, loglevel.Info, MsgSchedulerStarted, LogFields{
		Scheduler: s.cfg.name,
		Mode:      string(s.cfg.mode),
		Caller:    fallbackCaller(runtimeLoggerCaller(s.cfg.loggerCaller), s.caller),
	})

	// 阻塞：等待外部 ctx 取消（如 lifecycle 发送 SIGTERM）或主动调用 Shutdown
	select {
	case <-ctx.Done():
	case <-s.stopCh:
	}

	s.shutdown()
	s.cfg.logger.Log(ctx, loglevel.Info, MsgSchedulerStopped, LogFields{
		Scheduler: s.cfg.name,
		Mode:      string(s.cfg.mode),
		Caller:    fallbackCaller(runtimeLoggerCaller(s.cfg.loggerCaller), s.caller),
	})
	return nil
}

// Cleanup 满足 lifecycle.Cleaner，由 lifecycle.Manager 在关闭阶段调用。
func (s *Scheduler) Cleanup(_ context.Context) error {
	s.shutdown()
	return nil
}

// Shutdown 主动触发关闭（幂等，多次调用安全）。
func (s *Scheduler) Shutdown() {
	s.shutdown()
}

// shutdown 内部关闭逻辑。
// Step 1: close(stopCh) 通知 Run 退出阻塞
// Step 2: cron.Stop() 停止新任务调度，返回的 context 在所有正在执行的任务完成后 Done
// Step 3: 在 shutdownTimeout 内等待任务完成，超时则强制退出
// [防御点] 使用独立 timer 而非传入 ctx，避免已取消的 ctx 导致无法等待任务完成。
func (s *Scheduler) shutdown() {
	s.runOnce.Do(func() {
		close(s.stopCh)
		stopCtx := s.cron.Stop()
		timer := time.NewTimer(s.cfg.shutdownTimeout)
		defer timer.Stop()
		select {
		case <-stopCtx.Done():
		case <-timer.C:
		}
	})
}

// === 核心处理逻辑 ===

// executeJob 是 cron 触发时的决策链入口，在底层 cron 的 goroutine 中被调用。
//
// 执行流程（四步决策链）：
//
//	Step 1: 本地并发检查 — atomic CAS 判断同任务是否正在执行（仅 allowConcurrent=false 时）
//	Step 2: 分布式锁竞争 — acquireRunLock 抢执行锁（仅 ModeRedisLock 时）
//	Step 3: 严格周期去重 — acquireStrictSlot 抢时间槽标记（仅开启 StrictPeriod 时）
//	Step 4: 执行 handler — 带超时 context，捕获 panic，上报 metrics
//
// 任一步骤失败都会提前返回并上报对应 status，不会回滚前序步骤。
// 副作用：修改 job.running（atomic）、与 Redis 交互（Lock/Unlock）、调用 logger 和 metrics。
func (s *Scheduler) executeJob(job *jobEntry) {
	startAt := time.Now()
	ctx, finish := s.buildExecutionContext(job)

	var (
		finalStatus string
		finalErr    error
	)
	defer func() {
		if p := recover(); p != nil {
			finish(StatusPanic, fmt.Errorf("cronx: panic: %v", p))
			panic(p)
		}
		if finalStatus != "" {
			finish(finalStatus, finalErr)
		}
	}()

	// Step 1: 本地并发检查。
	// 使用 atomic.Bool 的 CompareAndSwap 实现无锁互斥，比 sync.Mutex 更轻量。
	// 注意这只防止单实例内同任务并发，跨实例的并发由 Step 2 的 Redis 锁解决。
	if !job.allowConcurrent {
		if !job.running.CompareAndSwap(false, true) {
			fields := job.baseFields(s.cfg)
			fields.Status = StatusSkippedRunning
			s.cfg.logger.Log(ctx, loglevel.Warn, MsgJobSkippedRunning, fields)
			callMetrics(s.cfg.metrics, ctx, s.cfg.mode, job.name, StatusSkippedRunning, time.Since(startAt), nil)
			finalStatus = StatusSkippedRunning
			finalErr = nil
			return
		}
		defer job.running.Store(false)
	}

	// Step 2: 分布式锁竞争。
	// 本地模式下 acquireRunLock 直接返回 nil, nil，零开销跳过。
	// 分布式模式下抢到锁才继续，defer Unlock 确保任务完成后释放。
	runLock, runLockErr := s.acquireRunLock(ctx, job)
	if runLockErr != nil {
		status := StatusError
		level := loglevel.Error
		msg := MsgJobLockAcquireFailed
		metricsErr := runLockErr
		// [注意] ErrLockFailed 是正常的竞争失败（其他实例先抢到），只记 Warn 不记 Error
		if errors.Is(runLockErr, redislock.ErrLockFailed) {
			status = StatusSkippedLock
			level = loglevel.Warn
			msg = MsgJobSkippedLock
			metricsErr = nil
		}

		fields := job.baseFields(s.cfg)
		fields.Status = status
		fields.Duration = time.Since(startAt).Milliseconds()
		if metricsErr != nil {
			fields.Error = metricsErr.Error()
		}
		s.cfg.logger.Log(ctx, level, msg, fields)
		callMetrics(s.cfg.metrics, ctx, s.cfg.mode, job.name, status, time.Since(startAt), metricsErr)
		finalStatus = status
		finalErr = metricsErr
		return
	}
	if runLock != nil {
		defer func() {
			if err := runLock.Unlock(ctx); err != nil {
				fields := job.baseFields(s.cfg)
				fields.Status = StatusError
				fields.Error = err.Error()
				s.cfg.logger.Log(ctx, loglevel.Error, MsgJobUnlockFailed, fields)
			}
		}()
	}

	// Step 3: 严格周期去重。
	// 未启用 StrictPeriod 时 acquireStrictSlot 直接返回空 slotInfo，零开销跳过。
	slot, slotErr := s.acquireStrictSlot(ctx, job, startAt)
	if slotErr != nil {
		status := StatusError
		level := loglevel.Error
		msg := MsgJobLockAcquireFailed
		metricsErr := slotErr
		if errors.Is(slotErr, redislock.ErrLockFailed) {
			// 严格周期下 ErrLockFailed 表示当前时间槽已被其他实例消费。
			// 该语义是刻意的 at-most-once：宁可跳过，也不重复执行。
			status = StatusSkippedSlot
			level = loglevel.Warn
			msg = MsgJobSkippedSlot
			metricsErr = nil
		}

		fields := job.baseFields(s.cfg)
		fields.Status = status
		fields.SlotKey = slot.slotKey
		fields.SlotID = slot.slotID
		fields.Duration = time.Since(startAt).Milliseconds()
		if metricsErr != nil {
			fields.Error = metricsErr.Error()
		}
		s.cfg.logger.Log(ctx, level, msg, fields)
		callMetrics(s.cfg.metrics, ctx, s.cfg.mode, job.name, status, time.Since(startAt), metricsErr)
		finalStatus = status
		finalErr = metricsErr
		return
	}

	// Step 4: 执行用户 handler。
	runCtx := ctx
	cancel := func() {}
	if job.timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, job.timeout)
	}
	defer cancel()

	var (
		err       error
		status    = StatusSuccess
		panicText string
	)

	// [防御点] recoverPanics 开启时，在独立闭包内 recover，防止 handler panic 导致 cron goroutine 崩溃
	if s.cfg.recoverPanics {
		func() {
			defer func() {
				if r := recover(); r != nil {
					panicText = fmt.Sprint(r)
					err = fmt.Errorf("cronx: panic: %v", r)
					status = StatusPanic
				}
			}()
			err = job.handler(runCtx)
		}()
	} else {
		err = job.handler(runCtx)
	}

	// 根据 handler 返回值确定最终 status
	if status != StatusPanic {
		switch {
		case err == nil:
			status = StatusSuccess
		case errors.Is(err, context.DeadlineExceeded):
			status = StatusTimeout
		default:
			status = StatusError
		}
	}

	duration := time.Since(startAt)
	fields := job.baseFields(s.cfg)
	fields.Status = status
	fields.Duration = duration.Milliseconds()
	fields.SlotKey = slot.slotKey
	fields.SlotID = slot.slotID
	if err != nil {
		fields.Error = err.Error()
	}

	switch status {
	case StatusSuccess:
		s.cfg.logger.Log(runCtx, loglevel.Debug, MsgJobSucceeded, fields)
	case StatusPanic:
		if panicText != "" {
			fields.Error = panicText
		}
		s.cfg.logger.Log(runCtx, loglevel.Error, MsgJobPanicked, fields)
	default:
		s.cfg.logger.Log(runCtx, loglevel.Error, MsgJobFailed, fields)
	}
	callMetrics(s.cfg.metrics, runCtx, s.cfg.mode, job.name, status, duration, err)
	finalStatus = status
	finalErr = err
}

func (s *Scheduler) buildExecutionContext(job *jobEntry) (context.Context, func(status string, err error)) {
	if s.cfg.execCtxBuilder == nil {
		return context.Background(), func(string, error) {}
	}

	ctx, finish := s.cfg.execCtxBuilder(JobMeta{
		Scheduler:  s.cfg.name,
		Mode:       s.cfg.mode,
		JobName:    job.name,
		Spec:       job.spec,
		EntryID:    int64(job.cronEntryID),
		LockKey:    job.lockKey,
		Concurrent: job.allowConcurrent,
		Period:     job.strictPeriod,
	})
	if ctx == nil {
		ctx = context.Background()
	}
	if finish == nil {
		finish = func(string, error) {}
	}
	return ctx, finish
}

// === 分布式锁内部方法 ===

// slotInfo 携带严格周期模式下的 slot 标识信息，用于日志和指标上报。
type slotInfo struct {
	slotKey string // Redis key，格式：lockKey:slot:{slotID}
	slotID  int64  // 时间槽编号，由 now.UnixNano() / period.Nanoseconds() 计算
}

// acquireRunLock 尝试获取分布式执行锁。
// 核心职责：在 ModeRedisLock 下抢占执行权，确保同一时刻只有一个实例执行该任务。
// 返回 (nil, nil) 表示本地模式或不需要锁。
// 副作用：成功时在 Redis 中创建锁 key，调用方需在任务完成后 Unlock。
func (s *Scheduler) acquireRunLock(ctx context.Context, job *jobEntry) (redislock.Lock, error) {
	if s.cfg.mode != ModeRedisLock {
		return nil, nil
	}

	lockCtx, cancel := context.WithTimeout(ctx, s.cfg.lockAcquireTimeout)
	defer cancel()

	lock, err := s.cfg.mutex.Lock(
		lockCtx,
		job.lockKey,
		job.lockTTL,
		redislock.WithRetryDelayFunc(nil), // [注意] nil 表示不重试，抢不到直接返回 ErrLockFailed
		redislock.WithAutoRefresh(s.cfg.lockAutoRefresh),
		redislock.WithRefreshContext(s.cfg.lockRefreshWithCtx),
	)
	if err != nil {
		return nil, err
	}
	return lock, nil
}

// acquireStrictSlot 尝试获取严格周期的时间槽标记。
// 核心职责：保证同一个时间周期槽内，全局只有一个实例能执行该任务。
// 返回 (slotInfo{}, nil) 表示未启用严格周期或非 redislock 模式。
//
// 实现原理：
//
//	slotID = 当前纳秒时间戳 / 周期纳秒数，相同周期内的所有触发算出同一个 slotID。
//	用 slotID 拼接一个唯一的 Redis key，通过 Lock 竞争该 key。
//
// [防御点] 故意不 Unlock：slot key 作为"该周期已消费"的标记，靠 TTL 自然过期。
//
//	这会导致 at-most-once 语义（可能丢周期），这是有意的权衡。
func (s *Scheduler) acquireStrictSlot(ctx context.Context, job *jobEntry, now time.Time) (slotInfo, error) {
	if s.cfg.mode != ModeRedisLock || job.strictPeriod <= 0 {
		return slotInfo{}, nil
	}

	slotID := now.UnixNano() / job.strictPeriod.Nanoseconds()
	slotKey := fmt.Sprintf("%s:slot:%d", job.lockKey, slotID)
	slotTTL := normalizeStrictSlotTTL(job.strictSlotTTL, job.strictPeriod)

	lockCtx, cancel := context.WithTimeout(ctx, s.cfg.lockAcquireTimeout)
	defer cancel()

	slotMark, err := s.cfg.mutex.Lock(
		lockCtx,
		slotKey,
		slotTTL,
		redislock.WithRetryDelayFunc(nil), // 同一周期不重试，抢不到直接跳过
		redislock.WithAutoRefresh(false),  // slot 仅用于去重标记，不做续期
		redislock.WithRefreshContext(false),
	)
	if err != nil {
		return slotInfo{slotKey: slotKey, slotID: slotID}, err
	}

	// 关键取舍：这里故意不 Unlock。
	// slot key 作为"该周期已消费"的标记，依赖 TTL 自然过期。
	// 这让语义变成 at-most-once（可能丢周期），而不是 exactly-once。
	_ = slotMark
	return slotInfo{slotKey: slotKey, slotID: slotID}, nil
}

// === 工具方法/助手函数 ===

// normalizeDuration 返回 v（如果 > 0），否则返回 fallback。
// 用于任务级配置覆盖全局默认值的场景。
func normalizeDuration(v, fallback time.Duration) time.Duration {
	if v > 0 {
		return v
	}
	return fallback
}

// normalizeJobLockKey 确定最终的 Redis 锁 key。
// 优先使用用户显式指定的 lockKey，否则拼接 prefix + name。
func normalizeJobLockKey(lockKey string, prefix string, name string) string {
	lockKey = strings.TrimSpace(lockKey)
	if lockKey != "" {
		return lockKey
	}
	return prefix + name
}

// normalizeStrictSlotTTL 确定 slot 去重标记的 TTL。
// 默认策略：max(2*period, 3s)。
// 2 倍周期确保下一个周期触发时 slot 标记仍在，避免时钟偏差导致重复消费。
// 最小 3s 防止极短周期场景下 TTL 过短。
func normalizeStrictSlotTTL(v time.Duration, period time.Duration) time.Duration {
	if period <= 0 {
		return 0
	}
	if v > 0 {
		return v
	}
	ttl := 2 * period
	if ttl < 3*time.Second {
		ttl = 3 * time.Second
	}
	return ttl
}

// callMetrics 安全调用指标回调（nil 保护）。
func callMetrics(metrics MetricsFunc, ctx context.Context, mode Mode, jobName string, status string, duration time.Duration, err error) {
	if metrics == nil {
		return
	}
	metrics(ctx, mode, jobName, status, duration, err)
}

func captureCaller() string {
	return callerx.FirstOutside(0, cronCallerSkipPrefixes...)
}

func runtimeLoggerCaller(enable bool) string {
	if !enable {
		return ""
	}
	return captureCaller()
}

func fallbackCaller(callers ...string) string {
	for _, caller := range callers {
		if strings.TrimSpace(caller) != "" {
			return caller
		}
	}
	return ""
}
