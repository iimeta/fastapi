package minimax

import (
	"context"
	"net/http"

	"github.com/gogf/gf/v2/encoding/gjson"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/os/gtime"
	"github.com/gogf/gf/v2/text/gstr"
	"github.com/gogf/gf/v2/util/gconv"
	sconsts "github.com/iimeta/fastapi-sdk/v2/consts"
	smodel "github.com/iimeta/fastapi-sdk/v2/model"
	"github.com/iimeta/fastapi/v2/internal/consts"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	"github.com/iimeta/fastapi/v2/internal/model"
	mcommon "github.com/iimeta/fastapi/v2/internal/model/common"
	"github.com/iimeta/fastapi/v2/internal/model/entity"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/logger"
	"github.com/iimeta/fastapi/v2/utility/util"
)

type sMiniMax struct{}

func init() {
	service.RegisterMiniMax(New())
}

func New() service.IMiniMax {
	return &sMiniMax{}
}

// VideoCreate
func (s *sMiniMax) VideoCreate(ctx context.Context, request *ghttp.Request, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (responseBytes []byte, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sMiniMax VideoCreate time: %d", gtime.TimestampMilli()-now)
	}()

	params := convVideoCreateRequest(request)

	body, callbackUrl, err := common.SplitVideoCallback(request.GetBody())
	if err != nil {
		logger.Error(ctx, err)
		return nil, &common.VideoNativeError{Status: http.StatusBadRequest, Code: "bad_request_error", Message: "invalid params, the request body is not a valid JSON object"}
	}

	if callbackUrl != "" && !common.IsHttpUrl(callbackUrl) {
		return nil, &common.VideoNativeError{Status: http.StatusBadRequest, Code: "bad_request_error", Message: "invalid params, callback_url is not a valid URL"}
	}

	return common.SubmitVideoTask(ctx, &common.VideoSubmit{
		Provider: sconsts.PROVIDER_MINIMAX,
		Model:    params.Model,
		Body:     body,
		Callback: callbackUrl,
		After: mcommon.AfterHandler{
			Prompt:      videoPrompt(params),
			Seconds:     videoSeconds(params),
			Size:        videoSize(params),
			Resolution:  videoResolution(params),
			VideoMode:   detectVideoMode(params),
			RequestData: util.ConvToMap(request.GetBody()),
		},
		Response: func(videoId string, upstream []byte) []byte {
			return gjson.MustEncode(map[string]any{"task_id": videoId})
		},
	}, fallbackModelAgent, fallbackModel, retry...)
}

// VideoRetrieve
func (s *sMiniMax) VideoRetrieve(ctx context.Context, request *ghttp.Request, taskId string, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (responseBytes []byte, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sMiniMax VideoRetrieve time: %d", gtime.TimestampMilli()-now)
	}()

	mak := &common.MAK{}

	defer func() {
		common.LogVideoTask(ctx, mak, now, &mcommon.AfterHandler{
			Action:       consts.ACTION_RETRIEVE,
			VideoId:      taskId,
			RequestData:  map[string]any{"task_id": taskId},
			ResponseData: util.ConvToMap(responseBytes),
			Error:        err,
		})
	}()

	taskVideo, err := common.FindVideoTask(ctx, taskId)
	if err != nil {
		logger.Error(ctx, err)
		return nil, err
	}

	mak.InitTaskMAK(ctx, taskVideo)

	return gjson.MustEncode(convTaskVideoToMiniMaxRes(ctx, taskVideo)), nil
}

func convVideoCreateRequest(request *ghttp.Request) *smodel.MiniMaxVideoCreateReq {

	req := new(smodel.MiniMaxVideoCreateReq)

	if j, err := request.GetJson(); err == nil {
		if err := j.Scan(req); err != nil {
			req.Model = j.Get("model").String()
		}
	}

	return req
}

func videoPrompt(req *smodel.MiniMaxVideoCreateReq) string {
	for _, item := range req.Content {
		if item.Type == "text" && item.Text != "" {
			return item.Text
		}
	}
	return ""
}

func videoSeconds(req *smodel.MiniMaxVideoCreateReq) int {
	if req.Duration > 0 {
		return req.Duration
	}
	return 5
}

func videoResolution(req *smodel.MiniMaxVideoCreateReq) string {
	if req.Resolution != "" {
		return gstr.ToLower(req.Resolution)
	}
	return "768p"
}

// 按 resolution + ratio 映射为像素尺寸用于匹配定价, 默认 768P 16:9; ratio 为 adaptive 或缺省时按 16:9 估算
func videoSize(req *smodel.MiniMaxVideoCreateReq) string {

	ratio := "16:9"

	if req.Ratio != "" && req.Ratio != "adaptive" {
		ratio = req.Ratio
	}

	return sconsts.VIDEO_RESOLUTION_RATIO[videoResolution(req)+ratio]
}

func detectVideoMode(req *smodel.MiniMaxVideoCreateReq) string {
	for _, item := range req.Content {
		if item.Type == "video_url" || item.Role == "reference_video" {
			return "has_video_input"
		}
	}
	return "no_video_input"
}

// 以上游原始响应为底稿, 只替换任务号、模型名、状态和文件地址; 创建时选择了 flat 则平铺返回
func convTaskVideoToMiniMaxRes(ctx context.Context, task *entity.TaskVideo) map[string]any {

	item := common.VideoUpstreamResponse(task)

	if inner, _ := item["task"].(map[string]any); inner != nil {
		item = inner
	}

	// 上游响应还没有落库, 或者是网关构造的失败响应: 用请求参数补齐
	if item["id"] == nil || item["created_at"] == nil {

		item = map[string]any{
			"created_at": task.CreatedAt / 1000,
			"updated_at": task.UpdatedAt / 1000,
			"duration":   task.Seconds,
			"resolution": "768P",
			"ratio":      "adaptive",
			"task_type":  "generation",
			"modality":   "video",
			"usage":      map[string]any{},
		}

		for _, key := range []string{"resolution", "ratio"} {
			if value := task.RequestData[key]; value != nil {
				item[key] = value
			}
		}

		if task.Error != nil {
			// 网关自身判定的失败(如提交结果不明), 文案按屏蔽规则处理
			code, message := errors.ShieldError(ctx, task.Error.Code, task.Error.Message)
			item["error"] = map[string]any{"code": code, "message": message}
		}
	}

	item["id"] = task.VideoId
	item["model"] = task.Model
	item["status"] = miniMaxStatus(task)

	if item["status"] == "succeeded" {

		content, _ := item["content"].(map[string]any)
		if content == nil {
			content = make(map[string]any)
		}
		item["content"] = content

		if content["url"] = common.ResolveVideoUrl(task.VideoUrl); task.VideoUrl == "" {
			delete(content, "url")
		}
	}

	if gconv.String(task.RequestData["response_format"]) == "flat" {
		return item
	}

	return map[string]any{"task": item}
}

func miniMaxStatus(task *entity.TaskVideo) string {
	switch task.Status {
	case "in_progress":
		return "running"
	case "completed":
		return "succeeded"
	case "expired":
		// 官方没有 expired 状态; 旧版后台会把转存到期的已完成任务改为 expired
		if task.CompletedAt > 0 {
			return "succeeded"
		}
		return "failed"
	case "failed", "cancelled":
		return task.Status
	default:
		return "queued"
	}
}
