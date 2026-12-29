package audio

import (
	"context"
	"net/http"
	"unicode/utf8"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/iimeta/fastapi-sdk/v2/elevenlabs"
	smodel "github.com/iimeta/fastapi-sdk/v2/model"
	"github.com/iimeta/fastapi/v2/internal/config"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	mcommon "github.com/iimeta/fastapi/v2/internal/model/common"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/jsonx"
)

// 按 voice 参数查找音色, 并限定其所属的上游账号. 只在选中 ElevenLabs 的模型代理时生效
func bindElevenLabsVoice(ctx context.Context, mak *common.MAK, name string) *mcommon.ElevenLabsVoice {

	if !config.Cfg.ElevenLabs.IsOpen() {
		return nil
	}

	voice := config.Cfg.ElevenLabs.FindVoiceByName(name, service.Session().GetUserId(ctx))
	if voice != nil {
		binding := mcommon.ElevenLabsBinding{}
		binding.MergeVoice(voice)
		mak.BindElevenLabs(ctx, binding, false)
	}

	return voice
}

// OpenAI 格式的语音合成, 音频直接写给客户端. isResponded 为 true 表示上游已成功响应, 不能再重试
func elevenLabsSpeech(ctx context.Context, mak *common.MAK, data []byte, input string, voice *mcommon.ElevenLabsVoice) (response smodel.SpeechResponse, usage *mcommon.AudioUsage, isResponded bool, err error) {

	usage = &mcommon.AudioUsage{
		Characters: utf8.RuneCountInString(input),
		Unit:       mcommon.AUDIO_UNIT_CHARACTER,
		Source:     mcommon.AUDIO_SOURCE_REQUEST,
	}

	if err = checkElevenLabs(ctx, mak, usage.Unit); err != nil {
		return response, usage, false, err
	}

	if voice == nil {
		return response, usage, false, common.VoiceNotFound("voice")
	}

	usage.VoiceIds, usage.VoiceRatio = []string{voice.VoiceId}, voice.Ratio

	if data, err = jsonx.SetField(data, "voice", voice.VoiceId); err != nil {
		return response, usage, false, err
	}

	adapter, ok := common.NewAdapter(ctx, mak, true).(*elevenlabs.ElevenLabs)
	if !ok {
		return response, usage, false, errors.ERR_UNSUPPORTED_ENDPOINT
	}

	if response, err = adapter.AudioSpeechStream(ctx, data); err != nil {
		return response, usage, false, err
	}

	common.SaveElevenLabsRequest(ctx, mak, response.ResponseHeaders.Get("Request-Id"))
	common.WriteElevenLabsHeaders(ctx, response.ResponseHeaders)

	usage.CharacterCost = elevenlabs.CharacterCost(response.ResponseHeaders)

	_, err = common.CopyAudioStream(ctx, response.Stream, response.StreamLength, usage)
	response.Stream = nil

	return response, usage, true, err
}

// OpenAI 格式的语音转文字
func elevenLabsTranscriptions(ctx context.Context, mak *common.MAK, request smodel.AudioRequest) (response smodel.AudioResponse, usage *mcommon.AudioUsage, err error) {

	usage = &mcommon.AudioUsage{
		Unit: mcommon.AUDIO_UNIT_SECOND,
	}

	if err = checkElevenLabs(ctx, mak, usage.Unit); err != nil {
		return response, usage, err
	}

	if g.RequestFromCtx(ctx).GetForm("stream").Bool() {
		return response, usage, elevenlabs.NewLocalError(http.StatusBadRequest, "invalid_parameters", "'stream' is not supported by ElevenLabs models.", "stream")
	}

	usage.Seconds, usage.Source = common.AudioFileSeconds(request.File, "")

	if response, err = common.NewAdapter(ctx, mak, true).AudioTranscriptions(ctx, request); err != nil {
		return response, usage, err
	}

	if response.AudioSeconds > 0 {
		usage.Seconds, usage.Source = response.AudioSeconds, mcommon.AUDIO_SOURCE_UPSTREAM
	} else if usage.Seconds <= 0 {
		usage.Seconds, usage.Source = float64(response.Usage.Seconds), mcommon.AUDIO_SOURCE_ESTIMATED
	}

	return response, usage, nil
}

func checkElevenLabs(ctx context.Context, mak *common.MAK, unit string) error {

	// 未开启时不提供服务, 避免绕过音色名单
	if !config.Cfg.ElevenLabs.IsOpen() {
		return elevenlabs.NewLocalError(http.StatusNotFound, "not_enabled", "ElevenLabs is not enabled.", "")
	}

	return common.CheckAudioPricing(ctx, mak, unit)
}
