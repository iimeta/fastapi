package elevenlabs

import (
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"slices"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/os/gctx"
	"github.com/gogf/gf/v2/os/grpool"
	"github.com/gogf/gf/v2/os/gtime"
	"github.com/gogf/gf/v2/text/gstr"
	"github.com/iimeta/fastapi-sdk/v2/elevenlabs"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	"github.com/iimeta/fastapi/v2/internal/model"
	mcommon "github.com/iimeta/fastapi/v2/internal/model/common"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/cache"
	"github.com/iimeta/fastapi/v2/utility/jsonx"
	"github.com/iimeta/fastapi/v2/utility/logger"
)

type sElevenLabs struct {
	modelsCache *cache.Cache // 上游模型列表缓存
}

func init() {
	service.RegisterElevenLabs(New())
}

func New() service.IElevenLabs {
	return &sElevenLabs{
		modelsCache: cache.New(),
	}
}

// 官方原生请求, 响应直接写给客户端
func (s *sElevenLabs) Native(ctx context.Context, params *model.ElevenLabsReq, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sElevenLabs Native time: %d", gtime.TimestampMilli()-now)
	}()

	var (
		mak = &common.MAK{
			Model:              params.Model,
			Endpoint:           params.Endpoint,
			FallbackModelAgent: fallbackModelAgent,
			FallbackModel:      fallbackModel,
		}
		usage     = params.Usage
		text      string
		totalTime int64
		retryInfo *mcommon.Retry
		attempt   *common.AttemptLog
	)

	mak.BindElevenLabs(ctx, params.Binding, true)

	defer func() {

		if mak.ReqModel != nil && mak.RealModel != nil {
			if err := grpool.Add(gctx.NeverDone(ctx), func(ctx context.Context) {

				after := &mcommon.AfterHandler{
					AudioUsage: &usage,
					Action:     params.Action,
					Error:      err,
					RetryInfo:  retryInfo,
					TotalTime:  totalTime,
				}

				if !params.IsNoLog {
					after.AudioInput, after.AudioText = params.Input, text
				}

				common.FinishAttempt(ctx, now, attempt, after)
				common.AfterHandler(ctx, mak, after)

			}); err != nil {
				logger.Error(ctx, err)
			}
		}
	}()

	if err = mak.InitMAK(ctx); err != nil {
		logger.Error(ctx, err)
		return err
	}

	if err = common.CheckAudioPricing(ctx, mak, usage.Unit); err != nil {
		return err
	}

	adapter, ok := common.NewAdapter(ctx, mak, true).(*elevenlabs.ElevenLabs)
	if !ok {
		logger.Error(ctx, errors.ERR_UNSUPPORTED_ENDPOINT)
		return errors.ERR_UNSUPPORTED_ENDPOINT
	}

	request, err := newRequest(ctx, mak, params)
	if err != nil {
		logger.Error(ctx, err)
		return err
	}

	start := gtime.TimestampMilli()

	response, err := adapter.Do(ctx, request)
	if err != nil {

		totalTime = gtime.TimestampMilli() - start
		err = common.PinError(mak, err)
		logger.Error(ctx, err)

		// 记录错误次数和禁用
		common.RecordError(ctx, mak, err)

		isRetry, isDisabled := common.IsNeedRetry(err)

		if isDisabled {
			// 闭包异步执行, 先取出错误信息: 外层 err 之后可能被重试结果覆盖
			disabledErrMsg := err.Error()
			if err := grpool.AddWithRecover(gctx.NeverDone(ctx), func(ctx context.Context) {

				service.ModelAgent().DisabledKey(ctx, mak.Key, disabledErrMsg)

			}, nil); err != nil {
				logger.Error(ctx, err)
			}
		}

		if isRetry && !mak.IsPinned {

			if common.IsMaxRetry(mak.AgentTotal, len(retry)) {

				if service.Session().GetModelAgentBillingMethod(ctx) == 2 && slices.Contains(mak.RealModel.Pricing.BillingMethods, 1) {
					service.Session().SaveModelAgentBillingMethod(ctx, 1)
					retry = []int{}
				} else {

					if mak.RealModel.IsEnableFallback {

						if mak.RealModel.FallbackConfig.ModelAgent != "" && mak.RealModel.FallbackConfig.ModelAgent != mak.ModelAgent.Id && fallbackModelAgent == nil {
							if fallbackModelAgent, _ = service.ModelAgent().GetFallback(ctx, mak.RealModel); fallbackModelAgent != nil {
								retryInfo = &mcommon.Retry{
									IsRetry:    true,
									RetryCount: len(retry),
									ErrMsg:     err.Error(),
								}

								attempt = common.CaptureAttempt(ctx, now, totalTime)
								return s.Native(g.RequestFromCtx(ctx).GetCtx(), params, fallbackModelAgent, fallbackModel)
							}
						}

						if mak.RealModel.FallbackConfig.Model != "" && fallbackModel == nil {
							if fallbackModel, _ = service.Model().GetFallbackModel(ctx, mak.RealModel); fallbackModel != nil {
								retryInfo = &mcommon.Retry{
									IsRetry:    true,
									RetryCount: len(retry),
									ErrMsg:     err.Error(),
								}

								attempt = common.CaptureAttempt(ctx, now, totalTime)
								return s.Native(g.RequestFromCtx(ctx).GetCtx(), params, nil, fallbackModel)
							}
						}
					}

					return err
				}
			}

			retryInfo = &mcommon.Retry{
				IsRetry:    true,
				RetryCount: len(retry),
				ErrMsg:     err.Error(),
			}

			attempt = common.CaptureAttempt(ctx, now, totalTime)
			return s.Native(g.RequestFromCtx(ctx).GetCtx(), params, fallbackModelAgent, fallbackModel, append(retry, 1)...)
		}

		return err
	}

	// 上游已成功响应, 之后的任何错误都不再重试
	defer func() {
		totalTime = gtime.TimestampMilli() - start
	}()

	common.SaveElevenLabsRequest(ctx, mak, response.Header.Get("Request-Id"))
	common.WriteElevenLabsHeaders(ctx, response.Header)

	usage.CharacterCost = elevenlabs.CharacterCost(response.Header)

	if params.Action == mcommon.ACTION_ELEVENLABS_TRANSCRIPTION {
		text, err = writeTranscription(ctx, response, &usage)
		return err
	}

	size, err := common.CopyAudioStream(ctx, response.Body, response.ContentLength, &usage)

	if params.Endpoint == mcommon.ENDPOINT_ELEVENLABS_SOUND_EFFECTS || params.Endpoint == mcommon.ENDPOINT_ELEVENLABS_VOICE_CHANGER {
		setOutputSeconds(&usage, size, err == nil)
	}

	return err
}

// 组装上游请求, 只在模型名与请求不同时改写 model_id, 其余内容原样转发
func newRequest(ctx context.Context, mak *common.MAK, params *model.ElevenLabsReq) (*elevenlabs.Request, error) {

	realModel := params.Model

	if !gstr.Contains(mak.RealModel.Model, "*") {
		realModel = mak.RealModel.Model
	}

	if mak.ModelAgent.IsEnableModelReplace {
		for i, replaceModel := range mak.ModelAgent.ReplaceModels {
			if replaceModel == realModel {

				logger.Infof(ctx, "sElevenLabs Native model: %s replaced %s", realModel, mak.ModelAgent.TargetModels[i])
				realModel = mak.ModelAgent.TargetModels[i]

				// 转发时 RealModel 指向缓存中的模型, 复制后再改
				replaced := *mak.RealModel
				replaced.Model = realModel
				mak.RealModel = &replaced

				break
			}
		}
	}

	request := &elevenlabs.Request{
		Method:      http.MethodPost,
		Path:        params.Path,
		RawQuery:    params.RawQuery,
		ContentType: params.ContentType,
		Body:        params.Body,
		Form:        params.Form,
	}

	if params.IsModelSet && realModel == params.Model {
		return request, nil
	}

	if params.Form != nil {

		values := make(map[string][]string, len(params.Form.Value)+1)
		for name, value := range params.Form.Value {
			values[name] = value
		}

		values["model_id"] = []string{realModel}
		request.Form = &multipart.Form{Value: values, File: params.Form.File}

		return request, nil
	}

	body, err := jsonx.SetField(params.Body, "model_id", realModel)
	if err != nil {
		return nil, err
	}

	request.Body = body

	return request, nil
}

// 转写结果需要解析出计费时长, 读取完整后原样返回
func writeTranscription(ctx context.Context, response *http.Response, usage *mcommon.AudioUsage) (text string, err error) {

	defer response.Body.Close()

	data, err := io.ReadAll(response.Body)
	if err != nil {
		logger.Error(ctx, err)
		return "", err
	}

	transcription, err := elevenlabs.ParseTranscription(data)
	if err != nil {
		// 上游已成功处理, 按本地得出的时长计费, 响应仍原样返回
		logger.Errorf(ctx, "sElevenLabs writeTranscription ParseTranscription error: %v", err)
	}

	if transcription.Seconds > 0 {
		usage.Seconds, usage.Source = transcription.Seconds, mcommon.AUDIO_SOURCE_UPSTREAM
	} else if usage.Seconds <= 0 {
		usage.Seconds, usage.Source = transcription.WordSeconds, mcommon.AUDIO_SOURCE_ESTIMATED
	}

	// 未开启 use_multi_channel 时只计一个声道
	if usage.Channels > 0 {
		usage.Channels = max(transcription.Channels, 1)
	}

	g.RequestFromCtx(ctx).Response.WriteStatus(response.StatusCode, data)

	return transcription.Text, nil
}

const defaultSoundSeconds = 5 // 音效未指定时长且无法得出时, 按 5 秒估算

// 由输出音频的大小和码率得出时长, 只在请求本身无法确定时长时使用
func setOutputSeconds(usage *mcommon.AudioUsage, size int64, isComplete bool) {

	if usage.Source != mcommon.AUDIO_SOURCE_ESTIMATED {
		return
	}

	if seconds := elevenlabs.OutputSeconds(usage.OutputFormat, size); isComplete && seconds > 0 {
		usage.Seconds = seconds
	}
}
