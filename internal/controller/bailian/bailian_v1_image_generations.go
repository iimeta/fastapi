package bailian

import (
	"context"

	"github.com/gogf/gf/v2/frame/g"
	smodel "github.com/iimeta/fastapi-sdk/v2/model"
	"github.com/iimeta/fastapi/v2/api/bailian/v1"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	"github.com/iimeta/fastapi/v2/internal/service"
)

func (c *ControllerV1) ImageGenerations(ctx context.Context, req *v1.ImageGenerationsReq) (res *v1.ImageGenerationsRes, err error) {

	if req.Async {

		response, err := common.GroupRetryV(ctx, func(ctx context.Context) (smodel.ImageJobResponse, error) {
			return service.Bailian().ImageGenerationsAsync(ctx, g.RequestFromCtx(ctx).GetBody(), nil, nil)
		})
		if err != nil {
			return nil, err
		}

		g.RequestFromCtx(ctx).Response.WriteJson(response)

		return nil, nil
	}

	responseBytes, err := common.GroupRetryV(ctx, func(ctx context.Context) ([]byte, error) {
		return service.Bailian().ImageGenerations(ctx, g.RequestFromCtx(ctx).GetBody(), nil, nil)
	})
	if err != nil {
		return nil, err
	}

	g.RequestFromCtx(ctx).Response.WriteJson(responseBytes)

	return nil, nil
}
