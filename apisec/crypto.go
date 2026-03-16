package apisec

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

func signHex(secret string, req *Request, params map[string]string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(signBase(req, params)))
	return hex.EncodeToString(mac.Sum(nil))
}

func verifySign(secret string, req *Request, params map[string]string) bool {
	expect := signHex(secret, req, params)
	return hmac.Equal([]byte(expect), []byte(req.Sign))
}

func signBase(req *Request, params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k, v := range params {
		if k == "" || v == "" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)

	parts := make([]string, 0, len(keys)+5)
	parts = append(parts,
		"uid="+strconv.FormatInt(req.UID, 10),
		"timestamp="+strconv.FormatInt(req.Timestamp, 10),
		"nonce="+url.QueryEscape(req.Nonce),
		"mode="+url.QueryEscape(string(req.Mode)),
		"endpoint="+url.QueryEscape(req.Endpoint),
	)

	for _, key := range keys {
		parts = append(parts, url.QueryEscape(key)+"="+url.QueryEscape(params[key]))
	}
	return strings.Join(parts, "&")
}

func deriveKey(uid int64, secret string) []byte {
	sum := sha256.Sum256([]byte(strconv.FormatInt(uid, 10) + ":" + secret))
	return sum[:]
}

func encryptParams(req *Request, secret string, params map[string]string, randReader io.Reader) (string, error) {
	block, err := aes.NewCipher(deriveKey(req.UID, secret))
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}

	encNonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(randReader, encNonce); err != nil {
		return "", err
	}

	plain, err := json.Marshal(params)
	if err != nil {
		return "", err
	}
	ciphertext := gcm.Seal(nil, encNonce, plain, buildAAD(req))
	merged := append(encNonce, ciphertext...)
	return base64.RawURLEncoding.EncodeToString(merged), nil
}

func decryptParams(req *Request, secret string) (map[string]string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(req.Cipher)
	if err != nil {
		return nil, ErrInvalidCiphertext
	}

	block, err := aes.NewCipher(deriveKey(req.UID, secret))
	if err != nil {
		return nil, ErrInvalidCiphertext
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, ErrInvalidCiphertext
	}

	nonceSize := gcm.NonceSize()
	if len(raw) <= nonceSize {
		return nil, ErrInvalidCiphertext
	}

	encNonce := raw[:nonceSize]
	ciphertext := raw[nonceSize:]
	plain, err := gcm.Open(nil, encNonce, ciphertext, buildAAD(req))
	if err != nil {
		return nil, ErrInvalidCiphertext
	}

	var params map[string]string
	if err := json.Unmarshal(plain, &params); err != nil {
		return nil, ErrInvalidCiphertext
	}
	return normalizeParams(params), nil
}

func buildAAD(req *Request) []byte {
	return []byte(fmt.Sprintf(
		"%d|%d|%s|%s|%s",
		req.UID,
		req.Timestamp,
		req.Nonce,
		req.Mode,
		req.Endpoint,
	))
}

func normalizeParams(params map[string]string) map[string]string {
	if len(params) == 0 {
		return map[string]string{}
	}
	dst := make(map[string]string, len(params))
	for k, v := range params {
		if k == "" || v == "" {
			continue
		}
		dst[k] = v
	}
	return dst
}
