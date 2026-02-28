package main

import (
	"context"
	"embed"
	"fmt"
	"log/slog"
	"os"

	"github.com/cockroachdb/errors"
	"github.com/mtgnorton/k/apiresp"
	"github.com/mtgnorton/k/i18n"
)

//go:embed locales
var localesFS embed.FS

// 预定义业务错误 (Sentinel Errors)
// Key 对应翻译文件中的 key
var (
	ErrInvalidParam = apiresp.NewErr(40001, "error.invalid_param")
	ErrUserNotFound = apiresp.NewErr(40004, "error.user_not_found")
	ErrDBError      = apiresp.NewErr(50001, "error.db_error")
)

// 模拟的底层错误
var ErrDBConnectionFailed = errors.New("database connection failed")

// User 示例响应数据
type User struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

func main() {
	// 1. 初始化 i18n
	store := i18n.New(i18n.LangZhCN)
	if err := store.Load(localesFS, "locales"); err != nil {
		fmt.Printf("Failed to load locales: %v\n", err)
		// 继续运行，使用 key 作为兜底
	}

	// 2. 注入翻译器 (核心：将 i18n.Store.T 传给 apiresp)
	apiresp.SetTranslator(store.T)

	// 3. 设置 TraceID 获取函数
	apiresp.SetTraceIDFetcher(func(ctx context.Context) string {
		if traceID, ok := ctx.Value("trace_id").(string); ok {
			return traceID
		}
		return ""
	})

	// 4. 设置系统错误日志记录器
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))
	apiresp.SetErrorLogger(func(ctx context.Context, err error) {
		// 使用 cockroachdb/errors 获取完整错误链和堆栈
		// %+v 会打印所有 wrapped 层的堆栈信息
		logger.ErrorContext(ctx, "system error",
			slog.String("error", err.Error()),
			slog.String("cause_stack", fmt.Sprintf("%+v", err)), // 底层根因堆栈
		)
	})

	fmt.Println("=== apiresp 多语言示例 ===\n")

	// -------------------------
	// Case 1: 中文环境
	// -------------------------
	fmt.Println(">>> Case 1: 中文环境 (zh-CN)")
	ctxZh := context.WithValue(context.Background(), "trace_id", "req-zh-001")
	ctxZh = store.WithLang(ctxZh, i18n.LangZhCN)

	status, resp := apiresp.Result[any](ctxZh, nil, ErrUserNotFound)
	printResponse(status, resp)

	// -------------------------
	// Case 2: 英文环境
	// -------------------------
	fmt.Println(">>> Case 2: 英文环境 (en)")
	ctxEn := context.WithValue(context.Background(), "trace_id", "req-en-001")
	ctxEn = store.WithLang(ctxEn, i18n.LangEn)

	status, resp = apiresp.Result[any](ctxEn, nil, ErrUserNotFound)
	printResponse(status, resp)

	// -------------------------
	// Case 3: 带动态参数的错误
	// -------------------------
	fmt.Println(">>> Case 3: 带动态参数的错误")

	// 中文
	ctxZh = store.WithLang(ctxZh, i18n.LangZhCN)
	err := apiresp.NewErrf(40005, "error.balance_insufficient", 99.99)
	status, resp = apiresp.Result[any](ctxZh, nil, err)
	fmt.Println("  [zh-CN]")
	printResponse(status, resp)

	// 英文
	ctxEn = store.WithLang(ctxEn, i18n.LangEn)
	status, resp = apiresp.Result[any](ctxEn, nil, err)
	fmt.Println("  [en]")
	printResponse(status, resp)

	// -------------------------
	// Case 4: 包装底层错误
	// -------------------------
	fmt.Println(">>> Case 4: 包装底层错误 (保留错误链)")
	dbErr := errors.Wrap(ErrDBConnectionFailed, "query failed")
	wrappedErr := apiresp.WrapErr(50001, "error.db_error", dbErr)

	status, resp = apiresp.Result[any](ctxZh, nil, wrappedErr)
	printResponse(status, resp)
	fmt.Printf("  errors.Is(err, ErrDBConnectionFailed) = %v\n\n", errors.Is(wrappedErr, ErrDBConnectionFailed))

	// -------------------------
	// Case 5: 成功响应
	// -------------------------
	fmt.Println(">>> Case 5: 成功响应")
	user := &User{ID: 1, Name: "张三", Email: "zhangsan@example.com"}
	status, respUser := apiresp.Result(ctxZh, user, nil)
	fmt.Printf("  HTTP Status: %d\n", status)
	fmt.Printf("  Response: {code: %d, msg: %q, data: %+v}\n\n", respUser.Code, respUser.Msg, respUser.Data)

	// -------------------------
	// Case 6: 未翻译的 key（fallback 到 key 本身）
	// -------------------------
	fmt.Println(">>> Case 6: 未翻译的 key (fallback)")
	unknownErr := apiresp.NewErr(40099, "error.unknown_error")
	status, resp = apiresp.Result[any](ctxZh, nil, unknownErr)
	printResponse(status, resp)

	// -------------------------
	// Case 7: 多层 APIError 包装 不符合最佳实践
	// -------------------------
	fmt.Println(">>> Case 7: 多层 APIError 包装 (验证底层堆栈)")
	// 底层错误（cockroachdb/errors 会添加堆栈）
	rootCause := errors.New("connection timeout")
	// 第一层 APIError 包装
	layer1 := apiresp.WrapErr(50001, "error.db_error", rootCause)
	// 第二层 APIError 包装
	layer2 := apiresp.WrapErr(50002, "error.service_error", layer1)

	status, resp = apiresp.Result[any](ctxZh, nil, layer2)
	printResponse(status, resp)
	fmt.Printf("  errors.Is(layer2, rootCause) = %v\n\n", errors.Is(layer2, rootCause))

	fmt.Println("=== 示例完成 ===")
}

// printResponse 格式化打印响应
func printResponse[T any](status int, resp *apiresp.Response[T]) {
	fmt.Printf("  HTTP Status: %d\n", status)
	fmt.Printf("  Response: {code: %d, msg: %q, trace_id: %q}\n\n",
		resp.Code, resp.Msg, resp.TraceID)
}
