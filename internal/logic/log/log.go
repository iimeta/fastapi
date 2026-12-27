package log

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gogf/gf/v2/container/gmap"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/gtrace"
	"github.com/gogf/gf/v2/os/gtime"
	"github.com/gogf/gf/v2/text/gstr"
	"github.com/gogf/gf/v2/util/gconv"
	sconsts "github.com/iimeta/fastapi-sdk/v2/consts"
	serrors "github.com/iimeta/fastapi-sdk/v2/errors"
	smodel "github.com/iimeta/fastapi-sdk/v2/model"
	"github.com/iimeta/fastapi/v2/internal/config"
	"github.com/iimeta/fastapi/v2/internal/consts"
	"github.com/iimeta/fastapi/v2/internal/dao"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	"github.com/iimeta/fastapi/v2/internal/model"
	mcommon "github.com/iimeta/fastapi/v2/internal/model/common"
	"github.com/iimeta/fastapi/v2/internal/model/do"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/logger"
	"github.com/iimeta/fastapi/v2/utility/util"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

type sLog struct{}

func init() {
	service.RegisterLog(New())
}

func New() service.ILog {
	return &sLog{}
}

// 文本日志
func (s *sLog) Text(ctx context.Context, textLog model.LogText, retry ...int) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sLog Text time: %d", gtime.TimestampMilli()-now)
	}()

	// 不记录此错误日志
	if textLog.CompletionsRes.Error != nil && checkError(textLog.CompletionsRes.Error) {
		return
	}

	common.SanitizeSpendForStore(&textLog.Spend)

	receiveTime, internalTime := logTimes(ctx, textLog.CompletionsRes.InternalTime)

	text := do.LogText{
		TraceId:      gtrace.GetTraceID(ctx),
		UserId:       service.Session().GetUserId(ctx),
		AppId:        service.Session().GetAppId(ctx),
		Action:       textLog.Action,
		IsSmartMatch: textLog.IsSmartMatch,
		Stream:       textLog.CompletionsReq.Stream,
		ServiceTier:  textLog.CompletionsReq.ServiceTier,
		Reasoning:    textLog.CompletionsReq.ReasoningEffort,
		Spend:        textLog.Spend,
		ConnTime:     textLog.CompletionsRes.ConnTime,
		Duration:     textLog.CompletionsRes.Duration,
		TotalTime:    textLog.CompletionsRes.TotalTime,
		InternalTime: internalTime,
		ReceiveTime:  receiveTime,
		ReqTime:      textLog.CompletionsRes.EnterTime,
		ReqDate:      gtime.NewFromTimeStamp(textLog.CompletionsRes.EnterTime).Format("Y-m-d"),
		ClientIp:     util.GetClientIpFromCtx(ctx),
		RemoteIp:     g.RequestFromCtx(ctx).GetRemoteIp(),
		LocalIp:      util.GetLocalIp(),
		Status:       1,
		Host:         g.RequestFromCtx(ctx).GetHost(),
		Method:       g.RequestFromCtx(ctx).Method,
		Path:         g.RequestFromCtx(ctx).URL.Path,
		RequestIds:   requestIds(ctx, textLog.CompletionsRes.RequestIds),
		MsgId:        textLog.CompletionsRes.MsgId,
		Rid:          service.Session().GetRid(ctx),
	}

	text.RequestIdValues = requestIdValues(text.RequestIds)

	if textLog.CompletionsReq.EnableThinking != nil {
		if *textLog.CompletionsReq.EnableThinking {
			text.Mode = "thinking"
		} else {
			text.Mode = "non_thinking"
		}
	}

	if config.Cfg.Log.Open && slices.Contains(config.Cfg.Log.TextRecords, "prompt") {

		if textLog.CompletionsReq != nil {

			if len(textLog.CompletionsReq.Messages) > 0 {

				prompt := textLog.CompletionsReq.Messages[len(textLog.CompletionsReq.Messages)-1].Content

				if textLog.ReqModel.Type == 102 {

					if slices.Contains(config.Cfg.Log.TextRecords, "audio") {
						text.Prompt = gconv.String(prompt)
					} else {
						if multiContent, ok := prompt.([]any); ok {

							multiContents := make([]any, 0)

							for _, value := range multiContent {

								if content, ok := value.(map[string]any); ok {

									if content["type"] == "input_audio" {

										if inputAudio, ok := content["input_audio"].(map[string]any); ok {

											inputAudio = gmap.NewStrAnyMapFrom(inputAudio).MapCopy()
											inputAudio["data"] = "[BASE64音频数据]"

											content = gmap.NewStrAnyMapFrom(content).MapCopy()
											content["input_audio"] = inputAudio
										}
									}

									value = content
								}

								multiContents = append(multiContents, value)
							}

							text.Prompt = gconv.String(multiContents)

						} else {
							text.Prompt = gconv.String(prompt)
						}
					}

				} else {

					if slices.Contains(config.Cfg.Log.TextRecords, "image") {
						text.Prompt = gconv.String(prompt)
					} else {
						if multiContent, ok := prompt.([]any); ok {

							multiContents := make([]any, 0)

							for _, value := range multiContent {

								if content, ok := value.(map[string]any); ok {

									if content["type"] == "image_url" {

										if imageUrl, ok := content["image_url"].(map[string]any); ok {

											if !gstr.HasPrefix(gconv.String(imageUrl["url"]), "http") {

												imageUrl = gmap.NewStrAnyMapFrom(imageUrl).MapCopy()
												imageUrl["url"] = "[BASE64图像数据]"

												content = gmap.NewStrAnyMapFrom(content).MapCopy()
												content["image_url"] = imageUrl
											}
										}
									}

									if content["type"] == "image" {
										if source, ok := content["source"].(smodel.Source); ok {
											source.Data = "[BASE64图像数据]"
											content = gmap.NewStrAnyMapFrom(content).MapCopy()
											content["source"] = source
										}
									}

									value = content
								}

								multiContents = append(multiContents, value)
							}

							text.Prompt = gconv.String(multiContents)

						} else if multiContent, ok := prompt.([]smodel.OpenAIResponsesContent); ok {

							multiContents := make([]smodel.OpenAIResponsesContent, 0)

							for _, value := range multiContent {
								if value.Type == "input_image" && !gstr.HasPrefix(value.ImageUrl, "http") {
									value.ImageUrl = "[BASE64图像数据]"
								}
								multiContents = append(multiContents, value)
							}

							text.Prompt = gconv.String(multiContents)

						} else {
							text.Prompt = gconv.String(prompt)
						}
					}
				}
			}

		} else if textLog.EmbeddingReq != nil {
			text.Prompt = gconv.String(textLog.EmbeddingReq.Input)
		} else if textLog.ModerationReq != nil {
			text.Prompt = gconv.String(textLog.ModerationReq.Input)
		}
	}

	if config.Cfg.Log.Open && slices.Contains(config.Cfg.Log.TextRecords, "completion") && textLog.CompletionsRes != nil {
		text.Completion = textLog.CompletionsRes.Completion
	}

	if textLog.ReqModel != nil {
		text.ProviderId = textLog.ReqModel.ProviderId
		if provider, err := service.Provider().GetCache(ctx, textLog.ReqModel.ProviderId); err != nil {
			logger.Error(ctx, err)
		} else {
			text.ProviderName = provider.Name
			text.ProviderCode = provider.Code
		}
		text.ModelId = textLog.ReqModel.Id
		text.ModelName = textLog.ReqModel.Name
		text.Model = textLog.ReqModel.Model
		text.ModelType = textLog.ReqModel.Type
	}

	if textLog.RealModel != nil {
		text.IsEnablePresetConfig = textLog.RealModel.IsEnablePresetConfig
		text.PresetConfig = textLog.RealModel.PresetConfig
		text.IsEnableForward = textLog.RealModel.IsEnableForward
		text.ForwardConfig = textLog.RealModel.ForwardConfig
		text.RealModelId = textLog.RealModel.Id
		text.RealModelName = textLog.RealModel.Name
		text.RealModel = textLog.RealModel.Model
	}

	if textLog.ModelAgent != nil {
		text.ModelAgentId = textLog.ModelAgent.Id
		text.ModelAgent = &do.ModelAgent{
			ProviderId: textLog.ModelAgent.ProviderId,
			Name:       textLog.ModelAgent.Name,
			BaseUrl:    textLog.ModelAgent.BaseUrl,
			Path:       textLog.ModelAgent.Path,
			Weight:     textLog.ModelAgent.Weight,
			Remark:     textLog.ModelAgent.Remark,
		}
	}

	if textLog.FallbackModelAgent != nil {
		text.IsEnableFallback = true
		text.FallbackConfig = &mcommon.FallbackConfig{
			ModelAgent:     textLog.FallbackModelAgent.Id,
			ModelAgentName: textLog.FallbackModelAgent.Name,
		}
	}

	if textLog.FallbackModel != nil {
		text.IsEnableFallback = true
		if text.FallbackConfig == nil {
			text.FallbackConfig = new(mcommon.FallbackConfig)
		}
		text.FallbackConfig.Model = textLog.FallbackModel.Model
		text.FallbackConfig.ModelName = textLog.FallbackModel.Name
	}

	if textLog.Key != nil {
		text.Key = textLog.Key.Key
	}

	if textLog.CompletionsRes.Error != nil {

		text.ErrMsg = textLog.CompletionsRes.Error.Error()
		openaiApiError := &serrors.ApiError{}
		if errors.As(textLog.CompletionsRes.Error, &openaiApiError) {
			text.ErrMsg = openaiApiError.Message
		}

		if common.IsAborted(textLog.CompletionsRes.Error) {
			text.Status = 2
		} else {
			text.Status = -1
		}
	}

	if config.Cfg.Log.Open && slices.Contains(config.Cfg.Log.TextRecords, "messages") && textLog.CompletionsReq != nil {
		for _, message := range textLog.CompletionsReq.Messages {

			content := message.Content

			if !slices.Contains(config.Cfg.Log.TextRecords, "image") {

				if multiContent, ok := content.([]any); ok {

					multiContents := make([]any, 0)

					for _, value := range multiContent {

						if content, ok := value.(map[string]any); ok {

							if content["type"] == "image_url" {

								if imageUrl, ok := content["image_url"].(map[string]any); ok {

									if !gstr.HasPrefix(gconv.String(imageUrl["url"]), "http") {

										imageUrl = gmap.NewStrAnyMapFrom(imageUrl).MapCopy()
										imageUrl["url"] = "[BASE64图像数据]"

										content = gmap.NewStrAnyMapFrom(content).MapCopy()
										content["image_url"] = imageUrl
									}
								}
							}

							if content["type"] == "image" {
								if source, ok := content["source"].(smodel.Source); ok {
									source.Data = "[BASE64图像数据]"
									content = gmap.NewStrAnyMapFrom(content).MapCopy()
									content["source"] = source
								}
							}

							value = content
						}

						multiContents = append(multiContents, value)
					}

					content = multiContents

				} else if multiContent, ok := content.([]smodel.OpenAIResponsesContent); ok {

					multiContents := make([]smodel.OpenAIResponsesContent, 0)

					for _, value := range multiContent {
						if value.Type == "input_image" && !gstr.HasPrefix(value.ImageUrl, "http") {
							value.ImageUrl = "[BASE64图像数据]"
						}
						multiContents = append(multiContents, value)
					}

					content = multiContents
				}
			}

			if !slices.Contains(config.Cfg.Log.TextRecords, "audio") {

				if multiContent, ok := content.([]any); ok {

					multiContents := make([]any, 0)

					for _, value := range multiContent {

						if content, ok := value.(map[string]any); ok {

							if content["type"] == "input_audio" {

								if inputAudio, ok := content["input_audio"].(map[string]any); ok {

									inputAudio = gmap.NewStrAnyMapFrom(inputAudio).MapCopy()
									inputAudio["data"] = "[BASE64音频数据]"

									content = gmap.NewStrAnyMapFrom(content).MapCopy()
									content["input_audio"] = inputAudio
								}
							}

							value = content
						}

						multiContents = append(multiContents, value)
					}

					content = multiContents
				}
			}

			text.Messages = append(text.Messages, mcommon.Message{
				Role:         message.Role,
				Content:      gconv.String(content),
				Refusal:      message.Refusal,
				Name:         message.Name,
				FunctionCall: message.FunctionCall,
				ToolCalls:    message.ToolCalls,
				ToolCallId:   message.ToolCallId,
				Audio:        message.Audio,
			})
		}
	}

	if textLog.RetryInfo != nil {

		text.IsRetry = textLog.RetryInfo.IsRetry
		text.Retry = &mcommon.Retry{
			IsRetry:    textLog.RetryInfo.IsRetry,
			RetryCount: textLog.RetryInfo.RetryCount,
			ErrMsg:     textLog.RetryInfo.ErrMsg,
		}

		if text.IsRetry {
			text.Status = 3
			text.ErrMsg = textLog.RetryInfo.ErrMsg
		}
	}

	applyTextPrivacy(&text, privacy(ctx))

	if _, err := dao.LogText.Insert(ctx, text); err != nil {
		logger.Errorf(ctx, "sLog Text error: %v", err)

		if isTooLarge(err) {

			if textLog.CompletionsReq != nil {
				textLog.CompletionsReq.Messages = []smodel.ChatCompletionMessage{{
					Role:    sconsts.ROLE_SYSTEM,
					Content: err.Error(),
				}}
			} else if textLog.EmbeddingReq != nil {
				textLog.EmbeddingReq.Input = err.Error()
			} else if textLog.ModerationReq != nil {
				textLog.ModerationReq.Input = err.Error()
			}

			if textLog.CompletionsRes != nil {
				textLog.CompletionsRes.Completion = err.Error()
			}
		}

		if len(retry) == 10 {
			// 异步写日志失败不能影响网关运行, 用链路ID在运行日志中定位
			logger.Errorf(ctx, "sLog Text retry exhausted, log lost, error: %v", err)
			return
		}

		retry = append(retry, 1)

		time.Sleep(time.Duration(len(retry)*5) * time.Second)

		logger.Errorf(ctx, "sLog Text retry: %d", len(retry))

		s.Text(ctx, textLog, retry...)
	}
}

// 绘图日志
func (s *sLog) Image(ctx context.Context, imageLog model.LogImage, retry ...int) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sLog Image time: %d", gtime.TimestampMilli()-now)
	}()

	// 不记录此错误日志
	if imageLog.ImageRes.Error != nil && checkError(imageLog.ImageRes.Error) {
		return
	}

	common.SanitizeSpendForStore(&imageLog.Spend)

	receiveTime, internalTime := logTimes(ctx, imageLog.ImageRes.InternalTime)

	image := do.LogImage{
		TraceId:        gtrace.GetTraceID(ctx),
		UserId:         service.Session().GetUserId(ctx),
		AppId:          service.Session().GetAppId(ctx),
		Action:         imageLog.Action,
		Prompt:         imageLog.ImageReq.Prompt,
		Stream:         imageLog.ImageReq.Stream,
		Size:           imageLog.ImageReq.Size,
		N:              imageLog.ImageReq.N,
		Quality:        imageLog.ImageReq.Quality,
		Style:          imageLog.ImageReq.Style,
		ResponseFormat: imageLog.ImageReq.ResponseFormat,
		Spend:          imageLog.Spend,
		ConnTime:       imageLog.ImageRes.ConnTime,
		Duration:       imageLog.ImageRes.Duration,
		TotalTime:      imageLog.ImageRes.TotalTime,
		InternalTime:   internalTime,
		ReceiveTime:    receiveTime,
		ReqTime:        imageLog.ImageRes.EnterTime,
		ReqDate:        gtime.NewFromTimeStamp(imageLog.ImageRes.EnterTime).Format("Y-m-d"),
		ClientIp:       util.GetClientIpFromCtx(ctx),
		RemoteIp:       g.RequestFromCtx(ctx).GetRemoteIp(),
		LocalIp:        util.GetLocalIp(),
		Status:         1,
		Host:           g.RequestFromCtx(ctx).GetHost(),
		Method:         g.RequestFromCtx(ctx).Method,
		Path:           g.RequestFromCtx(ctx).URL.Path,
		RequestIds:     requestIds(ctx, imageLog.ImageRes.RequestIds),
		MsgId:          imageLog.ImageRes.MsgId,
		Rid:            service.Session().GetRid(ctx),
		ExpiresAt:      imageLog.ImageExpiresAt,
	}

	image.RequestIdValues = requestIdValues(image.RequestIds)

	if image.Size == "" && (imageLog.ImageReq.Quality != "" || imageLog.ImageReq.AspectRatio != "") {
		image.Size = fmt.Sprintf("%s %s", imageLog.ImageReq.Quality, imageLog.ImageReq.AspectRatio)
	}

	for i, data := range imageLog.ImageRes.Data {

		// 未开启转储时上游可能直接返回 url, 却被转换进 B64Json; 只要是 URL 就记入日志
		url := data.Url
		if url == "" && isLogImageUrl(data.B64Json) {
			url = data.B64Json
		}

		imageData := mcommon.ImageData{
			Url:           url,
			RevisedPrompt: data.RevisedPrompt,
		}

		if i < len(imageLog.ImageFilePaths) {
			imageData.FilePath = imageLog.ImageFilePaths[i]
		}

		image.ImageData = append(image.ImageData, imageData)
	}

	if imageLog.ReqModel != nil {
		image.ProviderId = imageLog.ReqModel.ProviderId
		if provider, err := service.Provider().GetCache(ctx, imageLog.ReqModel.ProviderId); err != nil {
			logger.Error(ctx, err)
		} else {
			image.ProviderName = provider.Name
			image.ProviderCode = provider.Code
		}
		image.ModelId = imageLog.ReqModel.Id
		image.ModelName = imageLog.ReqModel.Name
		image.Model = imageLog.ReqModel.Model
		image.ModelType = imageLog.ReqModel.Type
	}

	if imageLog.RealModel != nil {
		image.IsEnablePresetConfig = imageLog.RealModel.IsEnablePresetConfig
		image.PresetConfig = imageLog.RealModel.PresetConfig
		image.IsEnableForward = imageLog.RealModel.IsEnableForward
		image.ForwardConfig = imageLog.RealModel.ForwardConfig
		image.RealModelId = imageLog.RealModel.Id
		image.RealModelName = imageLog.RealModel.Name
		image.RealModel = imageLog.RealModel.Model
	}

	if imageLog.ModelAgent != nil {
		image.ModelAgentId = imageLog.ModelAgent.Id
		image.ModelAgent = &do.ModelAgent{
			ProviderId: imageLog.ModelAgent.ProviderId,
			Name:       imageLog.ModelAgent.Name,
			BaseUrl:    imageLog.ModelAgent.BaseUrl,
			Path:       imageLog.ModelAgent.Path,
			Weight:     imageLog.ModelAgent.Weight,
			Remark:     imageLog.ModelAgent.Remark,
		}
	}

	if imageLog.FallbackModelAgent != nil {
		image.IsEnableFallback = true
		image.FallbackConfig = &mcommon.FallbackConfig{
			ModelAgent:     imageLog.FallbackModelAgent.Id,
			ModelAgentName: imageLog.FallbackModelAgent.Name,
		}
	}

	if imageLog.FallbackModel != nil {
		image.IsEnableFallback = true
		if image.FallbackConfig == nil {
			image.FallbackConfig = new(mcommon.FallbackConfig)
		}
		image.FallbackConfig.Model = imageLog.FallbackModel.Model
		image.FallbackConfig.ModelName = imageLog.FallbackModel.Name
	}

	if imageLog.Key != nil {
		image.Key = imageLog.Key.Key
	}

	if imageLog.ImageRes.Error != nil {

		image.ErrMsg = imageLog.ImageRes.Error.Error()
		openaiApiError := &serrors.ApiError{}
		if errors.As(imageLog.ImageRes.Error, &openaiApiError) {
			image.ErrMsg = openaiApiError.Message
		}

		if common.IsAborted(imageLog.ImageRes.Error) {
			image.Status = 2
		} else {
			image.Status = -1
		}
	}

	if imageLog.RetryInfo != nil {

		image.IsRetry = imageLog.RetryInfo.IsRetry
		image.Retry = &mcommon.Retry{
			IsRetry:    imageLog.RetryInfo.IsRetry,
			RetryCount: imageLog.RetryInfo.RetryCount,
			ErrMsg:     imageLog.RetryInfo.ErrMsg,
		}

		if image.IsRetry {
			image.Status = 3
			image.ErrMsg = imageLog.RetryInfo.ErrMsg
		}
	}

	applyImagePrivacy(&image, privacy(ctx))

	if _, err := dao.LogImage.Insert(ctx, image); err != nil {
		logger.Errorf(ctx, "sLog Image error: %v", err)

		if isTooLarge(err) {
			imageLog.ImageReq.Prompt = err.Error()
		}

		if len(retry) == 10 {
			// 异步写日志失败不能影响网关运行, 用链路ID在运行日志中定位
			logger.Errorf(ctx, "sLog Image retry exhausted, log lost, error: %v", err)
			return
		}

		retry = append(retry, 1)

		time.Sleep(time.Duration(len(retry)*5) * time.Second)

		logger.Errorf(ctx, "sLog Image retry: %d", len(retry))

		s.Image(ctx, imageLog, retry...)
	}
}

// 音频日志
func (s *sLog) Audio(ctx context.Context, audioLog model.LogAudio, retry ...int) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sLog Audio time: %d", gtime.TimestampMilli()-now)
	}()

	// 不记录此错误日志
	if audioLog.AudioRes.Error != nil && checkError(audioLog.AudioRes.Error) {
		return
	}

	common.SanitizeSpendForStore(&audioLog.Spend)

	receiveTime, internalTime := logTimes(ctx, audioLog.AudioRes.InternalTime)

	audio := do.LogAudio{
		TraceId:      gtrace.GetTraceID(ctx),
		UserId:       service.Session().GetUserId(ctx),
		AppId:        service.Session().GetAppId(ctx),
		Action:       audioLog.Action,
		Input:        audioLog.AudioReq.Input,
		Text:         audioLog.AudioRes.Text,
		Spend:        audioLog.Spend,
		TotalTime:    audioLog.AudioRes.TotalTime,
		InternalTime: internalTime,
		ReceiveTime:  receiveTime,
		ReqTime:      audioLog.AudioRes.EnterTime,
		ReqDate:      gtime.NewFromTimeStamp(audioLog.AudioRes.EnterTime).Format("Y-m-d"),
		ClientIp:     util.GetClientIpFromCtx(ctx),
		RemoteIp:     g.RequestFromCtx(ctx).GetRemoteIp(),
		LocalIp:      util.GetLocalIp(),
		Status:       1,
		Host:         g.RequestFromCtx(ctx).GetHost(),
		Method:       g.RequestFromCtx(ctx).Method,
		Path:         g.RequestFromCtx(ctx).URL.Path,
		RequestIds:   requestIds(ctx, audioLog.AudioRes.RequestIds),
		MsgId:        audioLog.AudioRes.MsgId,
		Rid:          service.Session().GetRid(ctx),
	}

	audio.RequestIdValues = requestIdValues(audio.RequestIds)

	if audioLog.ReqModel != nil {
		audio.ProviderId = audioLog.ReqModel.ProviderId
		if provider, err := service.Provider().GetCache(ctx, audioLog.ReqModel.ProviderId); err != nil {
			logger.Error(ctx, err)
		} else {
			audio.ProviderName = provider.Name
			audio.ProviderCode = provider.Code
		}
		audio.ModelId = audioLog.ReqModel.Id
		audio.ModelName = audioLog.ReqModel.Name
		audio.Model = audioLog.ReqModel.Model
		audio.ModelType = audioLog.ReqModel.Type
	}

	if audioLog.RealModel != nil {
		audio.IsEnablePresetConfig = audioLog.RealModel.IsEnablePresetConfig
		audio.PresetConfig = audioLog.RealModel.PresetConfig
		audio.IsEnableForward = audioLog.RealModel.IsEnableForward
		audio.ForwardConfig = audioLog.RealModel.ForwardConfig
		audio.RealModelId = audioLog.RealModel.Id
		audio.RealModelName = audioLog.RealModel.Name
		audio.RealModel = audioLog.RealModel.Model
	}

	if audioLog.ModelAgent != nil {
		audio.ModelAgentId = audioLog.ModelAgent.Id
		audio.ModelAgent = &do.ModelAgent{
			ProviderId: audioLog.ModelAgent.ProviderId,
			Name:       audioLog.ModelAgent.Name,
			BaseUrl:    audioLog.ModelAgent.BaseUrl,
			Path:       audioLog.ModelAgent.Path,
			Weight:     audioLog.ModelAgent.Weight,
			Remark:     audioLog.ModelAgent.Remark,
			Status:     audioLog.ModelAgent.Status,
		}
	}

	if audioLog.FallbackModelAgent != nil {
		audio.IsEnableFallback = true
		audio.FallbackConfig = &mcommon.FallbackConfig{
			ModelAgent:     audioLog.FallbackModelAgent.Id,
			ModelAgentName: audioLog.FallbackModelAgent.Name,
		}
	}

	if audioLog.FallbackModel != nil {
		audio.IsEnableFallback = true
		if audio.FallbackConfig == nil {
			audio.FallbackConfig = new(mcommon.FallbackConfig)
		}
		audio.FallbackConfig.Model = audioLog.FallbackModel.Model
		audio.FallbackConfig.ModelName = audioLog.FallbackModel.Name
	}

	if audioLog.Key != nil {
		audio.Key = audioLog.Key.Key
	}

	if audioLog.AudioRes.Error != nil {

		audio.ErrMsg = audioLog.AudioRes.Error.Error()
		openaiApiError := &serrors.ApiError{}
		if errors.As(audioLog.AudioRes.Error, &openaiApiError) {
			audio.ErrMsg = openaiApiError.Message
		}

		if common.IsAborted(audioLog.AudioRes.Error) {
			audio.Status = 2
		} else {
			audio.Status = -1
		}
	}

	if audioLog.RetryInfo != nil {

		audio.IsRetry = audioLog.RetryInfo.IsRetry
		audio.Retry = &mcommon.Retry{
			IsRetry:    audioLog.RetryInfo.IsRetry,
			RetryCount: audioLog.RetryInfo.RetryCount,
			ErrMsg:     audioLog.RetryInfo.ErrMsg,
		}

		if audio.IsRetry {
			audio.Status = 3
			audio.ErrMsg = audioLog.RetryInfo.ErrMsg
		}
	}

	applyAudioPrivacy(&audio, privacy(ctx))

	if _, err := dao.LogAudio.Insert(ctx, audio); err != nil {
		logger.Errorf(ctx, "sLog Audio error: %v", err)

		if isTooLarge(err) {
			audioLog.AudioReq.Input = err.Error()
		}

		if len(retry) == 10 {
			// 异步写日志失败不能影响网关运行, 用链路ID在运行日志中定位
			logger.Errorf(ctx, "sLog Audio retry exhausted, log lost, error: %v", err)
			return
		}

		retry = append(retry, 1)

		time.Sleep(time.Duration(len(retry)*5) * time.Second)

		logger.Errorf(ctx, "sLog Audio retry: %d", len(retry))

		s.Audio(ctx, audioLog, retry...)
	}
}

// 视频日志
func (s *sLog) Video(ctx context.Context, videoLog model.LogVideo, retry ...int) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sLog Video time: %d", gtime.TimestampMilli()-now)
	}()

	// 不记录此错误日志
	if videoLog.VideoRes.Error != nil && checkError(videoLog.VideoRes.Error) {
		return
	}

	common.SanitizeSpendForStore(&videoLog.Spend)

	receiveTime, internalTime := logTimes(ctx, videoLog.VideoRes.InternalTime)

	video := do.LogVideo{
		TraceId:      gtrace.GetTraceID(ctx),
		UserId:       service.Session().GetUserId(ctx),
		AppId:        service.Session().GetAppId(ctx),
		Action:       videoLog.VideoReq.Action,
		VideoId:      videoLog.VideoRes.VideoId,
		RequestData:  videoLog.VideoReq.RequestData,
		ResponseData: videoLog.VideoRes.ResponseData,
		Spend:        videoLog.Spend,
		TotalTime:    videoLog.VideoRes.TotalTime,
		InternalTime: internalTime,
		ReceiveTime:  receiveTime,
		ReqTime:      videoLog.VideoRes.EnterTime,
		ReqDate:      gtime.NewFromTimeStamp(videoLog.VideoRes.EnterTime).Format("Y-m-d"),
		ClientIp:     util.GetClientIpFromCtx(ctx),
		RemoteIp:     g.RequestFromCtx(ctx).GetRemoteIp(),
		LocalIp:      util.GetLocalIp(),
		Status:       1,
		Host:         g.RequestFromCtx(ctx).GetHost(),
		Method:       g.RequestFromCtx(ctx).Method,
		Path:         g.RequestFromCtx(ctx).URL.Path,
		RequestIds:   requestIds(ctx, videoLog.VideoRes.RequestIds),
		MsgId:        videoLog.VideoRes.MsgId,
		Rid:          service.Session().GetRid(ctx),
	}

	video.RequestIdValues = requestIdValues(video.RequestIds)

	if videoLog.ReqModel != nil {
		video.ProviderId = videoLog.ReqModel.ProviderId
		if provider, err := service.Provider().GetCache(ctx, videoLog.ReqModel.ProviderId); err != nil {
			logger.Error(ctx, err)
		} else {
			video.ProviderName = provider.Name
			video.ProviderCode = provider.Code
		}
		video.ModelId = videoLog.ReqModel.Id
		video.ModelName = videoLog.ReqModel.Name
		video.Model = videoLog.ReqModel.Model
		video.ModelType = videoLog.ReqModel.Type
	}

	if videoLog.RealModel != nil {
		video.IsEnablePresetConfig = videoLog.RealModel.IsEnablePresetConfig
		video.PresetConfig = videoLog.RealModel.PresetConfig
		video.IsEnableForward = videoLog.RealModel.IsEnableForward
		video.ForwardConfig = videoLog.RealModel.ForwardConfig
		video.RealModelId = videoLog.RealModel.Id
		video.RealModelName = videoLog.RealModel.Name
		video.RealModel = videoLog.RealModel.Model
	}

	if videoLog.ModelAgent != nil {
		video.ModelAgentId = videoLog.ModelAgent.Id
		video.ModelAgent = &do.ModelAgent{
			ProviderId: videoLog.ModelAgent.ProviderId,
			Name:       videoLog.ModelAgent.Name,
			BaseUrl:    videoLog.ModelAgent.BaseUrl,
			Path:       videoLog.ModelAgent.Path,
			Weight:     videoLog.ModelAgent.Weight,
			Remark:     videoLog.ModelAgent.Remark,
			Status:     videoLog.ModelAgent.Status,
		}
	}

	if videoLog.FallbackModelAgent != nil {
		video.IsEnableFallback = true
		video.FallbackConfig = &mcommon.FallbackConfig{
			ModelAgent:     videoLog.FallbackModelAgent.Id,
			ModelAgentName: videoLog.FallbackModelAgent.Name,
		}
	}

	if videoLog.FallbackModel != nil {
		video.IsEnableFallback = true
		if video.FallbackConfig == nil {
			video.FallbackConfig = new(mcommon.FallbackConfig)
		}
		video.FallbackConfig.Model = videoLog.FallbackModel.Model
		video.FallbackConfig.ModelName = videoLog.FallbackModel.Name
	}

	if videoLog.Key != nil {
		video.Key = videoLog.Key.Key
	}

	if videoLog.VideoRes.Error != nil {

		video.ErrMsg = videoLog.VideoRes.Error.Error()
		openaiApiError := &serrors.ApiError{}
		if errors.As(videoLog.VideoRes.Error, &openaiApiError) {
			video.ErrMsg = openaiApiError.Message
		}

		if common.IsAborted(videoLog.VideoRes.Error) {
			video.Status = 2
		} else {
			video.Status = -1
		}
	}

	if videoLog.RetryInfo != nil {

		video.IsRetry = videoLog.RetryInfo.IsRetry
		video.Retry = &mcommon.Retry{
			IsRetry:    videoLog.RetryInfo.IsRetry,
			RetryCount: videoLog.RetryInfo.RetryCount,
			ErrMsg:     videoLog.RetryInfo.ErrMsg,
		}

		if video.IsRetry {
			video.Status = 3
			video.ErrMsg = videoLog.RetryInfo.ErrMsg
		}
	}

	applyVideoPrivacy(&video, privacy(ctx))

	if _, err := dao.LogVideo.Insert(ctx, video); err != nil {
		logger.Errorf(ctx, "sLog Video error: %v", err)

		if isTooLarge(err) {
			videoLog.VideoReq.RequestData = map[string]any{"error": err.Error()}
		}

		if len(retry) == 10 {
			// 异步写日志失败不能影响网关运行, 用链路ID在运行日志中定位
			logger.Errorf(ctx, "sLog Video retry exhausted, log lost, error: %v", err)
			return
		}

		retry = append(retry, 1)

		time.Sleep(time.Duration(len(retry)*5) * time.Second)

		logger.Errorf(ctx, "sLog Video retry: %d", len(retry))

		s.Video(ctx, videoLog, retry...)
	}
}

// 文件日志
func (s *sLog) File(ctx context.Context, fileLog model.LogFile, retry ...int) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sLog File time: %d", gtime.TimestampMilli()-now)
	}()

	// 不记录此错误日志
	if fileLog.FileRes.Error != nil && checkError(fileLog.FileRes.Error) {
		return
	}

	common.SanitizeSpendForStore(&fileLog.Spend)

	receiveTime, internalTime := logTimes(ctx, fileLog.FileRes.InternalTime)

	file := do.LogFile{
		TraceId:      gtrace.GetTraceID(ctx),
		UserId:       service.Session().GetUserId(ctx),
		AppId:        service.Session().GetAppId(ctx),
		Action:       fileLog.FileReq.Action,
		FileId:       fileLog.FileRes.FileId,
		RequestData:  fileLog.FileReq.RequestData,
		ResponseData: fileLog.FileRes.ResponseData,
		Spend:        fileLog.Spend,
		TotalTime:    fileLog.FileRes.TotalTime,
		InternalTime: internalTime,
		ReceiveTime:  receiveTime,
		ReqTime:      fileLog.FileRes.EnterTime,
		ReqDate:      gtime.NewFromTimeStamp(fileLog.FileRes.EnterTime).Format("Y-m-d"),
		ClientIp:     util.GetClientIpFromCtx(ctx),
		RemoteIp:     g.RequestFromCtx(ctx).GetRemoteIp(),
		LocalIp:      util.GetLocalIp(),
		Status:       1,
		Host:         g.RequestFromCtx(ctx).GetHost(),
		Method:       g.RequestFromCtx(ctx).Method,
		Path:         g.RequestFromCtx(ctx).URL.Path,
		RequestIds:   requestIds(ctx, fileLog.FileRes.RequestIds),
		MsgId:        fileLog.FileRes.MsgId,
		Rid:          service.Session().GetRid(ctx),
	}

	file.RequestIdValues = requestIdValues(file.RequestIds)

	if fileLog.ReqModel != nil {
		file.ProviderId = fileLog.ReqModel.ProviderId
		if provider, err := service.Provider().GetCache(ctx, fileLog.ReqModel.ProviderId); err != nil {
			logger.Error(ctx, err)
		} else {
			file.ProviderName = provider.Name
			file.ProviderCode = provider.Code
		}
		file.ModelId = fileLog.ReqModel.Id
		file.ModelName = fileLog.ReqModel.Name
		file.Model = fileLog.ReqModel.Model
		file.ModelType = fileLog.ReqModel.Type
	}

	if fileLog.RealModel != nil {
		file.IsEnablePresetConfig = fileLog.RealModel.IsEnablePresetConfig
		file.PresetConfig = fileLog.RealModel.PresetConfig
		file.IsEnableForward = fileLog.RealModel.IsEnableForward
		file.ForwardConfig = fileLog.RealModel.ForwardConfig
		file.RealModelId = fileLog.RealModel.Id
		file.RealModelName = fileLog.RealModel.Name
		file.RealModel = fileLog.RealModel.Model
	}

	if fileLog.ModelAgent != nil {
		file.ModelAgentId = fileLog.ModelAgent.Id
		file.ModelAgent = &do.ModelAgent{
			ProviderId: fileLog.ModelAgent.ProviderId,
			Name:       fileLog.ModelAgent.Name,
			BaseUrl:    fileLog.ModelAgent.BaseUrl,
			Path:       fileLog.ModelAgent.Path,
			Weight:     fileLog.ModelAgent.Weight,
			Remark:     fileLog.ModelAgent.Remark,
			Status:     fileLog.ModelAgent.Status,
		}
	}

	if fileLog.FallbackModelAgent != nil {
		file.IsEnableFallback = true
		file.FallbackConfig = &mcommon.FallbackConfig{
			ModelAgent:     fileLog.FallbackModelAgent.Id,
			ModelAgentName: fileLog.FallbackModelAgent.Name,
		}
	}

	if fileLog.FallbackModel != nil {
		file.IsEnableFallback = true
		if file.FallbackConfig == nil {
			file.FallbackConfig = new(mcommon.FallbackConfig)
		}
		file.FallbackConfig.Model = fileLog.FallbackModel.Model
		file.FallbackConfig.ModelName = fileLog.FallbackModel.Name
	}

	if fileLog.Key != nil {
		file.Key = fileLog.Key.Key
	}

	if fileLog.FileRes.Error != nil {

		file.ErrMsg = fileLog.FileRes.Error.Error()
		openaiApiError := &serrors.ApiError{}
		if errors.As(fileLog.FileRes.Error, &openaiApiError) {
			file.ErrMsg = openaiApiError.Message
		}

		if common.IsAborted(fileLog.FileRes.Error) {
			file.Status = 2
		} else {
			file.Status = -1
		}
	}

	if fileLog.RetryInfo != nil {

		file.IsRetry = fileLog.RetryInfo.IsRetry
		file.Retry = &mcommon.Retry{
			IsRetry:    fileLog.RetryInfo.IsRetry,
			RetryCount: fileLog.RetryInfo.RetryCount,
			ErrMsg:     fileLog.RetryInfo.ErrMsg,
		}

		if file.IsRetry {
			file.Status = 3
			file.ErrMsg = fileLog.RetryInfo.ErrMsg
		}
	}

	applyFilePrivacy(&file, privacy(ctx))

	if _, err := dao.LogFile.Insert(ctx, file); err != nil {
		logger.Errorf(ctx, "sLog File error: %v", err)

		if isTooLarge(err) {
			fileLog.FileReq.RequestData = map[string]any{"error": err.Error()}
		}

		if len(retry) == 10 {
			// 异步写日志失败不能影响网关运行, 用链路ID在运行日志中定位
			logger.Errorf(ctx, "sLog File retry exhausted, log lost, error: %v", err)
			return
		}

		retry = append(retry, 1)

		time.Sleep(time.Duration(len(retry)*5) * time.Second)

		logger.Errorf(ctx, "sLog File retry: %d", len(retry))

		s.File(ctx, fileLog, retry...)
	}
}

// 批处理日志
func (s *sLog) Batch(ctx context.Context, batchLog model.LogBatch, retry ...int) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sLog Batch time: %d", gtime.TimestampMilli()-now)
	}()

	// 不记录此错误日志
	if batchLog.BatchRes.Error != nil && checkError(batchLog.BatchRes.Error) {
		return
	}

	common.SanitizeSpendForStore(&batchLog.Spend)

	receiveTime, internalTime := logTimes(ctx, batchLog.BatchRes.InternalTime)

	batch := do.LogBatch{
		TraceId:      gtrace.GetTraceID(ctx),
		UserId:       service.Session().GetUserId(ctx),
		AppId:        service.Session().GetAppId(ctx),
		Action:       batchLog.BatchReq.Action,
		BatchId:      batchLog.BatchRes.BatchId,
		RequestData:  batchLog.BatchReq.RequestData,
		ResponseData: batchLog.BatchRes.ResponseData,
		Spend:        batchLog.Spend,
		TotalTime:    batchLog.BatchRes.TotalTime,
		InternalTime: internalTime,
		ReceiveTime:  receiveTime,
		ReqTime:      batchLog.BatchRes.EnterTime,
		ReqDate:      gtime.NewFromTimeStamp(batchLog.BatchRes.EnterTime).Format("Y-m-d"),
		ClientIp:     util.GetClientIpFromCtx(ctx),
		RemoteIp:     g.RequestFromCtx(ctx).GetRemoteIp(),
		LocalIp:      util.GetLocalIp(),
		Status:       1,
		Host:         g.RequestFromCtx(ctx).GetHost(),
		Method:       g.RequestFromCtx(ctx).Method,
		Path:         g.RequestFromCtx(ctx).URL.Path,
		RequestIds:   requestIds(ctx, batchLog.BatchRes.RequestIds),
		MsgId:        batchLog.BatchRes.MsgId,
		Rid:          service.Session().GetRid(ctx),
	}

	batch.RequestIdValues = requestIdValues(batch.RequestIds)

	if batchLog.ReqModel != nil {
		batch.ProviderId = batchLog.ReqModel.ProviderId
		if provider, err := service.Provider().GetCache(ctx, batchLog.ReqModel.ProviderId); err != nil {
			logger.Error(ctx, err)
		} else {
			batch.ProviderName = provider.Name
			batch.ProviderCode = provider.Code
		}
		batch.ModelId = batchLog.ReqModel.Id
		batch.ModelName = batchLog.ReqModel.Name
		batch.Model = batchLog.ReqModel.Model
		batch.ModelType = batchLog.ReqModel.Type
	}

	if batchLog.RealModel != nil {
		batch.IsEnablePresetConfig = batchLog.RealModel.IsEnablePresetConfig
		batch.PresetConfig = batchLog.RealModel.PresetConfig
		batch.IsEnableForward = batchLog.RealModel.IsEnableForward
		batch.ForwardConfig = batchLog.RealModel.ForwardConfig
		batch.RealModelId = batchLog.RealModel.Id
		batch.RealModelName = batchLog.RealModel.Name
		batch.RealModel = batchLog.RealModel.Model
	}

	if batchLog.ModelAgent != nil {
		batch.ModelAgentId = batchLog.ModelAgent.Id
		batch.ModelAgent = &do.ModelAgent{
			ProviderId: batchLog.ModelAgent.ProviderId,
			Name:       batchLog.ModelAgent.Name,
			BaseUrl:    batchLog.ModelAgent.BaseUrl,
			Path:       batchLog.ModelAgent.Path,
			Weight:     batchLog.ModelAgent.Weight,
			Remark:     batchLog.ModelAgent.Remark,
			Status:     batchLog.ModelAgent.Status,
		}
	}

	if batchLog.FallbackModelAgent != nil {
		batch.IsEnableFallback = true
		batch.FallbackConfig = &mcommon.FallbackConfig{
			ModelAgent:     batchLog.FallbackModelAgent.Id,
			ModelAgentName: batchLog.FallbackModelAgent.Name,
		}
	}

	if batchLog.FallbackModel != nil {
		batch.IsEnableFallback = true
		if batch.FallbackConfig == nil {
			batch.FallbackConfig = new(mcommon.FallbackConfig)
		}
		batch.FallbackConfig.Model = batchLog.FallbackModel.Model
		batch.FallbackConfig.ModelName = batchLog.FallbackModel.Name
	}

	if batchLog.Key != nil {
		batch.Key = batchLog.Key.Key
	}

	if batchLog.BatchRes.Error != nil {

		batch.ErrMsg = batchLog.BatchRes.Error.Error()
		openaiApiError := &serrors.ApiError{}
		if errors.As(batchLog.BatchRes.Error, &openaiApiError) {
			batch.ErrMsg = openaiApiError.Message
		}

		if common.IsAborted(batchLog.BatchRes.Error) {
			batch.Status = 2
		} else {
			batch.Status = -1
		}
	}

	if batchLog.RetryInfo != nil {

		batch.IsRetry = batchLog.RetryInfo.IsRetry
		batch.Retry = &mcommon.Retry{
			IsRetry:    batchLog.RetryInfo.IsRetry,
			RetryCount: batchLog.RetryInfo.RetryCount,
			ErrMsg:     batchLog.RetryInfo.ErrMsg,
		}

		if batch.IsRetry {
			batch.Status = 3
			batch.ErrMsg = batchLog.RetryInfo.ErrMsg
		}
	}

	applyBatchPrivacy(&batch, privacy(ctx))

	if _, err := dao.LogBatch.Insert(ctx, batch); err != nil {
		logger.Errorf(ctx, "sLog Batch error: %v", err)

		if isTooLarge(err) {
			batchLog.BatchReq.RequestData = map[string]any{"error": err.Error()}
		}

		if len(retry) == 10 {
			// 异步写日志失败不能影响网关运行, 用链路ID在运行日志中定位
			logger.Errorf(ctx, "sLog Batch retry exhausted, log lost, error: %v", err)
			return
		}

		retry = append(retry, 1)

		time.Sleep(time.Duration(len(retry)*5) * time.Second)

		logger.Errorf(ctx, "sLog Batch retry: %d", len(retry))

		s.Batch(ctx, batchLog, retry...)
	}
}

// 通用日志
func (s *sLog) General(ctx context.Context, generalLog model.LogGeneral, retry ...int) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sLog General time: %d", gtime.TimestampMilli()-now)
	}()

	// 不记录此错误日志
	if generalLog.GeneralRes.Error != nil && checkError(generalLog.GeneralRes.Error) {
		return
	}

	common.SanitizeSpendForStore(&generalLog.Spend)

	receiveTime, internalTime := logTimes(ctx, generalLog.GeneralRes.InternalTime)

	general := do.LogGeneral{
		TraceId:      gtrace.GetTraceID(ctx),
		UserId:       service.Session().GetUserId(ctx),
		AppId:        service.Session().GetAppId(ctx),
		Action:       generalLog.Action,
		RequestData:  generalLog.GeneralReq.RequestData,
		ResponseData: generalLog.GeneralRes.ResponseData,
		Stream:       generalLog.GeneralReq.Stream,
		Completion:   generalLog.GeneralRes.Completion,
		Spend:        generalLog.Spend,
		ConnTime:     generalLog.GeneralRes.ConnTime,
		Duration:     generalLog.GeneralRes.Duration,
		TotalTime:    generalLog.GeneralRes.TotalTime,
		InternalTime: internalTime,
		ReceiveTime:  receiveTime,
		ReqTime:      generalLog.GeneralRes.EnterTime,
		ReqDate:      gtime.NewFromTimeStamp(generalLog.GeneralRes.EnterTime).Format("Y-m-d"),
		ClientIp:     util.GetClientIpFromCtx(ctx),
		RemoteIp:     g.RequestFromCtx(ctx).GetRemoteIp(),
		LocalIp:      util.GetLocalIp(),
		Status:       1,
		Host:         g.RequestFromCtx(ctx).GetHost(),
		Method:       g.RequestFromCtx(ctx).Method,
		Path:         g.RequestFromCtx(ctx).URL.Path,
		RequestIds:   requestIds(ctx, generalLog.GeneralRes.RequestIds),
		MsgId:        generalLog.GeneralRes.MsgId,
		Rid:          service.Session().GetRid(ctx),
	}

	general.RequestIdValues = requestIdValues(general.RequestIds)

	if generalLog.ReqModel != nil {
		general.ProviderId = generalLog.ReqModel.ProviderId
		if provider, err := service.Provider().GetCache(ctx, generalLog.ReqModel.ProviderId); err != nil {
			logger.Error(ctx, err)
		} else {
			general.ProviderName = provider.Name
			general.ProviderCode = provider.Code
		}
		general.ModelId = generalLog.ReqModel.Id
		general.ModelName = generalLog.ReqModel.Name
		general.Model = generalLog.ReqModel.Model
		general.ModelType = generalLog.ReqModel.Type
	}

	if generalLog.RealModel != nil {
		general.IsEnablePresetConfig = generalLog.RealModel.IsEnablePresetConfig
		general.PresetConfig = generalLog.RealModel.PresetConfig
		general.IsEnableForward = generalLog.RealModel.IsEnableForward
		general.ForwardConfig = generalLog.RealModel.ForwardConfig
		general.RealModelId = generalLog.RealModel.Id
		general.RealModelName = generalLog.RealModel.Name
		general.RealModel = generalLog.RealModel.Model
	}

	if generalLog.ModelAgent != nil {
		general.ModelAgentId = generalLog.ModelAgent.Id
		general.ModelAgent = &do.ModelAgent{
			ProviderId: generalLog.ModelAgent.ProviderId,
			Name:       generalLog.ModelAgent.Name,
			BaseUrl:    generalLog.ModelAgent.BaseUrl,
			Path:       generalLog.ModelAgent.Path,
			Weight:     generalLog.ModelAgent.Weight,
			Remark:     generalLog.ModelAgent.Remark,
			Status:     generalLog.ModelAgent.Status,
		}
	}

	if generalLog.FallbackModelAgent != nil {
		general.IsEnableFallback = true
		general.FallbackConfig = &mcommon.FallbackConfig{
			ModelAgent:     generalLog.FallbackModelAgent.Id,
			ModelAgentName: generalLog.FallbackModelAgent.Name,
		}
	}

	if generalLog.FallbackModel != nil {
		general.IsEnableFallback = true
		if general.FallbackConfig == nil {
			general.FallbackConfig = new(mcommon.FallbackConfig)
		}
		general.FallbackConfig.Model = generalLog.FallbackModel.Model
		general.FallbackConfig.ModelName = generalLog.FallbackModel.Name
	}

	if generalLog.Key != nil {
		general.Key = generalLog.Key.Key
	}

	if generalLog.GeneralRes.Error != nil {

		general.ErrMsg = generalLog.GeneralRes.Error.Error()
		openaiApiError := &serrors.ApiError{}
		if errors.As(generalLog.GeneralRes.Error, &openaiApiError) {
			general.ErrMsg = openaiApiError.Message
		}

		if common.IsAborted(generalLog.GeneralRes.Error) {
			general.Status = 2
		} else {
			general.Status = -1
		}
	}

	if generalLog.RetryInfo != nil {

		general.IsRetry = generalLog.RetryInfo.IsRetry
		general.Retry = &mcommon.Retry{
			IsRetry:    generalLog.RetryInfo.IsRetry,
			RetryCount: generalLog.RetryInfo.RetryCount,
			ErrMsg:     generalLog.RetryInfo.ErrMsg,
		}

		if general.IsRetry {
			general.Status = 3
			general.ErrMsg = generalLog.RetryInfo.ErrMsg
		}
	}

	applyGeneralPrivacy(&general, privacy(ctx))

	if _, err := dao.LogGeneral.Insert(ctx, general); err != nil {
		logger.Errorf(ctx, "sLog General error: %v", err)

		if isTooLarge(err) {
			generalLog.GeneralReq.RequestData = map[string]any{"error": err.Error()}
		}

		if len(retry) == 10 {
			// 异步写日志失败不能影响网关运行, 用链路ID在运行日志中定位
			logger.Errorf(ctx, "sLog General retry exhausted, log lost, error: %v", err)
			return
		}

		retry = append(retry, 1)

		time.Sleep(time.Duration(len(retry)*5) * time.Second)

		logger.Errorf(ctx, "sLog General retry: %d", len(retry))

		s.General(ctx, generalLog, retry...)
	}
}

// 判断是否为可记录的图像 URL(http/https 或本服务转储后的相对路径), 避免把 base64 误记为 url.
// 注意: 不可用单独的 "/" 前缀判断 — JPEG 的 base64 常以 /9j/ 开头, 会被误判为 URL 写入日志.
func isLogImageUrl(s string) bool {

	if s == "" {
		return false
	}

	if gstr.HasPrefix(s, "http://") || gstr.HasPrefix(s, "https://") {
		return true
	}

	// 仅匹配转储生成的相对路径, 避免把 base64 当 URL
	if gstr.HasPrefix(s, "/public/") || gstr.HasPrefix(s, "/open/image/") {
		return true
	}

	return false
}

func checkError(err error) bool {
	return errors.Is(err, errors.ERR_MODEL_NOT_FOUND) ||
		errors.Is(err, errors.ERR_MODEL_DISABLED) ||
		errors.Is(err, errors.ERR_GROUP_NOT_FOUND) ||
		errors.Is(err, errors.ERR_GROUP_DISABLED) ||
		errors.Is(err, errors.ERR_GROUP_EXPIRED) ||
		errors.Is(err, errors.ERR_GROUP_INSUFFICIENT_QUOTA)
}

func isTooLarge(err error) bool {

	if err.Error() == "an inserted document is too large" {
		return true
	}

	var cmdErr mongo.CommandError
	if errors.As(err, &cmdErr) {
		if cmdErr.Code == 10334 || cmdErr.Name == "BSONObjectTooLarge" {
			return true
		}
	}

	if errStr := err.Error(); strings.Contains(errStr, "TooLarge") || strings.Contains(errStr, "too large") {
		return true
	}

	return false
}

func logTimes(ctx context.Context, internalTime int64) (int64, int64) {

	receiveTime := g.RequestFromCtx(ctx).GetCtxVar(consts.RECEIVE_TIME_KEY).Int64()
	if internalTime < 0 {
		internalTime = 0
	}

	return receiveTime, internalTime
}

func requestIds(ctx context.Context, ids map[string]string) map[string]string {

	// 必须用 ids != nil 而不是 len(ids) > 0: 日志是异步写的, 重试后 live session
	// 里已经是下一次尝试的 RequestIds. 空快照也要原样落下, 不能回落到当前 session.
	if ids != nil {
		return ids
	}

	return service.Session().GetUpstreamRequestIds(ctx)
}

// 提取上游请求ID的值(去重), 单独存成数组字段建索引, 用于日志搜索.
// RequestIds 的 key 是不固定的响应头名, 无法直接按值建索引.
func requestIdValues(ids map[string]string) []string {

	if len(ids) == 0 {
		return nil
	}

	values := make([]string, 0, len(ids))
	for _, value := range ids {
		for _, v := range strings.Split(value, ",") {
			if v = strings.TrimSpace(v); v != "" && !slices.Contains(values, v) {
				values = append(values, v)
			}
		}
	}

	if len(values) == 0 {
		return nil
	}

	return values
}
