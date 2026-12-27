package elevenlabs

import (
	"context"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/iimeta/fastapi/v2/api/elevenlabs/v1"
	"github.com/iimeta/fastapi/v2/api/elevenlabs/v2"
	"github.com/iimeta/fastapi/v2/internal/model"
	"github.com/iimeta/fastapi/v2/internal/service"
)

func (c *ControllerV1) Voices(ctx context.Context, req *v1.VoicesReq) (res *v1.VoicesRes, err error) {

	g.RequestFromCtx(ctx).Response.WriteJson(g.Map{"voices": service.ElevenLabs().AllVoices(ctx)})

	return
}

func (c *ControllerV1) Voice(ctx context.Context, req *v1.VoiceReq) (res *v1.VoiceRes, err error) {

	r := g.RequestFromCtx(ctx)

	voice, err := service.ElevenLabs().Voice(ctx, r.GetRouter("voice_id").String())
	if err != nil {
		return nil, err
	}

	r.Response.WriteJson(voice)

	return
}

func (c *ControllerV2) Voices(ctx context.Context, req *v2.VoicesReq) (res *v2.VoicesRes, err error) {

	var (
		r     = g.RequestFromCtx(ctx)
		query = r.URL.Query()
	)

	voices, err := service.ElevenLabs().Voices(ctx, &model.ElevenLabsVoicesReq{
		PageSize:          g.NewVar(query.Get("page_size")).Int(),
		NextPageToken:     query.Get("next_page_token"),
		Search:            query.Get("search"),
		Category:          query.Get("category"),
		VoiceIds:          query["voice_ids"],
		Sort:              query.Get("sort"),
		SortDirection:     query.Get("sort_direction"),
		IncludeTotalCount: !query.Has("include_total_count") || g.NewVar(query.Get("include_total_count")).Bool(),
	})
	if err != nil {
		return nil, err
	}

	r.Response.WriteJson(voices)

	return
}
