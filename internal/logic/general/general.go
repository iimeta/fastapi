package general

import (
	"context"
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

type sGeneral struct{}

func init() {
	service.RegisterGeneral(New())
}

func New() service.IGeneral {
	return &sGeneral{}
}

// General
func (s *sGeneral) General(ctx context.Context, request *ghttp.Request, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (response smodel.ChatCompletionResponse, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sGeneral General time: %d", gtime.TimestampMilli()-now)
	}()

	params, err := common.NewConverter(ctx, sconsts.PROVIDER_OPENAI).ConvChatCompletionsRequest(ctx, request.GetBody())
	if err != nil {
		logger.Errorf(ctx, "sGeneral General ConvChatCompletionsRequest error: %v", err)
		return response, err
	}

	var (
		mak = &common.MAK{
			Model:              params.Model,
			Endpoint:           request.URL.Path,
			Messages:           params.Messages,
			FallbackModelAgent: fallbackModelAgent,
			FallbackModel:      fallbackModel,
		}
		retryInfo *mcommon.Retry
		attempt   *common.AttemptLog
	)

	defer func() {

		if mak.ReqModel != nil && mak.RealModel != nil {
			if err := grpool.Add(gctx.NeverDone(ctx), func(ctx context.Context) {

				after := &mcommon.AfterHandler{
					RequestData:       request.GetRequestMap(),
					ResponseData:      util.ConvToMap(response.ResponseBytes),
					ChatCompletionReq: params,
					ChatCompletionRes: response,
					Action:            generalAction(request.URL.Path),
					Usage:             response.Usage,
					Error:             err,
					RetryInfo:         retryInfo,
					ConnTime:          response.ConnTime,
					Duration:          response.Duration,
					TotalTime:         response.TotalTime,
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

	if mak.Path == "" {
		mak.Path = request.URL.Path
		if gstr.HasSuffix(mak.BaseUrl, "/v1beta") {
			mak.Path = mak.Path[7:]
		} else if gstr.HasSuffix(mak.BaseUrl, "/v1") {
			mak.Path = mak.Path[3:]
		}
	}

	response, err = common.NewAdapter(ctx, mak, false).ChatCompletions(ctx, request.GetBody())
	if err != nil {
		logger.Error(ctx, err)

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
								return s.General(g.RequestFromCtx(ctx).GetCtx(), request, fallbackModelAgent, fallbackModel)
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
								return s.General(g.RequestFromCtx(ctx).GetCtx(), request, nil, fallbackModel)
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
			return s.General(g.RequestFromCtx(ctx).GetCtx(), request, fallbackModelAgent, fallbackModel, append(retry, 1)...)
		}

		return response, err
	}

	return response, nil
}

// GeneralStream
func (s *sGeneral) GeneralStream(ctx context.Context, request *ghttp.Request, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sGeneral GeneralStream time: %d", gtime.TimestampMilli()-now)
	}()

	params, err := common.NewConverter(ctx, sconsts.PROVIDER_OPENAI).ConvChatCompletionsRequest(ctx, request.GetBody())
	if err != nil {
		logger.Errorf(ctx, "sGeneral GeneralStream ConvChatCompletionsRequest error: %v", err)
		return err
	}

	var (
		mak = &common.MAK{
			Model:              params.Model,
			Endpoint:           request.URL.Path,
			Messages:           params.Messages,
			FallbackModelAgent: fallbackModelAgent,
			FallbackModel:      fallbackModel,
		}
		completion   string
		msgId        string
		serviceTier  string
		connTime     int64
		duration     int64
		totalTime    int64
		usage        *smodel.Usage
		retryInfo    *mcommon.Retry
		isBillFailed bool
		isEnd        bool // 是否已收到终态数据
		attempt      *common.AttemptLog
	)

	defer func() {

		if mak.ReqModel != nil && mak.RealModel != nil {
			if err := grpool.Add(gctx.NeverDone(ctx), func(ctx context.Context) {

				after := &mcommon.AfterHandler{
					RequestData:       request.GetRequestMap(),
					ChatCompletionReq: params,
					Completion:        completion,
					MsgId:             msgId,
					ServiceTier:       serviceTier,
					Action:            generalAction(request.URL.Path),
					Usage:             usage,
					Error:             err,
					RetryInfo:         retryInfo,
					IsBillFailed:      isBillFailed,
					ConnTime:          connTime,
					Duration:          duration,
					TotalTime:         totalTime,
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

	if mak.Path == "" {
		mak.Path = request.URL.Path
		if gstr.HasSuffix(mak.BaseUrl, "/v1beta") {
			mak.Path = mak.Path[7:]
		} else if gstr.HasSuffix(mak.BaseUrl, "/v1") {
			mak.Path = mak.Path[3:]
		}
	}

	response, err := common.NewAdapter(ctx, mak, true).ChatCompletionsStream(ctx, request.GetBody())
	if err != nil {
		logger.Error(ctx, err)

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
								return s.GeneralStream(g.RequestFromCtx(ctx).GetCtx(), request, fallbackModelAgent, fallbackModel)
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
								return s.GeneralStream(g.RequestFromCtx(ctx).GetCtx(), request, nil, fallbackModel)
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
			return s.GeneralStream(g.RequestFromCtx(ctx).GetCtx(), request, fallbackModelAgent, fallbackModel, append(retry, 1)...)
		}

		return err
	}

	defer close(response)

	// 中途失败时写出协议规定的错误, 重试的由重试的那次请求写出
	defer func() {
		if err != nil && retryInfo == nil {
			isBillFailed = common.IsBillStreamFailed(ctx, err, usage)
			common.WriteStreamError(ctx, err, sse.ChatError)
		}
	}()

	for {

		response := <-response

		if msgId == "" {
			msgId = common.ResolveMsgId(response.Id, response.ResponseBytes)
		}

		connTime = response.ConnTime
		duration = response.Duration
		totalTime = response.TotalTime

		isEnd = isEnd || sse.IsEnd(response.ResponseBytes) || len(response.Choices) > 0 && response.Choices[0].FinishReason != ""
		response.Error = common.CheckStreamEnd(response.Error, isEnd)

		if response.Error != nil {

			if errors.Is(response.Error, io.EOF) {

				if err = util.SSEServer(ctx, "[DONE]"); err != nil {
					logger.Error(ctx, err)
					return err
				}

				return nil
			}

			err = response.Error

			// 记录错误次数和禁用
			service.Common().RecordError(ctx, mak.RealModel, mak.Key, mak.ModelAgent)

			if _, isDisabled := common.IsNeedRetry(err); isDisabled {
				// 闭包异步执行, 先取出错误信息: 外层 err 之后可能被重试结果覆盖
				disabledErrMsg := err.Error()
				if err := grpool.AddWithRecover(gctx.NeverDone(ctx), func(ctx context.Context) {

					service.ModelAgent().DisabledKey(ctx, mak.Key, disabledErrMsg)

				}, nil); err != nil {
					logger.Error(ctx, err)
				}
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
					if response.Choices[0].Delta.ReasoningContent != nil {
						completion += gconv.String(response.Choices[0].Delta.ReasoningContent)
					}
					completion += response.Choices[0].Delta.Content
				}
			}
		}

		if len(response.Choices) > 0 && response.Choices[0].Delta != nil && response.Choices[0].Delta.ToolCalls != nil {
			completion += gconv.String(response.Choices[0].Delta.ToolCalls)
		}

		if response.ServiceTier != "" {
			serviceTier = response.ServiceTier
		}

		if response.Usage != nil {
			logger.Infof(ctx, "sGeneral GeneralStream Usage: %s", response.ResponseBytes)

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
				if response.Usage.CacheCreationInputTokens != 0 {
					usage.CacheCreationInputTokens = response.Usage.CacheCreationInputTokens
				}
				if response.Usage.CacheReadInputTokens != 0 {
					usage.CacheReadInputTokens = response.Usage.CacheReadInputTokens
				}
			}
		}

		// 数据透传
		if mak.Passthrough != nil && slices.Contains(mak.Passthrough.ResParams, "res_data") && response.ResponseBytes != nil {

			if mak.ReqModel.IsEnableForward {

				data := make(map[string]any)
				if err = gjson.Unmarshal(response.ResponseBytes, &data); err != nil {
					logger.Error(ctx, err)
					return err
				}

				if _, ok := data["model"]; ok {
					data["model"] = mak.ReqModel.Model
				}

				response.ResponseBytes = gjson.MustEncode(data)
			}

			if err = util.SSEServer(ctx, string(response.ResponseBytes)); err != nil {
				logger.Error(ctx, err)
				return err
			}

		} else {

			if mak.ReqModel.IsEnableForward {
				response.Model = mak.ReqModel.Model
			}

			if err = util.SSEServer(ctx, gjson.MustEncodeString(response)); err != nil {
				logger.Error(ctx, err)
				return err
			}
		}
	}
}

// 自动取请求路径最后一段作为接口, 如 /v1/xxx/completions => completions
func generalAction(path string) string {
	if i := gstr.PosR(path, "/"); i != -1 {
		return path[i+1:]
	}
	return path
}
