//go:build integration

package common

import (
	"math/rand"
	"testing"

	"github.com/iimeta/fastapi/v2/internal/model/common"
)

// 增加细分条件之前的匹配算法, 用于确认旧价格配置的匹配结果不变
func legacyVideoPricing(pricings []*common.VideoGenerationPricing, query common.VideoPricingQuery) (pricing *common.VideoGenerationPricing) {

	for _, p := range pricings {

		if p.IsDefault {
			pricing = p
		}

		if isVideoResolutionPricing(p) {
			if query.Resolution != "" && normalizeVideoResolution(p.Resolution) == query.Resolution {
				pricing = p
				break
			}
			continue
		}

		if p.Width == query.Width && p.Height == query.Height {
			if query.Mode == "" || p.Mode == "" || p.Mode == "all" || p.Mode == query.Mode {
				pricing = p
				break
			}
		}
	}

	return pricing
}

func TestMatchVideoPricingKeepsLegacyResult(t *testing.T) {

	r := rand.New(rand.NewSource(1))

	pick := func(values ...string) string { return values[r.Intn(len(values))] }
	sizes := [][2]int{{0, 0}, {1280, 720}, {1920, 1080}}

	for i := 0; i < 20000; i++ {

		var pricings []*common.VideoGenerationPricing

		for n := r.Intn(6); n >= 0; n-- {
			size := sizes[r.Intn(len(sizes))]
			pricings = append(pricings, &common.VideoGenerationPricing{
				Mode: pick("", "all", "no_video_input", "has_video_input", "resolution"), Resolution: pick("", "", "720p", "1080P"),
				Width: size[0], Height: size[1], IsDefault: r.Intn(3) == 0,
			})
		}

		size := sizes[r.Intn(len(sizes))]
		query := common.VideoPricingQuery{
			Width: size[0], Height: size[1], Resolution: pick("", "720p", "1080p"), Mode: pick("", "no_video_input", "has_video_input"),
			DynamicRange: pick("", "sdr", "hdr"), Audio: pick("", "on", "off"), ServedModel: pick("", "a"),
		}

		if got, _ := MatchVideoPricing(pricings, query); got != legacyVideoPricing(pricings, query) {
			t.Fatalf("query: %+v, got: %+v, want: %+v", query, got, legacyVideoPricing(pricings, query))
		}
	}
}

func TestMatchVideoPricingConditions(t *testing.T) {

	pricings := []*common.VideoGenerationPricing{
		{Mode: "resolution", Resolution: "720p", OnceRatio: 1, IsDefault: true},
		{Mode: "resolution", Resolution: "720p", VideoInput: "has_video_input", OnceRatio: 2},
		{Mode: "resolution", Resolution: "4k", DynamicRange: "sdr", OnceRatio: 3},
		{Mode: "resolution", Resolution: "4k", DynamicRange: "hdr", OnceRatio: 4},
		{Mode: "resolution", Resolution: "1080p", Audio: "on", OnceRatio: 5},
		{Mode: "resolution", Resolution: "1080p", Audio: "off", OnceRatio: 6},
		{Mode: "resolution", Resolution: "480p", OnceRatio: 7},
		{Mode: "resolution", Resolution: "480p", ServedModel: "standard", OnceRatio: 8},
	}

	for want, query := range map[float64]common.VideoPricingQuery{
		1: {Resolution: "720P", Mode: "no_video_input"},
		2: {Resolution: "720p", Mode: "has_video_input"},
		3: {Resolution: "4K", DynamicRange: "SDR"},
		4: {Resolution: "4k", DynamicRange: "hdr"},
		5: {Resolution: "1080p", Audio: "on"},
		6: {Resolution: "1080p", Audio: "off"},
		7: {Resolution: "480p", ServedModel: "prime"},
		8: {Resolution: "480p", ServedModel: "standard"},
	} {
		if p, ok := MatchVideoPricing(pricings, query); !ok || p.OnceRatio != want {
			t.Errorf("query: %+v, got: %+v, want: %v", query, p, want)
		}
	}

	if p, ok := MatchVideoPricing(pricings, common.VideoPricingQuery{Resolution: "2k"}); ok || p.OnceRatio != 1 {
		t.Errorf("no match should use default, got: %+v", p)
	}

	if p, ok := MatchVideoPricing(pricings[1:], common.VideoPricingQuery{}); ok || p != nil {
		t.Errorf("no match and no default, got: %+v", p)
	}
}
