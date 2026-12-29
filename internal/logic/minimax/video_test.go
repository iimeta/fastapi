//go:build integration

package minimax

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/iimeta/fastapi/v2/internal/config"
	mcommon "github.com/iimeta/fastapi/v2/internal/model/common"
	"github.com/iimeta/fastapi/v2/internal/model/entity"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func init() {
	config.Cfg = &config.Config{SysConfig: &entity.SysConfig{
		Core:           &mcommon.Core{ErrorPrefix: "fastapi"},
		Base:           &mcommon.Base{},
		VideoTask:      &mcommon.VideoTask{},
		NotShieldError: &mcommon.NotShieldError{},
	}}
}

func TestConvTaskVideoToMiniMaxRes(t *testing.T) {

	upstream := bson.D{
		{Key: "id", Value: "up-1"}, {Key: "model", Value: "ep-1"}, {Key: "status", Value: "succeeded"}, {Key: "created_at", Value: 1}, {Key: "new_field", Value: "kept"},
		{Key: "content", Value: bson.D{{Key: "url", Value: "https://up/v.mp4"}}}, {Key: "usage", Value: bson.D{{Key: "billable_seconds", Value: 6}}},
	}
	flat := map[string]any{}
	for _, e := range upstream {
		flat[e.Key] = e.Value
	}

	const done = `{"content":{"url":"https://cdn/v.mp4"},"created_at":1,"id":"video_1","model":"public","new_field":"kept","status":"succeeded","usage":{"billable_seconds":6}}`

	tests := []struct {
		name string
		task entity.TaskVideo
		want string
	}{
		{"完成", entity.TaskVideo{Status: "completed", VideoUrl: "https://cdn/v.mp4", ResponseData: map[string]any{"task": upstream}}, `{"task":` + done + `}`},
		{"平铺", entity.TaskVideo{Status: "completed", VideoUrl: "https://cdn/v.mp4", ResponseData: flat, RequestData: map[string]any{"response_format": "flat"}}, done},
		{"刚创建", entity.TaskVideo{Status: "queued", Seconds: 6, CreatedAt: 2000, UpdatedAt: 2000, ResponseData: map[string]any{"task_id": "up-1"}, RequestData: map[string]any{"ratio": "9:16"}},
			`{"task":{"created_at":2,"duration":6,"id":"video_1","modality":"video","model":"public","ratio":"9:16","resolution":"768P","status":"queued","task_type":"generation","updated_at":2,"usage":{}}}`},
		{"失败原因原样返回", entity.TaskVideo{Status: "failed", ResponseData: map[string]any{"task": bson.D{{Key: "id", Value: "up-1"}, {Key: "created_at", Value: 1}, {Key: "error", Value: bson.D{{Key: "code", Value: "1026"}, {Key: "message", Value: "sensitive"}}}}}},
			`{"task":{"created_at":1,"error":{"code":"1026","message":"sensitive"},"id":"video_1","model":"public","status":"failed"}}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.task.VideoId, tt.task.Model = "video_1", "public"
			got, _ := json.Marshal(convTaskVideoToMiniMaxRes(context.Background(), &tt.task))
			if string(got) != tt.want {
				t.Fatalf("got  %s\nwant %s", got, tt.want)
			}
		})
	}

	for want, task := range map[string]*entity.TaskVideo{
		"running": {Status: "in_progress"}, "succeeded": {Status: "expired", CompletedAt: 1}, "failed": {Status: "expired"}, "cancelled": {Status: "cancelled"},
	} {
		if got := miniMaxStatus(task); got != want {
			t.Errorf("status %s: got %s, want %s", task.Status, got, want)
		}
	}
}
