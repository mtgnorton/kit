/*
核心功能：提供基于 Redis 的 Store 默认实现，保证 Acquire/Complete/Abort 状态流转的原子性。
系统定位：Service 的持久化后端，被 Service 调用；依赖 redis.Cmdable 执行 Lua 脚本。
调用链：Handler → [idempotency.Service] → [idempotency.RedisStore] → Redis。
输入/输出：
  - 输入：StoreAcquireInput/StoreCompleteInput/StoreAbortInput。
  - 输出：Store*Outcome 枚举，供 Service 映射为业务错误。
  - 配置语义：keyPrefix 默认为 idempotency，用于隔离不同业务线键空间。
*/
package idempotency

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// === 默认值与 Lua 脚本 ===

const defaultRedisStorePrefix = "idempotency"

// acquireLua 负责“首次占位 + 冲突判断 + 回放读取”。
// 业务语义：
// 1) key 不存在：写入 processing，返回 started。
// 2) key 存在且 fingerprint 不同：返回 conflict。
// 3) key 存在且已完成：返回 replay + 原始记录。
// 4) 其余：返回 processing。
const acquireLua = `
local key = KEYS[1]
local fingerprint = ARGV[1]
local token = ARGV[2]
local ttl = tonumber(ARGV[3])
local now = tonumber(ARGV[4])

local raw = redis.call("GET", key)
if not raw then
  local payload = cjson.encode({
    status = "processing",
    fingerprint = fingerprint,
    token = token,
    updated_at = now
  })
  redis.call("SET", key, payload, "EX", ttl)
  return {"started"}
end

local ok, data = pcall(cjson.decode, raw)
if not ok then
  return {"error"}
end

if data["fingerprint"] ~= fingerprint then
  return {"conflict"}
end

if data["status"] == "done" then
  return {"replay", raw}
end

return {"processing"}
`

// completeLua 负责“processing -> done”原子提交。
// 业务语义：
// 1) not_found：key 不存在。
// 2) done：已经提交过。
// 3) conflict：owner token 或 fingerprint 不匹配。
// 4) ok：成功写入 completed 数据并刷新 TTL。
const completeLua = `
local key = KEYS[1]
local fingerprint = ARGV[1]
local token = ARGV[2]
local payload = ARGV[3]
local ttl = tonumber(ARGV[4])

local raw = redis.call("GET", key)
if not raw then
  return {"not_found"}
end

local ok, data = pcall(cjson.decode, raw)
if not ok then
  return {"error"}
end

if data["status"] == "done" then
  return {"done"}
end

if data["fingerprint"] ~= fingerprint then
  return {"conflict"}
end

if data["token"] ~= token then
  return {"conflict"}
end

redis.call("SET", key, payload, "EX", ttl)
return {"ok"}
`

// abortLua 负责在业务失败时删除 processing 占位。
// 业务语义：
// 1) not_found：key 不存在。
// 2) done：已完成，不允许回滚。
// 3) conflict：owner token 或 fingerprint 不匹配。
// 4) deleted：processing 占位被释放。
const abortLua = `
local key = KEYS[1]
local fingerprint = ARGV[1]
local token = ARGV[2]

local raw = redis.call("GET", key)
if not raw then
  return {"not_found"}
end

local ok, data = pcall(cjson.decode, raw)
if not ok then
  return {"error"}
end

if data["status"] == "done" then
  return {"done"}
end

if data["fingerprint"] ~= fingerprint then
  return {"conflict"}
end

if data["token"] ~= token then
  return {"conflict"}
end

redis.call("DEL", key)
return {"deleted"}
`

// === 配置模型 ===

// RedisStoreOption 配置 RedisStore。
type RedisStoreOption func(*redisStoreConfig)

type redisStoreConfig struct {
	keyPrefix string
}

// newRedisStoreConfig 生成 RedisStore 配置。
// 核心职责：合并默认值与外部 Option。
// 副作用：无外部 I/O；会修改 cfg 指针字段。
func newRedisStoreConfig(opts ...RedisStoreOption) *redisStoreConfig {
	cfg := &redisStoreConfig{keyPrefix: defaultRedisStorePrefix}
	for _, opt := range opts {
		if opt != nil {
			opt(cfg)
		}
	}
	return cfg
}

// WithRedisStoreKeyPrefix 设置 Redis key 前缀，默认 idempotency。
// 核心职责：隔离不同业务线或环境的幂等键空间。
// 副作用：修改 redisStoreConfig.keyPrefix。
func WithRedisStoreKeyPrefix(prefix string) RedisStoreOption {
	return func(c *redisStoreConfig) {
		prefix = strings.TrimSpace(prefix)
		if prefix != "" {
			c.keyPrefix = prefix
		}
	}
}

// === 核心数据结构 ===

// RedisStore 是默认 Redis 存储实现。
type RedisStore struct {
	client    redis.Cmdable
	keyPrefix string
}

var (
	_ Store = (*RedisStore)(nil)
)

// === 导出入口 ===

// NewRedisStore 创建默认 Redis 存储实现。
// 核心职责：绑定 Redis 客户端与 keyPrefix。
// 副作用：无网络 I/O；只做参数校验和对象构造。
func NewRedisStore(client redis.Cmdable, opts ...RedisStoreOption) (*RedisStore, error) {
	if client == nil {
		return nil, ErrRedisClientRequired
	}
	cfg := newRedisStoreConfig(opts...)
	return &RedisStore{
		client:    client,
		keyPrefix: cfg.keyPrefix,
	}, nil
}

// === Store 接口实现 ===

// Acquire 尝试写入 processing 状态，或读取现有状态。
// 核心职责：在 Redis 中原子判定 started/processing/replay/conflict。
// 副作用：执行 Redis Eval（网络 I/O）。
func (s *RedisStore) Acquire(ctx context.Context, in StoreAcquireInput) (*StoreAcquireResult, error) {
	key := s.recordKey(in.Scope, in.Key)

	// Step 1: 通过 Lua 原子执行判定，避免并发请求在 GET+SET 之间竞态。
	res, err := s.client.Eval(ctx, acquireLua, []string{key},
		in.Fingerprint,
		in.Token,
		int(clampTTL(in.ProcessingTTL).Seconds()),
		in.NowUnix,
	).Result()
	if err != nil {
		return nil, err
	}

	// Step 2: 解析 Redis 回包。
	items, err := asArray(res)
	if err != nil || len(items) == 0 {
		return nil, ErrInvalidStoreState
	}

	status, ok := asString(items[0])
	if !ok {
		return nil, ErrInvalidStoreState
	}

	// Step 3: 把 Lua 状态映射成 StoreAcquireResult。
	switch status {
	case string(StoreAcquireStarted):
		return &StoreAcquireResult{Outcome: StoreAcquireStarted}, nil
	case string(StoreAcquireProcessing):
		return &StoreAcquireResult{Outcome: StoreAcquireProcessing}, nil
	case string(StoreAcquireConflict):
		return &StoreAcquireResult{Outcome: StoreAcquireConflict}, nil
	case string(StoreAcquireReplay):
		// [防御点] replay 分支必须带原始记录，否则无法给上层回放完整响应。
		if len(items) < 2 {
			return nil, ErrInvalidStoreState
		}
		raw, ok := asString(items[1])
		if !ok {
			return nil, ErrInvalidStoreState
		}
		record, err := decodeRedisRecord(raw)
		if err != nil {
			return nil, err
		}
		return &StoreAcquireResult{
			Outcome: StoreAcquireReplay,
			Replay: StoredReplay{
				StatusCode:  record.StatusCode,
				Body:        record.Body,
				Headers:     cloneHeaders(record.Headers),
				CompletedAt: record.CompletedAt,
			},
		}, nil
	default:
		return nil, ErrInvalidStoreState
	}
}

// Complete 把 processing 状态提交为 completed。
// 核心职责：以 token+fingerprint 作为归属校验条件，原子提交回放数据。
// 副作用：执行 Redis Eval（网络 I/O）。
func (s *RedisStore) Complete(ctx context.Context, in StoreCompleteInput) (StoreCompleteOutcome, error) {
	// Step 1: 先构建写入 Redis 的 done 记录。
	record := redisRecord{
		Status:      "done",
		Fingerprint: in.Fingerprint,
		StatusCode:  in.StatusCode,
		Body:        in.Body,
		Headers:     cloneHeaders(in.Headers),
		CompletedAt: in.CompletedAt,
		UpdatedAt:   in.CompletedAt,
	}
	payload, err := json.Marshal(record)
	if err != nil {
		return "", err
	}

	// Step 2: 通过 Lua 原子完成状态转移。
	key := s.recordKey(in.Scope, in.Key)
	res, err := s.client.Eval(ctx, completeLua, []string{key},
		in.Fingerprint,
		in.Token,
		payload,
		int(clampTTL(in.ResultTTL).Seconds()),
	).Result()
	if err != nil {
		return "", err
	}

	// Step 3: 解析并映射状态。
	items, err := asArray(res)
	if err != nil || len(items) == 0 {
		return "", ErrInvalidStoreState
	}
	status, ok := asString(items[0])
	if !ok {
		return "", ErrInvalidStoreState
	}

	switch status {
	case string(StoreCompleteOK):
		return StoreCompleteOK, nil
	case string(StoreCompleteNotFound):
		return StoreCompleteNotFound, nil
	case string(StoreCompleteDone):
		return StoreCompleteDone, nil
	case string(StoreCompleteConflict):
		return StoreCompleteConflict, nil
	default:
		return "", ErrInvalidStoreState
	}
}

// Abort 删除 processing 状态，允许后续重新执行。
// 核心职责：对失败请求做“可重试清理”。
// 副作用：执行 Redis Eval（网络 I/O）。
func (s *RedisStore) Abort(ctx context.Context, in StoreAbortInput) (StoreAbortOutcome, error) {
	key := s.recordKey(in.Scope, in.Key)

	// Step 1: Lua 原子删除 processing 占位，避免误删 done 状态。
	res, err := s.client.Eval(ctx, abortLua, []string{key},
		in.Fingerprint,
		in.Token,
	).Result()
	if err != nil {
		return "", err
	}

	// Step 2: 解析并映射状态。
	items, err := asArray(res)
	if err != nil || len(items) == 0 {
		return "", ErrInvalidStoreState
	}
	status, ok := asString(items[0])
	if !ok {
		return "", ErrInvalidStoreState
	}

	switch status {
	case string(StoreAbortDeleted):
		return StoreAbortDeleted, nil
	case string(StoreAbortNotFound):
		return StoreAbortNotFound, nil
	case string(StoreAbortDone):
		return StoreAbortDone, nil
	case string(StoreAbortConflict):
		return StoreAbortConflict, nil
	default:
		return "", ErrInvalidStoreState
	}
}

// === Redis 记录模型与工具函数 ===

// recordKey 生成 Redis 存储键。
// 核心职责：把 scope+key 映射到可读 key 空间。
// 副作用：无。
func (s *RedisStore) recordKey(scope string, key string) string {
	return fmt.Sprintf("%s:item:%s:%s", s.keyPrefix, scope, key)
}

type redisRecord struct {
	Status      string            `json:"status"`
	Fingerprint string            `json:"fingerprint"`
	Token       string            `json:"token,omitempty"`
	StatusCode  int               `json:"status_code,omitempty"`
	Body        string            `json:"body,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	CompletedAt int64             `json:"completed_at,omitempty"`
	UpdatedAt   int64             `json:"updated_at"`
}

// decodeRedisRecord 反序列化 Redis 记录。
// 核心职责：把 JSON payload 解析成强类型结构。
// 副作用：无外部 I/O。
func decodeRedisRecord(raw string) (*redisRecord, error) {
	var record redisRecord
	if err := json.Unmarshal([]byte(raw), &record); err != nil {
		return nil, ErrInvalidStoreState
	}
	return &record, nil
}

// asArray 将 Eval 返回值断言为数组。
// 核心职责：统一处理 go-redis 的动态返回类型。
// 副作用：无。
func asArray(v any) ([]any, error) {
	if v == nil {
		return nil, ErrInvalidStoreState
	}
	arr, ok := v.([]any)
	if !ok {
		return nil, ErrInvalidStoreState
	}
	return arr, nil
}

// asString 将 Eval 元素转换为字符串。
// 核心职责：屏蔽 string/[]byte/int64 的返回差异。
// 副作用：无。
func asString(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case []byte:
		return string(x), true
	case int64:
		return strconv.FormatInt(x, 10), true
	default:
		return "", false
	}
}

// clampTTL 约束 TTL 到 Redis 可接受区间。
// 核心职责：防止负值/极大值 TTL 破坏脚本语义。
// 副作用：无。
func clampTTL(ttl time.Duration) time.Duration {
	if ttl <= 0 {
		return time.Second
	}
	if ttl > time.Duration(math.MaxInt32)*time.Second {
		return time.Duration(math.MaxInt32) * time.Second
	}
	return ttl
}
