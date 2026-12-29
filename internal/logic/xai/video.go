package xai

import (
	"context"

	"github.com/gogf/gf/v2/encoding/gjson"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/os/gtime"
	"github.com/gogf/gf/v2/text/gstr"
	sconsts "github.com/iimeta/fastapi-sdk/v2/consts"
	smodel "github.com/iimeta/fastapi-sdk/v2/model"
	"github.com/iimeta/fastapi/v2/internal/consts"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	"github.com/iimeta/fastapi/v2/internal/model"
	mcommon "github.com/iimeta/fastapi/v2/internal/model/common"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/logger"
	"github.com/iimeta/fastapi/v2/utility/util"
)

type sXAI struct{}

func init() {
	service.RegisterXAI(New())
}

func New() service.IXAI {
	return &sXAI{}
}

// VideoCreate
func (s *sXAI) VideoCreate(ctx context.Context, request *ghttp.Request, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (responseBytes []byte, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sXAI VideoCreate time: %d", gtime.TimestampMilli()-now)
	}()

	params := convVideoCreateRequest(request)

	return common.SubmitVideoTask(ctx, &common.VideoSubmit{
		Provider: sconsts.PROVIDER_X,
		Model:    params.Model,
		Body:     request.GetBody(),
		After: mcommon.AfterHandler{
			Prompt:     params.Prompt,
			Seconds:    videoSeconds(params),
			Size:       videoSize(params),
			Resolution: videoResolution(params),
			VideoMode:  detectVideoMode(params),
		},
		AllowUnpriced: true, // 上游返回 cost_in_usd_ticks
		Response: func(videoId string, upstream []byte) []byte {
			return gjson.MustEncode(map[string]any{"request_id": videoId})
		},
	}, fallbackModelAgent, fallbackModel, retry...)
}

// VideoRetrieve
func (s *sXAI) VideoRetrieve(ctx context.Context, request *ghttp.Request, requestId string, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (responseBytes []byte, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sXAI VideoRetrieve time: %d", gtime.TimestampMilli()-now)
	}()

	mak := &common.MAK{}

	defer func() {
		common.LogVideoTask(ctx, mak, now, &mcommon.AfterHandler{
			Action:       consts.ACTION_RETRIEVE,
			VideoId:      requestId,
			RequestData:  map[string]any{"request_id": requestId},
			ResponseData: util.ConvToMap(responseBytes),
			Error:        err,
		})
	}()

	taskVideo, err := common.FindVideoTask(ctx, requestId)
	if err != nil {
		logger.Error(ctx, err)
		return nil, err
	}

	mak.InitTaskMAK(ctx, taskVideo)

	return gjson.MustEncode(common.XAIVideoResponse(ctx, taskVideo)), nil
}

func convVideoCreateRequest(request *ghttp.Request) *smodel.XAIVideoCreateReq {

	req := new(smodel.XAIVideoCreateReq)

	if j, err := request.GetJson(); err == nil {
		if err := j.Scan(req); err != nil {
			req.Model = j.Get("model").String()
			req.Prompt = j.Get("prompt").String()
		}
		// 官方也接受 seconds
		if req.Duration == 0 {
			req.Duration = j.Get("seconds").Int()
		}
	}

	return req
}

func videoSeconds(req *smodel.XAIVideoCreateReq) int {
	if req.Duration > 0 {
		return req.Duration
	}
	return 8
}

func videoResolution(req *smodel.XAIVideoCreateReq) string {

	if req != nil && req.Resolution != "" {
		return gstr.ToLower(req.Resolution)
	}

	return "480p"
}

func videoSize(req *smodel.XAIVideoCreateReq) string {

	resolution, ratio := videoResolution(req), "16:9"

	if req.AspectRatio != "" {
		ratio = req.AspectRatio
	}

	if size := sconsts.VIDEO_RESOLUTION_RATIO[resolution+ratio]; size != "" {
		return size
	}

	return ""
}

func detectVideoMode(req *smodel.XAIVideoCreateReq) string {

	if req.Video != nil || req.Image != nil || req.LastFrame != nil || req.Keyframes != nil {
		return "has_video_input"
	}

	return "no_video_input"
}
