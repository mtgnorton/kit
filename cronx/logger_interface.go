// logger_interface.go — cronx 的日志契约与常量。
//
// 核心功能：定义日志接口（ContextLogger）、结构化日志字段（LogFields）以及所有日志消息常量。
// 系统定位：
//
//	调用方日志实现 → [ContextLogger 接口] ← cronx.Scheduler 执行链
//	调用方只需实现一个 Log 方法，即可接收 cronx 全部结构化日志。
//
// 输入/输出：
//   - 输入：cronx 内部的执行事件（注册、触发、跳过、成功、失败、panic、关闭等）
//   - 输出：通过 ContextLogger.Log() 推送给调用方的日志系统
package cronx

import (
	"context"

	"gitlab.fx696.com/trade/kit/loglevel"
)

// === 日志消息常量 ===
// 每个常量对应 executeJob 决策链中的一个事件节点，
// 调用方可按字符串匹配做告警规则。

const (
	MsgSchedulerStarted     = "cron scheduler started"                   // Run 启动成功
	MsgSchedulerStartError  = "cron scheduler start failed"              // 启动失败（预留，当前未使用）
	MsgSchedulerStopped     = "cron scheduler stopped"                   // 优雅关闭完成
	MsgJobRegistered        = "cron job registered"                      // 任务注册成功
	MsgJobRemoved           = "cron job removed"                         // 任务移除成功
	MsgJobSkippedRunning    = "cron job skipped (already running)"       // 单实例内并发护栏拦截
	MsgJobSkippedLock       = "cron job skipped (lock not acquired)"     // 分布式锁竞争失败（正常竞争）
	MsgJobSkippedSlot       = "cron job skipped (slot already consumed)" // 同周期槽已被消费
	MsgJobLockAcquireFailed = "cron job lock acquire failed"             // 分布式锁异常（非正常竞争）
	MsgJobSucceeded         = "cron job executed"                        // handler 返回 nil
	MsgJobFailed            = "cron job execute failed"                  // handler 返回非 nil error
	MsgJobPanicked          = "cron job panic"                           // handler panic 被 recover
	MsgJobUnlockFailed      = "cron job unlock failed"                   // 释放执行锁失败
)

// === 结构化日志字段 ===

// LogFields 结构化日志字段，每次 Log 调用都会携带。
// 使用具体结构体而非 map[string]any，获得编译期类型安全。
// 字段按"始终存在 → 条件才有值"排列。
type LogFields struct {
	Scheduler  string // 调度器实例名（始终存在）
	Mode       string // "local" 或 "redislock"（始终存在）
	JobName    string // 任务名（始终存在）
	Spec       string // cron 表达式（始终存在）
	Status     string // 执行结果：success/error/timeout/panic/skipped_xxx
	Duration   int64  // 执行耗时（毫秒），从触发到结束的全链路耗时
	LockKey    string // 分布式锁 key（redislock 模式才有值）
	SlotKey    string // 严格周期模式 slot key（开启 StrictPeriod 才有值）
	SlotID     int64  // 严格周期模式 slot 编号（开启 StrictPeriod 才有值）
	PeriodMs   int64  // 严格周期长度（毫秒）（开启 StrictPeriod 才有值）
	EntryID    int64  // robfig/cron 条目 ID（注册/移除时才有值）
	Concurrent bool   // 是否允许并发
	Error      string // 错误信息（失败时才有值）
	Caller     string // 注册或调用位置（可选）
}

// === 日志接口 ===

// ContextLogger 是 cronx 唯一需要的日志接口。
// 设计为单方法接口，降低适配成本——调用方只需写一个 switch-case 即可桥接到任意日志库。
// 示例适配见 example/main.go 中的 SlogAdapter。
type ContextLogger interface {
	Log(ctx context.Context, level loglevel.Level, msg string, fields LogFields)
}

// NoopLogger 默认空日志实现，不产生任何输出。
// 在未注入 Logger 时使用，避免 nil 检查。
type NoopLogger struct{}

func (NoopLogger) Log(ctx context.Context, level loglevel.Level, msg string, fields LogFields) {
}
