package asynqx

import (
	"context"
	"testing"

	oteltrace "go.opentelemetry.io/otel/trace"
)

func TestWithTraceFieldsFromContext(t *testing.T) {
	traceID := oteltrace.TraceID{9, 9, 9, 9, 9, 9, 9, 9, 9, 9, 9, 9, 9, 9, 9, 9}
	spanID := oteltrace.SpanID{8, 8, 8, 8, 8, 8, 8, 8}
	spanCtx := oteltrace.NewSpanContext(oteltrace.SpanContextConfig{
		TraceID: traceID,
		SpanID:  spanID,
	})
	ctx := oteltrace.ContextWithSpanContext(context.Background(), spanCtx)

	fields := withTraceFields(ctx, LogFields{Operation: OperationEnqueue})
	if fields.TraceID != traceID.String() {
		t.Fatalf("trace id = %q, want %q", fields.TraceID, traceID.String())
	}
	if fields.SpanID != spanID.String() {
		t.Fatalf("span id = %q, want %q", fields.SpanID, spanID.String())
	}
}

func TestWithTraceFieldsNoSpanContext(t *testing.T) {
	fields := withTraceFields(context.Background(), LogFields{Operation: OperationEnqueue})
	if fields.TraceID != "" || fields.SpanID != "" {
		t.Fatalf("unexpected trace fields: %+v", fields)
	}
}
