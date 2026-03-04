package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// ── MultiNotifier ────────────────────────────────────────────────

type mockNotifier struct {
	received []Message
	err      error
}

func (m *mockNotifier) Send(_ context.Context, msg Message) error {
	m.received = append(m.received, msg)
	return m.err
}

func TestMultiNotifier_Broadcast(t *testing.T) {
	a := &mockNotifier{}
	b := &mockNotifier{}
	multi := Multi(a, b)

	msg := Message{Title: "test", Content: "hello", Level: LevelInfo}
	if err := multi.Send(context.Background(), msg); err != nil {
		t.Fatalf("期望无错误, 得到: %v", err)
	}

	for i, m := range []*mockNotifier{a, b} {
		if len(m.received) != 1 {
			t.Fatalf("notifier[%d]: 期望收到 1 条消息, 实际 %d", i, len(m.received))
		}
		if m.received[0].Content != "hello" {
			t.Errorf("notifier[%d]: 内容不匹配: %q", i, m.received[0].Content)
		}
	}
}

func TestMultiNotifier_AggregatesErrors(t *testing.T) {
	a := &mockNotifier{err: http.ErrServerClosed}
	b := &mockNotifier{}
	multi := Multi(a, b)

	err := multi.Send(context.Background(), Message{Content: "x"})
	if err == nil {
		t.Fatal("期望有错误返回")
	}
	// b 仍然应该收到消息
	if len(b.received) != 1 {
		t.Fatalf("即使 a 失败, b 也应收到消息, 实际收到 %d", len(b.received))
	}
}

func TestMultiNotifier_NilFiltered(t *testing.T) {
	a := &mockNotifier{}
	multi := Multi(nil, a, nil)
	msg := Message{Content: "ok"}
	if err := multi.Send(context.Background(), msg); err != nil {
		t.Fatalf("期望无错误, 得到: %v", err)
	}
	if len(a.received) != 1 {
		t.Fatalf("期望收到 1 条消息, 实际 %d", len(a.received))
	}
}

// ── Message ──────────────────────────────────────────────────────

func TestMessage_FormatText(t *testing.T) {
	tests := []struct {
		name string
		msg  Message
		want string
	}{
		{
			name: "带标题的 INFO",
			msg:  Message{Title: "服务启动", Content: "一切正常", Level: LevelInfo},
			want: "[INFO] 服务启动\n一切正常",
		},
		{
			name: "不带标题的 ERROR",
			msg:  Message{Content: "连接超时", Level: LevelError},
			want: "[ERROR]\n连接超时",
		},
		{
			name: "WARNING 级别",
			msg:  Message{Title: "警报", Content: "CPU 使用率高", Level: LevelWarning},
			want: "[WARNING] 警报\nCPU 使用率高",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.msg.FormatText()
			if got != tt.want {
				t.Errorf("FormatText():\n  得到: %q\n  期望: %q", got, tt.want)
			}
		})
	}
}

// ── FeishuRobot ──────────────────────────────────────────────────

func TestFeishuRobot_Send_Success(t *testing.T) {
	var gotBody feishuRequest

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("期望 POST, 得到 %s", r.Method)
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("期望 Content-Type application/json, 得到 %s", ct)
		}
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("解析请求体失败: %v", err)
		}
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(feishuResponse{Code: 0, Msg: "success"})
	}))
	defer server.Close()

	robot := NewFeishu(server.URL, WithHTTPClient(server.Client()))
	msg := Message{Title: "测试", Content: "单元测试消息", Level: LevelError}

	if err := robot.Send(context.Background(), msg); err != nil {
		t.Fatalf("期望无错误, 得到: %v", err)
	}

	if gotBody.MsgType != "text" {
		t.Errorf("msg_type: 期望 text, 得到 %s", gotBody.MsgType)
	}
	wantText := msg.FormatText()
	if gotBody.Content["text"] != wantText {
		t.Errorf("content.text:\n  得到: %q\n  期望: %q", gotBody.Content["text"], wantText)
	}
}

func TestFeishuRobot_Send_APIError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(feishuResponse{Code: 9499, Msg: "token invalid"})
	}))
	defer server.Close()

	robot := NewFeishu(server.URL, WithHTTPClient(server.Client()))
	err := robot.Send(context.Background(), Message{Content: "test"})
	if err == nil {
		t.Fatal("期望返回飞书业务错误")
	}
	t.Logf("符合预期的错误: %v", err)
}

func TestFeishuRobot_Send_HTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("internal error"))
	}))
	defer server.Close()

	robot := NewFeishu(server.URL, WithHTTPClient(server.Client()))
	err := robot.Send(context.Background(), Message{Content: "test"})
	if err == nil {
		t.Fatal("期望返回 HTTP 错误")
	}
	t.Logf("符合预期的错误: %v", err)
}
