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
	ISand interface {
		// VideoCreate 创建任务, 返回网关任务号
		VideoCreate(ctx context.Context, request *ghttp.Request, path string, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (responseBytes []byte, err error)
		// VideoRetrieve 查询任务, 只能用创建时的接口查询
		VideoRetrieve(ctx context.Context, path, taskId string) (responseBytes []byte, err error)
		// AssetUpload 上传素材, 返回网关素材号
		AssetUpload(ctx context.Context, request *ghttp.Request) (responseBytes []byte, err error)
		// AssetRetrieve 查询素材
		AssetRetrieve(ctx context.Context, assetId string) (responseBytes []byte, err error)
		// AssetDelete 删除素材
		AssetDelete(ctx context.Context, assetId string) (responseBytes []byte, err error)
	}
)

var (
	localSand ISand
)

func Sand() ISand {
	if localSand == nil {
		panic("implement not found for interface ISand, forgot register?")
	}
	return localSand
}

func RegisterSand(i ISand) {
	localSand = i
}
