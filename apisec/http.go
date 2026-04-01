package apisec

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

const (
	HeaderUID       = "X-ApiSec-Uid"
	HeaderMode      = "X-ApiSec-Mode"
	HeaderNonce     = "X-ApiSec-Nonce"
	HeaderTimestamp = "X-ApiSec-Timestamp"
	HeaderSign      = "X-ApiSec-Sign"
	HeaderCipher    = "X-ApiSec-Cipher"
)

// BuildSignedHeaders 构造 sign 模式的请求头。
func BuildSignedHeaders(uid int64, userSecret string, endpoint string, params map[string]string) (map[string]string, error) {
	req, err := BuildSignedRequest(uid, userSecret, endpoint, params)
	if err != nil {
		return nil, err
	}
	return HeadersFromRequest(req), nil
}

// BuildEncryptedHeaders 构造 encrypt 模式的请求头。
func BuildEncryptedHeaders(uid int64, userSecret string, endpoint string, params map[string]string) (map[string]string, error) {
	req, err := BuildEncryptedRequest(uid, userSecret, endpoint, params)
	if err != nil {
		return nil, err
	}
	return HeadersFromRequest(req), nil
}

// HeadersFromRequest 将 Request 投影到 HTTP Header。
func HeadersFromRequest(req *Request) map[string]string {
	if req == nil {
		return map[string]string{}
	}

	headers := map[string]string{
		HeaderUID:       strconv.FormatInt(req.UID, 10),
		HeaderMode:      string(req.Mode),
		HeaderNonce:     req.Nonce,
		HeaderTimestamp: strconv.FormatInt(req.Timestamp, 10),
		HeaderSign:      req.Sign,
	}
	if req.Cipher != "" {
		headers[HeaderCipher] = req.Cipher
	}
	return headers
}

// ParseRequestFromHTTPHeaders 从 HTTP Header + body 解析 apisec.Request。
// sign 模式下使用 body JSON 作为 Params；encrypt 模式下从 HeaderCipher 读取密文。
func ParseRequestFromHTTPHeaders(r *http.Request, body []byte) (*Request, error) {
	if r == nil {
		return nil, ErrRequestRequired
	}

	uidRaw := strings.TrimSpace(r.Header.Get(HeaderUID))
	if uidRaw == "" {
		return nil, fmt.Errorf("missing required header: %s", HeaderUID)
	}
	uid, err := strconv.ParseInt(uidRaw, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("invalid header %s: %w", HeaderUID, err)
	}

	modeRaw := strings.TrimSpace(r.Header.Get(HeaderMode))
	mode := ModeSign
	if modeRaw != "" {
		mode = Mode(modeRaw)
	}

	nonce := strings.TrimSpace(r.Header.Get(HeaderNonce))
	if nonce == "" {
		return nil, fmt.Errorf("missing required header: %s", HeaderNonce)
	}

	tsRaw := strings.TrimSpace(r.Header.Get(HeaderTimestamp))
	if tsRaw == "" {
		return nil, fmt.Errorf("missing required header: %s", HeaderTimestamp)
	}
	ts, err := strconv.ParseInt(tsRaw, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("invalid header %s: %w", HeaderTimestamp, err)
	}

	sign := strings.TrimSpace(r.Header.Get(HeaderSign))
	if sign == "" {
		return nil, fmt.Errorf("missing required header: %s", HeaderSign)
	}

	endpoint := r.URL.Path
	if endpoint == "" {
		endpoint = "/"
	}

	req := &Request{
		UID:       uid,
		Timestamp: ts,
		Nonce:     nonce,
		Endpoint:  endpoint,
		Mode:      mode,
		Sign:      sign,
	}

	switch mode {
	case ModeSign:
		params, err := ParseBodyParamsJSON(body)
		if err != nil {
			return nil, err
		}
		req.Params = params
	case ModeEncrypt:
		req.Cipher = strings.TrimSpace(r.Header.Get(HeaderCipher))
	default:
		return nil, ErrInvalidMode
	}

	return req, nil
}

// ParseBodyParamsJSON 将 JSON body 转成 sign 模式所需参数。
func ParseBodyParamsJSON(body []byte) (map[string]string, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("request body is empty")
	}

	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()

	var raw map[string]any
	if err := decoder.Decode(&raw); err != nil {
		return nil, fmt.Errorf("invalid json body: %w", err)
	}

	params := make(map[string]string, len(raw))
	for k, v := range raw {
		if strings.TrimSpace(k) == "" || v == nil {
			continue
		}
		param, err := toParamString(v)
		if err != nil {
			return nil, fmt.Errorf("invalid param %s: %w", k, err)
		}
		params[k] = param
	}
	return params, nil
}

func toParamString(v any) (string, error) {
	switch val := v.(type) {
	case string:
		return val, nil
	case json.Number:
		return val.String(), nil
	case bool:
		return strconv.FormatBool(val), nil
	default:
		buf, err := json.Marshal(val)
		if err != nil {
			return "", err
		}
		return string(buf), nil
	}
}
