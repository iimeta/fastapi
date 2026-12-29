package common

import (
	"context"
	"net/http"
	"strings"

	"github.com/gogf/gf/v2/encoding/gjson"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/net/gtrace"
	sconsts "github.com/iimeta/fastapi-sdk/v2/consts"
	"github.com/iimeta/fastapi-sdk/v2/sand"
)

// Sand.ai 原生接口的错误格式: {"code":"...","message":"...","details":{...}}
var sandNative = &VideoNative{
	Provider:   sconsts.PROVIDER_SAND,
	IsLogQuiet: true,
	Match: func(path string) bool {
		return path == sand.NATIVE_PATH || strings.HasPrefix(path, sand.NATIVE_PATH+"/")
	},
	Codes: map[int]string{
		http.StatusBadRequest:         "invalid_request",
		http.StatusUnauthorized:       "invalid_api_key",
		http.StatusForbidden:          "permission_denied",
		http.StatusNotFound:           "invalid_request",
		http.StatusTooManyRequests:    "rate_limit_exceeded",
		http.StatusServiceUnavailable: "service_unavailable",
	},
	NotFoundCode: "generation_not_found",
	Parse: func(body []byte) *VideoNativeError {
		j := gjson.New(body)
		return &VideoNativeError{
			Code:    j.Get("code").String(),
			Message: j.Get("message").String(),
			Details: j.Get("details").Val(),
		}
	},
	Body: func(ctx context.Context, e *VideoNativeError) any {

		if e.Code == "" {
			if e.Code = "internal_error"; e.Status == http.StatusServiceUnavailable {
				e.Code = "service_unavailable"
			}
		}

		body := map[string]any{"code": e.Code, "message": e.Message}
		if e.Details != nil {
			body["details"] = e.Details
		}

		return body
	},
	ErrorCodes: sandErrorCodes(http.StatusBadRequest, "insufficient_credits", "model_not_supported"),
	Header:     sandErrorHeader,
}

// Sand.ai 方舟兼容接口的错误格式: {"error":{"code":"...","type":"...","param":"...","message":"..."}}, 字段错误才有 param
var sandArkNative = &VideoNative{
	Provider:   sconsts.PROVIDER_SAND,
	IsLogQuiet: true,
	Match: func(path string) bool {
		return path == sand.ARK_PATH || strings.HasPrefix(path, sand.ARK_PATH+"/")
	},
	Codes: map[int]string{
		http.StatusBadRequest:         "InvalidParameter",
		http.StatusUnauthorized:       "AuthenticationError",
		http.StatusForbidden:          "AccessDenied",
		http.StatusNotFound:           "ResourceNotFound",
		http.StatusTooManyRequests:    "RateLimitExceeded",
		http.StatusServiceUnavailable: "ServiceUnavailable",
	},
	NotFoundCode: "ResourceNotFound",
	Parse: func(body []byte) *VideoNativeError {
		j := gjson.New(body)
		return &VideoNativeError{
			Code:    j.Get("error.code").String(),
			Message: j.Get("error.message").String(),
			Param:   j.Get("error.param").String(),
			Type:    j.Get("error.type").String(),
			Details: j.Get("error.details").Val(),
		}
	},
	Body: func(ctx context.Context, e *VideoNativeError) any {

		if e.Code == "" {
			if e.Code = "InternalServiceError"; e.Status == http.StatusServiceUnavailable {
				e.Code = "ServiceUnavailable"
			}
		}

		if e.Type == "" {
			e.Type = strings.ReplaceAll(http.StatusText(e.Status), " ", "")
		}

		body := map[string]any{"code": e.Code, "type": e.Type, "message": e.Message}
		if e.Param != "" {
			body["param"] = e.Param
		}
		if e.Details != nil {
			body["details"] = e.Details
		}

		return map[string]any{"error": body}
	},
	ErrorCodes: sandErrorCodes(http.StatusBadRequest, "InsufficientBalance", "InvalidEndpointOrModel.NotFound"),
	Header:     sandErrorHeader,
}

// Sand.ai 素材接口的错误格式: {"code":"00003","message":"...","details":null}
var sandAssetNative = &VideoNative{
	Provider:   sconsts.PROVIDER_SAND,
	IsLogQuiet: true,
	Match: func(path string) bool {
		return path == sand.ASSET_PATH || strings.HasPrefix(path, sand.ASSET_PATH+"/")
	},
	Codes: map[int]string{
		http.StatusBadRequest:           "00003",
		http.StatusUnauthorized:         "00001",
		http.StatusForbidden:            "00002",
		http.StatusNotFound:             "00005",
		http.StatusUnsupportedMediaType: "00003",
		http.StatusTooManyRequests:      "00009",
	},
	NotFoundCode: "00005",
	Parse:        sandNative.Parse,
	Body: func(ctx context.Context, e *VideoNativeError) any {
		if e.Code == "" {
			e.Code = "00006"
		}
		return map[string]any{"code": e.Code, "message": e.Message, "details": e.Details}
	},
	// 没有可用的模型或额度不足时不能上传
	ErrorCodes: sandErrorCodes(http.StatusForbidden, "00002", "00002"),
	Header:     sandErrorHeader,
}

// 官方的余额不足和模型不可用都是 400, 与网关默认的状态码不同
func sandErrorCodes(status int, quotaCode, modelCode string) map[string]*VideoNativeError {

	errorCodes := make(map[string]*VideoNativeError)

	for _, code := range []string{"insufficient_quota", "group_insufficient_quota", "reseller_insufficient_quota",
		"account_quota_expired", "app_quota_expired", "key_quota_expired", "reseller_quota_expired"} {
		errorCodes[code] = &VideoNativeError{Status: status, Code: quotaCode}
	}

	for _, code := range []string{"model_not_found", "group_not_found", "unsupported_endpoint", "unsupported_billing_method_model", "unsupported_billing_method_group"} {
		errorCodes[code] = &VideoNativeError{Status: status, Code: modelCode}
	}

	return errorCodes
}

func sandErrorHeader(ctx context.Context, e *VideoNativeError) map[string]string {

	header := map[string]string{"X-Request-Id": gtrace.GetTraceID(ctx)}

	if e.Status == http.StatusUnauthorized {
		header["WWW-Authenticate"] = "Bearer"
	}

	return header
}

// SandRoutes 官方接口路径和支持的方法
var SandRoutes = map[string]string{
	sand.NATIVE_PATH:                      http.MethodPost,
	sand.NATIVE_PATH + "/{generation_id}": http.MethodGet,
	sand.ARK_PATH:                         http.MethodPost,
	sand.ARK_PATH + "/{task_id}":          http.MethodGet,
	sand.ASSET_PATH:                       http.MethodPost,
	sand.ASSET_PATH + "/{asset_id}":       http.MethodGet + ", " + http.MethodDelete,
}

func SandMethodNotAllowed(allow string) func(r *ghttp.Request) {
	return func(r *ghttp.Request) {

		status, code := http.StatusMethodNotAllowed, "invalid_request"
		if sandArkNative.Match(r.URL.Path) {
			code = "InvalidParameter"
		} else if sandAssetNative.Match(r.URL.Path) {
			// 素材接口的方法错误官方返回 400
			status, code = http.StatusBadRequest, "00010"
		}

		r.Response.Header().Set("Allow", allow)
		r.SetError(&VideoNativeError{Status: status, Code: code, Message: "Method " + r.Method + " is not allowed for this resource."})
	}
}
