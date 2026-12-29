//go:build integration

package kling

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/gogf/gf/v2/encoding/gjson"
	"github.com/iimeta/fastapi-sdk/v2/kling"
	"github.com/iimeta/fastapi/v2/internal/config"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	mcommon "github.com/iimeta/fastapi/v2/internal/model/common"
	"github.com/iimeta/fastapi/v2/internal/model/entity"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func init() {
	config.Cfg = &config.Config{SysConfig: &entity.SysConfig{
		Core:           &mcommon.Core{ErrorPrefix: "fastapi"},
		Base:           &mcommon.Base{},
		NotShieldError: &mcommon.NotShieldError{},
	}}
}

func TestConvUpstreamBody(t *testing.T) {

	body, err := convUpstreamBody([]byte(`{"contents":[{"type":"prompt","text":"a"}],"settings":{"duration":5,"multi_shot":false,"unknown":1.0,"seed":9007199254740993},"options":{"callback_url":"https://a.b","external_task_id":"mine","watermark_info":{"enabled":false}}}`), "gw-1")
	if err != nil {
		t.Fatal(err)
	}

	fields := map[string]json.RawMessage{}
	_ = json.Unmarshal(body, &fields)

	if len(fields) != 3 || string(fields["settings"]) != `{"duration":5,"multi_shot":false,"unknown":1.0,"seed":9007199254740993}` || string(fields["options"]) != `{"external_task_id":"gw-1","watermark_info":{"enabled":false}}` {
		t.Fatalf("body = %s", body)
	}

	// 没有 options 时只补自定义任务号, 不写入 model 等字段
	if body, _ = convUpstreamBody([]byte(`{"prompt":"a"}`), "gw-1"); string(body) != `{"options":{"external_task_id":"gw-1"},"prompt":"a"}` {
		t.Fatalf("body = %s", body)
	}
}

func TestParseCreateRequest(t *testing.T) {

	tests := []struct {
		name       string
		capability string
		model      string
		body       string
		want       createParams
		wantErr    string
	}{
		{"4.0 默认值", kling.CAPABILITY_TEXT_TO_VIDEO, "kling-4.0", `{"prompt":"a"}`, createParams{Prompt: "a", Resolution: "1080p", DynamicRange: "sdr", Audio: "on", VideoMode: "no_video_input"}, ""},
		{"4.0 4K HDR", kling.CAPABILITY_OMNI_VIDEO, "kling-4.0", `{"contents":[{"type":"prompt","text":"p"},{"type":"feature_video","url":"https://a/b"}],"settings":{"resolution":"4K","dynamic_range":"hdr","duration":5,"audio":"off"}}`, createParams{Prompt: "p", Resolution: "4k", DynamicRange: "hdr", Audio: "off", VideoMode: "has_video_input", Seconds: 5}, ""},
		{"3.0 默认无声5秒", kling.CAPABILITY_TEXT_TO_VIDEO, "kling-3.0", `{"prompt":"a"}`, createParams{Prompt: "a", Resolution: "720p", DynamicRange: "sdr", Audio: "off", VideoMode: "no_video_input", Seconds: 5}, ""},
		{"3.0 有声, 时长为字符串", kling.CAPABILITY_TEXT_TO_VIDEO, "kling-3.0", `{"prompt":"a","settings":{"audio":"native","duration":"10"}}`, createParams{Prompt: "a", Resolution: "720p", DynamicRange: "sdr", Audio: "on", VideoMode: "no_video_input", Seconds: 10}, ""},
		{"编辑视频 duration 不生效", kling.CAPABILITY_OMNI_VIDEO, "kling-3.0-omni", `{"contents":[{"type":"base_video","url":"https://a/b"}],"settings":{"duration":5}}`, createParams{Resolution: "720p", DynamicRange: "sdr", Audio: "off", VideoMode: "has_video_input"}, ""},
		{"分辨率超出范围", kling.CAPABILITY_TEXT_TO_VIDEO, "kling-4.0-flash", `{"settings":{"resolution":"1080p"}}`, createParams{}, "resolution"},
		{"主体暂不支持", kling.CAPABILITY_OMNI_VIDEO, "kling-3.0-omni", `{"contents":[{"type":"element","element_id":"1"}]}`, createParams{}, "element"},
		{"音色暂不支持", kling.CAPABILITY_IMAGE_TO_VIDEO, "kling-2.6", `{"contents":[{"type":"voice","voice_id":"1"}]}`, createParams{}, "voice"},
		{"回调地址无效", kling.CAPABILITY_TEXT_TO_VIDEO, "kling-3.0", `{"options":{"callback_url":"ftp://a"}}`, createParams{}, "callback_url"},
		{"不是对象", kling.CAPABILITY_TEXT_TO_VIDEO, "kling-3.0", `[1]`, createParams{}, "JSON"},
		{"空请求体", kling.CAPABILITY_TEXT_TO_VIDEO, "kling-3.0", ``, createParams{}, "JSON"},
		{"options 类型错误", kling.CAPABILITY_TEXT_TO_VIDEO, "kling-3.0", `{"options":"x"}`, createParams{}, "options"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			got, err := parseCreateRequest([]byte(tt.body), kling.GetVideoModel(tt.capability, tt.model))

			if tt.wantErr != "" {
				native := &common.VideoNativeError{}
				if !errors.As(err, &native) || native.Status != 400 || native.Code != "1201" || !strings.Contains(native.Message, tt.wantErr) {
					t.Fatalf("err = %v", err)
				}
				return
			}

			if err != nil || *got != tt.want {
				t.Fatalf("got = %+v, err = %v", got, err)
			}
		})
	}
}

func TestParseListRequest(t *testing.T) {

	now := time.UnixMilli(1_800_000_000_000)

	query, err := parseListRequest(nil, "sk-1", now)
	if err != nil || query.Limit != 100 || query.Start != now.Add(-30*24*time.Hour).UnixMilli() || query.Filter["creator"] != "sk-1" {
		t.Fatalf("query = %+v, err = %v", query, err)
	}

	// 时间可以是字符串或数字; 传了 cursor 时忽略时间范围
	if query, err = parseListRequest([]byte(`{"start_time":"1700000000000","end_time":1700000001000,"limit":500,"filters":[{"key":"status","values":["succeeded","failed"]}]}`), "sk-1", now); err != nil || query.Start != 1700000000000 || query.Limit != 500 {
		t.Fatalf("query = %+v, err = %v", query, err)
	}

	cursor := encodeCursor(&listCursor{CreatedAt: 1700000000500, Id: "a", Start: 1700000000000})
	if query, err = parseListRequest([]byte(`{"start_time":"1","cursor":"`+cursor+`"}`), "sk-1", now); err != nil || query.Start != 1700000000000 || len(query.Filter["$and"].(bson.A)) != 3 {
		t.Fatalf("query = %+v, err = %v", query, err)
	}

	for _, body := range []string{`{"limit":0}`, `{"limit":501}`, `{"cursor":"x"}`, `{"start_time":"abc"}`, `{"start_time":2,"end_time":1}`, `{"filters":[{"key":"x"}]}`, `{"filters":[{"key":"status","values":["x"]}]}`, `[]`} {
		if _, err = parseListRequest([]byte(body), "sk-1", now); err == nil {
			t.Errorf("%s should be rejected", body)
		}
	}
}

func TestConvTask(t *testing.T) {

	task := &entity.TaskVideo{
		VideoId: "video_1", ExternalTaskId: "mine", Status: "completed", CompletedAt: 1, FilePath: "a.mp4", VideoUrl: "/a.mp4",
		ExtraFiles: []*mcommon.VideoFile{{SourceUrl: "https://up/w", Url: "/w.mp4"}},
		ResponseData: map[string]any{"code": 0, "message": "SUCCEED", "data": []any{map[string]any{
			"id": "up-1", "external_id": "gw-1", "status": "succeeded", "create_time": 1722769557708,
			"outputs": []any{map[string]any{"type": "video", "id": "o1", "url": "https://up/a", "watermark_url": "https://up/w", "duration": "5.1", "expires_at": 1722769557708}, map[string]any{"type": "video", "url": "https://up/b"}},
			"usage":   map[string]any{"input_duration": "0", "output_duration": "5"},
			"billing": []any{map[string]any{"amount": "8"}},
		}}},
	}

	got := gjson.MustEncodeString(convTask(context.Background(), task))

	for _, want := range []string{`"id":"video_1"`, `"external_id":"mine"`, `"url":"/a.mp4"`, `"watermark_url":"/w.mp4"`, `"url":"https://up/b"`, `"create_time":1722769557708`, `"expires_at":1722769557708`, `"output_duration":"5"`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}

	for _, leaked := range []string{"billing", "up-1", "gw-1"} {
		if strings.Contains(got, leaked) {
			t.Errorf("%s leaked: %s", leaked, got)
		}
	}
}

func TestIsRefreshNeeded(t *testing.T) {

	now := time.Unix(1_800_000_000, 0)
	task := &entity.TaskVideo{Status: "completed", CompletedAt: now.Add(-time.Hour).Unix(), JobId: "1", Key: "k", ModelAgent: &entity.ModelAgent{}}

	if !isRefreshNeeded(task, now) {
		t.Fatal("upstream urls may have expired, should refresh")
	}

	if task.RefreshedAt = now.Add(-time.Minute).UnixMilli(); isRefreshNeeded(task, now) {
		t.Fatal("just refreshed")
	}

	if task.RefreshedAt, task.FilePath = 0, "a.mp4"; isRefreshNeeded(task, now) {
		t.Fatal("stored files do not expire upstream")
	}

	if task.FilePath, task.CompletedAt = "", now.Add(-31*24*time.Hour).Unix(); isRefreshNeeded(task, now) {
		t.Fatal("upstream no longer keeps the file")
	}
}
