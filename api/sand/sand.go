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
}
