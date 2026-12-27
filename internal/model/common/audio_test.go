package common

import "testing"

func TestAudioUsageSpend(t *testing.T) {

	tests := []struct {
		name    string
		usage   AudioUsage
		pricing AudioPricing
		spend   int
		unit    string
		source  string
	}{
		{"千字符0.08美元", AudioUsage{Unit: "character", Source: "request", Characters: 1000}, AudioPricing{InputRatio: 80}, 80000, "character", "request"},
		{"采用上游字符费用", AudioUsage{Unit: "character", Source: "request", Characters: 1000, CharacterCost: 500, VoiceRatio: 3}, AudioPricing{InputRatio: 80, CharacterRate: 0.5}, 40000, "character", "upstream"},
		{"始终按请求字符", AudioUsage{Unit: "character", Source: "request", Characters: 1000, CharacterCost: 500}, AudioPricing{InputRatio: 80, IsRequestCharacters: true}, 80000, "character", "request"},
		{"音色倍率和每字符费用", AudioUsage{Unit: "character", Source: "request", Characters: 100, VoiceRatio: 1.5}, AudioPricing{InputRatio: 80, CharacterRate: 0.5}, 6000, "character", "request"},
		{"多音色加权", AudioUsage{Unit: "character", Source: "request", Characters: 100, WeightedChars: 250}, AudioPricing{InputRatio: 80}, 20000, "character", "request"},
		{"最低字符数", AudioUsage{Unit: "character", Source: "request", Characters: 2}, AudioPricing{InputRatio: 80, MinCharacters: 100}, 8000, "character", "request"},
		{"空文本也不免费", AudioUsage{Unit: "character", Source: "request"}, AudioPricing{InputRatio: 80}, 80, "character", "request"},
		{"转写一小时0.20美元", AudioUsage{Unit: "second", Source: "upstream", Seconds: 3600}, AudioPricing{OutputRatio: 0.2 / 60}, 200000, "second", "upstream"},
		{"短音频按秒不四舍五入", AudioUsage{Unit: "second", Source: "upstream", Seconds: 0.2}, AudioPricing{OutputRatio: 0.12}, 400, "second", "upstream"},
		{"双声道", AudioUsage{Unit: "second", Source: "upstream", Seconds: 30, Channels: 2}, AudioPricing{OutputRatio: 0.12}, 120000, "second", "upstream"},
		{"时长未知按1秒", AudioUsage{Unit: "second", Source: "estimated"}, AudioPricing{OutputRatio: 0.12}, 2000, "second", "estimated"},
		{"附加项和最低时长", AudioUsage{Unit: "second", Source: "upstream", Seconds: 6, Addons: []string{"keyterms", "transcript_edit"}},
			AudioPricing{OutputRatio: 0.12, Addons: []*AudioAddonPricing{{Name: "keyterms", Ratio: 0.06}, {Name: "transcript_edit", Ratio: 0.06, MinSeconds: 10}, {Name: "entity_detection", Ratio: 9}}}, 12000 + 6000 + 10000, "second", "upstream"},
		{"音效按字符费用", AudioUsage{Unit: "second", Source: "request", Seconds: 5, CharacterCost: 200}, AudioPricing{InputRatio: 80, OutputRatio: 0.12}, 16000, "character", "upstream"},
		{"音效未配输入倍率按时长", AudioUsage{Unit: "second", Source: "request", Seconds: 5, CharacterCost: 200}, AudioPricing{OutputRatio: 0.12}, 10000, "second", "request"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			spend := test.usage.Spend(&test.pricing)
			if spend.SpendTokens != test.spend || test.usage.Unit != test.unit || test.usage.Source != test.source {
				t.Fatalf("spend: %d unit: %s source: %s, want %d %s %s", spend.SpendTokens, test.usage.Unit, test.usage.Source, test.spend, test.unit, test.source)
			}
		})
	}
}

func TestAudioExt(t *testing.T) {
	for want, head := range map[string]string{
		".wav": "RIFF\x00\x00\x00\x00WAVEfmt ", ".mp3": "\xff\xfb\x90\x00", ".ogg": "OggS", ".flac": "fLaC", ".m4a": "\x00\x00\x00\x20ftypM4A ", ".webm": "\x1a\x45\xdf\xa3", "": "\xff\xf1\x50\x80",
	} {
		if got := AudioExt([]byte(head)); got != want {
			t.Errorf("%q: %q, want %q", head, got, want)
		}
	}
}
