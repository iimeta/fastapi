package v1

import (
	"github.com/gogf/gf/v2/frame/g"
)

// 请求参数不在这里声明: 官方对类型、重复字段、null 等都有严格要求, 由上游按原始请求判断

// GenerationCreate接口请求参数
type GenerationCreateReq struct {
	g.Meta `path:"/v2/generations" tags:"sand" method:"post" summary:"GenerationCreate接口"`
}

// GenerationCreate接口响应参数
type GenerationCreateRes struct {
	g.Meta `mime:"application/json" example:"json"`
}

// GenerationRetrieve接口请求参数
type GenerationRetrieveReq struct {
	g.Meta `path:"/v2/generations/{generation_id}" tags:"sand" method:"get" summary:"GenerationRetrieve接口"`
}

// GenerationRetrieve接口响应参数
type GenerationRetrieveRes struct {
	g.Meta `mime:"application/json" example:"json"`
}

// ArkCreate接口请求参数
type ArkCreateReq struct {
	g.Meta `path:"/compatible/ark/api/v3/contents/generations/tasks" tags:"sand" method:"post" summary:"方舟兼容ArkCreate接口"`
}

// ArkCreate接口响应参数
type ArkCreateRes struct {
	g.Meta `mime:"application/json" example:"json"`
}

// ArkRetrieve接口请求参数
type ArkRetrieveReq struct {
	g.Meta `path:"/compatible/ark/api/v3/contents/generations/tasks/{task_id}" tags:"sand" method:"get" summary:"方舟兼容ArkRetrieve接口"`
}

// ArkRetrieve接口响应参数
type ArkRetrieveRes struct {
	g.Meta `mime:"application/json" example:"json"`
}

// AssetUpload接口请求参数
type AssetUploadReq struct {
	g.Meta `path:"/v1/assets" tags:"sand" method:"post" summary:"AssetUpload接口"`
}

// AssetUpload接口响应参数
type AssetUploadRes struct {
	g.Meta `mime:"application/json" example:"json"`
}

// AssetRetrieve接口请求参数
type AssetRetrieveReq struct {
	g.Meta `path:"/v1/assets/{asset_id}" tags:"sand" method:"get" summary:"AssetRetrieve接口"`
}

// AssetRetrieve接口响应参数
type AssetRetrieveRes struct {
	g.Meta `mime:"application/json" example:"json"`
}

// AssetDelete接口请求参数
type AssetDeleteReq struct {
	g.Meta `path:"/v1/assets/{asset_id}" tags:"sand" method:"delete" summary:"AssetDelete接口"`
}

// AssetDelete接口响应参数
type AssetDeleteRes struct {
	g.Meta `mime:"application/json" example:"json"`
}
