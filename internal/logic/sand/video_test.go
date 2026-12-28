//go:build integration

package sand

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/gogf/gf/v2/encoding/gjson"
	smodel "github.com/iimeta/fastapi-sdk/v2/model"
	ssand "github.com/iimeta/fastapi-sdk/v2/sand"
	"github.com/iimeta/fastapi/v2/internal/config"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	mcommon "github.com/iimeta/fastapi/v2/internal/model/common"
	"github.com/iimeta/fastapi/v2/internal/model/entity"
	"github.com/iimeta/fastapi/v2/utility/util"
)

func init() {
	config.Cfg = &config.Config{SysConfig: &entity.SysConfig{
		Core:           &mcommon.Core{ErrorPrefix: "fastapi"},
		Base:           &mcommon.Base{},
		VideoTask:      &mcommon.VideoTask{},
		NotShieldError: &mcommon.NotShieldError{},
	}}
}

func TestRequestModel(t *testing.T) {

	for _, item := range []struct {
		path, contentType, body, model, code string
		status                               int
	}{
		{ssand.NATIVE_PATH, "application/json", `{"model":"magi-2"}`, "magi-2", "", 0},
		{ssand.NATIVE_PATH, "application/json", `{"model":1}`, "", "invalid_parameter", 400},
		{ssand.NATIVE_PATH, "application/json", `{`, "", "invalid_request", 400},
		{ssand.NATIVE_PATH, "multipart/form-data; boundary=a", `--a`, "", "invalid_request", 415},
		{ssand.ARK_PATH, "", `{}`, "", "MissingParameter", 400},
		{ssand.ARK_PATH, "", `{"model":1}`, "", "InvalidParameter", 400},
		{ssand.ARK_PATH, "", `null`, "", "InvalidParameter", 400},
	} {

		modelName, err := requestModel(item.path, item.contentType, []byte(item.body))

		native := &common.VideoNativeError{}
		if err != nil && !errors.As(err, &native) {
			t.Fatal(err)
		}

		if modelName != item.model || native.Code != item.code || native.Status != item.status {
			t.Errorf("%s: got %s %+v", item.body, modelName, native)
		}
	}
}

func TestNewTaskId(t *testing.T) {
	for i := 0; i < 1000; i++ {
		if id := newTaskId(); !regexp.MustCompile(`^[1-9]\d{17}$`).MatchString(id) {
			t.Fatal(id)
		}
	}
}

func TestBillingParams(t *testing.T) {

	for _, item := range []struct {
		path, body, mode, audio, resolution, size string
		seconds                                   int
	}{
		{ssand.NATIVE_PATH, `{"parts":[{"type":"text","text":"a"}],"duration":5,"aspectRatio":"16:9","resolution":null}`, "no_video_input", "on", "1080p", "1920x1080", 5},
		{ssand.NATIVE_PATH, `{"parts":[{"type":"reference_video","video":{"assetId":"1"}},{"type":"text","text":"a"}],"duration":-1,"aspectRatio":"adaptive","generateAudio":false}`, "has_video_input", "off", "1080p", "1920x1080", 0},
		{ssand.ARK_PATH, `{"content":[{"type":"text","text":"a --rt 16:9 --dur 6"}]}`, "no_video_input", "on", "1080p", "1920x1080", 6},
		{ssand.ARK_PATH, `{"content":[{"type":"text","text":"a --dur 6"},{"type":"video_url"}],"duration":8,"generate_audio":false}`, "has_video_input", "off", "1080p", "1920x1080", 8},
		{ssand.ARK_PATH, `{"content":"bad","duration":"x"}`, "no_video_input", "on", "1080p", "1920x1080", 0},
	} {
		after := billingParams(item.path, util.ConvToMap([]byte(item.body)))
		if after.VideoMode != item.mode || after.VideoAudio != item.audio || after.Resolution != item.resolution || after.Size != item.size || after.Seconds != item.seconds {
			t.Errorf("%s: got %s %s %s %s %d", item.body, after.VideoMode, after.VideoAudio, after.Resolution, after.Size, after.Seconds)
		}
	}
}

func TestNativeRes(t *testing.T) {

	ctx := context.Background()

	task := &entity.TaskVideo{
		VideoId: "111111111111111111", JobId: "987", Status: "completed", VideoUrl: "https://up/v2.mp4", ExpiresAt: 1793588400,
		ResponseData: util.ConvToMap([]byte(`{"id":"987","status":"succeeded","output":{"videoUrl":"https://up/v1.mp4","urlExpiresAt":"2026-11-02T02:00:00.000Z","duration":5,"aspectRatio":"16:9","seed":4294967295,"width":null,"mediaDuration":5.04},"error":null,"createdAt":"2026-11-02T01:55:00.000Z","safetyIdentifier":null}`)),
	}

	want := `{"createdAt":"2026-11-02T01:55:00.000Z","error":null,"id":"111111111111111111","output":{"aspectRatio":"16:9","duration":5,"mediaDuration":5.04,"seed":4294967295,"urlExpiresAt":"2026-11-02T03:00:00.000Z","videoUrl":"https://up/v2.mp4","width":null},"safetyIdentifier":null,"status":"succeeded"}`
	if got := gjson.MustEncodeString(convTaskVideoToNativeRes(ctx, task)); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}

	// 上游审核下架后链接为 null
	task.VideoUrl = ""
	if j := gjson.New(convTaskVideoToNativeRes(ctx, task)); !j.Get("output.videoUrl").IsNil() || !j.Get("output.urlExpiresAt").IsNil() || j.Get("status").String() != "succeeded" {
		t.Errorf("got %s", j.String())
	}

	for status, want := range map[string]string{"queued": "queued", "in_progress": "processing", "failed": "failed", "cancelled": "canceled"} {

		res := convTaskVideoToNativeRes(ctx, &entity.TaskVideo{VideoId: "1", JobId: "987", Status: status, CreatedAt: 1793584500123,
			RequestData: map[string]any{"safetyIdentifier": "u1"}})

		if len(res) != 6 || res["status"] != want || res["output"] != nil || res["safetyIdentifier"] != "u1" || res["createdAt"] != "2026-11-02T01:55:00.123Z" || (res["error"] != nil) != (status == "failed") {
			t.Errorf("%s: %v", status, res)
		}
	}

	res := convTaskVideoToNativeRes(ctx, &entity.TaskVideo{VideoId: "111", JobId: "987", Status: "failed", Error: &smodel.VideoError{Code: "x", Message: "x"},
		ResponseData: util.ConvToMap([]byte(`{"id":"987","status":"failed","output":null,"error":{"code":"content_policy","message":"generation 987 rejected"},"createdAt":"2026-11-02T01:55:00.000Z","safetyIdentifier":null}`))})
	if j := gjson.New(res); j.Get("error.code").String() != "content_policy" || j.Get("error.message").String() != "generation 111 rejected" {
		t.Errorf("got %s", j.String())
	}
}

// 网关自身判定的失败带有上游任务号和响应原文, 不能当成上游返回的失败原因
func TestInternalErrorShielded(t *testing.T) {

	message := `error, status code: 404, response: {"message":"task 987 not found"}`

	task := &entity.TaskVideo{VideoId: "111", JobId: "987", Status: "failed", CreatedAt: 1793584500123,
		Error:        &smodel.VideoError{Code: "upstream_not_found", Message: message},
		ResponseData: map[string]any{"status": "failed", "error": map[string]any{"code": "upstream_not_found", "message": message}},
	}

	for _, conv := range []func(context.Context, *entity.TaskVideo) map[string]any{convTaskVideoToNativeRes, convTaskVideoToArkRes} {
		j := gjson.New(conv(context.Background(), task))
		if got := j.Get("error.message").String(); strings.Contains(got, "987") || strings.Contains(got, "404") || !strings.Contains(got, "Unknown Error.") {
			t.Errorf("got %s", j.String())
		}
	}
}

func TestArkRes(t *testing.T) {

	ctx := context.Background()

	got := gjson.MustEncodeString(convTaskVideoToArkRes(ctx, &entity.TaskVideo{
		VideoId: "111", JobId: "987", Model: "public", Status: "completed", VideoUrl: "https://up/v2.mp4",
		ResponseData: util.ConvToMap([]byte(`{"id":"987","model":"magi-2","status":"succeeded","created_at":1794614400,"updated_at":1794614460,"service_tier":"default","draft":false,"content":{"video_url":"https://up/v1.mp4"}}`)),
	}))

	// 上游没有返回的 duration 等字段不能补
	want := `{"content":{"video_url":"https://up/v2.mp4"},"created_at":1794614400,"draft":false,"id":"111","model":"public","service_tier":"default","status":"succeeded","updated_at":1794614460}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}

	for status, want := range map[string]string{"queued": "queued", "in_progress": "running", "cancelled": "cancelled", "expired": "expired"} {
		if res := convTaskVideoToArkRes(ctx, &entity.TaskVideo{VideoId: "1", Status: status}); res["status"] != want || res["content"] != nil {
			t.Errorf("%s: %v", status, res)
		}
	}
}

func TestReplaceAssets(t *testing.T) {

	const id = "2137000000000000001"

	find := func(assetId string) (string, error) {
		if assetId == id {
			return "987", nil
		}
		return "", newAssetNotFound(ssand.NATIVE_PATH, assetId)
	}

	for body, want := range map[string]string{
		`{"model":"m",  "seed":1.0,"parts":[{"type":"reference_image","image":{"assetId":"` + id + `"}}]}`: `{"model":"m",  "seed":1.0,"parts":[{"type":"reference_image","image":{"assetId":"987"}}]}`,
		`{"content":[{"image_url":{"url":"asset://` + id + `"}},{"text":"asset://1"}]}`:                    `{"content":[{"image_url":{"url":"asset://987"}},{"text":"asset://1"}]}`,
		`{"parts":[{"image":{"url":"https://a/asset://1"}}]}`:                                              `{"parts":[{"image":{"url":"https://a/asset://1"}}]}`,
	} {
		if got, _, err := replaceAssets(ssand.NATIVE_PATH, []byte(body), find); err != nil || string(got) != want {
			t.Errorf("%s: got %s, err: %v", body, got, err)
		}
	}

	// 别人的素材号以及各种变形写法都不能到达上游
	for body, status := range map[string]int{
		`{"parts":[{"image":{"assetId":"987"}}]}`:                        404,
		`{"parts":[{"image":{"url":"asset://987"}}]}`:                    404,
		`{"parts":[{"image":{"\u0061ssetID":"987"}}]}`:                   404,
		`{"parts":[{"image":{"assetId":"` + id + `","assetId":"987"}}]}`: 404,
		`{"parts":[{"image":{"assetId":987}}]}`:                          400,
		`{"parts":[{"image":{"assetId":" 987"}}]}`:                       400,
		`{"parts":[{"image":{"url":" ASSET://987"}}]}`:                   400,
		`{"parts":[{"image":{"url":"asset:987"}}]}`:                      400,
		`{"parts":[{"image":{"url":"asset://987?a=1"}}]}`:                400,
	} {
		native := &common.VideoNativeError{}
		if _, _, err := replaceAssets(ssand.NATIVE_PATH, []byte(body), find); !errors.As(err, &native) || native.Status != status {
			t.Errorf("%s: err = %v", body, err)
		}
	}
}
