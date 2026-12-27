package elevenlabs

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/gogf/gf/v2/os/gtime"
	"github.com/iimeta/fastapi-sdk/v2/elevenlabs"
	"github.com/iimeta/fastapi/v2/internal/config"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	"github.com/iimeta/fastapi/v2/internal/model"
	mcommon "github.com/iimeta/fastapi/v2/internal/model/common"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/logger"
)

const (
	modelsCacheKey     = "models"
	modelsCacheTtl     = 10 * time.Minute
	modelsCacheFailTtl = time.Minute // 上游查询失败时, 短时间内不再重复请求
	modelsTimeout      = 10 * time.Second
	defaultPageSize    = 10
	maxPageSize        = 100
)

// 官方格式的模型列表, 只包含当前密钥可用的模型, 详细信息取自上游
func (s *sElevenLabs) Models(ctx context.Context, models []*model.Model) []json.RawMessage {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sElevenLabs Models time: %d", gtime.TimestampMilli()-now)
	}()

	items := make([]json.RawMessage, 0)

	list := slices.DeleteFunc(slices.Clone(models), func(m *model.Model) bool {
		return !common.IsElevenLabsProvider(ctx, m.ProviderId)
	})

	if len(list) == 0 {
		return items
	}

	upstream := s.upstreamModels(ctx, list[0])

	for _, m := range list {

		if item, ok := upstream[m.Model]; ok {
			items = append(items, item)
			continue
		}

		// 上游没有此模型或查询失败时, 只返回能确定的信息
		if item, err := json.Marshal(map[string]any{
			"model_id":  m.Model,
			"name":      m.Name,
			"languages": []any{},
		}); err == nil {
			items = append(items, item)
		}
	}

	return items
}

func (s *sElevenLabs) upstreamModels(ctx context.Context, m *model.Model) map[string]json.RawMessage {

	if value := s.modelsCache.GetVal(ctx, modelsCacheKey); value != nil {
		return value.(map[string]json.RawMessage)
	}

	ttl := modelsCacheTtl

	models, err := s.fetchModels(ctx, m)
	if err != nil {
		logger.Errorf(ctx, "sElevenLabs upstreamModels error: %v", err)
		models, ttl = map[string]json.RawMessage{}, modelsCacheFailTtl
	}

	if err = s.modelsCache.Set(ctx, modelsCacheKey, models, ttl); err != nil {
		logger.Error(ctx, err)
	}

	return models
}

func (s *sElevenLabs) fetchModels(ctx context.Context, m *model.Model) (map[string]json.RawMessage, error) {

	ctx, cancel := context.WithTimeout(ctx, modelsTimeout)
	defer cancel()

	_, modelAgent, err := service.ModelAgent().Pick(ctx, m)
	if err != nil {
		return nil, err
	}

	mak := &common.MAK{RealModel: m, ModelAgent: modelAgent, Provider: modelAgent.ProviderId, BaseUrl: modelAgent.BaseUrl}

	if _, mak.Key, err = service.ModelAgent().PickKey(ctx, modelAgent); err != nil {
		return nil, err
	}

	mak.RealKey = mak.Key.Key

	adapter, ok := common.NewAdapter(ctx, mak, false).(*elevenlabs.ElevenLabs)
	if !ok {
		return nil, errors.ERR_UNSUPPORTED_ENDPOINT
	}

	response, err := adapter.Do(ctx, &elevenlabs.Request{Method: http.MethodGet, Path: mcommon.ENDPOINT_ELEVENLABS_MODELS})
	if err != nil {
		return nil, err
	}

	defer response.Body.Close()

	data, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, err
	}

	var items []json.RawMessage
	if err = json.Unmarshal(data, &items); err != nil {
		return nil, err
	}

	models := make(map[string]json.RawMessage, len(items))
	for _, item := range items {
		id := struct {
			ModelId string `json:"model_id"`
		}{}
		if json.Unmarshal(item, &id) == nil && id.ModelId != "" {
			models[id.ModelId] = item
		}
	}

	return models, nil
}

// 音色列表, 只返回管理员允许且当前用户可用的音色, 不查询上游, 避免暴露渠道账号的其它音色
func (s *sElevenLabs) Voices(ctx context.Context, params *model.ElevenLabsVoicesReq) (*model.ElevenLabsVoicesRes, error) {

	voices := filterVoices(config.Cfg.ElevenLabs.ListVoices(service.Session().GetUserId(ctx)), params)
	res := &model.ElevenLabsVoicesRes{Voices: []model.ElevenLabsVoice{}}

	start, err := voiceOffset(params.NextPageToken, voices)
	if err != nil {
		return nil, err
	}

	pageSize := params.PageSize
	if pageSize < 0 || pageSize > maxPageSize {
		return nil, elevenlabs.NewLocalError(http.StatusUnprocessableEntity, "invalid_parameters", "'page_size' must be between 1 and 100.", "page_size")
	} else if pageSize == 0 {
		pageSize = defaultPageSize
	}

	end := min(start+pageSize, len(voices))
	for _, voice := range voices[start:end] {
		res.Voices = append(res.Voices, newVoice(voice))
	}

	// total_count 为官方必返字段, 不需要时返回 0
	if params.IncludeTotalCount {
		res.TotalCount = len(voices)
	}

	if end < len(voices) {
		token := base64.RawURLEncoding.EncodeToString([]byte(voices[end-1].VoiceId))
		res.HasMore, res.NextPageToken = true, &token
	}

	return res, nil
}

// 旧版音色列表, 不分页
func (s *sElevenLabs) AllVoices(ctx context.Context) []model.ElevenLabsVoice {

	voices := make([]model.ElevenLabsVoice, 0)
	for _, voice := range config.Cfg.ElevenLabs.ListVoices(service.Session().GetUserId(ctx)) {
		voices = append(voices, newVoice(voice))
	}

	return voices
}

// 音色详情
func (s *sElevenLabs) Voice(ctx context.Context, voiceId string) (*model.ElevenLabsVoice, error) {

	voice := config.Cfg.ElevenLabs.FindVoice(voiceId, service.Session().GetUserId(ctx))
	if voice == nil {
		return nil, common.VoiceNotFound("voice_id")
	}

	res := newVoice(voice)

	return &res, nil
}

func newVoice(voice *mcommon.ElevenLabsVoice) model.ElevenLabsVoice {

	res := model.ElevenLabsVoice{
		VoiceId:     voice.VoiceId,
		Name:        voice.Name,
		Category:    voice.Category,
		Description: voice.Description,
		Labels:      voice.Labels,
		PreviewUrl:  voice.PreviewUrl,
	}

	if res.Name == "" {
		res.Name = voice.VoiceId
	}

	if res.Labels == nil {
		res.Labels = map[string]string{}
	}

	return res
}

func filterVoices(voices []*mcommon.ElevenLabsVoice, params *model.ElevenLabsVoicesReq) []*mcommon.ElevenLabsVoice {

	search := strings.ToLower(params.Search)

	voices = slices.DeleteFunc(voices, func(voice *mcommon.ElevenLabsVoice) bool {

		if params.Category != "" && voice.Category != params.Category {
			return true
		}

		if len(params.VoiceIds) > 0 && !slices.Contains(params.VoiceIds, voice.VoiceId) {
			return true
		}

		if search == "" {
			return false
		}

		text := voice.Name + "\n" + voice.Description + "\n" + voice.Category
		for _, label := range voice.Labels {
			text += "\n" + label
		}

		return !strings.Contains(strings.ToLower(text), search)
	})

	// 没有创建时间, 其它排序方式保持配置顺序
	if params.Sort == "name" {
		sort.SliceStable(voices, func(i, j int) bool {
			if params.SortDirection == "desc" {
				return voices[i].Name > voices[j].Name
			}
			return voices[i].Name < voices[j].Name
		})
	}

	return voices
}

// 分页标记为上一页最后一个音色, 配置变动时不会重复或遗漏其它音色
func voiceOffset(token string, voices []*mcommon.ElevenLabsVoice) (int, error) {

	if token == "" {
		return 0, nil
	}

	if id, err := base64.RawURLEncoding.DecodeString(token); err == nil {
		if i := slices.IndexFunc(voices, func(voice *mcommon.ElevenLabsVoice) bool { return voice.VoiceId == string(id) }); i >= 0 {
			return i + 1, nil
		}
	}

	return 0, elevenlabs.NewLocalError(http.StatusBadRequest, "invalid_parameters", "'next_page_token' is invalid or expired.", "next_page_token")
}
