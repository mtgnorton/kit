package apisec

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBuildSignedHeadersAndParseFromHTTP(t *testing.T) {
	endpoint := "/v1/order/create"
	params := map[string]string{
		"amount": "10",
		"ok":     "true",
	}

	headers, err := BuildSignedHeaders(1001, "secret-1001", endpoint, params)
	if err != nil {
		t.Fatalf("BuildSignedHeaders() error = %v", err)
	}

	body := `{"amount":10,"ok":true}`
	req := httptest.NewRequest(http.MethodPost, "http://example.com"+endpoint, strings.NewReader(body))
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	parsed, err := ParseRequestFromHTTPHeaders(req, []byte(body))
	if err != nil {
		t.Fatalf("ParseRequestFromHTTPHeaders() error = %v", err)
	}
	if parsed.UID != 1001 {
		t.Fatalf("UID = %d, want 1001", parsed.UID)
	}
	if parsed.Mode != ModeSign {
		t.Fatalf("Mode = %s, want %s", parsed.Mode, ModeSign)
	}
	if parsed.Endpoint != endpoint {
		t.Fatalf("Endpoint = %s, want %s", parsed.Endpoint, endpoint)
	}
	if parsed.Params["amount"] != "10" {
		t.Fatalf("amount = %q, want %q", parsed.Params["amount"], "10")
	}
	if parsed.Params["ok"] != "true" {
		t.Fatalf("ok = %q, want %q", parsed.Params["ok"], "true")
	}
	if !verifySign("secret-1001", parsed, parsed.Params) {
		t.Fatalf("verifySign() = false, want true")
	}
}

func TestParseRequestFromHTTPHeadersEncrypt(t *testing.T) {
	endpoint := "/v1/order/encrypt"
	headers, err := BuildEncryptedHeaders(2001, "secret-2001", endpoint, map[string]string{
		"amount": "99.8",
	})
	if err != nil {
		t.Fatalf("BuildEncryptedHeaders() error = %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "http://example.com"+endpoint, strings.NewReader(`{}`))
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	parsed, err := ParseRequestFromHTTPHeaders(req, []byte(`{}`))
	if err != nil {
		t.Fatalf("ParseRequestFromHTTPHeaders() error = %v", err)
	}
	if parsed.Mode != ModeEncrypt {
		t.Fatalf("Mode = %s, want %s", parsed.Mode, ModeEncrypt)
	}
	if parsed.Cipher == "" {
		t.Fatalf("Cipher should not be empty")
	}
}

func TestParseRequestFromHTTPHeadersInvalidMode(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "http://example.com/v1/order/create", strings.NewReader(`{"amount":10}`))
	req.Header.Set(HeaderUID, "1")
	req.Header.Set(HeaderMode, "unknown")
	req.Header.Set(HeaderNonce, "n1")
	req.Header.Set(HeaderTimestamp, "1710000000")
	req.Header.Set(HeaderSign, "deadbeef")

	_, err := ParseRequestFromHTTPHeaders(req, []byte(`{"amount":10}`))
	if err == nil {
		t.Fatalf("ParseRequestFromHTTPHeaders() error = nil")
	}
}

func TestParseBodyParamsJSON(t *testing.T) {
	params, err := ParseBodyParamsJSON([]byte(`{"amount":10,"ok":true,"tags":["a","b"],"meta":{"x":1}}`))
	if err != nil {
		t.Fatalf("ParseBodyParamsJSON() error = %v", err)
	}
	if params["amount"] != "10" {
		t.Fatalf("amount = %q, want %q", params["amount"], "10")
	}
	if params["ok"] != "true" {
		t.Fatalf("ok = %q, want %q", params["ok"], "true")
	}
	if params["tags"] != `["a","b"]` {
		t.Fatalf("tags = %q, want %q", params["tags"], `["a","b"]`)
	}
	if params["meta"] != `{"x":1}` {
		t.Fatalf("meta = %q, want %q", params["meta"], `{"x":1}`)
	}
}
