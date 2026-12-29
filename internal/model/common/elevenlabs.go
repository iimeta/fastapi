package common

import (
	"slices"
	"strings"
)

// ElevenLabs 官方接口, 未开启时网关行为与接入前一致
type ElevenLabs struct {
	Open              bool               `bson:"open"                            json:"open"`                          // 开关
	SpeechModel       string             `bson:"speech_model,omitempty"          json:"speech_model,omitempty"`        // 语音合成默认模型, 请求未传 model_id 时使用, 为空时用官方默认值
	DialogueModel     string             `bson:"dialogue_model,omitempty"        json:"dialogue_model,omitempty"`      // 对话体默认模型
	VoiceChangerModel string             `bson:"voice_changer_model,omitempty"   json:"voice_changer_model,omitempty"` // 变声默认模型
	SoundEffectsModel string             `bson:"sound_effects_model,omitempty"   json:"sound_effects_model,omitempty"` // 音效默认模型
	Voices            []*ElevenLabsVoice `bson:"voices,omitempty"                json:"voices,omitempty"`              // 音色白名单, 不在名单内的音色一律拒绝
}

type ElevenLabsVoice struct {
	VoiceId     string            `bson:"voice_id"               json:"voice_id"`               // 官方音色ID
	Name        string            `bson:"name,omitempty"         json:"name,omitempty"`         // 名称
	Aliases     []string          `bson:"aliases,omitempty"      json:"aliases,omitempty"`      // 别名, 用于 OpenAI 格式接口的 voice 参数, 如: alloy
	Scope       string            `bson:"scope,omitempty"        json:"scope,omitempty"`        // 范围[public:公共音色, private:上游账号自有音色], 为空视为 public
	ModelAgents []string          `bson:"model_agents,omitempty" json:"model_agents,omitempty"` // 适用的模型代理, 自有音色必填
	KeyId       string            `bson:"key_id,omitempty"       json:"key_id,omitempty"`       // 指定的密钥ID, 模型代理下有多个上游账号时填写
	UserIds     []int             `bson:"user_ids,omitempty"     json:"user_ids,omitempty"`     // 可用的用户ID, 为空表示所有用户
	Ratio       float64           `bson:"ratio,omitempty"        json:"ratio,omitempty"`        // 音色费率倍率, 小于等于 0 按 1 计算, 上游返回实际用量时不使用
	Category    string            `bson:"category,omitempty"     json:"category,omitempty"`     // 分类, 如: premade, professional, cloned
	Description string            `bson:"description,omitempty"  json:"description,omitempty"`  // 描述
	Labels      map[string]string `bson:"labels,omitempty"       json:"labels,omitempty"`       // 标签
	PreviewUrl  string            `bson:"preview_url,omitempty"  json:"preview_url,omitempty"`  // 试听地址
}

const (
	ELEVENLABS_VOICE_PRIVATE = "private"

	ELEVENLABS_SPEECH_MODEL        = "eleven_multilingual_v2"
	ELEVENLABS_DIALOGUE_MODEL      = "eleven_v3"
	ELEVENLABS_VOICE_CHANGER_MODEL = "eleven_english_sts_v2"
	ELEVENLABS_SOUND_EFFECTS_MODEL = "eleven_text_to_sound_v2"
)

// 规范化端点, 不含 voice_id, 用于模型和模型代理的端点限制
const (
	ENDPOINT_ELEVENLABS_SPEECH        = "/v1/text-to-speech"
	ENDPOINT_ELEVENLABS_DIALOGUE      = "/v1/text-to-dialogue"
	ENDPOINT_ELEVENLABS_TRANSCRIPTION = "/v1/speech-to-text"
	ENDPOINT_ELEVENLABS_VOICE_CHANGER = "/v1/voice-changer"
	ENDPOINT_ELEVENLABS_SOUND_EFFECTS = "/v1/sound-generation"
	ENDPOINT_ELEVENLABS_VOICES        = "/v1/voices"
	ENDPOINT_ELEVENLABS_MODELS        = "/v1/models"
)

// 音色是否为上游账号自有, 自有音色不得换账号
func (v *ElevenLabsVoice) IsPrivate() bool {
	return v.Scope == ELEVENLABS_VOICE_PRIVATE
}

func (v *ElevenLabsVoice) isAvailable(userId int) bool {

	if v.VoiceId == "" || (len(v.UserIds) > 0 && !slices.Contains(v.UserIds, userId)) {
		return false
	}

	// 自有音色没有指定模型代理时无法确定所属账号, 视为配置不完整
	return !v.IsPrivate() || len(v.ModelAgents) > 0
}

func (c *ElevenLabs) IsOpen() bool {
	return c != nil && c.Open
}

// 按音色ID查找用户可用的音色, 不可用与不存在不做区分
func (c *ElevenLabs) FindVoice(voiceId string, userId int) *ElevenLabsVoice {

	if c == nil {
		return nil
	}

	for _, voice := range c.Voices {
		if voice != nil && voice.VoiceId == voiceId && voice.isAvailable(userId) {
			return voice
		}
	}

	return nil
}

// 按音色ID或别名查找用户可用的音色
func (c *ElevenLabs) FindVoiceByName(name string, userId int) *ElevenLabsVoice {

	if voice := c.FindVoice(name, userId); voice != nil || c == nil {
		return voice
	}

	for _, voice := range c.Voices {
		if voice != nil && slices.Contains(voice.Aliases, name) && voice.isAvailable(userId) {
			return voice
		}
	}

	return nil
}

// 用户可用的音色列表, 重复的音色ID只取第一个
func (c *ElevenLabs) ListVoices(userId int) []*ElevenLabsVoice {

	voices := make([]*ElevenLabsVoice, 0)
	if c == nil {
		return voices
	}

	ids := make(map[string]bool)
	for _, voice := range c.Voices {
		if voice != nil && !ids[voice.VoiceId] && voice.isAvailable(userId) {
			ids[voice.VoiceId] = true
			voices = append(voices, voice)
		}
	}

	return voices
}

// 请求引用的上游资源所限定的账号范围
type ElevenLabsBinding struct {
	ModelAgents []string // 限定的模型代理, 为空表示不限
	KeyId       string   // 限定的密钥ID
	IsPinned    bool     // 引用了上游账号的自有资源, 不得换账号
}

// 合并另一个资源的账号范围, 两者不可能属于同一账号时返回 false
func (b *ElevenLabsBinding) Merge(modelAgents []string, keyId string, isPinned bool) bool {

	if len(modelAgents) > 0 {

		if len(b.ModelAgents) > 0 {

			both := make([]string, 0)
			for _, id := range b.ModelAgents {
				if slices.Contains(modelAgents, id) {
					both = append(both, id)
				}
			}

			if len(both) == 0 {
				return false
			}

			modelAgents = both
		}

		b.ModelAgents = slices.Clone(modelAgents)
	}

	if keyId != "" {

		if b.KeyId != "" && b.KeyId != keyId {
			return false
		}

		b.KeyId = keyId
	}

	b.IsPinned = b.IsPinned || isPinned

	return true
}

// 合并音色的账号范围和费率倍率
func (b *ElevenLabsBinding) MergeVoice(voice *ElevenLabsVoice) bool {
	return b.Merge(voice.ModelAgents, voice.KeyId, voice.IsPrivate())
}

// 官方独有的路径前缀, 不带 xi-api-key 时也按 ElevenLabs 请求处理; 可能与其它厂商重名的不列入
var elevenLabsPrefixes = []string{
	"text-to-speech", "text-to-dialogue", "text-to-voice", "text-to-sound-effects", "speech-to-text", "speech-to-speech", "voice-changer",
	"sound-generation", "audio-isolation", "audio-native", "forced-alignment", "single-use-token", "dubbing", "convai", "studio",
	"voices", "shared-voices", "similar-voices", "pronunciation-dictionaries", "history", "service-accounts", "voice-generation",
}

// 识别已接入的官方接口, 返回规范化端点
func MatchElevenLabs(method, path string) (endpoint string, ok bool) {

	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) < 2 {
		return "", false
	}

	version, name, rest := parts[0], parts[1], parts[2:]

	if method == "GET" {
		switch {
		case name == "voices" && version == "v2" && len(rest) == 0:
			return ENDPOINT_ELEVENLABS_VOICES, true
		case name == "voices" && version == "v1" && len(rest) <= 1:
			return ENDPOINT_ELEVENLABS_VOICES, true
		case name == "models" && version == "v1" && len(rest) == 0:
			return ENDPOINT_ELEVENLABS_MODELS, true
		}
		return "", false
	}

	if method != "POST" || version != "v1" {
		return "", false
	}

	variant := func(parts []string, variants ...string) bool {
		return len(parts) == 0 || slices.Contains(variants, strings.Join(parts, "/"))
	}

	switch name {
	case "text-to-speech":
		if len(rest) > 0 && variant(rest[1:], "stream", "with-timestamps", "stream/with-timestamps") {
			return ENDPOINT_ELEVENLABS_SPEECH, true
		}
	case "text-to-dialogue":
		if variant(rest, "stream", "with-timestamps", "stream/with-timestamps") {
			return ENDPOINT_ELEVENLABS_DIALOGUE, true
		}
	case "voice-changer", "speech-to-speech":
		if len(rest) > 0 && variant(rest[1:], "stream") {
			return ENDPOINT_ELEVENLABS_VOICE_CHANGER, true
		}
	case "speech-to-text":
		return ENDPOINT_ELEVENLABS_TRANSCRIPTION, len(rest) == 0
	case "sound-generation":
		return ENDPOINT_ELEVENLABS_SOUND_EFFECTS, len(rest) == 0
	}

	return "", false
}

// 是否为 ElevenLabs 官方路径(不论是否已接入)
func IsElevenLabsPath(path string) bool {

	parts := strings.Split(strings.Trim(path, "/"), "/")

	return len(parts) >= 2 && (parts[0] == "v1" || parts[0] == "v2") && slices.Contains(elevenLabsPrefixes, parts[1])
}

// 日志中的接口名称
const (
	ACTION_ELEVENLABS_SPEECH        = "speech"
	ACTION_ELEVENLABS_DIALOGUE      = "dialogue"
	ACTION_ELEVENLABS_TRANSCRIPTION = "transcriptions"
	ACTION_ELEVENLABS_VOICE_CHANGER = "voice_changer"
	ACTION_ELEVENLABS_SOUND_EFFECTS = "sound_effects"
)
