package main

import (
	"context"
	"fmt"
	"log"
	"log/slog"
	"os"

	"gitlab.fx696.com/trade/kit/loglevel"
	"gitlab.fx696.com/trade/kit/redisx"
	"gitlab.fx696.com/trade/kit/redisx/promredisx"
)

// SlogAdapter 使用 slog 实现 redisx.ContextLogger 接口
// 这是一个通用的适配器模式示例，可以替换为任何日志库 (如 logx, zap, zerolog 等)
type SlogAdapter struct {
	logger *slog.Logger
}

// NewSlogAdapter 创建 slog 适配器
func NewSlogAdapter() *SlogAdapter {
	handler := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelDebug,
	})
	return &SlogAdapter{
		logger: slog.New(handler),
	}
}

// Log 实现 redisx.ContextLogger 接口
func (s *SlogAdapter) Log(ctx context.Context, level loglevel.Level, msg string, fields redisx.LogFields) {
	// 转换 LogFields 为 slog attrs
	var attrs []any
	if fields.Command != "" {
		attrs = append(attrs, slog.String("command", fields.Command))
	}
	if fields.Duration != 0 {
		attrs = append(attrs, slog.Int64("duration_ms", fields.Duration))
	}
	if fields.Error != "" {
		attrs = append(attrs, slog.String("error", fields.Error))
	}
	if fields.TraceID != "" {
		attrs = append(attrs, slog.String("trace_id", fields.TraceID))
	}
	if fields.SpanID != "" {
		attrs = append(attrs, slog.String("span_id", fields.SpanID))
	}

	l := s.logger

	switch level {
	case loglevel.Debug:
		l.DebugContext(ctx, msg, attrs...)
	case loglevel.Info:
		l.InfoContext(ctx, msg, attrs...)
	case loglevel.Warn:
		l.WarnContext(ctx, msg, attrs...)
	case loglevel.Error:
		l.ErrorContext(ctx, msg, attrs...)
	default:
		l.InfoContext(ctx, msg, attrs...)
	}
}

func main() {
	// 1. 创建 slog 适配器
	myLogger := NewSlogAdapter()

	// 2. 初始化 Redis 客户端
	// 注：需要替换为实际的 Redis 地址
	client, err := redisx.NewRedisClient(
		redisx.WithAddr("localhost:6379"),
		redisx.WithLogger(myLogger),
		redisx.WithLoggerCaller(true),
		// 一行开启内置 Prometheus 指标 (自动注册 redis_commands_total + redis_command_duration_seconds)
		// 可选配置: promredisx.WithNamespace("myapp"), promredisx.WithBuckets(...)
		redisx.WithMetrics(promredisx.DefaultMetrics()),
	)
	if err != nil {
		log.Fatalf("Failed to connect Redis: %v", err)
	}
	defer client.Close()

	fmt.Println("=== Redis 连接成功 ===")

	ctx := context.Background()

	// 3. 测试 SET 命令
	fmt.Println(">>> SET key...")
	if err := client.Set(ctx, "test:key", "hello", 0).Err(); err != nil {
		log.Printf("SET failed: %v", err)
	}

	// 4. 测试 GET 命令
	fmt.Println(">>> GET key...")
	val, err := client.Get(ctx, "test:key").Result()
	if err != nil {
		log.Printf("GET failed: %v", err)
	} else {
		fmt.Printf("Got value: %s\n", val)
	}

	// 5. 测试获取不存在的 key (不应出现 Error 级别日志)
	fmt.Println(">>> GET non-existent key...")
	_, err = client.Get(ctx, "non:existent:key").Result()
	if err != nil {
		fmt.Printf("Expected error: %v (这是正常的 Key 不存在)\n", err)
	}

	// 6. 清理
	client.Del(ctx, "test:key")

	fmt.Println("\n=== 示例完成 ===")
}
