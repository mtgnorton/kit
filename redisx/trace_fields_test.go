package redisx

import (
	"context"
	"testing"

	oteltrace "go.opentelemetry.io/otel/trace"
)

func TestWithTraceFieldsFromContext(t *testing.T) {
	traceID := oteltrace.TraceID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	spanID := oteltrace.SpanID{1, 2, 3, 4, 5, 6, 7, 8}
	spanCtx := oteltrace.NewSpanContext(oteltrace.SpanContextConfig{
		TraceID: traceID,
		SpanID:  spanID,
	})
	ctx := oteltrace.ContextWithSpanContext(context.Background(), spanCtx)

	fields := withTraceFields(ctx, LogFields{Command: "GET"})
	if fields.TraceID != traceID.String() {
		t.Fatalf("trace id = %q, want %q", fields.TraceID, traceID.String())
	}
	if fields.SpanID != spanID.String() {
		t.Fatalf("span id = %q, want %q", fields.SpanID, spanID.String())
	}
}

func TestWithTraceFieldsNoSpanContext(t *testing.T) {
	fields := withTraceFields(context.Background(), LogFields{Command: "GET"})
	if fields.TraceID != "" || fields.SpanID != "" {
		t.Fatalf("unexpected trace fields: %+v", fields)
	}
}
