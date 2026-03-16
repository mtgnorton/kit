package apisec

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

const defaultRedisStorePrefix = "apisec"

var ErrRedisClientRequired = errors.New("apisec: redis client is required")

// RedisStoreOption 配置 RedisStore。
type RedisStoreOption func(*redisStoreConfig)

type redisStoreConfig struct {
	keyPrefix string
}

func newRedisStoreConfig(opts ...RedisStoreOption) *redisStoreConfig {
	cfg := &redisStoreConfig{
		keyPrefix: defaultRedisStorePrefix,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(cfg)
		}
	}
	return cfg
}

// WithRedisStoreKeyPrefix 设置 redis key 前缀，默认 apisec。
func WithRedisStoreKeyPrefix(prefix string) RedisStoreOption {
	return func(c *redisStoreConfig) {
		prefix = strings.TrimSpace(prefix)
		if prefix != "" {
			c.keyPrefix = prefix
		}
	}
}

// RedisStore 是默认二级存储实现。
type RedisStore struct {
	client    redis.Cmdable
	keyPrefix string
}

// NewRedisStore 创建默认 Redis 存储实现。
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

// GetUserSecret 读取用户 secret 状态。
func (s *RedisStore) GetUserSecret(ctx context.Context, uid int64) (UserSecretState, error) {
	raw, err := s.client.Get(ctx, s.userSecretKey(uid)).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return UserSecretState{}, ErrSecretNotFound
		}
		return UserSecretState{}, err
	}

	var state UserSecretState
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		return UserSecretState{}, err
	}
	return state, nil
}

// SaveUserSecret 保存用户 secret 状态。
func (s *RedisStore) SaveUserSecret(ctx context.Context, state UserSecretState) error {
	payload, err := json.Marshal(state)
	if err != nil {
		return err
	}

	ttl := s.secretTTL(state)
	return s.client.Set(ctx, s.userSecretKey(state.UID), payload, ttl).Err()
}

// MarkSignature 标记签名并设置 TTL；重复标记返回 false。
func (s *RedisStore) MarkSignature(ctx context.Context, signature string, ttl time.Duration) (bool, error) {
	ok, err := s.client.SetNX(ctx, s.signatureKey(signature), "1", clampTTL(ttl)).Result()
	if err != nil {
		return false, err
	}
	return ok, nil
}

func (s *RedisStore) userSecretKey(uid int64) string {
	return s.keyPrefix + ":secret:" + strconvI64(uid)
}

func (s *RedisStore) signatureKey(sign string) string {
	return s.keyPrefix + ":sign:" + sign
}

func (s *RedisStore) secretTTL(state UserSecretState) time.Duration {
	expireAt := maxInt64(state.CurrentExpiresAt, state.PreviousExpiresAt)
	if expireAt <= 0 {
		return 0
	}
	base := time.Until(time.Unix(expireAt, 0))
	return clampTTL(base + time.Minute)
}

func strconvI64(v int64) string {
	return strconv.FormatInt(v, 10)
}
