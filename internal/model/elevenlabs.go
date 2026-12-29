package model

import (
	"mime/multipart"

	"github.com/iimeta/fastapi/v2/internal/model/common"
)

// ElevenLabs 官方原生请求
type ElevenLabsReq struct {
	Endpoint    string
	Action      string
	Model       string // 请求的 model_id, 未传时为默认模型
	IsModelSet  bool   // 请求是否传了 model_id
	Path        string // 官方路径
	RawQuery    string // 查询参数, 已去掉网关密钥
	ContentType string
	Body        []byte
	Form        *multipart.Form
	Input       string            // 输入文本, 用于日志
	IsNoLog     bool              // 客户端要求不保留内容(enable_logging=false), 日志不记录文本
	Usage       common.AudioUsage // 由请求得出的用量
	Binding     common.ElevenLabsBinding
}

// 音色列表查询参数
type ElevenLabsVoicesReq struct {
	PageSize          int
	NextPageToken     string
	Search            string
	Category          string
	VoiceIds          []string
	Sort              string
	SortDirection     string
	IncludeTotalCount bool
}

type ElevenLabsVoice struct {
	VoiceId     string            `json:"voice_id"`
	Name        string            `json:"name"`
	Category    string            `json:"category,omitempty"`
	Description string            `json:"description,omitempty"`
	Labels      map[string]string `json:"labels"`
	PreviewUrl  string            `json:"preview_url,omitempty"`
}

type ElevenLabsVoicesRes struct {
	Voices        []ElevenLabsVoice `json:"voices"`
	HasMore       bool              `json:"has_more"`
	TotalCount    int               `json:"total_count"`
	NextPageToken *string           `json:"next_page_token"`
}
