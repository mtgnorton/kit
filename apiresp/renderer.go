package apiresp

import (
	"context"

	"gitlab.fx696.com/trade/kit/apperr"
)

type (
	// TraceIDFunc 从 context 提取 trace ID。
	TraceIDFunc func(ctx context.Context) string

	// LogFunc 记录系统级别的错误。
	LogFunc func(ctx context.Context, err error)

	// TranslateFunc 使用格式化参数翻译 i18n key。
	TranslateFunc func(ctx context.Context, key string, args ...any) string

	// MetricsFunc 记录 API 响应指标。
	// code: 业务错误码 (0 = 成功); httpStatus: HTTP 状态码; err: 原始错误 (成功时为 nil)。
	MetricsFunc func(ctx context.Context, code apperr.Code, httpStatus int, err error)
)

const (
	defaultUnknownMsg        = "server internal error"
	defaultUnknownHTTPStatus = 500
	defaultSuccessMsg        = "success"
)

// Renderer 从领域错误中渲染 API 响应。
// 建议在每个应用边界构建一个 renderer 并重复使用。
type Renderer struct {
	traceIDFetcher    TraceIDFunc
	errorLogger       LogFunc
	translator        TranslateFunc
	metricsRecorder   MetricsFunc
	catalog           ErrorCatalog
	unknownCode       apperr.Code
	unknownMsg        string
	unknownHTTPStatus int
	successMsg        string
}

type RendererOption func(*Renderer)

func NewRenderer(opts ...RendererOption) *Renderer {
	r := &Renderer{
		traceIDFetcher:    func(context.Context) string { return "" },
		errorLogger:       func(context.Context, error) {},
		translator:        fallbackTranslate,
		metricsRecorder:   func(context.Context, apperr.Code, int, error) {},
		catalog:           nil,
		unknownCode:       CodeInternal,
		unknownMsg:        defaultUnknownMsg,
		unknownHTTPStatus: defaultUnknownHTTPStatus,
		successMsg:        defaultSuccessMsg,
	}

	for _, opt := range opts {
		if opt != nil {
			opt(r)
		}
	}
	return r
}

func WithTraceIDFetcher(fn TraceIDFunc) RendererOption {
	return func(r *Renderer) {
		if fn != nil {
			r.traceIDFetcher = fn
		}
	}
}

func WithErrorLogger(fn LogFunc) RendererOption {
	return func(r *Renderer) {
		if fn != nil {
			r.errorLogger = fn
		}
	}
}

func WithTranslator(fn TranslateFunc) RendererOption {
	return func(r *Renderer) {
		if fn != nil {
			r.translator = fn
		}
	}
}

func WithCatalog(catalog ErrorCatalog) RendererOption {
	return func(r *Renderer) {
		r.catalog = catalog
	}
}

func WithUnknownError(code apperr.Code, httpStatus int, msg string) RendererOption {
	return func(r *Renderer) {
		if code > 0 {
			r.unknownCode = code
		}
		if httpStatus >= 100 && httpStatus <= 599 {
			r.unknownHTTPStatus = httpStatus
		}
		if msg != "" {
			r.unknownMsg = msg
		}
	}
}

func WithSuccessMsg(msg string) RendererOption {
	return func(r *Renderer) {
		if msg != "" {
			r.successMsg = msg
		}
	}
}

func WithMetrics(fn MetricsFunc) RendererOption {
	return func(r *Renderer) {
		if fn != nil {
			r.metricsRecorder = fn
		}
	}
}

func (r *Renderer) getTraceID(ctx context.Context) string {
	return r.traceIDFetcher(ctx)
}

func (r *Renderer) logError(ctx context.Context, err error) {
	r.errorLogger(ctx, err)
}

func (r *Renderer) translate(ctx context.Context, key string, args ...any) string {
	return r.translator(ctx, key, args...)
}

func (r *Renderer) recordMetrics(ctx context.Context, code apperr.Code, httpStatus int, err error) {
	r.metricsRecorder(ctx, code, httpStatus, err)
}

// fallbackTranslate 在没有配置翻译器时，原样返回 key。
// 参数被有意忽略，因为 key 是 i18n 标识符，而不是格式化字符串。
func fallbackTranslate(_ context.Context, key string, _ ...any) string {
	return key
}
