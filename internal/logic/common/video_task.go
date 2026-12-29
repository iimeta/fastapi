package common

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/gtrace"
	"github.com/gogf/gf/v2/os/gctx"
	"github.com/gogf/gf/v2/os/grpool"
	"github.com/gogf/gf/v2/os/gtime"
	"github.com/gogf/gf/v2/text/gstr"
	"github.com/gogf/gf/v2/util/gconv"
	sdk "github.com/iimeta/fastapi-sdk/v2"
	serrors "github.com/iimeta/fastapi-sdk/v2/errors"
	"github.com/iimeta/fastapi-sdk/v2/options"
	"github.com/iimeta/fastapi/v2/internal/config"
	"github.com/iimeta/fastapi/v2/internal/consts"
	"github.com/iimeta/fastapi/v2/internal/dao"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/internal/model"
	mcommon "github.com/iimeta/fastapi/v2/internal/model/common"
	"github.com/iimeta/fastapi/v2/internal/model/entity"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/logger"
	"github.com/iimeta/fastapi/v2/utility/util"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// 厂商官方格式视频任务的公共流程: 当场提交给上游, 上游受理后落库再返回; 后台只负责查询、转存和结算.
// 接入新厂商时, 在各自的 logic 中组装 VideoSubmit 调用 SubmitVideoTask, 并在 video_native.go 登记错误格式即可

// VideoSubmit 一次官方格式的视频任务提交
type VideoSubmit struct {
	Provider string                                       // 厂商代码, 只会提交给该厂商的渠道
	Model    string                                       // 客户端请求的模型
	Body     []byte                                       // 客户端原始请求体, 除模型名外原样提交
	Header   map[string]string                            // 需要额外转发给上游的请求头
	After    mcommon.AfterHandler                         // 计费和日志参数
	Callback string                                       // 客户端的回调地址, 不提交给上游(上游回调带的是上游任务号和地址), 由后台通知
	Mask     map[string]string                            // 上游错误文案中需要替换的内容, 如把上游任务号换回网关任务号
	Pin      *entity.TaskVideo                            // 不为空时固定使用该任务的渠道和密钥(引用了该任务在上游的产物, 换渠道会失效)
	Response func(videoId string, upstream []byte) []byte // 组装返回给客户端的响应

	AllowUnpriced bool // 上游会返回实际费用的厂商, 没有匹配的价格档位时也能计费, 不拒绝提交

	Path          func(model string) string // 不为空时按上游模型名生成提交路径, 不使用渠道配置的路径
	IsModelInPath bool                      // 模型写在路径里的厂商, 请求体原样提交, 不写入模型名

	NewId func() string                                                             // 生成返回给客户端的任务号, 为空时使用默认格式
	Send  func(ctx context.Context, modelAgentId string, submit func() error) error // 包装向上游的提交, 用于限速; 返回 UpstreamLimitedError 表示没有发出请求

	// 提交结果不明时向上游确认任务是否已经创建, 返回与创建接口相同的响应, 没有确认到时返回空
	Confirm func(ctx context.Context, adapter sdk.AdapterOfficialGroup) []byte
}

// UpstreamLimitedError 渠道的上游调用次数已用完, 请求没有发给上游
type UpstreamLimitedError struct {
	Err error
}

func (e *UpstreamLimitedError) Error() string {
	return e.Err.Error()
}

func (e *UpstreamLimitedError) Unwrap() error {
	return e.Err
}

func IsUpstreamLimited(err error) bool {
	limited := &UpstreamLimitedError{}
	return errors.As(err, &limited)
}

// 引用了只存在于某个上游账号的内容, 不能换渠道或密钥
func (s *VideoSubmit) isPinned() bool {
	return s.Pin != nil
}

// SubmitUnknownError 提交结果不明(上游可能已经受理)或已经产生费用: 不能重新提交, 也不能换渠道或换分组
type SubmitUnknownError struct {
	Err error
}

func (e *SubmitUnknownError) Error() string {
	return e.Err.Error()
}

func (e *SubmitUnknownError) Unwrap() error {
	return e.Err
}

func IsSubmitUnknown(err error) bool {
	unknown := &SubmitUnknownError{}
	return errors.As(err, &unknown)
}

// SubmitVideoTask 提交官方格式的视频任务.
// 上游确定没有受理时才按重试配置换渠道, 超时、断线、5xx 等结果不明时直接返回错误
func SubmitVideoTask(ctx context.Context, submit *VideoSubmit, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (responseBytes []byte, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "SubmitVideoTask provider: %s, time: %d", submit.Provider, gtime.TimestampMilli()-now)
	}()

	var (
		mak = &MAK{
			Model:              submit.Model,
			Endpoint:           consts.ENDPOINT_VIDEO_GENERATIONS,
			FallbackModelAgent: fallbackModelAgent,
			FallbackModel:      fallbackModel,
		}
		after     = submit.After
		retryInfo *mcommon.Retry
		attempt   *AttemptLog
		totalTime int64
	)

	after.Action = consts.ACTION_CREATE
	after.IsAsync = true
	after.VideoFormat = consts.VIDEO_FORMAT_OFFICIAL

	// 提交给上游的请求体与客户端原始请求不同时, 由调用方传入原始请求用于落库
	if after.RequestData == nil {
		after.RequestData = util.ConvToMap(submit.Body)
	}

	defer func() {

		if mak.ReqModel == nil || mak.RealModel == nil {
			return
		}

		// 递归重试会覆盖 responseBytes 和 err, 中间状态只记录本次的错误.
		// 任务已落库说明上游已创建任务, 即使上游返回了错误也按创建成功记录, 由后台继续查询和结算
		if after.Error = err; after.IsTaskSaved {
			after.Error = nil
		}
		after.RetryInfo = retryInfo
		after.TotalTime = totalTime
		after.ResponseData = util.ConvToMap(responseBytes)

		if err := grpool.Add(gctx.NeverDone(ctx), func(ctx context.Context) {
			FinishAttempt(ctx, now, attempt, &after)
			AfterHandler(ctx, mak, &after)
		}); err != nil {
			logger.Error(ctx, err)
		}
	}()

	if err = mak.InitMAK(ctx); err != nil {
		logger.Error(ctx, err)
		return nil, err
	}

	if submit.Pin != nil {
		if err = pinVideoChannel(ctx, mak, submit.Pin); err != nil {
			logger.Error(ctx, err)
			return nil, err
		}
	}

	// 渠道用尽后会从头再选, 欠费等账号错误用同一密钥重试没有意义, 直接看下一个渠道或后备渠道
	if accountErr := accountErrors(ctx)[mak.RealKey]; accountErr != nil {

		err = accountErr

		nextRetry, nextAgent, nextModel, ok := nextVideoAttempt(ctx, mak, fallbackModelAgent, fallbackModel, retry)
		if !ok || submit.isPinned() {
			return nil, err
		}

		retryInfo = &mcommon.Retry{IsRetry: true, RetryCount: len(retry), ErrMsg: err.Error()}
		attempt = CaptureAttempt(ctx, now, totalTime)

		return SubmitVideoTask(g.RequestFromCtx(ctx).GetCtx(), submit, nextAgent, nextModel, nextRetry...)
	}

	if provider := GetProviderCode(ctx, mak.Provider); provider != submit.Provider {
		logger.Errorf(ctx, "SubmitVideoTask model: %s, channel provider: %s, want: %s", submit.Model, provider, submit.Provider)
		err = errors.ERR_UNSUPPORTED_ENDPOINT
		return nil, err
	}

	// 没有匹配的价格档位时不能提交, 否则上游收费而网关无法计费
	if !submit.AllowUnpriced && slices.Contains(mak.ReqModel.Pricing.BillingItems, "video_generation") {
		if spend := videoBilling(ctx, mak, &after); spend.VideoGeneration == nil || spend.VideoGeneration.IsUnpriced {
			err = errors.NewError(500, "model_price_not_configured", "The price of this model is not configured for the requested video.", "server_error", nil)
			logger.Error(ctx, err)
			return nil, err
		}
	}

	body := submit.Body

	if submit.Path != nil {
		mak.Path = submit.Path(resolveVideoModel(mak, submit.Model))
	}

	if !submit.IsModelInPath {
		if body, err = replaceVideoModel(mak, body); err != nil {
			logger.Error(ctx, err)
			err = errors.NewError(400, "invalid_request_error", "Invalid JSON body.", "invalid_request_error", nil)
			return nil, err
		}
	}

	// 客户端断开不能中断提交, 否则上游已受理的任务会失去跟踪
	var (
		adapter        = newVideoAdapter(ctx, mak, submit.Header)
		submitTime     = gtime.TimestampMilli()
		upstreamBytes  []byte
		responseHeader http.Header
		jobId          string
	)

	send := func() (err error) {
		upstreamBytes, responseHeader, err = adapter.VideoCreateOfficial(gctx.NeverDone(ctx), body)
		return err
	}

	if submit.Send != nil && mak.ModelAgent != nil {
		err = submit.Send(ctx, mak.ModelAgent.Id, send)
	} else {
		err = send()
	}

	totalTime = gtime.TimestampMilli() - submitTime

	if err != nil {
		logger.Error(ctx, err)
		jobId = sdk.ParseVideoErrorTaskId(submit.Provider, err)
	}

	if err != nil && jobId == "" && submit.Confirm != nil && !serrors.IsSubmitRejected(err) {
		if confirmed := submit.Confirm(gctx.NeverDone(ctx), adapter); len(confirmed) > 0 {
			logger.Errorf(ctx, "SubmitVideoTask model: %s, submit result unknown but the task is found in upstream: %s, error: %v", submit.Model, confirmed, err)
			upstreamBytes, err = confirmed, nil
		}
	}

	if err != nil && jobId == "" {

		maskUpstreamError(err, mak.RealModel.Model, submit.Model)
		for upstream, public := range submit.Mask {
			maskUpstreamError(err, upstream, public)
		}

		isRetry, isDisabled := true, false

		if IsUpstreamLimited(err) {
			// 没有发出请求, 不算渠道出错, 只是本次请求不再使用该渠道
			service.Session().RecordErrorModelAgent(ctx, mak.ModelAgent.Id)
		} else {
			// 记录错误次数和禁用
			service.Common().RecordError(ctx, mak.RealModel, mak.Key, mak.ModelAgent)
			isRetry, isDisabled = IsNeedRetry(err)
		}

		if isDisabled {
			// 闭包异步执行, 先取出密钥和错误信息: 外层 err 之后可能被重试结果覆盖
			disabledKey, disabledErrMsg := mak.Key, err.Error()
			if err := grpool.AddWithRecover(gctx.NeverDone(ctx), func(ctx context.Context) {
				service.ModelAgent().DisabledKey(ctx, disabledKey, disabledErrMsg)
			}, nil); err != nil {
				logger.Error(ctx, err)
			}
		}

		if !serrors.IsSubmitRejected(err) {
			logger.Errorf(ctx, "SubmitVideoTask model: %s, submit result unknown, will not resubmit, error: %v", submit.Model, err)
			err = &SubmitUnknownError{Err: err}
			return nil, err
		}

		if upstream := (&serrors.UpstreamError{}); errors.As(err, &upstream) && upstream.IsAccountError {
			accountErrors(ctx)[mak.RealKey] = err
		}

		// 上游拒绝了任务但已经产生费用(如 xAI 审核失败): 照常计费, 重新提交会再次产生费用
		if job, ok := sdk.VideoJobFromError(err); ok && job.Usage != nil && job.Usage.CostInUsdTicks > 0 {
			logger.Errorf(ctx, "SubmitVideoTask model: %s, rejected with cost, will not resubmit, error: %v", submit.Model, err)
			after.Usage, after.IsBillError = job.Usage, true
			err = &SubmitUnknownError{Err: err}
			return nil, err
		}

		if !isRetry || submit.isPinned() {
			return nil, err
		}

		nextRetry, nextAgent, nextModel, ok := nextVideoAttempt(ctx, mak, fallbackModelAgent, fallbackModel, retry)
		if !ok {
			return nil, err
		}

		retryInfo = &mcommon.Retry{
			IsRetry:    true,
			RetryCount: len(retry),
			ErrMsg:     err.Error(),
		}

		attempt = CaptureAttempt(ctx, now, totalTime)
		return SubmitVideoTask(g.RequestFromCtx(ctx).GetCtx(), submit, nextAgent, nextModel, nextRetry...)
	}

	// 上游返回错误但任务已经创建: 保存任务并继续跟踪, 把错误中的任务号换成网关任务号后原样返回
	createdErr := err

	if jobId == "" {
		jobId = sdk.ParseVideoTaskId(submit.Provider, upstreamBytes)
	}

	if jobId == "" {
		logger.Errorf(ctx, "SubmitVideoTask model: %s, missing task id in upstream response: %s", submit.Model, upstreamBytes)
		err = &SubmitUnknownError{Err: errors.NewError(502, "invalid_upstream_response", "The upstream response does not contain a task id.", "server_error", nil)}
		return nil, err
	}

	after.VideoId = "video_" + gtrace.GetTraceID(ctx)
	if submit.NewId != nil {
		after.VideoId = submit.NewId()
	}

	if err = saveVideoTask(ctx, mak, &after, submit.Callback, jobId, submitTime); err != nil {
		// 上游任务已经创建, 必须留下上游任务号便于人工处理, 不能重新提交
		logger.Errorf(ctx, "SubmitVideoTask save task failed, video_id: %s, upstream task id: %s, model_agent: %s, error: %v", after.VideoId, jobId, mak.ModelAgent.Id, err)
		err = &SubmitUnknownError{Err: err}
		return nil, err
	}

	if createdErr != nil {

		maskUpstreamError(createdErr, mak.RealModel.Model, submit.Model)
		maskUpstreamError(createdErr, jobId, after.VideoId)
		for upstream, public := range submit.Mask {
			maskUpstreamError(createdErr, upstream, public)
		}

		err = &SubmitUnknownError{Err: createdErr}
		return nil, err
	}

	WritePassthroughHeaders(ctx, mak.Passthrough, responseHeader)

	return submit.Response(after.VideoId, upstreamBytes), nil
}

const videoAccountErrorsKey = "video_account_errors"

// 本次请求中因渠道账号错误(欠费、密钥失效等)失败过的密钥, 切换分组后仍然有效
func accountErrors(ctx context.Context) map[string]error {

	r := g.RequestFromCtx(ctx)

	accountErrors, ok := r.GetCtxVar(videoAccountErrorsKey).Val().(map[string]error)
	if !ok {
		accountErrors = make(map[string]error)
		r.SetCtxVar(videoAccountErrorsKey, accountErrors)
	}

	return accountErrors
}

// 决定确定未受理的提交下一次使用的渠道: 先换渠道, 渠道用尽后切换计费方式, 再使用后备渠道和后备模型
func nextVideoAttempt(ctx context.Context, mak *MAK, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry []int) ([]int, *model.ModelAgent, *model.Model, bool) {

	if !IsMaxRetry(mak.AgentTotal, len(retry)) {
		return append(retry, 1), fallbackModelAgent, fallbackModel, true
	}

	if service.Session().GetModelAgentBillingMethod(ctx) == 2 && slices.Contains(mak.RealModel.Pricing.BillingMethods, 1) {
		service.Session().SaveModelAgentBillingMethod(ctx, 1)
		return []int{1}, fallbackModelAgent, fallbackModel, true
	}

	if !mak.RealModel.IsEnableFallback {
		return nil, nil, nil, false
	}

	if mak.RealModel.FallbackConfig.ModelAgent != "" && mak.RealModel.FallbackConfig.ModelAgent != mak.ModelAgent.Id && fallbackModelAgent == nil {
		if fallbackModelAgent, _ = service.ModelAgent().GetFallback(ctx, mak.RealModel); fallbackModelAgent != nil {
			return nil, fallbackModelAgent, fallbackModel, true
		}
	}

	if mak.RealModel.FallbackConfig.Model != "" && fallbackModel == nil {
		if fallbackModel, _ = service.Model().GetFallbackModel(ctx, mak.RealModel); fallbackModel != nil {
			return nil, nil, fallbackModel, true
		}
	}

	return nil, nil, nil, false
}

// 同步落库: 返回给客户端之前任务必须可查
func saveVideoTask(ctx context.Context, mak *MAK, after *mcommon.AfterHandler, callbackUrl, jobId string, submitTime int64) (err error) {

	after.Spend = videoBilling(ctx, mak, after)

	taskVideo := newTaskVideo(ctx, mak, after)
	taskVideo.JobId = jobId
	taskVideo.SubmittedAt = submitTime
	taskVideo.CallbackUrl = callbackUrl
	taskVideo.CallbackPending = callbackUrl != ""

	ctx = gctx.NeverDone(ctx)

	for i := 0; i < 3; i++ {

		if _, err = dao.TaskVideo.Insert(ctx, taskVideo); err == nil {
			after.IsTaskSaved = true
			return nil
		}

		logger.Error(ctx, err)

		// 内联的 Base64 素材可能超过单文档大小上限, 任务已提交不再需要素材原文
		taskVideo.RequestData, _ = trimInlineMedia(taskVideo.RequestData).(map[string]any)
		after.RequestData = taskVideo.RequestData

		time.Sleep(time.Duration(i*200) * time.Millisecond)
	}

	return err
}

const (
	maxInlineMediaSize  = 1024
	maxInlineStringSize = 256 * 1024 // 部分厂商的 Base64 不带 data: 前缀, 超过该长度的一律视为素材
)

// 去掉请求数据中内联的 Base64 素材, 只保留开头用于辨认
func trimInlineMedia(value any) any {

	switch v := value.(type) {
	case map[string]any:
		data := make(map[string]any, len(v))
		for key, item := range v {
			data[key] = trimInlineMedia(item)
		}
		return data
	case []any:
		list := make([]any, len(v))
		for i, item := range v {
			list[i] = trimInlineMedia(item)
		}
		return list
	case string:
		if len(v) > maxInlineStringSize || (len(v) > maxInlineMediaSize && strings.HasPrefix(v, "data:")) {
			return v[:64] + "...(omitted)"
		}
		return v
	default:
		return value
	}
}

// 按渠道的模型替换规则改写请求体中的模型名, 其余字段逐字节保留
func replaceVideoModel(mak *MAK, body []byte) ([]byte, error) {

	fields := make(map[string]json.RawMessage)
	if err := json.Unmarshal(body, &fields); err != nil {
		return nil, err
	}

	modelName := ""
	_ = json.Unmarshal(fields["model"], &modelName)

	modelName = resolveVideoModel(mak, modelName)

	// 不经过解析再编码, 否则重复字段会被合并, 上游本应拒绝的请求会变成合法请求
	if result, count, err := RewriteJsonStrings(body, func(depth int, key, value string) (string, bool) {
		return modelName, depth == 1 && key == "model"
	}); err == nil && count > 0 {
		return result, nil
	}

	value, err := json.Marshal(modelName)
	if err != nil {
		return nil, err
	}

	fields["model"] = value

	return json.Marshal(fields)
}

// 按渠道的模型替换规则取上游模型名
func resolveVideoModel(mak *MAK, modelName string) string {

	if !gstr.Contains(mak.RealModel.Model, "*") {
		modelName = mak.RealModel.Model
	}

	if mak.ModelAgent.IsEnableModelReplace {
		for i, replaceModel := range mak.ModelAgent.ReplaceModels {
			if replaceModel == modelName && i < len(mak.ModelAgent.TargetModels) {
				modelName = mak.ModelAgent.TargetModels[i]
				mak.RealModel.Model = modelName
				break
			}
		}
	}

	return modelName
}

// 上游错误文案中的模型名、任务号换回客户端请求的值, 不外露模型替换规则和上游任务号
func maskUpstreamError(err error, upstreamValue, requestValue string) {

	upstream := &serrors.UpstreamError{}
	if upstreamValue == "" || upstreamValue == requestValue || !errors.As(err, &upstream) {
		return
	}

	upstream.Body = bytes.ReplaceAll(upstream.Body, []byte(upstreamValue), []byte(requestValue))
}

// 固定使用原任务或素材所在的渠道和密钥
func pinVideoChannel(ctx context.Context, mak *MAK, task *entity.TaskVideo) error {

	channel, err := GetVideoTaskChannel(ctx, task)
	if err != nil {
		return err
	}

	return pinChannel(ctx, mak, task.ModelAgentId, channel.Key)
}

// 固定使用指定的渠道和密钥提交新任务. 渠道或密钥停用、渠道没有绑定请求的模型、分组不允许使用该渠道时都不能提交.
// 直接查询数据库, 缓存中的渠道和密钥可能已经失效
func pinChannel(ctx context.Context, mak *MAK, modelAgentId, key string) error {

	modelAgent, err := service.ModelAgent().GetById(ctx, modelAgentId)
	if err != nil {
		logger.Errorf(ctx, "pinChannel model agent: %s, error: %v", modelAgentId, err)
		return errors.ERR_NO_AVAILABLE_MODEL_AGENT
	}

	if modelAgent.Status != 1 || !slices.Contains(modelAgent.Models, mak.RealModel.Id) ||
		(mak.Group != nil && mak.Group.IsEnableModelAgent && !slices.Contains(mak.Group.ModelAgents, modelAgent.Id)) {
		logger.Errorf(ctx, "pinChannel model agent: %s is not available, status: %d, model: %s", modelAgent.Id, modelAgent.Status, mak.RealModel.Id)
		return errors.ERR_NO_AVAILABLE_MODEL_AGENT
	}

	keys, err := service.ModelAgent().GetKeys(ctx, modelAgent.Id)
	if err != nil {
		return err
	}

	index := slices.IndexFunc(keys, func(k *model.Key) bool {
		return k.Key == key && k.Status == 1
	})
	if index < 0 {
		logger.Errorf(ctx, "pinChannel model agent: %s, the key is not available", modelAgent.Id)
		return errors.ERR_NO_AVAILABLE_MODEL_AGENT_KEY
	}

	mak.ModelAgent = modelAgent
	mak.Provider = modelAgent.ProviderId
	mak.BaseUrl = modelAgent.BaseUrl
	mak.Path = modelAgent.Path
	mak.Key = keys[index]
	mak.RealKey = keys[index].Key

	return nil
}

func newVideoAdapter(ctx context.Context, mak *MAK, header map[string]string) sdk.AdapterOfficialGroup {

	passthroughHeader := getPassthroughHeaders(ctx, mak.Passthrough)

	return sdk.NewAdapterOfficial(ctx, &options.AdapterOptions{
		Provider:          GetProviderCode(ctx, mak.Provider),
		Model:             mak.RealModel.Model,
		Key:               mak.RealKey,
		BaseUrl:           mak.BaseUrl,
		Path:              mak.Path,
		Timeout:           config.Cfg.Base.ShortTimeout * time.Second,
		ProxyUrl:          config.Cfg.Http.ProxyUrl,
		Header:            header,
		PassthroughHeader: passthroughHeader,
	})
}

// VideoTaskChannel 任务提交时使用的渠道和密钥
type VideoTaskChannel struct {
	Provider string
	BaseUrl  string
	Path     string
	Key      string
}

// GetVideoTaskChannel 取任务提交时使用的渠道和密钥, 不受渠道后来停用、删除或改绑模型的影响
func GetVideoTaskChannel(ctx context.Context, task *entity.TaskVideo) (*VideoTaskChannel, error) {

	key, modelAgent, provider := task.Key, task.ModelAgent, task.ProviderCode

	// 旧任务没有保存密钥, 从创建日志中取
	if key == "" || modelAgent == nil {

		logVideo, err := dao.LogVideo.FindOne(ctx, bson.M{
			"trace_id": task.TraceId,
			"action":   bson.M{"$in": []string{consts.ACTION_CREATE, consts.ACTION_REMIX}},
			"status":   1,
		})
		if err != nil {
			return nil, err
		}

		key, modelAgent = logVideo.Key, logVideo.ModelAgent
	}

	if key == "" || modelAgent == nil {
		return nil, errors.ERR_NO_AVAILABLE_MODEL_AGENT_KEY
	}

	if provider == "" {
		provider = GetProviderCode(ctx, modelAgent.ProviderId)
	}

	return &VideoTaskChannel{
		Provider: provider,
		BaseUrl:  modelAgent.BaseUrl,
		Path:     modelAgent.Path,
		Key:      key,
	}, nil
}

// NewVideoTaskAdapter 用任务提交时的渠道和密钥创建适配器, 用于查询、取消已有任务
func NewVideoTaskAdapter(ctx context.Context, task *entity.TaskVideo) (sdk.AdapterOfficialGroup, error) {

	channel, err := GetVideoTaskChannel(ctx, task)
	if err != nil {
		return nil, err
	}

	return sdk.NewAdapterOfficial(ctx, &options.AdapterOptions{
		Provider: channel.Provider,
		Model:    task.Model,
		Key:      channel.Key,
		BaseUrl:  channel.BaseUrl,
		Path:     channel.Path,
		Timeout:  config.Cfg.Base.ShortTimeout * time.Second,
		ProxyUrl: config.Cfg.Http.ProxyUrl,
	}), nil
}

// FindVideoTask 按网关任务号查找当前用户密钥创建的任务, 已删除的任务视为不存在
func FindVideoTask(ctx context.Context, videoId string) (*entity.TaskVideo, error) {

	taskVideo, err := dao.TaskVideo.FindOne(ctx, bson.M{"video_id": videoId, "creator": service.Session().GetSecretKey(ctx)})
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, NewVideoTaskNotFound(videoId)
		}
		return nil, err
	}

	if taskVideo.Status == "deleted" {
		return nil, NewVideoTaskNotFound(videoId)
	}

	return taskVideo, nil
}

func NewVideoTaskNotFound(videoId string) error {
	return errors.NewError(http.StatusNotFound, consts.VIDEO_TASK_NOT_FOUND, "Video with id '"+videoId+"' not found.", "invalid_request_error", nil)
}

func IsVideoTaskNotFound(err error) bool {
	var e errors.IFastApiError
	return errors.As(err, &e) && gconv.String(e.ErrCode()) == consts.VIDEO_TASK_NOT_FOUND
}

// IsVideoTaskConflict 任务当前状态不允许取消(网关侧判定)
func IsVideoTaskConflict(err error) bool {
	var e errors.IFastApiError
	return errors.As(err, &e) && e.Status() == http.StatusConflict
}

// InitTaskMAK 查询、取消已有任务时初始化日志所需的信息.
// 不挑选渠道, 模型下线、渠道停用、密钥用尽都不影响旧任务的查询
func (mak *MAK) InitTaskMAK(ctx context.Context, task *entity.TaskVideo) {

	mak.Model = task.Model

	mak.User, _ = service.User().GetCache(ctx, service.Session().GetUserId(ctx))
	mak.App, _ = service.App().GetCache(ctx, service.Session().GetAppId(ctx))
	mak.AppKey, _ = service.AppKey().GetCache(ctx, service.Session().GetSecretKey(ctx))

	if mak.User != nil && mak.AppKey != nil {
		if reqModel, group, err := service.Group().PickGroupAndModel(ctx, mak.AppKey, task.Model, mak.User.Groups...); err == nil && reqModel != nil {
			mak.ReqModel, mak.Group = reqModel, group
		}
	}

	if mak.ReqModel == nil {
		mak.ReqModel = &model.Model{Name: task.Model, Model: task.Model, Type: 8}
	}

	realModel := *mak.ReqModel
	mak.RealModel = &realModel
	mak.Key = &model.Key{Key: task.Key}
	mak.RealKey = task.Key

	if task.ModelAgent != nil {
		mak.BaseUrl = task.ModelAgent.BaseUrl
		mak.Path = task.ModelAgent.Path
		mak.Provider = task.ModelAgent.ProviderId
		mak.ModelAgent = &model.ModelAgent{
			Id:         task.ModelAgentId,
			ProviderId: task.ModelAgent.ProviderId,
			Name:       task.ModelAgent.Name,
			BaseUrl:    task.ModelAgent.BaseUrl,
			Path:       task.ModelAgent.Path,
			Weight:     task.ModelAgent.Weight,
			Remark:     task.ModelAgent.Remark,
		}
	}
}

// LogVideoTask 记录查询、取消等针对已有任务的请求日志
func LogVideoTask(ctx context.Context, mak *MAK, now int64, after *mcommon.AfterHandler) {

	if mak.ReqModel == nil || mak.RealModel == nil {
		return
	}

	after.TotalTime = gtime.TimestampMilli() - now

	if err := grpool.Add(gctx.NeverDone(ctx), func(ctx context.Context) {
		FinishAttempt(ctx, now, nil, after)
		AfterHandler(ctx, mak, after)
	}); err != nil {
		logger.Error(ctx, err)
	}
}

// IsVideoTaskFinished 任务是否已到终态
func IsVideoTaskFinished(status string) bool {
	switch status {
	case "queued", "in_progress":
		return false
	default:
		return true
	}
}

// CancelVideoTask 取消未完成的任务: 用原渠道和密钥在上游取消, 上游确认后才改本地状态.
// 上游拒绝取消时原样返回错误, 任务继续由后台查询和结算
func CancelVideoTask(ctx context.Context, task *entity.TaskVideo) error {

	filter := bson.M{"_id": task.Id, "status": bson.M{"$in": []string{"queued", "in_progress"}}}

	if task.JobId == "" || task.JobId == "-" {

		// 还没有提交给上游, 且后台没有正在提交
		if task.Status != "queued" {
			return errors.NewError(http.StatusConflict, "video_task_submitting", "The task is being submitted, please try again later.", "invalid_request_error", nil)
		}

		filter["status"] = "queued"

		return finishCancel(ctx, filter)
	}

	adapter, err := NewVideoTaskAdapter(ctx, task)
	if err != nil {
		return err
	}

	ctx = gctx.NeverDone(ctx)

	// 本地状态可能落后于上游. 对已结束的任务, 部分厂商的取消接口含义是删除记录, 会导致结果丢失且无法结算
	data, _, err := adapter.VideoRetrieveOfficial(ctx, task.JobId)
	if err != nil {
		return err
	}

	job, err := adapter.ConvVideoJobResponse(ctx, data)
	if err != nil {
		return err
	}

	if IsVideoTaskFinished(job.Status) && job.Status != "cancelled" {
		return errors.NewError(http.StatusConflict, "video_task_finished", "The task has already finished and is being settled, it can no longer be cancelled.", "invalid_request_error", nil)
	}

	if job.Status != "cancelled" {
		if err = adapter.VideoDeleteOfficial(ctx, task.JobId); err != nil {
			return err
		}
	}

	return finishCancel(ctx, filter)
}

func finishCancel(ctx context.Context, filter bson.M) error {

	if _, err := dao.TaskVideo.FindOneAndUpdate(ctx, filter, bson.M{"status": "cancelled"}); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			// 后台可能刚好先一步查到了取消结果
			if task, e := dao.TaskVideo.FindById(ctx, filter["_id"]); e == nil && task.Status == "cancelled" {
				return nil
			}
			return errors.NewError(http.StatusConflict, "video_task_finished", "The task status has changed, please query it again.", "invalid_request_error", nil)
		}
		return err
	}

	return nil
}

// DeleteVideoTask 删除已结束任务的记录, 之后不可再查询; 保留文件路径, 由后台清理转存文件
func DeleteVideoTask(ctx context.Context, task *entity.TaskVideo) error {
	return dao.TaskVideo.UpdateById(ctx, task.Id, bson.M{"status": "deleted", "video_url": ""})
}
