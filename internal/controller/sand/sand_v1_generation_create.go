package sand

import (
	"context"
	"net/http"

	"github.com/gogf/gf/v2/encoding/gjson"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/gtrace"
	"github.com/gogf/gf/v2/os/gtime"
	ssand "github.com/iimeta/fastapi-sdk/v2/sand"
	"github.com/iimeta/fastapi/v2/api/sand/v1"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/logger"
)

func (c *ControllerV1) GenerationCreate(ctx context.Context, req *v1.GenerationCreateReq) (res *v1.GenerationCreateRes, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "Controller Sand GenerationCreate time: %d", gtime.TimestampMilli()-now)
	}()

	r := g.RequestFromCtx(ctx)

	responseBytes, err := common.GroupRetryV(ctx, func(ctx context.Context) ([]byte, error) {
		return service.Sand().VideoCreate(ctx, r, ssand.NATIVE_PATH, nil, nil)
	})
	if err != nil {
		return nil, err
	}

	r.Response.Header().Set("Location", ssand.NATIVE_PATH+"/"+gjson.New(responseBytes).Get("id").String())
	r.Response.Header().Set("X-Request-Id", gtrace.GetTraceID(ctx))
	r.Response.Header().Set("Content-Type", "application/json")
	r.Response.WriteStatus(http.StatusAccepted, responseBytes)

	return
}
