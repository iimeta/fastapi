package common

import (
	"slices"
	"testing"
)

func TestMatchElevenLabs(t *testing.T) {

	tests := []struct{ method, path, endpoint string }{
		{"POST", "/v1/text-to-speech/v1", "/v1/text-to-speech"},
		{"POST", "/v1/text-to-speech/v1/stream", "/v1/text-to-speech"},
		{"POST", "/v1/text-to-speech/v1/with-timestamps", "/v1/text-to-speech"},
		{"POST", "/v1/text-to-speech/v1/stream/with-timestamps", "/v1/text-to-speech"},
		{"POST", "/v1/text-to-dialogue", "/v1/text-to-dialogue"},
		{"POST", "/v1/text-to-dialogue/stream/with-timestamps", "/v1/text-to-dialogue"},
		{"POST", "/v1/speech-to-text", "/v1/speech-to-text"},
		{"POST", "/v1/voice-changer/v1/stream", "/v1/voice-changer"},
		{"POST", "/v1/speech-to-speech/v1", "/v1/voice-changer"},
		{"POST", "/v1/sound-generation", "/v1/sound-generation"},
		{"GET", "/v1/voices", "/v1/voices"},
		{"GET", "/v1/voices/v1", "/v1/voices"},
		{"GET", "/v2/voices", "/v1/voices"},
		{"GET", "/v1/models", "/v1/models"},
		{"GET", "/v1/text-to-speech/v1/stream-input", ""},
		{"POST", "/v1/text-to-speech", ""},
		{"POST", "/v1/voices/add", ""},
		{"DELETE", "/v1/voices/v1", ""},
		{"GET", "/v1/voices/v1/settings", ""},
		{"GET", "/v1/speech-to-text/realtime", ""},
		{"POST", "/v1/speech-to-text/x", ""},
		{"POST", "/v1/dubbing", ""},
		{"POST", "/v1/chat/completions", ""},
	}

	for _, test := range tests {
		endpoint, ok := MatchElevenLabs(test.method, test.path)
		if ok != (test.endpoint != "") || (ok && endpoint != test.endpoint) {
			t.Errorf("%s %s: %q %t, want %q", test.method, test.path, endpoint, ok, test.endpoint)
		}
	}

	for path, want := range map[string]bool{
		"/v1/dubbing": true, "/v1/convai/agents": true, "/v1/history": true, "/v1/speech-to-text/realtime": true,
		"/v1/chat/completions": false, "/v1/audio/speech": false, "/v1/realtime": false, "/v1/models": false, "/v2/video_generation": false, "/v1beta/voices": false,
	} {
		if got := IsElevenLabsPath(path); got != want {
			t.Errorf("IsElevenLabsPath(%s) = %t", path, got)
		}
	}
}

func TestFindVoice(t *testing.T) {

	cfg := &ElevenLabs{Voices: []*ElevenLabsVoice{
		{VoiceId: "public", Aliases: []string{"alloy"}},
		{VoiceId: "mine", Scope: "private", ModelAgents: []string{"a"}, UserIds: []int{1}},
		{VoiceId: "broken", Scope: "private"},
		{VoiceId: "public", Name: "重复"},
		nil,
	}}

	if (*ElevenLabs)(nil).FindVoiceByName("x", 1) != nil || (*ElevenLabs)(nil).IsOpen() || len((*ElevenLabs)(nil).ListVoices(1)) != 0 {
		t.Fatal("未配置时应全部拒绝")
	}

	if cfg.FindVoice("mine", 1) == nil || cfg.FindVoice("mine", 2) != nil {
		t.Fatal("自有音色只能由指定用户使用")
	}

	if cfg.FindVoice("broken", 1) != nil || cfg.FindVoice("unknown", 1) != nil || cfg.FindVoice("", 1) != nil {
		t.Fatal("配置不完整或不在名单内的音色应拒绝")
	}

	if cfg.FindVoice("alloy", 1) != nil || cfg.FindVoiceByName("alloy", 1) == nil {
		t.Fatal("别名只用于OpenAI格式接口")
	}

	if len(cfg.ListVoices(1)) != 2 || len(cfg.ListVoices(2)) != 1 {
		t.Fatal("列表只应包含用户可用的音色")
	}
}

func TestBindingMerge(t *testing.T) {

	b := ElevenLabsBinding{}

	if !b.MergeVoice(&ElevenLabsVoice{}) || b.IsPinned || len(b.ModelAgents) != 0 {
		t.Fatal("公共音色不限定账号")
	}

	if !b.MergeVoice(&ElevenLabsVoice{Scope: "private", ModelAgents: []string{"a", "b"}, KeyId: "k"}) || !b.IsPinned {
		t.Fatal("自有音色应锁定账号")
	}

	if !b.Merge([]string{"b", "c"}, "k", false) || !slices.Equal(b.ModelAgents, []string{"b"}) || !b.IsPinned {
		t.Fatalf("应取交集: %+v", b)
	}

	if c := b; c.Merge([]string{"a"}, "", true) {
		t.Fatal("没有共同账号时应拒绝")
	}

	if c := b; c.Merge(nil, "other", true) {
		t.Fatal("密钥不同时应拒绝")
	}
}
