package apiresp

import "gitlab.fx696.com/trade/kit/apperr"

// 公共错误码常量。
// 错误码必须是一个 6 位数字：前 3 位数字代表 HTTP 状态码。
const (
	// 4xx - 客户端错误
	CodeBadRequest      apperr.Code = 400000 // 通用请求错误
	CodeInvalidParam    apperr.Code = 400001 // 参数校验失败
	CodeUnauthorized    apperr.Code = 401000 // 未认证
	CodeForbidden       apperr.Code = 403000 // 无权限
	CodeNotFound        apperr.Code = 404000 // 资源不存在
	CodeConflict        apperr.Code = 409000 // 资源冲突
	CodeTooManyRequests apperr.Code = 429000 // 请求频率超限

	// 5xx - 服务端错误
	CodeInternal           apperr.Code = 500000 // 通用内部错误
	CodeDBError            apperr.Code = 500001 // 数据库错误
	CodeCacheError         apperr.Code = 500002 // 缓存错误
	CodeExternalService    apperr.Code = 502000 // 外部服务错误
	CodeServiceUnavailable apperr.Code = 503000 // 服务不可用
)

// CommonCatalog 为常见的错误提供默认的消息 key。
// 其他项目可以通过 MergeCatalogs 将此默认 catalog 与项目自己的 catalog 合并。
var CommonCatalog = MapCatalog{
	CodeBadRequest:         {MessageKey: "error.bad_request"},
	CodeInvalidParam:       {MessageKey: "error.invalid_param"},
	CodeUnauthorized:       {MessageKey: "error.unauthorized"},
	CodeForbidden:          {MessageKey: "error.forbidden"},
	CodeNotFound:           {MessageKey: "error.not_found"},
	CodeConflict:           {MessageKey: "error.conflict"},
	CodeTooManyRequests:    {MessageKey: "error.too_many_requests"},
	CodeInternal:           {MessageKey: "error.internal"},
	CodeDBError:            {MessageKey: "error.db_error"},
	CodeCacheError:         {MessageKey: "error.cache_error"},
	CodeExternalService:    {MessageKey: "error.external_service"},
	CodeServiceUnavailable: {MessageKey: "error.service_unavailable"},
}
