package bailian

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/gogf/gf/v2/encoding/gjson"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/net/gtrace"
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
	"github.com/iimeta/fastapi/v2/utility/logger"
	"github.com/iimeta/fastapi/v2/utility/util"
)

// VideoCreate
func (s *sBailian) VideoCreate(ctx context.Context, request *ghttp.Request, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (responseBytes []byte, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sBailian VideoCreate time: %d", gtime.TimestampMilli()-now)
	}()

	params := convVideoCreateRequest(request)

	return common.SubmitVideoTask(ctx, &common.VideoSubmit{
		Provider: sconsts.PROVIDER_BAILIAN,
		Model:    params.Model,
		Body:     request.GetBody(),
		After: mcommon.AfterHandler{
			Prompt:    params.Input.Prompt,
			Seconds:   videoSeconds(params),
			Size:      videoSize(params),
			VideoMode: detectVideoMode(params),
		},
		Response: func(videoId string, upstream []byte) []byte {

			status := gjson.New(upstream).Get("output.task_status").String()
			if status == "" {
				status = "PENDING"
			}

			return gjson.MustEncode(map[string]any{
				"output":     map[string]any{"task_id": videoId, "task_status": status},
				"request_id": gtrace.GetTraceID(ctx),
			})
		},
	}, fallbackModelAgent, fallbackModel, retry...)
}

// VideoRetrieve
func (s *sBailian) VideoRetrieve(ctx context.Context, request *ghttp.Request, taskId string, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (responseBytes []byte, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sBailian VideoRetrieve time: %d", gtime.TimestampMilli()-now)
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

	// 响应中的错误信息按 errors.ShieldErrorJson 逻辑处理: 屏蔽的错误统一返回未知错误, 不屏蔽的原样返回
	return errors.ShieldErrorJson(ctx, convTaskVideoToBailianRes(ctx, taskVideo)), nil
}

func convVideoCreateRequest(request *ghttp.Request) *smodel.BailianVideoCreateReq {

	req := new(smodel.BailianVideoCreateReq)

	if j, err := request.GetJson(); err == nil {
		if err := j.Scan(req); err != nil {
			req.Model = j.Get("model").String()
		}
	}

	return req
}

// 计费秒数: 未传 duration 时按官方默认 5 秒; -1 为智能时长, 创建时无法确定, 交由后台任务在完成后按实际时长补计费
func videoSeconds(req *smodel.BailianVideoCreateReq) int {

	if req.Parameters == nil || req.Parameters.Duration == nil {
		return 5
	}

	if *req.Parameters.Duration < 0 {
		return 0
	}

	return *req.Parameters.Duration
}

// 按 resolution + ratio 映射为像素尺寸用于匹配定价, 默认 1080P; ratio 为 adaptive 或缺省时按 16:9 估算
func videoSize(req *smodel.BailianVideoCreateReq) string {

	resolution, ratio := "1080p", "16:9"

	if req.Parameters != nil {
		if req.Parameters.Resolution != "" {
			resolution = gstr.ToLower(req.Parameters.Resolution)
		}
		if req.Parameters.Ratio != "" && req.Parameters.Ratio != "adaptive" {
			ratio = req.Parameters.Ratio
		}
	}

	return sconsts.VIDEO_RESOLUTION_RATIO[resolution+ratio]
}

func detectVideoMode(req *smodel.BailianVideoCreateReq) string {
	for _, media := range req.Input.Media {
		if media.Type == "reference_video" {
			return "has_video_input"
		}
	}
	return "no_video_input"
}

func convTaskVideoToBailianRes(ctx context.Context, task *entity.TaskVideo) []byte {

	res := &smodel.BailianVideoTaskRes{
		RequestId: gtrace.GetTraceID(ctx),
		Output: &smodel.BailianVideoOutput{
			TaskId:     task.VideoId,
			TaskStatus: bailianStatus(task.Status),
			OrigPrompt: task.Prompt,
		},
	}

	if task.CreatedAt > 0 {
		res.Output.SubmitTime = bailianTime(task.CreatedAt)
	}

	if task.Status == "in_progress" || task.Status == "completed" || task.Status == "failed" {
		if task.UpdatedAt > 0 {
			res.Output.ScheduledTime = bailianTime(task.UpdatedAt)
		}
	}

	if task.CompletedAt > 0 {
		res.Output.EndTime = bailianTime(task.CompletedAt * 1000)
	} else if task.Status == "failed" && task.UpdatedAt > 0 {
		res.Output.EndTime = bailianTime(task.UpdatedAt)
	}

	if task.VideoUrl != "" {
		res.Output.VideoUrl = common.ResolveVideoUrl(task.VideoUrl)
	}

	if task.Error != nil {
		res.Output.Code = task.Error.Code
		res.Output.Message = task.Error.Message
	}

	res.Usage = bailianUsageFromTask(task)

	data, err := json.Marshal(res)
	if err != nil {
		logger.Error(ctx, err)
		return nil
	}

	return data
}

func bailianStatus(status string) string {
	switch status {
	case "queued":
		return "PENDING"
	case "in_progress":
		return "RUNNING"
	case "completed":
		return "SUCCEEDED"
	case "failed":
		return "FAILED"
	case "cancelled":
		return "CANCELED"
	case "expired":
		return "UNKNOWN"
	default:
		return "PENDING"
	}
}

func bailianUsageFromResponse(data map[string]any) *smodel.BailianVideoUsage {

	if data == nil {
		return nil
	}

	raw, ok := data["usage"]
	if !ok {
		return nil
	}

	usage := &smodel.BailianVideoUsage{}
	if err := json.Unmarshal(gjson.MustEncode(raw), usage); err != nil {
		return nil
	}

	return usage
}

func bailianUsageFromTask(task *entity.TaskVideo) *smodel.BailianVideoUsage {

	if usage := bailianUsageFromResponse(task.ResponseData); usage != nil {
		return usage
	}

	if task.Status != "completed" {
		return nil
	}

	return &smodel.BailianVideoUsage{
		VideoCount:          1,
		Duration:            float64(task.Seconds),
		OutputVideoDuration: float64(task.Seconds),
		Fps:                 30,
		SR:                  json.Number(gconv.String(bailianSR(task.RequestData))),
		Ratio:               bailianParamString(task.RequestData, "ratio", "16:9"),
	}
}

func bailianTime(ms int64) string {

	if ms <= 0 {
		return ""
	}

	return gtime.NewFromTimeStamp(ms).Format("Y-m-d H:i:s") + fmt.Sprintf(".%03d", ms%1000)
}

func bailianParamString(req map[string]any, key, def string) string {

	if req != nil {
		if params, ok := req["parameters"].(map[string]any); ok {
			if s := gconv.String(params[key]); s != "" {
				return s
			}
		}
	}

	return def
}

func bailianSR(req map[string]any) int {
	res := gstr.ToUpper(bailianParamString(req, "resolution", "1080P"))
	switch {
	case gstr.Contains(res, "480"):
		return 480
	case gstr.Contains(res, "720"):
		return 720
	default:
		return 1080
	}
}
