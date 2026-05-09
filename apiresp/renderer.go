package apiresp

import (
	"context"

	"gitlab.fx696.com/trade/kit/apperr"
	"gitlab.fx696.com/trade/kit/internal/callerx"
)

type (
	// LogEvent 描述一次最终响应的日志上下文。
	// 字段值与客户端最终接收到的响应保持一致。
	LogEvent struct {
		Err        error
		Code       apperr.Code
		HTTPStatus int
		Msg        string
		Caller     string
		Success    bool
		System     bool
		Unknown    bool
	}

	// LogFunc 记录一次响应日志事件（成功/失败都会调用）。
	LogFunc func(ctx context.Context, event LogEvent)

	// TranslateFunc 使用格式化参数翻译 i18n key。
	TranslateFunc func(ctx context.Context, key string, args ...any) string

	// MetricsFunc 记录 API 响应指标。
	// code: 响应业务码；httpStatus: HTTP 状态码; err: 原始错误 (成功时为 nil)。
	MetricsFunc func(ctx context.Context, code apperr.Code, httpStatus int, err error)
)

const (
	defaultUnknownMsg        = "server internal error"
	defaultUnknownHTTPStatus = 500
	defaultSuccessCode       = 0
	defaultSuccessMsg        = "success"
)

var apirespCallerSkipPrefixes = []string{
	"gitlab.fx696.com/trade/kit/apiresp.",
}

// Renderer 从领域错误中渲染 API 响应。
// 建议在每个应用边界构建一个 renderer 并重复使用。
type Renderer struct {
	logger            LogFunc
	loggerCaller      bool
	translator        TranslateFunc
	metricsRecorder   MetricsFunc
	catalog           ErrorCatalog
	unknownCode       apperr.Code
	unknownMsg        string
	unknownHTTPStatus int
	successCode       apperr.Code
	successMsg        string
}

type RendererOption func(*Renderer)

func NewRenderer(opts ...RendererOption) *Renderer {
	r := &Renderer{
		translator:        fallbackTranslate,
		metricsRecorder:   func(context.Context, apperr.Code, int, error) {},
		catalog:           nil,
		unknownCode:       CodeInternal,
		unknownMsg:        defaultUnknownMsg,
		unknownHTTPStatus: defaultUnknownHTTPStatus,
		successCode:       defaultSuccessCode,
		successMsg:        defaultSuccessMsg,
	}

	for _, opt := range opts {
		if opt != nil {
			opt(r)
		}
	}
	return r
}

func WithLogger(fn LogFunc) RendererOption {
	return func(r *Renderer) {
		if fn != nil {
			r.logger = fn
		}
	}
}

func WithLoggerCaller(enable bool) RendererOption {
	return func(r *Renderer) {
		r.loggerCaller = enable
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

func WithSuccessCode(code apperr.Code) RendererOption {
	return func(r *Renderer) {
		r.successCode = code
	}
}

func WithMetrics(fn MetricsFunc) RendererOption {
	return func(r *Renderer) {
		if fn != nil {
			r.metricsRecorder = fn
		}
	}
}

func (r *Renderer) log(ctx context.Context, event LogEvent) {
	if r.logger == nil {
		return
	}
	if r.loggerCaller {
		event.Caller = callerx.FirstOutside(0, apirespCallerSkipPrefixes...)
	}
	r.logger(ctx, event)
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
