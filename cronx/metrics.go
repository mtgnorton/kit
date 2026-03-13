// metrics.go — cronx 的指标上报契约。
//
// 核心功能：定义任务执行状态常量和指标回调签名（MetricsFunc）。
// 系统定位：
//   cronx.executeJob → [MetricsFunc] → 调用方指标系统（如 promcronx → Prometheus）
//   每次任务触发（包括被跳过的情况）都会调用一次 MetricsFunc。
//
// 数据流：
//   executeJob 在决策链的每个出口都调用 callMetrics，传入当前 status 和耗时。
//   调用方（如 promcronx.DefaultMetrics）负责将这些数据映射到具体的指标后端。
package cronx

import (
	"context"
	"time"
)

// === 任务执行状态常量 ===
// 这些常量作为 MetricsFunc 的 status 参数和 LogFields.Status 的值。
// 按正常路径 → 跳过路径排列。

const (
	StatusSuccess        = "success"         // handler 返回 nil
	StatusError          = "error"           // handler 返回非 nil error（非超时）
	StatusTimeout        = "timeout"         // handler 返回 context.DeadlineExceeded
	StatusPanic          = "panic"           // handler panic 被 recover
	StatusSkippedLock    = "skipped_lock"    // 分布式锁竞争失败（正常竞争，其他实例先抢到）
	StatusSkippedSlot    = "skipped_slot"    // 严格周期模式下同周期槽已被消费
	StatusSkippedRunning = "skipped_running" // 单实例内并发护栏拦截（上次执行未完成）
)

// MetricsFunc 记录 cron 任务执行指标。
// 每次触发（含跳过）调用一次，调用方据此上报到 Prometheus 等后端。
//
// 参数：
//   - mode: 调度模式（"local" / "redislock"）
//   - jobName: 任务名，作为指标的 label
//   - status: 上述 Status 常量之一
//   - duration: 从触发到本次调用的耗时（包含抢锁时间）
//   - err: 错误信息（success 和 skipped 时为 nil）
type MetricsFunc func(ctx context.Context, mode Mode, jobName string, status string, duration time.Duration, err error)
