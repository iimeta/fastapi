package kling

import (
	"context"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/os/gtime"
	"github.com/iimeta/fastapi/v2/api/kling/v1"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/logger"
)

func (c *ControllerV1) TaskRetrieve(ctx context.Context, req *v1.TaskRetrieveReq) (res *v1.TaskRetrieveRes, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "Controller Kling TaskRetrieve time: %d", gtime.TimestampMilli()-now)
	}()

	responseBytes, err := service.Kling().VideoRetrieve(ctx, g.RequestFromCtx(ctx))
	if err != nil {
		return nil, err
	}

	g.RequestFromCtx(ctx).Response.WriteJson(responseBytes)

	return
}
