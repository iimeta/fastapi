package v1

import (
	"github.com/gogf/gf/v2/frame/g"
)

// 请求体原样转发, 不在此定义字段

// TextToSpeech接口请求参数
type TextToSpeechReq struct {
	g.Meta `path:"/text-to-speech/{voice_id}" tags:"elevenlabs" method:"post" summary:"TextToSpeech接口"`
}

// TextToSpeech接口响应参数
type TextToSpeechRes struct {
	g.Meta `mime:"application/json" example:"json"`
}

// TextToSpeechStream接口请求参数
type TextToSpeechStreamReq struct {
	g.Meta `path:"/text-to-speech/{voice_id}/stream" tags:"elevenlabs" method:"post" summary:"TextToSpeechStream接口"`
}

// TextToSpeechStream接口响应参数
type TextToSpeechStreamRes struct {
	g.Meta `mime:"application/json" example:"json"`
}

// TextToSpeechWithTimestamps接口请求参数
type TextToSpeechWithTimestampsReq struct {
	g.Meta `path:"/text-to-speech/{voice_id}/with-timestamps" tags:"elevenlabs" method:"post" summary:"TextToSpeechWithTimestamps接口"`
}

// TextToSpeechWithTimestamps接口响应参数
type TextToSpeechWithTimestampsRes struct {
	g.Meta `mime:"application/json" example:"json"`
}

// TextToSpeechStreamWithTimestamps接口请求参数
type TextToSpeechStreamWithTimestampsReq struct {
	g.Meta `path:"/text-to-speech/{voice_id}/stream/with-timestamps" tags:"elevenlabs" method:"post" summary:"TextToSpeechStreamWithTimestamps接口"`
}

// TextToSpeechStreamWithTimestamps接口响应参数
type TextToSpeechStreamWithTimestampsRes struct {
	g.Meta `mime:"application/json" example:"json"`
}

// TextToDialogue接口请求参数
type TextToDialogueReq struct {
	g.Meta `path:"/text-to-dialogue" tags:"elevenlabs" method:"post" summary:"TextToDialogue接口"`
}

// TextToDialogue接口响应参数
type TextToDialogueRes struct {
	g.Meta `mime:"application/json" example:"json"`
}

// TextToDialogueStream接口请求参数
type TextToDialogueStreamReq struct {
	g.Meta `path:"/text-to-dialogue/stream" tags:"elevenlabs" method:"post" summary:"TextToDialogueStream接口"`
}

// TextToDialogueStream接口响应参数
type TextToDialogueStreamRes struct {
	g.Meta `mime:"application/json" example:"json"`
}

// TextToDialogueWithTimestamps接口请求参数
type TextToDialogueWithTimestampsReq struct {
	g.Meta `path:"/text-to-dialogue/with-timestamps" tags:"elevenlabs" method:"post" summary:"TextToDialogueWithTimestamps接口"`
}

// TextToDialogueWithTimestamps接口响应参数
type TextToDialogueWithTimestampsRes struct {
	g.Meta `mime:"application/json" example:"json"`
}

// TextToDialogueStreamWithTimestamps接口请求参数
type TextToDialogueStreamWithTimestampsReq struct {
	g.Meta `path:"/text-to-dialogue/stream/with-timestamps" tags:"elevenlabs" method:"post" summary:"TextToDialogueStreamWithTimestamps接口"`
}

// TextToDialogueStreamWithTimestamps接口响应参数
type TextToDialogueStreamWithTimestampsRes struct {
	g.Meta `mime:"application/json" example:"json"`
}

// SpeechToText接口请求参数
type SpeechToTextReq struct {
	g.Meta `path:"/speech-to-text" tags:"elevenlabs" method:"post" summary:"SpeechToText接口"`
}

// SpeechToText接口响应参数
type SpeechToTextRes struct {
	g.Meta `mime:"application/json" example:"json"`
}

// VoiceChanger接口请求参数
type VoiceChangerReq struct {
	g.Meta `path:"/voice-changer/{voice_id}" tags:"elevenlabs" method:"post" summary:"VoiceChanger接口"`
}

// VoiceChanger接口响应参数
type VoiceChangerRes struct {
	g.Meta `mime:"application/json" example:"json"`
}

// VoiceChangerStream接口请求参数
type VoiceChangerStreamReq struct {
	g.Meta `path:"/voice-changer/{voice_id}/stream" tags:"elevenlabs" method:"post" summary:"VoiceChangerStream接口"`
}

// VoiceChangerStream接口响应参数
type VoiceChangerStreamRes struct {
	g.Meta `mime:"application/json" example:"json"`
}

// SpeechToSpeech接口请求参数
type SpeechToSpeechReq struct {
	g.Meta `path:"/speech-to-speech/{voice_id}" tags:"elevenlabs" method:"post" summary:"SpeechToSpeech接口"`
}

// SpeechToSpeech接口响应参数
type SpeechToSpeechRes struct {
	g.Meta `mime:"application/json" example:"json"`
}

// SpeechToSpeechStream接口请求参数
type SpeechToSpeechStreamReq struct {
	g.Meta `path:"/speech-to-speech/{voice_id}/stream" tags:"elevenlabs" method:"post" summary:"SpeechToSpeechStream接口"`
}

// SpeechToSpeechStream接口响应参数
type SpeechToSpeechStreamRes struct {
	g.Meta `mime:"application/json" example:"json"`
}

// SoundEffects接口请求参数
type SoundEffectsReq struct {
	g.Meta `path:"/sound-generation" tags:"elevenlabs" method:"post" summary:"SoundEffects接口"`
}

// SoundEffects接口响应参数
type SoundEffectsRes struct {
	g.Meta `mime:"application/json" example:"json"`
}

// Voices接口请求参数
type VoicesReq struct {
	g.Meta `path:"/voices" tags:"elevenlabs" method:"get" summary:"Voices接口"`
}

// Voices接口响应参数
type VoicesRes struct {
	g.Meta `mime:"application/json" example:"json"`
}

// Voice接口请求参数
type VoiceReq struct {
	g.Meta `path:"/voices/{voice_id}" tags:"elevenlabs" method:"get" summary:"Voice接口"`
}

// Voice接口响应参数
type VoiceRes struct {
	g.Meta `mime:"application/json" example:"json"`
}
