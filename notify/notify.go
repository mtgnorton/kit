package notify

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Level 表示通知消息的严重等级。
type Level int

const (
	LevelInfo    Level = iota // 普通信息
	LevelWarning              // 警告
	LevelError                // 错误 / 告警
)

// String 返回等级的可读标签。
func (l Level) String() string {
	switch l {
	case LevelWarning:
		return "WARNING"
	case LevelError:
		return "ERROR"
	default:
		return "INFO"
	}
}

// Message 描述一条通知消息。
type Message struct {
	Title   string // 标题（可选，某些渠道可能不支持）
	Content string // 正文内容
	Level   Level  // 严重等级
}

// FormatText 返回 "[LEVEL] Title\nContent" 形式的纯文本。
// 如果 Title 为空，则省略标题行。
func (m Message) FormatText() string {
	var b strings.Builder
	fmt.Fprintf(&b, "[%s]", m.Level)
	if m.Title != "" {
		fmt.Fprintf(&b, " %s", m.Title)
	}
	b.WriteString("\n")
	b.WriteString(m.Content)
	return b.String()
}

// Notifier 是所有通知渠道必须实现的接口。
type Notifier interface {
	Send(ctx context.Context, msg Message) error
}

// ── MultiNotifier ────────────────────────────────────────────────

// Multi 将多个 Notifier 组合在一起，调用 Send 时会向所有渠道广播消息。
// 任何一个渠道发送失败不会阻止其余渠道继续发送，所有错误会被聚合返回。
func Multi(notifiers ...Notifier) Notifier {
	// 展平嵌套的 multiNotifier
	var flat []Notifier
	for _, n := range notifiers {
		if n == nil {
			continue
		}
		if mn, ok := n.(*multiNotifier); ok {
			flat = append(flat, mn.notifiers...)
		} else {
			flat = append(flat, n)
		}
	}
	return &multiNotifier{notifiers: flat}
}

type multiNotifier struct {
	notifiers []Notifier
}

func (m *multiNotifier) Send(ctx context.Context, msg Message) error {
	var errs []error
	for _, n := range m.notifiers {
		if err := n.Send(ctx, msg); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
