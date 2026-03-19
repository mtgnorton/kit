package gormx

import (
	"context"
	"testing"
	"time"

	"gitlab.fx696.com/trade/kit/loglevel"
	oteltrace "go.opentelemetry.io/otel/trace"
	gormlogger "gorm.io/gorm/logger"
)

type testContextLogger struct {
	level  loglevel.Level
	msg    string
	fields LogFields
}

func (l *testContextLogger) Log(_ context.Context, level loglevel.Level, msg string, fields LogFields) {
	l.level = level
	l.msg = msg
	l.fields = fields
}

func TestLoggerAdapterTraceIncludesTraceFields(t *testing.T) {
	rec := &testContextLogger{}
	adapter := NewLoggerAdapter(rec, WithLogLevel(gormlogger.Info))

	traceID := oteltrace.TraceID{1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1}
	spanID := oteltrace.SpanID{2, 2, 2, 2, 2, 2, 2, 2}
	spanCtx := oteltrace.NewSpanContext(oteltrace.SpanContextConfig{
		TraceID: traceID,
		SpanID:  spanID,
	})
	ctx := oteltrace.ContextWithSpanContext(context.Background(), spanCtx)

	adapter.Trace(ctx, time.Now().Add(-10*time.Millisecond), func() (string, int64) {
		return "SELECT 1", 1
	}, nil)

	if rec.fields.TraceID != traceID.String() {
		t.Fatalf("trace id = %q, want %q", rec.fields.TraceID, traceID.String())
	}
	if rec.fields.SpanID != spanID.String() {
		t.Fatalf("span id = %q, want %q", rec.fields.SpanID, spanID.String())
	}
}
