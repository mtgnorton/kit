package convx

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"
)

// ── To String ────────────────────────────────────────────────────

// ToString 将任意值转换为其字符串表示形式。
// 支持的输入类型：string, []byte, bool, 所有的 int/uint/float 类型，
// fmt.Stringer, error 和 nil（返回 ""）。
func ToString(v any) (string, error) {
	// 在使用 Indirect 之前检查接口类型，因为解引用指针
	// 可能会丢失接口的实现（比如 *errorString → errorString）。
	if v == nil {
		return "", nil
	}
	switch s := v.(type) {
	case string:
		return s, nil
	case fmt.Stringer:
		return s.String(), nil
	case error:
		return s.Error(), nil
	}

	v = Indirect(v)
	if v == nil {
		return "", nil
	}
	switch s := v.(type) {
	case string:
		return s, nil
	case []byte:
		return string(s), nil
	case bool:
		return strconv.FormatBool(s), nil
	case int:
		return strconv.FormatInt(int64(s), 10), nil
	case int8:
		return strconv.FormatInt(int64(s), 10), nil
	case int16:
		return strconv.FormatInt(int64(s), 10), nil
	case int32:
		return strconv.FormatInt(int64(s), 10), nil
	case int64:
		return strconv.FormatInt(s, 10), nil
	case uint:
		return strconv.FormatUint(uint64(s), 10), nil
	case uint8:
		return strconv.FormatUint(uint64(s), 10), nil
	case uint16:
		return strconv.FormatUint(uint64(s), 10), nil
	case uint32:
		return strconv.FormatUint(uint64(s), 10), nil
	case uint64:
		return strconv.FormatUint(s, 10), nil
	case float32:
		return strconv.FormatFloat(float64(s), 'f', -1, 32), nil
	case float64:
		return strconv.FormatFloat(s, 'f', -1, 64), nil
	case json.Number:
		return s.String(), nil
	default:
		return "", fmt.Errorf("convx: cannot convert %T to string", v)
	}
}

// MustString 类似于 ToString，但在发生错误时会 panic。
func MustString(v any) string {
	s, err := ToString(v)
	if err != nil {
		panic(err)
	}
	return s
}

// ── To Int64 / Int ───────────────────────────────────────────────

// ToInt64 将任意值转换为 int64。
// 支持的输入类型：所有的 int/uint 类型，float32/64（会被截断），
// bool（true=1, false=0），string（十进制），json.Number 和 nil（返回 0）。
func ToInt64(v any) (int64, error) {
	v = Indirect(v)
	if v == nil {
		return 0, nil
	}
	switch n := v.(type) {
	case int:
		return int64(n), nil
	case int8:
		return int64(n), nil
	case int16:
		return int64(n), nil
	case int32:
		return int64(n), nil
	case int64:
		return n, nil
	case uint:
		return int64(n), nil
	case uint8:
		return int64(n), nil
	case uint16:
		return int64(n), nil
	case uint32:
		return int64(n), nil
	case uint64:
		if n > uint64(maxInt64) {
			return 0, fmt.Errorf("convx: uint64 %d overflows int64", n)
		}
		return int64(n), nil
	case float32:
		return int64(n), nil
	case float64:
		return int64(n), nil
	case bool:
		if n {
			return 1, nil
		}
		return 0, nil
	case string:
		return strconv.ParseInt(strings.TrimSpace(n), 0, 64)
	case json.Number:
		return n.Int64()
	default:
		return 0, fmt.Errorf("convx: cannot convert %T to int64", v)
	}
}

// MustInt64 类似于 ToInt64，但在发生错误时会 panic。
func MustInt64(v any) int64 {
	n, err := ToInt64(v)
	if err != nil {
		panic(err)
	}
	return n
}

// ToInt 将任意值转换为 int。支持的类型请参阅 ToInt64。
func ToInt(v any) (int, error) {
	n, err := ToInt64(v)
	if err != nil {
		return 0, err
	}
	return int(n), nil
}

// MustInt 类似于 ToInt，但在发生错误时会 panic。
func MustInt(v any) int {
	n, err := ToInt(v)
	if err != nil {
		panic(err)
	}
	return n
}

// ── To Uint64 ────────────────────────────────────────────────────

// ToUint64 将任意值转换为 uint64。
// 支持的输入类型：所有的 uint 类型，int 类型（必须 ≥ 0），
// float 类型（必须 ≥ 0，会被截断），bool，string，json.Number 和 nil。
func ToUint64(v any) (uint64, error) {
	v = Indirect(v)
	if v == nil {
		return 0, nil
	}
	switch n := v.(type) {
	case uint:
		return uint64(n), nil
	case uint8:
		return uint64(n), nil
	case uint16:
		return uint64(n), nil
	case uint32:
		return uint64(n), nil
	case uint64:
		return n, nil
	case int:
		return intToUint64(int64(n))
	case int8:
		return intToUint64(int64(n))
	case int16:
		return intToUint64(int64(n))
	case int32:
		return intToUint64(int64(n))
	case int64:
		return intToUint64(n)
	case float32:
		return floatToUint64(float64(n))
	case float64:
		return floatToUint64(n)
	case bool:
		if n {
			return 1, nil
		}
		return 0, nil
	case string:
		return strconv.ParseUint(strings.TrimSpace(n), 0, 64)
	case json.Number:
		return strconv.ParseUint(n.String(), 10, 64)
	default:
		return 0, fmt.Errorf("convx: cannot convert %T to uint64", v)
	}
}

// MustUint64 类似于 ToUint64，但在发生错误时会 panic。
func MustUint64(v any) uint64 {
	n, err := ToUint64(v)
	if err != nil {
		panic(err)
	}
	return n
}

// ── To Float64 ───────────────────────────────────────────────────

// ToFloat64 将任意值转换为 float64。
// 支持的输入类型：所有的 int/uint/float 类型，bool（1.0/0.0），
// string，json.Number 和 nil（返回 0）。
func ToFloat64(v any) (float64, error) {
	v = Indirect(v)
	if v == nil {
		return 0, nil
	}
	switch n := v.(type) {
	case float64:
		return n, nil
	case float32:
		return float64(n), nil
	case int:
		return float64(n), nil
	case int8:
		return float64(n), nil
	case int16:
		return float64(n), nil
	case int32:
		return float64(n), nil
	case int64:
		return float64(n), nil
	case uint:
		return float64(n), nil
	case uint8:
		return float64(n), nil
	case uint16:
		return float64(n), nil
	case uint32:
		return float64(n), nil
	case uint64:
		return float64(n), nil
	case bool:
		if n {
			return 1, nil
		}
		return 0, nil
	case string:
		return strconv.ParseFloat(strings.TrimSpace(n), 64)
	case json.Number:
		return n.Float64()
	default:
		return 0, fmt.Errorf("convx: cannot convert %T to float64", v)
	}
}

// MustFloat64 类似于 ToFloat64，但在发生错误时会 panic。
func MustFloat64(v any) float64 {
	n, err := ToFloat64(v)
	if err != nil {
		panic(err)
	}
	return n
}

// ── To Bool ──────────────────────────────────────────────────────

// ToBool 将任意值转换为 bool。
// 支持的真值字符串（忽略大小写）："true", "1", "yes", "on", "t", "y"。
// 支持的假值字符串："false", "0", "no", "off", "f", "n", ""。
// 数字类型：0 = false, 非 0 = true。
// nil 返回 false。
func ToBool(v any) (bool, error) {
	v = Indirect(v)
	if v == nil {
		return false, nil
	}
	switch b := v.(type) {
	case bool:
		return b, nil
	case int:
		return b != 0, nil
	case int8:
		return b != 0, nil
	case int16:
		return b != 0, nil
	case int32:
		return b != 0, nil
	case int64:
		return b != 0, nil
	case uint:
		return b != 0, nil
	case uint8:
		return b != 0, nil
	case uint16:
		return b != 0, nil
	case uint32:
		return b != 0, nil
	case uint64:
		return b != 0, nil
	case float32:
		return b != 0, nil
	case float64:
		return b != 0, nil
	case string:
		return parseBoolStr(b)
	case json.Number:
		return b.String() != "0", nil
	default:
		return false, fmt.Errorf("convx: cannot convert %T to bool", v)
	}
}

// MustBool 类似于 ToBool，但在发生错误时会 panic。
func MustBool(v any) bool {
	b, err := ToBool(v)
	if err != nil {
		panic(err)
	}
	return b
}

// ── To Duration ──────────────────────────────────────────────────

// ToDuration 将任意值转换为 time.Duration。
// 支持的类型：time.Duration，string（通过 time.ParseDuration 解析），
// int64/int（视为纳秒），float64（视为纳秒），nil。
func ToDuration(v any) (time.Duration, error) {
	v = Indirect(v)
	if v == nil {
		return 0, nil
	}
	switch d := v.(type) {
	case time.Duration:
		return d, nil
	case string:
		return time.ParseDuration(strings.TrimSpace(d))
	case int64:
		return time.Duration(d), nil
	case int:
		return time.Duration(d), nil
	case int32:
		return time.Duration(d), nil
	case float64:
		return time.Duration(d), nil
	case json.Number:
		n, err := d.Int64()
		if err != nil {
			return 0, fmt.Errorf("convx: cannot convert json.Number %q to duration: %w", d.String(), err)
		}
		return time.Duration(n), nil
	default:
		return 0, fmt.Errorf("convx: cannot convert %T to time.Duration", v)
	}
}

// MustDuration 类似于 ToDuration，但在发生错误时会 panic。
func MustDuration(v any) time.Duration {
	d, err := ToDuration(v)
	if err != nil {
		panic(err)
	}
	return d
}

// ── Indirect ─────────────────────────────────────────────────────

// Indirect 解引用指针，直到获得非指针值。
// 如果遇到 nil 指针，则返回 nil。
func Indirect(v any) any {
	if v == nil {
		return nil
	}
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return nil
		}
		rv = rv.Elem()
	}
	return rv.Interface()
}

// ── Helpers ──────────────────────────────────────────────────────

const maxInt64 = int64(^uint64(0) >> 1)

func intToUint64(n int64) (uint64, error) {
	if n < 0 {
		return 0, fmt.Errorf("convx: negative value %d cannot be converted to uint64", n)
	}
	return uint64(n), nil
}

func floatToUint64(f float64) (uint64, error) {
	if f < 0 {
		return 0, fmt.Errorf("convx: negative value %g cannot be converted to uint64", f)
	}
	return uint64(f), nil
}

func parseBoolStr(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "1", "yes", "on", "t", "y":
		return true, nil
	case "false", "0", "no", "off", "f", "n", "":
		return false, nil
	default:
		return false, fmt.Errorf("convx: cannot convert string %q to bool", s)
	}
}
