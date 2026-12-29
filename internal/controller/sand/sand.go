package sand

import (
	"context"

	"github.com/gogf/gf/v2/net/ghttp"
	ssand "github.com/iimeta/fastapi-sdk/v2/sand"
)

// Routes 不用框架的规范路由: 框架会先解析请求体, 无效的 JSON 会变成 500, 表单会被读走无法原样转发
func Routes() map[string]any {

	c := NewV1()

	return map[string]any{
		"POST:" + ssand.NATIVE_PATH:                     handler(c.GenerationCreate),
		"GET:" + ssand.NATIVE_PATH + "/{generation_id}": handler(c.GenerationRetrieve),
		"POST:" + ssand.ARK_PATH:                        handler(c.ArkCreate),
		"GET:" + ssand.ARK_PATH + "/{task_id}":          handler(c.ArkRetrieve),
		"POST:" + ssand.ASSET_PATH:                      handler(c.AssetUpload),
		"GET:" + ssand.ASSET_PATH + "/{asset_id}":       handler(c.AssetRetrieve),
		"DELETE:" + ssand.ASSET_PATH + "/{asset_id}":    handler(c.AssetDelete),
	}
}

func handler[Req, Res any](call func(ctx context.Context, req *Req) (*Res, error)) func(r *ghttp.Request) {
	return func(r *ghttp.Request) {
		if _, err := call(r.GetCtx(), new(Req)); err != nil {
			r.SetError(err)
		}
	}
}
