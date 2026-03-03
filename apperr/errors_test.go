package apperr

import (
	"errors"
	"testing"
)

func TestCodeExtraction(t *testing.T) {
	err := New(404001)
	code, ok := CodeOf(err)
	if !ok {
		t.Fatalf("CodeOf() expected true")
	}
	if code != 404001 {
		t.Fatalf("code = %d, want %d", code, 404001)
	}
}

func TestWrapKeepsCause(t *testing.T) {
	root := errors.New("db down")
	err := Wrap(500001, root)

	if !errors.Is(err, root) {
		t.Fatalf("errors.Is(err, root) expected true")
	}
	code, ok := CodeOf(err)
	if !ok || code != 500001 {
		t.Fatalf("code = %d, ok=%v; want 500001,true", code, ok)
	}
}

func TestMustCodeOfFallback(t *testing.T) {
	if got := MustCodeOf(errors.New("plain"), 599999); got != 599999 {
		t.Fatalf("MustCodeOf fallback = %d, want %d", got, 599999)
	}
}

func TestCodeOfTypedNil(t *testing.T) {
	var e *Error
	var err error = e

	code, ok := CodeOf(err)
	if ok {
		t.Fatalf("CodeOf() ok = true, want false (code=%d)", code)
	}
}

func TestErrorsIsWithTypedNilError(t *testing.T) {
	var e *Error
	var err error = e

	if errors.Is(err, New(400001)) {
		t.Fatalf("errors.Is() = true, want false")
	}
}
