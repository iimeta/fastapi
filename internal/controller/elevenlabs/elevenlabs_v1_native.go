package elevenlabs

import (
	"context"

	"github.com/gogf/gf/v2/os/gtime"
	"github.com/iimeta/fastapi/v2/api/elevenlabs/v1"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/logger"
)

func (c *ControllerV1) TextToSpeech(ctx context.Context, req *v1.TextToSpeechReq) (res *v1.TextToSpeechRes, err error) {
	return nil, native(ctx)
}

func (c *ControllerV1) TextToSpeechStream(ctx context.Context, req *v1.TextToSpeechStreamReq) (res *v1.TextToSpeechStreamRes, err error) {
	return nil, native(ctx)
}

func (c *ControllerV1) TextToSpeechWithTimestamps(ctx context.Context, req *v1.TextToSpeechWithTimestampsReq) (res *v1.TextToSpeechWithTimestampsRes, err error) {
	return nil, native(ctx)
}

func (c *ControllerV1) TextToSpeechStreamWithTimestamps(ctx context.Context, req *v1.TextToSpeechStreamWithTimestampsReq) (res *v1.TextToSpeechStreamWithTimestampsRes, err error) {
	return nil, native(ctx)
}

func (c *ControllerV1) TextToDialogue(ctx context.Context, req *v1.TextToDialogueReq) (res *v1.TextToDialogueRes, err error) {
	return nil, native(ctx)
}

func (c *ControllerV1) TextToDialogueStream(ctx context.Context, req *v1.TextToDialogueStreamReq) (res *v1.TextToDialogueStreamRes, err error) {
	return nil, native(ctx)
}

func (c *ControllerV1) TextToDialogueWithTimestamps(ctx context.Context, req *v1.TextToDialogueWithTimestampsReq) (res *v1.TextToDialogueWithTimestampsRes, err error) {
	return nil, native(ctx)
}

func (c *ControllerV1) TextToDialogueStreamWithTimestamps(ctx context.Context, req *v1.TextToDialogueStreamWithTimestampsReq) (res *v1.TextToDialogueStreamWithTimestampsRes, err error) {
	return nil, native(ctx)
}

func (c *ControllerV1) SpeechToText(ctx context.Context, req *v1.SpeechToTextReq) (res *v1.SpeechToTextRes, err error) {
	return nil, native(ctx)
}

func (c *ControllerV1) VoiceChanger(ctx context.Context, req *v1.VoiceChangerReq) (res *v1.VoiceChangerRes, err error) {
	return nil, native(ctx)
}

func (c *ControllerV1) VoiceChangerStream(ctx context.Context, req *v1.VoiceChangerStreamReq) (res *v1.VoiceChangerStreamRes, err error) {
	return nil, native(ctx)
}

func (c *ControllerV1) SpeechToSpeech(ctx context.Context, req *v1.SpeechToSpeechReq) (res *v1.SpeechToSpeechRes, err error) {
	return nil, native(ctx)
}

func (c *ControllerV1) SpeechToSpeechStream(ctx context.Context, req *v1.SpeechToSpeechStreamReq) (res *v1.SpeechToSpeechStreamRes, err error) {
	return nil, native(ctx)
}

func (c *ControllerV1) SoundEffects(ctx context.Context, req *v1.SoundEffectsReq) (res *v1.SoundEffectsRes, err error) {
	return nil, native(ctx)
}

// 官方原生请求, 响应在处理过程中直接写给客户端
func native(ctx context.Context) error {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "Controller ElevenLabs native time: %d", gtime.TimestampMilli()-now)
	}()

	params, err := service.ElevenLabs().Parse(ctx)
	if err != nil {
		logger.Error(ctx, err)
		return err
	}

	return common.GroupRetry(ctx, func(ctx context.Context) error {
		return service.ElevenLabs().Native(ctx, params, nil, nil)
	})
}
