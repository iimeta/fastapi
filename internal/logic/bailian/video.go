package bailian

import (
	"context"
	"time"

	"github.com/gogf/gf/v2/encoding/gjson"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/net/gtrace"
	"github.com/gogf/gf/v2/os/gfile"
	"github.com/gogf/gf/v2/os/gtime"
	"github.com/gogf/gf/v2/text/gstr"
	"github.com/gogf/gf/v2/util/gconv"
	sconsts "github.com/iimeta/fastapi-sdk/v2/consts"
	smodel "github.com/iimeta/fastapi-sdk/v2/model"
	"github.com/iimeta/fastapi/v2/internal/consts"
	"github.com/iimeta/fastapi/v2/internal/dao"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	"github.com/iimeta/fastapi/v2/internal/model"
	mcommon "github.com/iimeta/fastapi/v2/internal/model/common"
	"github.com/iimeta/fastapi/v2/internal/model/entity"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/db"
	"github.com/iimeta/fastapi/v2/utility/logger"
	"github.com/iimeta/fastapi/v2/utility/util"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// VideoCreate
func (s *sBailian) VideoCreate(ctx context.Context, request *ghttp.Request, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (responseBytes []byte, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sBailian VideoCreate time: %d", gtime.TimestampMilli()-now)
	}()

	// 与官方一致: 视频只支持异步调用
	if request.GetHeader("X-DashScope-Async") != "enable" {
		return nil, &common.VideoNativeError{Status: 403, Code: "AccessDenied", Message: "current user api does not support synchronous calls"}
	}

	params := convVideoCreateRequest(request)

	submit := &common.VideoSubmit{
		Provider: sconsts.PROVIDER_BAILIAN,
		Model:    params.Model,
		Body:     request.GetBody(),
		After: mcommon.AfterHandler{
			Prompt:       params.Input.Prompt,
			Seconds:      videoSeconds(params),
			Size:         videoSize(params),
			Resolution:   videoResolution(params),
			VideoMode:    detectVideoMode(params),
			DynamicRange: videoDynamicRange(params),
			VideoAudio:   videoAudio(params),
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
	}

	// 使用 oss:// 临时素材时需要该请求头, 上游才会解析
	if resolve := request.GetHeader("X-DashScope-OssResourceResolve"); resolve != "" {
		submit.Header = map[string]string{"X-DashScope-OssResourceResolve": resolve}
	}

	return common.SubmitVideoTask(ctx, submit, fallbackModelAgent, fallbackModel, retry...)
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

		// 与官方一致: 任务不存在或已过期时返回 UNKNOWN 状态, 不是请求错误
		if common.IsVideoTaskNotFound(err) {
			return gjson.MustEncode(unknownTask(ctx, taskId)), nil
		}

		logger.Error(ctx, err)
		return nil, err
	}

	mak.InitTaskMAK(ctx, taskVideo)

	return gjson.MustEncode(convTaskVideoToBailianRes(ctx, taskVideo)), nil
}

// VideoList 只返回当前密钥创建的任务, 不透传上游主账号范围的列表
func (s *sBailian) VideoList(ctx context.Context, request *ghttp.Request) (responseBytes []byte, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sBailian VideoList time: %d", gtime.TimestampMilli()-now)
	}()

	filter, paging, err := videoListFilter(request, time.Now())
	if err != nil {
		return nil, err
	}

	filter["creator"] = service.Session().GetSecretKey(ctx)

	results, err := dao.TaskVideo.FindByPage(ctx, paging, filter, &dao.FindOptions{SortFields: []string{"-created_at"}})
	if err != nil {
		logger.Error(ctx, err)
		return nil, err
	}

	data := make([]map[string]any, 0, len(results))
	for _, result := range results {

		item := map[string]any{
			"task_id":    result.VideoId,
			"model_name": result.Model,
			"status":     bailianStatus(result.Status),
			"request_id": result.TraceId,
			"gmt_create": result.CreatedAt,
			"start_time": result.CreatedAt,
		}

		if common.IsVideoTaskFinished(result.Status) {
			item["end_time"] = result.UpdatedAt
			if result.CompletedAt > 0 {
				item["end_time"] = result.CompletedAt * 1000
			}
		}

		data = append(data, item)
	}

	return gjson.MustEncode(map[string]any{
		"request_id": gtrace.GetTraceID(ctx),
		"data":       data,
		"total":      paging.Total,
		"total_page": (paging.Total + paging.PageSize - 1) / paging.PageSize,
		"page_no":    paging.Page,
		"page_size":  paging.PageSize,
	}), nil
}

// VideoCancel 只能取消排队中的任务
func (s *sBailian) VideoCancel(ctx context.Context, request *ghttp.Request, taskId string) (responseBytes []byte, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sBailian VideoCancel time: %d", gtime.TimestampMilli()-now)
	}()

	mak := &common.MAK{}

	defer func() {
		common.LogVideoTask(ctx, mak, now, &mcommon.AfterHandler{
			Action:       consts.ACTION_CANCEL,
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

	if taskVideo.Status != "queued" {
		err = errCancelNotPending()
		return nil, err
	}

	if err = common.CancelVideoTask(ctx, taskVideo); err != nil {

		logger.Error(ctx, err)

		if common.IsVideoTaskConflict(err) {
			err = errCancelNotPending()
		}

		return nil, err
	}

	return gjson.MustEncode(map[string]any{"request_id": gtrace.GetTraceID(ctx)}), nil
}

func errCancelNotPending() error {
	return &common.VideoNativeError{Status: 400, Code: "UnsupportedOperation", Message: "Failed to cancel the task, please confirm if the task is in PENDING status."}
}

const bailianTimeLayout = "20060102150405"

// 列表查询条件: 时间格式 YYYYMMDDhhmmss, 间隔不超过24小时, 不传时为最近24小时
func videoListFilter(request *ghttp.Request, now time.Time) (bson.M, *db.Paging, error) {

	invalid := func(message string) error {
		return &common.VideoNativeError{Status: 400, Code: "InvalidParameter", Message: message}
	}

	startTime, endTime := now.Add(-24*time.Hour), now

	var err error

	if value := request.GetQuery("end_time").String(); value != "" {
		if endTime, err = time.ParseInLocation(bailianTimeLayout, value, time.Local); err != nil {
			return nil, nil, invalid("end_time must be in the format of YYYYMMDDhhmmss.")
		}
		startTime = endTime.Add(-24 * time.Hour)
	}

	if value := request.GetQuery("start_time").String(); value != "" {
		if startTime, err = time.ParseInLocation(bailianTimeLayout, value, time.Local); err != nil {
			return nil, nil, invalid("start_time must be in the format of YYYYMMDDhhmmss.")
		}
		if request.GetQuery("end_time").IsEmpty() {
			endTime = startTime.Add(24 * time.Hour)
		}
	}

	if endTime.Before(startTime) || endTime.Sub(startTime) > 24*time.Hour {
		return nil, nil, invalid("The interval between start_time and end_time must not exceed 24 hours.")
	}

	filter := bson.M{
		"provider_code": sconsts.PROVIDER_BAILIAN,
		"format":        consts.VIDEO_FORMAT_OFFICIAL,
		"status":        bson.M{"$ne": "deleted"},
		"created_at":    bson.M{"$gte": startTime.UnixMilli(), "$lte": endTime.UnixMilli() + 999},
	}

	if taskId := request.GetQuery("task_id").String(); taskId != "" {
		filter["video_id"] = taskId
	}

	if modelName := request.GetQuery("model_name").String(); modelName != "" {
		filter["model"] = modelName
	}

	if value := request.GetQuery("status").String(); value != "" {

		status, ok := map[string]string{
			"PENDING": "queued", "RUNNING": "in_progress", "SUCCEEDED": "completed",
			"FAILED": "failed", "CANCELED": "cancelled", "UNKNOWN": "expired",
		}[value]
		if !ok {
			return nil, nil, invalid("The status is invalid.")
		}

		filter["status"] = status
	}

	paging := &db.Paging{Page: request.GetQuery("page_no", 1).Int64(), PageSize: request.GetQuery("page_size", 10).Int64()}

	if paging.Page < 1 || paging.PageSize < 1 || paging.PageSize > 100 {
		return nil, nil, invalid("page_no must be greater than 0 and page_size must be between 1 and 100.")
	}

	return filter, paging, nil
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

// 计费秒数: 只用于创建时的估算, 完成后按上游返回的实际时长计费.
// 不同型号未传 duration 时的官方默认值不同; -1 为智能时长、0 为随输入视频, 创建时无法确定
func videoSeconds(req *smodel.BailianVideoCreateReq) int {

	if req.Parameters == nil || req.Parameters.Duration == nil {

		if gstr.HasPrefix(req.Model, "happywan") || gstr.Contains(req.Model, "videoedit") || gstr.Contains(req.Model, "video-edit") {
			return 0
		}

		return 5
	}

	if *req.Parameters.Duration < 0 {
		return 0
	}

	return *req.Parameters.Duration
}

// 按 resolution + ratio 映射为像素尺寸用于匹配定价, 默认 1080P; ratio 为 adaptive 或缺省时按 16:9 估算.
// 旧版万相直接传 size
func videoSize(req *smodel.BailianVideoCreateReq) string {

	if req.Parameters != nil && req.Parameters.Size != "" {
		return req.Parameters.Size
	}

	resolution, ratio := "1080p", ""

	if req.Parameters != nil {
		if req.Parameters.Resolution != "" {
			resolution = req.Parameters.Resolution
		}
		ratio = req.Parameters.Ratio
	}

	return sconsts.VideoPricingSize(resolution, ratio)
}

// 按分辨率定价时使用; 旧版万相只传 size, 按像素总量归到对应的分辨率
func videoResolution(req *smodel.BailianVideoCreateReq) string {

	if req.Parameters != nil && req.Parameters.Size != "" {

		values := gstr.Split(gstr.Replace(gstr.ToLower(req.Parameters.Size), "x", "*"), "*")
		if len(values) != 2 {
			return ""
		}

		switch pixels := gconv.Int(values[0]) * gconv.Int(values[1]); {
		case pixels <= 0:
			return ""
		case pixels <= 500000:
			return "480p"
		case pixels <= 1000000:
			return "720p"
		default:
			return "1080p"
		}
	}

	if req.Parameters != nil && req.Parameters.Resolution != "" {
		return gstr.ToLower(req.Parameters.Resolution)
	}

	return "1080p"
}

func videoDynamicRange(req *smodel.BailianVideoCreateReq) string {

	if req.Parameters != nil && req.Parameters.DynamicRange != "" {
		return gstr.ToLower(req.Parameters.DynamicRange)
	}

	return "sdr"
}

func videoAudio(req *smodel.BailianVideoCreateReq) string {

	if req.Parameters != nil && req.Parameters.Audio != nil && !*req.Parameters.Audio {
		return "off"
	}

	return "on"
}

// 素材中是否含输入视频, 不同型号的字段不同
func detectVideoMode(req *smodel.BailianVideoCreateReq) string {

	for _, media := range req.Input.Media {
		switch media.Type {
		case "reference_video", "video", "first_clip":
			return "has_video_input"
		}
	}

	if req.Input.VideoUrl != "" || req.Input.FirstClipUrl != "" || req.Input.LastClipUrl != "" || len(req.Input.ReferenceVideoUrls) > 0 {
		return "has_video_input"
	}

	for _, url := range req.Input.ReferenceUrls {
		if ext := gstr.ToLower(gfile.Ext(gstr.Split(url, "?")[0])); ext == ".mp4" || ext == ".mov" {
			return "has_video_input"
		}
	}

	return "no_video_input"
}

// 以上游原始响应为底稿, 只替换任务号、请求号、模型名、状态和文件地址
func convTaskVideoToBailianRes(ctx context.Context, task *entity.TaskVideo) map[string]any {

	// 与官方一致: 过期的任务只返回任务号和状态
	if task.Status == "expired" && task.CompletedAt == 0 {
		return unknownTask(ctx, task.VideoId)
	}

	res := common.VideoUpstreamResponse(task)
	res["request_id"] = gtrace.GetTraceID(ctx)

	output, _ := res["output"].(map[string]any)
	if output == nil {
		// 上游响应还没有落库, 或者是旧任务由网关构造的响应
		output = make(map[string]any)
		delete(res, "status")
		delete(res, "error")
	}
	res["output"] = output

	if _, ok := res["model"]; ok {
		res["model"] = task.Model
	}

	output["task_id"] = task.VideoId
	output["task_status"] = bailianStatus(task.Status)

	if output["submit_time"] == nil {
		output["submit_time"] = bailianTime(task.CreatedAt)
	}

	if output["orig_prompt"] == nil && task.Prompt != "" {
		output["orig_prompt"] = task.Prompt
	}

	switch task.Status {
	case "completed", "expired":

		// 旧版后台会把转存到期的已完成任务改为 expired
		output["task_status"] = "SUCCEEDED"

		if output["end_time"] == nil {
			output["end_time"] = bailianTime(task.CompletedAt * 1000)
		}

		setVideoUrl(output, common.ResolveVideoUrl(task.VideoUrl))

		if output["last_frame_url"] != nil && task.LastFrameUrl != "" {
			output["last_frame_url"] = common.ResolveVideoUrl(task.LastFrameUrl)
		}

		if res["usage"] == nil {
			res["usage"] = map[string]any{"video_count": 1, "duration": task.Seconds, "output_video_duration": task.Seconds}
		}

	case "failed":

		if output["end_time"] == nil {
			output["end_time"] = bailianTime(task.UpdatedAt)
		}

		if output["code"] == nil && task.Error != nil {
			// 网关自身判定的失败(如提交结果不明), 文案按屏蔽规则处理
			output["code"], output["message"] = errors.ShieldError(ctx, task.Error.Code, task.Error.Message)
		}
	}

	return res
}

// 把响应中的视频地址换成网关的地址, 位置与上游保持一致
func setVideoUrl(output map[string]any, videoUrl string) {

	if results, ok := output["results"].(map[string]any); ok && results["video_url"] != nil {
		results["video_url"] = videoUrl
		return
	}

	key := "video_url"
	if output["output_video_url"] != nil {
		key = "output_video_url"
	}

	if output[key] = videoUrl; videoUrl == "" {
		delete(output, key)
	}
}

func unknownTask(ctx context.Context, taskId string) map[string]any {
	return map[string]any{
		"request_id": gtrace.GetTraceID(ctx),
		"output":     map[string]any{"task_id": taskId, "task_status": "UNKNOWN"},
	}
}

func bailianStatus(status string) string {
	switch status {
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

func bailianTime(ms int64) string {
	return time.UnixMilli(ms).Format("2006-01-02 15:04:05.000")
}
