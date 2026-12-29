package common

import (
	"context"
	"fmt"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/gtrace"
	"github.com/gogf/gf/v2/os/gctx"
	"github.com/gogf/gf/v2/os/grpool"
	"github.com/gogf/gf/v2/util/gconv"
	"github.com/iimeta/fastapi/v2/internal/config"
	"github.com/iimeta/fastapi/v2/internal/consts"
	"github.com/iimeta/fastapi/v2/internal/dao"
	"github.com/iimeta/fastapi/v2/internal/model"
	mcommon "github.com/iimeta/fastapi/v2/internal/model/common"
	"github.com/iimeta/fastapi/v2/internal/model/do"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/logger"
	"github.com/iimeta/fastapi/v2/utility/redis"
)

// 前置处理器
func BeforeHandler(ctx context.Context, before *mcommon.BeforeHandler) {
}

// 后置处理器
func AfterHandler(ctx context.Context, mak *MAK, after *mcommon.AfterHandler) {

	defer func() {

		if after.RetryInfo != nil {
			return // 重试中间状态不记录
		}

		if IsTypeSafeRequestError(after.Error) {
			return // 客户端请求错误与渠道无关
		}

		status := 1
		if after.Error != nil {
			status = -1
		}

		// 记录智能检查计数
		recordSmartHealthCheck(ctx, mak, status)

		// 记录会话保持
		handleSessionKeep(ctx, mak, after)
	}()

	if after.IsFile {
		fileHandler(ctx, mak, after)
		return
	} else if after.IsBatch {
		batchHandler(ctx, mak, after)
		return
	} else if after.AudioUsage != nil {
		audioHandler(ctx, mak, after)
		return
	}

	// 不论模型类型如何配置, 都按通用请求计费和记录日志
	if after.Action == consts.ACTION_SYSTEMONE {
		generalHandler(ctx, mak, after)
		return
	}

	switch mak.ReqModel.Type {
	case 1, 100, 101, 102, 7, 103:
		textHandler(ctx, mak, after)
	case 2, 3, 4:
		imageHandler(ctx, mak, after)
	case 5, 6:
		audioHandler(ctx, mak, after)
	case 8:
		videoHandler(ctx, mak, after)
	default:
		generalHandler(ctx, mak, after)
	}
}

func textHandler(ctx context.Context, mak *MAK, after *mcommon.AfterHandler) {

	if after.RetryInfo == nil && (after.Error == nil || IsBillableAborted(after.Error, after.Usage)) {

		if after.ServiceTier == "" {
			after.ServiceTier = after.ChatCompletionRes.ServiceTier
			if after.ServiceTier == "" {
				after.ServiceTier = after.ChatCompletionReq.ServiceTier
			}
		}

		billingData := &mcommon.BillingData{
			ChatCompletionRequest: after.ChatCompletionReq,
			EmbeddingRequest:      after.EmbeddingReq,
			ModerationRequest:     after.ModerationReq,
			Completion:            after.Completion,
			ServiceTier:           after.ServiceTier,
			Usage:                 after.Usage,
			IsAborted:             IsBillableAborted(after.Error, after.Usage),
		}

		if billingData.Completion == "" && len(after.ChatCompletionRes.Choices) > 0 && after.ChatCompletionRes.Choices[0].Message != nil {
			if mak.RealModel.Type == 102 && after.ChatCompletionRes.Choices[0].Message.Audio != nil {
				billingData.Completion = after.ChatCompletionRes.Choices[0].Message.Audio.Transcript
			} else {
				for _, choice := range after.ChatCompletionRes.Choices {
					billingData.Completion += gconv.String(choice.Message.Content)
					billingData.Completion += gconv.String(choice.Message.ToolCalls)
				}
			}
		}

		// 计算花费
		after.Spend = Billing(ctx, mak, billingData)

		if !after.IsSmartMatch {
			if err := grpool.Add(gctx.NeverDone(ctx), func(ctx context.Context) {
				// 记录花费
				if err := RecordSpend(ctx, after.Spend, mak); err != nil {
					logger.Error(ctx, err)
					panic(err)
				}
			}); err != nil {
				logger.Error(ctx, err)
			}
		}
	}

	completionsRes := &model.CompletionsRes{
		Completion:   after.Completion,
		MsgId:        resolveTextMsgId(after),
		Error:        after.Error,
		ConnTime:     after.ConnTime,
		Duration:     after.Duration,
		TotalTime:    after.TotalTime,
		InternalTime: after.InternalTime,
		EnterTime:    after.EnterTime,
		RequestIds:   after.RequestIds,
	}

	if completionsRes.Completion == "" && after.RetryInfo == nil && len(after.ChatCompletionRes.Choices) > 0 && after.ChatCompletionRes.Choices[0].Message != nil {
		if mak.RealModel.Type == 102 && after.ChatCompletionRes.Choices[0].Message.Audio != nil {
			completionsRes.Completion = after.ChatCompletionRes.Choices[0].Message.Audio.Transcript
		} else {
			if len(after.ChatCompletionRes.Choices) > 1 {
				for i, choice := range after.ChatCompletionRes.Choices {

					if choice.Message.Content != nil {
						completionsRes.Completion += fmt.Sprintf("index: %d\ncontent: %s\n\n", i, gconv.String(choice.Message.Content))
					}

					if choice.Message.ToolCalls != nil {
						completionsRes.Completion += fmt.Sprintf("index: %d\ntool_calls: %s\n\n", i, gconv.String(choice.Message.ToolCalls))
					}
				}
			} else {

				if after.ChatCompletionRes.Choices[0].Message.ReasoningContent != nil {
					completionsRes.Completion = gconv.String(after.ChatCompletionRes.Choices[0].Message.ReasoningContent)
				}

				completionsRes.Completion += gconv.String(after.ChatCompletionRes.Choices[0].Message.Content)

				if after.ChatCompletionRes.Choices[0].Message.ToolCalls != nil {
					completionsRes.Completion += fmt.Sprintf("\ntool_calls: %s", gconv.String(after.ChatCompletionRes.Choices[0].Message.ToolCalls))
				}
			}
		}
	}

	if after.Spend.ModelTimeRule == nil && mak.ReqModel != nil {
		after.Spend.ModelTimeRule = MatchTimeRule(ctx, mak.ReqModel.TimeRules)
	}

	if after.Spend.GroupId == "" && mak.Group != nil {
		after.Spend.GroupId = mak.Group.Id
		after.Spend.GroupName = mak.Group.Name
		after.Spend.GroupTimeRule = MatchTimeRule(ctx, mak.Group.TimeRules, mak.ReqModel)
	}

	service.Log().Text(ctx, model.LogText{
		ReqModel:           mak.ReqModel,
		RealModel:          mak.RealModel,
		ModelAgent:         mak.ModelAgent,
		FallbackModelAgent: mak.FallbackModelAgent,
		FallbackModel:      mak.FallbackModel,
		Key:                mak.Key,
		Action:             after.Action,
		CompletionsReq:     &after.ChatCompletionReq,
		CompletionsRes:     completionsRes,
		RetryInfo:          after.RetryInfo,
		Spend:              after.Spend,
		IsSmartMatch:       after.IsSmartMatch,
	})
}

func imageHandler(ctx context.Context, mak *MAK, after *mcommon.AfterHandler) {

	// 流式生图已返回最终图像, 超时中止也需计费
	isBillableAborted := IsBillableAborted(after.Error, after.Usage, after.ImageOutputCount > 0)

	if after.RetryInfo == nil && (after.Error == nil || isBillableAborted) {

		billingData := &mcommon.BillingData{
			ImageGenerationRequest: after.ImageGenerationRequest,
			ImageResponse:          &after.ImageResponse,
			ImageOutputCount:       after.ImageOutputCount,
			Usage:                  after.Usage,
			IsAborted:              isBillableAborted,
			IsAsync:                after.IsAsync,
		}

		billingItems := filterImageBillingItems(mak.ReqModel.Pricing.BillingItems, after.ImageGenerationRequest.LayerDecomposition)

		// 计算花费
		after.Spend = Billing(ctx, mak, billingData, billingItems...)

		// 同步生图按实际返回张数计费, 同步修正传入的n, 使日志显示与计费一致
		if !after.IsAsync {
			if n := billedImageCount(after.Spend); n > 0 {
				after.ImageGenerationRequest.N = n
			}
		}

		if (after.IsAsync && (after.Action == consts.ACTION_GENERATIONS || after.Action == consts.ACTION_EDITS)) ||
			(after.Action != "" && (after.Action == consts.ACTION_LIST || after.Action == consts.ACTION_RETRIEVE || after.Action == consts.ACTION_CONTENT || after.Action == consts.ACTION_DELETE)) {
			after.Spend.TotalSpendTokens = 0
		} else {
			if err := grpool.Add(gctx.NeverDone(ctx), func(ctx context.Context) {
				// 记录花费
				if err := RecordSpend(ctx, after.Spend, mak); err != nil {
					logger.Error(ctx, err)
					panic(err)
				}
			}); err != nil {
				logger.Error(ctx, err)
			}
		}

		if after.IsAsync && (after.Action == consts.ACTION_GENERATIONS || after.Action == consts.ACTION_EDITS) {

			taskImage := do.TaskImage{
				TraceId:        gtrace.GetTraceID(ctx),
				UserId:         service.Session().GetUserId(ctx),
				AppId:          service.Session().GetAppId(ctx),
				Model:          mak.ReqModel.Name,
				Action:         after.Action,
				ImageId:        after.ImageId,
				N:              after.ImageGenerationRequest.N,
				Quality:        after.ImageGenerationRequest.Quality,
				Size:           after.ImageGenerationRequest.Size,
				OutputFormat:   after.ImageGenerationRequest.OutputFormat,
				ResponseFormat: after.ImageGenerationRequest.ResponseFormat,
				Prompt:         after.ImageGenerationRequest.Prompt,
				Status:         "queued",
				RequestData:    after.RequestData,
				InputFilePaths: after.InputFilePaths,
				Rid:            service.Session().GetRid(ctx),
				Creator:        service.Session().GetSecretKey(ctx),
			}

			if taskImage.Size == "" && (after.ImageGenerationRequest.Quality != "" || after.ImageGenerationRequest.AspectRatio != "") {
				taskImage.Size = fmt.Sprintf("%s %s", after.ImageGenerationRequest.Quality, after.ImageGenerationRequest.AspectRatio)
			}

			if after.Spend.ImageGeneration != nil && after.Spend.ImageGeneration.Pricing != nil {
				taskImage.Width = after.Spend.ImageGeneration.Pricing.Width
				taskImage.Height = after.Spend.ImageGeneration.Pricing.Height
			} else if w, h := parseSizeWH(after.ImageGenerationRequest.Size); w > 0 && h > 0 {
				taskImage.Width = w
				taskImage.Height = h
			}

			if after.Spend.LayerDecomp != nil && after.Spend.LayerDecomp.Pricing != nil {
				taskImage.Width = after.Spend.LayerDecomp.Pricing.Width
				taskImage.Height = after.Spend.LayerDecomp.Pricing.Height
			}

			if mak.ModelAgent != nil {
				taskImage.ModelAgentId = mak.ModelAgent.Id
				taskImage.ModelAgent = &do.ModelAgent{
					ProviderId: mak.ModelAgent.ProviderId,
					Name:       mak.ModelAgent.Name,
					BaseUrl:    mak.ModelAgent.BaseUrl,
					Path:       mak.ModelAgent.Path,
					Weight:     mak.ModelAgent.Weight,
					Remark:     mak.ModelAgent.Remark,
				}
			}

			if _, err := dao.TaskImage.Insert(ctx, taskImage); err != nil {
				logger.Error(ctx, err)
			}
		}
	}

	imageRes := &model.ImageRes{
		Data:         after.ImageResponse.Data,
		MsgId:        resolveImageMsgId(after),
		ConnTime:     after.ConnTime,
		Duration:     after.Duration,
		TotalTime:    after.TotalTime,
		Error:        after.Error,
		InternalTime: after.InternalTime,
		EnterTime:    after.EnterTime,
		RequestIds:   after.RequestIds,
	}

	if after.Spend.ModelTimeRule == nil && mak.ReqModel != nil {
		after.Spend.ModelTimeRule = MatchTimeRule(ctx, mak.ReqModel.TimeRules)
	}

	if after.Spend.GroupId == "" && mak.Group != nil {
		after.Spend.GroupId = mak.Group.Id
		after.Spend.GroupName = mak.Group.Name
		after.Spend.GroupTimeRule = MatchTimeRule(ctx, mak.Group.TimeRules, mak.ReqModel)
	}

	service.Log().Image(ctx, model.LogImage{
		ReqModel:           mak.ReqModel,
		RealModel:          mak.RealModel,
		ModelAgent:         mak.ModelAgent,
		FallbackModelAgent: mak.FallbackModelAgent,
		FallbackModel:      mak.FallbackModel,
		Key:                mak.Key,
		Action:             after.Action,
		ImageReq:           &after.ImageGenerationRequest,
		ImageRes:           imageRes,
		ImageFilePaths:     after.ImageFilePaths,
		ImageExpiresAt:     after.ImageExpiresAt,
		RetryInfo:          after.RetryInfo,
		Spend:              after.Spend,
	})
}

func audioHandler(ctx context.Context, mak *MAK, after *mcommon.AfterHandler) {

	isBillableAborted := IsBillableAborted(after.Error, after.Usage, after.AudioUsage != nil && after.AudioUsage.HasOutput)

	if after.RetryInfo == nil && (after.Error == nil || isBillableAborted) {

		billingData := &mcommon.BillingData{
			AudioInput:  after.AudioInput,
			AudioMinute: after.AudioMinute,
			AudioUsage:  after.AudioUsage,
			IsAborted:   isBillableAborted,
		}

		// 计算花费
		after.Spend = Billing(ctx, mak, billingData)

		if err := grpool.Add(gctx.NeverDone(ctx), func(ctx context.Context) {
			// 记录花费
			if err := RecordSpend(ctx, after.Spend, mak); err != nil {
				logger.Error(ctx, err)
				panic(err)
			}
		}); err != nil {
			logger.Error(ctx, err)
		}
	}

	audioReq := &model.AudioReq{
		Input: after.AudioInput,
	}

	audioRes := &model.AudioRes{
		Text:         after.AudioText,
		MsgId:        resolveAudioMsgId(after),
		Minute:       after.AudioMinute,
		Usage:        after.AudioUsage,
		Error:        after.Error,
		TotalTime:    after.TotalTime,
		InternalTime: after.InternalTime,
		EnterTime:    after.EnterTime,
		RequestIds:   after.RequestIds,
	}

	if after.Spend.ModelTimeRule == nil && mak.ReqModel != nil {
		after.Spend.ModelTimeRule = MatchTimeRule(ctx, mak.ReqModel.TimeRules)
	}

	if after.Spend.GroupId == "" && mak.Group != nil {
		after.Spend.GroupId = mak.Group.Id
		after.Spend.GroupName = mak.Group.Name
		after.Spend.GroupTimeRule = MatchTimeRule(ctx, mak.Group.TimeRules, mak.ReqModel)
	}

	service.Log().Audio(ctx, model.LogAudio{
		ReqModel:           mak.ReqModel,
		RealModel:          mak.RealModel,
		ModelAgent:         mak.ModelAgent,
		FallbackModelAgent: mak.FallbackModelAgent,
		FallbackModel:      mak.FallbackModel,
		Key:                mak.Key,
		Action:             after.Action,
		AudioReq:           audioReq,
		AudioRes:           audioRes,
		RetryInfo:          after.RetryInfo,
		Spend:              after.Spend,
	})
}

func videoHandler(ctx context.Context, mak *MAK, after *mcommon.AfterHandler) {

	if after.RetryInfo == nil && (after.Error == nil || after.IsBillError || IsBillableAborted(after.Error, after.Usage)) {

		// 计算花费
		after.Spend = videoBilling(ctx, mak, after)

		if (after.IsAsync && !after.IsBillError) || after.Action == consts.ACTION_LIST || after.Action == consts.ACTION_RETRIEVE || after.Action == consts.ACTION_CONTENT || after.Action == consts.ACTION_DELETE || after.Action == consts.ACTION_CANCEL {
			after.Spend.TotalSpendTokens = 0
		} else {
			if err := grpool.Add(gctx.NeverDone(ctx), func(ctx context.Context) {
				// 记录花费
				if err := RecordSpend(ctx, after.Spend, mak); err != nil {
					logger.Error(ctx, err)
					panic(err)
				}
			}); err != nil {
				logger.Error(ctx, err)
			}
		}

		if (after.Action == consts.ACTION_CREATE || after.Action == consts.ACTION_REMIX) && !after.IsTaskSaved && !after.IsBillError {
			if _, err := dao.TaskVideo.Insert(ctx, newTaskVideo(ctx, mak, after)); err != nil {
				logger.Error(ctx, err)
			}
		}
	}

	videoReq := &model.VideoReq{
		Action:      after.Action,
		RequestData: after.RequestData,
	}

	videoRes := &model.VideoRes{
		VideoId:      after.VideoId,
		MsgId:        resolveVideoMsgId(after),
		ResponseData: after.ResponseData,
		Error:        after.Error,
		TotalTime:    after.TotalTime,
		InternalTime: after.InternalTime,
		EnterTime:    after.EnterTime,
		RequestIds:   after.RequestIds,
	}

	if after.Spend.ModelTimeRule == nil && mak.ReqModel != nil {
		after.Spend.ModelTimeRule = MatchTimeRule(ctx, mak.ReqModel.TimeRules)
	}

	if after.Spend.GroupId == "" && mak.Group != nil {
		after.Spend.GroupId = mak.Group.Id
		after.Spend.GroupName = mak.Group.Name
		after.Spend.GroupTimeRule = MatchTimeRule(ctx, mak.Group.TimeRules, mak.ReqModel)
	}

	service.Log().Video(ctx, model.LogVideo{
		ReqModel:           mak.ReqModel,
		RealModel:          mak.RealModel,
		ModelAgent:         mak.ModelAgent,
		FallbackModelAgent: mak.FallbackModelAgent,
		FallbackModel:      mak.FallbackModel,
		Key:                mak.Key,
		VideoReq:           videoReq,
		VideoRes:           videoRes,
		RetryInfo:          after.RetryInfo,
		Spend:              after.Spend,
	})
}

func videoBilling(ctx context.Context, mak *MAK, after *mcommon.AfterHandler) mcommon.Spend {

	billingData := &mcommon.BillingData{
		Seconds:            after.Seconds,
		Size:               after.Size,
		Resolution:         after.Resolution,
		VideoMode:          after.VideoMode,
		DynamicRange:       after.DynamicRange,
		VideoAudio:         after.VideoAudio,
		IsAborted:          IsBillableAborted(after.Error, after.Usage),
		IsVolcEngine:       after.IsVolcEngine,
		VolcVideoCreateReq: after.VolcVideoCreateReq,
	}

	if after.IsBillError {
		billingData.Usage = after.Usage
	}

	return Billing(ctx, mak, billingData)
}

func newTaskVideo(ctx context.Context, mak *MAK, after *mcommon.AfterHandler) do.TaskVideo {

	taskVideo := do.TaskVideo{
		TraceId:            gtrace.GetTraceID(ctx),
		UserId:             service.Session().GetUserId(ctx),
		AppId:              service.Session().GetAppId(ctx),
		Model:              mak.ReqModel.Name,
		Action:             after.Action,
		VideoId:            after.VideoId,
		Prompt:             after.Prompt,
		Status:             "queued",
		RequestData:        after.RequestData,
		InputFilePaths:     after.InputFilePaths,
		RemixedFromVideoId: after.RemixedFromVideoId,
		ProviderCode:       GetProviderCode(ctx, mak.Provider),
		Format:             after.VideoFormat,
		VideoMode:          after.VideoMode,
		ExternalTaskId:     after.ExternalTaskId,
		Rid:                service.Session().GetRid(ctx),
		Creator:            service.Session().GetSecretKey(ctx),
	}

	if after.Spend.VideoGeneration != nil {
		taskVideo.Seconds = after.Spend.VideoGeneration.Seconds
		if after.Spend.VideoGeneration.Pricing != nil {
			taskVideo.Width = after.Spend.VideoGeneration.Pricing.Width
			taskVideo.Height = after.Spend.VideoGeneration.Pricing.Height
		}
		// 创建时没有匹配的档位(如请求只有尺寸、价格按分辨率配置), 也由后台按上游返回的实际分辨率重新选择
		if len(mak.ReqModel.Pricing.VideoGeneration) > 1 || after.Spend.VideoGeneration.IsUnpriced {
			taskVideo.Pricing = &mcommon.VideoPricingSnapshot{
				Pricings: mak.ReqModel.Pricing.VideoGeneration,
				Query:    after.Spend.VideoGeneration.Query,
			}
		}
	}

	if mak.Key != nil {
		taskVideo.Key = mak.Key.Key
	}

	if mak.ModelAgent != nil {
		taskVideo.ModelAgentId = mak.ModelAgent.Id
		taskVideo.ModelAgent = &do.ModelAgent{
			ProviderId: mak.ModelAgent.ProviderId,
			Name:       mak.ModelAgent.Name,
			BaseUrl:    mak.ModelAgent.BaseUrl,
			Path:       mak.ModelAgent.Path,
			Weight:     mak.ModelAgent.Weight,
			Remark:     mak.ModelAgent.Remark,
		}
	}

	return taskVideo
}

func fileHandler(ctx context.Context, mak *MAK, after *mcommon.AfterHandler) {

	if after.RetryInfo == nil && (after.Error == nil || IsBillableAborted(after.Error, after.Usage)) {

		billingData := &mcommon.BillingData{
			Usage:     after.Usage,
			IsAborted: IsBillableAborted(after.Error, after.Usage),
		}

		// 计算花费
		after.Spend = Billing(ctx, mak, billingData)

		if err := grpool.Add(gctx.NeverDone(ctx), func(ctx context.Context) {
			// 记录花费
			if err := RecordSpend(ctx, after.Spend, mak); err != nil {
				logger.Error(ctx, err)
				panic(err)
			}
		}); err != nil {
			logger.Error(ctx, err)
		}

		if after.Action == consts.ACTION_UPLOAD {

			taskFile := do.TaskFile{
				TraceId:      gtrace.GetTraceID(ctx),
				UserId:       service.Session().GetUserId(ctx),
				AppId:        service.Session().GetAppId(ctx),
				Model:        mak.ReqModel.Name,
				Purpose:      after.FileRes.Purpose,
				FileId:       after.FileId,
				FileName:     after.FileRes.Filename,
				Bytes:        after.FileRes.Bytes,
				ExpiresAt:    after.FileRes.ExpiresAt,
				Status:       after.FileRes.Status,
				FileUrl:      after.FileRes.FileUrl,
				ResponseData: after.ResponseData,
				Rid:          service.Session().GetRid(ctx),
			}

			if _, err := dao.TaskFile.Insert(ctx, taskFile); err != nil {
				logger.Error(ctx, err)
			}
		}
	}

	fileReq := &model.FileReq{
		Action:      after.Action,
		RequestData: after.RequestData,
	}

	fileRes := &model.FileRes{
		FileId:       after.FileId,
		MsgId:        resolveFileMsgId(after),
		ResponseData: after.ResponseData,
		Error:        after.Error,
		TotalTime:    after.TotalTime,
		InternalTime: after.InternalTime,
		EnterTime:    after.EnterTime,
		RequestIds:   after.RequestIds,
	}

	if after.Spend.ModelTimeRule == nil && mak.ReqModel != nil {
		after.Spend.ModelTimeRule = MatchTimeRule(ctx, mak.ReqModel.TimeRules)
	}

	if after.Spend.GroupId == "" && mak.Group != nil {
		after.Spend.GroupId = mak.Group.Id
		after.Spend.GroupName = mak.Group.Name
		after.Spend.GroupTimeRule = MatchTimeRule(ctx, mak.Group.TimeRules, mak.ReqModel)
	}

	service.Log().File(ctx, model.LogFile{
		ReqModel:           mak.ReqModel,
		RealModel:          mak.RealModel,
		ModelAgent:         mak.ModelAgent,
		FallbackModelAgent: mak.FallbackModelAgent,
		FallbackModel:      mak.FallbackModel,
		Key:                mak.Key,
		FileReq:            fileReq,
		FileRes:            fileRes,
		RetryInfo:          after.RetryInfo,
		Spend:              after.Spend,
	})
}

func batchHandler(ctx context.Context, mak *MAK, after *mcommon.AfterHandler) {

	if after.RetryInfo == nil && (after.Error == nil || IsBillableAborted(after.Error, after.Usage)) {

		billingData := &mcommon.BillingData{
			Usage:     after.Usage,
			IsAborted: IsBillableAborted(after.Error, after.Usage),
		}

		// 计算花费
		after.Spend = Billing(ctx, mak, billingData)

		if err := grpool.Add(gctx.NeverDone(ctx), func(ctx context.Context) {
			// 记录花费
			if err := RecordSpend(ctx, after.Spend, mak); err != nil {
				logger.Error(ctx, err)
				panic(err)
			}
		}); err != nil {
			logger.Error(ctx, err)
		}

		if after.Action == consts.ACTION_CREATE {

			taskBatch := do.TaskBatch{
				TraceId:      gtrace.GetTraceID(ctx),
				UserId:       service.Session().GetUserId(ctx),
				AppId:        service.Session().GetAppId(ctx),
				Model:        mak.ReqModel.Name,
				BatchId:      after.BatchId,
				InputFileId:  after.FileId,
				Status:       "validating",
				ResponseData: after.ResponseData,
				Rid:          service.Session().GetRid(ctx),
			}

			if _, err := dao.TaskBatch.Insert(ctx, taskBatch); err != nil {
				logger.Error(ctx, err)
			}
		}
	}

	batchReq := &model.BatchReq{
		Action:      after.Action,
		RequestData: after.RequestData,
	}

	batchRes := &model.BatchRes{
		BatchId:      after.BatchId,
		MsgId:        resolveBatchMsgId(after),
		ResponseData: after.ResponseData,
		Error:        after.Error,
		TotalTime:    after.TotalTime,
		InternalTime: after.InternalTime,
		EnterTime:    after.EnterTime,
		RequestIds:   after.RequestIds,
	}

	if after.Spend.ModelTimeRule == nil && mak.ReqModel != nil {
		after.Spend.ModelTimeRule = MatchTimeRule(ctx, mak.ReqModel.TimeRules)
	}

	if after.Spend.GroupId == "" && mak.Group != nil {
		after.Spend.GroupId = mak.Group.Id
		after.Spend.GroupName = mak.Group.Name
		after.Spend.GroupTimeRule = MatchTimeRule(ctx, mak.Group.TimeRules, mak.ReqModel)
	}

	service.Log().Batch(ctx, model.LogBatch{
		ReqModel:           mak.ReqModel,
		RealModel:          mak.RealModel,
		ModelAgent:         mak.ModelAgent,
		FallbackModelAgent: mak.FallbackModelAgent,
		FallbackModel:      mak.FallbackModel,
		Key:                mak.Key,
		BatchReq:           batchReq,
		BatchRes:           batchRes,
		RetryInfo:          after.RetryInfo,
		Spend:              after.Spend,
	})
}

func generalHandler(ctx context.Context, mak *MAK, after *mcommon.AfterHandler) {

	if after.RetryInfo == nil && (after.Error == nil || IsBillableAborted(after.Error, after.Usage)) {

		if after.ServiceTier == "" {
			after.ServiceTier = after.ChatCompletionRes.ServiceTier
			if after.ServiceTier == "" {
				after.ServiceTier = after.ChatCompletionReq.ServiceTier
			}
		}

		billingData := &mcommon.BillingData{
			ChatCompletionRequest:  after.ChatCompletionReq,
			EmbeddingRequest:       after.EmbeddingReq,
			ModerationRequest:      after.ModerationReq,
			Completion:             after.Completion,
			ServiceTier:            after.ServiceTier,
			ImageGenerationRequest: after.ImageGenerationRequest,
			AudioInput:             after.AudioInput,
			AudioMinute:            after.AudioMinute,
			Seconds:                after.Seconds,
			Size:                   after.Size,
			Usage:                  after.Usage,
			IsAborted:              IsBillableAborted(after.Error, after.Usage),
		}

		// 计算花费
		after.Spend = Billing(ctx, mak, billingData)
		after.Spend.IsUsageEstimated = after.IsUsageEstimated

		if err := grpool.Add(gctx.NeverDone(ctx), func(ctx context.Context) {
			// 记录花费
			if err := RecordSpend(ctx, after.Spend, mak); err != nil {
				logger.Error(ctx, err)
				panic(err)
			}
		}); err != nil {
			logger.Error(ctx, err)
		}
	}

	generalReq := &model.GeneralReq{
		RequestData: after.RequestData,
		Stream:      after.ChatCompletionReq.Stream,
	}

	generalRes := &model.GeneralRes{
		ResponseData: after.ResponseData,
		Completion:   after.Completion,
		MsgId:        resolveGeneralMsgId(after),
		Error:        after.Error,
		ConnTime:     after.ConnTime,
		Duration:     after.Duration,
		TotalTime:    after.TotalTime,
		InternalTime: after.InternalTime,
		EnterTime:    after.EnterTime,
		RequestIds:   after.RequestIds,
	}

	if after.Spend.ModelTimeRule == nil && mak.ReqModel != nil {
		after.Spend.ModelTimeRule = MatchTimeRule(ctx, mak.ReqModel.TimeRules)
	}

	if after.Spend.GroupId == "" && mak.Group != nil {
		after.Spend.GroupId = mak.Group.Id
		after.Spend.GroupName = mak.Group.Name
		after.Spend.GroupTimeRule = MatchTimeRule(ctx, mak.Group.TimeRules, mak.ReqModel)
	}

	service.Log().General(ctx, model.LogGeneral{
		ReqModel:           mak.ReqModel,
		RealModel:          mak.RealModel,
		ModelAgent:         mak.ModelAgent,
		FallbackModelAgent: mak.FallbackModelAgent,
		FallbackModel:      mak.FallbackModel,
		Key:                mak.Key,
		Action:             after.Action,
		GeneralReq:         generalReq,
		GeneralRes:         generalRes,
		RetryInfo:          after.RetryInfo,
		Spend:              after.Spend,
	})
}

// 记录智能检查计数
func recordSmartHealthCheck(ctx context.Context, mak *MAK, status int) {

	if config.Cfg.ModelAgentHealthCheckTask == nil || !config.Cfg.ModelAgentHealthCheckTask.Open ||
		!config.Cfg.ModelAgentHealthCheckTask.SmartCheck || mak.ModelAgent == nil || mak.ModelAgent.Id == "" {
		return
	}

	if status != 1 && status != -1 {
		return
	}

	// 排除健康检查请求本身
	if g.RequestFromCtx(ctx).GetHeader(consts.HEALTH_CHECK_HEADER) != "" {
		return
	}

	// TTL = 统计周期 * 2 (分钟转秒), 最小 600 秒
	ttl := int64(config.Cfg.ModelAgentHealthCheckTask.StatPeriod) * 60 * 2
	if ttl < 600 {
		ttl = 600
	}

	agentId := mak.ModelAgent.Id

	// 代理级别计数, TTL 仅在 key 首次创建时设置
	if status == 1 {
		key := fmt.Sprintf(consts.SMART_HEALTH_AGENT_SUCCESS_KEY, agentId)
		if val, _ := redis.Incr(ctx, key); val == 1 {
			if _, err := redis.Expire(ctx, key, ttl); err != nil {
				logger.Error(ctx, err)
			}
		}
	} else {
		key := fmt.Sprintf(consts.SMART_HEALTH_AGENT_FAIL_KEY, agentId)
		if val, _ := redis.Incr(ctx, key); val == 1 {
			if _, err := redis.Expire(ctx, key, ttl); err != nil {
				logger.Error(ctx, err)
			}
		}
	}

	// 模型级别计数
	modelId := ""
	if mak.RealModel != nil {
		modelId = mak.RealModel.Id
	}

	if modelId != "" {
		if status == 1 {
			key := fmt.Sprintf(consts.SMART_HEALTH_MODEL_SUCCESS_KEY, agentId, modelId)
			if val, _ := redis.Incr(ctx, key); val == 1 {
				if _, err := redis.Expire(ctx, key, ttl); err != nil {
					logger.Error(ctx, err)
				}
			}
		} else {
			key := fmt.Sprintf(consts.SMART_HEALTH_MODEL_FAIL_KEY, agentId, modelId)
			if val, _ := redis.Incr(ctx, key); val == 1 {
				if _, err := redis.Expire(ctx, key, ttl); err != nil {
					logger.Error(ctx, err)
				}
			}
		}
	}
}

// 记录会话保持
func handleSessionKeep(ctx context.Context, mak *MAK, after *mcommon.AfterHandler) {

	if after.Error == nil {
		HandleSessionKeepSuccess(ctx, mak)
		return
	}

	if IsAborted(after.Error) {
		return
	}

	HandleSessionKeepFailure(ctx, mak)
}

func filterImageBillingItems(items []string, layerDecomp bool) []string {

	filtered := make([]string, 0, len(items))

	for _, item := range items {

		if layerDecomp {
			if item == "image_generation" {
				continue
			}
		} else if item == "layer_decomp" {
			continue
		}

		filtered = append(filtered, item)
	}

	return filtered
}

// 计费的图像张数(图像生成优先, 其次图层拆分), 未计费返回 0
func billedImageCount(spend mcommon.Spend) int {

	if spend.ImageGeneration != nil && spend.ImageGeneration.N > 0 {
		return spend.ImageGeneration.N
	}

	if spend.LayerDecomp != nil && spend.LayerDecomp.N > 0 {
		return spend.LayerDecomp.N
	}

	return 0
}
