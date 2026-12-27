package google

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"

	"github.com/gogf/gf/v2/encoding/gjson"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/os/gctx"
	"github.com/gogf/gf/v2/os/grpool"
	"github.com/gogf/gf/v2/os/gtime"
	"github.com/gogf/gf/v2/text/gstr"
	"github.com/gogf/gf/v2/util/gconv"
	sconsts "github.com/iimeta/fastapi-sdk/v2/consts"
	smodel "github.com/iimeta/fastapi-sdk/v2/model"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	"github.com/iimeta/fastapi/v2/internal/model"
	mcommon "github.com/iimeta/fastapi/v2/internal/model/common"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/logger"
	"github.com/iimeta/fastapi/v2/utility/sse"
	"github.com/iimeta/fastapi/v2/utility/util"
)

type sGoogle struct{}

func init() {
	service.RegisterGoogle(New())
}

func New() service.IGoogle {
	return &sGoogle{}
}

// Completions
func (s *sGoogle) Completions(ctx context.Context, request *ghttp.Request, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (response smodel.ChatCompletionResponse, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sGoogle Completions time: %d", gtime.TimestampMilli()-now)
	}()

	var (
		converter = common.NewConverter(ctx, sconsts.PROVIDER_GOOGLE)
		params    = convToChatCompletionRequest(request)
		mak       = &common.MAK{
			Model:              params.Model,
			Endpoint:           googleAction(request.URL.Path),
			Messages:           params.Messages,
			FallbackModelAgent: fallbackModelAgent,
			FallbackModel:      fallbackModel,
		}
		retryInfo       *mcommon.Retry
		attempt         *common.AttemptLog
		imageFilePaths  []string
		imageExpiresAt  int64
		storedImageData []smodel.ImageResponseData
	)

	defer func() {

		if mak.ReqModel != nil && mak.RealModel != nil {

			// 替换成调用的模型
			if mak.ReqModel.IsEnableForward {
				response.Model = mak.ReqModel.Model
			}

			if err := grpool.Add(gctx.NeverDone(ctx), func(ctx context.Context) {

				after := &mcommon.AfterHandler{
					ChatCompletionReq: params,
					ChatCompletionRes: response,
					Action:            googleAction(request.URL.Path),
					Usage:             response.Usage,
					Error:             err,
					RetryInfo:         retryInfo,
					ConnTime:          response.ConnTime,
					Duration:          response.Duration,
					TotalTime:         response.TotalTime,
				}

				if mak.ReqModel.Type == 2 {

					var convErr error

					if after.ImageGenerationRequest, convErr = converter.ConvImageGenerationsRequest(ctx, request.GetBody()); convErr != nil {
						logger.Error(ctx, convErr)
					}

					if after.ImageGenerationRequest.Model == "" {
						after.ImageGenerationRequest.Model = mak.ReqModel.Model
					}

					if after.ImageResponse, convErr = converter.ConvImageGenerationsResponse(ctx, response.ResponseBytes); convErr != nil {
						logger.Error(ctx, convErr)
					}

					// 日志优先用转储结果; 未转储时从响应提取 URL(上游已返回 url 的场景)
					if len(storedImageData) > 0 {
						after.ImageResponse.Data = storedImageData
					} else if logData := extractGoogleImageDataForLog(response.ResponseBytes); len(logData) > 0 {
						after.ImageResponse.Data = normalizeImageDataUrls(logData)
					} else {
						after.ImageResponse.Data = normalizeImageDataUrls(after.ImageResponse.Data)
					}
					after.ImageFilePaths = imageFilePaths
					after.ImageExpiresAt = imageExpiresAt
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

	//request := *params
	//
	//if !gstr.Contains(mak.RealModel.Model, "*") {
	//	request.Model = mak.RealModel.Model
	//}
	//
	//// 预设配置
	//if mak.RealModel.IsEnablePresetConfig {
	//
	//	// 替换预设提示词
	//	if mak.RealModel.PresetConfig.IsSupportSystemRole && mak.RealModel.PresetConfig.SystemRolePrompt != "" {
	//		if request.Messages[0].Role == consts.ROLE_SYSTEM {
	//			request.Messages = append([]smodel.ChatCompletionMessage{{
	//				Role:    consts.ROLE_SYSTEM,
	//				Content: mak.RealModel.PresetConfig.SystemRolePrompt,
	//			}}, request.Messages[1:]...)
	//		} else {
	//			request.Messages = append([]smodel.ChatCompletionMessage{{
	//				Role:    consts.ROLE_SYSTEM,
	//				Content: mak.RealModel.PresetConfig.SystemRolePrompt,
	//			}}, request.Messages...)
	//		}
	//	}
	//
	//	// 检查MaxTokens取值范围
	//	if request.MaxTokens != 0 {
	//		if mak.RealModel.PresetConfig.MinTokens != 0 && request.MaxTokens < mak.RealModel.PresetConfig.MinTokens {
	//			request.MaxTokens = mak.RealModel.PresetConfig.MinTokens
	//		} else if mak.RealModel.PresetConfig.MaxTokens != 0 && request.MaxTokens > mak.RealModel.PresetConfig.MaxTokens {
	//			request.MaxTokens = mak.RealModel.PresetConfig.MaxTokens
	//		}
	//	}
	//}

	body := request.GetBody()

	if mak.ModelAgent != nil && mak.ModelAgent.IsEnableModelReplace {
		for i, replaceModel := range mak.ModelAgent.ReplaceModels {
			if replaceModel == params.Model {
				logger.Infof(ctx, "sGoogle Completions params.Model: %s replaced %s", params.Model, mak.ModelAgent.TargetModels[i])

				params.Model = mak.ModelAgent.TargetModels[i]
				mak.RealModel.Model = params.Model

				data := make(map[string]any)
				if err = json.Unmarshal(body, &data); err != nil {
					logger.Error(ctx, err)
					return response, err
				}

				if _, ok := data["model"]; ok {
					data["model"] = mak.RealModel.Model
				}

				body = gjson.MustEncode(data)

				break
			}
		}
	}

	res, err := common.NewAdapterOfficial(ctx, mak, false).ChatCompletionsOfficial(ctx, body)
	if err != nil {
		logger.Error(ctx, err)

		if r, ok := res.(*smodel.GoogleChatCompletionRes); ok {
			response.ConnTime = r.ConnTime
			response.Duration = r.Duration
			response.TotalTime = r.TotalTime
		} else if r, ok := res.(*smodel.ChatCompletionResponse); ok {
			response.ConnTime = r.ConnTime
			response.Duration = r.Duration
			response.TotalTime = r.TotalTime
		}

		// 记录错误次数和禁用
		service.Common().RecordError(ctx, mak.RealModel, mak.Key, mak.ModelAgent)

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

								attempt = common.CaptureAttempt(ctx, now, response.TotalTime, response.ConnTime, response.Duration)
								return s.Completions(g.RequestFromCtx(ctx).GetCtx(), request, fallbackModelAgent, fallbackModel)
							}
						}

						if mak.RealModel.FallbackConfig.Model != "" && fallbackModel == nil {
							if fallbackModel, _ = service.Model().GetFallbackModel(ctx, mak.RealModel); fallbackModel != nil {
								retryInfo = &mcommon.Retry{
									IsRetry:    true,
									RetryCount: len(retry),
									ErrMsg:     err.Error(),
								}

								attempt = common.CaptureAttempt(ctx, now, response.TotalTime, response.ConnTime, response.Duration)
								return s.Completions(g.RequestFromCtx(ctx).GetCtx(), request, nil, fallbackModel)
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

			attempt = common.CaptureAttempt(ctx, now, response.TotalTime, response.ConnTime, response.Duration)
			return s.Completions(g.RequestFromCtx(ctx).GetCtx(), request, fallbackModelAgent, fallbackModel, append(retry, 1)...)
		}

		return response, err
	}

	if r, ok := res.(*smodel.GoogleChatCompletionRes); ok {

		if r.Err == nil && r.ResponseBytes != nil {
			if response, err = converter.ConvChatCompletionsResponse(ctx, r.ResponseBytes); err != nil {
				logger.Error(ctx, err)
				response.TotalTime = r.TotalTime
				response.ResponseHeaders = r.ResponseHeaders
				return response, err
			}
		} else {
			response.ResponseBytes = r.ResponseBytes
			response.Error = r.Err
		}

		response.TotalTime = r.TotalTime
		response.ResponseHeaders = r.ResponseHeaders

	} else if r, ok := res.(*smodel.ChatCompletionResponse); ok {

		if r.Error == nil && r.ResponseBytes != nil {
			if response, err = converter.ConvChatCompletionsResponse(ctx, r.ResponseBytes); err != nil {
				logger.Error(ctx, err)
				response.TotalTime = r.TotalTime
				response.ResponseHeaders = r.ResponseHeaders
				return response, err
			}
		} else {
			response.ResponseBytes = r.ResponseBytes
			response.Error = r.Error
		}

		response.TotalTime = r.TotalTime
		response.ResponseHeaders = r.ResponseHeaders

	} else {
		if err = json.Unmarshal(gjson.MustEncode(res), &response); err != nil {
			logger.Error(ctx, err)
			return response, err
		}
	}

	// 绘图类型: 按传入的分辨率和比例校验返回图尺寸, 不符则排除当前代理并独立重试
	if mak.ReqModel != nil && mak.ReqModel.Type == 2 && response.ResponseBytes != nil && common.ShouldCheckImageSize(mak) {
		if imgReq, convErr := converter.ConvImageGenerationsRequest(ctx, request.GetBody()); convErr != nil {
			logger.Error(ctx, convErr)
		} else if candidates, ok := common.ExpectedGoogleImageSize(imgReq.Quality, imgReq.AspectRatio); ok {

			// 先统一替换图像 URL, 再进行尺寸校验
			response.ResponseBytes = common.ReplaceImageUrlsInJSON(response.ResponseBytes)

			if err = common.CheckGeneratedImageSize(ctx, candidates, extractGoogleImageDataForLog(response.ResponseBytes)); err != nil {
				logger.Error(ctx, err)

				if shouldRetry, retryCount := common.ExcludeAgentForImageSizeRetry(ctx, mak); shouldRetry {
					retryInfo = &mcommon.Retry{
						IsRetry:    true,
						RetryCount: retryCount,
						ErrMsg:     err.Error(),
					}

					attempt = common.CaptureAttempt(ctx, now, response.TotalTime, response.ConnTime, response.Duration)
					return s.Completions(g.RequestFromCtx(ctx).GetCtx(), request, fallbackModelAgent, fallbackModel, retry...)
				}

				return response, err
			}
		}
	}

	// 绘图类型开启转储时, 将 inlineData base64 落盘并按配置替换为 URL
	if mak.ReqModel != nil && mak.ReqModel.Type == 2 && response.ResponseBytes != nil {
		response.ResponseBytes, imageFilePaths, imageExpiresAt, storedImageData = saveGoogleImageStorage(ctx, response.ResponseBytes, 0)
	}

	return response, nil
}

// CompletionsStream
func (s *sGoogle) CompletionsStream(ctx context.Context, request *ghttp.Request, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sGoogle CompletionsStream time: %d", gtime.TimestampMilli()-now)
	}()

	var (
		converter = common.NewConverter(ctx, sconsts.PROVIDER_GOOGLE)
		params    = convToChatCompletionRequest(request)
		mak       = &common.MAK{
			Model:              params.Model,
			Endpoint:           googleAction(request.URL.Path),
			Messages:           params.Messages,
			FallbackModelAgent: fallbackModelAgent,
			FallbackModel:      fallbackModel,
		}
		completion      string
		msgId           string
		connTime        int64
		duration        int64
		totalTime       int64
		usage           *smodel.Usage
		retryInfo       *mcommon.Retry
		isBillFailed    bool
		isEnd           bool // 是否已收到终态数据
		attempt         *common.AttemptLog
		imageFilePaths  []string
		imageExpiresAt  int64
		storedImageData []smodel.ImageResponseData
	)

	params.Stream = true

	defer func() {

		if mak.ReqModel != nil && mak.RealModel != nil {
			if err := grpool.Add(gctx.NeverDone(ctx), func(ctx context.Context) {

				after := &mcommon.AfterHandler{
					ChatCompletionReq: params,
					Completion:        completion,
					MsgId:             msgId,
					Action:            googleAction(request.URL.Path),
					Usage:             usage,
					Error:             err,
					RetryInfo:         retryInfo,
					IsBillFailed:      isBillFailed,
					ConnTime:          connTime,
					Duration:          duration,
					TotalTime:         totalTime,
				}

				if mak.ReqModel.Type == 2 {

					var convErr error

					if after.ImageGenerationRequest, convErr = converter.ConvImageGenerationsRequest(ctx, request.GetBody()); convErr != nil {
						logger.Error(ctx, convErr)
					}

					if after.ImageGenerationRequest.Model == "" {
						after.ImageGenerationRequest.Model = mak.ReqModel.Model
					}

					after.ImageResponse = smodel.ImageResponse{
						Data:      normalizeImageDataUrls(storedImageData),
						TotalTime: totalTime,
					}
					after.ImageFilePaths = imageFilePaths
					after.ImageExpiresAt = imageExpiresAt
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

	//request := *params
	//
	//if !gstr.Contains(mak.RealModel.Model, "*") {
	//	request.Model = mak.RealModel.Model
	//}
	//
	//// 预设配置
	//if mak.RealModel.IsEnablePresetConfig {
	//
	//	// 替换预设提示词
	//	if mak.RealModel.PresetConfig.IsSupportSystemRole && mak.RealModel.PresetConfig.SystemRolePrompt != "" {
	//		if request.Messages[0].Role == consts.ROLE_SYSTEM {
	//			request.Messages = append([]smodel.ChatCompletionMessage{{
	//				Role:    consts.ROLE_SYSTEM,
	//				Content: mak.RealModel.PresetConfig.SystemRolePrompt,
	//			}}, request.Messages[1:]...)
	//		} else {
	//			request.Messages = append([]smodel.ChatCompletionMessage{{
	//				Role:    consts.ROLE_SYSTEM,
	//				Content: mak.RealModel.PresetConfig.SystemRolePrompt,
	//			}}, request.Messages...)
	//		}
	//	}
	//
	//	// 检查MaxTokens取值范围
	//	if request.MaxTokens != 0 {
	//		if mak.RealModel.PresetConfig.MinTokens != 0 && request.MaxTokens < mak.RealModel.PresetConfig.MinTokens {
	//			request.MaxTokens = mak.RealModel.PresetConfig.MinTokens
	//		} else if mak.RealModel.PresetConfig.MaxTokens != 0 && request.MaxTokens > mak.RealModel.PresetConfig.MaxTokens {
	//			request.MaxTokens = mak.RealModel.PresetConfig.MaxTokens
	//		}
	//	}
	//}

	body := request.GetBody()

	if mak.ModelAgent != nil && mak.ModelAgent.IsEnableModelReplace {
		for i, replaceModel := range mak.ModelAgent.ReplaceModels {
			if replaceModel == params.Model {
				logger.Infof(ctx, "sGoogle CompletionsStream params.Model: %s replaced %s", params.Model, mak.ModelAgent.TargetModels[i])

				params.Model = mak.ModelAgent.TargetModels[i]
				mak.RealModel.Model = params.Model

				data := make(map[string]any)
				if err = json.Unmarshal(body, &data); err != nil {
					logger.Error(ctx, err)
					return err
				}

				if _, ok := data["model"]; ok {
					data["model"] = mak.RealModel.Model
				}

				body = gjson.MustEncode(data)

				break
			}
		}
	}

	response, err := common.NewAdapterOfficial(ctx, mak, true).ChatCompletionsStreamOfficial(ctx, body)
	if err != nil {
		logger.Error(ctx, err)

		totalTime = gtime.TimestampMilli() - now

		// 记录错误次数和禁用
		service.Common().RecordError(ctx, mak.RealModel, mak.Key, mak.ModelAgent)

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

								attempt = common.CaptureAttempt(ctx, now, totalTime, connTime, duration)
								return s.CompletionsStream(g.RequestFromCtx(ctx).GetCtx(), request, fallbackModelAgent, fallbackModel)
							}
						}

						if mak.RealModel.FallbackConfig.Model != "" && fallbackModel == nil {
							if fallbackModel, _ = service.Model().GetFallbackModel(ctx, mak.RealModel); fallbackModel != nil {
								retryInfo = &mcommon.Retry{
									IsRetry:    true,
									RetryCount: len(retry),
									ErrMsg:     err.Error(),
								}

								attempt = common.CaptureAttempt(ctx, now, totalTime, connTime, duration)
								return s.CompletionsStream(g.RequestFromCtx(ctx).GetCtx(), request, nil, fallbackModel)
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

			attempt = common.CaptureAttempt(ctx, now, totalTime, connTime, duration)
			return s.CompletionsStream(g.RequestFromCtx(ctx).GetCtx(), request, fallbackModelAgent, fallbackModel, append(retry, 1)...)
		}

		return err
	}

	defer close(response)

	// 中途失败时写出协议规定的错误, 重试的由重试的那次请求写出
	defer func() {
		if err != nil && retryInfo == nil {
			isBillFailed = common.IsBillStreamFailed(ctx, err, usage)
			common.WriteStreamError(ctx, err, sse.GoogleError)
		}
	}()

	for {

		res := <-response

		var response smodel.ChatCompletionResponse

		if r, ok := res.(*smodel.GoogleChatCompletionRes); ok {

			if r.Err == nil && r.ResponseBytes != nil {
				if response, err = converter.ConvChatCompletionsStreamResponse(ctx, r.ResponseBytes); err != nil {
					logger.Error(ctx, err)
					connTime = r.ConnTime
					duration = r.Duration
					totalTime = r.TotalTime
					return err
				}
			} else {
				response.ResponseBytes = r.ResponseBytes
				response.Error = r.Err
			}

			response.ConnTime = r.ConnTime
			response.Duration = r.Duration
			response.TotalTime = r.TotalTime
			response.ResponseHeaders = r.ResponseHeaders

		} else if r, ok := res.(*smodel.ChatCompletionResponse); ok {

			if r.Error == nil && r.ResponseBytes != nil {
				if response, err = converter.ConvChatCompletionsStreamResponse(ctx, r.ResponseBytes); err != nil {
					logger.Error(ctx, err)
					connTime = r.ConnTime
					duration = r.Duration
					totalTime = r.TotalTime
					return err
				}
			} else {
				response.ResponseBytes = r.ResponseBytes
				response.Error = r.Error
			}

			response.ConnTime = r.ConnTime
			response.Duration = r.Duration
			response.TotalTime = r.TotalTime
			response.ResponseHeaders = r.ResponseHeaders

		} else {
			if err = json.Unmarshal(gjson.MustEncode(res), &response); err != nil {
				logger.Error(ctx, err)
				return err
			}
		}

		if msgId == "" {
			msgId = common.ResolveMsgId(response.Id, response.ResponseBytes)
		}

		connTime = response.ConnTime
		duration = response.Duration
		totalTime = response.TotalTime

		isEnd = isEnd || sse.IsEnd(response.ResponseBytes)
		response.Error = common.CheckStreamEnd(response.Error, isEnd)

		if response.Error != nil {

			if errors.Is(response.Error, io.EOF) {
				return nil
			}

			err = response.Error

			// 记录错误次数和禁用
			service.Common().RecordError(ctx, mak.RealModel, mak.Key, mak.ModelAgent)

			isRetry, isDisabled := common.IsNeedRetry(err)

			// 已向客户端输出过内容, 不再重试, 避免重复输出
			if common.IsResponseStarted(request) {
				isRetry = false
			}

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

									attempt = common.CaptureAttempt(ctx, now, totalTime, connTime, duration)
									return s.CompletionsStream(g.RequestFromCtx(ctx).GetCtx(), request, fallbackModelAgent, fallbackModel)
								}
							}

							if mak.RealModel.FallbackConfig.Model != "" && fallbackModel == nil {
								if fallbackModel, _ = service.Model().GetFallbackModel(ctx, mak.RealModel); fallbackModel != nil {
									retryInfo = &mcommon.Retry{
										IsRetry:    true,
										RetryCount: len(retry),
										ErrMsg:     err.Error(),
									}

									attempt = common.CaptureAttempt(ctx, now, totalTime, connTime, duration)
									return s.CompletionsStream(g.RequestFromCtx(ctx).GetCtx(), request, nil, fallbackModel)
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

				attempt = common.CaptureAttempt(ctx, now, totalTime, connTime, duration)
				return s.CompletionsStream(g.RequestFromCtx(ctx).GetCtx(), request, fallbackModelAgent, fallbackModel, append(retry, 1)...)
			}

			return err
		}

		// 响应头透传
		if response.ResponseHeaders != nil {
			common.WritePassthroughHeaders(ctx, mak.Passthrough, response.ResponseHeaders)
		}

		if len(response.Choices) > 0 && response.Choices[0].Delta != nil {
			if mak.RealModel.Type == 102 && response.Choices[0].Delta.Audio != nil {
				completion += response.Choices[0].Delta.Audio.Transcript
			} else {
				if len(response.Choices) > 1 {
					for i, choice := range response.Choices {
						completion += fmt.Sprintf("index: %d\ncontent: %s\n\n", i, choice.Delta.Content)
					}
				} else {
					completion += response.Choices[0].Delta.Content
				}
			}
		}

		if len(response.Choices) > 0 && response.Choices[0].Delta != nil && response.Choices[0].Delta.ToolCalls != nil {
			completion += gconv.String(response.Choices[0].Delta.ToolCalls)
		}

		if response.Usage != nil {
			logger.Infof(ctx, "sGoogle CompletionsStream Usage: %s", response.ResponseBytes)

			if usage == nil {
				usage = response.Usage
			} else {
				if response.Usage.PromptTokens != 0 {
					usage.PromptTokens = response.Usage.PromptTokens
				}
				if response.Usage.CompletionTokens != 0 {
					usage.CompletionTokens = response.Usage.CompletionTokens
				}
				if response.Usage.TotalTokens != 0 {
					usage.TotalTokens = response.Usage.TotalTokens
				} else {
					usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
				}
				if response.Usage.PromptTokensDetails.CachedTokens != 0 || response.Usage.PromptTokensDetails.CacheWriteTokens != 0 {
					usage.PromptTokensDetails = response.Usage.PromptTokensDetails
				}
				if response.Usage.OutputTokensDetails.ReasoningTokens != 0 {
					usage.OutputTokensDetails = response.Usage.OutputTokensDetails
				}
			}
		}

		// 绘图类型: 开启转储则落盘并按配置替换 URL; 未转储时提取响应中已有 URL 供日志记录
		if mak.ReqModel != nil && mak.ReqModel.Type == 2 && response.ResponseBytes != nil {
			var paths []string
			var exp int64
			var imgData []smodel.ImageResponseData
			response.ResponseBytes, paths, exp, imgData = saveGoogleImageStorage(ctx, response.ResponseBytes, len(imageFilePaths))
			if len(imgData) > 0 {
				imageFilePaths = append(imageFilePaths, paths...)
				storedImageData = append(storedImageData, imgData...)
				if exp > 0 {
					imageExpiresAt = exp
				}
			} else {
				for _, item := range extractGoogleImageDataForLog(response.ResponseBytes) {
					if item.Url != "" {
						storedImageData = append(storedImageData, item)
					}
				}
			}
		}

		data := make(map[string]any)
		if err = gjson.Unmarshal(response.ResponseBytes, &data); err != nil {
			logger.Error(ctx, err)
			return err
		}

		if err = util.SSEServer(ctx, gjson.MustEncodeString(data)); err != nil {
			logger.Error(ctx, err)
			return err
		}
	}
}

func convToChatCompletionRequest(request *ghttp.Request) smodel.ChatCompletionRequest {

	googleChatCompletionReq := smodel.GoogleChatCompletionReq{}
	if err := gjson.Unmarshal(request.GetBody(), &googleChatCompletionReq); err != nil {
		logger.Error(request.GetCtx(), err)
		return smodel.ChatCompletionRequest{}
	}

	messages := make([]smodel.ChatCompletionMessage, 0)
	for _, content := range googleChatCompletionReq.Contents {

		contents := make([]any, 0)
		for _, part := range content.Parts {

			if part.Text != "" {
				contents = append(contents, g.MapStrAny{
					"type": "text",
					"text": part.Text,
				})
			}

			if part.InlineData != nil {
				contents = append(contents, g.MapStrAny{
					"type": "image_url",
					"image_url": g.MapStrAny{
						"url": part.InlineData.Data,
					},
				})
			}
		}

		role := content.Role

		if role == sconsts.ROLE_MODEL {
			role = sconsts.ROLE_ASSISTANT
		}

		messages = append(messages, smodel.ChatCompletionMessage{
			Role:    role,
			Content: contents,
		})
	}

	chatCompletionRequest := smodel.ChatCompletionRequest{
		Model:       request.GetRouterMap()["model"],
		Messages:    messages,
		MaxTokens:   googleChatCompletionReq.GenerationConfig.MaxOutputTokens,
		Temperature: googleChatCompletionReq.GenerationConfig.Temperature,
		TopP:        googleChatCompletionReq.GenerationConfig.TopP,
	}

	if thinking := googleChatCompletionReq.GenerationConfig.ThinkingConfig; thinking != nil {

		chatCompletionRequest.ReasoningEffort = thinking.ThinkingLevel

		if thinking.ThinkingBudget != nil {
			enableThinking := *thinking.ThinkingBudget != 0
			chatCompletionRequest.EnableThinking = &enableThinking
		} else if thinking.ThinkingLevel != "" {
			enableThinking := true
			chatCompletionRequest.EnableThinking = &enableThinking
		}
	}

	return chatCompletionRequest
}

// 从请求路径中提取冒号后的接口动作, 如 models/gemini-pro:generateContent => generateContent
func googleAction(path string) string {
	lastSegment := path
	if i := gstr.PosR(path, "/"); i != -1 {
		lastSegment = path[i+1:]
	}
	if i := gstr.PosR(lastSegment, ":"); i != -1 {
		return lastSegment[i+1:]
	}
	return lastSegment
}
