package apisec

import (
	"context"
	"time"
)

// Mode 定义前后端通信模式。
type Mode string

const (
	// ModeSign 仅签名，不加密参数。
	ModeSign Mode = "sign"
	// ModeEncrypt 参数先加密，再签名。
	ModeEncrypt Mode = "encrypt"
)

// Request 是客户端发送给服务端的安全请求结构。
type Request struct {
	UID       int64             `json:"uid"`
	Timestamp int64             `json:"timestamp"` // Unix 秒
	Nonce     string            `json:"nonce"`
	Endpoint  string            `json:"endpoint,omitempty"`
	Mode      Mode              `json:"mode"`
	Params    map[string]string `json:"params,omitempty"` // ModeSign 使用
	Cipher    string            `json:"cipher,omitempty"` // ModeEncrypt 使用
	Sign      string            `json:"sign"`             // HMAC-SHA256 十六进制字符串
}

// VerifyResult 是服务端验签后的结果。
type VerifyResult struct {
	UID                int64
	Endpoint           string
	Params             map[string]string
	UsedPreviousSecret bool
	SecretExpiresAt    time.Time
	NeedRotateSecret   bool
}

// Session 是登录后返回给客户端的密钥信息。
type Session struct {
	UID         int64
	UserSecret  string
	ExpiresAt   time.Time
	RotateAfter time.Time
	NeedRotate  bool
}

// UserSecretState 是用户 secret 的持久化结构。
type UserSecretState struct {
	UID               int64  `json:"uid"`
	CurrentSecret     string `json:"current_secret"`
	CurrentExpiresAt  int64  `json:"current_expires_at"` // Unix 秒，0 表示永不过期
	PreviousSecret    string `json:"previous_secret,omitempty"`
	PreviousExpiresAt int64  `json:"previous_expires_at,omitempty"` // Unix 秒，0 表示无
	UpdatedAt         int64  `json:"updated_at"`                    // Unix 秒
}

// SecretStore 负责用户密钥持久化。
type SecretStore interface {
	GetUserSecret(ctx context.Context, uid int64) (UserSecretState, error)
	SaveUserSecret(ctx context.Context, state UserSecretState) error
}

// ReplayStore 负责请求防重放。
type ReplayStore interface {
	// MarkSignature 首次写入返回 true；重复写入返回 false。
	MarkSignature(ctx context.Context, signature string, ttl time.Duration) (bool, error)
}

// Store 组合用户密钥与防重放能力。
type Store interface {
	SecretStore
	ReplayStore
}
