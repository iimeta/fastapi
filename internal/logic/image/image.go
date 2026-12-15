package image

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/gogf/gf/v2/encoding/gjson"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/gtrace"
	"github.com/gogf/gf/v2/os/gctx"
	"github.com/gogf/gf/v2/os/gfile"
	"github.com/gogf/gf/v2/os/grpool"
	"github.com/gogf/gf/v2/os/gtime"
	"github.com/gogf/gf/v2/text/gstr"
	sconsts "github.com/iimeta/fastapi-sdk/v2/consts"
	smodel "github.com/iimeta/fastapi-sdk/v2/model"
	sutil "github.com/iimeta/fastapi-sdk/v2/util"
	v1 "github.com/iimeta/fastapi/v2/api/image/v1"
	"github.com/iimeta/fastapi/v2/internal/config"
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
	"go.mongodb.org/mongo-driver/v2/mongo"
)

type sImage struct{}

func init() {
	service.RegisterImage(New())
}

func New() service.IImage {
	return &sImage{}
}

// Generations
func (s *sImage) Generations(ctx context.Context, data []byte, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (response smodel.ImageResponse, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sImage Generations time: %d", gtime.TimestampMilli()-now)
	}()

	data = compatImagesField(data)

	params, err := common.NewConverter(ctx, sconsts.PROVIDER_OPENAI).ConvImageGenerationsRequest(ctx, data)
	if err != nil {
		logger.Errorf(ctx, "sImage Generations ConvImageGenerationsRequest error: %v", err)
		return response, err
	}

	// 计费可能改写 params.Size, 尺寸校验始终以用户原始传入为准; 未传则跳过
	userSize := params.Size

	var (
		mak = &common.MAK{
			Model:              params.Model,
			Endpoint:           consts.ENDPOINT_IMAGE_GENERATIONS,
			FallbackModelAgent: fallbackModelAgent,
			FallbackModel:      fallbackModel,
		}
		imageResponse    smodel.ImageResponse
		retryInfo        *mcommon.Retry
		attempt          *common.AttemptLog
		imageFilePaths   []string
		imageOutputCount int
		imageExpiresAt   int64
	)

	defer func() {

		if imageResponse.TotalTime == 0 {
			imageResponse.TotalTime = response.TotalTime
		}

		usage := imageResponse.Usage

		if mak.ReqModel != nil && mak.RealModel != nil {
			if err := grpool.Add(gctx.NeverDone(ctx), func(ctx context.Context) {

				after := &mcommon.AfterHandler{
					ImageGenerationRequest: params,
					ImageResponse:          imageResponse,
					Action:                 consts.ACTION_GENERATIONS,
					ImageFilePaths:         imageFilePaths,
					ImageOutputCount:       imageOutputCount,
					ImageExpiresAt:         imageExpiresAt,
					Usage:                  &usage,
					Error:                  err,
					RetryInfo:              retryInfo,
					TotalTime:              imageResponse.TotalTime,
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

	if slices.Contains(mak.ReqModel.Pricing.BillingItems, "image_generation") {

		billingData := &mcommon.BillingData{
			ImageGenerationRequest: params,
		}

		// 计算花费
		spend := common.Billing(ctx, mak, billingData, "image_generation")
		if spend.ImageGeneration.Pricing.Width > 0 && spend.ImageGeneration.Pricing.Height > 0 {
			if spend.ImageGeneration.Pricing.Quality != "" {
				params.Quality = spend.ImageGeneration.Pricing.Quality
			}
			params.Size = fmt.Sprintf("%dx%d", spend.ImageGeneration.Pricing.Width, spend.ImageGeneration.Pricing.Height)
		}
	}

	if slices.Contains(mak.ReqModel.Pricing.BillingItems, "layer_decomp") {

		billingData := &mcommon.BillingData{
			ImageGenerationRequest: params,
		}

		// 计算花费
		spend := common.Billing(ctx, mak, billingData, "layer_decomp")
		if spend.LayerDecomp != nil && spend.LayerDecomp.Pricing != nil && spend.LayerDecomp.Pricing.Width > 0 && spend.LayerDecomp.Pricing.Height > 0 {
			if spend.LayerDecomp.Pricing.Quality != "" {
				params.Quality = spend.LayerDecomp.Pricing.Quality
			}
			params.Size = fmt.Sprintf("%dx%d", spend.LayerDecomp.Pricing.Width, spend.LayerDecomp.Pricing.Height)
		}
	}

	request := params

	if !gstr.Contains(mak.RealModel.Model, "*") {
		request.Model = mak.RealModel.Model
	}

	if mak.ModelAgent != nil && mak.ModelAgent.IsEnableModelReplace {
		for i, replaceModel := range mak.ModelAgent.ReplaceModels {
			if replaceModel == request.Model {
				logger.Infof(ctx, "sImage Generations request.Model: %s replaced %s", request.Model, mak.ModelAgent.TargetModels[i])
				request.Model = mak.ModelAgent.TargetModels[i]
				mak.RealModel.Model = request.Model
				break
			}
		}
	}

	// 开启转储时强制向上游请求b64_json以便落盘, 用户原始response_format另行保留用于控制是否回传base64
	originalResponseFormat := request.ResponseFormat
	if config.Cfg.ImageStorage.Open {
		request.ResponseFormat = "b64_json"
	}

	response, err = common.NewAdapter(ctx, mak, false).ImageGenerations(ctx, gjson.MustEncode(request))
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

								attempt = common.CaptureAttempt(ctx, now, response.TotalTime)
								return s.Generations(g.RequestFromCtx(ctx).GetCtx(), data, fallbackModelAgent, fallbackModel)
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
								return s.Generations(g.RequestFromCtx(ctx).GetCtx(), data, nil, fallbackModel)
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
			return s.Generations(g.RequestFromCtx(ctx).GetCtx(), data, fallbackModelAgent, fallbackModel, append(retry, 1)...)
		}

		return response, err
	}

	imageResponse = response
	imageOutputCount = common.CountImages(response.Data)

	if common.ShouldCheckImageSize(mak) {
		if expectedW, expectedH, ok := common.ExpectedImageSize(userSize); ok {

			// 先统一替换图像 URL, 再进行尺寸校验
			common.ReplaceImageResponseUrls(&response)

			if err = common.CheckGeneratedImageSize(ctx, []common.ImageWH{{W: expectedW, H: expectedH}}, response.Data); err != nil {
				logger.Error(ctx, err)

				if shouldRetry, retryCount := common.ExcludeAgentForImageSizeRetry(ctx, mak); shouldRetry {
					retryInfo = &mcommon.Retry{
						IsRetry:    true,
						RetryCount: retryCount,
						ErrMsg:     err.Error(),
					}

					attempt = common.CaptureAttempt(ctx, now, response.TotalTime)
					return s.Generations(g.RequestFromCtx(ctx).GetCtx(), data, fallbackModelAgent, fallbackModel, retry...)
				}

				return response, err
			}
		}
	}

	imageFilePaths, imageExpiresAt = saveImageStorage(ctx, &response, params.OutputFormat, originalResponseFormat)

	imageResponse = response

	return response, nil
}

// GenerationsStream
func (s *sImage) GenerationsStream(ctx context.Context, data []byte, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sImage GenerationsStream time: %d", gtime.TimestampMilli()-now)
	}()

	data = compatImagesField(data)

	params, err := common.NewConverter(ctx, sconsts.PROVIDER_OPENAI).ConvImageGenerationsRequest(ctx, data)
	if err != nil {
		logger.Errorf(ctx, "sImage GenerationsStream ConvImageGenerationsRequest error: %v", err)
		return err
	}

	var (
		mak = &common.MAK{
			Model:              params.Model,
			Endpoint:           consts.ENDPOINT_IMAGE_GENERATIONS,
			FallbackModelAgent: fallbackModelAgent,
			FallbackModel:      fallbackModel,
		}
		imageResponse    smodel.ImageResponse
		usage            *smodel.Usage
		connTime         int64
		duration         int64
		totalTime        int64
		retryInfo        *mcommon.Retry
		attempt          *common.AttemptLog
		imageFilePaths   []string
		imageOutputCount int
		imageExpiresAt   int64
	)

	defer func() {

		if mak.ReqModel != nil && mak.RealModel != nil {
			if err := grpool.Add(gctx.NeverDone(ctx), func(ctx context.Context) {

				imageResponse.TotalTime = totalTime

				after := &mcommon.AfterHandler{
					ImageGenerationRequest: params,
					ImageResponse:          imageResponse,
					Action:                 consts.ACTION_GENERATIONS,
					ImageFilePaths:         imageFilePaths,
					ImageOutputCount:       imageOutputCount,
					ImageExpiresAt:         imageExpiresAt,
					Usage:                  usage,
					Error:                  err,
					RetryInfo:              retryInfo,
					ConnTime:               connTime,
					Duration:               duration,
					TotalTime:              totalTime,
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

	if slices.Contains(mak.ReqModel.Pricing.BillingItems, "image_generation") {

		billingData := &mcommon.BillingData{
			ImageGenerationRequest: params,
		}

		// 计算花费
		spend := common.Billing(ctx, mak, billingData, "image_generation")
		if spend.ImageGeneration.Pricing.Width > 0 && spend.ImageGeneration.Pricing.Height > 0 {
			if spend.ImageGeneration.Pricing.Quality != "" {
				params.Quality = spend.ImageGeneration.Pricing.Quality
			}
			params.Size = fmt.Sprintf("%dx%d", spend.ImageGeneration.Pricing.Width, spend.ImageGeneration.Pricing.Height)
		}
	}

	if slices.Contains(mak.ReqModel.Pricing.BillingItems, "layer_decomp") {

		billingData := &mcommon.BillingData{
			ImageGenerationRequest: params,
		}

		// 计算花费
		spend := common.Billing(ctx, mak, billingData, "layer_decomp")
		if spend.LayerDecomp != nil && spend.LayerDecomp.Pricing != nil && spend.LayerDecomp.Pricing.Width > 0 && spend.LayerDecomp.Pricing.Height > 0 {
			if spend.LayerDecomp.Pricing.Quality != "" {
				params.Quality = spend.LayerDecomp.Pricing.Quality
			}
			params.Size = fmt.Sprintf("%dx%d", spend.LayerDecomp.Pricing.Width, spend.LayerDecomp.Pricing.Height)
		}
	}

	request := params

	if !gstr.Contains(mak.RealModel.Model, "*") {
		request.Model = mak.RealModel.Model
	}

	if mak.ModelAgent != nil && mak.ModelAgent.IsEnableModelReplace {
		for i, replaceModel := range mak.ModelAgent.ReplaceModels {
			if replaceModel == request.Model {
				logger.Infof(ctx, "sImage GenerationsStream request.Model: %s replaced %s", request.Model, mak.ModelAgent.TargetModels[i])
				request.Model = mak.ModelAgent.TargetModels[i]
				mak.RealModel.Model = request.Model
				break
			}
		}
	}

	response, err := common.NewAdapter(ctx, mak, true).ImageGenerationsStream(ctx, gjson.MustEncode(request))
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

								attempt = common.CaptureAttempt(ctx, now, totalTime)
								return s.GenerationsStream(g.RequestFromCtx(ctx).GetCtx(), data, fallbackModelAgent, fallbackModel)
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
								return s.GenerationsStream(g.RequestFromCtx(ctx).GetCtx(), data, nil, fallbackModel)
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
			return s.GenerationsStream(g.RequestFromCtx(ctx).GetCtx(), data, fallbackModelAgent, fallbackModel, append(retry, 1)...)
		}

		return err
	}

	defer close(response)

	for {

		response := <-response

		connTime = response.ConnTime
		duration = response.Duration
		totalTime = response.TotalTime

		if response.Error != nil {

			if errors.Is(response.Error, io.EOF) {
				imageFilePaths, imageExpiresAt = saveImageStorage(ctx, &imageResponse, params.OutputFormat, params.ResponseFormat)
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

		if len(response.Data) > 0 {
			imageResponse.Data = response.Data
			imageOutputCount += common.CountImageOutputs(response.Event, response.ResponseBytes, response.Data)
		}

		if response.Usage.TotalTokens != 0 || response.Usage.InputTokens != 0 || response.Usage.OutputTokens != 0 {
			logger.Infof(ctx, "sImage GenerationsStream Usage: %s", response.ResponseBytes)

			usage = &response.Usage
		}

		if err = util.SSEServer(ctx, string(common.ReplaceImageUrlsInJSON(response.ResponseBytes)), response.Event); err != nil {
			logger.Error(ctx, err)
			return err
		}
	}
}

// Edits
func (s *sImage) Edits(ctx context.Context, params smodel.ImageEditRequest, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (response smodel.ImageResponse, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sImage Edits time: %d", gtime.TimestampMilli()-now)
	}()

	compatImageEditRequest(ctx, &params)

	// 计费可能改写 params.Size, 尺寸校验始终以用户原始传入为准; 未传则跳过
	userSize := params.Size

	var (
		mak = &common.MAK{
			Model:              params.Model,
			Endpoint:           consts.ENDPOINT_IMAGE_EDITS,
			FallbackModelAgent: fallbackModelAgent,
			FallbackModel:      fallbackModel,
		}
		imageResponse    smodel.ImageResponse
		retryInfo        *mcommon.Retry
		attempt          *common.AttemptLog
		imageFilePaths   []string
		imageOutputCount int
		imageExpiresAt   int64
	)

	if gstr.Contains(g.RequestFromCtx(ctx).Header.Get("Content-Type"), "multipart/form-data") {
		// form 文件方式提交, image 必填
		if params.Image == nil {
			return response, errors.ERR_MISSING_REQUIRED_PARAMETER_IMAGE
		}
	} else {
		// json 方式提交, images 必填
		if len(params.Images) == 0 {
			return response, errors.ERR_MISSING_REQUIRED_PARAMETER_IMAGES
		}
	}

	defer func() {

		if imageResponse.TotalTime == 0 {
			imageResponse.TotalTime = response.TotalTime
		}

		usage := imageResponse.Usage

		if mak.ReqModel != nil && mak.RealModel != nil {
			if err := grpool.Add(gctx.NeverDone(ctx), func(ctx context.Context) {

				imageReq := smodel.ImageGenerationRequest{
					Prompt:         params.Prompt,
					Background:     params.Background,
					Model:          params.Model,
					N:              params.N,
					Quality:        params.Quality,
					ResponseFormat: params.ResponseFormat,
					Size:           params.Size,
					User:           params.User,
					Stream:         params.Stream,
				}

				after := &mcommon.AfterHandler{
					ImageGenerationRequest: imageReq,
					ImageResponse:          imageResponse,
					Action:                 consts.ACTION_EDITS,
					ImageFilePaths:         imageFilePaths,
					ImageOutputCount:       imageOutputCount,
					ImageExpiresAt:         imageExpiresAt,
					Usage:                  &usage,
					Error:                  err,
					RetryInfo:              retryInfo,
					TotalTime:              imageResponse.TotalTime,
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

	if slices.Contains(mak.ReqModel.Pricing.BillingItems, "image_generation") {

		billingData := &mcommon.BillingData{
			ImageEditRequest: params,
		}

		// 计算花费
		spend := common.Billing(ctx, mak, billingData, "image_generation")
		if spend.ImageGeneration.Pricing.Width > 0 && spend.ImageGeneration.Pricing.Height > 0 {
			if spend.ImageGeneration.Pricing.Quality != "" {
				params.Quality = spend.ImageGeneration.Pricing.Quality
			}
			params.Size = fmt.Sprintf("%dx%d", spend.ImageGeneration.Pricing.Width, spend.ImageGeneration.Pricing.Height)
		}
	}

	if slices.Contains(mak.ReqModel.Pricing.BillingItems, "layer_decomp") {

		billingData := &mcommon.BillingData{
			ImageEditRequest: params,
		}

		// 计算花费
		spend := common.Billing(ctx, mak, billingData, "layer_decomp")
		if spend.LayerDecomp != nil && spend.LayerDecomp.Pricing != nil && spend.LayerDecomp.Pricing.Width > 0 && spend.LayerDecomp.Pricing.Height > 0 {
			if spend.LayerDecomp.Pricing.Quality != "" {
				params.Quality = spend.LayerDecomp.Pricing.Quality
			}
			params.Size = fmt.Sprintf("%dx%d", spend.LayerDecomp.Pricing.Width, spend.LayerDecomp.Pricing.Height)
		}
	}

	request := params

	if !gstr.Contains(mak.RealModel.Model, "*") {
		request.Model = mak.RealModel.Model
	}

	if mak.ModelAgent != nil && mak.ModelAgent.IsEnableModelReplace {
		for i, replaceModel := range mak.ModelAgent.ReplaceModels {
			if replaceModel == request.Model {
				logger.Infof(ctx, "sImage Edits request.Model: %s replaced %s", request.Model, mak.ModelAgent.TargetModels[i])
				request.Model = mak.ModelAgent.TargetModels[i]
				mak.RealModel.Model = request.Model
				break
			}
		}
	}

	// 开启转储时强制向上游请求b64_json以便落盘, 用户原始response_format另行保留用于控制是否回传base64
	originalResponseFormat := request.ResponseFormat
	if config.Cfg.ImageStorage.Open {
		request.ResponseFormat = "b64_json"
	}

	response, err = common.NewAdapter(ctx, mak, false).ImageEdits(ctx, request)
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

								attempt = common.CaptureAttempt(ctx, now, response.TotalTime)
								return s.Edits(g.RequestFromCtx(ctx).GetCtx(), params, fallbackModelAgent, fallbackModel)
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
								return s.Edits(g.RequestFromCtx(ctx).GetCtx(), params, nil, fallbackModel)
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
			return s.Edits(g.RequestFromCtx(ctx).GetCtx(), params, fallbackModelAgent, fallbackModel, append(retry, 1)...)
		}

		return response, err
	}

	imageResponse = response
	imageOutputCount = common.CountImages(response.Data)

	if common.ShouldCheckImageSize(mak) {
		if expectedW, expectedH, ok := common.ExpectedImageSize(userSize); ok {

			// 先统一替换图像 URL, 再进行尺寸校验
			common.ReplaceImageResponseUrls(&response)

			if err = common.CheckGeneratedImageSize(ctx, []common.ImageWH{{W: expectedW, H: expectedH}}, response.Data); err != nil {
				logger.Error(ctx, err)

				if shouldRetry, retryCount := common.ExcludeAgentForImageSizeRetry(ctx, mak); shouldRetry {
					retryInfo = &mcommon.Retry{
						IsRetry:    true,
						RetryCount: retryCount,
						ErrMsg:     err.Error(),
					}

					attempt = common.CaptureAttempt(ctx, now, response.TotalTime)
					return s.Edits(g.RequestFromCtx(ctx).GetCtx(), params, fallbackModelAgent, fallbackModel, retry...)
				}

				return response, err
			}
		}
	}

	imageFilePaths, imageExpiresAt = saveImageStorage(ctx, &response, params.OutputFormat, originalResponseFormat)

	imageResponse = response

	return response, nil
}

// EditsStream
func (s *sImage) EditsStream(ctx context.Context, params smodel.ImageEditRequest, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sImage EditsStream time: %d", gtime.TimestampMilli()-now)
	}()

	compatImageEditRequest(ctx, &params)

	var (
		mak = &common.MAK{
			Model:              params.Model,
			Endpoint:           consts.ENDPOINT_IMAGE_EDITS,
			FallbackModelAgent: fallbackModelAgent,
			FallbackModel:      fallbackModel,
		}
		imageResponse    smodel.ImageResponse
		usage            *smodel.Usage
		connTime         int64
		duration         int64
		totalTime        int64
		retryInfo        *mcommon.Retry
		attempt          *common.AttemptLog
		imageFilePaths   []string
		imageOutputCount int
		imageExpiresAt   int64
	)

	if gstr.Contains(g.RequestFromCtx(ctx).Header.Get("Content-Type"), "multipart/form-data") {
		// form 文件方式提交, image 必填
		if params.Image == nil {
			return errors.ERR_MISSING_REQUIRED_PARAMETER_IMAGE
		}
	} else {
		// json 方式提交, images 必填
		if len(params.Images) == 0 {
			return errors.ERR_MISSING_REQUIRED_PARAMETER_IMAGES
		}
	}

	defer func() {

		if mak.ReqModel != nil && mak.RealModel != nil {
			if err := grpool.Add(gctx.NeverDone(ctx), func(ctx context.Context) {

				imageResponse.TotalTime = totalTime

				imageReq := smodel.ImageGenerationRequest{
					Prompt:         params.Prompt,
					Background:     params.Background,
					Model:          params.Model,
					N:              params.N,
					Quality:        params.Quality,
					ResponseFormat: params.ResponseFormat,
					Size:           params.Size,
					User:           params.User,
					Stream:         params.Stream,
				}

				after := &mcommon.AfterHandler{
					ImageGenerationRequest: imageReq,
					ImageResponse:          imageResponse,
					Action:                 consts.ACTION_EDITS,
					ImageFilePaths:         imageFilePaths,
					ImageOutputCount:       imageOutputCount,
					ImageExpiresAt:         imageExpiresAt,
					Usage:                  usage,
					Error:                  err,
					RetryInfo:              retryInfo,
					ConnTime:               connTime,
					Duration:               duration,
					TotalTime:              totalTime,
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

	if slices.Contains(mak.ReqModel.Pricing.BillingItems, "image_generation") {

		billingData := &mcommon.BillingData{
			ImageEditRequest: params,
		}

		// 计算花费
		spend := common.Billing(ctx, mak, billingData, "image_generation")
		if spend.ImageGeneration.Pricing.Width > 0 && spend.ImageGeneration.Pricing.Height > 0 {
			if spend.ImageGeneration.Pricing.Quality != "" {
				params.Quality = spend.ImageGeneration.Pricing.Quality
			}
			params.Size = fmt.Sprintf("%dx%d", spend.ImageGeneration.Pricing.Width, spend.ImageGeneration.Pricing.Height)
		}
	}

	if slices.Contains(mak.ReqModel.Pricing.BillingItems, "layer_decomp") {

		billingData := &mcommon.BillingData{
			ImageEditRequest: params,
		}

		// 计算花费
		spend := common.Billing(ctx, mak, billingData, "layer_decomp")
		if spend.LayerDecomp != nil && spend.LayerDecomp.Pricing != nil && spend.LayerDecomp.Pricing.Width > 0 && spend.LayerDecomp.Pricing.Height > 0 {
			if spend.LayerDecomp.Pricing.Quality != "" {
				params.Quality = spend.LayerDecomp.Pricing.Quality
			}
			params.Size = fmt.Sprintf("%dx%d", spend.LayerDecomp.Pricing.Width, spend.LayerDecomp.Pricing.Height)
		}
	}

	request := params

	if !gstr.Contains(mak.RealModel.Model, "*") {
		request.Model = mak.RealModel.Model
	}

	if mak.ModelAgent != nil && mak.ModelAgent.IsEnableModelReplace {
		for i, replaceModel := range mak.ModelAgent.ReplaceModels {
			if replaceModel == request.Model {
				logger.Infof(ctx, "sImage EditsStream request.Model: %s replaced %s", request.Model, mak.ModelAgent.TargetModels[i])
				request.Model = mak.ModelAgent.TargetModels[i]
				mak.RealModel.Model = request.Model
				break
			}
		}
	}

	response, err := common.NewAdapter(ctx, mak, true).ImageEditsStream(ctx, request)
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

								attempt = common.CaptureAttempt(ctx, now, totalTime)
								return s.EditsStream(g.RequestFromCtx(ctx).GetCtx(), params, fallbackModelAgent, fallbackModel)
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
								return s.EditsStream(g.RequestFromCtx(ctx).GetCtx(), params, nil, fallbackModel)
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
			return s.EditsStream(g.RequestFromCtx(ctx).GetCtx(), params, fallbackModelAgent, fallbackModel, append(retry, 1)...)
		}

		return err
	}

	defer close(response)

	for {

		response := <-response

		connTime = response.ConnTime
		duration = response.Duration
		totalTime = response.TotalTime

		if response.Error != nil {

			if errors.Is(response.Error, io.EOF) {
				imageFilePaths, imageExpiresAt = saveImageStorage(ctx, &imageResponse, params.OutputFormat, params.ResponseFormat)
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

		if len(response.Data) > 0 {
			imageResponse.Data = response.Data
			imageOutputCount += common.CountImageOutputs(response.Event, response.ResponseBytes, response.Data)
		}

		if response.Usage.TotalTokens != 0 || response.Usage.InputTokens != 0 || response.Usage.OutputTokens != 0 {
			logger.Infof(ctx, "sImage EditsStream Usage: %s", response.ResponseBytes)

			usage = &response.Usage
		}

		if err = util.SSEServer(ctx, string(common.ReplaceImageUrlsInJSON(response.ResponseBytes)), response.Event); err != nil {
			logger.Error(ctx, err)
			return err
		}
	}
}

// GenerationsAsync
func (s *sImage) GenerationsAsync(ctx context.Context, data []byte, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (response smodel.ImageJobResponse, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sImage GenerationsAsync time: %d", gtime.TimestampMilli()-now)
	}()

	data = compatImagesField(data)

	params, err := common.NewConverter(ctx, sconsts.PROVIDER_OPENAI).ConvImageGenerationsRequest(ctx, data)
	if err != nil {
		logger.Errorf(ctx, "sImage GenerationsAsync ConvImageGenerationsRequest error: %v", err)
		return response, err
	}

	var (
		mak = &common.MAK{
			Model:              params.Model,
			Endpoint:           consts.ENDPOINT_IMAGE_GENERATIONS,
			FallbackModelAgent: fallbackModelAgent,
			FallbackModel:      fallbackModel,
		}
		retryInfo      *mcommon.Retry
		attempt        *common.AttemptLog
		inputFilePaths []string
	)

	imageId := "image_" + gtrace.GetTraceID(ctx)

	action := consts.ACTION_GENERATIONS
	if params.Image != nil || len(params.Images) > 0 {
		action = consts.ACTION_EDITS
		var needStorage bool
		if needStorage, err = checkAsyncEditImage(smodel.ImageEditRequest{Image: params.Image, Images: params.Images}); err != nil {
			logger.Errorf(ctx, "sImage GenerationsAsync checkAsyncEditImage error: %v", err)
			return response, err
		}

		if needStorage {
			if inputFilePaths, err = convertToStorage(ctx, &params); err != nil {
				logger.Errorf(ctx, "sImage GenerationsAsync convertToStorage error: %v", err)
				return response, err
			}
		}
	}

	defer func() {

		response.TotalTime = gtime.TimestampMilli() - now
		usage := smodel.Usage{}

		if mak.ReqModel != nil && mak.RealModel != nil {
			if err := grpool.Add(gctx.NeverDone(ctx), func(ctx context.Context) {

				after := &mcommon.AfterHandler{
					ImageGenerationRequest: params,
					Action:                 action,
					IsAsync:                true,
					ImageId:                imageId,
					InputFilePaths:         inputFilePaths,
					RequestData:            util.ConvToMap(gjson.MustEncode(params)),
					Usage:                  &usage,
					Error:                  err,
					RetryInfo:              retryInfo,
					TotalTime:              response.TotalTime,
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

	response = smodel.ImageJobResponse{
		Id:           imageId,
		Object:       "image",
		Model:        mak.ReqModel.Name,
		Status:       "queued",
		Progress:     0,
		CreatedAt:    time.Now().Unix(),
		N:            params.N,
		Quality:      params.Quality,
		Size:         params.Size,
		Prompt:       params.Prompt,
		OutputFormat: params.OutputFormat,
	}

	return response, nil
}

// EditsAsync
func (s *sImage) EditsAsync(ctx context.Context, params smodel.ImageEditRequest, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (response smodel.ImageJobResponse, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sImage EditsAsync time: %d", gtime.TimestampMilli()-now)
	}()

	compatImageEditRequest(ctx, &params)

	// 异步编辑仅支持图像URL或file_id, 开启转储时允许base64和文件上传
	needStorage, err := checkAsyncEditImage(params)
	if err != nil {
		logger.Errorf(ctx, "sImage EditsAsync checkAsyncEditImage error: %v", err)
		return response, err
	}

	var inputFilePaths []string
	if needStorage {
		if inputFilePaths, err = convertEditToStorage(ctx, &params); err != nil {
			logger.Errorf(ctx, "sImage EditsAsync convertEditToStorage error: %v", err)
			return response, err
		}
	}

	var (
		mak = &common.MAK{
			Model:              params.Model,
			Endpoint:           consts.ENDPOINT_IMAGE_EDITS,
			FallbackModelAgent: fallbackModelAgent,
			FallbackModel:      fallbackModel,
		}
		retryInfo *mcommon.Retry
		attempt   *common.AttemptLog
	)

	imageId := "image_" + gtrace.GetTraceID(ctx)

	defer func() {

		response.TotalTime = gtime.TimestampMilli() - now
		usage := smodel.Usage{}

		if mak.ReqModel != nil && mak.RealModel != nil {
			if err := grpool.Add(gctx.NeverDone(ctx), func(ctx context.Context) {

				imageReq := smodel.ImageGenerationRequest{
					Prompt:         params.Prompt,
					Background:     params.Background,
					Model:          params.Model,
					N:              params.N,
					Quality:        params.Quality,
					ResponseFormat: params.ResponseFormat,
					Size:           params.Size,
					User:           params.User,
				}

				after := &mcommon.AfterHandler{
					ImageGenerationRequest: imageReq,
					Action:                 consts.ACTION_EDITS,
					IsAsync:                true,
					ImageId:                imageId,
					InputFilePaths:         inputFilePaths,
					RequestData:            util.ConvToMap(gjson.MustEncode(params)),
					Usage:                  &usage,
					Error:                  err,
					RetryInfo:              retryInfo,
					TotalTime:              response.TotalTime,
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

	response = smodel.ImageJobResponse{
		Id:           imageId,
		Object:       "image",
		Model:        mak.ReqModel.Name,
		Status:       "queued",
		Progress:     0,
		CreatedAt:    time.Now().Unix(),
		N:            params.N,
		Quality:      params.Quality,
		Size:         params.Size,
		Prompt:       params.Prompt,
		OutputFormat: params.OutputFormat,
	}

	return response, nil
}

// 校验异步编辑的图像输入, 仅支持图像URL或file_id
// 当开启绘图转储时, 允许base64数据并返回hasBase64=true, 否则base64数据报错
// 始终拒绝上传的文件流
func checkAsyncEditImage(params smodel.ImageEditRequest) (needStorage bool, err error) {

	storageOpen := config.Cfg.ImageStorage.Open

	isBase64 := func(s string) bool {
		return gstr.HasPrefix(s, "data:")
	}

	if len(params.Images) > 0 {
		for _, image := range params.Images {
			if image.FileId != "" {
				continue
			}
			if image.ImageUrl == "" {
				return false, errors.NewError(400, "invalid_request_error", "Async edits only support image url or file_id.", "invalid_request_error", "image")
			}
			if isBase64(image.ImageUrl) {
				if !storageOpen {
					return false, errors.NewError(400, "invalid_request_error", "Async edits only support image url or file_id.", "invalid_request_error", "image")
				}
				needStorage = true
			}
		}
	} else {

		switch v := params.Image.(type) {
		case string:
			if v == "" {
				return false, errors.NewError(400, "invalid_request_error", "Async edits only support image url or file_id.", "invalid_request_error", "image")
			}
			if isBase64(v) {
				if !storageOpen {
					return false, errors.NewError(400, "invalid_request_error", "Async edits only support image url or file_id.", "invalid_request_error", "image")
				}
				needStorage = true
			}
		case []any:
			for _, item := range v {
				s, ok := item.(string)
				if !ok {
					return false, errors.NewError(400, "invalid_request_error", "Async edits only support image url or file_id, file uploads are not supported.", "invalid_request_error", "image")
				}
				if s == "" {
					return false, errors.NewError(400, "invalid_request_error", "Async edits only support image url or file_id.", "invalid_request_error", "image")
				}
				if isBase64(s) {
					if !storageOpen {
						return false, errors.NewError(400, "invalid_request_error", "Async edits only support image url or file_id.", "invalid_request_error", "image")
					}
					needStorage = true
				}
			}
		case []*multipart.FileHeader:
			if !storageOpen {
				return false, errors.NewError(400, "invalid_request_error", "Async edits only support image url or file_id, file uploads are not supported.", "invalid_request_error", "image")
			}
			needStorage = true
		default:
			return false, errors.NewError(400, "invalid_request_error", "Async edits only support image url or file_id, file uploads are not supported.", "invalid_request_error", "image")
		}
	}

	// 校验mask
	if params.Mask != nil {
		switch v := params.Mask.(type) {
		case string:
			if v == "" {
				return false, errors.NewError(400, "invalid_request_error", "Async edits only support mask url or file_id.", "invalid_request_error", "mask")
			}
			if isBase64(v) {
				if !storageOpen {
					return false, errors.NewError(400, "invalid_request_error", "Async edits only support mask url or file_id.", "invalid_request_error", "mask")
				}
				needStorage = true
			}
		case *multipart.FileHeader:
			if !storageOpen {
				return false, errors.NewError(400, "invalid_request_error", "Async edits only support mask url or file_id, file uploads are not supported.", "invalid_request_error", "mask")
			}
			needStorage = true
		case smodel.ImageEditImage:
			if v.FileId == "" {
				if v.ImageUrl == "" {
					return false, errors.NewError(400, "invalid_request_error", "Async edits only support mask url or file_id.", "invalid_request_error", "mask")
				}
				if isBase64(v.ImageUrl) {
					if !storageOpen {
						return false, errors.NewError(400, "invalid_request_error", "Async edits only support mask url or file_id.", "invalid_request_error", "mask")
					}
					needStorage = true
				}
			}
		case map[string]any:
			fileId, _ := v["file_id"].(string)
			imageUrl, _ := v["image_url"].(string)
			if fileId == "" {
				if imageUrl == "" {
					return false, errors.NewError(400, "invalid_request_error", "Async edits only support mask url or file_id.", "invalid_request_error", "mask")
				}
				if isBase64(imageUrl) {
					if !storageOpen {
						return false, errors.NewError(400, "invalid_request_error", "Async edits only support mask url or file_id.", "invalid_request_error", "mask")
					}
					needStorage = true
				}
			}
		default:
			return false, errors.NewError(400, "invalid_request_error", "Async edits only support mask url or file_id.", "invalid_request_error", "mask")
		}
	}

	return needStorage, nil
}

// List
func (s *sImage) List(ctx context.Context, params *v1.ListReq) (response smodel.ImageListResponse, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sImage List time: %d", gtime.TimestampMilli()-now)
	}()

	var (
		mak       = &common.MAK{}
		retryInfo *mcommon.Retry
	)

	defer func() {

		response.TotalTime = gtime.TimestampMilli() - now

		if mak.ReqModel != nil && mak.RealModel != nil {
			if err := grpool.Add(gctx.NeverDone(ctx), func(ctx context.Context) {

				afterHandler := &mcommon.AfterHandler{
					Action:       consts.ACTION_LIST,
					RequestData:  util.ConvToMap(params.ImageListRequest),
					ResponseData: util.ConvToMap(response),
					Error:        err,
					RetryInfo:    retryInfo,
					TotalTime:    response.TotalTime,
				}

				common.FinishAttempt(ctx, now, nil, afterHandler)
				common.AfterHandler(ctx, mak, afterHandler)

			}); err != nil {
				logger.Error(ctx, err)
			}
		}
	}()

	limit := params.Limit

	if limit > 1000 {
		err = errors.NewError(404, "integer_above_max_value", fmt.Sprintf("Invalid 'limit': integer above maximum value. Expected a value <= 1000, but got %d instead.", params.Limit), "invalid_request_error", "limit")
		return response, err
	} else if limit == 0 {
		limit = 1000
	}

	filter := bson.M{
		"creator":    service.Session().GetSecretKey(ctx),
		"status":     bson.M{"$nin": []string{"deleted", "expired"}},
		"created_at": bson.M{"$gt": time.Now().Add(-24 * time.Hour).UnixMilli()},
	}

	if params.After != "" {

		taskImage, err := dao.TaskImage.FindOne(ctx, bson.M{"image_id": params.After, "creator": service.Session().GetSecretKey(ctx)})
		if err != nil {
			if errors.Is(err, mongo.ErrNoDocuments) {
				err = errors.NewError(404, "invalid_request_error", "Image with id '"+params.After+"' not found.", "invalid_request_error", nil)
			}
			logger.Error(ctx, err)
			return response, err
		}

		filter["created_at"] = bson.M{"$lte": taskImage.CreatedAt}

		if params.Order == "asc" {
			filter["created_at"] = bson.M{"$gte": taskImage.CreatedAt}
		}

		filter["_id"] = bson.M{"$ne": taskImage.Id}
	}

	sort := "-created_at"
	if params.Order == "asc" {
		sort = "created_at"
	}

	paging := &db.Paging{
		Page:     1,
		PageSize: limit,
	}

	results, err := dao.TaskImage.FindByPage(ctx, paging, filter, &dao.FindOptions{SortFields: []string{sort}})
	if err != nil {
		logger.Error(ctx, err)
		return response, err
	}

	if len(results) == 0 {
		response = smodel.ImageListResponse{
			Object: "list",
			Data:   make([]smodel.ImageJobResponse, 0),
		}
		return response, nil
	}

	mak.Model = results[0].Model

	if err = mak.InitMAK(ctx); err != nil {
		logger.Error(ctx, err)
		return response, err
	}

	response = smodel.ImageListResponse{
		Object:  "list",
		FirstId: &results[0].ImageId,
		LastId:  &results[len(results)-1].ImageId,
		HasMore: paging.PageCount > 1,
	}

	for _, result := range results {

		// 失败任务的错误信息按 errors.ShieldError 逻辑处理: 屏蔽的错误统一返回未知错误, 不屏蔽的原样返回
		if result.Error != nil {
			result.Error.Code, result.Error.Message = errors.ShieldError(ctx, result.Error.Code, result.Error.Message)
		}

		imageJobResponse := smodel.ImageJobResponse{
			Id:        result.ImageId,
			Object:    "image",
			Model:     result.Model,
			Status:    result.Status,
			Progress:  result.Progress,
			CreatedAt: result.CreatedAt / 1000,
			Size:      result.Size,
			Quality:   result.Quality,
			N:         result.N,
			Prompt:    result.Prompt,
			Error:     result.Error,
		}

		if result.CompletedAt != 0 {
			imageJobResponse.CompletedAt = &result.CompletedAt
		}

		if result.ExpiresAt != 0 {
			imageJobResponse.ExpiresAt = &result.ExpiresAt
		}

		if result.ImageUrl != "" {
			imageJobResponse.ImageUrl = resolveImageUrl(result.ImageUrl)
		}

		if len(result.ImageUrls) > 0 {
			imageJobResponse.ImageUrls = make([]string, 0, len(result.ImageUrls))
			for _, u := range result.ImageUrls {
				imageJobResponse.ImageUrls = append(imageJobResponse.ImageUrls, resolveImageUrl(u))
			}
		}

		response.Data = append(response.Data, imageJobResponse)
	}

	return response, nil
}

// Retrieve
func (s *sImage) Retrieve(ctx context.Context, params smodel.ImageRetrieveRequest) (response smodel.ImageJobResponse, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sImage Retrieve time: %d", gtime.TimestampMilli()-now)
	}()

	var (
		mak       = &common.MAK{}
		retryInfo *mcommon.Retry
	)

	defer func() {

		response.TotalTime = gtime.TimestampMilli() - now

		if mak.ReqModel != nil && mak.RealModel != nil {
			if err := grpool.Add(gctx.NeverDone(ctx), func(ctx context.Context) {

				afterHandler := &mcommon.AfterHandler{
					Action:       consts.ACTION_RETRIEVE,
					ImageId:      params.ImageId,
					RequestData:  util.ConvToMap(params),
					ResponseData: util.ConvToMap(response),
					Error:        err,
					RetryInfo:    retryInfo,
					TotalTime:    response.TotalTime,
				}

				common.FinishAttempt(ctx, now, nil, afterHandler)
				common.AfterHandler(ctx, mak, afterHandler)

			}); err != nil {
				logger.Error(ctx, err)
			}
		}
	}()

	taskImages, err := dao.TaskImage.Find(ctx, bson.M{"image_id": params.ImageId, "creator": service.Session().GetSecretKey(ctx)})
	if err != nil {
		logger.Error(ctx, err)
		return response, err
	}

	taskImage := pickRepresentativeTaskImage(taskImages)
	if taskImage == nil {
		err = errors.NewError(404, "invalid_request_error", "Image with id '"+params.ImageId+"' not found.", "invalid_request_error", nil)
		logger.Error(ctx, err)
		return response, err
	}

	mak.Model = taskImage.Model

	if err = mak.InitMAK(ctx); err != nil {
		logger.Error(ctx, err)
		return response, err
	}

	// 失败任务的错误信息按 errors.ShieldError 逻辑处理: 屏蔽的错误统一返回未知错误, 不屏蔽的原样返回
	if taskImage.Error != nil {
		taskImage.Error.Code, taskImage.Error.Message = errors.ShieldError(ctx, taskImage.Error.Code, taskImage.Error.Message)
	}

	response = smodel.ImageJobResponse{
		Id:        taskImage.ImageId,
		Object:    "image",
		Model:     taskImage.Model,
		Status:    taskImage.Status,
		Progress:  taskImage.Progress,
		CreatedAt: taskImage.CreatedAt / 1000,
		Size:      taskImage.Size,
		Quality:   taskImage.Quality,
		N:         taskImage.N,
		Prompt:    taskImage.Prompt,
		Error:     taskImage.Error,
	}

	if taskImage.CompletedAt != 0 {
		response.CompletedAt = &taskImage.CompletedAt
	}

	if taskImage.ExpiresAt != 0 {
		response.ExpiresAt = &taskImage.ExpiresAt
	}

	if taskImage.ImageUrl != "" {
		response.ImageUrl = resolveImageUrl(taskImage.ImageUrl)
	}

	if len(taskImage.ImageUrls) > 0 {
		response.ImageUrls = make([]string, 0, len(taskImage.ImageUrls))
		for _, u := range taskImage.ImageUrls {
			response.ImageUrls = append(response.ImageUrls, resolveImageUrl(u))
		}
	}

	return response, nil
}

// Delete
func (s *sImage) Delete(ctx context.Context, params *v1.DeleteReq) (response smodel.ImageJobResponse, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sImage Delete time: %d", gtime.TimestampMilli()-now)
	}()

	var (
		mak       = &common.MAK{}
		retryInfo *mcommon.Retry
	)

	defer func() {

		response.TotalTime = gtime.TimestampMilli() - now

		if mak.ReqModel != nil && mak.RealModel != nil {
			if err := grpool.Add(gctx.NeverDone(ctx), func(ctx context.Context) {

				afterHandler := &mcommon.AfterHandler{
					Action:       consts.ACTION_DELETE,
					ImageId:      params.ImageId,
					RequestData:  util.ConvToMap(params.ImageDeleteRequest),
					ResponseData: util.ConvToMap(response),
					Error:        err,
					RetryInfo:    retryInfo,
					TotalTime:    response.TotalTime,
				}

				common.FinishAttempt(ctx, now, nil, afterHandler)
				common.AfterHandler(ctx, mak, afterHandler)

			}); err != nil {
				logger.Error(ctx, err)
			}
		}
	}()

	taskImages, err := dao.TaskImage.Find(ctx, bson.M{"image_id": params.ImageId, "creator": service.Session().GetSecretKey(ctx)})
	if err != nil {
		logger.Error(ctx, err)
		return response, err
	}

	taskImage := pickRepresentativeTaskImage(taskImages)
	if taskImage == nil {
		err = errors.NewError(404, "invalid_request_error", "Image with id '"+params.ImageId+"' not found.", "invalid_request_error", nil)
		logger.Error(ctx, err)
		return response, err
	}

	mak.Model = taskImage.Model

	if err = mak.InitMAK(ctx); err != nil {
		logger.Error(ctx, err)
		return response, err
	}

	// 同一 image_id 只要有进行中的任务, 整体拒绝删除
	for _, t := range taskImages {
		if t.Status == "in_progress" {
			err = errors.NewError(409, "invalid_request_error", "Image with id '"+params.ImageId+"' is in progress and cannot be deleted.", "invalid_request_error", nil)
			logger.Error(ctx, err)
			return response, err
		}
	}

	// 删除同一 image_id 的全部记录: 清理已落盘文件并置为 deleted
	for _, t := range taskImages {

		if t.Status == "deleted" {
			continue
		}

		if config.Cfg.ImageTask.IsEnableStorage && t.FilePath != "" {
			if err := gfile.RemoveFile(t.FilePath); err != nil {
				logger.Error(ctx, err)
			}
		}

		if config.Cfg.ImageTask.IsEnableStorage && len(t.FilePaths) > 0 {
			for _, fp := range t.FilePaths {
				if fp != "" && fp != t.FilePath {
					if err := gfile.RemoveFile(fp); err != nil {
						logger.Error(ctx, err)
					}
				}
			}
		}

		// 清理输入文件(异步任务base64转储)
		for _, fp := range t.InputFilePaths {
			if fp != "" {
				if err := gfile.RemoveFile(fp); err != nil {
					logger.Error(ctx, err)
				}
			}
		}

		if err := dao.TaskImage.UpdateById(ctx, t.Id, bson.M{"status": "deleted"}); err != nil {
			logger.Error(ctx, err)
		}
	}

	// 失败任务的错误信息按 errors.ShieldError 逻辑处理: 屏蔽的错误统一返回未知错误, 不屏蔽的原样返回
	if taskImage.Error != nil {
		taskImage.Error.Code, taskImage.Error.Message = errors.ShieldError(ctx, taskImage.Error.Code, taskImage.Error.Message)
	}

	response = smodel.ImageJobResponse{
		Id:        taskImage.ImageId,
		Object:    "image.deleted",
		Model:     taskImage.Model,
		Status:    "deleted",
		Progress:  taskImage.Progress,
		CreatedAt: taskImage.CreatedAt / 1000,
		Size:      taskImage.Size,
		Quality:   taskImage.Quality,
		N:         taskImage.N,
		Prompt:    taskImage.Prompt,
		Error:     taskImage.Error,
		Deleted:   true,
	}

	if taskImage.CompletedAt != 0 {
		response.CompletedAt = &taskImage.CompletedAt
	}

	if taskImage.ExpiresAt != 0 {
		response.ExpiresAt = &taskImage.ExpiresAt
	}

	return response, nil
}

// Content
func (s *sImage) Content(ctx context.Context, params *v1.ContentReq) (response smodel.ImageContentResponse, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sImage Content time: %d", gtime.TimestampMilli()-now)
	}()

	var (
		mak       = &common.MAK{}
		retryInfo *mcommon.Retry
	)

	defer func() {

		if response.TotalTime == 0 {
			response.TotalTime = gtime.TimestampMilli() - now
		}

		if mak.ReqModel != nil && mak.RealModel != nil {
			if err := grpool.Add(gctx.NeverDone(ctx), func(ctx context.Context) {

				afterHandler := &mcommon.AfterHandler{
					Action:      consts.ACTION_CONTENT,
					ImageId:     params.ImageId,
					RequestData: util.ConvToMap(params.ImageContentRequest),
					Error:       err,
					RetryInfo:   retryInfo,
					TotalTime:   response.TotalTime,
				}

				common.FinishAttempt(ctx, now, nil, afterHandler)
				common.AfterHandler(ctx, mak, afterHandler)

			}); err != nil {
				logger.Error(ctx, err)
			}
		}
	}()

	taskImages, err := dao.TaskImage.Find(ctx, bson.M{"image_id": params.ImageId, "creator": service.Session().GetSecretKey(ctx)})
	if err != nil {
		logger.Error(ctx, err)
		return response, err
	}

	taskImage := pickRepresentativeTaskImage(taskImages)
	if taskImage == nil {
		err = errors.NewError(404, "invalid_request_error", "Image with id '"+params.ImageId+"' not found.", "invalid_request_error", nil)
		logger.Error(ctx, err)
		return response, err
	}

	if taskImage.Status != "completed" {
		err = errors.NewError(404, "invalid_request_error", "Image is not ready yet, use GET /v1/images/generations/{image_id} to check status.", "invalid_request_error", nil)
		return response, err
	}

	mak.Model = taskImage.Model

	if err = mak.InitMAK(ctx); err != nil {
		logger.Error(ctx, err)
		return response, err
	}

	if config.Cfg.ImageTask.IsEnableStorage {

		// 优先使用FilePaths按Index取对应文件, 兼容历史数据回退到FilePath
		var targetPath string
		if len(taskImage.FilePaths) > 0 {
			index := params.Index
			if index < 0 || index >= len(taskImage.FilePaths) {
				index = 0
			}
			targetPath = taskImage.FilePaths[index]
		} else if taskImage.FilePath != "" {
			targetPath = taskImage.FilePath
		}

		if targetPath != "" {
			if bytes := gfile.GetBytes(targetPath); bytes != nil {
				response = smodel.ImageContentResponse{Data: bytes}
				return response, nil
			}
		}
	}

	return response, nil
}

// 返回任务状态的排序权重, 数值越小优先级越高
func statusPriority(status string) int {
	switch status {
	case "completed":
		return 0
	case "in_progress":
		return 1
	case "queued":
		return 2
	case "failed":
		return 3
	case "expired":
		return 4
	case "deleted":
		return 5
	default:
		return 6
	}
}

// 返回同状态下的排序键, 越小越靠前
// 已完成按 completed_at 升序(为 0 视为异常, 排到最后), 取最早完成的一条;
// 其余状态按 created_at 降序(取负), 取最新创建的一条: 同一 image_id 多次重试/重新生成会产生多条同状态记录, 失败等非完成态应以最后一次尝试为准, 避免返回过早的陈旧记录
func taskImageOrderKey(t *entity.TaskImage) int64 {
	if t.Status == "completed" {
		if t.CompletedAt == 0 {
			return math.MaxInt64
		}
		return t.CompletedAt
	}
	return -t.CreatedAt
}

// 从同一 image_id 的多条记录中选出代表记录
// 优先级: completed > in_progress > queued > failed > expired > deleted
// 同状态下: 已完成取最早完成的一条, 其余取最新创建的一条; 无记录时返回 nil
func pickRepresentativeTaskImage(taskImages []*entity.TaskImage) *entity.TaskImage {

	var best *entity.TaskImage

	for _, t := range taskImages {

		if best == nil {
			best = t
			continue
		}

		pt, pb := statusPriority(t.Status), statusPriority(best.Status)
		if pt < pb || (pt == pb && taskImageOrderKey(t) < taskImageOrderKey(best)) {
			best = t
		}
	}

	return best
}

// 为相对路径的图像URL添加StorageBaseUrl前缀
func buildStorageUrl(imageUrl string) string {
	if imageUrl == "" {
		return ""
	}
	if config.Cfg.ImageTask.StorageBaseUrl != "" {
		if gstr.HasSuffix(config.Cfg.ImageTask.StorageBaseUrl, "/") {
			imageUrl = gstr.TrimLeftStr(imageUrl, "/")
		} else if !gstr.HasPrefix(imageUrl, "/") {
			imageUrl = "/" + imageUrl
		}
	}
	return config.Cfg.ImageTask.StorageBaseUrl + imageUrl
}

// 根据是否开启转储决定图片对外地址
// 开启转储: 图片落在本地, 拼接 StorageBaseUrl 前缀
// 未开启转储: 图片由上游托管, image_url 存的即上游完整地址, 原样返回, 不再拼本地前缀
func resolveImageUrl(imageUrl string) string {

	if imageUrl == "" {
		return ""
	}

	if config.Cfg.ImageTask.IsEnableStorage {
		return common.ReplaceImageUrl(buildStorageUrl(imageUrl))
	}

	return common.ReplaceImageUrl(imageUrl)
}

// 同步转储图片到本地存储, 改写response中图片的访问地址, 返回与response.Data等长的文件路径列表及过期时间
func saveImageStorage(ctx context.Context, response *smodel.ImageResponse, outputFormat string, responseFormat string) (filePaths []string, expiresAt int64) {

	common.ReplaceImageResponseUrls(response)

	if config.Cfg.ImageStorage == nil || !config.Cfg.ImageStorage.Open || len(response.Data) == 0 {
		return nil, 0
	}

	storageDir := config.Cfg.ImageStorage.StorageDir
	if storageDir == "" {
		storageDir = "./resource/public/image/"
	} else if !gstr.HasSuffix(storageDir, "/") {
		storageDir = storageDir + "/"
	}

	if outputFormat == "" {
		outputFormat = "png"
	}

	traceId := gtrace.GetTraceID(ctx)
	filePaths = make([]string, len(response.Data))
	hasStored := false

	// 命中原始名单(RawUserIds/RawKeys)时视同 IsReturnBase64=true: 仍落盘并按 URL 记日志, 但回传体保留 base64
	isRaw := isImageStorageRaw(ctx)

	needReturnB64 := config.Cfg.ImageStorage.IsReturnBase64 || isRaw || (responseFormat != "" && responseFormat != "url")

	for i := range response.Data {

		imageData := response.Data[i]
		var imageBytes []byte

		if len(imageData.B64Json) > 0 {
			if decoded, err := base64.StdEncoding.DecodeString(imageData.B64Json); err == nil {
				imageBytes = decoded
			} else {
				logger.Error(ctx, err)
			}
		} else if len(imageData.Url) > 0 {

			if gstr.HasPrefix(imageData.Url, "data:") {

				if decoded, err := decodeDataURI(imageData.Url); err == nil {
					imageBytes = decoded
				} else {
					logger.Error(ctx, err)
				}

			} else if gstr.HasPrefix(imageData.Url, "http") {

				timeout := config.Cfg.ImageStorage.DownloadTimeout * time.Second
				if timeout <= 0 {
					timeout = config.Cfg.Base.ShortTimeout * time.Second
				}

				if body, _, err := downloadImage(ctx, imageData.Url, timeout); err != nil {
					logger.Error(ctx, err)
					response.Data[i].Url = ""
				} else {
					imageBytes = body
				}
			}
		}

		if imageBytes == nil {
			continue
		}

		// 上游只返回 url 时, 用下载到的图片补齐 b64_json, 再按 needReturnB64 决定是否回传
		if response.Data[i].B64Json == "" && needReturnB64 {
			response.Data[i].B64Json = base64.StdEncoding.EncodeToString(imageBytes)
		}

		fileName := fmt.Sprintf("%s%d.%s", traceId, i, outputFormat)

		if err := gfile.PutBytes(storageDir+fileName, imageBytes); err != nil {
			logger.Error(ctx, err)
			continue
		}

		var imageUrl string
		if gstr.HasPrefix(storageDir, "./resource/public/") {
			imageUrl = "/public/" + gstr.TrimLeftStr(storageDir, "./resource/public/") + fileName
		} else if config.Cfg.ImageStorage.StorageBaseUrl == "" {
			imageUrl = "/open/image/" + fileName
		} else {
			imageUrl = fileName
		}

		if config.Cfg.ImageStorage.StorageBaseUrl != "" {
			if gstr.HasSuffix(config.Cfg.ImageStorage.StorageBaseUrl, "/") {
				imageUrl = gstr.TrimLeftStr(imageUrl, "/")
			} else if !gstr.HasPrefix(imageUrl, "/") {
				imageUrl = "/" + imageUrl
			}
			imageUrl = config.Cfg.ImageStorage.StorageBaseUrl + imageUrl
		}

		response.Data[i].Url = imageUrl
		filePaths[i] = storageDir + fileName
		hasStored = true
	}

	if !hasStored {
		common.ReplaceImageResponseUrls(response)
		return nil, 0
	}

	if config.Cfg.ImageStorage.StorageExpiresAt > 0 {
		expiresAt = gtime.NewFromTimeStamp(gtime.TimestampMilli() / 1000).Add(config.Cfg.ImageStorage.StorageExpiresAt * time.Minute).Unix()
	}

	if !needReturnB64 {
		for i := range response.Data {
			response.Data[i].B64Json = ""
		}
	}

	common.ReplaceImageResponseUrls(response)

	return filePaths, expiresAt
}

// 将异步任务请求中的base64数据和上传文件转储为本地文件, 替换为可访问的URL, 返回转储后的文件路径列表
func convertToStorage(ctx context.Context, params *smodel.ImageGenerationRequest) (inputFilePaths []string, err error) {

	storeFuncs := makeStoreFuncs(ctx)

	// 处理 Images 字段
	if len(params.Images) > 0 {
		for i, image := range params.Images {
			if image.FileId != "" || !storeFuncs.isBase64(image.ImageUrl) {
				continue
			}
			imageUrl, filePath, err := storeFuncs.storeBase64(image.ImageUrl)
			if err != nil {
				logger.Errorf(ctx, "sImage convertToStorage images[%d] error: %v", i, err)
				return inputFilePaths, err
			}
			params.Images[i].ImageUrl = imageUrl
			inputFilePaths = append(inputFilePaths, filePath)
		}
	}

	// 处理 Image 字段
	fps, err := convertImageField(ctx, &params.Image, storeFuncs)
	if err != nil {
		return inputFilePaths, err
	}
	inputFilePaths = append(inputFilePaths, fps...)

	return inputFilePaths, nil
}

// 将异步编辑请求中的base64数据和上传文件转储为本地文件, 替换为可访问的URL, 返回转储后的文件路径列表
func convertEditToStorage(ctx context.Context, params *smodel.ImageEditRequest) (inputFilePaths []string, err error) {

	storeFuncs := makeStoreFuncs(ctx)

	// 处理 Images 字段
	if len(params.Images) > 0 {
		for i, image := range params.Images {
			if image.FileId != "" || !storeFuncs.isBase64(image.ImageUrl) {
				continue
			}
			imageUrl, filePath, err := storeFuncs.storeBase64(image.ImageUrl)
			if err != nil {
				logger.Errorf(ctx, "sImage convertEditToStorage images[%d] error: %v", i, err)
				return inputFilePaths, err
			}
			params.Images[i].ImageUrl = imageUrl
			inputFilePaths = append(inputFilePaths, filePath)
		}
	}

	// 处理 Image 字段
	fps, err := convertImageField(ctx, &params.Image, storeFuncs)
	if err != nil {
		return inputFilePaths, err
	}
	inputFilePaths = append(inputFilePaths, fps...)

	// 处理 Mask 字段
	if params.Mask != nil {
		switch v := params.Mask.(type) {
		case string:
			if storeFuncs.isBase64(v) {
				imageUrl, filePath, err := storeFuncs.storeBase64(v)
				if err != nil {
					logger.Errorf(ctx, "sImage convertEditToStorage mask error: %v", err)
					return inputFilePaths, err
				}
				params.Mask = imageUrl
				inputFilePaths = append(inputFilePaths, filePath)
			}
		case *multipart.FileHeader:
			imageUrl, filePath, err := storeFuncs.storeFile(v)
			if err != nil {
				logger.Errorf(ctx, "sImage convertEditToStorage mask file error: %v", err)
				return inputFilePaths, err
			}
			params.Mask = imageUrl
			inputFilePaths = append(inputFilePaths, filePath)
		case smodel.ImageEditImage:
			if v.FileId == "" && storeFuncs.isBase64(v.ImageUrl) {
				imageUrl, filePath, err := storeFuncs.storeBase64(v.ImageUrl)
				if err != nil {
					logger.Errorf(ctx, "sImage convertEditToStorage mask error: %v", err)
					return inputFilePaths, err
				}
				v.ImageUrl = imageUrl
				params.Mask = v
				inputFilePaths = append(inputFilePaths, filePath)
			}
		case map[string]any:
			imageUrl, _ := v["image_url"].(string)
			fileId, _ := v["file_id"].(string)
			if fileId == "" && storeFuncs.isBase64(imageUrl) {
				newUrl, filePath, err := storeFuncs.storeBase64(imageUrl)
				if err != nil {
					logger.Errorf(ctx, "sImage convertEditToStorage mask error: %v", err)
					return inputFilePaths, err
				}
				v["image_url"] = newUrl
				params.Mask = v
				inputFilePaths = append(inputFilePaths, filePath)
			}
		}
	}

	return inputFilePaths, nil
}

type storeFuncsT struct {
	storeBase64 func(string) (string, string, error)
	storeFile   func(*multipart.FileHeader) (string, string, error)
	isBase64    func(string) bool
}

// 创建转储辅助函数
func makeStoreFuncs(ctx context.Context) storeFuncsT {

	storageDir := config.Cfg.ImageStorage.StorageDir
	if storageDir == "" {
		storageDir = "./resource/public/image/"
	} else if !gstr.HasSuffix(storageDir, "/") {
		storageDir = storageDir + "/"
	}

	traceId := gtrace.GetTraceID(ctx)
	idx := 0

	buildUrl := func(fileName string) string {
		var imageUrl string
		if gstr.HasPrefix(storageDir, "./resource/public/") {
			imageUrl = "/public/" + gstr.TrimLeftStr(storageDir, "./resource/public/") + fileName
		} else if config.Cfg.ImageStorage.StorageBaseUrl == "" {
			imageUrl = "/open/image/" + fileName
		} else {
			imageUrl = fileName
		}

		if config.Cfg.ImageStorage.StorageBaseUrl != "" {
			if gstr.HasSuffix(config.Cfg.ImageStorage.StorageBaseUrl, "/") {
				imageUrl = gstr.TrimLeftStr(imageUrl, "/")
			} else if !gstr.HasPrefix(imageUrl, "/") {
				imageUrl = "/" + imageUrl
			}
			imageUrl = config.Cfg.ImageStorage.StorageBaseUrl + imageUrl
		}

		return imageUrl
	}

	storeBytes := func(data []byte, ext string) (string, string, error) {
		fileName := fmt.Sprintf("%s_input_%d%s", traceId, idx, ext)
		idx++

		filePath := storageDir + fileName
		if err := gfile.PutBytes(filePath, data); err != nil {
			return "", "", err
		}

		return buildUrl(fileName), filePath, nil
	}

	return storeFuncsT{
		storeBase64: func(dataUri string) (string, string, error) {
			decoded, err := decodeDataURI(dataUri)
			if err != nil {
				return "", "", err
			}
			return storeBytes(decoded, ".png")
		},
		storeFile: func(fh *multipart.FileHeader) (string, string, error) {
			f, err := fh.Open()
			if err != nil {
				return "", "", err
			}
			defer f.Close()

			data, err := io.ReadAll(f)
			if err != nil {
				return "", "", err
			}

			ext := gfile.Ext(fh.Filename)
			if ext == "" {
				ext = ".png"
			}

			return storeBytes(data, ext)
		},
		isBase64: func(s string) bool {
			return gstr.HasPrefix(s, "data:")
		},
	}
}

// 处理 Image 字段(any类型)中的base64数据和上传文件转储
func convertImageField(ctx context.Context, image *any, sf storeFuncsT) ([]string, error) {

	if *image == nil {
		return nil, nil
	}

	var inputFilePaths []string

	switch v := (*image).(type) {
	case string:
		if sf.isBase64(v) {
			imageUrl, filePath, err := sf.storeBase64(v)
			if err != nil {
				logger.Errorf(ctx, "sImage convertImageField image error: %v", err)
				return nil, err
			}
			*image = imageUrl
			inputFilePaths = append(inputFilePaths, filePath)
		}
	case []any:
		for i, item := range v {
			s, ok := item.(string)
			if !ok || !sf.isBase64(s) {
				continue
			}
			imageUrl, filePath, err := sf.storeBase64(s)
			if err != nil {
				logger.Errorf(ctx, "sImage convertImageField image[%d] error: %v", i, err)
				return nil, err
			}
			v[i] = imageUrl
			inputFilePaths = append(inputFilePaths, filePath)
		}
		*image = v
	case []*multipart.FileHeader:
		var urls []any
		for i, fh := range v {
			imageUrl, filePath, err := sf.storeFile(fh)
			if err != nil {
				logger.Errorf(ctx, "sImage convertImageField file[%d] error: %v", i, err)
				return nil, err
			}
			urls = append(urls, imageUrl)
			inputFilePaths = append(inputFilePaths, filePath)
		}
		*image = urls
	}

	return inputFilePaths, nil
}

// 通过URL下载图像字节数据, 下载失败或内容为空时按配置重试
func downloadImage(ctx context.Context, imageUrl string, timeout time.Duration, retry ...int) ([]byte, http.Header, error) {

	restore := sutil.PreserveUpstreamRequestIds(ctx)
	defer restore()

	body, respHeader, err := sutil.HttpGet(ctx, imageUrl, nil, nil, nil, timeout, config.Cfg.Http.ProxyUrl, nil)
	if err == nil && len(body) > 0 {
		return body, respHeader, nil
	}

	if err != nil {
		logger.Errorf(ctx, "sImage downloadImage url: %s, error: %v", imageUrl, err)
	} else {
		err = errors.New("downloaded image content is empty")
		logger.Errorf(ctx, "sImage downloadImage url: %s, empty content", imageUrl)
	}

	retryCount := config.Cfg.ImageStorage.RetryCount
	if retryCount < 0 {
		retryCount = 0
	}

	if len(retry) == retryCount {
		return nil, nil, err
	}

	retry = append(retry, 1)

	time.Sleep(time.Duration(len(retry)*5) * time.Second)

	logger.Infof(ctx, "sImage downloadImage retry: %d, url: %s", len(retry), imageUrl)

	return downloadImage(ctx, imageUrl, timeout, retry...)
}

// 解析 data URI(形如 data:[<mediatype>][;base64],<data>), 返回解码后的字节数据
// 兼容任意图片格式(png/jpeg/webp/gif等)及可选的 charset、base64 标记, 不再硬编码具体 MIME 类型
func decodeDataURI(dataURI string) ([]byte, error) {

	// 必须以 data: 开头, 且包含分隔数据的逗号
	if !gstr.HasPrefix(dataURI, "data:") {
		return nil, errors.New("invalid data uri: missing data: prefix")
	}

	idx := gstr.Pos(dataURI, ",")
	if idx < 0 {
		return nil, errors.New("invalid data uri: missing comma separator")
	}

	meta := dataURI[len("data:"):idx]
	payload := dataURI[idx+1:]

	// meta 形如 image/png;base64 或 image/jpeg 或 ;base64, 末段为 base64 时按 base64 解码, 否则按 URL 编码解码
	if gstr.HasSuffix(gstr.ToLower(meta), "base64") {
		return base64.StdEncoding.DecodeString(payload)
	}

	// 非 base64 的 data URI 为百分号编码的原始数据
	decoded, err := url.QueryUnescape(payload)
	if err != nil {
		return nil, err
	}

	return []byte(decoded), nil
}

// 判断当前请求是否命中"返回原始 base64"名单(按用户ID或用户请求密钥 sk- 匹配).
// 命中后转储照常(落盘/记 URL), 仅回传体保留 base64 不替换为 URL.
func isImageStorageRaw(ctx context.Context) bool {

	if config.Cfg.ImageStorage == nil {
		return false
	}

	// 按用户ID匹配
	if len(config.Cfg.ImageStorage.RawUserIds) > 0 {
		if slices.Contains(config.Cfg.ImageStorage.RawUserIds, service.Session().GetUserId(ctx)) {
			return true
		}
	}

	// 按用户请求密钥(sk-)匹配
	if len(config.Cfg.ImageStorage.RawKeys) > 0 {
		if slices.Contains(config.Cfg.ImageStorage.RawKeys, service.Session().GetSecretKey(ctx)) {
			return true
		}
	}

	return false
}

// 兼容用户将 images 传成字符串或字符串数组的写法, 转成上游需要的 [{image_url: url}] 对象格式
func compatImagesField(data []byte) []byte {

	if len(data) == 0 {
		return data
	}

	j := gjson.New(data)
	if j == nil || j.IsNil() || !j.Contains("images") {
		return data
	}

	converted, ok := convertImagesToImageUrlObjects(j.Get("images").Interface())
	if !ok {
		return data
	}

	if err := j.Set("images", converted); err != nil {
		return data
	}

	return j.MustToJson()
}

func compatImageEditRequest(ctx context.Context, params *smodel.ImageEditRequest) {

	req := g.RequestFromCtx(ctx)
	if req == nil || gstr.Contains(req.Header.Get("Content-Type"), "multipart/form-data") {
		return
	}

	var tmp smodel.ImageEditRequest
	if err := gjson.Unmarshal(compatImagesField(req.GetBody()), &tmp); err != nil {
		return
	}

	if len(tmp.Images) > 0 {
		params.Images = tmp.Images
	}
}

func convertImagesToImageUrlObjects(raw any) ([]map[string]any, bool) {

	switch v := raw.(type) {
	case string:
		if v == "" {
			return nil, false
		}
		return []map[string]any{{"image_url": v}}, true
	case []string:
		if len(v) == 0 {
			return nil, false
		}
		converted := make([]map[string]any, 0, len(v))
		for _, imageUrl := range v {
			if imageUrl == "" {
				continue
			}
			converted = append(converted, map[string]any{"image_url": imageUrl})
		}
		if len(converted) == 0 {
			return nil, false
		}
		return converted, true
	case []any:
		converted := make([]map[string]any, 0, len(v))
		changed := false
		for _, item := range v {
			switch iv := item.(type) {
			case string:
				if iv == "" {
					continue
				}
				converted = append(converted, map[string]any{"image_url": iv})
				changed = true
			case map[string]any:
				converted = append(converted, iv)
			default:
				return nil, false
			}
		}
		if !changed {
			return nil, false
		}
		return converted, true
	default:
		return nil, false
	}
}
