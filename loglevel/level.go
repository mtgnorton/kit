package loglevel

import (
	"fmt"
	"strings"
)

// Level 定义统一日志级别。
type Level string

const (
	Debug Level = "debug"
	Info  Level = "info"
	Warn  Level = "warn"
	Error Level = "error"
)

// String 返回级别字符串。
func (l Level) String() string {
	return string(l)
}

// Parse 将字符串解析为 Level，大小写不敏感。
func Parse(s string) (Level, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case string(Debug):
		return Debug, nil
	case string(Info):
		return Info, nil
	case string(Warn):
		return Warn, nil
	case string(Error):
		return Error, nil
	default:
		return "", fmt.Errorf("invalid log level: %s", s)
	}
}

// Enabled 判断当前日志级别是否满足最小阈值。
// 语义：事件级别 l >= min 时返回 true。
func (l Level) Enabled(min Level) bool {
	lv, ok1 := weight(l)
	mv, ok2 := weight(min)
	if !ok1 || !ok2 {
		return false
	}
	return lv >= mv
}

func weight(l Level) (int, bool) {
	switch l {
	case Debug:
		return 10, true
	case Info:
		return 20, true
	case Warn:
		return 30, true
	case Error:
		return 40, true
	default:
		return 0, false
	}
}
