package apiresp

import (
	"context"

	"gitlab.fx696.com/trade/kit/apperr"
)

type (
	// TraceIDFunc extracts trace ID from context.
	TraceIDFunc func(ctx context.Context) string

	// LogFunc records system-level errors.
	LogFunc func(ctx context.Context, err error)

	// TranslateFunc translates i18n key with format args.
	TranslateFunc func(ctx context.Context, key string, args ...any) string
)

const (
	defaultUnknownMsg        = "server internal error"
	defaultUnknownHTTPStatus = 500
	defaultSuccessMsg        = "success"
)

// Renderer renders API responses from domain errors.
// Build one renderer per application boundary and reuse it.
type Renderer struct {
	traceIDFetcher    TraceIDFunc
	errorLogger       LogFunc
	translator        TranslateFunc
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

func (r *Renderer) getTraceID(ctx context.Context) string {
	return r.traceIDFetcher(ctx)
}

func (r *Renderer) logError(ctx context.Context, err error) {
	r.errorLogger(ctx, err)
}

func (r *Renderer) translate(ctx context.Context, key string, args ...any) string {
	return r.translator(ctx, key, args...)
}

// fallbackTranslate returns the key as-is when no translator is configured.
// Args are intentionally ignored because the key is an i18n identifier, not a format string.
func fallbackTranslate(_ context.Context, key string, _ ...any) string {
	return key
}
