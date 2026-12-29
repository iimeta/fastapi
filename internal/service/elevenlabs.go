// ================================================================================
// Code generated and maintained by GoFrame CLI tool. DO NOT EDIT.
// You can delete these comments if you wish manually maintain this interface file.
// ================================================================================

package service

import (
	"context"
	"encoding/json"

	"github.com/iimeta/fastapi/v2/internal/model"
)

type (
	IElevenLabs interface {
		// 官方原生请求, 响应直接写给客户端
		Native(ctx context.Context, params *model.ElevenLabsReq, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (err error)
		// 解析并校验官方原生请求
		Parse(ctx context.Context) (*model.ElevenLabsReq, error)
		// 官方格式的模型列表, 只包含当前密钥可用的模型, 详细信息取自上游
		Models(ctx context.Context, models []*model.Model) []json.RawMessage
		// 音色列表, 只返回管理员允许且当前用户可用的音色, 不查询上游, 避免暴露渠道账号的其它音色
		Voices(ctx context.Context, params *model.ElevenLabsVoicesReq) (*model.ElevenLabsVoicesRes, error)
		// 旧版音色列表, 不分页
		AllVoices(ctx context.Context) []model.ElevenLabsVoice
		// 音色详情
		Voice(ctx context.Context, voiceId string) (*model.ElevenLabsVoice, error)
	}
)

var (
	localElevenLabs IElevenLabs
)

func ElevenLabs() IElevenLabs {
	if localElevenLabs == nil {
		panic("implement not found for interface IElevenLabs, forgot register?")
	}
	return localElevenLabs
}

func RegisterElevenLabs(i IElevenLabs) {
	localElevenLabs = i
}
