package apisec

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"time"

	"gitlab.fx696.com/trade/kit/cachex"
)

type secretCandidate struct {
	secret      string
	expiresAt   time.Time
	usePrevious bool
}

// Service 提供用户 secret 管理、验签与防重放能力。
type Service struct {
	cfg *Config
	l1  *cachex.Cache[int64, UserSecretState]
}

// New 创建 apisec 服务。必须通过 WithStore 注入二级存储。
func New(opts ...Option) (*Service, error) {
	cfg := newConfig(opts...)
	if cfg.store == nil {
		return nil, ErrStoreRequired
	}

	cacheOpts := []cachex.Option{
		cachex.WithTTL(cfg.l1CacheTTL),
	}
	if cfg.l1Cleanup > 0 {
		cacheOpts = append(cacheOpts, cachex.WithCleanupInterval(cfg.l1Cleanup))
	}

	return &Service{
		cfg: cfg,
		l1:  cachex.New[int64, UserSecretState](cacheOpts...),
	}, nil
}

// Close 关闭一级缓存后台协程。
func (s *Service) Close() {
	if s == nil || s.l1 == nil {
		return
	}
	s.l1.Close()
}

// IssueSecret 为 uid 生成新 secret，并把旧 secret 保留 1 分钟宽限。
func (s *Service) IssueSecret(ctx context.Context, uid int64) (*Session, error) {
	if uid < 0 {
		return nil, ErrInvalidUID
	}
	if uid == 0 {
		return nil, ErrPublicUIDIssueNotAllow
	}

	now := s.cfg.now()
	secret, err := randomBase64URL(s.cfg.randReader, s.cfg.secretSize)
	if err != nil {
		return nil, err
	}

	newState := UserSecretState{
		UID:              uid,
		CurrentSecret:    secret,
		CurrentExpiresAt: now.Add(s.cfg.secretTTL).Unix(),
		UpdatedAt:        now.Unix(),
	}

	old, err := s.cfg.store.GetUserSecret(ctx, uid)
	if err != nil && !errors.Is(err, ErrSecretNotFound) {
		return nil, err
	}
	if err == nil && old.CurrentSecret != "" {
		newState.PreviousSecret = old.CurrentSecret
		newState.PreviousExpiresAt = now.Add(s.cfg.oldSecretGrace).Unix()
	}

	if err := s.cfg.store.SaveUserSecret(ctx, newState); err != nil {
		return nil, err
	}
	s.l1.Set(uid, newState)
	return s.toSession(newState, now), nil
}

// RotateSecret 是 IssueSecret 的语义化别名。
func (s *Service) RotateSecret(ctx context.Context, uid int64) (*Session, error) {
	return s.IssueSecret(ctx, uid)
}

// GetSession 返回当前用户 secret 状态，用于登录后返回给客户端。
func (s *Service) GetSession(ctx context.Context, uid int64) (*Session, error) {
	if uid < 0 {
		return nil, ErrInvalidUID
	}

	state, err := s.loadUserSecret(ctx, uid, false)
	if err != nil {
		return nil, err
	}

	now := s.cfg.now()
	if !secretAlive(state.CurrentSecret, state.CurrentExpiresAt, now) {
		return nil, ErrSecretExpired
	}
	return s.toSession(state, now), nil
}

// VerifyAndDecode 校验并解析请求参数。
func (s *Service) VerifyAndDecode(ctx context.Context, req *Request) (*VerifyResult, error) {
	if err := validateRequest(req); err != nil {
		return nil, err
	}

	now := s.cfg.now()
	if !timestampValid(now, req.Timestamp, s.cfg.timestampWindow) {
		return nil, ErrTimestampExpired
	}

	result, err := s.verifyWithCache(ctx, req, now, false)
	if err == nil {
		return result, nil
	}
	if !errors.Is(err, ErrInvalidSign) && !errors.Is(err, ErrInvalidCiphertext) {
		return nil, err
	}

	// L1 可能过期，回源重试一次。
	return s.verifyWithCache(ctx, req, now, true)
}

func (s *Service) verifyWithCache(ctx context.Context, req *Request, now time.Time, forceReload bool) (*VerifyResult, error) {
	state, err := s.loadUserSecret(ctx, req.UID, forceReload)
	if err != nil {
		return nil, err
	}

	candidates := candidatesOf(state, now)
	if len(candidates) == 0 {
		return nil, ErrSecretExpired
	}

	var decryptedOnce bool
	for _, c := range candidates {
		params, err := readParams(req, c.secret)
		if err != nil {
			if errors.Is(err, ErrInvalidCiphertext) {
				continue
			}
			return nil, err
		}
		decryptedOnce = true

		if !verifySign(c.secret, req, params) {
			continue
		}

		ok, err := s.cfg.store.MarkSignature(ctx, req.Sign, s.replayTTL(now, req.Timestamp))
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, ErrDuplicateRequest
		}

		return &VerifyResult{
			UID:                req.UID,
			Endpoint:           req.Endpoint,
			Params:             params,
			UsedPreviousSecret: c.usePrevious,
			SecretExpiresAt:    c.expiresAt,
			NeedRotateSecret:   c.usePrevious || needRotate(c.expiresAt, now, s.cfg.rotateBefore),
		}, nil
	}

	if req.Mode == ModeEncrypt && !decryptedOnce {
		return nil, ErrInvalidCiphertext
	}
	return nil, ErrInvalidSign
}

func (s *Service) loadUserSecret(ctx context.Context, uid int64, forceReload bool) (UserSecretState, error) {
	if uid < 0 {
		return UserSecretState{}, ErrInvalidUID
	}

	if uid == 0 && s.cfg.publicUserSecret != "" {
		return UserSecretState{
			UID:              0,
			CurrentSecret:    s.cfg.publicUserSecret,
			CurrentExpiresAt: 0,
			UpdatedAt:        s.cfg.now().Unix(),
		}, nil
	}

	if !forceReload {
		if state, ok := s.l1.Get(uid); ok {
			return state, nil
		}
	} else {
		s.l1.Delete(uid)
	}

	state, err := s.cfg.store.GetUserSecret(ctx, uid)
	if err != nil {
		return UserSecretState{}, err
	}
	s.l1.Set(uid, state)
	return state, nil
}

func (s *Service) replayTTL(now time.Time, ts int64) time.Duration {
	reqTime := time.Unix(ts, 0)
	delta := now.Sub(reqTime)
	if delta < 0 {
		delta = -delta
	}

	ttl := s.cfg.timestampWindow - delta
	if ttl <= 0 {
		return time.Second
	}
	return ttl
}

func (s *Service) toSession(state UserSecretState, now time.Time) *Session {
	expiresAt := unixToTime(state.CurrentExpiresAt)
	session := &Session{
		UID:        state.UID,
		UserSecret: state.CurrentSecret,
		ExpiresAt:  expiresAt,
	}
	if !expiresAt.IsZero() {
		session.RotateAfter = expiresAt.Add(-s.cfg.rotateBefore)
		session.NeedRotate = needRotate(expiresAt, now, s.cfg.rotateBefore)
	}
	return session
}

func readParams(req *Request, secret string) (map[string]string, error) {
	switch req.Mode {
	case ModeSign:
		return normalizeParams(req.Params), nil
	case ModeEncrypt:
		return decryptParams(req, secret)
	default:
		return nil, ErrInvalidMode
	}
}

func candidatesOf(state UserSecretState, now time.Time) []secretCandidate {
	out := make([]secretCandidate, 0, 2)
	if secretAlive(state.CurrentSecret, state.CurrentExpiresAt, now) {
		out = append(out, secretCandidate{
			secret:    state.CurrentSecret,
			expiresAt: unixToTime(state.CurrentExpiresAt),
		})
	}
	if secretAlive(state.PreviousSecret, state.PreviousExpiresAt, now) {
		out = append(out, secretCandidate{
			secret:      state.PreviousSecret,
			expiresAt:   unixToTime(state.PreviousExpiresAt),
			usePrevious: true,
		})
	}
	return out
}

func secretAlive(secret string, expiresAt int64, now time.Time) bool {
	if secret == "" {
		return false
	}
	if expiresAt == 0 {
		return true
	}
	return now.Unix() <= expiresAt
}

func unixToTime(v int64) time.Time {
	if v <= 0 {
		return time.Time{}
	}
	return time.Unix(v, 0)
}

func needRotate(expiresAt time.Time, now time.Time, rotateBefore time.Duration) bool {
	if expiresAt.IsZero() {
		return false
	}
	if rotateBefore <= 0 {
		return false
	}
	return expiresAt.Sub(now) <= rotateBefore
}

func timestampValid(now time.Time, ts int64, window time.Duration) bool {
	if ts <= 0 || window <= 0 {
		return false
	}
	d := now.Sub(time.Unix(ts, 0))
	if d < 0 {
		d = -d
	}
	return d <= window
}

func validateRequest(req *Request) error {
	if req == nil {
		return ErrRequestRequired
	}
	if req.UID < 0 {
		return ErrInvalidUID
	}
	if req.Timestamp <= 0 {
		return ErrTimestampRequired
	}
	if req.Nonce == "" {
		return ErrNonceRequired
	}
	if req.Sign == "" {
		return ErrSignRequired
	}
	switch req.Mode {
	case ModeSign:
		return nil
	case ModeEncrypt:
		if req.Cipher == "" {
			return ErrCiphertextRequired
		}
		return nil
	default:
		return ErrInvalidMode
	}
}

func randomHex(randReader io.Reader, size int) (string, error) {
	if size <= 0 {
		size = defaultNonceSize
	}
	buf := make([]byte, size)
	if _, err := io.ReadFull(randReader, buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func randomBase64URL(randReader io.Reader, size int) (string, error) {
	if size <= 0 {
		size = defaultSecretSize
	}
	buf := make([]byte, size)
	if _, err := io.ReadFull(randReader, buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func defaultRandReader() io.Reader {
	return rand.Reader
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func clampTTL(ttl time.Duration) time.Duration {
	if ttl <= 0 {
		return time.Second
	}
	if ttl > time.Duration(math.MaxInt32)*time.Second {
		return time.Duration(math.MaxInt32) * time.Second
	}
	return ttl
}
