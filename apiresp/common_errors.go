package apiresp

import "gitlab.fx696.com/trade/kit/apperr"

// CommonCatalog 在 define() 调用过程中自动填充。
// 其他项目可以通过 MergeCatalogs 将此默认 catalog 与项目自己的 catalog 合并。
var CommonCatalog = MapCatalog{}

// define 同时注册错误码和消息 key，实现单一数据源。
func define(code int, msgKey string) apperr.Code {
	c := apperr.Code(code)
	CommonCatalog[c] = Descriptor{MessageKey: msgKey}
	return c
}

// 公共错误码。
// 错误码必须是一个 6 位数字：前 3 位数字代表 HTTP 状态码。
var (
	// 4xx - 客户端错误
	CodeBadRequest      = define(400000, "error.bad_request")       // 通用请求错误
	CodeInvalidParam    = define(400001, "error.invalid_param")     // 参数校验失败
	CodeUnauthorized    = define(401000, "error.unauthorized")      // 未认证
	CodeForbidden       = define(403000, "error.forbidden")         // 无权限
	CodeNotFound        = define(404000, "error.not_found")         // 资源不存在
	CodeConflict        = define(409000, "error.conflict")          // 资源冲突
	CodeTooManyRequests = define(429000, "error.too_many_requests") // 请求频率超限

	// 5xx - 服务端错误
	CodeInternal           = define(500000, "error.internal")            // 通用内部错误
	CodeDBError            = define(500001, "error.db_error")            // 数据库错误
	CodeCacheError         = define(500002, "error.cache_error")         // 缓存错误
	CodeExternalService    = define(502000, "error.external_service")    // 外部服务错误
	CodeServiceUnavailable = define(503000, "error.service_unavailable") // 服务不可用
)
