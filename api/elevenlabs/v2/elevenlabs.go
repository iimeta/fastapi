package v2

import (
	"github.com/gogf/gf/v2/frame/g"
)

// Voices接口请求参数
type VoicesReq struct {
	g.Meta `path:"/voices" tags:"elevenlabs" method:"get" summary:"Voices接口"`
}

// Voices接口响应参数
type VoicesRes struct {
	g.Meta `mime:"application/json" example:"json"`
}
