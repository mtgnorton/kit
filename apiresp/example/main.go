package main

import (
	"context"
	"embed"
	"fmt"
	"log/slog"
	"os"
	"sync/atomic"

	"github.com/cockroachdb/errors"
	"gitlab.fx696.com/trade/kit/apiresp"
	"gitlab.fx696.com/trade/kit/apiresp/promapiresp"
	"gitlab.fx696.com/trade/kit/apperr"
	"gitlab.fx696.com/trade/kit/i18n"
)

//go:embed locales
var localesFS embed.FS

// bizCatalog 项目特有的错误目录
var bizCatalog = apiresp.MapCatalog{}

func defineBiz(code int, msgKey string) apperr.Code {
	c := apperr.Code(code)
	bizCatalog[c] = apiresp.Descriptor{MessageKey: msgKey}
	return c
}

// 业务级错误码（项目特有）
var (
	CodeUserNotFound        = defineBiz(404001, "user_not_found")       // 用户不存在
	CodeBalanceInsufficient = defineBiz(400005, "balance_insufficient") // 余额不足
)

// User 示例响应数据
type User struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

func main() {
	store := initI18n()

	var systemLogCount int32
	renderer := setupAPIResp(store, &systemLogCount)

	ctxZh := newRequestContext(store, i18n.LangZhCN)
	ctxEn := newRequestContext(store, i18n.LangEn)

	fmt.Println("=== apiresp 场景演示 ===")

	caseBusinessByCatalog(renderer, ctxZh, ctxEn)
	caseMessageOverrideWithArgs(renderer, ctxZh, ctxEn)
	caseCommonErrors(renderer, ctxZh)
	caseSystemErrorWithCause(renderer, ctxZh, &systemLogCount)
	caseSuccess(renderer, ctxZh)
	casePlainErrorFallback(renderer, ctxZh, &systemLogCount)

	fmt.Println("=== 演示结束 ===")
}

func initI18n() *i18n.I18n {
	store := i18n.New(i18n.LangZhCN)
	if err := store.Load(localesFS, "locales"); err != nil {
		fmt.Printf("加载语言文件失败: %v\n", err)
	}
	return store
}

func setupAPIResp(store *i18n.I18n, systemLogCount *int32) *apiresp.Renderer {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))

	catalog := apiresp.MergeCatalogs(apiresp.CommonCatalog, bizCatalog)

	renderer := apiresp.NewRenderer(
		apiresp.WithTranslator(store.T),
		apiresp.WithCatalog(catalog),
		apiresp.WithUnknownError(apiresp.CodeInternal, 500, "unknown error"),
		apiresp.WithLoggerCaller(true),
		apiresp.WithLogger(func(ctx context.Context, event apiresp.LogEvent) {
			if event.Success || !event.System {
				return
			}
			atomic.AddInt32(systemLogCount, 1)
			logger.ErrorContext(ctx, "system error",
				slog.Int("code", int(event.Code)),
				slog.Int("http_status", event.HTTPStatus),
				slog.String("msg", event.Msg),
				slog.String("error", event.Err.Error()),
				slog.String("caller", event.Caller),
				slog.String("stack", fmt.Sprintf("%+v", event.Err)),
			)
		}),
		// 一行开启内置 Prometheus 指标 (自动注册 api_responses_total)
		// 可选配置: promapiresp.WithNamespace("myapp")
		apiresp.WithMetrics(promapiresp.DefaultMetrics()),
	)

	return renderer
}

func newRequestContext(store *i18n.I18n, lang i18n.Lang) context.Context {
	return store.WithLang(context.Background(), lang)
}

func caseBusinessByCatalog(renderer *apiresp.Renderer, ctxZh, ctxEn context.Context) {
	fmt.Println("\n>>> 场景 1: 业务错误 + catalog 映射（中英文）")

	status, resp := apiresp.Result[any](renderer, ctxZh, nil, apperr.New(CodeUserNotFound))
	fmt.Println("  [zh-CN] 用户不存在")
	printResponse(status, resp)

	status, resp = apiresp.Result[any](renderer, ctxEn, nil, apperr.New(CodeUserNotFound))
	fmt.Println("  [en] user not found")
	printResponse(status, resp)
}

func caseMessageOverrideWithArgs(renderer *apiresp.Renderer, ctxZh, ctxEn context.Context) {
	fmt.Println("\n>>> 场景 2: 错误参数驱动动态文案")

	err := apperr.New(CodeBalanceInsufficient, 99.99)

	status, resp := apiresp.Result[any](renderer, ctxZh, nil, err)
	fmt.Println("  [zh-CN] 动态参数文案")
	printResponse(status, resp)

	status, resp = apiresp.Result[any](renderer, ctxEn, nil, err)
	fmt.Println("  [en] dynamic message")
	printResponse(status, resp)
}

func caseCommonErrors(renderer *apiresp.Renderer, ctx context.Context) {
	fmt.Println("\n>>> 场景 3: 通用错误码（来自 CommonCatalog）")

	status, resp := apiresp.Result[any](renderer, ctx, nil, apperr.New(apiresp.CodeInvalidParam))
	fmt.Println("  参数错误")
	printResponse(status, resp)

	status, resp = apiresp.Result[any](renderer, ctx, nil, apperr.New(apiresp.CodeUnauthorized))
	fmt.Println("  未认证")
	printResponse(status, resp)
}

func caseSystemErrorWithCause(renderer *apiresp.Renderer, ctx context.Context, systemLogCount *int32) {
	fmt.Println("\n>>> 场景 4: 系统错误包装 + 错误链 + 自动日志")

	before := atomic.LoadInt32(systemLogCount)

	dbErr := errors.Wrap(errors.New("database connection failed"), "query user profile failed")
	err := apperr.Wrap(apiresp.CodeDBError, dbErr)

	status, resp := apiresp.Result[any](renderer, ctx, nil, err)
	printResponse(status, resp)
	printLogDelta(before, systemLogCount)
}

func caseSuccess(renderer *apiresp.Renderer, ctx context.Context) {
	fmt.Println("\n>>> 场景 5: 成功响应")
	user := &User{ID: 1, Name: "张三", Email: "zhangsan@example.com"}
	status, resp := apiresp.Result(renderer, ctx, user, nil)
	fmt.Printf("  HTTP Status: %d\n", status)
	fmt.Printf("  Response: {code: %d, msg: %q, data: %+v}\n", resp.Code, resp.Msg, resp.Data)
}

func casePlainErrorFallback(renderer *apiresp.Renderer, ctx context.Context, systemLogCount *int32) {
	fmt.Println("\n>>> 场景 6: 非 coded error 的 unknown fallback")

	before := atomic.LoadInt32(systemLogCount)
	err := errors.New("plain runtime error")
	status, resp := apiresp.Result[any](renderer, ctx, nil, err)
	printResponse(status, resp)
	printLogDelta(before, systemLogCount)
}

func printLogDelta(before int32, counter *int32) {
	after := atomic.LoadInt32(counter)
	fmt.Printf("  系统日志新增: %d\n", after-before)
}

func printResponse[T any](status int, resp *apiresp.Response[T]) {
	fmt.Printf("  HTTP Status: %d\n", status)
	fmt.Printf("  Response: {code: %d, msg: %q}\n", resp.Code, resp.Msg)
}
