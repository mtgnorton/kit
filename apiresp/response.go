package apiresp

import (
	"context"
	"errors"
	"net/http"

	"gitlab.fx696.com/trade/kit/apperr"
)

// Response 是标准的 API 响应体格式。
// TraceID 不放入响应体，建议通过 HTTP 响应头（如 X-Trace-ID）传递。
type Response[T any] struct {
	Code apperr.Code `json:"code"`
	Msg  string      `json:"msg"`
	Data T           `json:"data,omitempty"`
}

// Result 结合特定的 renderer 实例渲染最终的响应结果。
// 如果传入 nil 的 renderer，会使用一个临时的默认 renderer。
func Result[T any](r *Renderer, ctx context.Context, data T, err error) (int, *Response[T]) {
	if r == nil {
		r = NewRenderer()
	}

	if err == nil {
		status := http.StatusOK
		resp := &Response[T]{
			Code: 0,
			Msg:  r.successMsg,
			Data: data,
		}
		r.log(ctx, LogEvent{
			Err:        nil,
			Code:       resp.Code,
			HTTPStatus: status,
			Msg:        resp.Msg,
			Success:    true,
			System:     false,
			Unknown:    false,
		})
		r.recordMetrics(ctx, 0, status, nil)
		return status, resp
	}

	code, ok := extractCode(err)
	if !ok {
		status := r.unknownHTTPStatus
		resp := &Response[T]{
			Code: r.unknownCode,
			Msg:  r.unknownMsg,
		}
		r.log(ctx, LogEvent{
			Err:        err,
			Code:       resp.Code,
			HTTPStatus: status,
			Msg:        resp.Msg,
			Success:    false,
			System:     isSystemStatus(status),
			Unknown:    true,
		})
		r.recordMetrics(ctx, r.unknownCode, status, err)
		return status, resp
	}

	httpStatus := StatusFromCode(code, r.unknownHTTPStatus)

	desc, hasDesc := r.lookupDescriptor(code)
	msg := deriveMessage(r, ctx, err, desc, hasDesc)
	if msg == "" {
		msg = r.unknownMsg
	}

	resp := &Response[T]{
		Code: code,
		Msg:  msg,
	}
	r.log(ctx, LogEvent{
		Err:        err,
		Code:       resp.Code,
		HTTPStatus: httpStatus,
		Msg:        resp.Msg,
		Success:    false,
		System:     isSystemStatus(httpStatus),
		Unknown:    false,
	})
	r.recordMetrics(ctx, code, httpStatus, err)

	return httpStatus, resp
}

func extractCode(err error) (apperr.Code, bool) {
	if err == nil {
		return 0, false
	}
	if code, ok := apperr.CodeOf(err); ok {
		return code, true
	}
	var coded interface {
		GetCode() apperr.Code
	}
	if errors.As(err, &coded) && coded != nil {
		code := coded.GetCode()
		if code > 0 {
			return code, true
		}
	}
	return 0, false
}

func (r *Renderer) lookupDescriptor(code apperr.Code) (Descriptor, bool) {
	if r.catalog == nil {
		return Descriptor{}, false
	}
	return r.catalog.Lookup(code)
}

func deriveMessage(r *Renderer, ctx context.Context, err error, desc Descriptor, hasDesc bool) string {
	var carrier messageCarrier
	if errors.As(err, &carrier) {
		key := carrier.GetMessageKey()
		if key != "" {
			return r.translate(ctx, key, carrier.GetMessageArgs()...)
		}
	}
	if hasDesc && desc.MessageKey != "" {
		return r.translate(ctx, desc.MessageKey)
	}
	return ""
}

func isSystemStatus(status int) bool {
	return status >= http.StatusInternalServerError
}
