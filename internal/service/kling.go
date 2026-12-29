// ================================================================================
// Code generated and maintained by GoFrame CLI tool. DO NOT EDIT.
// You can delete these comments if you wish manually maintain this interface file.
// ================================================================================

package service

import (
	"context"

	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/iimeta/fastapi/v2/internal/model"
)

type (
	IKling interface {
		// VideoCreate 文生视频、图生视频、全能参考, 能力和模型都在路径里
		VideoCreate(ctx context.Context, request *ghttp.Request, capability string, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (responseBytes []byte, err error)
		// VideoRetrieve 批量查询任务, 只返回当前密钥创建的任务
		VideoRetrieve(ctx context.Context, request *ghttp.Request) (responseBytes []byte, err error)
		// VideoList 只返回当前密钥创建的任务, 不透传上游账号范围的列表
		VideoList(ctx context.Context, request *ghttp.Request) (responseBytes []byte, err error)
	}
)

var (
	localKling IKling
)

func Kling() IKling {
	if localKling == nil {
		panic("implement not found for interface IKling, forgot register?")
	}
	return localKling
}

func RegisterKling(i IKling) {
	localKling = i
}
