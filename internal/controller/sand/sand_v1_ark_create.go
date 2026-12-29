package sand

import (
	"context"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/gtrace"
	"github.com/gogf/gf/v2/os/gtime"
	ssand "github.com/iimeta/fastapi-sdk/v2/sand"
	"github.com/iimeta/fastapi/v2/api/sand/v1"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/logger"
)

func (c *ControllerV1) ArkCreate(ctx context.Context, req *v1.ArkCreateReq) (res *v1.ArkCreateRes, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "Controller Sand ArkCreate time: %d", gtime.TimestampMilli()-now)
	}()

	r := g.RequestFromCtx(ctx)

	responseBytes, err := common.GroupRetryV(ctx, func(ctx context.Context) ([]byte, error) {
		return service.Sand().VideoCreate(ctx, r, ssand.ARK_PATH, nil, nil)
	})
	if err != nil {
		return nil, err
	}

	r.Response.Header().Set("X-Request-Id", gtrace.GetTraceID(ctx))
	r.Response.WriteJson(responseBytes)

	return
}
