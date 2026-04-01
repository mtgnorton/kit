package apiresp_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"gitlab.fx696.com/trade/kit/apiresp"
)

func TestRendererWithLoggerCaller(t *testing.T) {
	var event apiresp.LogEvent

	renderer := apiresp.NewRenderer(
		apiresp.WithLoggerCaller(true),
		apiresp.WithLogger(func(_ context.Context, e apiresp.LogEvent) {
			event = e
		}),
	)

	status, resp := apiresp.Result(renderer, context.Background(), "ok", nil)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want %d", status, http.StatusOK)
	}
	if resp.Code != 0 {
		t.Fatalf("code = %d, want 0", resp.Code)
	}
	if event.Caller == "" {
		t.Fatal("logger caller should not be empty")
	}
	if !strings.Contains(event.Caller, "logger_caller_external_test.go:") {
		t.Fatalf("caller = %q, want file %q", event.Caller, "logger_caller_external_test.go")
	}
}
