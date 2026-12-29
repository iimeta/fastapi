package elevenlabs

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/iimeta/fastapi-sdk/v2/elevenlabs"
	"github.com/iimeta/fastapi/v2/internal/config"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	"github.com/iimeta/fastapi/v2/internal/model"
	mcommon "github.com/iimeta/fastapi/v2/internal/model/common"
	"github.com/iimeta/fastapi/v2/internal/service"
)

func invalidRequest(param, message string) error {
	return elevenlabs.NewLocalError(http.StatusBadRequest, "invalid_parameters", message, param)
}

// 解析并校验官方原生请求. 只读取选路、计费和归属校验需要的字段, 其余原样转发
func (s *sElevenLabs) Parse(ctx context.Context) (params *model.ElevenLabsReq, err error) {

	var (
		r         = g.RequestFromCtx(ctx)
		cfg       = config.Cfg.ElevenLabs
		secretKey = service.Session().GetSecretKey(ctx)
		query     = r.URL.Query()
		voiceId   = r.GetRouter("voice_id").String()
	)

	endpoint, _ := mcommon.MatchElevenLabs(r.Method, r.URL.Path)

	params = &model.ElevenLabsReq{
		Endpoint: endpoint,
		Path:     strings.TrimRight(r.URL.EscapedPath(), "/"),
		RawQuery: common.ElevenLabsQuery(r.URL.RawQuery, secretKey),
		IsNoLog:  isFalse(query.Get("enable_logging")),
	}

	switch endpoint {
	case mcommon.ENDPOINT_ELEVENLABS_SPEECH:
		params.Action, params.Model = mcommon.ACTION_ELEVENLABS_SPEECH, defaultModel(cfg.SpeechModel, mcommon.ELEVENLABS_SPEECH_MODEL)
	case mcommon.ENDPOINT_ELEVENLABS_DIALOGUE:
		params.Action, params.Model = mcommon.ACTION_ELEVENLABS_DIALOGUE, defaultModel(cfg.DialogueModel, mcommon.ELEVENLABS_DIALOGUE_MODEL)
	case mcommon.ENDPOINT_ELEVENLABS_SOUND_EFFECTS:
		params.Action, params.Model = mcommon.ACTION_ELEVENLABS_SOUND_EFFECTS, defaultModel(cfg.SoundEffectsModel, mcommon.ELEVENLABS_SOUND_EFFECTS_MODEL)
	case mcommon.ENDPOINT_ELEVENLABS_VOICE_CHANGER:
		params.Action, params.Model = mcommon.ACTION_ELEVENLABS_VOICE_CHANGER, defaultModel(cfg.VoiceChangerModel, mcommon.ELEVENLABS_VOICE_CHANGER_MODEL)
	case mcommon.ENDPOINT_ELEVENLABS_TRANSCRIPTION:
		params.Action = mcommon.ACTION_ELEVENLABS_TRANSCRIPTION
	}

	if endpoint != mcommon.ENDPOINT_ELEVENLABS_TRANSCRIPTION {
		if params.Usage.OutputFormat = query.Get("output_format"); params.Usage.OutputFormat == "" {
			params.Usage.OutputFormat = elevenlabs.DEFAULT_OUTPUT_FORMAT
		}
	}

	if endpoint == mcommon.ENDPOINT_ELEVENLABS_SPEECH || endpoint == mcommon.ENDPOINT_ELEVENLABS_VOICE_CHANGER {
		if params.Usage.VoiceRatio, err = bindVoice(ctx, params, voiceId, "voice_id"); err != nil {
			return nil, err
		}
	}

	if endpoint == mcommon.ENDPOINT_ELEVENLABS_TRANSCRIPTION || endpoint == mcommon.ENDPOINT_ELEVENLABS_VOICE_CHANGER {

		if err = parseForm(r, params, secretKey); err != nil {
			return nil, err
		}

		if endpoint == mcommon.ENDPOINT_ELEVENLABS_TRANSCRIPTION {
			return params, parseTranscription(params)
		}

		return params, parseVoiceChanger(params)
	}

	fields, err := parseJson(r, params, secretKey)
	if err != nil {
		return nil, err
	}

	switch endpoint {
	case mcommon.ENDPOINT_ELEVENLABS_SPEECH:
		err = parseSpeech(ctx, params, fields)
	case mcommon.ENDPOINT_ELEVENLABS_DIALOGUE:
		err = parseDialogue(ctx, params, fields)
	default:
		err = parseSoundEffects(params, fields)
	}

	return params, err
}

func defaultModel(model, official string) string {
	if model != "" {
		return model
	}
	return official
}

func isFalse(value string) bool {
	return value != "" && !elevenlabs.IsFormTrue(url.Values{"v": {value}}, "v")
}

// 核对音色是否可用, 并合并其所属账号, 返回音色费率倍率
func bindVoice(ctx context.Context, params *model.ElevenLabsReq, voiceId, param string) (float64, error) {

	voice := config.Cfg.ElevenLabs.FindVoice(voiceId, service.Session().GetUserId(ctx))
	if voice == nil {
		return 0, common.VoiceNotFound(param)
	}

	if !params.Binding.MergeVoice(voice) {
		return 0, invalidRequest(param, "The requested voices are not available on the same upstream account and cannot be used in one request.")
	}

	for _, id := range params.Usage.VoiceIds {
		if id == voiceId {
			return voice.Ratio, nil
		}
	}

	params.Usage.VoiceIds = append(params.Usage.VoiceIds, voiceId)

	return voice.Ratio, nil
}

// 引用之前请求的 request_id 时, 锁定到当时的账号
func bindRequestIds(ctx context.Context, params *model.ElevenLabsReq, fields map[string]json.RawMessage) error {

	for _, param := range []string{"previous_request_ids", "next_request_ids"} {

		var ids []string
		if raw, ok := fields[param]; ok && json.Unmarshal(raw, &ids) != nil {
			return invalidRequest(param, "'"+param+"' must be a list of strings.")
		}

		for _, id := range ids {

			modelAgentId, keyId, ok := common.GetElevenLabsRequest(ctx, id)
			if !ok {
				return invalidRequest(param, "The request ID was not found or has expired. Request IDs are valid for 30 minutes.")
			}

			if !params.Binding.Merge([]string{modelAgentId}, keyId, true) {
				return invalidRequest(param, "The referenced request IDs and voices do not belong to the same upstream account.")
			}
		}
	}

	return nil
}

func parseJson(r *ghttp.Request, params *model.ElevenLabsReq, secretKey string) (fields map[string]json.RawMessage, err error) {

	params.Body, params.ContentType = r.GetBody(), "application/json"

	// 用区分大小写的方式取字段, 与上游一致
	if err = json.Unmarshal(params.Body, &fields); err != nil || fields == nil {
		return nil, invalidRequest("", "The request body must be a valid JSON object.")
	}

	if secretKey != "" && bytes.Contains(params.Body, []byte(secretKey)) {
		return nil, invalidRequest("", "The request body must not contain the API key.")
	}

	if _, ok := fields["pronunciation_dictionary_locators"]; ok && !isEmpty(fields["pronunciation_dictionary_locators"]) {
		return nil, invalidRequest("pronunciation_dictionary_locators", "Pronunciation dictionaries belong to the upstream account and are not supported.")
	}

	if raw := fields["model_id"]; !isEmpty(raw) {
		if json.Unmarshal(raw, &params.Model) != nil {
			return nil, invalidRequest("model_id", "'model_id' must be a string.")
		}
		params.IsModelSet = true
	}

	return fields, nil
}

func isEmpty(raw json.RawMessage) bool {
	value := string(raw)
	return value == "" || value == "null" || value == `""` || value == "[]"
}

func parseText(raw json.RawMessage, param string) (text string, err error) {
	if raw != nil && json.Unmarshal(raw, &text) != nil {
		return "", invalidRequest(param, "'"+param+"' must be a string.")
	}
	return text, nil
}

func parseSpeech(ctx context.Context, params *model.ElevenLabsReq, fields map[string]json.RawMessage) (err error) {

	if params.Input, err = parseText(fields["text"], "text"); err != nil {
		return err
	}

	params.Usage.Unit, params.Usage.Source = mcommon.AUDIO_UNIT_CHARACTER, mcommon.AUDIO_SOURCE_REQUEST
	params.Usage.Characters = utf8.RuneCountInString(params.Input)

	return bindRequestIds(ctx, params, fields)
}

func parseDialogue(ctx context.Context, params *model.ElevenLabsReq, fields map[string]json.RawMessage) error {

	var inputs []map[string]json.RawMessage
	if err := json.Unmarshal(fields["inputs"], &inputs); err != nil || len(inputs) == 0 {
		return invalidRequest("inputs", "'inputs' must be a non-empty list of objects.")
	}

	params.Usage.Unit, params.Usage.Source = mcommon.AUDIO_UNIT_CHARACTER, mcommon.AUDIO_SOURCE_REQUEST

	texts := make([]string, 0, len(inputs))
	for _, input := range inputs {

		text, err := parseText(input["text"], "text")
		if err != nil {
			return err
		}

		voiceId, err := parseText(input["voice_id"], "voice_id")
		if err != nil {
			return err
		}

		ratio, err := bindVoice(ctx, params, voiceId, "inputs.voice_id")
		if err != nil {
			return err
		}

		if ratio <= 0 {
			ratio = 1
		}

		characters := utf8.RuneCountInString(text)
		params.Usage.Characters += characters
		params.Usage.WeightedChars += float64(characters) * ratio
		texts = append(texts, text)
	}

	params.Input = strings.Join(texts, "\n")

	if params.Usage.Characters > 0 {
		params.Usage.VoiceRatio = math.Round(params.Usage.WeightedChars/float64(params.Usage.Characters)*1e4) / 1e4
	}

	return bindRequestIds(ctx, params, fields)
}

func parseSoundEffects(params *model.ElevenLabsReq, fields map[string]json.RawMessage) (err error) {

	if params.Input, err = parseText(fields["text"], "text"); err != nil {
		return err
	}

	var duration *float64
	if raw := fields["duration_seconds"]; raw != nil && json.Unmarshal(raw, &duration) != nil {
		return invalidRequest("duration_seconds", "'duration_seconds' must be a number.")
	}

	params.Usage.Characters = utf8.RuneCountInString(params.Input)
	params.Usage.Unit = mcommon.AUDIO_UNIT_SECOND

	if duration != nil && *duration > 0 {
		params.Usage.Seconds, params.Usage.Source = *duration, mcommon.AUDIO_SOURCE_REQUEST
	} else {
		params.Usage.Seconds, params.Usage.Source = defaultSoundSeconds, mcommon.AUDIO_SOURCE_ESTIMATED
	}

	return nil
}

func parseForm(r *ghttp.Request, params *model.ElevenLabsReq, secretKey string) error {

	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))

	switch mediaType {
	case "multipart/form-data":
		params.Form = r.GetMultipartForm()
	case "application/x-www-form-urlencoded":
		// 不上传文件时, 部分客户端用此格式发送
		if values, err := url.ParseQuery(string(r.GetBody())); err == nil {
			params.Form = &multipart.Form{Value: values}
		}
	}

	if params.Form == nil {
		return invalidRequest("", "The request body must be multipart/form-data.")
	}

	for name, values := range params.Form.Value {
		for _, value := range values {
			if secretKey != "" && strings.Contains(value, secretKey) {
				return invalidRequest(name, "The request body must not contain the API key.")
			}
		}
	}

	if values := params.Form.Value["model_id"]; len(values) > 0 && values[len(values)-1] != "" {
		params.Model, params.IsModelSet = values[len(values)-1], len(values) == 1
	}

	return nil
}

func parseTranscription(params *model.ElevenLabsReq) error {

	values := url.Values(params.Form.Value)

	if params.Model == "" {
		return invalidRequest("model_id", "'model_id' is required.")
	}

	// 结果会发到上游账号配置的地址, 用户收不到
	if elevenlabs.IsFormTrue(values, "webhook") || elevenlabs.IsFormTrue(values, "webhook_id") || elevenlabs.IsFormTrue(values, "webhook_metadata") {
		return invalidRequest("webhook", "Webhooks are not supported.")
	}

	// 说话人库属于上游账号, 可能泄露其他人的名字
	if elevenlabs.IsFormTrue(values, "use_speaker_library") {
		return invalidRequest("use_speaker_library", "The speaker library belongs to the upstream account and is not supported.")
	}

	params.Usage.Unit = mcommon.AUDIO_UNIT_SECOND
	params.Usage.Addons = elevenlabs.TranscriptionAddons(values)

	if elevenlabs.IsFormTrue(values, "use_multi_channel") {
		params.Usage.Channels = 1 // 实际声道数以上游返回为准
	}

	if files := params.Form.File["file"]; len(files) > 0 {
		params.Usage.Seconds, params.Usage.Source = common.AudioFileSeconds(files[0], values.Get("file_format"))
	} else {
		params.Usage.Source = mcommon.AUDIO_SOURCE_ESTIMATED
	}

	return nil
}

func parseVoiceChanger(params *model.ElevenLabsReq) error {

	files := params.Form.File["audio"]
	if len(files) != 1 {
		return invalidRequest("audio", "'audio' must be a single file.")
	}

	params.Usage.Unit = mcommon.AUDIO_UNIT_SECOND
	params.Usage.Seconds, params.Usage.Source = common.AudioFileSeconds(files[0], url.Values(params.Form.Value).Get("file_format"))

	return nil
}
