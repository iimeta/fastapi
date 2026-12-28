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

func (c *ControllerV1) ImageToVideo(ctx context.Context, req *v1.ImageToVideoReq) (res *v1.ImageToVideoRes, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "Controller Kling ImageToVideo time: %d", gtime.TimestampMilli()-now)
	}()

	responseBytes, err := common.GroupRetryV(ctx, func(ctx context.Context) ([]byte, error) {
		return service.Kling().VideoCreate(ctx, g.RequestFromCtx(ctx), kling.CAPABILITY_IMAGE_TO_VIDEO, nil, nil)
	})
	if err != nil {
		return nil, err
	}

	g.RequestFromCtx(ctx).Response.WriteJson(responseBytes)

	return
}
