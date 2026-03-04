package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ── Feishu Robot ─────────────────────────────────────────────────

const defaultTimeout = 5 * time.Second

// FeishuRobot 通过飞书自定义机器人 Webhook 发送通知。
type FeishuRobot struct {
	webhook string
	client  *http.Client
}

// FeishuOption 配置一个 FeishuRobot 实例。
type FeishuOption func(*FeishuRobot)

// WithHTTPClient 设置自定义的 HTTP 客户端。
// 可用于自定义超时、代理等，也便于测试。
func WithHTTPClient(c *http.Client) FeishuOption {
	return func(r *FeishuRobot) {
		if c != nil {
			r.client = c
		}
	}
}

// NewFeishu 创建一个飞书机器人通知器。
// webhook 为飞书自定义机器人的 Webhook 地址。
func NewFeishu(webhook string, opts ...FeishuOption) *FeishuRobot {
	r := &FeishuRobot{
		webhook: webhook,
		client:  &http.Client{Timeout: defaultTimeout},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(r)
		}
	}
	return r
}

// feishuRequest 是飞书 Webhook 的请求体。
type feishuRequest struct {
	MsgType string            `json:"msg_type"`
	Content map[string]string `json:"content"`
}

// feishuResponse 是飞书 Webhook 的响应体。
type feishuResponse struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
}

// Send 通过飞书 Webhook 发送文本消息。
func (r *FeishuRobot) Send(ctx context.Context, msg Message) error {
	body := feishuRequest{
		MsgType: "text",
		Content: map[string]string{
			"text": msg.FormatText(),
		},
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("notify/feishu: 序列化请求体失败: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.webhook, strings.NewReader(string(payload)))
	if err != nil {
		return fmt.Errorf("notify/feishu: 创建请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := r.client.Do(req)
	if err != nil {
		return fmt.Errorf("notify/feishu: 发送请求失败: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("notify/feishu: 读取响应失败: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("notify/feishu: HTTP %d: %s", resp.StatusCode, string(respBody))
	}

	var result feishuResponse
	if err := json.Unmarshal(respBody, &result); err != nil {
		// 响应不是 JSON，但 HTTP 200，视为成功
		return nil
	}
	if result.Code != 0 {
		return fmt.Errorf("notify/feishu: 飞书返回错误 code=%d, msg=%s", result.Code, result.Msg)
	}
	return nil
}
