/*
核心功能：集中定义 idempotency 模块的稳定错误语义。
系统定位：
  - Service/RedisStore 产出这些错误。
  - 上层 Handler 通过 errors.Is 进行状态码映射（如 409/404/422）。

调用链：业务请求 → [idempotency/errors]（由 Service/Store 返回）→ API 响应层。
输入/输出：无输入；输出为模块级错误常量。
*/
package idempotency

import "errors"

// === 初始化与依赖错误 ===

var (
	ErrStoreRequired       = errors.New("idempotency: store is required")
	ErrRedisClientRequired = errors.New("idempotency: redis client is required")

	// === 请求校验错误 ===

	ErrAcquireRequestRequired  = errors.New("idempotency: acquire request is required")
	ErrCompleteRequestRequired = errors.New("idempotency: complete request is required")
	ErrAbortRequestRequired    = errors.New("idempotency: abort request is required")

	ErrKeyRequired         = errors.New("idempotency: key is required")
	ErrFingerprintRequired = errors.New("idempotency: fingerprint is required")
	ErrTokenRequired       = errors.New("idempotency: token is required")
	ErrInvalidStatusCode   = errors.New("idempotency: status code must be > 0")

	// === 幂等状态机错误 ===

	ErrRequestInProgress = errors.New("idempotency: request is processing")
	ErrKeyConflict       = errors.New("idempotency: key is used by another request")
	ErrRecordNotFound    = errors.New("idempotency: record not found")
	ErrAlreadyCompleted  = errors.New("idempotency: request already completed")
	ErrOwnerMismatch     = errors.New("idempotency: key is owned by another request")

	// === 存储协议错误 ===

	ErrInvalidStoreState = errors.New("idempotency: invalid store state")
)
