package kling

import (
	"context"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/os/gtime"
	"github.com/iimeta/fastapi-sdk/v2/kling"
	"github.com/iimeta/fastapi/v2/api/kling/v1"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/logger"
)

func (c *ControllerV1) OmniVideo(ctx context.Context, req *v1.OmniVideoReq) (res *v1.OmniVideoRes, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "Controller Kling OmniVideo time: %d", gtime.TimestampMilli()-now)
	}()

	responseBytes, err := common.GroupRetryV(ctx, func(ctx context.Context) ([]byte, error) {
		return service.Kling().VideoCreate(ctx, g.RequestFromCtx(ctx), kling.CAPABILITY_OMNI_VIDEO, nil, nil)
	})
	if err != nil {
		return nil, err
	}

	g.RequestFromCtx(ctx).Response.WriteJson(responseBytes)

	return
}
