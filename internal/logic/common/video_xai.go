package common

import (
	"context"
	"slices"
	"strings"

	"github.com/gogf/gf/v2/util/gconv"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/internal/model/entity"
)

// 官方文档列出的任务失败错误码, 其余的是网关自身判定的失败
var xaiVideoErrorCodes = []string{"invalid_argument", "permission_denied", "failed_precondition", "service_unavailable", "internal_error"}

// XAIVideoResponse 组装 xAI 官方格式的查询响应: 以上游原始响应为底稿, 只替换任务号、模型名和文件地址
func XAIVideoResponse(ctx context.Context, task *entity.TaskVideo) map[string]any {

	res := VideoUpstreamResponse(task)

	// 刚创建时保存的是创建响应, 没有状态
	if res["status"] == nil && res["error"] == nil {
		res = make(map[string]any)
	}

	res["request_id"] = task.VideoId
	res["model"] = task.Model
	res["status"] = xaiVideoStatus(task)

	switch res["status"] {
	case "pending":
		res["progress"] = task.Progress
	case "done":
		res["progress"] = 100
		res["video"] = xaiVideoContent(task, res["video"])
	case "failed":
		delete(res, "progress")
		delete(res, "code")
		res["error"] = xaiVideoError(ctx, task)
	}

	return res
}

func xaiVideoStatus(task *entity.TaskVideo) string {
	switch task.Status {
	case "completed":
		return "done"
	case "expired":
		// 旧版后台会把转存到期的已完成任务改为 expired
		if task.CompletedAt > 0 {
			return "done"
		}
		return "failed"
	case "failed", "cancelled", "deleted":
		return "failed"
	default:
		return "pending"
	}
}

func xaiVideoContent(task *entity.TaskVideo, upstream any) map[string]any {

	video, _ := upstream.(map[string]any)

	if video == nil {
		video = map[string]any{"duration": task.Seconds, "respect_moderation": true}
	}

	if video["url"] = nil; task.VideoUrl != "" {
		video["url"] = ResolveVideoUrl(task.VideoUrl)
	}

	return video
}

func xaiVideoError(ctx context.Context, task *entity.TaskVideo) map[string]any {

	code, message := "internal_error", "The video generation failed."

	if task.Error != nil {
		if code, message = task.Error.Code, task.Error.Message; !slices.Contains(xaiVideoErrorCodes, code) && !strings.HasPrefix(code, "imagine:") {
			code, message = errors.ShieldError(ctx, code, message)
		}
	}

	return map[string]any{"code": gconv.String(code), "message": message}
}
