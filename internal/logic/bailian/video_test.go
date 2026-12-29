//go:build integration

package bailian

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gogf/gf/v2/encoding/gjson"
	"github.com/gogf/gf/v2/net/ghttp"
	smodel "github.com/iimeta/fastapi-sdk/v2/model"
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

func TestVideoListFilter(t *testing.T) {

	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.Local)

	build := func(query string) (bson.M, error) {
		filter, _, err := videoListFilter(&ghttp.Request{Request: httptest.NewRequest("GET", "/api/v1/tasks?"+query, nil)}, now)
		return filter, err
	}

	filter, err := build("start_time=20261130000000&end_time=20261201000000&status=SUCCEEDED&model_name=m&task_id=video_1")
	if err != nil || filter["status"] != "completed" || filter["model"] != "m" || filter["video_id"] != "video_1" {
		t.Fatalf("filter = %v, err: %v", filter, err)
	}

	if filter["created_at"].(bson.M)["$gte"] != time.Date(2026, 11, 30, 0, 0, 0, 0, time.Local).UnixMilli() {
		t.Fatalf("filter = %v", filter)
	}

	for _, query := range []string{"start_time=bad", "start_time=20261128000000&end_time=20261201000000", "status=running", "page_no=0", "page_size=101"} {
		if _, err = build(query); err == nil {
			t.Errorf("%s must be rejected", query)
		}
	}
}

func TestCreateEstimate(t *testing.T) {

	for _, item := range []struct {
		body, mode, resolution, dynamicRange, audio string
		seconds                                     int
	}{
		{`{"model":"happywan-1.0","input":{"prompt":"a"},"parameters":{"resolution":"480P","dynamic_range":"HDR","audio":false}}`, "no_video_input", "480p", "hdr", "off", 0},
		{`{"model":"wan3.0-video","input":{"prompt":"a","media":[{"type":"reference_video","url":"https://a/v.mp4"}]},"parameters":{"duration":10}}`, "has_video_input", "1080p", "sdr", "on", 10},
		{`{"model":"wan2.2-t2v-plus","input":{"prompt":"a"},"parameters":{"size":"832*480"}}`, "no_video_input", "480p", "sdr", "on", 5},
		{`{"model":"wan3.0-video","input":{"prompt":"a"},"parameters":{"duration":-1}}`, "no_video_input", "1080p", "sdr", "on", 0},
	} {

		req := new(smodel.BailianVideoCreateReq)
		if err := gjson.DecodeTo(item.body, req); err != nil {
			t.Fatal(err)
		}

		if mode, resolution, dynamicRange, audio, seconds := detectVideoMode(req), videoResolution(req), videoDynamicRange(req), videoAudio(req), videoSeconds(req); mode != item.mode || resolution != item.resolution || dynamicRange != item.dynamicRange || audio != item.audio || seconds != item.seconds {
			t.Errorf("%s: got %s %s %s %s %d", item.body, mode, resolution, dynamicRange, audio, seconds)
		}
	}
}

func TestConvTaskVideoToBailianRes(t *testing.T) {

	ctx := context.Background()

	res := convTaskVideoToBailianRes(ctx, &entity.TaskVideo{
		VideoId: "video_1", Model: "public", Status: "completed", CompletedAt: 1, VideoUrl: "https://cdn/v.mp4",
		ResponseData: map[string]any{
			"request_id": "up-req",
			"output":     map[string]any{"task_id": "up-1", "task_status": "SUCCEEDED", "submit_time": "s", "new_field": 1, "results": map[string]any{"video_url": "https://up/v.mp4"}},
			"usage":      map[string]any{"SR": "720"},
		},
	})

	j := gjson.New(res)
	if j.Get("output.task_id").String() != "video_1" || j.Get("output.results.video_url").String() != "https://cdn/v.mp4" || j.Get("output.new_field").Int() != 1 ||
		j.Get("usage.SR").String() != "720" || j.Get("request_id").String() == "up-req" {
		t.Fatalf("res = %s", j.String())
	}

	j = gjson.New(convTaskVideoToBailianRes(ctx, &entity.TaskVideo{VideoId: "video_2", Status: "failed", Error: &smodel.VideoError{Code: "DataInspectionFailed", Message: "blocked"},
		ResponseData: map[string]any{"output": map[string]any{"task_id": "up-2", "task_status": "FAILED", "code": "DataInspectionFailed", "message": "blocked"}}}))
	if j.Get("output.task_status").String() != "FAILED" || j.Get("output.code").String() != "DataInspectionFailed" || !j.Get("usage").IsEmpty() {
		t.Fatalf("res = %s", j.String())
	}

	j = gjson.New(convTaskVideoToBailianRes(ctx, &entity.TaskVideo{VideoId: "video_3", Status: "expired"}))
	if j.Get("output.task_status").String() != "UNKNOWN" || len(j.Get("output").Map()) != 2 {
		t.Fatalf("res = %s", j.String())
	}
}
