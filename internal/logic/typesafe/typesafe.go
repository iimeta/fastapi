package typesafe

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/os/gctx"
	"github.com/gogf/gf/v2/os/grpool"
	"github.com/gogf/gf/v2/os/gtime"
	"github.com/iimeta/fastapi-sdk/v2"
	sconsts "github.com/iimeta/fastapi-sdk/v2/consts"
	smodel "github.com/iimeta/fastapi-sdk/v2/model"
	"github.com/iimeta/fastapi/v2/internal/consts"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	"github.com/iimeta/fastapi/v2/internal/model"
	mcommon "github.com/iimeta/fastapi/v2/internal/model/common"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/logger"
	"github.com/iimeta/fastapi/v2/utility/typesafe"
	"github.com/iimeta/fastapi/v2/utility/util"
)

const (
	// 单次请求的上下文上限(长上下文), 估算不超过此值
	maxContextTokens = 262144
	// 超过此长度时按字节数粗略估算, 避免分词耗时过长
	maxTokenizeLen = 1 << 20
)

type sTypeSafe struct{}

func init() {
	service.RegisterTypeSafe(New())
}

func New() service.ITypeSafe {
	return &sTypeSafe{}
}

// SystemOne
func (s *sTypeSafe) SystemOne(ctx context.Context, params *typesafe.Request, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (response smodel.TypeSafeSystemOneResponse, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sTypeSafe SystemOne time: %d", gtime.TimestampMilli()-now)
	}()

	var (
		mak = &common.MAK{
			Model:              params.Model,
			Endpoint:           consts.ENDPOINT_TYPESAFE_SYSTEMONE,
			FallbackModelAgent: fallbackModelAgent,
			FallbackModel:      fallbackModel,
		}
		retryInfo *mcommon.Retry
		attempt   *common.AttemptLog
		isSent    bool // 是否已请求上游
	)

	defer func() {

		if mak.ReqModel != nil && mak.RealModel != nil {
			if err := grpool.Add(gctx.NeverDone(ctx), func(ctx context.Context) {

				after := &mcommon.AfterHandler{
					RequestData: typesafe.LogData(params.Body),
					Action:      consts.ACTION_SYSTEMONE,
					Usage:       response.Usage,
					Error:       err,
					RetryInfo:   retryInfo,
					TotalTime:   response.TotalTime,
				}

				// 重试后 response 会被覆盖, 失败的那次不记录响应
				if retryInfo == nil {
					after.ResponseData = util.ConvToMap(response.ResponseBytes)
				}

				// 上游未返回用量, 或客户端中止时未收到响应: 按输入内容估算, 避免计费为 0
				if retryInfo == nil && isSent && response.Usage == nil && (err == nil || common.IsClientAborted(err)) {

					tokens := estimateTokens(ctx, params.Body)
					after.Usage = &smodel.Usage{PromptTokens: tokens, TotalTokens: tokens}
					after.IsUsageEstimated = true

					logger.Errorf(ctx, "sTypeSafe SystemOne model: %s, usage missing, estimated input tokens: %d", params.Model, tokens)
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

	if mak.ModelAgent.IsEnableModelReplace {
		for i, replaceModel := range mak.ModelAgent.ReplaceModels {
			if replaceModel == mak.RealModel.Model {
				logger.Infof(ctx, "sTypeSafe SystemOne mak.RealModel.Model: %s replaced %s", mak.RealModel.Model, mak.ModelAgent.TargetModels[i])
				mak.RealModel.Model = mak.ModelAgent.TargetModels[i]
				break
			}
		}
	}

	header := make(map[string]string)
	if params.LongContext != "" {
		header[typesafe.HeaderLongContext] = params.LongContext
	}

	isSent = true

	response, err = common.NewTypeSafeClient(ctx, mak, header).SystemOne(ctx, params.Body)
	if err != nil {
		logger.Error(ctx, err)

		// 客户端请求本身的问题, 换渠道也没用, 也不能计入渠道和密钥的错误
		if common.IsTypeSafeRequestError(err) {
			return response, err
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
							if fallbackModelAgent, _ = service.ModelAgent().GetFallback(ctx, mak.RealModel); fallbackModelAgent != nil && isTypeSafe(ctx, fallbackModelAgent.ProviderId) {
								retryInfo = &mcommon.Retry{
									IsRetry:    true,
									RetryCount: len(retry),
									ErrMsg:     err.Error(),
								}

								attempt = common.CaptureAttempt(ctx, now, response.TotalTime)
								return s.retry(ctx, err, params, fallbackModelAgent, fallbackModel)
							}
						}

						if mak.RealModel.FallbackConfig.Model != "" && fallbackModel == nil {
							if fallbackModel, _ = service.Model().GetFallbackModel(ctx, mak.RealModel); fallbackModel != nil && isTypeSafe(ctx, fallbackModel.ProviderId) {
								retryInfo = &mcommon.Retry{
									IsRetry:    true,
									RetryCount: len(retry),
									ErrMsg:     err.Error(),
								}

								attempt = common.CaptureAttempt(ctx, now, response.TotalTime)
								return s.retry(ctx, err, params, nil, fallbackModel)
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
			return s.retry(ctx, err, params, fallbackModelAgent, fallbackModel, append(retry, 1)...)
		}

		return response, err
	}

	return response, nil
}

// 重试时已无可用渠道(未请求到上游)则返回上一次的上游错误, 保留状态码和 retry-after
func (s *sTypeSafe) retry(ctx context.Context, lastErr error, params *typesafe.Request, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (smodel.TypeSafeSystemOneResponse, error) {

	response, err := s.SystemOne(g.RequestFromCtx(ctx).GetCtx(), params, fallbackModelAgent, fallbackModel, retry...)

	var lastUpstreamErr *sdk.TypeSafeError
	var fastApiErr errors.IFastApiError
	if err != nil && errors.As(lastErr, &lastUpstreamErr) && errors.As(err, &fastApiErr) {
		return response, lastErr
	}

	return response, err
}

func isTypeSafe(ctx context.Context, providerId string) bool {
	return common.GetProviderCode(ctx, providerId) == sconsts.PROVIDER_TYPESAFE
}

// 按 state 和 questions 估算输入 token
func estimateTokens(ctx context.Context, body []byte) int {

	fields := struct {
		State     json.RawMessage `json:"state"`
		Questions json.RawMessage `json:"questions"`
	}{}

	if err := json.Unmarshal(body, &fields); err != nil {
		logger.Error(ctx, err)
	}

	size := len(fields.State) + len(fields.Questions)
	if size > maxTokenizeLen {
		return min(size/4, maxContextTokens)
	}

	return min(max(common.TokensFromString(ctx, consts.DEFAULT_MODEL, string(fields.State)+string(fields.Questions)), 1), maxContextTokens)
}
