package audio

import (
	"context"
	"slices"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/os/gctx"
	"github.com/gogf/gf/v2/os/grpool"
	"github.com/gogf/gf/v2/os/gtime"
	"github.com/gogf/gf/v2/text/gstr"
	sconsts "github.com/iimeta/fastapi-sdk/v2/consts"
	smodel "github.com/iimeta/fastapi-sdk/v2/model"
	v1 "github.com/iimeta/fastapi/v2/api/audio/v1"
	"github.com/iimeta/fastapi/v2/internal/consts"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	"github.com/iimeta/fastapi/v2/internal/model"
	mcommon "github.com/iimeta/fastapi/v2/internal/model/common"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/jsonx"
	"github.com/iimeta/fastapi/v2/utility/logger"
	"github.com/iimeta/fastapi/v2/utility/util"
)

type sAudio struct{}

func init() {
	service.RegisterAudio(New())
}

func New() service.IAudio {
	return &sAudio{}
}

// Speech
func (s *sAudio) Speech(ctx context.Context, data []byte, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (response smodel.SpeechResponse, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sAudio Speech time: %d", gtime.TimestampMilli()-now)
	}()

	params, err := common.NewConverter(ctx, sconsts.PROVIDER_OPENAI).ConvAudioSpeechRequest(ctx, data)
	if err != nil {
		logger.Errorf(ctx, "sAudio Speech ConvAudioSpeechRequest error: %v", err)
		return response, err
	}

	var (
		mak = &common.MAK{
			Model:              params.Model,
			Endpoint:           consts.ENDPOINT_AUDIO_SPEECH,
			FallbackModelAgent: fallbackModelAgent,
			FallbackModel:      fallbackModel,
		}
		retryInfo   *mcommon.Retry
		attempt     *common.AttemptLog
		audioUsage  *mcommon.AudioUsage
		isResponded bool
	)

	voice := bindElevenLabsVoice(ctx, mak, params.Voice)

	defer func() {

		if mak.ReqModel != nil && mak.RealModel != nil {
			if err := grpool.Add(gctx.NeverDone(ctx), func(ctx context.Context) {

				after := &mcommon.AfterHandler{
					AudioInput: params.Input,
					AudioUsage: audioUsage,
					Action:     consts.ACTION_SPEECH,
					Error:      err,
					RetryInfo:  retryInfo,
					TotalTime:  response.TotalTime,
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
		return response, err
	}

	request := params

	if !gstr.Contains(mak.RealModel.Model, "*") {
		request.Model = mak.RealModel.Model
	}

	if mak.ModelAgent != nil && mak.ModelAgent.IsEnableModelReplace {
		for i, replaceModel := range mak.ModelAgent.ReplaceModels {
			if replaceModel == request.Model {
				logger.Infof(ctx, "sAudio Speech request.Model: %s replaced %s", request.Model, mak.ModelAgent.TargetModels[i])
				request.Model = mak.ModelAgent.TargetModels[i]

				// 转发时 RealModel 指向缓存中的模型, 复制后再改
				realModel := *mak.RealModel
				realModel.Model = request.Model
				mak.RealModel = &realModel

				break
			}
		}
	}

	// 适配器收到的是原始请求体, 模型名必须写回请求体才会生效; data 保持不变, 供重试时重新替换
	requestData := data
	if request.Model != params.Model {
		if requestData, err = jsonx.SetField(data, "model", request.Model); err != nil {
			logger.Error(ctx, err)
			return response, err
		}
	}

	if common.IsElevenLabsProvider(ctx, mak.Provider) {
		// 边收边发, 上游成功响应后不再重试
		if response, audioUsage, isResponded, err = elevenLabsSpeech(ctx, mak, requestData, params.Input, voice); isResponded {
			return response, err
		}
	} else {
		response, err = common.NewAdapter(ctx, mak, false).AudioSpeech(ctx, requestData)
	}

	if err != nil {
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

								attempt = common.CaptureAttempt(ctx, now, response.TotalTime)
								return s.Speech(g.RequestFromCtx(ctx).GetCtx(), data, fallbackModelAgent, fallbackModel)
							}
						}

						if mak.RealModel.FallbackConfig.Model != "" && fallbackModel == nil {
							if fallbackModel, _ = service.Model().GetFallbackModel(ctx, mak.RealModel); fallbackModel != nil {
								retryInfo = &mcommon.Retry{
									IsRetry:    true,
									RetryCount: len(retry),
									ErrMsg:     err.Error(),
								}

								attempt = common.CaptureAttempt(ctx, now, response.TotalTime)
								return s.Speech(g.RequestFromCtx(ctx).GetCtx(), data, nil, fallbackModel)
							}
						}
					}

					return response, err
				}
			}

			retryInfo = &mcommon.Retry{
				IsRetry:    true,
				RetryCount: len(retry),
				ErrMsg:     err.Error(),
			}

			attempt = common.CaptureAttempt(ctx, now, response.TotalTime)
			return s.Speech(g.RequestFromCtx(ctx).GetCtx(), data, fallbackModelAgent, fallbackModel, append(retry, 1)...)
		}

		return response, err
	}

	return response, nil
}

// Transcriptions
func (s *sAudio) Transcriptions(ctx context.Context, params *v1.TranscriptionsReq, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (response smodel.AudioResponse, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sAudio Transcriptions time: %d", gtime.TimestampMilli()-now)
	}()

	var (
		mak = &common.MAK{
			Model:              params.Model,
			Endpoint:           consts.ENDPOINT_AUDIO_TRANSCRIPTIONS,
			FallbackModelAgent: fallbackModelAgent,
			FallbackModel:      fallbackModel,
		}
		retryInfo  *mcommon.Retry
		attempt    *common.AttemptLog
		audioUsage *mcommon.AudioUsage
	)

	defer func() {

		if mak.ReqModel != nil && mak.RealModel != nil {
			if err := grpool.Add(gctx.NeverDone(ctx), func(ctx context.Context) {

				afterHandler := &mcommon.AfterHandler{
					AudioText:  response.Text,
					AudioUsage: audioUsage,
					Action:     consts.ACTION_TRANSCRIPTIONS,
					Error:      err,
					RetryInfo:  retryInfo,
					TotalTime:  response.TotalTime,
				}

				// 计费时长优先采用上游返回的时长, 上游未返回时才采用本地从文件解析的时长
				if response.Duration != 0 {
					afterHandler.AudioMinute = util.Round(response.Duration/60, 2)
				} else if response.Usage.Type == "duration" && response.Usage.Seconds > 0 {
					afterHandler.AudioMinute = util.Round(float64(response.Usage.Seconds)/60, 2)
				} else {
					afterHandler.AudioMinute = util.Round(params.Duration/60, 2)
				}

				common.FinishAttempt(ctx, now, attempt, afterHandler)
				common.AfterHandler(ctx, mak, afterHandler)

			}); err != nil {
				logger.Error(ctx, err)
			}
		}
	}()

	if err = mak.InitMAK(ctx); err != nil {
		logger.Error(ctx, err)
		return response, err
	}

	request := *params

	if !gstr.Contains(mak.RealModel.Model, "*") {
		request.Model = mak.RealModel.Model
	}

	if mak.ModelAgent != nil && mak.ModelAgent.IsEnableModelReplace {
		for i, replaceModel := range mak.ModelAgent.ReplaceModels {
			if replaceModel == request.Model {
				logger.Infof(ctx, "sAudio Transcriptions request.Model: %s replaced %s", request.Model, mak.ModelAgent.TargetModels[i])
				request.Model = mak.ModelAgent.TargetModels[i]

				// 转发时 RealModel 指向缓存中的模型, 复制后再改
				realModel := *mak.RealModel
				realModel.Model = request.Model
				mak.RealModel = &realModel

				break
			}
		}
	}

	if common.IsElevenLabsProvider(ctx, mak.Provider) {
		response, audioUsage, err = elevenLabsTranscriptions(ctx, mak, request.AudioRequest)
	} else if params.Duration == 0 && params.ResponseFormat != "verbose_json" {
		err = errors.ERR_UNSUPPORTED_FILE_FORMAT
		logger.Error(ctx, err)
		return response, err
	} else {
		response, err = common.NewAdapter(ctx, mak, false).AudioTranscriptions(ctx, request.AudioRequest)
	}

	if err != nil {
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

		if isRetry {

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

								attempt = common.CaptureAttempt(ctx, now, response.TotalTime)
								return s.Transcriptions(g.RequestFromCtx(ctx).GetCtx(), params, fallbackModelAgent, fallbackModel)
							}
						}

						if mak.RealModel.FallbackConfig.Model != "" && fallbackModel == nil {
							if fallbackModel, _ = service.Model().GetFallbackModel(ctx, mak.RealModel); fallbackModel != nil {
								retryInfo = &mcommon.Retry{
									IsRetry:    true,
									RetryCount: len(retry),
									ErrMsg:     err.Error(),
								}

								attempt = common.CaptureAttempt(ctx, now, response.TotalTime)
								return s.Transcriptions(g.RequestFromCtx(ctx).GetCtx(), params, nil, fallbackModel)
							}
						}
					}

					return response, err
				}
			}

			retryInfo = &mcommon.Retry{
				IsRetry:    true,
				RetryCount: len(retry),
				ErrMsg:     err.Error(),
			}

			attempt = common.CaptureAttempt(ctx, now, response.TotalTime)
			return s.Transcriptions(g.RequestFromCtx(ctx).GetCtx(), params, fallbackModelAgent, fallbackModel, append(retry, 1)...)
		}

		return response, err
	}

	return response, nil
}
