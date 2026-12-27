package audio

import (
	"context"
	"slices"

	"github.com/gogf/gf/v2/encoding/gjson"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/os/gtime"
	smodel "github.com/iimeta/fastapi-sdk/v2/model"
	"github.com/iimeta/fastapi/v2/api/audio/v1"
	"github.com/iimeta/fastapi/v2/internal/config"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/logger"
	"github.com/iimeta/fastapi/v2/utility/util"
)

func (c *ControllerV1) Transcriptions(ctx context.Context, req *v1.TranscriptionsReq) (res *v1.TranscriptionsRes, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "Controller Transcriptions time: %d", gtime.TimestampMilli()-now)
	}()

	request := g.RequestFromCtx(ctx)

	file, fileHeader, err := request.FormFile("file")
	if err != nil {
		logger.Error(ctx, err)
		return nil, err
	}

	req.File = fileHeader

	// 本地解析的时长作为上游未返回时长时的计费依据
	duration, err := util.GetAudioDuration(file, fileHeader.Filename, fileHeader.Size)

	if config.Cfg.ElevenLabs.IsOpen() {

		// ElevenLabs 由上游返回时长, 本地解析不出时长不影响请求, 其它提供商在选定渠道后再校验
		if req.Duration = 0; err == nil {
			if req.Duration = duration.Seconds(); req.Duration > 0 && req.Duration < 1 && req.ResponseFormat != "verbose_json" {
				req.Duration = 1
			}
		}

	} else if req.ResponseFormat != "verbose_json" {

		if err != nil {
			logger.Error(ctx, err)
			return nil, err
		}

		req.Duration = duration.Seconds()
		if req.Duration == 0 {
			logger.Errorf(ctx, "req: %s, error: %v", gjson.MustEncodeString(req), errors.ERR_UNSUPPORTED_FILE_FORMAT)
			return nil, errors.ERR_UNSUPPORTED_FILE_FORMAT
		} else if req.Duration < 1 {
			req.Duration = 1
		}

	} else if err == nil {
		// verbose_json正常由上游返回时长, 本地解析失败不影响请求, 仅在上游未返回时长时兜底
		req.Duration = duration.Seconds()
	}

	response, err := common.GroupRetryV(ctx, func(ctx context.Context) (smodel.AudioResponse, error) {
		return service.Audio().Transcriptions(ctx, req, nil, nil)
	})
	if err != nil {
		return nil, err
	}

	passthrough, _ := g.RequestFromCtx(ctx).GetCtxVar("passthrough").Val().(*common.EffectivePassthrough)
	isResDataPassthrough := passthrough != nil && slices.Contains(passthrough.ResParams, "res_data")

	// 响应头透传
	common.WritePassthroughHeaders(ctx, passthrough, response.ResponseHeaders)

	if isResDataPassthrough && response.ResponseBytes != nil {
		g.RequestFromCtx(ctx).Response.WriteJson(response.ResponseBytes)
	} else {
		if req.ResponseFormat == "" || req.ResponseFormat == "json" || req.ResponseFormat == "verbose_json" {
			g.RequestFromCtx(ctx).Response.WriteJson(response)
		} else {
			g.RequestFromCtx(ctx).Response.Write(response.Text)
		}
	}

	return
}
