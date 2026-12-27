// =================================================================================
// Code generated and maintained by GoFrame CLI tool. DO NOT EDIT.
// =================================================================================

package elevenlabs

import (
	"context"

	"github.com/iimeta/fastapi/v2/api/elevenlabs/v1"
	"github.com/iimeta/fastapi/v2/api/elevenlabs/v2"
)

type IElevenlabsV1 interface {
	TextToSpeech(ctx context.Context, req *v1.TextToSpeechReq) (res *v1.TextToSpeechRes, err error)
	TextToSpeechStream(ctx context.Context, req *v1.TextToSpeechStreamReq) (res *v1.TextToSpeechStreamRes, err error)
	TextToSpeechWithTimestamps(ctx context.Context, req *v1.TextToSpeechWithTimestampsReq) (res *v1.TextToSpeechWithTimestampsRes, err error)
	TextToSpeechStreamWithTimestamps(ctx context.Context, req *v1.TextToSpeechStreamWithTimestampsReq) (res *v1.TextToSpeechStreamWithTimestampsRes, err error)
	TextToDialogue(ctx context.Context, req *v1.TextToDialogueReq) (res *v1.TextToDialogueRes, err error)
	TextToDialogueStream(ctx context.Context, req *v1.TextToDialogueStreamReq) (res *v1.TextToDialogueStreamRes, err error)
	TextToDialogueWithTimestamps(ctx context.Context, req *v1.TextToDialogueWithTimestampsReq) (res *v1.TextToDialogueWithTimestampsRes, err error)
	TextToDialogueStreamWithTimestamps(ctx context.Context, req *v1.TextToDialogueStreamWithTimestampsReq) (res *v1.TextToDialogueStreamWithTimestampsRes, err error)
	SpeechToText(ctx context.Context, req *v1.SpeechToTextReq) (res *v1.SpeechToTextRes, err error)
	VoiceChanger(ctx context.Context, req *v1.VoiceChangerReq) (res *v1.VoiceChangerRes, err error)
	VoiceChangerStream(ctx context.Context, req *v1.VoiceChangerStreamReq) (res *v1.VoiceChangerStreamRes, err error)
	SpeechToSpeech(ctx context.Context, req *v1.SpeechToSpeechReq) (res *v1.SpeechToSpeechRes, err error)
	SpeechToSpeechStream(ctx context.Context, req *v1.SpeechToSpeechStreamReq) (res *v1.SpeechToSpeechStreamRes, err error)
	SoundEffects(ctx context.Context, req *v1.SoundEffectsReq) (res *v1.SoundEffectsRes, err error)
	Voices(ctx context.Context, req *v1.VoicesReq) (res *v1.VoicesRes, err error)
	Voice(ctx context.Context, req *v1.VoiceReq) (res *v1.VoiceRes, err error)
}

type IElevenlabsV2 interface {
	Voices(ctx context.Context, req *v2.VoicesReq) (res *v2.VoicesRes, err error)
}
