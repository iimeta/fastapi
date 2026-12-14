package anthropic

import (
	"context"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/os/gtime"
	smodel "github.com/iimeta/fastapi-sdk/v2/model"
	"github.com/iimeta/fastapi/v2/api/anthropic/v1"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/logger"
)

func (c *ControllerV1) Completions(ctx context.Context, req *v1.CompletionsReq) (res *v1.CompletionsRes, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "Controller Anthropic Completions time: %d", gtime.TimestampMilli()-now)
	}()

	if req.Stream {

		if err = common.GroupRetry(ctx, func(ctx context.Context) error {
			return service.Anthropic().CompletionsStream(ctx, g.RequestFromCtx(ctx), nil, nil)
		}); err != nil {
			return nil, err
		}

		g.RequestFromCtx(ctx).SetCtxVar("stream", true)

	} else {

		response, err := common.GroupRetryV(ctx, func(ctx context.Context) (smodel.ChatCompletionResponse, error) {
			return service.Anthropic().Completions(ctx, g.RequestFromCtx(ctx), nil, nil)
		})
		if err != nil {
			return nil, err
		}

		// 响应头透传
		passthrough, _ := g.RequestFromCtx(ctx).GetCtxVar("passthrough").Val().(*common.EffectivePassthrough)
		common.WritePassthroughHeaders(ctx, passthrough, response.ResponseHeaders)

		g.RequestFromCtx(ctx).Response.WriteJson(response.ResponseBytes)
	}

	return
}
