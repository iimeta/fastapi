// ================================================================================
// Code generated and maintained by GoFrame CLI tool. DO NOT EDIT.
// You can delete these comments if you wish manually maintain this interface file.
// ================================================================================

package service

import (
	"context"

	smodel "github.com/iimeta/fastapi-sdk/v2/model"
	"github.com/iimeta/fastapi/v2/internal/model"
	"github.com/iimeta/fastapi/v2/utility/typesafe"
)

type (
	ITypeSafe interface {
		// SystemOne
		SystemOne(ctx context.Context, params *typesafe.Request, fallbackModelAgent *model.ModelAgent, fallbackModel *model.Model, retry ...int) (response smodel.TypeSafeSystemOneResponse, err error)
		// 模型列表, 与鉴权(InitMAK)逻辑保持一致, 只返回当前密钥可以请求的 TypeSafe 模型
		Models(ctx context.Context) (*model.TypeSafeModelsRes, error)
	}
)

var (
	localTypeSafe ITypeSafe
)

func TypeSafe() ITypeSafe {
	if localTypeSafe == nil {
		panic("implement not found for interface ITypeSafe, forgot register?")
	}
	return localTypeSafe
}

func RegisterTypeSafe(i ITypeSafe) {
	localTypeSafe = i
}
