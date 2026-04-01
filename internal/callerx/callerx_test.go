package callerx_test

import (
	"strings"
	"testing"

	"gitlab.fx696.com/trade/kit/internal/callerx"
)

func TestFirstOutsideReturnsCaller(t *testing.T) {
	caller := callerx.FirstOutside(0, "gitlab.fx696.com/trade/kit/internal/callerx.")
	if !strings.Contains(caller, "callerx/callerx_test.go:") {
		t.Fatalf("caller = %q, want callerx/callerx_test.go:*", caller)
	}
}

func TestFirstOutsideReturnsEmptyWhenAllFramesExcluded(t *testing.T) {
	caller := excludedHelper()
	if caller != "" {
		t.Fatalf("caller = %q, want empty", caller)
	}
}

func excludedHelper() string {
	return callerx.FirstOutside(
		0,
		"gitlab.fx696.com/trade/kit/internal/callerx.",
		"gitlab.fx696.com/trade/kit/internal/callerx_test",
	)
}
