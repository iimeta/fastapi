package sand

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gogf/gf/v2/encoding/gjson"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/os/gtime"
	"github.com/gogf/gf/v2/util/gconv"
	sconsts "github.com/iimeta/fastapi-sdk/v2/consts"
	ssand "github.com/iimeta/fastapi-sdk/v2/sand"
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

type sSand struct{}

func init() {
	service.RegisterSand(New())
}

func New() service.ISand {
	return &sSand{}
}

// 官方目前只有这一种分辨率, 省略时也是该值. 以后支持其他分辨率时, 完成后会按上游返回的实际分辨率重新匹配价格
const defaultResolution = "1080p"

// VideoCreate 创建任务, 返回网关任务号. 请求除模型名外原样提交, 参数是否合法由上游判断
func (s *sSand) VideoCreate(ctx context.Context, request *ghttp.Request, path string, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (responseBytes []byte, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sSand VideoCreate time: %d", gtime.TimestampMilli()-now)
	}()

	body := request.GetBody()

	modelName, err := requestModel(path, request.Header.Get("Content-Type"), body)
	if err != nil {
		logger.Error(ctx, err)
		return nil, err
	}

	requestData := util.ConvToMap(body)

	// 素材只能在上传时的上游账号中使用, 固定使用上传时的渠道
	var pin *entity.TaskVideo

	body, mask, err := replaceAssets(path, body, func(assetId string) (string, error) {

		asset, err := findAsset(ctx, assetId)
		if err != nil {
			if common.IsVideoTaskNotFound(err) {
				err = newAssetNotFound(path, assetId)
			}
			return "", err
		}

		if pin == nil {
			pin = &entity.TaskVideo{ProviderCode: sconsts.PROVIDER_SAND, ModelAgentId: asset.ModelAgentId, ModelAgent: asset.ModelAgent, Key: asset.Key}
		} else if pin.ModelAgentId != asset.ModelAgentId {
			return "", newAssetInvalid(path, "The assets were uploaded to different channels, please upload them again.")
		}

		return asset.UpstreamId, nil
	})
	if err != nil {
		logger.Error(ctx, err)
		return nil, err
	}

	submit := &common.VideoSubmit{
		Provider: sconsts.PROVIDER_SAND,
		Model:    modelName,
		Body:     body,
		Header:   upstreamHeader(request),
		Path:     func(string) string { return path },
		Mask:     mask,
		Pin:      pin,
		NewId:    newTaskId,
		After:    billingParams(path, requestData),
		Send: func(ctx context.Context, modelAgentId string, submit func() error) error {
			return common.WithSandLimit(ctx, modelAgentId, common.SAND_LIMIT_CREATE, submit)
		},
		Response: func(videoId string, upstream []byte) []byte {
			return gjson.MustEncode(map[string]any{"id": videoId})
		},
	}

	submit.After.RequestData = requestData

	return common.SubmitVideoTask(ctx, submit, fallbackModelAgent, fallbackModel, retry...)
}

// VideoRetrieve 查询任务, 只能用创建时的接口查询
func (s *sSand) VideoRetrieve(ctx context.Context, path, taskId string) (responseBytes []byte, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sSand VideoRetrieve time: %d", gtime.TimestampMilli()-now)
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

	// OpenAI 格式接口创建的任务不能用官方接口查询
	if taskVideo.ProviderCode != sconsts.PROVIDER_SAND || taskVideo.Format != consts.VIDEO_FORMAT_OFFICIAL || ssand.TaskPath(taskVideo.RequestData) != path {
		err = common.NewVideoTaskNotFound(taskId)
		return nil, err
	}

	mak.InitTaskMAK(ctx, taskVideo)

	if err = common.RefreshSandVideo(ctx, taskVideo); err != nil {
		logger.Error(ctx, err)
		return nil, err
	}

	if path == ssand.NATIVE_PATH {
		return gjson.MustEncode(convTaskVideoToNativeRes(ctx, taskVideo)), nil
	}

	return gjson.MustEncode(convTaskVideoToArkRes(ctx, taskVideo)), nil
}

// 选择渠道需要模型名, 只检查这一个字段, 其余的由上游检查
func requestModel(path, contentType string, body []byte) (modelName string, err error) {

	fields := make(map[string]json.RawMessage)

	if err = json.Unmarshal(body, &fields); err != nil || fields == nil {

		status, message, code := http.StatusBadRequest, "The request body must be a valid JSON object.", "InvalidParameter"

		if contentType != "" && !strings.HasPrefix(strings.ToLower(contentType), "application/json") {
			status, message = http.StatusUnsupportedMediaType, "Content-Type must be application/json."
		}

		if path == ssand.NATIVE_PATH {
			code = "invalid_request"
		}

		return "", &common.VideoNativeError{Status: status, Code: code, Message: message}
	}

	if err = json.Unmarshal(fields["model"], &modelName); err == nil && modelName != "" {
		return modelName, nil
	}

	if path == ssand.NATIVE_PATH {
		return "", &common.VideoNativeError{Status: http.StatusBadRequest, Code: "invalid_parameter", Message: "Invalid parameter 'model'.", Details: map[string]any{"model": "must be a non-empty string"}}
	}

	if raw := string(fields["model"]); raw == "" || raw == "null" || raw == `""` {
		return "", &common.VideoNativeError{Status: http.StatusBadRequest, Code: "MissingParameter", Message: "Missing required parameter 'model'.", Param: "model"}
	}

	return "", &common.VideoNativeError{Status: http.StatusBadRequest, Code: "InvalidParameter", Message: "Invalid parameter 'model': must be a string.", Param: "model"}
}

// 请求类型和响应类型由上游判断是否支持, 不替客户端改成合法的值
func upstreamHeader(request *ghttp.Request) map[string]string {

	header := make(map[string]string)

	for _, key := range []string{"Content-Type", "Accept"} {
		if value := request.Header.Get(key); value != "" {
			header[key] = value
		}
	}

	return header
}

// 与官方一样是十进制正整数字符串, 用随机数避免被猜到
func newTaskId() string {
	return strconv.FormatInt(100000000000000000+rand.Int64N(900000000000000000), 10)
}

var textDuration = regexp.MustCompile(`--(?:dur|duration)\s+(\d+)`)

// 只用于选择价格档位和预估时长, 不影响提交给上游的内容. 实际时长以上游返回的为准
func billingParams(path string, requestData map[string]any) (after mcommon.AfterHandler) {

	itemsKey, ratioKey, audioKey := "content", "ratio", "generate_audio"
	if path == ssand.NATIVE_PATH {
		itemsKey, ratioKey, audioKey = "parts", "aspectRatio", "generateAudio"
	}

	after.VideoMode = "no_video_input"
	after.VideoAudio = "on"

	for _, item := range gconv.Interfaces(requestData[itemsKey]) {

		part, _ := item.(map[string]any)

		switch gconv.String(part["type"]) {
		case "text":
			after.Prompt = gconv.String(part["text"])
		case "reference_video", "video_url":
			after.VideoMode = "has_video_input"
		}
	}

	if audio, ok := requestData[audioKey].(bool); ok && !audio {
		after.VideoAudio = "off"
	}

	if requestData["duration"] != nil {
		after.Seconds = max(gconv.Int(requestData["duration"]), 0)
	} else if match := textDuration.FindStringSubmatch(after.Prompt); path == ssand.ARK_PATH && match != nil {
		after.Seconds = gconv.Int(match[1])
	}

	// 请求了其他分辨率时由上游拒绝, 不能因为没有价格档位而返回网关的错误
	after.Resolution = defaultResolution
	after.Size = sconsts.VideoPricingSize(after.Resolution, gconv.String(requestData[ratioKey]))

	return after
}

// 原生接口的查询响应: 六个字段始终存在, 只替换任务号和视频地址
func convTaskVideoToNativeRes(ctx context.Context, task *entity.TaskVideo) map[string]any {

	var (
		upstream = common.VideoUpstreamResponse(task)
		res      = map[string]any{
			"id":               task.VideoId,
			"status":           nativeStatus(task),
			"output":           nil,
			"error":            nil,
			"createdAt":        upstream["createdAt"],
			"safetyIdentifier": upstream["safetyIdentifier"],
		}
	)

	// 上游响应还没有落库, 或者是网关构造的失败响应
	if upstream["createdAt"] == nil {
		delete(upstream, "error")
		res["createdAt"] = formatTime(task.CreatedAt)
		res["safetyIdentifier"] = task.RequestData["safetyIdentifier"]
	}

	switch res["status"] {
	case "succeeded":

		output, _ := upstream["output"].(map[string]any)
		if output == nil {
			output = make(map[string]any)
		}

		output["videoUrl"], output["urlExpiresAt"] = nil, nil

		if task.VideoUrl != "" {
			output["videoUrl"] = common.ResolveVideoUrl(task.VideoUrl)
			if task.ExpiresAt > 0 {
				output["urlExpiresAt"] = formatTime(task.ExpiresAt * 1000)
			}
		}

		res["output"] = output

	case "failed":
		if res["error"] = taskError(ctx, task, upstream); res["error"] == nil {
			res["error"] = map[string]any{"code": "generation_failed", "message": "Video generation failed."}
		}
	}

	return res
}

// 方舟兼容接口的查询响应: 以上游响应为底稿, 没有的字段不补
func convTaskVideoToArkRes(ctx context.Context, task *entity.TaskVideo) map[string]any {

	res := common.VideoUpstreamResponse(task)

	// 上游响应还没有落库, 或者是网关构造的失败响应
	if res["created_at"] == nil {

		res = map[string]any{
			"created_at":   task.CreatedAt / 1000,
			"updated_at":   max(task.UpdatedAt, task.CreatedAt) / 1000,
			"service_tier": "default",
			"draft":        false,
		}

		if value := task.RequestData["safety_identifier"]; value != nil {
			res["safety_identifier"] = value
		}
	}

	res["id"], res["model"], res["status"] = task.VideoId, task.Model, arkStatus(task)

	switch res["status"] {
	case "succeeded":

		content, _ := res["content"].(map[string]any)
		if content == nil {
			content = make(map[string]any)
		}

		if content["video_url"] = common.ResolveVideoUrl(task.VideoUrl); task.VideoUrl == "" {
			delete(content, "video_url")
		}

		res["content"] = content

	case "failed", "expired":

		if value := taskError(ctx, task, res); value != nil {
			res["error"] = value
		}
	}

	return res
}

// 上游返回的失败原因原样返回, 只替换任务号; 网关自身判定的失败按屏蔽规则处理
func taskError(ctx context.Context, task *entity.TaskVideo, upstream map[string]any) any {

	if value, _ := upstream["error"].(map[string]any); value != nil {
		if message, ok := value["message"].(string); ok && task.JobId != "" && task.JobId != "-" {
			value["message"] = strings.ReplaceAll(message, task.JobId, task.VideoId)
		}
		return value
	}

	if task.Error == nil {
		return nil
	}

	code, message := errors.ShieldError(ctx, task.Error.Code, task.Error.Message)

	return map[string]any{"code": code, "message": message}
}

func nativeStatus(task *entity.TaskVideo) string {
	switch status := arkStatus(task); status {
	case "running":
		return "processing"
	case "cancelled":
		return "canceled"
	case "expired":
		return "failed"
	default:
		return status
	}
}

func arkStatus(task *entity.TaskVideo) string {
	switch task.Status {
	case "in_progress":
		return "running"
	case "completed":
		return "succeeded"
	case "failed", "cancelled", "expired":
		return task.Status
	default:
		return "queued"
	}
}

func formatTime(milli int64) string {
	return time.UnixMilli(milli).UTC().Format("2006-01-02T15:04:05.000Z")
}
