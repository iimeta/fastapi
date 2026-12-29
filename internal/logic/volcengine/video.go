package volcengine

import (
	"context"
	"encoding/json"
	"math"
	"net/url"
	"time"

	"github.com/gogf/gf/v2/encoding/gjson"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/os/gctx"
	"github.com/gogf/gf/v2/os/grpool"
	"github.com/gogf/gf/v2/os/gtime"
	sconsts "github.com/iimeta/fastapi-sdk/v2/consts"
	smodel "github.com/iimeta/fastapi-sdk/v2/model"
	"github.com/iimeta/fastapi-sdk/v2/volcengine"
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

type sVolcEngine struct{}

func init() {
	service.RegisterVolcEngine(New())
}

func New() service.IVolcEngine {
	return &sVolcEngine{}
}

// VideoCreate
func (s *sVolcEngine) VideoCreate(ctx context.Context, request *ghttp.Request, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (responseBytes []byte, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sVolcEngine VideoCreate time: %d", gtime.TimestampMilli()-now)
	}()

	params := convCreateRequest(request)

	submit := &common.VideoSubmit{
		Provider: sconsts.PROVIDER_VOLC_ENGINE,
		Model:    params.Model,
		After: mcommon.AfterHandler{
			VideoMode:          detectVideoMode(params),
			IsVolcEngine:       true,
			VolcVideoCreateReq: params,
		},
		Callback: params.CallbackUrl,
		Response: func(videoId string, upstream []byte) []byte {
			return gjson.MustEncode(map[string]any{"id": videoId})
		},
	}

	if submit.Callback != "" && !isHttpUrl(submit.Callback) {
		return nil, &common.VideoNativeError{Status: 400, Code: "InvalidParameter.callback_url", Message: "The parameter `callback_url` specified in the request is not valid.", Param: "callback_url"}
	}

	if params.GenerateAudio != nil {
		if submit.After.VideoAudio = "off"; *params.GenerateAudio {
			submit.After.VideoAudio = "on"
		}
	}

	if params.Frames != nil && *params.Frames > 0 {
		submit.After.Seconds = int(math.Ceil(float64(*params.Frames) / 24))
	} else if params.Duration != nil && *params.Duration > 0 {
		submit.After.Seconds = *params.Duration
	}

	// 样片第二步: 样片只存在于第一步的上游账号中, 固定使用第一步的渠道和密钥; 是否含输入视频也以第一步为准
	if draftId := draftTaskId(params); draftId != "" {

		if submit.Pin, err = common.FindVideoTask(ctx, draftId); err != nil {
			logger.Error(ctx, err)
			return nil, err
		}

		if submit.Pin.JobId == "" || submit.Pin.JobId == "-" {
			return nil, common.NewVideoTaskNotFound(draftId)
		}

		submit.Mask = map[string]string{submit.Pin.JobId: draftId}
		submit.After.VideoMode = submit.Pin.VideoMode
		submit.After.Seconds = submit.Pin.Seconds
	}

	if submit.Body, err = convUpstreamBody(request.GetBody(), submit.Pin); err != nil {
		logger.Error(ctx, err)
		return nil, &common.VideoNativeError{Status: 400, Code: "InvalidParameter", Message: "The request body is not a valid JSON object."}
	}

	submit.After.RequestData = util.ConvToMap(request.GetBody())

	return common.SubmitVideoTask(ctx, submit, fallbackModelAgent, fallbackModel, retry...)
}

// VideoList
func (s *sVolcEngine) VideoList(ctx context.Context, request *ghttp.Request, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (responseBytes []byte, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sVolcEngine VideoList time: %d", gtime.TimestampMilli()-now)
	}()

	var (
		modelName = convModel(request)
		mak       = &common.MAK{
			Model:              modelName,
			FallbackModelAgent: fallbackModelAgent,
			FallbackModel:      fallbackModel,
		}
		retryInfo *mcommon.Retry
		attempt   *common.AttemptLog
		totalTime int64
	)

	defer func() {

		totalTime = gtime.TimestampMilli() - now

		if mak.ReqModel != nil && mak.RealModel != nil {
			if err := grpool.Add(gctx.NeverDone(ctx), func(ctx context.Context) {

				after := &mcommon.AfterHandler{
					Action:       consts.ACTION_LIST,
					RequestData:  map[string]any{"model": modelName},
					ResponseData: util.ConvToMap(responseBytes),
					Error:        err,
					RetryInfo:    retryInfo,
					TotalTime:    totalTime,
				}
				common.FinishAttempt(ctx, now, attempt, after)
				common.AfterHandler(ctx, mak, after)

			}); err != nil {
				logger.Error(ctx, err)
			}
		}
	}()

	pageSize := request.GetQuery("page_size", 20).Int64()
	if pageSize > 500 {
		pageSize = 500
	}

	if pageSize < 1 {
		pageSize = 20
	}

	pageNum := request.GetQuery("page_num", 1).Int64()
	if pageNum < 1 {
		pageNum = 1
	}

	filter := videoListFilter(request.URL.Query(), service.Session().GetSecretKey(ctx), time.Now())

	if filterModel := request.GetQuery("filter.model").String(); filterModel != "" {
		modelName = filterModel
	}

	paging := &db.Paging{
		Page:     pageNum,
		PageSize: pageSize,
	}

	results, err := dao.TaskVideo.FindByPage(ctx, paging, filter, &dao.FindOptions{SortFields: []string{"-created_at"}})
	if err != nil {
		logger.Error(ctx, err)
		return nil, err
	}

	if len(results) > 0 {
		mak.InitTaskMAK(ctx, results[0])
	}

	items := make([]map[string]any, 0, len(results))
	for _, result := range results {
		items = append(items, convTaskVideoToVolcRes(ctx, result))
	}

	return gjson.MustEncode(map[string]any{"items": items, "total": paging.Total}), nil
}

// VideoRetrieve
func (s *sVolcEngine) VideoRetrieve(ctx context.Context, request *ghttp.Request, taskId string, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (responseBytes []byte, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sVolcEngine VideoRetrieve time: %d", gtime.TimestampMilli()-now)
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

	return gjson.MustEncode(convTaskVideoToVolcRes(ctx, taskVideo)), nil
}

// VideoDelete 排队中的任务取消, 已结束的任务删除记录, 与官方一致; 运行中的任务由上游决定能否取消
func (s *sVolcEngine) VideoDelete(ctx context.Context, request *ghttp.Request, taskId string, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sVolcEngine VideoDelete time: %d", gtime.TimestampMilli()-now)
	}()

	mak := &common.MAK{}

	defer func() {
		common.LogVideoTask(ctx, mak, now, &mcommon.AfterHandler{
			Action:      consts.ACTION_DELETE,
			VideoId:     taskId,
			RequestData: map[string]any{"task_id": taskId},
			Error:       err,
		})
	}()

	taskVideo, err := common.FindVideoTask(ctx, taskId)
	if err != nil {
		logger.Error(ctx, err)
		return err
	}

	mak.InitTaskMAK(ctx, taskVideo)

	if common.IsVideoTaskFinished(taskVideo.Status) {
		if err = common.DeleteVideoTask(ctx, taskVideo); err != nil {
			logger.Error(ctx, err)
		}
		return err
	}

	if err = common.CancelVideoTask(ctx, taskVideo); err != nil {
		logger.Error(ctx, err)
	}

	return err
}

func convModel(request *ghttp.Request) string {

	m := request.GetHeader("X-Model")

	if m == "" {
		m = request.GetQuery("filter.model").String()
	}

	if m == "" {
		if j, err := request.GetJson(); err == nil {
			m = j.Get("model").String()
		}
	}

	return m
}

func convCreateRequest(request *ghttp.Request) *smodel.VolcVideoCreateReq {

	req := new(smodel.VolcVideoCreateReq)

	if j, err := request.GetJson(); err == nil {
		if err := j.Scan(req); err != nil {
			req.Model = j.Get("model").String()
		}
	}

	return req
}

func detectVideoMode(req *smodel.VolcVideoCreateReq) string {
	for _, c := range req.Content {
		if c.Type == "video_url" {
			return "has_video_input"
		}
	}
	return "no_video_input"
}

func isHttpUrl(rawUrl string) bool {
	u, err := url.Parse(rawUrl)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func draftTaskId(req *smodel.VolcVideoCreateReq) string {
	for _, c := range req.Content {
		if c.Type == "draft_task" && c.DraftTask != nil {
			return c.DraftTask.Id
		}
	}
	return ""
}

// 去掉回调地址, 并把样片任务号换成上游任务号, 其余字段逐字节保留
func convUpstreamBody(body []byte, draft *entity.TaskVideo) ([]byte, error) {

	fields := make(map[string]json.RawMessage)
	if err := json.Unmarshal(body, &fields); err != nil {
		return nil, err
	}

	if fields["callback_url"] == nil && draft == nil {
		return body, nil
	}

	delete(fields, "callback_url")

	if draft != nil {

		var content []map[string]json.RawMessage
		if err := json.Unmarshal(fields["content"], &content); err != nil {
			return nil, err
		}

		for _, item := range content {
			if item["draft_task"] != nil {
				item["draft_task"] = gjson.MustEncode(smodel.VolcVideoDraftTask{Id: draft.JobId})
			}
		}

		fields["content"] = gjson.MustEncode(content)
	}

	return json.Marshal(fields)
}

// 列表查询条件: 只包含当前密钥最近7天的任务
func videoListFilter(query url.Values, creator string, now time.Time) bson.M {

	conditions := bson.A{
		// 旧任务没有保存厂商代码
		bson.M{"provider_code": bson.M{"$in": bson.A{sconsts.PROVIDER_VOLC_ENGINE, nil, ""}}},
	}

	// 旧版后台会把转存到期的已完成任务改为 expired, 用完成时间区分
	isCompleted := bson.M{"completed_at": bson.M{"$gt": 0}}

	switch status := query.Get("filter.status"); status {
	case "":
		conditions = append(conditions, bson.M{"status": bson.M{"$ne": "deleted"}})
	case "running":
		conditions = append(conditions, bson.M{"status": "in_progress"})
	case "succeeded":
		conditions = append(conditions, bson.M{"$or": bson.A{bson.M{"status": "completed"}, bson.M{"$and": bson.A{bson.M{"status": "expired"}, isCompleted}}}})
	case "expired":
		conditions = append(conditions, bson.M{"status": "expired", "$nor": bson.A{isCompleted}})
	case "deleted":
		// 官方没有该状态, 已删除的任务不可查询
		conditions = append(conditions, bson.M{"status": bson.M{"$in": bson.A{}}})
	default:
		conditions = append(conditions, bson.M{"status": status})
	}

	if taskIds := query["filter.task_ids"]; len(taskIds) > 0 {
		conditions = append(conditions, bson.M{"video_id": bson.M{"$in": taskIds}})
	}

	if modelName := query.Get("filter.model"); modelName != "" {
		conditions = append(conditions, bson.M{"model": modelName})
	}

	switch serviceTier := query.Get("filter.service_tier"); serviceTier {
	case "":
	case "default":
		conditions = append(conditions, bson.M{"request_data.service_tier": bson.M{"$in": bson.A{nil, "", "default"}}})
	default:
		conditions = append(conditions, bson.M{"request_data.service_tier": serviceTier})
	}

	return bson.M{
		"creator":    creator,
		"created_at": bson.M{"$gt": now.Add(-7 * 24 * time.Hour).UnixMilli()},
		"$and":       conditions,
	}
}

// 以上游原始响应为底稿, 只替换任务号、模型名、状态和文件地址, 上游的实际分辨率、比例、种子等原样返回
func convTaskVideoToVolcRes(ctx context.Context, task *entity.TaskVideo) map[string]any {

	res := common.VideoUpstreamResponse(task)

	// 上游响应还没有落库, 或者是网关构造的失败响应: 用请求参数补齐
	if res["id"] == nil || res["created_at"] == nil {

		res = map[string]any{
			"created_at": task.CreatedAt / 1000,
			"updated_at": task.UpdatedAt / 1000,
		}

		for _, key := range []string{"resolution", "ratio", "service_tier", "generate_audio", "seed", "frames", "draft", "output_format", "priority", "safety_identifier", "execution_expires_after"} {
			if value := task.RequestData[key]; value != nil {
				res[key] = value
			}
		}

		if task.Seconds > 0 && res["frames"] == nil {
			res["duration"] = task.Seconds
		}

		if task.Error != nil {
			// 网关自身判定的失败(如提交结果不明), 文案按屏蔽规则处理
			code, message := errors.ShieldError(ctx, task.Error.Code, task.Error.Message)
			res["error"] = map[string]any{"code": code, "message": message}
		}
	}

	res["id"] = task.VideoId
	res["model"] = task.Model
	res["status"] = volcStatus(task)

	if res["draft_task_id"] != nil {
		if draftId := gjson.New(gjson.MustEncode(task.RequestData)).Get("content.0.draft_task.id").String(); draftId != "" {
			res["draft_task_id"] = draftId
		} else {
			delete(res, "draft_task_id")
		}
	}

	content, _ := res["content"].(map[string]any)
	volcengine.TrimContentUrls(content)

	if res["status"] != "succeeded" {
		return res
	}

	if content == nil {
		content = make(map[string]any)
	}
	res["content"] = content

	if content["video_url"] = common.ResolveVideoUrl(task.VideoUrl); task.VideoUrl == "" {
		delete(content, "video_url")
	}

	if content["last_frame_url"] != nil && task.LastFrameUrl != "" {
		content["last_frame_url"] = common.ResolveVideoUrl(task.LastFrameUrl)
	}

	return res
}

func volcStatus(task *entity.TaskVideo) string {
	switch task.Status {
	case "in_progress":
		return "running"
	case "completed":
		return "succeeded"
	case "expired":
		// 旧版后台会把转存到期的已完成任务改为 expired
		if task.CompletedAt > 0 {
			return "succeeded"
		}
		return "expired"
	case "failed", "cancelled":
		return task.Status
	default:
		return "queued"
	}
}
