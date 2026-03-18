package asynqx

import (
	"context"
	"testing"
)

func TestTaskRefContextRoundTrip(t *testing.T) {
	ctx := WithTaskRef(context.Background(), TaskRef{BizID: " biz-1 "})
	ref, ok := TaskRefFromContext(ctx)
	if !ok {
		t.Fatal("expect task ref in context")
	}
	if ref.BizID != "biz-1" {
		t.Fatalf("biz id = %q, want biz-1", ref.BizID)
	}
}

func TestTaskRefContextIgnoreEmpty(t *testing.T) {
	ctx := WithTaskRef(context.Background(), TaskRef{BizID: " "})
	if _, ok := TaskRefFromContext(ctx); ok {
		t.Fatal("empty task ref should be ignored")
	}
}
