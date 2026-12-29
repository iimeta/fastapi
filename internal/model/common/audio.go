package common

import (
	"bytes"
	"math"
	"slices"
)

const (
	AUDIO_UNIT_CHARACTER = "character" // 按字符
	AUDIO_UNIT_SECOND    = "second"    // 按时长

	AUDIO_SOURCE_UPSTREAM  = "upstream"  // 上游返回的实际用量
	AUDIO_SOURCE_REQUEST   = "request"   // 由请求内容得出, 如文本字符数、指定的时长、上传文件的时长
	AUDIO_SOURCE_ESTIMATED = "estimated" // 上游未返回且无法准确得出, 按规则估算

	audioTokensPerMinute = 1000000
)

// 音频用量, 用于计费和日志
type AudioUsage struct {
	VoiceIds      []string `bson:"voice_ids,omitempty"      json:"voice_ids,omitempty"`      // 音色ID
	OutputFormat  string   `bson:"output_format,omitempty"  json:"output_format,omitempty"`  // 输出格式
	Characters    int      `bson:"characters,omitempty"     json:"characters,omitempty"`     // 请求文本的字符数(Unicode)
	CharacterCost float64  `bson:"character_cost,omitempty" json:"character_cost,omitempty"` // 上游返回的字符费用(character-cost)
	Seconds       float64  `bson:"seconds,omitempty"        json:"seconds,omitempty"`        // 音频时长, 单位: 秒
	Channels      int      `bson:"channels,omitempty"       json:"channels,omitempty"`       // 计费声道数
	VoiceRatio    float64  `bson:"voice_ratio,omitempty"    json:"voice_ratio,omitempty"`    // 音色费率倍率
	Addons        []string `bson:"addons,omitempty"         json:"addons,omitempty"`         // 附加项
	Unit          string   `bson:"unit,omitempty"           json:"unit,omitempty"`           // 计费单位[character:字符, second:秒]
	Source        string   `bson:"source,omitempty"         json:"source,omitempty"`         // 用量来源[upstream:上游返回, request:请求内容, estimated:估算]
	WeightedChars float64  `bson:"-"                        json:"-"`                        // 按各音色倍率加权后的字符数, 大于 0 时代替 字符数 * 音色倍率
	HasOutput     bool     `bson:"-"                        json:"-"`                        // 是否已向客户端输出内容
}

// 附加项定价
type AudioAddonPricing struct {
	Name       string  `bson:"name"                  json:"name"`                  // 附加项名称, 与官方字段名一致, 如: keyterms, transcript_edit
	Ratio      float64 `bson:"ratio"                 json:"ratio"`                 // 每分钟倍率, 单位与输出倍率相同
	MinSeconds float64 `bson:"min_seconds,omitempty" json:"min_seconds,omitempty"` // 最低计费时长, 单位: 秒
}

// 按官方接口的用量计算花费.
//
//	字符: 费用字符数 * 输入倍率. 上游返回了 character-cost 时直接采用(已含模型和音色费率), 否则为 字符数 * 每字符费用 * 音色倍率
//	时长: 秒 * 声道数 / 60 * 1M * 输出倍率, 按秒精确计算
//	附加项: 秒 * 声道数 / 60 * 1M * 附加项倍率
func (u *AudioUsage) Spend(pricing *AudioPricing) *AudioSpend {

	spend := &AudioSpend{Pricing: pricing}

	if pricing == nil {
		return spend
	}

	if u.CharacterCost > 0 && pricing.InputRatio > 0 && !pricing.IsRequestCharacters {
		// 变声和音效只有上游返回了字符费用且配置了输入倍率时才按字符
		u.Unit, u.Source = AUDIO_UNIT_CHARACTER, AUDIO_SOURCE_UPSTREAM
	}

	if u.Unit == AUDIO_UNIT_CHARACTER {

		characters := u.CharacterCost

		if u.Source != AUDIO_SOURCE_UPSTREAM {

			if characters = u.WeightedChars; characters <= 0 {
				characters = float64(u.Characters) * ratioOrOne(u.VoiceRatio)
			}

			characters *= ratioOrOne(pricing.CharacterRate)
		}

		characters = max(characters, float64(pricing.MinCharacters), 1)

		spend.InputTokens = ceil(characters)
		spend.SpendTokens = ceil(characters * pricing.InputRatio)

		return spend
	}

	var (
		channels = float64(max(u.Channels, 1))
		seconds  = max(u.Seconds, pricing.MinSeconds) * channels
	)

	if u.Seconds <= 0 && pricing.MinSeconds <= 0 {
		seconds = channels // 至少按 1 秒
	}

	tokens := seconds / 60 * audioTokensPerMinute

	spend.OutputTokens = ceil(tokens)
	spend.SpendTokens = ceil(tokens * pricing.OutputRatio * ratioOrOne(u.VoiceRatio))

	for _, addon := range pricing.Addons {
		if addon != nil && slices.Contains(u.Addons, addon.Name) {
			spend.AddonTokens += ceil(max(u.Seconds, addon.MinSeconds, 0) * channels / 60 * audioTokensPerMinute * addon.Ratio)
		}
	}

	spend.SpendTokens += spend.AddonTokens

	return spend
}

func ratioOrOne(ratio float64) float64 {
	if ratio <= 0 {
		return 1
	}
	return ratio
}

// 向上取整, 先抹掉浮点误差, 避免 80.00000000000001 被多计 1
func ceil(v float64) int {
	return int(math.Ceil(math.Round(v*1e6) / 1e6))
}

// 根据文件头识别音频扩展名, 用于上传的文件名没有扩展名的情况
func AudioExt(head []byte) string {
	switch {
	case len(head) >= 12 && bytes.Equal(head[:4], []byte("RIFF")) && bytes.Equal(head[8:12], []byte("WAVE")):
		return ".wav"
	case bytes.HasPrefix(head, []byte("ID3")), len(head) >= 2 && head[0] == 0xFF && head[1]&0xE6 == 0xE2:
		return ".mp3"
	case bytes.HasPrefix(head, []byte("OggS")):
		return ".ogg"
	case bytes.HasPrefix(head, []byte("fLaC")):
		return ".flac"
	case len(head) >= 8 && bytes.Equal(head[4:8], []byte("ftyp")):
		return ".m4a"
	case bytes.HasPrefix(head, []byte{0x1A, 0x45, 0xDF, 0xA3}):
		return ".webm"
	}
	return ""
}
