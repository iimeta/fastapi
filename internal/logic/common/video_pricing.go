package common

import (
	"strings"

	"github.com/iimeta/fastapi/v2/internal/model/common"
)

// MatchVideoPricing 选择视频生成的价格档位, 没有匹配的档位时返回默认档位.
// 细分条件只有在档位配置了才参与匹配, 没有配置时与只按尺寸或分辨率匹配的结果相同
func MatchVideoPricing(pricings []*common.VideoGenerationPricing, query common.VideoPricingQuery) (pricing *common.VideoGenerationPricing, isMatched bool) {

	var (
		matched  *common.VideoGenerationPricing
		maxScore = -1
	)

	for _, p := range pricings {

		if p == nil {
			continue
		}

		if p.IsDefault {
			pricing = p
		}

		if !isVideoSizeMatched(p, query) {
			continue
		}

		if score, ok := videoConditionScore(p, query); ok && score > maxScore {
			matched, maxScore = p, score
		}
	}

	if matched != nil {
		return matched, true
	}

	return pricing, false
}

func isVideoSizeMatched(p *common.VideoGenerationPricing, query common.VideoPricingQuery) bool {

	if isVideoResolutionPricing(p) {
		resolution := normalizeVideoResolution(query.Resolution)
		return resolution != "" && normalizeVideoResolution(p.Resolution) == resolution
	}

	return p.Width == query.Width && p.Height == query.Height &&
		(query.Mode == "" || p.Mode == "" || p.Mode == "all" || p.Mode == query.Mode)
}

// 满足档位的全部细分条件时返回条件数量
func videoConditionScore(p *common.VideoGenerationPricing, query common.VideoPricingQuery) (score int, ok bool) {

	for _, condition := range [][2]string{
		{p.VideoInput, query.Mode},
		{p.DynamicRange, query.DynamicRange},
		{p.Audio, query.Audio},
		{p.ServedModel, query.ServedModel},
	} {

		if condition[0] == "" {
			continue
		}

		if !strings.EqualFold(condition[0], condition[1]) {
			return 0, false
		}

		score++
	}

	return score, true
}
