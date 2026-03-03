package convx

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

// ── 辅助函数 ──────────────────────────────────────────────────────

func ptr[T any](v T) *T { return &v }

type testStringer struct{ s string }

func (t testStringer) String() string { return t.s }

// ── ToString ─────────────────────────────────────────────────────

func TestToString(t *testing.T) {
	tests := []struct {
		name string
		in   any
		want string
	}{
		{"nil", nil, ""},
		{"string", "hello", "hello"},
		{"bytes", []byte("world"), "world"},
		{"bool_true", true, "true"},
		{"bool_false", false, "false"},
		{"int", 42, "42"},
		{"int8", int8(-1), "-1"},
		{"int16", int16(100), "100"},
		{"int32", int32(200), "200"},
		{"int64", int64(300), "300"},
		{"uint", uint(10), "10"},
		{"uint8", uint8(255), "255"},
		{"uint16", uint16(1000), "1000"},
		{"uint32", uint32(2000), "2000"},
		{"uint64", uint64(3000), "3000"},
		{"float32", float32(3.14), "3.14"},
		{"float64", 2.718, "2.718"},
		{"json_number", json.Number("99"), "99"},
		{"stringer", testStringer{"hi"}, "hi"},
		{"error", errors.New("oops"), "oops"},
		{"ptr_string", ptr("ptr"), "ptr"},
		{"ptr_nil", (*string)(nil), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ToString(tt.in)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("ToString(%v) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestToStringError(t *testing.T) {
	_, err := ToString(struct{}{})
	if err == nil {
		t.Fatal("expected error for unsupported type")
	}
}

func TestMustStringPanic(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic")
		}
	}()
	MustString(struct{}{})
}

// ── ToInt64 ──────────────────────────────────────────────────────

func TestToInt64(t *testing.T) {
	tests := []struct {
		name string
		in   any
		want int64
	}{
		{"nil", nil, 0},
		{"int", 42, 42},
		{"int8", int8(8), 8},
		{"int16", int16(16), 16},
		{"int32", int32(32), 32},
		{"int64", int64(64), 64},
		{"uint", uint(10), 10},
		{"uint8", uint8(8), 8},
		{"uint16", uint16(16), 16},
		{"uint32", uint32(32), 32},
		{"uint64", uint64(100), 100},
		{"float32", float32(3.9), 3},
		{"float64", 9.1, 9},
		{"bool_true", true, 1},
		{"bool_false", false, 0},
		{"string_dec", "123", 123},
		{"string_hex", "0xff", 255},
		{"string_neg", "-10", -10},
		{"string_space", "  42  ", 42},
		{"json_number", json.Number("999"), 999},
		{"ptr_int", ptr(77), 77},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ToInt64(tt.in)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("ToInt64(%v) = %d, want %d", tt.in, got, tt.want)
			}
		})
	}
}

func TestToInt64Overflow(t *testing.T) {
	_, err := ToInt64(uint64(1<<63 + 1))
	if err == nil {
		t.Fatal("expected overflow error")
	}
}

func TestToInt64Error(t *testing.T) {
	_, err := ToInt64("not_a_number")
	if err == nil {
		t.Fatal("expected error for invalid string")
	}
	_, err = ToInt64(struct{}{})
	if err == nil {
		t.Fatal("expected error for unsupported type")
	}
}

func TestMustInt64Panic(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic")
		}
	}()
	MustInt64("bad")
}

// ── ToInt ────────────────────────────────────────────────────────

func TestToInt(t *testing.T) {
	got, err := ToInt("42")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != 42 {
		t.Fatalf("ToInt(\"42\") = %d, want 42", got)
	}
}

func TestMustIntPanic(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic")
		}
	}()
	MustInt("bad")
}

// ── ToUint64 ─────────────────────────────────────────────────────

func TestToUint64(t *testing.T) {
	tests := []struct {
		name string
		in   any
		want uint64
	}{
		{"nil", nil, 0},
		{"uint", uint(10), 10},
		{"uint8", uint8(8), 8},
		{"uint16", uint16(16), 16},
		{"uint32", uint32(32), 32},
		{"uint64", uint64(64), 64},
		{"int_pos", 42, 42},
		{"int8_pos", int8(8), 8},
		{"int16_pos", int16(16), 16},
		{"int32_pos", int32(32), 32},
		{"int64_pos", int64(64), 64},
		{"float64_pos", 9.7, 9},
		{"bool_true", true, 1},
		{"bool_false", false, 0},
		{"string", "123", 123},
		{"json_number", json.Number("42"), 42},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ToUint64(tt.in)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("ToUint64(%v) = %d, want %d", tt.in, got, tt.want)
			}
		})
	}
}

func TestToUint64Negative(t *testing.T) {
	_, err := ToUint64(-1)
	if err == nil {
		t.Fatal("expected error for negative int")
	}
	_, err = ToUint64(-1.5)
	if err == nil {
		t.Fatal("expected error for negative float")
	}
}

func TestToUint64Error(t *testing.T) {
	_, err := ToUint64(struct{}{})
	if err == nil {
		t.Fatal("expected error for unsupported type")
	}
}

func TestMustUint64Panic(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic")
		}
	}()
	MustUint64(-1)
}

// ── ToFloat64 ────────────────────────────────────────────────────

func TestToFloat64(t *testing.T) {
	tests := []struct {
		name string
		in   any
		want float64
	}{
		{"nil", nil, 0},
		{"float64", 3.14, 3.14},
		{"float32", float32(2.5), 2.5},
		{"int", 42, 42},
		{"int64", int64(100), 100},
		{"uint", uint(10), 10},
		{"uint64", uint64(999), 999},
		{"bool_true", true, 1},
		{"bool_false", false, 0},
		{"string", "1.23", 1.23},
		{"string_space", " 4.56 ", 4.56},
		{"json_number", json.Number("7.89"), 7.89},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ToFloat64(tt.in)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("ToFloat64(%v) = %g, want %g", tt.in, got, tt.want)
			}
		})
	}
}

func TestToFloat64Error(t *testing.T) {
	_, err := ToFloat64("not_a_float")
	if err == nil {
		t.Fatal("expected error for invalid string")
	}
	_, err = ToFloat64(struct{}{})
	if err == nil {
		t.Fatal("expected error for unsupported type")
	}
}

func TestMustFloat64Panic(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic")
		}
	}()
	MustFloat64("bad")
}

// ── ToBool ───────────────────────────────────────────────────────

func TestToBool(t *testing.T) {
	truthy := []any{true, 1, int64(1), uint(1), float64(1), "true", "True", "TRUE", "1", "yes", "YES", "on", "t", "y"}
	for _, v := range truthy {
		got, err := ToBool(v)
		if err != nil {
			t.Fatalf("ToBool(%v): unexpected error: %v", v, err)
		}
		if !got {
			t.Fatalf("ToBool(%v) = false, want true", v)
		}
	}

	falsy := []any{false, 0, int64(0), uint(0), float64(0), "false", "0", "no", "off", "f", "n", "", nil}
	for _, v := range falsy {
		got, err := ToBool(v)
		if err != nil {
			t.Fatalf("ToBool(%v): unexpected error: %v", v, err)
		}
		if got {
			t.Fatalf("ToBool(%v) = true, want false", v)
		}
	}
}

func TestToBoolError(t *testing.T) {
	_, err := ToBool("maybe")
	if err == nil {
		t.Fatal("expected error for ambiguous string")
	}
	_, err = ToBool(struct{}{})
	if err == nil {
		t.Fatal("expected error for unsupported type")
	}
}

func TestMustBoolPanic(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic")
		}
	}()
	MustBool("maybe")
}

// ── ToDuration ───────────────────────────────────────────────────

func TestToDuration(t *testing.T) {
	tests := []struct {
		name string
		in   any
		want time.Duration
	}{
		{"nil", nil, 0},
		{"duration", 5 * time.Second, 5 * time.Second},
		{"string_5s", "5s", 5 * time.Second},
		{"string_100ms", "100ms", 100 * time.Millisecond},
		{"string_space", " 1m ", time.Minute},
		{"int64_ns", int64(1000), time.Duration(1000)},
		{"int_ns", 2000, time.Duration(2000)},
		{"float64_ns", float64(3000), time.Duration(3000)},
		{"json_number", json.Number("5000"), time.Duration(5000)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ToDuration(tt.in)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("ToDuration(%v) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

func TestToDurationError(t *testing.T) {
	_, err := ToDuration("not_a_duration")
	if err == nil {
		t.Fatal("expected error for invalid string")
	}
	_, err = ToDuration(struct{}{})
	if err == nil {
		t.Fatal("expected error for unsupported type")
	}
}

func TestMustDurationPanic(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic")
		}
	}()
	MustDuration("bad")
}

// ── Indirect ─────────────────────────────────────────────────────

func TestIndirect(t *testing.T) {
	s := "hello"
	p := &s
	pp := &p

	if got := Indirect(pp); got != "hello" {
		t.Fatalf("Indirect(&&\"hello\") = %v, want \"hello\"", got)
	}
	if got := Indirect(nil); got != nil {
		t.Fatalf("Indirect(nil) = %v, want nil", got)
	}
	if got := Indirect((*string)(nil)); got != nil {
		t.Fatalf("Indirect((*string)(nil)) = %v, want nil", got)
	}
	if got := Indirect(42); got != 42 {
		t.Fatalf("Indirect(42) = %v, want 42", got)
	}
}
