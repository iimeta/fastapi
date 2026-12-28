// =================================================================================
// Code generated and maintained by GoFrame CLI tool. DO NOT EDIT.
// =================================================================================

package sand

import (
	"context"

	"github.com/iimeta/fastapi/v2/api/sand/v1"
)

type ISandV1 interface {
	GenerationCreate(ctx context.Context, req *v1.GenerationCreateReq) (res *v1.GenerationCreateRes, err error)
	GenerationRetrieve(ctx context.Context, req *v1.GenerationRetrieveReq) (res *v1.GenerationRetrieveRes, err error)
	ArkCreate(ctx context.Context, req *v1.ArkCreateReq) (res *v1.ArkCreateRes, err error)
	ArkRetrieve(ctx context.Context, req *v1.ArkRetrieveReq) (res *v1.ArkRetrieveRes, err error)
	AssetUpload(ctx context.Context, req *v1.AssetUploadReq) (res *v1.AssetUploadRes, err error)
	AssetRetrieve(ctx context.Context, req *v1.AssetRetrieveReq) (res *v1.AssetRetrieveRes, err error)
	AssetDelete(ctx context.Context, req *v1.AssetDeleteReq) (res *v1.AssetDeleteRes, err error)
}
