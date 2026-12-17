package general

import (
	"context"
	"slices"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/os/gtime"
	smodel "github.com/iimeta/fastapi-sdk/v2/model"
	"github.com/iimeta/fastapi/v2/api/general/v1"
	"github.com/iimeta/fastapi/v2/internal/config"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/logger"
	"github.com/iimeta/fastapi/v2/utility/util"
)

func (c *ControllerV1) General(ctx context.Context, req *v1.GeneralReq) (res *v1.GeneralRes, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "Controller General time: %d", gtime.TimestampMilli()-now)
	}()

	r := g.RequestFromCtx(ctx)
	if r == nil {
		return
	}

	if !config.Cfg.GeneralApi.Open || (util.HasIpList(config.Cfg.GeneralApi.IpWhitelist) && !util.IpListContainsAll(util.GetClientIps(r), config.Cfg.GeneralApi.IpWhitelist)) {
		return nil, errors.ERR_NOT_FOUND
	}

	if req.Stream {

		if err = common.GroupRetry(ctx, func(ctx context.Context) error {
			return service.General().GeneralStream(ctx, r, nil, nil)
		}); err != nil {
			return nil, err
		}

		r.SetCtxVar("stream", req.Stream)

	} else {

		response, err := common.GroupRetryV(ctx, func(ctx context.Context) (smodel.ChatCompletionResponse, error) {
			return service.General().General(ctx, r, nil, nil)
		})
		if err != nil {
			return nil, err
		}

		passthrough, _ := r.GetCtxVar("passthrough").Val().(*common.EffectivePassthrough)
		isResDataPassthrough := passthrough != nil && slices.Contains(passthrough.ResParams, "res_data")

		// 响应头透传
		common.WritePassthroughHeaders(ctx, passthrough, response.ResponseHeaders)

		if !isResDataPassthrough || response.ResponseBytes == nil {
			r.Response.WriteJson(response)
		} else {
			r.Response.WriteJson(response.ResponseBytes)
		}
	}

	return
}
