package apisec

import (
	"io"
	"time"
)

// BuildSignedRequest 构造“仅签名”请求（前端侧）。
func BuildSignedRequest(uid int64, userSecret string, endpoint string, params map[string]string) (*Request, error) {
	return buildRequest(uid, userSecret, endpoint, params, ModeSign, time.Now, defaultNonceSize, nil)
}

// BuildEncryptedRequest 构造“加密 + 签名”请求（前端侧）。
func BuildEncryptedRequest(uid int64, userSecret string, endpoint string, params map[string]string) (*Request, error) {
	return buildRequest(uid, userSecret, endpoint, params, ModeEncrypt, time.Now, defaultNonceSize, nil)
}

func buildRequest(
	uid int64,
	userSecret string,
	endpoint string,
	params map[string]string,
	mode Mode,
	nowFn func() time.Time,
	nonceSize int,
	randReader io.Reader,
) (*Request, error) {
	if uid < 0 {
		return nil, ErrInvalidUID
	}
	if userSecret == "" {
		return nil, ErrSecretRequired
	}
	if nonceSize <= 0 {
		nonceSize = defaultNonceSize
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	if randReader == nil {
		randReader = defaultRandReader()
	}

	clean := normalizeParams(params)
	nonce, err := randomHex(randReader, nonceSize)
	if err != nil {
		return nil, err
	}

	req := &Request{
		UID:       uid,
		Timestamp: nowFn().Unix(),
		Nonce:     nonce,
		Endpoint:  endpoint,
		Mode:      mode,
	}

	switch mode {
	case ModeSign:
		req.Params = clean
	case ModeEncrypt:
		cipherText, err := encryptParams(req, userSecret, clean, randReader)
		if err != nil {
			return nil, err
		}
		req.Cipher = cipherText
	default:
		return nil, ErrInvalidMode
	}

	req.Sign = signHex(userSecret, req, clean)
	return req, nil
}
