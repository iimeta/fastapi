package openai

import (
	"context"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/os/gtime"
	smodel "github.com/iimeta/fastapi-sdk/v2/model"
	"github.com/iimeta/fastapi/v2/api/openai/v1"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/logger"
)

func (c *ControllerV1) ResponsesChatCompletions(ctx context.Context, req *v1.ResponsesChatCompletionsReq) (res *v1.ResponsesChatCompletionsRes, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "Controller ResponsesChatCompletions time: %d", gtime.TimestampMilli()-now)
	}()

	if req.Stream {

		if err = common.GroupRetry(ctx, func(ctx context.Context) error {
			return service.OpenAI().ResponsesStream(ctx, g.RequestFromCtx(ctx), true, nil, nil)
		}); err != nil {
			return nil, err
		}

		g.RequestFromCtx(ctx).SetCtxVar("stream", true)

	} else {

		response, err := common.GroupRetryV(ctx, func(ctx context.Context) (smodel.OpenAIResponsesRes, error) {
			return service.OpenAI().Responses(ctx, g.RequestFromCtx(ctx), true, nil, nil)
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
