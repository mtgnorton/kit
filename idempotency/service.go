/*
核心功能：对外提供幂等服务门面，完成“抢占执行权 → 写回结果 → 失败释放”的完整状态流转。
系统定位：HTTP/RPC Handler → [idempotency.Service] → Store(默认 RedisStore 或自定义实现)。
输入/输出：
  - 输入：Acquire/Complete/Abort 三类请求，关键字段是 scope、key、fingerprint、token。
  - 输出：
    1) Acquire 返回“继续执行(Token)”或“直接回放(Replay)”。
    2) Complete/Abort 返回标准错误，供上层映射为 2xx/4xx/5xx。
  - 配置驱动：processingTTL 控制占位时长，resultTTL 控制回放窗口，defaultScope 兜底作用域。
*/
package idempotency

import (
	"context"
	"encoding/hex"
	"io"
	"strings"
	"time"
)

// === 核心数据结构 ===

// Service 提供接口幂等能力：抢占执行权、回放结果、释放 processing。
type Service struct {
	cfg *Config
}

// === 导出入口 ===

// New 创建 idempotency 服务。
// 核心职责：组装配置并确保关键依赖（Store）存在。
// 副作用：无外部 I/O；仅创建内存对象。
func New(opts ...Option) (*Service, error) {
	cfg := newConfig(opts...)

	// [防御点] 没有存储层就无法在多实例间共享幂等状态，直接拒绝启动。
	if cfg.store == nil {
		return nil, ErrStoreRequired
	}
	return &Service{cfg: cfg}, nil
}

// === 核心处理逻辑 ===

// Acquire 尝试获取执行权。
// 核心职责：把“当前请求”判定为首次执行、处理中或可回放三种业务语义之一。
// 副作用：会调用 Store 执行读写（通常是 Redis I/O）。
func (s *Service) Acquire(ctx context.Context, req *AcquireRequest) (*AcquireResult, error) {
	// Step 1: 入参校验与标准化，尽早拦截无效请求。
	if req == nil {
		return nil, ErrAcquireRequestRequired
	}

	scope := normalizeScope(req.Scope, s.cfg.defaultScope)
	key := strings.TrimSpace(req.Key)
	fingerprint := strings.TrimSpace(req.Fingerprint)

	if key == "" {
		return nil, ErrKeyRequired
	}
	if fingerprint == "" {
		return nil, ErrFingerprintRequired
	}

	// Step 2: 为本次“抢占执行权”生成 owner token。
	// [防御点] token 用于 Complete/Abort 的归属校验，避免并发串写。
	token, err := randomHex(s.cfg.randReader, s.cfg.tokenSize)
	if err != nil {
		return nil, err
	}

	// Step 3: 把判定交给存储层原子执行，避免并发竞态。
	state, err := s.cfg.store.Acquire(ctx, StoreAcquireInput{
		Scope:         scope,
		Key:           key,
		Fingerprint:   fingerprint,
		Token:         token,
		ProcessingTTL: s.cfg.processingTTL,
		NowUnix:       s.cfg.now().Unix(),
	})
	if err != nil {
		return nil, err
	}

	// Step 4: 将存储层状态映射为上层可直接消费的业务语义。
	switch state.Outcome {
	case StoreAcquireStarted:
		// 首次请求：返回 token，调用方继续执行业务。
		return &AcquireResult{Token: token}, nil
	case StoreAcquireReplay:
		// 已完成请求：直接返回历史结果，避免重复副作用。
		return &AcquireResult{Replay: &ReplayResult{
			StatusCode:  state.Replay.StatusCode,
			Body:        state.Replay.Body,
			Headers:     cloneHeaders(state.Replay.Headers),
			CompletedAt: unixToTime(state.Replay.CompletedAt),
		}}, nil
	case StoreAcquireProcessing:
		return nil, ErrRequestInProgress
	case StoreAcquireConflict:
		// 同 key 不同 fingerprint，说明 key 被复用，属于业务冲突。
		return nil, ErrKeyConflict
	default:
		// [防御点] 未知状态说明存储协议不一致，直接按内部错误处理。
		return nil, ErrInvalidStoreState
	}
}

// Complete 把 processing 状态提交为 completed，并写入可回放结果。
// 核心职责：在“业务成功”后固化回放数据，后续重复请求可直接复用。
// 副作用：会调用 Store 写入 completed 状态（通常是 Redis I/O）。
func (s *Service) Complete(ctx context.Context, req *CompleteRequest) error {
	// Step 1: 校验关键身份字段，确保提交者确实拥有该 processing 记录。
	if req == nil {
		return ErrCompleteRequestRequired
	}

	scope := normalizeScope(req.Scope, s.cfg.defaultScope)
	key := strings.TrimSpace(req.Key)
	fingerprint := strings.TrimSpace(req.Fingerprint)
	token := strings.TrimSpace(req.Token)

	if key == "" {
		return ErrKeyRequired
	}
	if fingerprint == "" {
		return ErrFingerprintRequired
	}
	if token == "" {
		return ErrTokenRequired
	}
	if req.StatusCode <= 0 {
		return ErrInvalidStatusCode
	}

	// Step 2: 提交 completed 结果，写入回放窗口。
	result, err := s.cfg.store.Complete(ctx, StoreCompleteInput{
		Scope:       scope,
		Key:         key,
		Fingerprint: fingerprint,
		Token:       token,
		StatusCode:  req.StatusCode,
		Body:        req.Body,
		Headers:     cloneHeaders(req.Headers),
		ResultTTL:   s.cfg.resultTTL,
		CompletedAt: s.cfg.now().Unix(),
	})
	if err != nil {
		return err
	}

	// Step 3: 标准化结果，避免上层依赖底层枚举。
	switch result {
	case StoreCompleteOK:
		return nil
	case StoreCompleteNotFound:
		return ErrRecordNotFound
	case StoreCompleteDone:
		return ErrAlreadyCompleted
	case StoreCompleteConflict:
		return ErrOwnerMismatch
	default:
		return ErrInvalidStoreState
	}
}

// Abort 释放 processing 状态，通常用于业务失败场景，允许后续重试。
// 核心职责：清理失败请求留下的占位状态，避免长时间阻塞同一幂等键。
// 副作用：会调用 Store 删除 processing 状态（通常是 Redis I/O）。
func (s *Service) Abort(ctx context.Context, req *AbortRequest) error {
	// Step 1: 校验归属字段，防止误删他人请求占位。
	if req == nil {
		return ErrAbortRequestRequired
	}

	scope := normalizeScope(req.Scope, s.cfg.defaultScope)
	key := strings.TrimSpace(req.Key)
	fingerprint := strings.TrimSpace(req.Fingerprint)
	token := strings.TrimSpace(req.Token)

	if key == "" {
		return ErrKeyRequired
	}
	if fingerprint == "" {
		return ErrFingerprintRequired
	}
	if token == "" {
		return ErrTokenRequired
	}

	// Step 2: 删除 processing 记录，释放重试入口。
	result, err := s.cfg.store.Abort(ctx, StoreAbortInput{
		Scope:       scope,
		Key:         key,
		Fingerprint: fingerprint,
		Token:       token,
	})
	if err != nil {
		return err
	}

	// Step 3: 存储层状态映射。
	switch result {
	case StoreAbortDeleted:
		return nil
	case StoreAbortNotFound:
		return ErrRecordNotFound
	case StoreAbortDone:
		return ErrAlreadyCompleted
	case StoreAbortConflict:
		return ErrOwnerMismatch
	default:
		return ErrInvalidStoreState
	}
}

// === 工具方法/助手函数 ===

// normalizeScope 规范化作用域。
// 核心职责：保证每次请求都有稳定 scope，避免空 scope 导致 key 空间混乱。
// 副作用：无。
func normalizeScope(scope string, fallback string) string {
	scope = strings.TrimSpace(scope)
	if scope != "" {
		return scope
	}
	fallback = strings.TrimSpace(fallback)
	if fallback == "" {
		return defaultScope
	}
	return fallback
}

// unixToTime 把 Unix 秒转换为 time.Time。
// 核心职责：统一 0 值语义（0 代表未设置时间）。
// 副作用：无。
func unixToTime(v int64) time.Time {
	if v <= 0 {
		return time.Time{}
	}
	return time.Unix(v, 0)
}

// cloneHeaders 深拷贝 Header map。
// 核心职责：隔离调用方与内部状态，防止 map 引用共享导致数据漂移。
// 副作用：分配新 map。
func cloneHeaders(src map[string]string) map[string]string {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]string, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

// randomHex 生成十六进制随机 token。
// 核心职责：给 processing 状态生成 owner 标识。
// 副作用：读取随机源（I/O）。
func randomHex(randReader io.Reader, size int) (string, error) {
	if size <= 0 {
		size = defaultTokenSize
	}
	buf := make([]byte, size)
	if _, err := io.ReadFull(randReader, buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
