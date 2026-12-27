package common

import (
	"context"
	"math"
	"slices"
	"unicode/utf8"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/text/gstr"
	"github.com/gogf/gf/v2/util/gconv"
	sconsts "github.com/iimeta/fastapi-sdk/v2/consts"
	smodel "github.com/iimeta/fastapi-sdk/v2/model"
	"github.com/iimeta/fastapi-sdk/v2/tiktoken"
	"github.com/iimeta/fastapi-sdk/v2/xai"
	"github.com/iimeta/fastapi/v2/internal/consts"
	"github.com/iimeta/fastapi/v2/internal/model"
	"github.com/iimeta/fastapi/v2/internal/model/common"
	"github.com/iimeta/fastapi/v2/utility/logger"
)

// 计算花费
func Billing(ctx context.Context, mak *MAK, billingData *common.BillingData, billingItems ...string) (spend common.Spend) {

	if billingItems == nil {
		billingItems = mak.ReqModel.Pricing.BillingItems
	}

	spend.BillingRule = mak.ReqModel.Pricing.BillingRule
	spend.BillingMethods = mak.ReqModel.Pricing.BillingMethods
	spend.BillingItems = billingItems
	spend.CurrencySymbol = mak.ReqModel.Pricing.CurrencySymbol
	if mak.Group != nil {
		spend.GroupBillingMethods = mak.Group.BillingMethods
	}
	if mak.AppKey != nil {
		spend.AppKeyBillingMethods = mak.AppKey.BillingMethods
	}

	billImageGeneration, billOnce := onceBillingFlags(billingItems, spend.GroupBillingMethods, spend.AppKeyBillingMethods)

	for _, billingItem := range billingItems {
		switch billingItem {
		case "text":
			text(ctx, mak, billingData, &spend)
		case "text_cache":
			textCache(ctx, mak, billingData, &spend)
		case "tiered_text":
			tieredText(ctx, mak, billingData, &spend)
		case "tiered_text_cache":
			tieredTextCache(ctx, mak, billingData, &spend)
		case "image":
			image(ctx, mak, billingData, &spend)
		case "image_generation":
			imageGeneration(ctx, mak, billingData, &spend)
		case "layer_decomp":
			layerDecomp(ctx, mak, billingData, &spend)
		case "image_cache":
			imageCache(ctx, mak, billingData, &spend)
		case "vision":
			vision(ctx, mak, billingData, &spend)
		case "audio":
			audio(ctx, mak, billingData, &spend)
		case "audio_cache":
			audioCache(ctx, mak, billingData, &spend)
		case "video_generation":
			videoGeneration(ctx, mak, billingData, &spend)
		case "search":
			search(ctx, mak, billingData, &spend)
		case "once":
			once(ctx, mak, billingData, &spend)
		}
	}

	if spend.Text != nil {
		spend.TotalSpendTokens += spend.Text.SpendTokens
	}

	if spend.TextCache != nil {
		spend.TotalSpendTokens += spend.TextCache.SpendTokens
	}

	if spend.TieredText != nil {
		spend.TotalSpendTokens += spend.TieredText.SpendTokens
	}

	if spend.TieredTextCache != nil {
		spend.TotalSpendTokens += spend.TieredTextCache.SpendTokens
	}

	if spend.Image != nil {
		spend.TotalSpendTokens += spend.Image.SpendTokens
	}

	if spend.ImageCache != nil {
		spend.TotalSpendTokens += spend.ImageCache.SpendTokens
	}

	if spend.ImageGeneration != nil && billImageGeneration {
		spend.TotalSpendTokens = spend.ImageGeneration.SpendTokens
	}

	if spend.LayerDecomp != nil {
		spend.TotalSpendTokens += spend.LayerDecomp.SpendTokens
	}

	if spend.Vision != nil {
		spend.TotalSpendTokens += spend.Vision.SpendTokens
	}

	if spend.Audio != nil {
		spend.TotalSpendTokens += spend.Audio.SpendTokens
	}

	if spend.AudioCache != nil {
		spend.TotalSpendTokens += spend.AudioCache.SpendTokens
	}

	if spend.Video != nil {
		spend.TotalSpendTokens += spend.Video.SpendTokens
	}

	if spend.VideoGeneration != nil {
		spend.TotalSpendTokens += spend.VideoGeneration.SpendTokens
	}

	if spend.VideoCache != nil {
		spend.TotalSpendTokens += spend.VideoCache.SpendTokens
	}

	if spend.Search != nil {
		spend.TotalSpendTokens += spend.Search.SpendTokens
	}

	if spend.Once != nil && billOnce {
		spend.TotalSpendTokens = spend.Once.SpendTokens
	}

	applyCostTicks(mak.ReqModel.Pricing.BillingRule, billingData.Usage, &spend)

	// 模型时段折扣
	if mak.ReqModel.TimeRules != nil {
		if modelTimeRule := MatchTimeRule(ctx, mak.ReqModel.TimeRules); modelTimeRule != nil {
			spend.ModelTimeRule = modelTimeRule
			spend.TotalSpendTokens = discountTokens(spend.TotalSpendTokens, modelTimeRule.Discount)
		}
	}

	// 分组时段折扣
	if mak.Group != nil {
		spend.GroupId = mak.Group.Id
		spend.GroupName = mak.Group.Name
		if groupTimeRule := MatchTimeRule(ctx, mak.Group.TimeRules, mak.ReqModel); groupTimeRule != nil {
			spend.GroupTimeRule = groupTimeRule
			spend.TotalSpendTokens = discountTokens(spend.TotalSpendTokens, groupTimeRule.Discount)
		}
	}

	if billingData.Usage != nil {
		alignTicksOnlySpend(&spend, billingData.Usage)
	}

	return spend
}

// 文本
func text(ctx context.Context, mak *MAK, billingData *common.BillingData, spend *common.Spend) {

	model := mak.ReqModel.Model
	if !tiktoken.IsEncodingForModel(model) {
		model = consts.DEFAULT_MODEL
	}

	if billingData.Usage == nil {
		billingData.Usage = new(smodel.Usage)
	}

	if mak.ReqModel.Type == 2 || mak.ReqModel.Type == 3 || mak.ReqModel.Type == 4 {

		if spend.Text == nil {
			spend.Text = new(common.TextSpend)
		}

		serviceTier := "all"
		if billingData.ServiceTier != "" {
			serviceTier = billingData.ServiceTier
		} else if billingData.ChatCompletionRequest.ServiceTier != "" {
			serviceTier = billingData.ChatCompletionRequest.ServiceTier
		}

		mode := "all"
		if billingData.ChatCompletionRequest.EnableThinking != nil {
			if *billingData.ChatCompletionRequest.EnableThinking {
				mode = "thinking"
			} else {
				mode = "non_thinking"
			}
		}

		var allText *common.TextPricing

		for i, text := range mak.ReqModel.Pricing.Text {

			if text.Mode != "" && mode != text.Mode {
				if i == len(mak.ReqModel.Pricing.Text)-1 {
					if allText != nil {
						spend.Text.Pricing = allText
					} else {
						spend.Text.Pricing = text
					}
				}
				continue
			}

			configTier := text.ServiceTier
			if configTier == "" {
				configTier = "all"
			}

			if serviceTier == configTier {
				spend.Text.Pricing = text
				break
			}

			if configTier == "all" && allText == nil {
				allText = text
			}

			if i == len(mak.ReqModel.Pricing.Text)-1 {
				if allText != nil {
					spend.Text.Pricing = allText
				} else {
					spend.Text.Pricing = text
				}
			}
		}

		if spend.Text.InputTokens = billingData.Usage.InputTokensDetails.TextTokens; spend.Text.InputTokens <= 0 {
			spend.Text.InputTokens = billingData.Usage.PromptTokens
		}
		if spend.Text.OutputTokens = billingData.Usage.CompletionTokensDetails.TextTokens; spend.Text.OutputTokens <= 0 {
			spend.Text.OutputTokens = billingData.Usage.CompletionTokens
		}
		spend.Text.ReasoningTokens = billingData.Usage.OutputTokensDetails.ReasoningTokens
		spend.Text.SpendTokens = int(math.Ceil(float64(spend.Text.InputTokens)*spend.Text.Pricing.InputRatio)) + int(math.Ceil(float64(spend.Text.OutputTokens)*spend.Text.Pricing.OutputRatio)) + int(math.Ceil(float64(spend.Text.ReasoningTokens)*spend.Text.Pricing.ReasoningRatio))

		return
	}

	if spend.Text == nil {
		spend.Text = new(common.TextSpend)
	}

	if mak.ReqModel.Pricing.BillingRule == 2 || billingData.IsAborted || isUsageMissing(billingData) {

		var (
			promptTokens     int
			completionTokens int
		)

		if mak.ReqModel.Type == 100 {

			if len(billingData.ChatCompletionRequest.Messages) > 0 {

				if multiContent, ok := billingData.ChatCompletionRequest.Messages[len(billingData.ChatCompletionRequest.Messages)-1].Content.([]any); ok {

					for _, value := range multiContent {
						if content, ok := value.(map[string]any); ok {
							if content["type"] == "text" {
								promptTokens += TokensFromString(ctx, mak.ReqModel.Model, gconv.String(content))
							}
						} else {
							promptTokens += TokensFromString(ctx, mak.ReqModel.Model, gconv.String(value))
						}
					}

				} else {
					promptTokens = TokensFromMessages(ctx, model, billingData.ChatCompletionRequest.Messages)
				}
			}

		} else {
			promptTokens = TokensFromMessages(ctx, model, billingData.ChatCompletionRequest.Messages)
		}

		if billingData.Completion != "" {
			completionTokens = TokensFromString(ctx, model, billingData.Completion)
		}

		if promptTokens > billingData.Usage.PromptTokens {
			billingData.Usage.PromptTokens = promptTokens
		}

		if completionTokens > billingData.Usage.CompletionTokens {
			billingData.Usage.CompletionTokens = completionTokens
		}

		if promptTokens+completionTokens > billingData.Usage.TotalTokens {
			billingData.Usage.TotalTokens = promptTokens + completionTokens
		}
	}

	serviceTier := "all"
	if billingData.ServiceTier != "" {
		serviceTier = billingData.ServiceTier
	} else if billingData.ChatCompletionRequest.ServiceTier != "" {
		serviceTier = billingData.ChatCompletionRequest.ServiceTier
	}

	mode := "all"
	if billingData.ChatCompletionRequest.EnableThinking != nil {
		if *billingData.ChatCompletionRequest.EnableThinking {
			mode = "thinking"
		} else {
			mode = "non_thinking"
		}
	}

	var allText *common.TextPricing

	for i, text := range mak.ReqModel.Pricing.Text {

		if text.Mode != "" && mode != text.Mode {
			if i == len(mak.ReqModel.Pricing.Text)-1 {
				if allText != nil {
					spend.Text.Pricing = allText
				} else {
					spend.Text.Pricing = text
				}
			}
			continue
		}

		configTier := text.ServiceTier
		if configTier == "" {
			configTier = "all"
		}

		if serviceTier == configTier {
			spend.Text.Pricing = text
			break
		}

		if configTier == "all" && allText == nil {
			allText = text
		}

		if i == len(mak.ReqModel.Pricing.Text)-1 {
			if allText != nil {
				spend.Text.Pricing = allText
			} else {
				spend.Text.Pricing = text
			}
		}
	}

	if spend.Text.InputTokens = billingData.Usage.PromptTokens - billingData.Usage.PromptTokensDetails.CachedTokens - billingData.Usage.PromptTokensDetails.CacheWriteTokens; spend.Text.InputTokens <= 0 {
		spend.Text.InputTokens = billingData.Usage.PromptTokens
	}
	if spend.Text.OutputTokens = billingData.Usage.CompletionTokens - billingData.Usage.OutputTokensDetails.ReasoningTokens; spend.Text.OutputTokens <= 0 || spend.Text.Pricing.ReasoningRatio <= 0 {
		spend.Text.OutputTokens = billingData.Usage.CompletionTokens
	}
	spend.Text.ReasoningTokens = billingData.Usage.OutputTokensDetails.ReasoningTokens
	spend.Text.SpendTokens = int(math.Ceil(float64(spend.Text.InputTokens)*spend.Text.Pricing.InputRatio)) + int(math.Ceil(float64(spend.Text.OutputTokens)*spend.Text.Pricing.OutputRatio)) + int(math.Ceil(float64(spend.Text.ReasoningTokens)*spend.Text.Pricing.ReasoningRatio))
}

// 文本缓存
func textCache(ctx context.Context, mak *MAK, billingData *common.BillingData, spend *common.Spend) {

	if spend.TextCache == nil {
		spend.TextCache = new(common.CacheSpend)
	}

	if billingData.Usage == nil {
		billingData.Usage = new(smodel.Usage)
	}

	if billingData.Usage.PromptTokensDetails.CachedTokens > 0 {
		spend.TextCache.ReadTokens += billingData.Usage.PromptTokensDetails.CachedTokens
	}

	if billingData.Usage.CompletionTokensDetails.CachedTokens > 0 {
		spend.TextCache.ReadTokens += billingData.Usage.CompletionTokensDetails.CachedTokens
	}

	if billingData.Usage.PromptTokensDetails.CacheWriteTokens > 0 {
		spend.TextCache.WriteTokens += billingData.Usage.PromptTokensDetails.CacheWriteTokens
	}

	// Claude
	if billingData.Usage.CacheReadInputTokens > 0 && billingData.Usage.CacheReadInputTokens != billingData.Usage.PromptTokensDetails.CachedTokens {
		spend.TextCache.ReadTokens += billingData.Usage.CacheReadInputTokens
	}

	// Claude
	if billingData.Usage.CacheCreationInputTokens > 0 && billingData.Usage.CacheCreationInputTokens != billingData.Usage.PromptTokensDetails.CacheWriteTokens {
		spend.TextCache.WriteTokens += billingData.Usage.CacheCreationInputTokens
	}

	// Claude 5分钟缓存写入
	if billingData.Usage.CacheCreation5MInputTokens > 0 {
		spend.TextCache.Write5MTokens += billingData.Usage.CacheCreation5MInputTokens
	}

	// Claude 1小时缓存写入
	if billingData.Usage.CacheCreation1HInputTokens > 0 {
		spend.TextCache.Write1HTokens += billingData.Usage.CacheCreation1HInputTokens
	}

	serviceTier := "all"
	if billingData.ServiceTier != "" {
		serviceTier = billingData.ServiceTier
	} else if billingData.ChatCompletionRequest.ServiceTier != "" {
		serviceTier = billingData.ChatCompletionRequest.ServiceTier
	}

	mode := "all"
	if billingData.ChatCompletionRequest.EnableThinking != nil {
		if *billingData.ChatCompletionRequest.EnableThinking {
			mode = "thinking"
		} else {
			mode = "non_thinking"
		}
	}

	var allTextCache *common.CachePricing

	for i, textCache := range mak.ReqModel.Pricing.TextCache {

		if textCache.Mode != "" && mode != textCache.Mode {
			if i == len(mak.ReqModel.Pricing.TextCache)-1 {
				if allTextCache != nil {
					spend.TextCache.Pricing = allTextCache
				} else {
					spend.TextCache.Pricing = textCache
				}
			}
			continue
		}

		configTier := textCache.ServiceTier
		if configTier == "" {
			configTier = "all"
		}

		if serviceTier == configTier {
			spend.TextCache.Pricing = textCache
			break
		}

		if configTier == "all" && allTextCache == nil {
			allTextCache = textCache
		}

		if i == len(mak.ReqModel.Pricing.TextCache)-1 {
			if allTextCache != nil {
				spend.TextCache.Pricing = allTextCache
			} else {
				spend.TextCache.Pricing = textCache
			}
		}
	}

	if spend.TextCache.Pricing.Write5MRatio > 0 || spend.TextCache.Pricing.Write1HRatio > 0 {
		spend.TextCache.SpendTokens = int(math.Ceil(float64(spend.TextCache.ReadTokens)*spend.TextCache.Pricing.ReadRatio)) +
			int(math.Ceil(float64(spend.TextCache.Write5MTokens)*spend.TextCache.Pricing.Write5MRatio)) +
			int(math.Ceil(float64(spend.TextCache.Write1HTokens)*spend.TextCache.Pricing.Write1HRatio))
	} else {
		spend.TextCache.SpendTokens = int(math.Ceil(float64(spend.TextCache.ReadTokens)*spend.TextCache.Pricing.ReadRatio)) + int(math.Ceil(float64(spend.TextCache.WriteTokens)*spend.TextCache.Pricing.WriteRatio))
	}
}

// 阶梯文本
func tieredText(ctx context.Context, mak *MAK, billingData *common.BillingData, spend *common.Spend) {

	model := mak.ReqModel.Model
	if !tiktoken.IsEncodingForModel(model) {
		model = consts.DEFAULT_MODEL
	}

	if billingData.Usage == nil {
		billingData.Usage = new(smodel.Usage)
	}

	if mak.ReqModel.Pricing.BillingRule == 2 || billingData.IsAborted || isUsageMissing(billingData) {

		var (
			promptTokens     int
			completionTokens int
		)

		if mak.ReqModel.Type == 100 {

			if len(billingData.ChatCompletionRequest.Messages) > 0 {

				if multiContent, ok := billingData.ChatCompletionRequest.Messages[len(billingData.ChatCompletionRequest.Messages)-1].Content.([]any); ok {

					for _, value := range multiContent {
						if content, ok := value.(map[string]any); ok {
							if content["type"] == "text" {
								promptTokens += TokensFromString(ctx, mak.ReqModel.Model, gconv.String(content))
							}
						} else {
							promptTokens += TokensFromString(ctx, mak.ReqModel.Model, gconv.String(value))
						}
					}

				} else {
					promptTokens = TokensFromMessages(ctx, model, billingData.ChatCompletionRequest.Messages)
				}
			}

		} else {
			promptTokens = TokensFromMessages(ctx, model, billingData.ChatCompletionRequest.Messages)
		}

		if billingData.Completion != "" {
			completionTokens = TokensFromString(ctx, model, billingData.Completion)
		}

		if promptTokens > billingData.Usage.PromptTokens {
			billingData.Usage.PromptTokens = promptTokens
		}

		if completionTokens > billingData.Usage.CompletionTokens {
			billingData.Usage.CompletionTokens = completionTokens
		}

		if promptTokens+completionTokens > billingData.Usage.TotalTokens {
			billingData.Usage.TotalTokens = promptTokens + completionTokens
		}
	}

	if spend.TieredText == nil {
		spend.TieredText = new(common.TextSpend)
	}

	serviceTier := "all"
	if billingData.ServiceTier != "" {
		serviceTier = billingData.ServiceTier
	} else if billingData.ChatCompletionRequest.ServiceTier != "" {
		serviceTier = billingData.ChatCompletionRequest.ServiceTier
	}

	mode := "all"
	if billingData.ChatCompletionRequest.EnableThinking != nil {
		if *billingData.ChatCompletionRequest.EnableThinking {
			mode = "thinking"
		} else {
			mode = "non_thinking"
		}
	}

	promptTokens := billingData.Usage.PromptTokens

	if billingData.Usage.CompletionTokens > promptTokens {
		promptTokens = billingData.Usage.CompletionTokens
	}

	if billingData.Usage.OutputTokensDetails.ReasoningTokens > promptTokens {
		promptTokens = billingData.Usage.OutputTokensDetails.ReasoningTokens
	}

	if mode != "all" && !slices.ContainsFunc(mak.ReqModel.Pricing.TieredText, func(tieredText *common.TextPricing) bool {
		return mode == tieredText.Mode && promptTokens > tieredText.Gt && promptTokens <= tieredText.Lte
	}) {
		mode = "all"
	}

	var allTieredText *common.TextPricing

	for i, tieredText := range mak.ReqModel.Pricing.TieredText {

		if mode == tieredText.Mode && promptTokens > tieredText.Gt && promptTokens <= tieredText.Lte {

			configTier := tieredText.ServiceTier
			if configTier == "" {
				configTier = "all"
			}

			if serviceTier == configTier {
				spend.TieredText.Pricing = tieredText
				if spend.TieredText.InputTokens = billingData.Usage.PromptTokens - billingData.Usage.PromptTokensDetails.CachedTokens - billingData.Usage.PromptTokensDetails.CacheWriteTokens; spend.TieredText.InputTokens <= 0 {
					spend.TieredText.InputTokens = billingData.Usage.PromptTokens
				}
				if spend.TieredText.OutputTokens = billingData.Usage.CompletionTokens - billingData.Usage.OutputTokensDetails.ReasoningTokens; spend.TieredText.OutputTokens <= 0 || spend.TieredText.Pricing.ReasoningRatio <= 0 {
					spend.TieredText.OutputTokens = billingData.Usage.CompletionTokens
				}
				spend.TieredText.ReasoningTokens = billingData.Usage.OutputTokensDetails.ReasoningTokens
				spend.TieredText.SpendTokens = int(math.Ceil(float64(spend.TieredText.InputTokens)*spend.TieredText.Pricing.InputRatio)) + int(math.Ceil(float64(spend.TieredText.OutputTokens)*spend.TieredText.Pricing.OutputRatio)) + int(math.Ceil(float64(spend.TieredText.ReasoningTokens)*spend.TieredText.Pricing.ReasoningRatio))
				return
			}

			if configTier == "all" && allTieredText == nil {
				allTieredText = tieredText
			}
		}

		if i == len(mak.ReqModel.Pricing.TieredText)-1 {

			if allTieredText != nil {
				spend.TieredText.Pricing = allTieredText
			} else {
				spend.TieredText.Pricing = tieredText
			}

			if spend.TieredText.InputTokens = billingData.Usage.PromptTokens - billingData.Usage.PromptTokensDetails.CachedTokens - billingData.Usage.PromptTokensDetails.CacheWriteTokens; spend.TieredText.InputTokens <= 0 {
				spend.TieredText.InputTokens = billingData.Usage.PromptTokens
			}
			if spend.TieredText.OutputTokens = billingData.Usage.CompletionTokens - billingData.Usage.OutputTokensDetails.ReasoningTokens; spend.TieredText.OutputTokens <= 0 || spend.TieredText.Pricing.ReasoningRatio <= 0 {
				spend.TieredText.OutputTokens = billingData.Usage.CompletionTokens
			}
			spend.TieredText.ReasoningTokens = billingData.Usage.OutputTokensDetails.ReasoningTokens
			spend.TieredText.SpendTokens = int(math.Ceil(float64(spend.TieredText.InputTokens)*spend.TieredText.Pricing.InputRatio)) + int(math.Ceil(float64(spend.TieredText.OutputTokens)*spend.TieredText.Pricing.OutputRatio)) + int(math.Ceil(float64(spend.TieredText.ReasoningTokens)*spend.TieredText.Pricing.ReasoningRatio))
			return
		}
	}
}

// 阶梯文本缓存
func tieredTextCache(ctx context.Context, mak *MAK, billingData *common.BillingData, spend *common.Spend) {

	if spend.TieredTextCache == nil {
		spend.TieredTextCache = new(common.CacheSpend)
	}

	if billingData.Usage == nil {
		billingData.Usage = new(smodel.Usage)
	}

	if billingData.Usage.PromptTokensDetails.CachedTokens > 0 {
		spend.TieredTextCache.ReadTokens += billingData.Usage.PromptTokensDetails.CachedTokens
	}

	if billingData.Usage.CompletionTokensDetails.CachedTokens > 0 {
		spend.TieredTextCache.ReadTokens += billingData.Usage.CompletionTokensDetails.CachedTokens
	}

	if billingData.Usage.PromptTokensDetails.CacheWriteTokens > 0 {
		spend.TieredTextCache.WriteTokens += billingData.Usage.PromptTokensDetails.CacheWriteTokens
	}

	// Claude
	if billingData.Usage.CacheReadInputTokens > 0 && billingData.Usage.CacheReadInputTokens != billingData.Usage.PromptTokensDetails.CachedTokens {
		spend.TieredTextCache.ReadTokens += billingData.Usage.CacheReadInputTokens
	}

	// Claude
	if billingData.Usage.CacheCreationInputTokens > 0 && billingData.Usage.CacheCreationInputTokens != billingData.Usage.PromptTokensDetails.CacheWriteTokens {
		spend.TieredTextCache.WriteTokens += billingData.Usage.CacheCreationInputTokens
	}

	// Claude 5分钟缓存写入
	if billingData.Usage.CacheCreation5MInputTokens > 0 {
		spend.TieredTextCache.Write5MTokens += billingData.Usage.CacheCreation5MInputTokens
	}

	// Claude 1小时缓存写入
	if billingData.Usage.CacheCreation1HInputTokens > 0 {
		spend.TieredTextCache.Write1HTokens += billingData.Usage.CacheCreation1HInputTokens
	}

	serviceTier := "all"
	if billingData.ServiceTier != "" {
		serviceTier = billingData.ServiceTier
	} else if billingData.ChatCompletionRequest.ServiceTier != "" {
		serviceTier = billingData.ChatCompletionRequest.ServiceTier
	}

	mode := "all"
	if billingData.ChatCompletionRequest.EnableThinking != nil {
		if *billingData.ChatCompletionRequest.EnableThinking {
			mode = "thinking"
		} else {
			mode = "non_thinking"
		}
	}

	readTokens := spend.TieredTextCache.ReadTokens

	if spend.TieredTextCache.WriteTokens > readTokens {
		readTokens = spend.TieredTextCache.WriteTokens
	}

	if spend.TieredTextCache.Write5MTokens > readTokens {
		readTokens = spend.TieredTextCache.Write5MTokens
	}

	if spend.TieredTextCache.Write1HTokens > readTokens {
		readTokens = spend.TieredTextCache.Write1HTokens
	}

	if billingData.Usage.PromptTokens > readTokens {
		readTokens = billingData.Usage.PromptTokens
	}

	if mode != "all" && !slices.ContainsFunc(mak.ReqModel.Pricing.TieredTextCache, func(tieredTextCache *common.CachePricing) bool {
		return mode == tieredTextCache.Mode && readTokens > tieredTextCache.Gt && readTokens <= tieredTextCache.Lte
	}) {
		mode = "all"
	}

	var allTieredTextCache *common.CachePricing

	for i, tieredTextCache := range mak.ReqModel.Pricing.TieredTextCache {

		if mode == tieredTextCache.Mode && readTokens > tieredTextCache.Gt && readTokens <= tieredTextCache.Lte {

			configTier := tieredTextCache.ServiceTier
			if configTier == "" {
				configTier = "all"
			}

			if serviceTier == configTier {
				spend.TieredTextCache.Pricing = tieredTextCache
				if spend.TieredTextCache.Pricing.Write5MRatio > 0 || spend.TieredTextCache.Pricing.Write1HRatio > 0 {
					spend.TieredTextCache.SpendTokens = int(math.Ceil(float64(spend.TieredTextCache.ReadTokens)*spend.TieredTextCache.Pricing.ReadRatio)) +
						int(math.Ceil(float64(spend.TieredTextCache.Write5MTokens)*spend.TieredTextCache.Pricing.Write5MRatio)) +
						int(math.Ceil(float64(spend.TieredTextCache.Write1HTokens)*spend.TieredTextCache.Pricing.Write1HRatio))
				} else {
					spend.TieredTextCache.SpendTokens = int(math.Ceil(float64(spend.TieredTextCache.ReadTokens)*spend.TieredTextCache.Pricing.ReadRatio)) + int(math.Ceil(float64(spend.TieredTextCache.WriteTokens)*spend.TieredTextCache.Pricing.WriteRatio))
				}
				return
			}

			if configTier == "all" && allTieredTextCache == nil {
				allTieredTextCache = tieredTextCache
			}
		}

		if i == len(mak.ReqModel.Pricing.TieredTextCache)-1 {

			if allTieredTextCache != nil {
				spend.TieredTextCache.Pricing = allTieredTextCache
			} else {
				spend.TieredTextCache.Pricing = tieredTextCache
			}

			if spend.TieredTextCache.Pricing.Write5MRatio > 0 || spend.TieredTextCache.Pricing.Write1HRatio > 0 {
				spend.TieredTextCache.SpendTokens = int(math.Ceil(float64(spend.TieredTextCache.ReadTokens)*spend.TieredTextCache.Pricing.ReadRatio)) +
					int(math.Ceil(float64(spend.TieredTextCache.Write5MTokens)*spend.TieredTextCache.Pricing.Write5MRatio)) +
					int(math.Ceil(float64(spend.TieredTextCache.Write1HTokens)*spend.TieredTextCache.Pricing.Write1HRatio))
			} else {
				spend.TieredTextCache.SpendTokens = int(math.Ceil(float64(spend.TieredTextCache.ReadTokens)*spend.TieredTextCache.Pricing.ReadRatio)) + int(math.Ceil(float64(spend.TieredTextCache.WriteTokens)*spend.TieredTextCache.Pricing.WriteRatio))
			}
			return
		}
	}
}

// 图像
func image(ctx context.Context, mak *MAK, billingData *common.BillingData, spend *common.Spend) {

	if spend.Image == nil {
		spend.Image = new(common.ImageSpend)
	}

	if billingData.Usage == nil {
		billingData.Usage = new(smodel.Usage)
	}

	if billingData.Usage.InputTokensDetails.ImageTokens > 0 {
		spend.Image.InputTokens += billingData.Usage.InputTokensDetails.ImageTokens
	}

	if billingData.Usage.OutputTokensDetails.ImageTokens > 0 {
		spend.Image.OutputTokens += billingData.Usage.OutputTokensDetails.ImageTokens
	} else if billingData.Usage.CompletionTokensDetails.ImageTokens > 0 {
		spend.Image.OutputTokens += billingData.Usage.CompletionTokensDetails.ImageTokens
	}

	spend.Image.Pricing = mak.ReqModel.Pricing.Image
	spend.Image.SpendTokens = int(math.Ceil(float64(spend.Image.InputTokens)*spend.Image.Pricing.InputRatio)) + int(math.Ceil(float64(spend.Image.OutputTokens)*spend.Image.Pricing.OutputRatio))
}

// 图像生成
func imageGeneration(ctx context.Context, mak *MAK, billingData *common.BillingData, spend *common.Spend) {

	if spend.ImageGeneration == nil {
		spend.ImageGeneration = new(common.ImageGenerationSpend)
	}

	var (
		quality     = billingData.ImageGenerationRequest.Quality
		size        = billingData.ImageGenerationRequest.Size
		aspectRatio = billingData.ImageGenerationRequest.AspectRatio
		width       int
		height      int
	)

	if quality == "" {
		quality = billingData.ImageEditRequest.Quality
	}

	if size == "" {
		size = billingData.ImageEditRequest.Size
	}

	if aspectRatio == "" {
		aspectRatio = billingData.ImageEditRequest.AspectRatio
	}

	if aspectRatio == "" {
		aspectRatio = "1:1"
	}

	if size != "" {

		widthHeight := gstr.Split(size, `×`)

		if len(widthHeight) != 2 {
			widthHeight = gstr.Split(size, `x`)
		}

		if len(widthHeight) != 2 {
			widthHeight = gstr.Split(size, `X`)
		}

		if len(widthHeight) != 2 {
			widthHeight = gstr.Split(size, `*`)
		}

		if len(widthHeight) != 2 {
			widthHeight = gstr.Split(size, `:`)
		}

		if len(widthHeight) == 2 {
			width = gconv.Int(widthHeight[0])
			height = gconv.Int(widthHeight[1])
		} else {

			if gstr.HasSuffix(size, "K") {
				quality = size
			}

			if quality == "" || !gstr.HasSuffix(quality, "K") {
				quality = "1K"
			}

			if size = sconsts.IMAGE_RESOLUTION_RATIO[quality+aspectRatio]; size != "" {
				widthHeight = gstr.Split(size, `x`)
				width = gconv.Int(widthHeight[0])
				height = gconv.Int(widthHeight[1])
			}
		}

	} else if gstr.HasSuffix(quality, "K") {

		if size = sconsts.IMAGE_RESOLUTION_RATIO[quality+aspectRatio]; size != "" {
			widthHeight := gstr.Split(size, `x`)
			width = gconv.Int(widthHeight[0])
			height = gconv.Int(widthHeight[1])
		}
	}

	pixels := width * height

	for _, imageGeneration := range mak.ReqModel.Pricing.ImageGeneration {

		qualityMatch := imageGeneration.Quality == quality || imageGeneration.Quality == ""

		if imageGeneration.Mode == "pixel" {
			if qualityMatch && matchImageGenerationPixel(pixels, imageGeneration) {
				recordImageGenerationPricing(spend, imageGeneration)
				break
			}
		} else if qualityMatch && imageGeneration.Width == width && imageGeneration.Height == height {
			recordImageGenerationPricing(spend, imageGeneration)
			break
		}

		if imageGeneration.IsDefault {
			recordImageGenerationPricing(spend, imageGeneration)
		}
	}

	if billImageGenerationByOutputs(mak, billingData, spend, quality) {
		return
	}

	// 按上游实际返回的图像数量计费(含流式中止时已返回的), 未统计到时再按传入的n计费
	if !billingData.IsAsync && billingData.ImageOutputCount > 0 {
		spend.ImageGeneration.N = billingData.ImageOutputCount
		spend.ImageGeneration.SpendTokens = int(math.Ceil(consts.QUOTA_DEFAULT_UNIT*spend.ImageGeneration.Pricing.OnceRatio)) * spend.ImageGeneration.N
		return
	}

	spend.ImageGeneration.N = billingData.ImageGenerationRequest.N
	if spend.ImageGeneration.N == 0 {
		spend.ImageGeneration.N = billingData.ImageEditRequest.N
		if spend.ImageGeneration.N == 0 {
			spend.ImageGeneration.N = 1
		}
	}

	spend.ImageGeneration.SpendTokens = int(math.Ceil(consts.QUOTA_DEFAULT_UNIT*spend.ImageGeneration.Pricing.OnceRatio)) * spend.ImageGeneration.N
}

// 图层拆分
func layerDecomp(ctx context.Context, mak *MAK, billingData *common.BillingData, spend *common.Spend) {

	if spend.LayerDecomp == nil {
		spend.LayerDecomp = new(common.LayerDecompSpend)
	}

	var (
		quality     = billingData.ImageGenerationRequest.Quality
		size        = billingData.ImageGenerationRequest.Size
		aspectRatio = billingData.ImageGenerationRequest.AspectRatio
		width       int
		height      int
	)

	if quality == "" {
		quality = billingData.ImageEditRequest.Quality
	}

	if size == "" {
		size = billingData.ImageEditRequest.Size
	}

	if aspectRatio == "" {
		aspectRatio = billingData.ImageEditRequest.AspectRatio
	}

	if aspectRatio == "" {
		aspectRatio = "1:1"
	}

	if size != "" {

		widthHeight := gstr.Split(size, `×`)

		if len(widthHeight) != 2 {
			widthHeight = gstr.Split(size, `x`)
		}

		if len(widthHeight) != 2 {
			widthHeight = gstr.Split(size, `X`)
		}

		if len(widthHeight) != 2 {
			widthHeight = gstr.Split(size, `*`)
		}

		if len(widthHeight) != 2 {
			widthHeight = gstr.Split(size, `:`)
		}

		if len(widthHeight) == 2 {
			width = gconv.Int(widthHeight[0])
			height = gconv.Int(widthHeight[1])
		} else {

			if gstr.HasSuffix(size, "K") {
				quality = size
			}

			if quality == "" || !gstr.HasSuffix(quality, "K") {
				quality = "1K"
			}

			if size = sconsts.IMAGE_RESOLUTION_RATIO[quality+aspectRatio]; size != "" {
				widthHeight = gstr.Split(size, `x`)
				width = gconv.Int(widthHeight[0])
				height = gconv.Int(widthHeight[1])
			}
		}

	} else if gstr.HasSuffix(quality, "K") {

		if size = sconsts.IMAGE_RESOLUTION_RATIO[quality+aspectRatio]; size != "" {
			widthHeight := gstr.Split(size, `x`)
			width = gconv.Int(widthHeight[0])
			height = gconv.Int(widthHeight[1])
		}
	}

	pixels := width * height

	for _, item := range mak.ReqModel.Pricing.LayerDecomp {

		qualityMatch := item.Quality == quality || item.Quality == ""

		if item.Mode == "pixel" {
			if qualityMatch && matchLayerDecompPixel(pixels, item) {
				recordLayerDecompPricing(spend, item)
				break
			}
		} else if qualityMatch && item.Width == width && item.Height == height {
			recordLayerDecompPricing(spend, item)
			break
		}

		if item.IsDefault {
			recordLayerDecompPricing(spend, item)
		}
	}

	if billLayerDecompByOutputs(mak, billingData, spend, quality) {
		return
	}

	spend.LayerDecomp.N = billingData.ImageGenerationRequest.N
	if spend.LayerDecomp.N == 0 {
		spend.LayerDecomp.N = billingData.ImageEditRequest.N
		if spend.LayerDecomp.N == 0 {
			spend.LayerDecomp.N = 1
		}
	}

	// 按上游实际返回的图像数量计费(含流式中止时已返回的), 未统计到时再按传入的n计费
	if !billingData.IsAsync && billingData.ImageOutputCount > 0 {
		spend.LayerDecomp.N = billingData.ImageOutputCount
	}

	if spend.LayerDecomp.Pricing != nil {
		spend.LayerDecomp.SpendTokens = int(math.Ceil(consts.QUOTA_DEFAULT_UNIT*spend.LayerDecomp.Pricing.OnceRatio)) * spend.LayerDecomp.N
	}
}

// 图像缓存
func imageCache(ctx context.Context, mak *MAK, billingData *common.BillingData, spend *common.Spend) {

	if spend.ImageCache == nil {
		spend.ImageCache = new(common.CacheSpend)
	}

	if billingData.Usage == nil {
		billingData.Usage = new(smodel.Usage)
	}

	spend.ImageCache.Pricing = mak.ReqModel.Pricing.ImageCache
	spend.ImageCache.ReadTokens = billingData.Usage.InputTokensDetails.CachedTokens
	spend.ImageCache.SpendTokens = int(math.Ceil(float64(spend.ImageCache.ReadTokens) * spend.ImageCache.Pricing.ReadRatio))
}

// 识图
func vision(ctx context.Context, mak *MAK, billingData *common.BillingData, spend *common.Spend) {

	model := mak.ReqModel.Model
	if !tiktoken.IsEncodingForModel(model) {
		model = consts.DEFAULT_MODEL
	}

	if len(billingData.ChatCompletionRequest.Messages) > 0 {

		if multiContent, ok := billingData.ChatCompletionRequest.Messages[len(billingData.ChatCompletionRequest.Messages)-1].Content.([]any); ok {

			for _, value := range multiContent {

				if content, ok := value.(map[string]any); ok && content["type"] == "image_url" {

					if imageUrl, ok := content["image_url"].(map[string]any); ok {

						if spend.Vision == nil {
							spend.Vision = new(common.VisionSpend)
						}

						detail := imageUrl["detail"]

						for _, vision := range mak.ReqModel.Pricing.Vision {

							if vision.Mode == detail {
								spend.Vision.Pricing = vision
								break
							}

							if vision.IsDefault {
								spend.Vision.Pricing = vision
							}
						}

						spend.Vision.SpendTokens = int(math.Ceil(consts.QUOTA_DEFAULT_UNIT * spend.Vision.Pricing.OnceRatio))
					}
				}
			}
		}
	}
}

// 音频
func audio(ctx context.Context, mak *MAK, billingData *common.BillingData, spend *common.Spend) {

	// 按字符数计费, 不能用字节数, 否则中文等多字节字符会多计
	audioInputLen := utf8.RuneCountInString(billingData.AudioInput)

	if audioInputLen+int(math.Ceil(billingData.AudioMinute*1000000)) == 0 && (billingData.Usage == nil || billingData.Usage.PromptTokensDetails.AudioTokens+billingData.Usage.CompletionTokensDetails.AudioTokens == 0) {
		return
	}

	if spend.Audio == nil {
		spend.Audio = new(common.AudioSpend)
	}

	if billingData.Usage == nil {
		billingData.Usage = new(smodel.Usage)
	}

	if audioInputLen > 0 {
		spend.Audio.InputTokens += audioInputLen
	}

	if billingData.AudioMinute > 0 {
		spend.Audio.OutputTokens += int(math.Ceil(billingData.AudioMinute * 1000000))
	}

	if billingData.Usage != nil {

		if billingData.Usage.PromptTokensDetails.AudioTokens > 0 {
			spend.Audio.InputTokens += billingData.Usage.PromptTokensDetails.AudioTokens
		}

		if billingData.Usage.CompletionTokensDetails.AudioTokens > 0 {
			spend.Audio.OutputTokens += billingData.Usage.CompletionTokensDetails.AudioTokens
		}
	}

	spend.Audio.Pricing = mak.ReqModel.Pricing.Audio
	spend.Audio.SpendTokens = int(math.Ceil(float64(spend.Audio.InputTokens)*spend.Audio.Pricing.InputRatio)) + int(math.Ceil(float64(spend.Audio.OutputTokens)*spend.Audio.Pricing.OutputRatio))
}

// 音频缓存
func audioCache(ctx context.Context, mak *MAK, billingData *common.BillingData, spend *common.Spend) {

	if billingData.Usage == nil || billingData.Usage.PromptTokensDetails.CachedTokens+billingData.Usage.CompletionTokensDetails.CachedTokens == 0 {
		return
	}

	if spend.AudioCache == nil {
		spend.AudioCache = new(common.CacheSpend)
	}

	if billingData.Usage.PromptTokensDetails.CachedTokens > 0 {
		spend.AudioCache.ReadTokens += billingData.Usage.PromptTokensDetails.CachedTokens
	}

	if billingData.Usage.CompletionTokensDetails.CachedTokens > 0 {
		spend.AudioCache.ReadTokens += billingData.Usage.CompletionTokensDetails.CachedTokens
	}

	spend.AudioCache.Pricing = mak.ReqModel.Pricing.AudioCache
	spend.AudioCache.SpendTokens = int(math.Ceil(float64(spend.AudioCache.ReadTokens) * spend.AudioCache.Pricing.ReadRatio))
}

// 视频生成
func videoGeneration(ctx context.Context, mak *MAK, billingData *common.BillingData, spend *common.Spend) {

	if spend.VideoGeneration == nil {
		spend.VideoGeneration = new(common.VideoGenerationSpend)
	}

	var (
		mode   = billingData.VideoMode
		size   = billingData.Size
		width  int
		height int
	)

	if size != "" {

		widthHeight := gstr.Split(size, `×`)

		if len(widthHeight) != 2 {
			widthHeight = gstr.Split(size, `x`)
		}

		if len(widthHeight) != 2 {
			widthHeight = gstr.Split(size, `X`)
		}

		if len(widthHeight) != 2 {
			widthHeight = gstr.Split(size, `*`)
		}

		if len(widthHeight) != 2 {
			widthHeight = gstr.Split(size, `:`)
		}

		if len(widthHeight) == 2 {
			width = gconv.Int(widthHeight[0])
			height = gconv.Int(widthHeight[1])
		}

	} else if billingData.IsVolcEngine && billingData.VolcVideoCreateReq != nil {

		resolution := billingData.VolcVideoCreateReq.Resolution
		if resolution == "" {
			resolution = "720p"
		}

		ratio := billingData.VolcVideoCreateReq.Ratio
		if ratio == "" {
			ratio = "16:9"
		}

		if size = sconsts.VIDEO_RESOLUTION_RATIO[resolution+ratio]; size != "" {
			widthHeight := gstr.Split(size, `x`)
			width = gconv.Int(widthHeight[0])
			height = gconv.Int(widthHeight[1])
		}
	}

	var reqRes = normalizeVideoResolution(billingData.Resolution)

	if reqRes == "" && billingData.IsVolcEngine && billingData.VolcVideoCreateReq != nil {
		reqRes = normalizeVideoResolution(billingData.VolcVideoCreateReq.Resolution)
	}

	for _, videoGeneration := range mak.ReqModel.Pricing.VideoGeneration {

		if videoGeneration.IsDefault {
			spend.VideoGeneration.Pricing = videoGeneration
		}

		if isVideoResolutionPricing(videoGeneration) {
			if reqRes != "" && normalizeVideoResolution(videoGeneration.Resolution) == reqRes {
				spend.VideoGeneration.Pricing = videoGeneration
				break
			}
			continue
		}

		if videoGeneration.Width == width && videoGeneration.Height == height {
			if mode == "" || videoGeneration.Mode == "" || videoGeneration.Mode == "all" || videoGeneration.Mode == mode {
				spend.VideoGeneration.Pricing = videoGeneration
				break
			}
		}
	}

	// 没有匹配的档位也没有默认档位时不能中断流程, 记录错误便于补配置
	if spend.VideoGeneration.Pricing == nil {
		logger.Errorf(ctx, "videoGeneration model: %s no pricing matched, size: %s, resolution: %s, mode: %s", mak.ReqModel.Model, size, reqRes, mode)
		spend.VideoGeneration.Pricing = new(common.VideoGenerationPricing)
	}

	spend.VideoGeneration.Seconds = billingData.Seconds

	if !billingData.IsVolcEngine {
		spend.VideoGeneration.SpendTokens = int(math.Ceil(consts.QUOTA_DEFAULT_UNIT*spend.VideoGeneration.Pricing.OnceRatio)) * spend.VideoGeneration.Seconds
	}
}

// 搜索
func search(ctx context.Context, mak *MAK, billingData *common.BillingData, spend *common.Spend) {

	if billingData.ChatCompletionRequest.WebSearchOptions == nil && (billingData.ChatCompletionRequest.Tools == nil || (!gstr.Contains(gconv.String(billingData.ChatCompletionRequest.Tools), "google_search") && !gstr.Contains(gconv.String(billingData.ChatCompletionRequest.Tools), "googleSearch"))) {
		return
	}

	if spend.Search == nil {
		spend.Search = new(common.SearchSpend)
	}

	var searchContextSize string
	if billingData.ChatCompletionRequest.WebSearchOptions != nil {
		if content, ok := billingData.ChatCompletionRequest.WebSearchOptions.(map[string]any); ok {
			searchContextSize = gconv.String(content["search_context_size"])
		}
	}

	for _, search := range mak.ReqModel.Pricing.Search {

		if search.ContextSize == searchContextSize {
			spend.Search.Pricing = search
			break
		}

		if search.IsDefault {
			spend.Search.Pricing = search
		}
	}

	spend.Search.SpendTokens = int(math.Ceil(consts.QUOTA_DEFAULT_UNIT * spend.Search.Pricing.OnceRatio))
}

// 一次
func once(ctx context.Context, mak *MAK, billingData *common.BillingData, spend *common.Spend) {

	if spend.Once == nil {
		spend.Once = new(common.OnceSpend)
	}

	spend.Once.Pricing = mak.ReqModel.Pricing.Once
	spend.Once.SpendTokens = int(math.Ceil(consts.QUOTA_DEFAULT_UNIT * spend.Once.Pricing.OnceRatio))

	if billingData.Usage != nil {
		spend.Once.InputTokens = billingData.Usage.PromptTokens
		spend.Once.OutputTokens = billingData.Usage.CompletionTokens
	}
}

func MatchTimeRule(ctx context.Context, rules []*common.TimeRule, model ...*model.Model) *common.TimeRule {

	if len(rules) == 0 {
		return nil
	}

	enterTime := g.RequestFromCtx(ctx).EnterTime
	weekday := int(enterTime.Weekday())
	dayOfMonth := enterTime.Day()

	enterTimeMs := int64(enterTime.Hour()*3600+enterTime.Minute()*60+enterTime.Second()) * 1000

	hasModel := len(model) > 0 && model[0] != nil

	var firstTimeRule, fallbackRule *common.TimeRule

	for _, rule := range rules {

		if rule.TimeType != "all" && len(rule.Days) > 0 {

			matched := false

			if rule.DayMode == "month" {
				for _, d := range rule.Days {
					if d == dayOfMonth {
						matched = true
						break
					}
				}
			} else {
				for _, d := range rule.Days {
					if d == weekday {
						matched = true
						break
					}
				}
			}

			if !matched {
				continue
			}
		}

		if !matchTimeRange(enterTimeMs, rule.StartTime, rule.EndTime) {
			continue
		}

		if hasModel {

			if len(rule.Models) > 0 {
				if slices.Contains(rule.Models, model[0].Id) {
					return rule
				}
				continue
			}

			if fallbackRule == nil {
				fallbackRule = rule
			}

		} else {
			if firstTimeRule == nil {
				firstTimeRule = rule
			}
		}
	}

	if hasModel {
		return fallbackRule
	}

	return firstTimeRule
}

func matchTimeRange(enterTimeMs, startTime, endTime int64) bool {
	if startTime <= endTime {
		return enterTimeMs >= startTime && enterTimeMs <= endTime
	}
	return enterTimeMs >= startTime || enterTimeMs <= endTime
}

// 按折扣计算消费 token, 全程使用整数运算, 避免浮点精度误差
func discountTokens(tokens int, discount float64) int {

	const scale = 1_000_000 // 折扣精度: 保留 6 位小数

	// 折扣先四舍五入成整数基数, 消除小数本身的表示误差
	basis := int64(math.Round(discount * scale))

	// 整数向上取整除法: ceil(a/b) = (a + b - 1) / b (a, b 均非负)
	return int((int64(tokens)*basis + scale - 1) / scale)
}

func outputImageSizes(billingData *common.BillingData) []string {

	if billingData == nil || billingData.ImageResponse == nil {
		return nil
	}

	sizes := make([]string, 0, len(billingData.ImageResponse.Data))
	for _, item := range billingData.ImageResponse.Data {
		if item.Size != "" {
			sizes = append(sizes, item.Size)
		}
	}

	return sizes
}

func parseSizeWH(size string) (width, height int) {

	size = gstr.Trim(size)
	if size == "" {
		return 0, 0
	}

	size = gstr.ReplaceByMap(size, map[string]string{
		"×": "x",
		"X": "x",
		"*": "x",
	})

	parts := gstr.Split(size, "x")
	if len(parts) == 2 {
		return gconv.Int(gstr.Trim(parts[0])), gconv.Int(gstr.Trim(parts[1]))
	}

	return 0, 0
}

func pickImageGenerationPricing(pricings []*common.ImageGenerationPricing, quality string, width, height int) *common.ImageGenerationPricing {

	pixels := width * height
	var fallback *common.ImageGenerationPricing

	for _, item := range pricings {

		qualityMatch := item.Quality == quality || item.Quality == ""

		if item.Mode == "pixel" {
			if qualityMatch && matchImageGenerationPixel(pixels, item) {
				return item
			}
		} else if qualityMatch && item.Width == width && item.Height == height {
			return item
		}

		if item.IsDefault {
			fallback = item
		}
	}

	return fallback
}

func pickLayerDecompPricing(pricings []*common.LayerDecompPricing, quality string, width, height int) *common.LayerDecompPricing {

	pixels := width * height
	var fallback *common.LayerDecompPricing

	for _, item := range pricings {

		qualityMatch := item.Quality == quality || item.Quality == ""

		if item.Mode == "pixel" {
			if qualityMatch && matchLayerDecompPixel(pixels, item) {
				return item
			}
		} else if qualityMatch && item.Width == width && item.Height == height {
			return item
		}

		if item.IsDefault {
			fallback = item
		}
	}

	return fallback
}

func billImageGenerationByOutputs(mak *MAK, billingData *common.BillingData, spend *common.Spend, quality string) bool {

	if billingData.IsAsync {
		return false
	}

	if billingData.ImageResponse != nil && len(billingData.ImageResponse.Data) == 0 {
		spend.ImageGeneration.N = 0
		spend.ImageGeneration.SpendTokens = 0
		return true
	}

	sizes := outputImageSizes(billingData)
	if len(sizes) == 0 {
		return false
	}

	total := 0
	for _, sz := range sizes {
		w, h := parseSizeWH(sz)
		p := pickImageGenerationPricing(mak.ReqModel.Pricing.ImageGeneration, quality, w, h)
		if p != nil {
			recordImageGenerationPricing(spend, p)
			total += int(math.Ceil(consts.QUOTA_DEFAULT_UNIT * p.OnceRatio))
		}
	}

	spend.ImageGeneration.N = len(sizes)
	spend.ImageGeneration.SpendTokens = total

	return true
}

func billLayerDecompByOutputs(mak *MAK, billingData *common.BillingData, spend *common.Spend, quality string) bool {

	if billingData.IsAsync {
		return false
	}

	if billingData.ImageResponse != nil && len(billingData.ImageResponse.Data) == 0 {
		spend.LayerDecomp.N = 0
		spend.LayerDecomp.SpendTokens = 0
		return true
	}

	sizes := outputImageSizes(billingData)
	if len(sizes) == 0 {
		return false
	}

	total := 0
	for _, sz := range sizes {
		w, h := parseSizeWH(sz)
		p := pickLayerDecompPricing(mak.ReqModel.Pricing.LayerDecomp, quality, w, h)
		if p != nil {
			recordLayerDecompPricing(spend, p)
			total += int(math.Ceil(consts.QUOTA_DEFAULT_UNIT * p.OnceRatio))
		}
	}

	spend.LayerDecomp.N = len(sizes)
	spend.LayerDecomp.SpendTokens = total

	return true
}

// 上游只给官方价格(cost_in_usd_ticks)时用 ticks 换算总花费。
// 按官方始终用 ticks；按系统若各项都算不出花费(常见于生图只返回 ticks)，也用 ticks，避免计费为 0。
func applyCostTicks(billingRule int, usage *smodel.Usage, spend *common.Spend) {
	if usage == nil || usage.CostInUsdTicks <= 0 {
		return
	}
	ticksSpend := xai.SpendTokensFromCostTicks(usage.CostInUsdTicks)
	if billingRule == 1 || spend.TotalSpendTokens == 0 {
		spend.TotalSpendTokens = ticksSpend
	}
}

// 官方 usage 没有 token 明细时，不要留下输入/输出全是 0 的计费项。
// 生图 ticks-only 记到「图像」而不是「图像生成」。
func alignTicksOnlySpend(spend *common.Spend, usage *smodel.Usage) {
	if spend == nil || usage == nil || usage.CostInUsdTicks <= 0 || usageHasTokenBreakdown(usage) {
		return
	}
	clearEmptyTokenSpend(spend)
	total := spend.TotalSpendTokens
	switch {
	case spend.ImageGeneration != nil || spend.Image != nil:
		if spend.Image == nil {
			spend.Image = new(common.ImageSpend)
		}
		spend.Image.SpendTokens = total
		spend.ImageGeneration = nil
	case spend.LayerDecomp != nil:
		if spend.LayerDecomp.N <= 0 {
			spend.LayerDecomp.N = 1
		}
		spend.LayerDecomp.SpendTokens = total
	case spend.VideoGeneration != nil:
		spend.VideoGeneration.SpendTokens = total
	case spend.Once != nil:
		spend.Once.SpendTokens = total
	default:
		spend.Once = &common.OnceSpend{SpendTokens: total}
	}
}

// 上游成功响应却没有返回任何用量(既无 token 计数也无官方价格)时, 需按系统估算, 避免计费为 0。
// 常见于流式请求上游未回传 usage; 没有可估算的内容时不处理。
func isUsageMissing(billingData *common.BillingData) bool {

	if usageHasTokenBreakdown(billingData.Usage) || (billingData.Usage != nil && billingData.Usage.CostInUsdTicks > 0) {
		return false
	}

	return len(billingData.ChatCompletionRequest.Messages) > 0 || billingData.Completion != ""
}

// usage 是否包含任一 token 计数(总量/缓存/搜索/各类明细), 不含官方价格 cost_in_usd_ticks
func usageHasTokenBreakdown(usage *smodel.Usage) bool {

	if usage == nil {
		return false
	}

	// 总量
	if usage.PromptTokens > 0 || usage.CompletionTokens > 0 || usage.TotalTokens > 0 ||
		usage.InputTokens > 0 || usage.OutputTokens > 0 || usage.SearchTokens > 0 {
		return true
	}

	// 缓存
	if usage.CacheCreationInputTokens > 0 || usage.CacheReadInputTokens > 0 ||
		usage.CacheCreation5MInputTokens > 0 || usage.CacheCreation1HInputTokens > 0 {
		return true
	}

	// 提示词明细
	if p := usage.PromptTokensDetails; p.TextTokens > 0 || p.ImageTokens > 0 || p.AudioTokens > 0 ||
		p.ReasoningTokens > 0 || p.CachedTokens > 0 || p.CacheWriteTokens > 0 {
		return true
	}

	// 补全明细
	if c := usage.CompletionTokensDetails; c.TextTokens > 0 || c.ImageTokens > 0 || c.AudioTokens > 0 ||
		c.ReasoningTokens > 0 || c.CachedTokens > 0 || c.CachedTokensInternal > 0 || c.CacheWriteTokens > 0 ||
		c.AcceptedPredictionTokens > 0 || c.RejectedPredictionTokens > 0 {
		return true
	}

	// 输入明细
	if i := usage.InputTokensDetails; i.TextTokens > 0 || i.ImageTokens > 0 ||
		i.CachedTokens > 0 || i.CacheWriteTokens > 0 {
		return true
	}

	// 输出明细
	o := usage.OutputTokensDetails

	return o.TextTokens > 0 || o.ImageTokens > 0 || o.ReasoningTokens > 0
}

func clearEmptyTokenSpend(spend *common.Spend) {
	if spend.Text != nil && spend.Text.InputTokens == 0 && spend.Text.OutputTokens == 0 && spend.Text.ReasoningTokens == 0 {
		spend.Text = nil
	}
	if spend.TieredText != nil && spend.TieredText.InputTokens == 0 && spend.TieredText.OutputTokens == 0 && spend.TieredText.ReasoningTokens == 0 {
		spend.TieredText = nil
	}
	if spend.TextCache != nil && spend.TextCache.ReadTokens == 0 && spend.TextCache.WriteTokens == 0 && spend.TextCache.Write5MTokens == 0 && spend.TextCache.Write1HTokens == 0 {
		spend.TextCache = nil
	}
	if spend.TieredTextCache != nil && spend.TieredTextCache.ReadTokens == 0 && spend.TieredTextCache.WriteTokens == 0 && spend.TieredTextCache.Write5MTokens == 0 && spend.TieredTextCache.Write1HTokens == 0 {
		spend.TieredTextCache = nil
	}
	if spend.Image != nil && spend.Image.InputTokens == 0 && spend.Image.OutputTokens == 0 {
		spend.Image = nil
	}
	if spend.ImageCache != nil && spend.ImageCache.ReadTokens == 0 {
		spend.ImageCache = nil
	}
	if spend.Audio != nil && spend.Audio.InputTokens == 0 && spend.Audio.OutputTokens == 0 {
		spend.Audio = nil
	}
	if spend.AudioCache != nil && spend.AudioCache.ReadTokens == 0 {
		spend.AudioCache = nil
	}
	if spend.Video != nil && spend.Video.InputTokens == 0 && spend.Video.OutputTokens == 0 {
		spend.Video = nil
	}
	if spend.VideoCache != nil && spend.VideoCache.ReadTokens == 0 {
		spend.VideoCache = nil
	}
	if spend.Search != nil && spend.Search.SpendTokens == 0 {
		spend.Search = nil
	}
	if spend.Vision != nil && spend.Vision.SpendTokens == 0 {
		spend.Vision = nil
	}
}

func isVideoResolutionPricing(p *common.VideoGenerationPricing) bool {

	if p == nil {
		return false
	}

	return p.Mode == "resolution" || p.Resolution != ""
}

func normalizeVideoResolution(v string) string {

	v = gstr.ToLower(gstr.Trim(v))
	if v == "" {
		return ""
	}

	return v
}

// 决定是否用图像生成/一次价覆盖总额.
// 模型只有按次类计费项时, 直接按模型配置; 否则: 分组只按 tokens 则跳过, 密钥没选按次则不用一次价.
func onceBillingFlags(items []string, groupMethods, appKeyMethods []int) (billImageGeneration, billOnce bool) {

	onlyOnceItems := len(items) > 0

	for _, item := range items {
		if item != "once" && item != "image_generation" {
			onlyOnceItems = false
			break
		}
	}

	if onlyOnceItems {
		return true, true
	}

	billImageGeneration = len(groupMethods) != 1 || groupMethods[0] != 1
	billOnce = billImageGeneration && (len(appKeyMethods) == 0 || slices.Contains(appKeyMethods, 2))

	return
}

func SanitizeSpendForStore(spend *common.Spend) {

	if spend == nil {
		return
	}

	billImageGeneration, billOnce := onceBillingFlags(spend.BillingItems, spend.GroupBillingMethods, spend.AppKeyBillingMethods)
	if billOnce {
		return
	}

	spend.Once = nil
	if !billImageGeneration {
		spend.ImageGeneration = nil
	}

	items := spend.BillingItems[:0]
	for _, item := range spend.BillingItems {
		if item == "once" || (!billImageGeneration && item == "image_generation") {
			continue
		}
		items = append(items, item)
	}

	spend.BillingItems = items
}
