/*
核心功能：定义 idempotency 模块的对外协议与存储协议（请求/响应/状态枚举/Store 接口）。
系统定位：
  - 上层（HTTP/RPC handler）通过这些类型调用 Service。
  - 下层（RedisStore 或自定义 Store）依照这些类型实现状态机。

调用链：业务请求 → [idempotency/types] -> Service -> Store。
输入/输出：
  - 输入：Acquire/Complete/Abort 请求参数。
  - 输出：
    1) AcquireResult（继续执行或回放）。
    2) Store*Outcome（存储层状态决策）。
*/
package idempotency

import (
	"context"
	"time"
)

// === 业务层请求/响应模型 ===

// AcquireRequest 是进入幂等保护时的输入。
type AcquireRequest struct {
	Scope       string
	Key         string
	Fingerprint string
}

// AcquireResult 是 Acquire 的返回结果。
// Token 非空表示当前请求获得执行权；Replay 非空表示可直接回放历史结果。
type AcquireResult struct {
	Token  string
	Replay *ReplayResult
}

// ReplayResult 表示可直接回放给客户端的结果。
type ReplayResult struct {
	StatusCode  int
	Body        string
	Headers     map[string]string
	CompletedAt time.Time
}

// CompleteRequest 是业务执行成功后写回幂等结果的输入。
type CompleteRequest struct {
	Scope       string
	Key         string
	Fingerprint string
	Token       string

	StatusCode int
	Body       string
	Headers    map[string]string
}

// AbortRequest 是业务执行失败后释放 processing 状态的输入。
type AbortRequest struct {
	Scope       string
	Key         string
	Fingerprint string
	Token       string
}

// === 存储层接口契约 ===

// Store 定义幂等状态存储接口。
// 说明：
// 1) Acquire 必须保证“首次写入 processing”是原子的。
// 2) Complete/Abort 必须按 token + fingerprint 做归属校验。
// 3) 多实例部署时，Store 实现应提供跨实例一致语义（如 Redis + Lua）。
type Store interface {
	Acquire(ctx context.Context, in StoreAcquireInput) (*StoreAcquireResult, error)
	Complete(ctx context.Context, in StoreCompleteInput) (StoreCompleteOutcome, error)
	Abort(ctx context.Context, in StoreAbortInput) (StoreAbortOutcome, error)
}

// === Acquire 存储协议 ===

// StoreAcquireInput 是存储层 Acquire 的输入。
type StoreAcquireInput struct {
	Scope       string
	Key         string
	Fingerprint string
	Token       string

	ProcessingTTL time.Duration
	NowUnix       int64
}

// StoreAcquireOutcome 表示 Acquire 的存储层决策。
// 业务语义：
// - started: 首次抢占成功，调用方应继续执行业务。
// - processing: 已有同 fingerprint 请求在处理中。
// - replay: 已有 completed 结果，可直接回放。
// - conflict: 同 key 被不同 fingerprint 复用。
type StoreAcquireOutcome string

const (
	StoreAcquireStarted    StoreAcquireOutcome = "started"
	StoreAcquireProcessing StoreAcquireOutcome = "processing"
	StoreAcquireReplay     StoreAcquireOutcome = "replay"
	StoreAcquireConflict   StoreAcquireOutcome = "conflict"
)

// StoreAcquireResult 是存储层 Acquire 的结果。
type StoreAcquireResult struct {
	Outcome StoreAcquireOutcome
	Replay  StoredReplay
}

// StoredReplay 是持久化的回放结果结构。
type StoredReplay struct {
	StatusCode  int
	Body        string
	Headers     map[string]string
	CompletedAt int64 // Unix 秒
}

// === Complete 存储协议 ===

// StoreCompleteInput 是存储层 Complete 的输入。
type StoreCompleteInput struct {
	Scope       string
	Key         string
	Fingerprint string
	Token       string

	StatusCode int
	Body       string
	Headers    map[string]string

	ResultTTL   time.Duration
	CompletedAt int64 // Unix 秒
}

// StoreCompleteOutcome 表示 Complete 的存储层结果。
type StoreCompleteOutcome string

const (
	StoreCompleteOK       StoreCompleteOutcome = "ok"
	StoreCompleteNotFound StoreCompleteOutcome = "not_found"
	StoreCompleteDone     StoreCompleteOutcome = "done"
	StoreCompleteConflict StoreCompleteOutcome = "conflict"
)

// === Abort 存储协议 ===

// StoreAbortInput 是存储层 Abort 的输入。
type StoreAbortInput struct {
	Scope       string
	Key         string
	Fingerprint string
	Token       string
}

// StoreAbortOutcome 表示 Abort 的存储层结果。
type StoreAbortOutcome string

const (
	StoreAbortDeleted  StoreAbortOutcome = "deleted"
	StoreAbortNotFound StoreAbortOutcome = "not_found"
	StoreAbortDone     StoreAbortOutcome = "done"
	StoreAbortConflict StoreAbortOutcome = "conflict"
)
