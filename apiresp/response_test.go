package apiresp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"

	"gitlab.fx696.com/trade/kit/apperr"
)

func TestRendererResultSuccess(t *testing.T) {
	var logged int32
	var event LogEvent

	r := NewRenderer(
		WithLogger(func(_ context.Context, e LogEvent) {
			atomic.AddInt32(&logged, 1)
			event = e
		}),
	)

	status, resp := Result(r, context.Background(), "ok", nil)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want %d", status, http.StatusOK)
	}
	if resp.Code != 0 || resp.Msg != "success" {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if resp.Data != "ok" {
		t.Fatalf("data = %q, want %q", resp.Data, "ok")
	}
	if atomic.LoadInt32(&logged) != 1 {
		t.Fatalf("success response should be logged once")
	}
	if !event.Success {
		t.Fatalf("event.Success = false, want true")
	}
	if event.Err != nil {
		t.Fatalf("event.Err = %v, want nil", event.Err)
	}
	if event.Code != 0 || event.HTTPStatus != http.StatusOK || event.Msg != "success" {
		t.Fatalf("unexpected event: %+v", event)
	}
	if event.Caller != "" {
		t.Fatalf("default logger caller should be empty, got %q", event.Caller)
	}
	if event.System || event.Unknown {
		t.Fatalf("success event should not be system/unknown: %+v", event)
	}
}

func TestRendererResultSuccessCustomMsg(t *testing.T) {
	r := NewRenderer(WithSuccessMsg("操作成功"))

	_, resp := Result(r, context.Background(), "ok", nil)
	if resp.Msg != "操作成功" {
		t.Fatalf("msg = %q, want %q", resp.Msg, "操作成功")
	}
}

func TestRendererResultSuccessCustomCode(t *testing.T) {
	const successCode apperr.Code = 200

	var logged int32
	var event LogEvent
	var metricCode apperr.Code
	var metricStatus int
	var metricErr error

	r := NewRenderer(
		WithSuccessCode(successCode),
		WithLogger(func(_ context.Context, e LogEvent) {
			atomic.AddInt32(&logged, 1)
			event = e
		}),
		WithMetrics(func(_ context.Context, code apperr.Code, httpStatus int, err error) {
			metricCode = code
			metricStatus = httpStatus
			metricErr = err
		}),
	)

	status, resp := Result(r, context.Background(), "ok", nil)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want %d", status, http.StatusOK)
	}
	if resp.Code != successCode {
		t.Fatalf("code = %d, want %d", resp.Code, successCode)
	}
	if atomic.LoadInt32(&logged) != 1 {
		t.Fatalf("success response should be logged once")
	}
	if event.Code != successCode {
		t.Fatalf("event code = %d, want %d", event.Code, successCode)
	}
	if metricCode != successCode || metricStatus != http.StatusOK || metricErr != nil {
		t.Fatalf("unexpected metric: code=%d status=%d err=%v", metricCode, metricStatus, metricErr)
	}
}

func TestRendererUsesCatalogForBusinessError(t *testing.T) {
	var logged int32

	const codeUserNotFound apperr.Code = 404001

	r := NewRenderer(
		WithCatalog(MapCatalog{
			codeUserNotFound: {MessageKey: "user_not_found"},
		}),
		WithLogger(func(_ context.Context, e LogEvent) {
			atomic.AddInt32(&logged, 1)
			if e.Success {
				t.Fatalf("business error event must not be success")
			}
			if e.System {
				t.Fatalf("business error event must not be system")
			}
			if e.Unknown {
				t.Fatalf("coded business error event must not be unknown")
			}
			if e.Code != codeUserNotFound {
				t.Fatalf("event code = %d, want %d", e.Code, codeUserNotFound)
			}
			if e.HTTPStatus != http.StatusNotFound {
				t.Fatalf("event status = %d, want %d", e.HTTPStatus, http.StatusNotFound)
			}
		}),
		WithTranslator(func(_ context.Context, key string, args ...any) string {
			if len(args) == 0 {
				return "translated:" + key
			}
			return "translated:" + fmt.Sprintf(key, args...)
		}),
	)

	err := apperr.New(codeUserNotFound)
	status, resp := Result(r, context.Background(), any(nil), err)

	if status != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", status, http.StatusNotFound)
	}
	if resp.Code != codeUserNotFound {
		t.Fatalf("code = %d, want %d", resp.Code, codeUserNotFound)
	}
	if resp.Msg != "translated:user_not_found" {
		t.Fatalf("msg = %q", resp.Msg)
	}
	if atomic.LoadInt32(&logged) != 1 {
		t.Fatalf("business error should be logged once")
	}
}

func TestRendererUsesCatalogKeyAndDynamicArgs(t *testing.T) {
	r := NewRenderer(
		WithCatalog(MapCatalog{
			CodeInvalidParam: {MessageKey: "invalid_param_with_field"},
		}),
		WithTranslator(func(_ context.Context, key string, args ...any) string {
			if len(args) == 0 {
				return "translated:" + key
			}
			return fmt.Sprintf("translated:%s|%v", key, args)
		}),
	)

	err := apperr.New(CodeInvalidParam, "age")
	status, resp := Result(r, context.Background(), any(nil), err)
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", status, http.StatusBadRequest)
	}
	if resp.Msg != "translated:invalid_param_with_field|[age]" {
		t.Fatalf("msg = %q", resp.Msg)
	}
}

func TestRendererSystemErrorLogged(t *testing.T) {
	var logged int32
	r := NewRenderer(
		WithCatalog(MapCatalog{
			CodeExternalService: {MessageKey: "db_error"},
		}),
		WithLogger(func(_ context.Context, e LogEvent) {
			atomic.AddInt32(&logged, 1)
			if e.Success {
				t.Fatalf("system error event must not be success")
			}
			if !e.System {
				t.Fatalf("system error event should be system")
			}
			if e.Unknown {
				t.Fatalf("coded system error should not be unknown")
			}
			if e.Code != CodeExternalService {
				t.Fatalf("event code = %d, want %d", e.Code, CodeExternalService)
			}
			if e.HTTPStatus != http.StatusBadGateway {
				t.Fatalf("event status = %d, want %d", e.HTTPStatus, http.StatusBadGateway)
			}
		}),
	)

	err := apperr.Wrap(CodeExternalService, errors.New("db down"))
	status, resp := Result(r, context.Background(), any(nil), err)
	if status != http.StatusBadGateway {
		t.Fatalf("status = %d, want %d", status, http.StatusBadGateway)
	}
	if resp.Code != CodeExternalService {
		t.Fatalf("code = %d, want %d", resp.Code, CodeExternalService)
	}
	if atomic.LoadInt32(&logged) != 1 {
		t.Fatalf("system error should be logged once")
	}
}

func TestRendererUnknownNonCodedError(t *testing.T) {
	var logged int32
	r := NewRenderer(
		WithLogger(func(_ context.Context, e LogEvent) {
			atomic.AddInt32(&logged, 1)
			if e.Success {
				t.Fatalf("unknown error event must not be success")
			}
			if !e.System {
				t.Fatalf("unknown error event should be system")
			}
			if !e.Unknown {
				t.Fatalf("non-coded error event should be unknown")
			}
			if e.Code != 599999 || e.HTTPStatus != http.StatusInternalServerError || e.Msg != "unknown" {
				t.Fatalf("unexpected event: %+v", e)
			}
		}),
		WithUnknownError(599999, http.StatusInternalServerError, "unknown"),
	)

	status, resp := Result(r, context.Background(), any(nil), errors.New("boom"))
	if status != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", status, http.StatusInternalServerError)
	}
	if resp.Code != 599999 || resp.Msg != "unknown" {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if atomic.LoadInt32(&logged) != 1 {
		t.Fatalf("unknown error should be logged once")
	}
}

func TestStatusFromCodeRequires6Digits(t *testing.T) {
	if got := StatusFromCode(4001, 500); got != 500 {
		t.Fatalf("StatusFromCode(4001) = %d, want 500", got)
	}
	if got := StatusFromCode(40001, 500); got != 500 {
		t.Fatalf("StatusFromCode(40001) = %d, want 500", got)
	}
	if got := StatusFromCode(400001, 500); got != 400 {
		t.Fatalf("StatusFromCode(400001) = %d, want 400", got)
	}
}

func TestStatusFromCodeOnlyAllows4xx5xx(t *testing.T) {
	if got := StatusFromCode(200001, 500); got != 500 {
		t.Fatalf("StatusFromCode(200001) = %d, want 500", got)
	}
	if got := StatusFromCode(399999, 500); got != 500 {
		t.Fatalf("StatusFromCode(399999) = %d, want 500", got)
	}
}

func TestCommonCatalogLookup(t *testing.T) {
	desc, ok := CommonCatalog.Lookup(CodeInvalidParam)
	if !ok {
		t.Fatal("CommonCatalog should contain CodeInvalidParam")
	}
	if desc.MessageKey != "invalid_param" {
		t.Fatalf("MessageKey = %q, want %q", desc.MessageKey, "invalid_param")
	}
}

func TestMergeCatalogs(t *testing.T) {
	const codeUserNotFound apperr.Code = 404001
	biz := MapCatalog{
		codeUserNotFound: {MessageKey: "user_not_found"},
	}
	merged := MergeCatalogs(CommonCatalog, biz)

	desc, ok := merged.Lookup(codeUserNotFound)
	if !ok || desc.MessageKey != "user_not_found" {
		t.Fatalf("merged should contain 404001, got ok=%v desc=%+v", ok, desc)
	}

	desc, ok = merged.Lookup(CodeInvalidParam)
	if !ok || desc.MessageKey != "invalid_param" {
		t.Fatalf("merged should contain CodeInvalidParam, got ok=%v desc=%+v", ok, desc)
	}
}

func TestRendererTypedNilAppErrFallsBackToUnknown(t *testing.T) {
	var logged int32
	r := NewRenderer(WithLogger(func(_ context.Context, e LogEvent) {
		atomic.AddInt32(&logged, 1)
		if !e.Unknown {
			t.Fatalf("typed nil should be marked unknown")
		}
		if !e.System {
			t.Fatalf("typed nil should be treated as system")
		}
	}))

	var appErr *apperr.Error
	var err error = appErr
	status, resp := Result[any](r, context.Background(), nil, err)

	if status != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", status, http.StatusInternalServerError)
	}
	if resp.Code != CodeInternal {
		t.Fatalf("code = %d, want %d", resp.Code, CodeInternal)
	}
	if atomic.LoadInt32(&logged) != 1 {
		t.Fatalf("typed nil should be treated as unknown and logged once")
	}
}
