package v1

import (
	"github.com/gogf/gf/v2/frame/g"
)

// TextToVideo接口请求参数
type TextToVideoReq struct {
	g.Meta `path:"/text-to-video/{model}" tags:"kling" method:"post" summary:"TextToVideo接口"`
}

// TextToVideo接口响应参数
type TextToVideoRes struct {
	g.Meta `mime:"application/json" example:"json"`
}

// ImageToVideo接口请求参数
type ImageToVideoReq struct {
	g.Meta `path:"/image-to-video/{model}" tags:"kling" method:"post" summary:"ImageToVideo接口"`
}

// ImageToVideo接口响应参数
type ImageToVideoRes struct {
	g.Meta `mime:"application/json" example:"json"`
}

// OmniVideo接口请求参数
type OmniVideoReq struct {
	g.Meta `path:"/omni-video/{model}" tags:"kling" method:"post" summary:"OmniVideo接口"`
}

// OmniVideo接口响应参数
type OmniVideoRes struct {
	g.Meta `mime:"application/json" example:"json"`
}

// TaskRetrieve接口请求参数
type TaskRetrieveReq struct {
	g.Meta `path:"/tasks" tags:"kling" method:"get" summary:"TaskRetrieve接口"`
}

// TaskRetrieve接口响应参数
type TaskRetrieveRes struct {
	g.Meta `mime:"application/json" example:"json"`
}

// TaskList接口请求参数
type TaskListReq struct {
	g.Meta `path:"/tasks" tags:"kling" method:"post" summary:"TaskList接口"`
}

// TaskList接口响应参数
type TaskListRes struct {
	g.Meta `mime:"application/json" example:"json"`
}
