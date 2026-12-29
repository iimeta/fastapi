package common

import (
	"context"
	"net/http"
	"strings"

	"github.com/gogf/gf/v2/encoding/gjson"
	"github.com/gogf/gf/v2/errors/gcode"
	"github.com/gogf/gf/v2/errors/gerror"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/net/gtrace"
	"github.com/gogf/gf/v2/util/gconv"
	sconsts "github.com/iimeta/fastapi-sdk/v2/consts"
	serrors "github.com/iimeta/fastapi-sdk/v2/errors"
	"github.com/iimeta/fastapi/v2/internal/consts"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/utility/logger"
)

// VideoNativeError 返回给客户端的厂商官方格式错误
type VideoNativeError struct {
	Status  int
	Code    string
	Message string
	Param   string
	Type    string
	Details any // 部分厂商的错误详情, 原样返回
}

func (e *VideoNativeError) Error() string {
	return e.Code + ": " + e.Message
}

// VideoNative 厂商官方视频接口的路径和错误格式
type VideoNative struct {
	Provider       string
	Match          func(path string) bool                             // 是否为该厂商的官方视频接口
	Codes          map[int]string                                     // 网关自身错误按状态码对应的官方错误码
	NotFoundCode   string                                             // 任务不存在时的官方错误码
	NotFoundStatus int                                                // 任务不存在时的官方状态码, 默认 404
	Parse          func(body []byte) *VideoNativeError                // 解析上游错误响应体
	Body           func(ctx context.Context, e *VideoNativeError) any // 组装官方错误响应体

	// 以下为可选项
	ErrorCodes   map[string]*VideoNativeError                                     // 网关自身错误按网关错误码对应的官方状态码和错误码, 优先于 Codes
	AccountError *VideoNativeError                                                // 渠道账号错误(欠费、密钥失效等)对外的状态码和错误码, 为空时保持上游的值
	Header       func(ctx context.Context, e *VideoNativeError) map[string]string // 错误响应需要附带的响应头
	IsLogQuiet   bool                                                             // 正文可能是整个文件或带签名的下载链接, 不写入调试日志
}

var videoNatives = []*VideoNative{
	sandNative,
	sandAssetNative,
	sandArkNative, // 路径包含火山的路径, 需要排在前面
	{
		Provider: sconsts.PROVIDER_VOLC_ENGINE,
		Match: func(path string) bool {
			return strings.Contains(path, "/contents/generations/tasks")
		},
		Codes: map[int]string{
			http.StatusBadRequest:      "InvalidParameter",
			http.StatusUnauthorized:    "AuthenticationError",
			http.StatusForbidden:       "AccessDenied",
			http.StatusNotFound:        "InvalidEndpointOrModel.NotFound",
			http.StatusTooManyRequests: "QuotaExceeded",
		},
		NotFoundCode: "NotFound.TaskId",
		Parse: func(body []byte) *VideoNativeError {
			j := gjson.New(body)
			return &VideoNativeError{
				Code:    j.Get("error.code").String(),
				Message: j.Get("error.message").String(),
				Param:   j.Get("error.param").String(),
				Type:    j.Get("error.type").String(),
			}
		},
		Body: func(ctx context.Context, e *VideoNativeError) any {

			if e.Code == "" {
				e.Code = "InternalServiceError"
			}

			if e.Type == "" {
				e.Type = strings.ReplaceAll(http.StatusText(e.Status), " ", "")
			}

			// 上游文案末尾自带上游的请求号, 换成网关的
			message := e.Message
			if i := strings.Index(strings.ToLower(message), "request id:"); i >= 0 {
				message = strings.TrimSpace(message[:i])
			}

			return map[string]any{"error": map[string]any{
				"code":    e.Code,
				"message": message + " Request id: " + gtrace.GetTraceID(ctx),
				"param":   e.Param,
				"type":    e.Type,
			}}
		},
	},
	{
		Provider: sconsts.PROVIDER_BAILIAN,
		Match: func(path string) bool {
			return strings.Contains(path, "/services/aigc/video-generation/") || path == "/api/v1/tasks" || strings.HasPrefix(path, "/api/v1/tasks/")
		},
		Codes: map[int]string{
			http.StatusBadRequest:      "InvalidParameter",
			http.StatusUnauthorized:    "InvalidApiKey",
			http.StatusForbidden:       "AccessDenied",
			http.StatusNotFound:        "ModelNotFound",
			http.StatusTooManyRequests: "Throttling.AllocationQuota",
		},
		NotFoundCode: "NotFound",
		Parse: func(body []byte) *VideoNativeError {
			j := gjson.New(body)
			return &VideoNativeError{
				Code:    j.Get("code").String(),
				Message: j.Get("message").String(),
			}
		},
		Body: func(ctx context.Context, e *VideoNativeError) any {

			if e.Code == "" {
				e.Code = "InternalError"
			}

			return map[string]any{
				"code":       e.Code,
				"message":    e.Message,
				"request_id": gtrace.GetTraceID(ctx),
			}
		},
	},
	{
		// 查询接口 /v1/videos/{request_id} 与 OpenAI 格式共用路径, 不在这里处理
		Provider: sconsts.PROVIDER_X,
		Match: func(path string) bool {
			return path == "/v1/videos/generations" || strings.HasPrefix(path, "/v1/videos/generations/")
		},
		Codes: map[int]string{
			http.StatusBadRequest:      "invalid_argument",
			http.StatusUnauthorized:    "unauthenticated",
			http.StatusForbidden:       "permission_denied",
			http.StatusNotFound:        "not_found",
			http.StatusTooManyRequests: "resource_exhausted",
		},
		NotFoundCode: "not_found",
		Parse: func(body []byte) *VideoNativeError {

			j := gjson.New(body)

			// 错误信息可能是字符串, 也可能是 {code, message}
			if message := j.Get("error.message").String(); message != "" {
				return &VideoNativeError{Code: j.Get("error.code").String(), Message: message}
			}

			e := &VideoNativeError{Code: j.Get("code").String()}
			e.Message, _ = j.Get("error").Val().(string)

			return e
		},
		Body: func(ctx context.Context, e *VideoNativeError) any {

			if e.Code == "" {
				e.Code = "internal_error"
			}

			return map[string]any{
				"code":  e.Code,
				"error": e.Message,
			}
		},
	},
	{
		Provider: sconsts.PROVIDER_MINIMAX,
		Match: func(path string) bool {
			return path == "/v2/video_generation" || strings.HasPrefix(path, "/v2/query/video_generation")
		},
		Codes: map[int]string{
			http.StatusBadRequest:          "bad_request_error",
			http.StatusUnauthorized:        "authorized_error",
			http.StatusPaymentRequired:     "insufficient_balance_error",
			http.StatusForbidden:           "authorized_error",
			http.StatusNotFound:            "bad_request_error",
			http.StatusUnprocessableEntity: "unprocessable_entity_error",
			http.StatusTooManyRequests:     "rate_limit_error",
		},
		NotFoundCode:   "bad_request_error",
		NotFoundStatus: http.StatusBadRequest,
		Parse: func(body []byte) *VideoNativeError {
			j := gjson.New(body)
			return &VideoNativeError{
				Code:    j.Get("error.type").String(),
				Message: j.Get("error.message").String(),
			}
		},
		Body: func(ctx context.Context, e *VideoNativeError) any {

			if e.Code == "" {
				e.Code = "server_error"
			}

			return map[string]any{
				"type": "error",
				"error": map[string]any{
					"type":      e.Code,
					"message":   e.Message,
					"http_code": gconv.String(e.Status),
				},
				"request_id": gtrace.GetTraceID(ctx),
			}
		},
	},
	{
		Provider:   sconsts.PROVIDER_KLING,
		IsLogQuiet: true,
		Match: func(path string) bool {
			return path == "/kling" || strings.HasPrefix(path, "/kling/")
		},
		Codes: map[int]string{
			http.StatusBadRequest:          "1201",
			http.StatusUnauthorized:        "1002",
			http.StatusForbidden:           "1103",
			http.StatusNotFound:            "1203",
			http.StatusTooManyRequests:     "1101",
			http.StatusInternalServerError: "5000",
			http.StatusServiceUnavailable:  "5001",
			http.StatusGatewayTimeout:      "5002",
		},
		NotFoundCode: "1203",
		ErrorCodes: map[string]*VideoNativeError{
			"invalid_request_error": {Status: http.StatusUnauthorized, Code: "1001"}, // 没有传密钥
			"model_disabled":        {Status: http.StatusForbidden, Code: "1103"},
			"group_disabled":        {Status: http.StatusForbidden, Code: "1103"},
			"group_expired":         {Status: http.StatusForbidden, Code: "1103"},
			"unsupported_endpoint":  {Status: http.StatusNotFound, Code: "1203"},
			"unknown_url":           {Status: http.StatusNotFound, Code: "1202"},
		},
		AccountError: &VideoNativeError{Status: http.StatusServiceUnavailable, Code: "5001", Message: "The service is temporarily unavailable, please try again later."},
		Parse: func(body []byte) *VideoNativeError {
			j := gjson.New(body)
			return &VideoNativeError{
				Code:    j.Get("code").String(),
				Message: j.Get("message").String(),
			}
		},
		Body: func(ctx context.Context, e *VideoNativeError) any {

			// 官方的错误码是整数
			code := gconv.Int(e.Code)
			if code == 0 {
				code = 5000
			}

			return map[string]any{
				"code":       code,
				"message":    e.Message,
				"request_id": gtrace.GetTraceID(ctx),
			}
		},
	},
}

// IsVideoLogQuiet 该路径的请求和响应正文是否不写入调试日志
func IsVideoLogQuiet(path string) bool {
	native := getVideoNative(path)
	return native != nil && native.IsLogQuiet
}

func getVideoNative(path string) *VideoNative {
	for _, native := range videoNatives {
		if native.Match(path) {
			return native
		}
	}
	return nil
}

// WriteVideoNativeError 官方视频接口按厂商官方的状态码和结构返回错误, 其他接口返回 false 由调用方按原有格式处理
func WriteVideoNativeError(r *ghttp.Request, err error) bool {

	if err == nil {
		return false
	}

	native := getVideoNative(r.URL.Path)
	if native == nil {
		return false
	}

	ctx := r.GetCtx()

	nativeError := native.convError(ctx, err)
	body := gjson.MustEncodeString(native.Body(ctx, nativeError))

	logger.Infof(ctx, "WriteVideoNativeError url: %s, status: %d, response: %s", r.GetUrl(), nativeError.Status, body)

	r.Response.Header().Set("Content-Type", "application/json")
	if native.Header != nil {
		for key, value := range native.Header(ctx, nativeError) {
			r.Response.Header().Set(key, value)
		}
	}
	r.Response.WriteStatus(nativeError.Status, body)

	return true
}

func (n *VideoNative) convError(ctx context.Context, err error) *VideoNativeError {

	// 官方接口自身的参数检查, 错误码已经是官方的
	var nativeError *VideoNativeError
	if errors.As(err, &nativeError) {
		e := *nativeError
		return &e
	}

	upstream := &serrors.UpstreamError{}
	if errors.As(err, &upstream) {
		return n.convUpstreamError(ctx, upstream)
	}

	// 网关自身的错误: 状态码不变, 错误码换成对应的官方错误码
	var fastApiError errors.IFastApiError
	if errors.As(err, &fastApiError) {

		e := errors.Error(ctx, fastApiError.(error))

		errCode := gconv.String(fastApiError.ErrCode())

		// 当前密钥的分组都没有请求的模型
		if errors.Is(err, errors.ERR_GROUP_IS_NIL) {
			errCode = "group_not_found"
		}

		if native := n.ErrorCodes[errCode]; native != nil {
			return &VideoNativeError{Status: native.Status, Code: native.Code, Message: e.ErrMessage()}
		}

		status, code := e.Status(), n.Codes[e.Status()]
		if errCode == consts.VIDEO_TASK_NOT_FOUND {
			if code = n.NotFoundCode; n.NotFoundStatus != 0 {
				status = n.NotFoundStatus
			}
		}

		return &VideoNativeError{Status: status, Code: code, Message: e.ErrMessage()}
	}

	// 框架在进入接口之前解析请求失败, 如请求体不是合法的 JSON
	if gerror.Code(err) == gcode.CodeInvalidParameter {
		return &VideoNativeError{Status: http.StatusBadRequest, Code: n.Codes[http.StatusBadRequest], Message: "The request body is not a valid JSON object."}
	}

	message := "The service is temporarily unavailable, please try again later."

	// 网络错误不外露细节, 但要说明任务可能已经创建, 避免客户端盲目重试造成重复扣费
	if IsSubmitUnknown(err) {
		message = "The upstream did not confirm the submission, the task may or may not have been created. It was not resubmitted automatically."
	}

	return &VideoNativeError{Status: http.StatusInternalServerError, Message: message}
}

func (n *VideoNative) convUpstreamError(ctx context.Context, upstream *serrors.UpstreamError) *VideoNativeError {

	e := n.Parse(upstream.Body)
	e.Status = upstream.HttpStatusCode

	_, shielded := errors.ShieldError(ctx, "", upstream.Error())
	isShield := !strings.HasPrefix(shielded, upstream.Error())

	switch {
	case upstream.IsAccountError && n.AccountError != nil:
		// 不能让客户端误以为是自己欠费或密钥错误
		e.Status, e.Code, e.Message = n.AccountError.Status, n.AccountError.Code, n.AccountError.Message
	case isChannelAccountError(upstream) && isShield:
		// 渠道的密钥失效、欠费等: 状态码和错误码保持官方值, 文案不外露渠道账号信息
		e.Message = "The upstream channel is not available, please contact the administrator."
	case upstream.HttpStatusCode >= http.StatusInternalServerError && isShield, e.Message == "":
		e.Message = "The service is temporarily unavailable, please try again later."
	}

	return e
}

// 是否为渠道账号自身的错误, 与客户端的请求内容无关
func isChannelAccountError(upstream *serrors.UpstreamError) bool {

	switch upstream.HttpStatusCode {
	case http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusForbidden:
		return true
	}

	return errors.Is(upstream, serrors.ERR_INSUFFICIENT_QUOTA) || errors.Is(upstream, serrors.ERR_INVALID_API_KEY)
}
