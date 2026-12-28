package sand

import (
	"context"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/gtrace"
	"github.com/gogf/gf/v2/os/gtime"
	ssand "github.com/iimeta/fastapi-sdk/v2/sand"
	"github.com/iimeta/fastapi/v2/api/sand/v1"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/logger"
)

func (c *ControllerV1) GenerationRetrieve(ctx context.Context, req *v1.GenerationRetrieveReq) (res *v1.GenerationRetrieveRes, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "Controller Sand GenerationRetrieve time: %d", gtime.TimestampMilli()-now)
	}()

	r := g.RequestFromCtx(ctx)

	responseBytes, err := service.Sand().VideoRetrieve(ctx, ssand.NATIVE_PATH, r.GetRouter("generation_id").String())
	if err != nil {
		return nil, err
	}

	r.Response.Header().Set("Cache-Control", "no-store")
	r.Response.Header().Set("X-Request-Id", gtrace.GetTraceID(ctx))
	r.Response.WriteJson(responseBytes)

	return
}
