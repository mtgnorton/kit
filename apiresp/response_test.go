package apiresp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"gitlab.fx696.com/trade/kit/apperr"
)

func TestRendererResultSuccess(t *testing.T) {
	r := NewRenderer(WithTraceIDFetcher(func(context.Context) string { return "trace-123" }))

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
	if resp.TraceID != "trace-123" {
		t.Fatalf("trace_id = %q, want %q", resp.TraceID, "trace-123")
	}
}

func TestRendererResultSuccessCustomMsg(t *testing.T) {
	r := NewRenderer(WithSuccessMsg("操作成功"))

	_, resp := Result(r, context.Background(), "ok", nil)
	if resp.Msg != "操作成功" {
		t.Fatalf("msg = %q, want %q", resp.Msg, "操作成功")
	}
}

func TestRendererUsesCatalogForBusinessError(t *testing.T) {
	var logged int32

	const codeUserNotFound apperr.Code = 404001

	r := NewRenderer(
		WithCatalog(MapCatalog{
			codeUserNotFound: {MessageKey: "error.user_not_found"},
		}),
		WithErrorLogger(func(context.Context, error) { atomic.AddInt32(&logged, 1) }),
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
	if resp.Msg != "translated:error.user_not_found" {
		t.Fatalf("msg = %q", resp.Msg)
	}
	if atomic.LoadInt32(&logged) != 1 {
		t.Fatalf("business error should be logged once")
	}
}

func TestRendererMessageAnnotationOverridesCatalogKey(t *testing.T) {
	r := NewRenderer(
		WithCatalog(MapCatalog{
			CodeInvalidParam: {MessageKey: "error.default"},
		}),
		WithTranslator(func(_ context.Context, key string, args ...any) string {
			if len(args) == 0 {
				return "translated:" + key
			}
			return "translated:" + fmt.Sprintf(key, args...)
		}),
	)

	err := WithMessage(apperr.New(CodeInvalidParam), "error.custom.%s", "x")
	status, resp := Result(r, context.Background(), any(nil), err)
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", status, http.StatusBadRequest)
	}
	if resp.Msg != "translated:error.custom.x" {
		t.Fatalf("msg = %q", resp.Msg)
	}
}

func TestRendererSystemErrorLogged(t *testing.T) {
	var logged int32
	r := NewRenderer(
		WithCatalog(MapCatalog{
			CodeExternalService: {MessageKey: "error.db_error"},
		}),
		WithErrorLogger(func(context.Context, error) { atomic.AddInt32(&logged, 1) }),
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
		WithErrorLogger(func(context.Context, error) { atomic.AddInt32(&logged, 1) }),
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
	if desc.MessageKey != "error.invalid_param" {
		t.Fatalf("MessageKey = %q, want %q", desc.MessageKey, "error.invalid_param")
	}
}

func TestMergeCatalogs(t *testing.T) {
	const codeUserNotFound apperr.Code = 404001
	biz := MapCatalog{
		codeUserNotFound: {MessageKey: "error.user_not_found"},
	}
	merged := MergeCatalogs(CommonCatalog, biz)

	desc, ok := merged.Lookup(codeUserNotFound)
	if !ok || desc.MessageKey != "error.user_not_found" {
		t.Fatalf("merged should contain 404001, got ok=%v desc=%+v", ok, desc)
	}

	desc, ok = merged.Lookup(CodeInvalidParam)
	if !ok || desc.MessageKey != "error.invalid_param" {
		t.Fatalf("merged should contain CodeInvalidParam, got ok=%v desc=%+v", ok, desc)
	}
}

type formatAwareErr struct{}

func (formatAwareErr) Error() string { return "plain" }

func (formatAwareErr) Format(s fmt.State, verb rune) {
	if verb == 'v' && s.Flag('+') {
		fmt.Fprint(s, "with-stack")
		return
	}
	fmt.Fprint(s, "plain")
}

func TestWithMessagePreservesFormatter(t *testing.T) {
	err := WithMessage(apperr.Wrap(CodeDBError, formatAwareErr{}), "error.db_error")
	got := fmt.Sprintf("%+v", err)
	if !strings.Contains(got, "with-stack") {
		t.Fatalf("formatted error should preserve wrapped formatter output, got: %q", got)
	}
}

func TestWithMessageTypedNilReturnsNil(t *testing.T) {
	var appErr *apperr.Error
	var err error = appErr

	got := WithMessage(err, "error.any")
	if got != nil {
		t.Fatalf("WithMessage typed nil should return nil")
	}
}

func TestRendererTypedNilAppErrFallsBackToUnknown(t *testing.T) {
	var logged int32
	r := NewRenderer(WithErrorLogger(func(context.Context, error) {
		atomic.AddInt32(&logged, 1)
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
