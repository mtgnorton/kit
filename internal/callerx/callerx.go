package callerx

import (
	"fmt"
	"runtime"
	"strings"
)

const maxDepth = 32

var builtinSkipPrefixes = []string{
	"runtime.",
	"testing.",
}

// FirstOutside 返回首个不匹配排除前缀的调用位置。
// 返回格式与 go-zero 的 caller 保持一致：dir/file.go:line。
func FirstOutside(skip int, excludedPrefixes ...string) string {
	if skip < 0 {
		skip = 0
	}

	pcs := make([]uintptr, maxDepth)
	n := runtime.Callers(skip+2, pcs)
	if n == 0 {
		return ""
	}

	frames := runtime.CallersFrames(pcs[:n])
	for {
		frame, more := frames.Next()
		if !shouldSkip(frame.Function, excludedPrefixes) && frame.File != "" && frame.Line > 0 {
			return prettyCaller(frame.File, frame.Line)
		}
		if !more {
			return ""
		}
	}
}

func shouldSkip(function string, excludedPrefixes []string) bool {
	for _, prefix := range builtinSkipPrefixes {
		if strings.HasPrefix(function, prefix) {
			return true
		}
	}
	for _, prefix := range excludedPrefixes {
		if prefix != "" && strings.HasPrefix(function, prefix) {
			return true
		}
	}
	return false
}

func prettyCaller(file string, line int) string {
	idx := strings.LastIndexByte(file, '/')
	if idx < 0 {
		return fmt.Sprintf("%s:%d", file, line)
	}

	idx = strings.LastIndexByte(file[:idx], '/')
	if idx < 0 {
		return fmt.Sprintf("%s:%d", file, line)
	}

	return fmt.Sprintf("%s:%d", file[idx+1:], line)
}
