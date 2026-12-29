package sand

import (
	"context"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/gtrace"
	"github.com/gogf/gf/v2/os/gtime"
	"github.com/iimeta/fastapi/v2/api/sand/v1"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/logger"
)

func (c *ControllerV1) AssetRetrieve(ctx context.Context, req *v1.AssetRetrieveReq) (res *v1.AssetRetrieveRes, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "Controller Sand AssetRetrieve time: %d", gtime.TimestampMilli()-now)
	}()

	r := g.RequestFromCtx(ctx)

	responseBytes, err := service.Sand().AssetRetrieve(ctx, r.GetRouter("asset_id").String())
	if err != nil {
		return nil, err
	}

	r.Response.Header().Set("X-Request-Id", gtrace.GetTraceID(ctx))
	r.Response.WriteJson(responseBytes)

	return
}
