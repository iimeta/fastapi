package kling

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gredis"
	"github.com/gogf/gf/v2/encoding/gjson"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/net/gtrace"
	"github.com/gogf/gf/v2/os/gctx"
	"github.com/gogf/gf/v2/os/gtime"
	"github.com/gogf/gf/v2/util/gconv"
	"github.com/gogf/gf/v2/util/guid"
	sdk "github.com/iimeta/fastapi-sdk/v2"
	sconsts "github.com/iimeta/fastapi-sdk/v2/consts"
	"github.com/iimeta/fastapi-sdk/v2/kling"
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
	"github.com/iimeta/fastapi/v2/utility/redis"
	"github.com/iimeta/fastapi/v2/utility/util"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	codeInvalidParam  = "1201"
	codeModelNotFound = "1203"

	maxRetrieveIds   = 500
	defaultListLimit = 100
	maxListLimit     = 500

	fileRetention   = 30 * 24 * time.Hour // 官方对生成文件和任务记录的保留时间
	refreshInterval = 30 * time.Minute    // 没有转存的文件地址可能提前失效, 超过该时间重新向上游查询
	refreshBatch    = 100

	externalIdLockTTL = int64(1800) // 秒
)

type sKling struct{}

func init() {
	service.RegisterKling(New())
}

func New() service.IKling {
	return &sKling{}
}

// VideoCreate 文生视频、图生视频、全能参考, 能力和模型都在路径里
func (s *sKling) VideoCreate(ctx context.Context, request *ghttp.Request, capability string, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (responseBytes []byte, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sKling VideoCreate time: %d", gtime.TimestampMilli()-now)
	}()

	modelName := request.GetRouter("model").String()

	videoModel := kling.GetVideoModel(capability, modelName)
	if videoModel == nil {
		return nil, &common.VideoNativeError{Status: http.StatusNotFound, Code: codeModelNotFound, Message: "The model '" + modelName + "' does not exist or is not supported on /" + capability + "."}
	}

	params, err := parseCreateRequest(request.GetBody(), videoModel)
	if err != nil {
		logger.Error(ctx, err)
		return nil, err
	}

	if params.ExternalTaskId != "" {

		unlock, err := lockExternalTaskId(ctx, params.ExternalTaskId)
		if err != nil {
			logger.Error(ctx, err)
			return nil, err
		}

		defer unlock()
	}

	// 自定义任务号在上游账号下必须唯一, 不同用户可能重复, 因此总是换成网关生成的, 提交结果不明时用它确认任务是否已创建
	upstreamId := guid.S()

	body, err := convUpstreamBody(request.GetBody(), upstreamId)
	if err != nil {
		logger.Error(ctx, err)
		return nil, invalidParam("The request body is not a valid JSON object.")
	}

	return common.SubmitVideoTask(ctx, &common.VideoSubmit{
		Provider: sconsts.PROVIDER_KLING,
		Model:    modelName,
		Body:     body,
		Callback: params.CallbackUrl,
		Mask:     map[string]string{upstreamId: params.ExternalTaskId},
		After: mcommon.AfterHandler{
			Prompt:         params.Prompt,
			Seconds:        params.Seconds,
			Resolution:     params.Resolution,
			DynamicRange:   params.DynamicRange,
			VideoAudio:     params.Audio,
			VideoMode:      params.VideoMode,
			ExternalTaskId: params.ExternalTaskId,
			RequestData:    trimContents(request.GetBody()),
		},
		Path: func(model string) string {
			return kling.VideoPath(capability, model)
		},
		IsModelInPath: true,
		Confirm: func(ctx context.Context, adapter sdk.AdapterOfficialGroup) []byte {
			return confirmTask(ctx, adapter, upstreamId)
		},
		Response: func(videoId string, upstream []byte) []byte {

			data := make(map[string]any)
			_ = json.Unmarshal(common.HideUpstreamCost(upstream), &data)

			created := gtime.TimestampMilli()

			return response(ctx, kling.ConvTask(&kling.Task{
				Id:         videoId,
				ExternalId: params.ExternalTaskId,
				Status:     "queued",
				CreatedAt:  created,
				UpdatedAt:  created,
				Upstream:   data,
			}))
		},
	}, fallbackModelAgent, fallbackModel, retry...)
}

// VideoRetrieve 批量查询任务, 只返回当前密钥创建的任务
func (s *sKling) VideoRetrieve(ctx context.Context, request *ghttp.Request) (responseBytes []byte, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sKling VideoRetrieve time: %d", gtime.TimestampMilli()-now)
	}()

	taskIds, externalIds := splitIds(request.GetQuery("task_ids").String()), splitIds(request.GetQuery("external_task_ids").String())

	if (len(taskIds) == 0) == (len(externalIds) == 0) {
		return nil, invalidParam("Exactly one of task_ids and external_task_ids is required.")
	}

	key, field, ids := "task_ids", "video_id", taskIds
	if len(externalIds) > 0 {
		key, field, ids = "external_task_ids", "external_task_id", externalIds
	}

	if len(ids) > maxRetrieveIds {
		return nil, invalidParam("The number of " + key + " must not exceed " + strconv.Itoa(maxRetrieveIds) + ".")
	}

	var (
		mak     = &common.MAK{}
		videoId string
	)

	defer func() {
		common.LogVideoTask(ctx, mak, now, &mcommon.AfterHandler{
			Action:       consts.ACTION_RETRIEVE,
			VideoId:      videoId,
			RequestData:  map[string]any{key: strings.Join(ids, ",")},
			ResponseData: util.ConvToMap(responseBytes),
			Error:        err,
		})
	}()

	results, err := dao.TaskVideo.Find(ctx, bson.M{
		field:           bson.M{"$in": ids},
		"creator":       service.Session().GetSecretKey(ctx),
		"provider_code": sconsts.PROVIDER_KLING,
		"status":        bson.M{"$ne": "deleted"},
	}, &dao.FindOptions{ExcludeFields: []string{"request_data"}})
	if err != nil {
		logger.Error(ctx, err)
		return nil, err
	}

	if len(results) == 0 {
		err = common.NewVideoTaskNotFound(strings.Join(ids, ","))
		logger.Error(ctx, err)
		return nil, err
	}

	mak.InitTaskMAK(ctx, results[0])

	if len(results) == 1 {
		videoId = results[0].VideoId
	}

	refreshFiles(ctx, results, time.Now())

	// 按请求的顺序返回
	tasks := make(map[string]*entity.TaskVideo, len(results))
	for _, result := range results {
		if field == "video_id" {
			tasks[result.VideoId] = result
		} else {
			tasks[result.ExternalTaskId] = result
		}
	}

	data := make([]map[string]any, 0, len(results))
	for _, id := range ids {
		if task := tasks[id]; task != nil {
			data = append(data, convTask(ctx, task))
			delete(tasks, id)
		}
	}

	return response(ctx, data), nil
}

// VideoList 只返回当前密钥创建的任务, 不透传上游账号范围的列表
func (s *sKling) VideoList(ctx context.Context, request *ghttp.Request) (responseBytes []byte, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sKling VideoList time: %d", gtime.TimestampMilli()-now)
	}()

	query, err := parseListRequest(request.GetBody(), service.Session().GetSecretKey(ctx), time.Now())
	if err != nil {
		logger.Error(ctx, err)
		return nil, err
	}

	// 多取一条用于判断是否还有下一页
	results, err := dao.TaskVideo.FindByPage(ctx, &db.Paging{Page: 1, PageSize: int64(query.Limit + 1)}, query.Filter, &dao.FindOptions{
		SortFields:    []string{"-created_at", "-_id"},
		ExcludeFields: []string{"request_data"},
	})
	if err != nil {
		logger.Error(ctx, err)
		return nil, err
	}

	nextCursor, hasMore := "", len(results) > query.Limit
	if hasMore {
		results = results[:query.Limit]
		last := results[len(results)-1]
		nextCursor = encodeCursor(&listCursor{CreatedAt: last.CreatedAt, Id: last.Id, Start: query.Start})
	}

	data := make([]map[string]any, 0, len(results))
	for _, result := range results {
		data = append(data, convTask(ctx, result))
	}

	return response(ctx, map[string]any{
		"result":      data,
		"count":       len(data),
		"next_cursor": nextCursor,
		"has_more":    hasMore,
	}), nil
}

func response(ctx context.Context, data any) []byte {
	return gjson.MustEncode(map[string]any{
		"code":       0,
		"message":    "SUCCEED",
		"request_id": gtrace.GetTraceID(ctx),
		"data":       data,
	})
}

func invalidParam(message string) error {
	return &common.VideoNativeError{Status: http.StatusBadRequest, Code: codeInvalidParam, Message: message}
}

type createParams struct {
	Prompt         string
	Seconds        int
	Resolution     string
	DynamicRange   string
	Audio          string
	VideoMode      string
	CallbackUrl    string
	ExternalTaskId string
}

// 主体和音色属于创建它的上游账号, 在支持按归属固定渠道之前不能提交, 否则会用到别的账号或别的用户的素材
var unsupportedContents = map[string]string{"element": "element_id", "voice": "voice_id"}

// 只解析计费和网关自身需要的字段, 其余由上游校验
func parseCreateRequest(body []byte, videoModel *kling.VideoModel) (*createParams, error) {

	fields := make(map[string]json.RawMessage)
	if err := json.Unmarshal(body, &fields); err != nil || fields == nil {
		return nil, invalidParam("The request body is not a valid JSON object.")
	}

	j := gjson.New(body)

	if options := j.Get("options"); !options.IsNil() && !options.IsMap() {
		return nil, invalidParam("options must be an object.")
	}

	params := &createParams{
		Prompt:         j.Get("prompt").String(),
		VideoMode:      "no_video_input",
		DynamicRange:   strings.ToLower(j.Get("settings.dynamic_range").String()),
		Audio:          videoModel.Audio,
		Seconds:        videoModel.Seconds,
		CallbackUrl:    j.Get("options.callback_url").String(),
		ExternalTaskId: j.Get("options.external_task_id").String(),
	}

	if params.CallbackUrl != "" && !common.IsHttpUrl(params.CallbackUrl) {
		return nil, invalidParam("options.callback_url must be a valid http or https url.")
	}

	hasBaseVideo := false

	for _, content := range j.Get("contents").Maps() {
		switch contentType := gconv.String(content["type"]); contentType {
		case "prompt":
			if params.Prompt == "" {
				params.Prompt = gconv.String(content["text"])
			}
		case "feature_video", "base_video":
			params.VideoMode = "has_video_input"
			hasBaseVideo = hasBaseVideo || contentType == "base_video"
		default:
			if unsupportedContents[contentType] != "" {
				return nil, invalidParam("contents of type '" + contentType + "' are not supported yet: the " + unsupportedContents[contentType] + " belongs to another account.")
			}
		}
	}

	resolution, ok := videoModel.Resolution(j.Get("settings.resolution").String())
	if !ok {
		return nil, invalidParam("settings.resolution must be one of " + strings.Join(videoModel.Resolutions, ", ") + ".")
	}

	params.Resolution = resolution

	if params.DynamicRange == "" {
		params.DynamicRange = "sdr"
	}

	if audio := j.Get("settings.audio").String(); audio != "" {
		if params.Audio = "off"; audio == "native" {
			params.Audio = "on"
		}
	}

	if duration := j.Get("settings.duration").Int(); duration > 0 {
		params.Seconds = duration
	}

	// 编辑视频时 duration 不生效, 时长随输入视频, 完成后按实际时长计费
	if hasBaseVideo {
		params.Seconds = 0
	}

	return params, nil
}

// 去掉回调地址并替换自定义任务号, 其余字段逐字节保留
func convUpstreamBody(body []byte, externalTaskId string) ([]byte, error) {

	fields := make(map[string]json.RawMessage)
	if err := json.Unmarshal(body, &fields); err != nil {
		return nil, err
	}

	options := make(map[string]json.RawMessage)
	if raw := fields["options"]; raw != nil && string(raw) != "null" {
		if err := json.Unmarshal(raw, &options); err != nil {
			return nil, err
		}
	}

	delete(options, "callback_url")
	options["external_task_id"] = gjson.MustEncode(externalTaskId)

	fields["options"] = gjson.MustEncode(options)

	return json.Marshal(fields)
}

// 用于落库的请求数据, 内联的 Base64 素材只保留开头用于辨认
func trimContents(body []byte) map[string]any {

	data := util.ConvToMap(body)

	contents, _ := data["contents"].([]any)
	for _, item := range contents {
		if content, ok := item.(map[string]any); ok {
			if value, _ := content["url"].(string); len(value) > 1024 && !common.IsHttpUrl(value) {
				content["url"] = value[:64] + "...(omitted)"
			}
		}
	}

	return data
}

// 自定义任务号在同一密钥下必须唯一, 不同密钥之间互不影响. 返回的函数用于提交结束后解锁
func lockExternalTaskId(ctx context.Context, externalTaskId string) (unlock func(), err error) {

	var (
		creator   = service.Session().GetSecretKey(ctx)
		duplicate = invalidParam("options.external_task_id '" + externalTaskId + "' already exists.")
		lockKey   = "kling:external_task_id:" + creator + ":" + externalTaskId
		ttl       = externalIdLockTTL
	)

	locked, err := redis.Set(ctx, lockKey, 1, gredis.SetOption{TTLOption: gredis.TTLOption{EX: &ttl}, NX: true})
	if err != nil {
		return nil, err
	}

	if !locked.Bool() {
		return nil, duplicate
	}

	unlock = func() {
		if _, err := redis.Del(gctx.NeverDone(ctx), lockKey); err != nil {
			logger.Error(ctx, err)
		}
	}

	count, err := dao.TaskVideo.CountDocuments(ctx, bson.M{
		"creator":          creator,
		"external_task_id": externalTaskId,
		"provider_code":    sconsts.PROVIDER_KLING,
		"status":           bson.M{"$ne": "deleted"},
	})
	if err != nil {
		unlock()
		return nil, err
	}

	if count > 0 {
		unlock()
		return nil, duplicate
	}

	return unlock, nil
}

// 提交结果不明时向上游确认任务是否已创建. 查不到不代表没有创建, 仍按结果不明处理
func confirmTask(ctx context.Context, adapter sdk.AdapterOfficialGroup, externalTaskId string) []byte {

	finder, ok := adapter.(interface {
		FindVideoTask(ctx context.Context, externalTaskId string) ([]byte, error)
	})
	if !ok {
		return nil
	}

	for i := 0; i < 2; i++ {

		if i > 0 {
			time.Sleep(2 * time.Second)
		}

		data, err := finder.FindVideoTask(ctx, externalTaskId)
		if err != nil {
			logger.Error(ctx, err)
			continue
		}

		if len(data) > 0 {
			return data
		}
	}

	return nil
}

func splitIds(value string) []string {

	ids := make([]string, 0)
	for _, id := range strings.Split(value, ",") {
		if id = strings.TrimSpace(id); id != "" {
			ids = append(ids, id)
		}
	}

	return ids
}

type listCursor struct {
	CreatedAt int64  `json:"c"`
	Id        string `json:"i"`
	Start     int64  `json:"s"`
}

func encodeCursor(cursor *listCursor) string {
	return base64.RawURLEncoding.EncodeToString(gjson.MustEncode(cursor))
}

func decodeCursor(value string) *listCursor {

	data, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return nil
	}

	cursor := new(listCursor)
	if err = json.Unmarshal(data, cursor); err != nil || cursor.Id == "" || cursor.CreatedAt <= 0 {
		return nil
	}

	return cursor
}

type listQuery struct {
	Filter bson.M
	Limit  int
	Start  int64
}

// 列表查询条件: 不传时间时为最近30天; 传了 cursor 时忽略时间范围
func parseListRequest(body []byte, creator string, now time.Time) (*listQuery, error) {

	params := struct {
		StartTime any    `json:"start_time"`
		EndTime   any    `json:"end_time"`
		Cursor    string `json:"cursor"`
		Limit     any    `json:"limit"`
		Filters   []struct {
			Key    string   `json:"key"`
			Values []string `json:"values"`
		} `json:"filters"`
	}{}

	if len(strings.TrimSpace(string(body))) > 0 {
		decoder := json.NewDecoder(strings.NewReader(string(body)))
		decoder.UseNumber()
		if err := decoder.Decode(&params); err != nil {
			return nil, invalidParam("The request body is not valid.")
		}
	}

	query := &listQuery{Limit: defaultListLimit}

	if params.Limit != nil {
		limit, err := strconv.Atoi(gconv.String(params.Limit))
		if err != nil || limit < 1 || limit > maxListLimit {
			return nil, invalidParam("limit must be between 1 and " + strconv.Itoa(maxListLimit) + ".")
		}
		query.Limit = limit
	}

	conditions := bson.A{bson.M{"status": bson.M{"$ne": "deleted"}}}

	if params.Cursor != "" {

		cursor := decodeCursor(params.Cursor)
		if cursor == nil {
			return nil, invalidParam("cursor is invalid.")
		}

		query.Start = cursor.Start
		conditions = append(conditions,
			bson.M{"created_at": bson.M{"$gte": cursor.Start}},
			bson.M{"$or": bson.A{
				bson.M{"created_at": bson.M{"$lt": cursor.CreatedAt}},
				bson.M{"created_at": cursor.CreatedAt, "_id": bson.M{"$lt": cursor.Id}},
			}},
		)

	} else {

		end, err := parseMilli(params.EndTime, now.UnixMilli())
		if err != nil {
			return nil, invalidParam("end_time must be a timestamp in milliseconds.")
		}

		start, err := parseMilli(params.StartTime, end-fileRetention.Milliseconds())
		if err != nil {
			return nil, invalidParam("start_time must be a timestamp in milliseconds.")
		}

		if start > end {
			return nil, invalidParam("start_time must not be later than end_time.")
		}

		query.Start = start
		conditions = append(conditions, bson.M{"created_at": bson.M{"$gte": start, "$lte": end}})
	}

	for _, filter := range params.Filters {
		switch filter.Key {
		case "status":

			statuses := bson.A{}
			for _, value := range filter.Values {
				condition := statusCondition(value)
				if condition == nil {
					return nil, invalidParam("The status '" + value + "' is invalid.")
				}
				statuses = append(statuses, condition)
			}

			if len(statuses) > 0 {
				conditions = append(conditions, bson.M{"$or": statuses})
			}

		case "product_type":

			isVideo := len(filter.Values) == 0
			for _, value := range filter.Values {
				switch value {
				case "video":
					isVideo = true
				case "image", "try_on":
				default:
					return nil, invalidParam("The product_type '" + value + "' is invalid.")
				}
			}

			// 目前只有视频任务
			if !isVideo {
				conditions = append(conditions, bson.M{"status": bson.M{"$in": bson.A{}}})
			}

		default:
			return nil, invalidParam("The filter key '" + filter.Key + "' is invalid.")
		}
	}

	query.Filter = bson.M{
		"creator":       creator,
		"provider_code": sconsts.PROVIDER_KLING,
		"$and":          conditions,
	}

	return query, nil
}

func parseMilli(value any, defaultValue int64) (int64, error) {

	if text := gconv.String(value); text != "" {
		return strconv.ParseInt(text, 10, 64)
	}

	return defaultValue, nil
}

// 官方状态对应的查询条件. 旧版后台会把转存到期的已完成任务改为 expired, 用完成时间区分
func statusCondition(status string) bson.M {

	isCompleted := bson.M{"completed_at": bson.M{"$gt": 0}}

	switch status {
	case "submitted":
		return bson.M{"status": "queued"}
	case "processing":
		return bson.M{"status": "in_progress"}
	case "succeeded":
		return bson.M{"$or": bson.A{bson.M{"status": "completed"}, bson.M{"$and": bson.A{bson.M{"status": "expired"}, isCompleted}}}}
	case "failed":
		return bson.M{"$or": bson.A{bson.M{"status": bson.M{"$in": bson.A{"failed", "cancelled"}}}, bson.M{"status": "expired", "$nor": bson.A{isCompleted}}}}
	default:
		return nil
	}
}

// 没有转存的文件使用上游地址, 上游地址可能提前失效, 按官方说明重新查询任务取得新地址.
// 失败时继续使用已保存的地址, 不影响查询
func refreshFiles(ctx context.Context, tasks []*entity.TaskVideo, now time.Time) {

	type channel struct{ key, baseUrl string }
	groups := make(map[channel][]*entity.TaskVideo)

	for _, task := range tasks {
		if isRefreshNeeded(task, now) {
			c := channel{key: task.Key, baseUrl: task.ModelAgent.BaseUrl}
			groups[c] = append(groups[c], task)
		}
	}

	for _, group := range groups {
		for len(group) > 0 {
			size := min(len(group), refreshBatch)
			if err := refreshTasks(ctx, group[:size], now); err != nil {
				logger.Errorf(ctx, "sKling refreshTasks error: %v", err)
			}
			group = group[size:]
		}
	}
}

func isRefreshNeeded(task *entity.TaskVideo, now time.Time) bool {

	if taskStatus(task) != "completed" || task.FilePath != "" || task.CompletedAt == 0 || task.JobId == "" || task.Key == "" || task.ModelAgent == nil {
		return false
	}

	completedAt := time.Unix(task.CompletedAt, 0)

	return now.Sub(completedAt) < fileRetention && now.Sub(completedAt) > refreshInterval && now.Sub(time.UnixMilli(task.RefreshedAt)) > refreshInterval
}

func refreshTasks(ctx context.Context, tasks []*entity.TaskVideo, now time.Time) error {

	jobIds := make([]string, 0, len(tasks))
	for _, task := range tasks {
		jobIds = append(jobIds, task.JobId)
	}

	adapter, err := common.NewVideoTaskAdapter(ctx, tasks[0])
	if err != nil {
		return err
	}

	data, _, err := adapter.VideoRetrieveOfficial(ctx, strings.Join(jobIds, ","))
	if err != nil {
		return err
	}

	res := make(map[string]any)
	if err = json.Unmarshal(data, &res); err != nil {
		return err
	}

	items := make(map[string]map[string]any)
	list, _ := res["data"].([]any)
	for _, value := range list {
		if item, ok := value.(map[string]any); ok {
			items[gconv.String(item["id"])] = item
		}
	}

	for _, task := range tasks {

		item := items[task.JobId]
		videoUrl := gjson.New(item).Get("outputs.0.url").String()
		if videoUrl == "" {
			continue
		}

		responseData := map[string]any{"code": res["code"], "message": res["message"], "request_id": res["request_id"], "data": []any{item}}

		update := bson.M{"response_data": responseData, "refreshed_at": now.UnixMilli()}

		// 转存过期后已清空的地址保持为空
		if task.VideoUrl != "" {
			update["video_url"] = videoUrl
			task.VideoUrl = videoUrl
		}

		if err = dao.TaskVideo.UpdateById(ctx, task.Id, update); err != nil {
			return err
		}

		task.ResponseData = responseData
	}

	return nil
}

// 组装官方格式的任务对象
func convTask(ctx context.Context, task *entity.TaskVideo) map[string]any {

	message := ""
	if task.Error != nil {
		_, message = errors.ShieldError(ctx, task.Error.Code, task.Error.Message)
	}

	upstream := common.VideoUpstreamResponse(task)

	urls := make(map[string]string)
	for _, file := range task.ExtraFiles {
		urls[file.SourceUrl] = file.Url
	}

	if task.FilePath != "" {
		if sourceUrl := gjson.New(upstream).Get("data.0.outputs.0.url").String(); sourceUrl != "" {
			urls[sourceUrl] = task.VideoUrl
		}
	}

	return kling.ConvTask(&kling.Task{
		Id:         task.VideoId,
		ExternalId: task.ExternalTaskId,
		Status:     taskStatus(task),
		Message:    message,
		CreatedAt:  task.CreatedAt,
		UpdatedAt:  task.UpdatedAt,
		Upstream:   upstream,
		Urls:       urls,
		ConvUrl:    common.ResolveVideoUrl,
	})
}

// 旧版后台会把转存到期的已完成任务改为 expired, 用完成时间区分
func taskStatus(task *entity.TaskVideo) string {

	if task.Status == "expired" && task.CompletedAt > 0 {
		return "completed"
	}

	return task.Status
}
