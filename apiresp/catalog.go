package apiresp

import (
	"net/http"

	"gitlab.fx696.com/trade/kit/apperr"
)

// Descriptor defines transport-facing metadata for a domain error code.
// HTTP status is always derived from the code prefix via StatusFromCode.
type Descriptor struct {
	MessageKey string
}

// ErrorCatalog resolves transport descriptor by domain error code.
type ErrorCatalog interface {
	Lookup(code apperr.Code) (Descriptor, bool)
}

// MapCatalog is a static in-memory catalog keyed by error codes.
// Use named constants as keys for readability:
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

// MergeCatalogs merges multiple catalogs into one.
// Later catalogs override earlier ones for the same code.
func MergeCatalogs(catalogs ...MapCatalog) MapCatalog {
	merged := make(MapCatalog)
	for _, c := range catalogs {
		for k, v := range c {
			merged[k] = v
		}
	}
	return merged
}

// StatusFromCode maps application code prefixes to an HTTP status.
// Code must be a 6-digit number where the first 3 digits represent HTTP status.
// Example: 400001 -> 400, 404111 -> 404, 500001 -> 500.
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
