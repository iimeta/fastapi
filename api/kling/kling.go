// =================================================================================
// Code generated and maintained by GoFrame CLI tool. DO NOT EDIT.
// =================================================================================

package kling

import (
	"context"

	"github.com/iimeta/fastapi/v2/api/kling/v1"
)

type IKlingV1 interface {
	TextToVideo(ctx context.Context, req *v1.TextToVideoReq) (res *v1.TextToVideoRes, err error)
	ImageToVideo(ctx context.Context, req *v1.ImageToVideoReq) (res *v1.ImageToVideoRes, err error)
	OmniVideo(ctx context.Context, req *v1.OmniVideoReq) (res *v1.OmniVideoRes, err error)
	TaskRetrieve(ctx context.Context, req *v1.TaskRetrieveReq) (res *v1.TaskRetrieveRes, err error)
	TaskList(ctx context.Context, req *v1.TaskListReq) (res *v1.TaskListRes, err error)
}
