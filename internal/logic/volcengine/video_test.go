//go:build integration

package volcengine

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"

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

func TestConvUpstreamBody(t *testing.T) {

	plain := []byte(`{ "model":"m", "unknown": 1.0 }`)
	if body, err := convUpstreamBody(plain, nil); err != nil || string(body) != string(plain) {
		t.Fatalf("body must be kept, got %s, err: %v", body, err)
	}

	body, err := convUpstreamBody([]byte(`{"model":"m","callback_url":"https://a.com/cb","seed":9007199254740993,"unknown":{"a":1.0},"content":[{"type":"draft_task","draft_task":{"id":"video_1"}}]}`), &entity.TaskVideo{JobId: "cgt-1"})
	if err != nil {
		t.Fatal(err)
	}

	fields := make(map[string]json.RawMessage)
	if err = json.Unmarshal(body, &fields); err != nil {
		t.Fatal(err)
	}

	if fields["callback_url"] != nil || string(fields["seed"]) != "9007199254740993" || string(fields["unknown"]) != `{"a":1.0}` || string(fields["content"]) != `[{"draft_task":{"id":"cgt-1"},"type":"draft_task"}]` {
		t.Fatalf("body = %s", body)
	}

	if _, err = convUpstreamBody([]byte(`[]`), nil); err == nil {
		t.Fatal("invalid body must be rejected")
	}
}

func TestVideoListFilter(t *testing.T) {

	now := time.UnixMilli(1_800_000_000_000)

	query, _ := url.ParseQuery("filter.task_ids=a&filter.task_ids=b&filter.model=m&filter.service_tier=flex&filter.status=running")
	filter := videoListFilter(query, "sk-1", now)

	raw, err := bson.MarshalExtJSON(filter, false, false)
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{`"creator":"sk-1"`, `{"video_id":{"$in":["a","b"]}}`, `{"model":"m"}`, `{"request_data.service_tier":"flex"}`, `{"status":"in_progress"}`, `1799395200000`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("missing %s in %s", want, raw)
		}
	}
}

func TestConvTaskVideoToVolcRes(t *testing.T) {

	ctx := context.Background()

	task := &entity.TaskVideo{
		VideoId: "video_1", JobId: "cgt-1", Model: "public", Status: "completed", CompletedAt: 1, VideoUrl: "https://cdn/v.mp4", LastFrameUrl: "https://cdn/l.png",
		ResponseData: map[string]any{
			"id": "cgt-1", "model": "ep-1", "status": "succeeded", "created_at": 1, "seed": 7, "resolution": "720p", "new_field": "kept", "draft_task_id": "cgt-0",
			"content": map[string]any{"video_url": "https://up/v.mp4", "last_frame_url": "https://up/l.png", "extra_url": "https://up/x.mp4?sign=1", "new_field": "kept"},
			"usage":   map[string]any{"completion_tokens": 10},
		},
		RequestData: map[string]any{"content": bson.A{bson.D{{Key: "draft_task", Value: bson.D{{Key: "id", Value: "video_0"}}}}}}, // 与数据库读出的类型一致
	}

	res := convTaskVideoToVolcRes(ctx, task)
	content := res["content"].(map[string]any)

	if res["id"] != "video_1" || res["model"] != "public" || res["status"] != "succeeded" || res["new_field"] != "kept" || res["draft_task_id"] != "video_0" ||
		content["video_url"] != "https://cdn/v.mp4" || content["last_frame_url"] != "https://cdn/l.png" || content["new_field"] != "kept" {
		t.Fatalf("res = %v", res)
	}

	data, _ := json.Marshal(res)
	if strings.Contains(string(data), "cgt-") || strings.Contains(string(data), "ep-1") || strings.Contains(string(data), "https://up/") {
		t.Fatalf("upstream value leaked: %s", data)
	}

	// 没有完成时也不能带出上游链接
	task.Status = "in_progress"
	if data, _ = json.Marshal(convTaskVideoToVolcRes(ctx, task)); strings.Contains(string(data), "https://up/x") {
		t.Fatalf("upstream url leaked: %s", data)
	}

	// 还没有上游响应时用请求参数补齐
	res = convTaskVideoToVolcRes(ctx, &entity.TaskVideo{VideoId: "video_2", Status: "queued", Seconds: 5, CreatedAt: 2000, RequestData: map[string]any{"ratio": "16:9"}, ResponseData: map[string]any{"id": "cgt-2"}})
	if res["status"] != "queued" || res["ratio"] != "16:9" || res["duration"] != 5 || res["created_at"] != int64(2) || res["content"] != nil {
		t.Fatalf("res = %v", res)
	}

	for want, item := range map[string]*entity.TaskVideo{
		"running": {Status: "in_progress"}, "expired": {Status: "expired"}, "succeeded": {Status: "expired", CompletedAt: 1}, "cancelled": {Status: "cancelled"}, "failed": {Status: "failed"},
	} {
		if got := volcStatus(item); got != want {
			t.Errorf("status %+v: got %s, want %s", item.Status, got, want)
		}
	}
}
