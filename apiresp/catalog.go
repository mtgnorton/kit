package apiresp

import (
	"net/http"

	"gitlab.fx696.com/trade/kit/apperr"
)

// Descriptor 定义了面向传输层的领域错误码的元数据。
// HTTP 状态码总是通过 StatusFromCode 从错误码前缀中派生。
type Descriptor struct {
	MessageKey string
}

// ErrorCatalog 通过领域错误码解析出传输层描述符 (descriptor)。
type ErrorCatalog interface {
	Lookup(code apperr.Code) (Descriptor, bool)
}

// MapCatalog 是一份基于内存的、使用错误码作为 key 的静态字典。
// 为了代码可读性，应使用具名常量作为 key：
//
//	apiresp.MapCatalog{
//	    errs.CodeInvalidParam: {MessageKey: "error.invalid_param"},
//	    errs.CodeUserNotFound: {MessageKey: "error.user_not_found"},
//	}
type MapCatalog map[apperr.Code]Descriptor

func (c MapCatalog) Lookup(code apperr.Code) (Descriptor, bool) {
	desc, ok := c[code]
	return desc, ok
}

// MergeCatalogs 将多个 catalog 合并为一个。
// 对于相同的错误码，后面的 catalog 会覆盖前面的。
func MergeCatalogs(catalogs ...MapCatalog) MapCatalog {
	merged := make(MapCatalog)
	for _, c := range catalogs {
		for k, v := range c {
			merged[k] = v
		}
	}
	return merged
}

// StatusFromCode 将应用层的错误码前缀映射为 HTTP 状态码。
// 错误码必须为 6 位数字，其中前 3 位数字代表 HTTP 状态码。
// 例如：400001 -> 400, 404111 -> 404, 500001 -> 500。
func StatusFromCode(code apperr.Code, fallback int) int {
	c := code.Int()
	if c < 100000 || c > 999999 {
		return sanitizeStatus(fallback)
	}
	status := c / 1000
	if status >= http.StatusBadRequest && status <= http.StatusNetworkAuthenticationRequired {
		return status
	}
	return sanitizeStatus(fallback)
}

func sanitizeStatus(status int) int {
	if status >= 100 && status <= 599 {
		return status
	}
	return http.StatusInternalServerError
}
