package typesafe

import (
	"context"
	"net/http"

	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/os/gtime"
	"github.com/iimeta/fastapi-sdk/v2"
	smodel "github.com/iimeta/fastapi-sdk/v2/model"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/logger"
	"github.com/iimeta/fastapi/v2/utility/typesafe"
)

// 始终返回给客户端的上游响应头
var responseHeaders = []string{"X-Typesafe-Request-Id", "Retry-After", "Retry-After-Ms"}

type ControllerV1 struct{}

func NewV1() *ControllerV1 {
	return &ControllerV1{}
}

// SystemOne接口
func (c *ControllerV1) SystemOne(r *ghttp.Request) {

	ctx := r.GetCtx()

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "Controller TypeSafe SystemOne time: %d", gtime.TimestampMilli()-now)
	}()

	// r.Body 可重复读取, 读到末尾后会从头开始, 不能直接交给解压器
	params, err := typesafe.ParseRequest(r.Header, r.URL.Query(), r.GetBody())
	if err != nil {
		logger.Error(ctx, err)
		writeError(r, err)
		return
	}

	// 已解压, 避免开启请求头透传时带给上游
	r.Header.Del("Content-Encoding")

	response, err := common.GroupRetryV(ctx, func(ctx context.Context) (smodel.TypeSafeSystemOneResponse, error) {
		return service.TypeSafe().SystemOne(ctx, params, nil, nil)
	})
	if err != nil {
		writeError(r, err)
		return
	}

	// 响应头透传
	passthrough, _ := r.GetCtxVar("passthrough").Val().(*common.EffectivePassthrough)
	common.WritePassthroughHeaders(ctx, passthrough, response.ResponseHeaders)
	writeHeaders(r, response.ResponseHeaders)

	r.Response.WriteJson(response.ResponseBytes)
}

// Models接口
func (c *ControllerV1) Models(r *ghttp.Request) {

	response, err := service.TypeSafe().Models(r.GetCtx())
	if err != nil {
		r.SetError(err)
		return
	}

	r.Response.WriteJson(response)
}

func writeHeaders(r *ghttp.Request, header http.Header) {
	for _, key := range responseHeaders {
		if value := header.Get(key); value != "" {
			r.Response.Header().Set(key, value)
		}
	}
}

// 官方 SDK 按状态码决定是否重试, 因此上游状态码需要保留
func writeError(r *ghttp.Request, err error) {

	var requestError *typesafe.RequestError
	if errors.As(err, &requestError) {
		r.SetError(errors.NewError(requestError.Status, requestError.Code, requestError.Message, "fastapi_request_error", requestError.Param))
		return
	}

	var upstreamError *sdk.TypeSafeError
	if !errors.As(err, &upstreamError) {
		r.SetError(err)
		return
	}

	writeHeaders(r, upstreamError.Header)

	// 上游密钥或账户问题, 不能返回 401/403, 否则客户端会误以为是自己的密钥错误
	if typesafe.Classify(upstreamError.StatusCode) == typesafe.KindCredential {
		r.SetError(errors.NewError(http.StatusBadGateway, "upstream_unavailable", "The upstream service is temporarily unavailable.", "fastapi_error", nil))
		return
	}

	if typesafe.IsPassthroughError(upstreamError.StatusCode) && len(upstreamError.Body) > 0 {

		contentType := upstreamError.Header.Get("Content-Type")
		if contentType == "" {
			contentType = "application/json"
		}

		r.Response.Header().Set("Content-Type", contentType)
		r.Response.WriteStatus(upstreamError.StatusCode, upstreamError.Body)
		return
	}

	r.SetError(errors.NewError(upstreamError.StatusCode, "upstream_error", "The upstream service returned an error.", "fastapi_error", nil))
}
