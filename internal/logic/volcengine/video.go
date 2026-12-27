package volcengine

import (
	"context"
	"encoding/json"
	"math"
	"time"

	"github.com/gogf/gf/v2/encoding/gjson"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/os/gctx"
	"github.com/gogf/gf/v2/os/grpool"
	"github.com/gogf/gf/v2/os/gtime"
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
		Body:     request.GetBody(),
		After: mcommon.AfterHandler{
			VideoMode:          detectVideoMode(params),
			IsVolcEngine:       true,
			VolcVideoCreateReq: params,
		},
		Response: func(videoId string, upstream []byte) []byte {
			return gjson.MustEncode(map[string]any{"id": videoId})
		},
	}

	if params.Frames != nil && *params.Frames > 0 {
		submit.After.Seconds = int(math.Ceil(float64(*params.Frames) / 24))
	} else if params.Duration != nil && *params.Duration > 0 {
		submit.After.Seconds = *params.Duration
	}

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

	pageNum := request.GetQuery("page_num", 1).Int64()
	if pageNum < 1 {
		pageNum = 1
	}

	filter := bson.M{
		"creator":    service.Session().GetSecretKey(ctx),
		"status":     bson.M{"$ne": "deleted"},
		"created_at": bson.M{"$gt": time.Now().Add(-7 * 24 * time.Hour).UnixMilli()},
	}

	if status := request.GetQuery("filter.status").String(); status != "" {
		switch status {
		case "running":
			filter["status"] = "in_progress"
		case "succeeded":
			filter["status"] = "completed"
		default:
			filter["status"] = status
		}
	}

	if filterModel := request.GetQuery("filter.model").String(); filterModel != "" {
		filter["model"] = filterModel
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

	listRes := smodel.VolcVideoListRes{
		Total: int(paging.Total),
	}

	for _, result := range results {
		if res := convTaskVideoToVolcRes(ctx, result); res != nil {
			listRes.Items = append(listRes.Items, res)
		}
	}

	if listRes.Items == nil {
		listRes.Items = make([]*smodel.VolcVideoTaskRes, 0)
	}

	responseBytes, err = json.Marshal(listRes)
	if err != nil {
		logger.Error(ctx, err)
		return nil, err
	}

	return responseBytes, nil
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

	responseBytes, err = json.Marshal(convTaskVideoToVolcRes(ctx, taskVideo))
	if err != nil {
		logger.Error(ctx, err)
		return nil, err
	}

	// 响应中的错误信息按 errors.ShieldErrorJson 逻辑处理: 屏蔽的错误统一返回未知错误, 不屏蔽的原样返回
	return errors.ShieldErrorJson(ctx, responseBytes), nil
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

func convTaskVideoToVolcRes(ctx context.Context, task *entity.TaskVideo) *smodel.VolcVideoTaskRes {

	status := "queued"
	switch task.Status {
	case "queued":
		status = "queued"
	case "in_progress":
		status = "running"
	case "completed":
		status = "succeeded"
	case "failed":
		status = "failed"
	case "expired":
		status = "expired"
	case "cancelled":
		status = "cancelled"
	}

	res := &smodel.VolcVideoTaskRes{
		Id:          task.VideoId,
		Model:       task.Model,
		Status:      status,
		CreatedAt:   task.CreatedAt / 1000,
		UpdatedAt:   task.UpdatedAt / 1000,
		Resolution:  volcReqString(task.RequestData, "resolution"),
		Ratio:       volcReqString(task.RequestData, "ratio"),
		ServiceTier: volcReqString(task.RequestData, "service_tier"),
		Usage:       volcUsageFromResponse(task.ResponseData),
	}

	if task.Seconds > 0 {
		seconds := task.Seconds
		res.Duration = &seconds
	}

	if seed := volcReqInt64(task.RequestData, "seed"); seed != nil {
		res.Seed = seed
	}

	if frames := volcReqInt(task.RequestData, "frames"); frames != nil {
		res.Frames = frames
	}

	if generateAudio := volcReqBool(task.RequestData, "generate_audio"); generateAudio != nil {
		res.GenerateAudio = generateAudio
	}

	if task.VideoUrl != "" {
		res.Content = &smodel.VolcVideoContentResult{VideoUrl: common.ResolveVideoUrl(task.VideoUrl)}
	}

	if task.Error != nil {
		res.Error = &smodel.VolcVideoError{Code: task.Error.Code, Message: task.Error.Message}
	}

	return res
}

func volcReqString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	return gconv.String(m[key])
}

func volcReqInt(m map[string]any, key string) *int {

	if m == nil || m[key] == nil {
		return nil
	}

	v := gconv.Int(m[key])
	if v == 0 && gconv.String(m[key]) != "0" {
		return nil
	}

	return &v
}

func volcReqInt64(m map[string]any, key string) *int64 {

	if m == nil || m[key] == nil {
		return nil
	}

	v := gconv.Int64(m[key])
	if v == 0 && gconv.String(m[key]) != "0" {
		return nil
	}

	return &v
}

func volcReqBool(m map[string]any, key string) *bool {

	if m == nil || m[key] == nil {
		return nil
	}

	v := gconv.Bool(m[key])

	return &v
}

func volcUsageFromResponse(data map[string]any) *smodel.VolcVideoUsage {

	if data == nil {
		return nil
	}

	raw := data["usage"]
	if raw == nil {
		return nil
	}

	usage := &smodel.VolcVideoUsage{}
	if err := json.Unmarshal(gjson.MustEncode(raw), usage); err != nil {
		return nil
	}

	return usage
}
