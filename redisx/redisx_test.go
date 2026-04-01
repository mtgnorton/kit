package redisx

import (
	"context"
	"errors"
	"testing"
	"time"

	"gitlab.fx696.com/trade/kit/loglevel"
)

type testLogger struct{}

func (testLogger) Log(_ context.Context, _ loglevel.Level, _ string, _ LogFields) {}

func TestNewConfigDefaults(t *testing.T) {
	cfg := newConfig()

	if cfg.addr != "" {
		t.Fatalf("addr default should be empty, got %q", cfg.addr)
	}
	if cfg.slowThreshold != defaultSlowThreshold {
		t.Fatalf("slowThreshold default mismatch: got %v want %v", cfg.slowThreshold, defaultSlowThreshold)
	}
	if cfg.pingTimeout != defaultPingTimeout {
		t.Fatalf("pingTimeout default mismatch: got %v want %v", cfg.pingTimeout, defaultPingTimeout)
	}
	if _, ok := cfg.logger.(NoopLogger); !ok {
		t.Fatalf("logger default should be NoopLogger, got %T", cfg.logger)
	}
	if cfg.loggerCaller {
		t.Fatal("loggerCaller default should be false")
	}
}

func TestNewConfigWithOptions(t *testing.T) {
	logger := testLogger{}
	metrics := MetricsFunc(func(_ context.Context, _ string, _ time.Duration, _ error) {})

	cfg := newConfig(
		WithAddr(" 127.0.0.1:6379 "),
		WithUsername("u"),
		WithPassword("p"),
		WithDB(2),
		WithMaxRetries(3),
		WithSlowThreshold(250*time.Millisecond),
		WithPingTimeout(5*time.Second),
		WithLogger(logger),
		WithLoggerCaller(true),
		WithMetrics(metrics),
	)

	if cfg.addr != "127.0.0.1:6379" {
		t.Fatalf("addr mismatch: %q", cfg.addr)
	}
	if cfg.username != "u" {
		t.Fatalf("username mismatch: %q", cfg.username)
	}
	if cfg.password != "p" {
		t.Fatalf("password mismatch: %q", cfg.password)
	}
	if cfg.db != 2 {
		t.Fatalf("db mismatch: %d", cfg.db)
	}
	if cfg.maxRetries != 3 {
		t.Fatalf("maxRetries mismatch: %d", cfg.maxRetries)
	}
	if cfg.slowThreshold != 250*time.Millisecond {
		t.Fatalf("slowThreshold mismatch: %v", cfg.slowThreshold)
	}
	if cfg.pingTimeout != 5*time.Second {
		t.Fatalf("pingTimeout mismatch: %v", cfg.pingTimeout)
	}
	if cfg.logger != logger {
		t.Fatalf("logger mismatch")
	}
	if !cfg.loggerCaller {
		t.Fatal("loggerCaller should be true")
	}
	if cfg.metrics == nil {
		t.Fatalf("metrics should not be nil")
	}
}

func TestWithNonPositiveDurationKeepsDefault(t *testing.T) {
	cfg := newConfig(
		WithSlowThreshold(0),
		WithPingTimeout(-1),
		WithLogger(nil),
	)

	if cfg.slowThreshold != defaultSlowThreshold {
		t.Fatalf("slowThreshold should keep default, got %v", cfg.slowThreshold)
	}
	if cfg.pingTimeout != defaultPingTimeout {
		t.Fatalf("pingTimeout should keep default, got %v", cfg.pingTimeout)
	}
	if _, ok := cfg.logger.(NoopLogger); !ok {
		t.Fatalf("logger should keep default NoopLogger, got %T", cfg.logger)
	}
}

func TestNewRedisClientAddrRequired(t *testing.T) {
	_, err := NewRedisClient()
	if !errors.Is(err, ErrAddrRequired) {
		t.Fatalf("expected ErrAddrRequired, got %v", err)
	}
}

func TestWithRuntimeFieldsLoggerCallerDisabled(t *testing.T) {
	fields := withRuntimeFields(context.Background(), LogFields{Command: "GET"}, false)
	if fields.Caller != "" {
		t.Fatalf("caller = %q, want empty", fields.Caller)
	}
}
