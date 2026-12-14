package image

import (
	"context"
	"slices"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/os/gtime"
	smodel "github.com/iimeta/fastapi-sdk/v2/model"
	"github.com/iimeta/fastapi/v2/api/image/v1"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/logger"
)

func (c *ControllerV1) Generations(ctx context.Context, req *v1.GenerationsReq) (res *v1.GenerationsRes, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "Controller Generations time: %d", gtime.TimestampMilli()-now)
	}()

	if req.Async {

		response, err := common.GroupRetryV(ctx, func(ctx context.Context) (smodel.ImageJobResponse, error) {
			return service.Image().GenerationsAsync(ctx, g.RequestFromCtx(ctx).GetBody(), nil, nil)
		})
		if err != nil {
			return nil, err
		}

		g.RequestFromCtx(ctx).Response.WriteJson(response)

	} else if req.Stream {

		if err = common.GroupRetry(ctx, func(ctx context.Context) error {
			return service.Image().GenerationsStream(ctx, g.RequestFromCtx(ctx).GetBody(), nil, nil)
		}); err != nil {
			return nil, err
		}

		g.RequestFromCtx(ctx).SetCtxVar("stream", req.Stream)

	} else {

		response, err := common.GroupRetryV(ctx, func(ctx context.Context) (smodel.ImageResponse, error) {
			return service.Image().Generations(ctx, g.RequestFromCtx(ctx).GetBody(), nil, nil)
		})
		if err != nil {
			return nil, err
		}

		passthrough, _ := g.RequestFromCtx(ctx).GetCtxVar("passthrough").Val().(*common.EffectivePassthrough)
		isResDataPassthrough := passthrough != nil && slices.Contains(passthrough.ResParams, "res_data")

		// 响应头透传
		common.WritePassthroughHeaders(ctx, passthrough, response.ResponseHeaders)

		if !isResDataPassthrough || response.ResponseBytes == nil {
			g.RequestFromCtx(ctx).Response.WriteJson(response)
		} else {
			g.RequestFromCtx(ctx).Response.WriteJson(response.ResponseBytes)
		}
	}

	return
}
