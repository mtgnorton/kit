package main

import (
	"context"
	"fmt"

	"gitlab.fx696.com/trade/kit/notify"
)

func main() {
	ctx := context.Background()

	// ── 示例 1: 单渠道 — 飞书机器人 ─────────────────────────────────
	fmt.Println("=== 示例 1: 飞书机器人 ===")

	feishu := notify.NewFeishu("https://open.feishu.cn/open-apis/bot/v2/hook/YOUR_TOKEN")

	err := feishu.Send(ctx, notify.Message{
		Title:   "部署通知",
		Content: "v1.2.0 已成功部署到生产环境",
		Level:   notify.LevelInfo,
	})
	fmt.Printf("  发送结果: %v\n\n", err)

	// ── 示例 2: 错误告警 ────────────────────────────────────────────
	fmt.Println("=== 示例 2: 错误告警 ===")

	err = feishu.Send(ctx, notify.Message{
		Title:   "任务失败",
		Content: "订单同步任务在重试 3 次后仍然失败: connection refused",
		Level:   notify.LevelError,
	})
	fmt.Printf("  发送结果: %v\n\n", err)

	// ── 示例 3: 多渠道广播 ──────────────────────────────────────────
	fmt.Println("=== 示例 3: 多渠道广播 ===")

	feishu1 := notify.NewFeishu("https://open.feishu.cn/open-apis/bot/v2/hook/TOKEN_OPS")
	feishu2 := notify.NewFeishu("https://open.feishu.cn/open-apis/bot/v2/hook/TOKEN_DEV")

	multi := notify.Multi(feishu1, feishu2)

	err = multi.Send(ctx, notify.Message{
		Title:   "系统告警",
		Content: "数据库连接池使用率超过 90%",
		Level:   notify.LevelWarning,
	})
	fmt.Printf("  发送结果: %v\n\n", err)

	// ── 示例 4: 作为依赖注入 ────────────────────────────────────────
	fmt.Println("=== 示例 4: 接口依赖注入 ===")

	// 业务代码只依赖 notify.Notifier 接口
	alertOnFailure(multi, fmt.Errorf("redis timeout"))
}

// alertOnFailure 展示如何在业务代码中依赖 Notifier 接口。
func alertOnFailure(n notify.Notifier, err error) {
	if err == nil {
		return
	}
	sendErr := n.Send(context.Background(), notify.Message{
		Title:   "运行时错误",
		Content: err.Error(),
		Level:   notify.LevelError,
	})
	if sendErr != nil {
		fmt.Printf("  通知发送失败: %v\n", sendErr)
	} else {
		fmt.Println("  通知发送成功")
	}
}
