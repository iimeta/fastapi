package common

import (
	"bytes"
	"maps"
	"math"
	"slices"

	"github.com/gogf/gf/v2/encoding/gjson"
	"github.com/gogf/gf/v2/util/gconv"
	smodel "github.com/iimeta/fastapi-sdk/v2/model"
	"github.com/iimeta/fastapi/v2/internal/model/common"
)

// OpenAI 从 gpt-5.6 起按缓存时长收取写入费: 30 分钟(默认)和 12 小时价格不同, 读取价格相同.
// 以下逻辑只在配置了 30 分钟或 12 小时写入价格时生效, 没配置的模型扣费不变.
// 官方说明: https://developers.openai.com/api/docs/guides/prompt-caching

// 是否配置了 30 分钟或 12 小时写入价格
func hasCacheTTLPricing(pricing common.Pricing, billingItems []string) bool {

	hasPrice := func(p *common.CachePricing) bool {
		return p != nil && (p.Write30MRatio > 0 || p.Write12HRatio > 0)
	}

	return slices.Contains(billingItems, "text_cache") && slices.ContainsFunc(pricing.TextCache, hasPrice) ||
		slices.Contains(billingItems, "tiered_text_cache") && slices.ContainsFunc(pricing.TieredTextCache, hasPrice)
}

// 上游只返回分档明细、没有返回写入总数(或总数偏小)时, 用明细补齐总数, 避免这部分又按普通输入计费
func normalizeCacheWrite(usage *smodel.Usage) {

	if usage == nil || usage.PromptTokensDetails.CacheWriteTokensDetails == nil {
		return
	}

	details := usage.PromptTokensDetails.CacheWriteTokensDetails
	usage.PromptTokensDetails.CacheWriteTokens = max(usage.PromptTokensDetails.CacheWriteTokens, max(details.Ttl30MTokens, 0)+max(details.Ttl12HTokens, 0))
}

// 按时长拆分写入Token数. 以上游返回的明细为准; 明细没覆盖到的部分, 按请求里的时长算, 请求没写就是官方默认的 30 分钟.
// 没配置分档价格时只记录上游返回的明细, 不影响扣费.
func splitCacheWrite(billingData *common.BillingData, cache *common.CacheSpend, isCacheTTL bool) {

	if details := billingData.Usage.PromptTokensDetails.CacheWriteTokensDetails; details != nil {
		cache.Write30MTokens = max(details.Ttl30MTokens, 0)
		cache.Write12HTokens = max(details.Ttl12HTokens, 0)
	}

	if !isCacheTTL {
		return
	}

	if rest := billingData.Usage.PromptTokensDetails.CacheWriteTokens - cache.Write30MTokens - cache.Write12HTokens; rest > 0 {
		if gconv.String(gconv.Map(billingData.ChatCompletionRequest.PromptCacheOptions)["ttl"]) == "12h" {
			cache.Write12HTokens += rest
		} else {
			cache.Write30MTokens += rest
		}
	}
}

// 计算缓存花费
func cacheSpendTokens(cache *common.CacheSpend) int {

	var (
		pricing     = cache.Pricing
		writeTokens = cache.WriteTokens
		spendTokens = ceilTokens(cache.ReadTokens, pricing.ReadRatio)
	)

	// OpenAI 30分钟/12小时, 只配了一部分时依次用普通写入价格、30分钟写入价格代替
	if pricing.Write30MRatio > 0 || pricing.Write12HRatio > 0 {

		write30MRatio, write12HRatio := pricing.Write30MRatio, pricing.Write12HRatio

		if write30MRatio <= 0 {
			write30MRatio = pricing.WriteRatio
		}

		if write12HRatio <= 0 {
			if write12HRatio = pricing.WriteRatio; write12HRatio <= 0 {
				write12HRatio = write30MRatio
			}
		}

		spendTokens += ceilTokens(cache.Write30MTokens, write30MRatio) + ceilTokens(cache.Write12HTokens, write12HRatio)
		writeTokens -= cache.Write30MTokens + cache.Write12HTokens // 剩下的不是 OpenAI 写入
	}

	// Claude 5分钟/1小时
	if pricing.Write5MRatio > 0 || pricing.Write1HRatio > 0 {
		return spendTokens + ceilTokens(cache.Write5MTokens, pricing.Write5MRatio) + ceilTokens(cache.Write1HTokens, pricing.Write1HRatio)
	}

	return spendTokens + ceilTokens(writeTokens, pricing.WriteRatio)
}

func ceilTokens(tokens int, ratio float64) int {
	return int(math.Ceil(float64(tokens) * ratio))
}

// 流式有多个 usage 时, 后面的 usage 带了写入量就以它的明细为准. 只在配置了分档价格时生效
func MergeCacheWrite(mak *MAK, usage, latest *smodel.Usage) {

	if mak.ReqModel == nil || !hasCacheTTLPricing(mak.ReqModel.Pricing, mak.ReqModel.Pricing.BillingItems) {
		return
	}

	if latest.PromptTokensDetails.CacheWriteTokens > 0 || latest.PromptTokensDetails.CacheWriteTokensDetails != nil {
		usage.PromptTokensDetails = latest.PromptTokensDetails
		usage.InputTokensDetails = latest.InputTokensDetails
	}
}

// 官方 Chat 只支持 30 分钟缓存, 12 小时只有 Responses 支持, 所以发往 Chat 上游的请求去掉 12h, 避免上游报错.
// 计费也要用去掉后的 PromptCacheOptions, 这样上游没返回明细时按 30 分钟计费
func ChatUpstreamRequest(params smodel.ChatCompletionRequest) smodel.ChatCompletionRequest {

	if options, ok := removeCacheTTL12H(map[string]any{"options": params.PromptCacheOptions}, "options"); ok {
		params.PromptCacheOptions = options["options"]
	}

	messages, isChanged := slices.Clone(params.Messages), false

	for i := range messages {
		if content, ok := removeBreakpointTTL12H(messages[i].Content); ok {
			messages[i].Content, isChanged = content, true
		}
	}

	if isChanged {
		params.Messages = messages
	}

	return params
}

// 同 ChatUpstreamRequest, 用于直接提交请求体的通用API. 没有 12h 或不是 Chat 格式(没有 messages)时原样返回
func ChatUpstreamBody(body []byte) []byte {

	if !bytes.Contains(body, []byte(`"12h"`)) {
		return body
	}

	value, _ := gjson.Decode(body, gjson.Options{StrNumber: true}) // 大整数保持原样
	data, _ := value.(map[string]any)

	messages, ok := data["messages"].([]any)
	if !ok {
		return body
	}

	data, isChanged := removeCacheTTL12H(data, "prompt_cache_options")

	for _, message := range messages {
		if message, ok := message.(map[string]any); ok {
			if content, ok := removeBreakpointTTL12H(message["content"]); ok {
				message["content"], isChanged = content, true
			}
		}
	}

	if !isChanged {
		return body
	}

	return gjson.MustEncode(data)
}

func removeBreakpointTTL12H(content any) (any, bool) {

	parts, _ := content.([]any)
	parts, isChanged := slices.Clone(parts), false

	for i := range parts {
		if part, ok := parts[i].(map[string]any); ok {
			if part, ok = removeCacheTTL12H(part, "prompt_cache_breakpoint"); ok {
				parts[i], isChanged = part, true
			}
		}
	}

	return parts, isChanged
}

// 去掉 data[key] 里的 12h, 其他选项保留, 去掉后为空就整个不提交. 日志还要用客户传的内容, 所以不改原来的 map
func removeCacheTTL12H(data map[string]any, key string) (map[string]any, bool) {

	options, ok := data[key].(map[string]any)
	if !ok || options["ttl"] != "12h" {
		return data, false
	}

	data, options = maps.Clone(data), maps.Clone(options)
	data[key] = options

	if delete(options, "ttl"); len(options) == 0 {
		delete(data, key)
	}

	return data, true
}
