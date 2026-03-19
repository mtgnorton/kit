package main

import (
	"context"
	"fmt"
	"log"
	"log/slog"
	"os"
	"time"

	"gitlab.fx696.com/trade/kit/gormx"
	"gitlab.fx696.com/trade/kit/gormx/promgormx"
	"gitlab.fx696.com/trade/kit/loglevel"
	"gorm.io/gorm/logger"
)

// User 示例模型
type User struct {
	ID        uint   `gorm:"primaryKey"`
	Name      string `gorm:"size:100"`
	Email     string `gorm:"size:200;uniqueIndex"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

// SlogAdapter 使用 slog 实现 gormx.ContextLogger 接口
// 这是一个通用的适配器模式示例，可以替换为任何日志库 (如 logx, zap, zerolog 等)
type SlogAdapter struct {
	logger *slog.Logger
}

// NewSlogAdapter 创建 slog 适配器
func NewSlogAdapter() *SlogAdapter {
	// 使用 JSON 格式输出，便于日志收集系统解析
	handler := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelDebug,
	})
	return &SlogAdapter{
		logger: slog.New(handler),
	}
}

// Log 实现 gormx.ContextLogger 接口
func (s *SlogAdapter) Log(ctx context.Context, level loglevel.Level, msg string, fields gormx.LogFields) {
	// 转换 LogFields 为 slog attrs
	var attrs []any
	if fields.SQL != "" {
		attrs = append(attrs, slog.String("sql", fields.SQL))
	}
	if fields.Duration != 0 {
		attrs = append(attrs, slog.Int64("duration_ms", fields.Duration))
	}
	if fields.Rows != 0 {
		attrs = append(attrs, slog.Int64("rows", fields.Rows))
	}
	if fields.Caller != "" {
		attrs = append(attrs, slog.String("caller", fields.Caller))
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

	// 2. 初始化数据库连接 (使用 SQLite 内存模式便于演示)
	db, err := gormx.Open(
		gormx.SQLite,
		":memory:",
		// 注入自定义 logger
		gormx.WithLogger(myLogger,
			gormx.WithCaller(true),                        // 开启调用栈打印
			gormx.WithSlowThreshold(100*time.Millisecond), // 慢查询阈值
			gormx.WithLogLevel(logger.Info),               // 日志级别
		),
		// 配置连接池 (SQLite 内存模式下意义不大，仅作演示)
		gormx.WithPool(5, 10, time.Hour, 10*time.Minute),
		// 一行开启内置 Prometheus 指标 (自动注册 db_queries_total + db_query_duration_seconds)
		// 可选配置: promgormx.WithNamespace("myapp"), promgormx.WithBuckets(...)
		gormx.WithMetrics(promgormx.DefaultMetrics()),
	)
	if err != nil {
		log.Fatalf("Failed to connect database: %v", err)
	}

	// 获取底层 sql.DB 以便程序退出时关闭
	sqlDB, _ := db.DB()
	defer sqlDB.Close()

	fmt.Println("=== 数据库连接成功 ===")

	// 3. 自动迁移
	fmt.Println(">>> 执行自动迁移...")
	if err := db.AutoMigrate(&User{}); err != nil {
		log.Fatalf("Failed to migrate: %v", err)
	}
	fmt.Println()

	// 4. 创建记录 (观察日志输出)
	fmt.Println(">>> 创建用户...")
	user := &User{
		Name:  "张三",
		Email: "zhangsan@example.com",
	}
	if err := db.Create(user).Error; err != nil {
		log.Fatalf("Failed to create user: %v", err)
	}
	fmt.Printf("Created user: ID=%d, Name=%s\n\n", user.ID, user.Name)

	// 5. 查询记录
	fmt.Println(">>> 查询用户...")
	var foundUser User
	if err := db.First(&foundUser, user.ID).Error; err != nil {
		log.Fatalf("Failed to find user: %v", err)
	}
	fmt.Printf("Found user: %+v\n\n", foundUser)

	// 6. 查询不存在的记录 (测试 ErrRecordNotFound 不会被记录为 Error)
	fmt.Println(">>> 查询不存在的用户 (不应出现 Error 级别日志)...")
	var notFound User
	err = db.First(&notFound, 99999).Error
	if err != nil {
		fmt.Printf("Expected error: %v (这是正常的 RecordNotFound)\n\n", err)
	}

	// 7. 更新记录
	fmt.Println(">>> 更新用户...")
	db.Model(&foundUser).Update("Name", "李四")
	fmt.Printf("Updated user name to: %s\n\n", foundUser.Name)

	// 8. 删除记录
	fmt.Println(">>> 删除用户...")
	db.Delete(&foundUser)
	fmt.Println("User deleted")

	fmt.Println("\n=== 示例完成 ===")
}
