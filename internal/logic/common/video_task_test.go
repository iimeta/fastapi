//go:build integration

// 数据库连接在包初始化时建立, 运行前需要准备 MongoDB 和 Redis, 并用环境变量指定配置文件目录:
// GF_GCFG_PATH=/path/to/config go test -tags integration ./internal/logic/...

package common

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/gogf/gf/v2/encoding/gjson"
	sconsts "github.com/iimeta/fastapi-sdk/v2/consts"
	serrors "github.com/iimeta/fastapi-sdk/v2/errors"
	"github.com/iimeta/fastapi/v2/internal/config"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/internal/model"
	mcommon "github.com/iimeta/fastapi/v2/internal/model/common"
	"github.com/iimeta/fastapi/v2/internal/model/entity"
)

func initTestConfig() {
	config.Cfg = &config.Config{SysConfig: &entity.SysConfig{
		Core:              &mcommon.Core{ErrorPrefix: "fastapi"},
		Base:              &mcommon.Base{},
		NotShieldError:    &mcommon.NotShieldError{},
		AutoRetryError:    &mcommon.AutoRetryError{Open: true},
		AutoDisabledError: &mcommon.AutoDisabledError{},
		NotRetryError:     &mcommon.NotRetryError{},
	}}
}

func TestReplaceVideoModel(t *testing.T) {

	mak := &MAK{
		RealModel:  &model.Model{Model: "public"},
		ModelAgent: &model.ModelAgent{IsEnableModelReplace: true, ReplaceModels: []string{"public"}, TargetModels: []string{"ep-1"}},
	}

	body, err := replaceVideoModel(mak, []byte(`{"model":"public","seed":9007199254740993,"unknown":{"a":[1.0,null]},"content":[]}`))
	if err != nil {
		t.Fatal(err)
	}

	fields := map[string]json.RawMessage{}
	if err = json.Unmarshal(body, &fields); err != nil {
		t.Fatal(err)
	}

	if string(fields["model"]) != `"ep-1"` || string(fields["seed"]) != "9007199254740993" || string(fields["unknown"]) != `{"a":[1.0,null]}` || len(fields) != 4 {
		t.Fatalf("body = %s", body)
	}
}

func TestSubmitUnknownNeverSwitchGroup(t *testing.T) {

	initTestConfig()

	err := serrors.NewUpstreamError(502, nil, nil, errors.New("bad gateway"))

	if !IsGroupSwitchError(err) {
		t.Fatal("precondition: plain upstream error should switch group")
	}

	if IsGroupSwitchError(&SubmitUnknownError{Err: err}) {
		t.Fatal("ambiguous submission must not switch group")
	}
}

func TestVideoNativeError(t *testing.T) {

	initTestConfig()

	tests := []struct {
		name     string
		provider string
		err      error
		status   int
		code     string
		codePath string
		contains string
		excludes string
	}{
		{
			name: "火山参数错误原样返回", provider: sconsts.PROVIDER_VOLC_ENGINE,
			err:    serrors.NewUpstreamError(400, nil, []byte(`{"error":{"code":"InvalidParameter.UnsupportedParameter","message":"frames is not supported Request id: up-1","param":"frames","type":"BadRequest"}}`), errors.New("x")),
			status: 400, code: "InvalidParameter.UnsupportedParameter", codePath: "error.code", contains: "frames is not supported", excludes: "up-1",
		},
		{
			name: "火山渠道欠费不外露账号信息", provider: sconsts.PROVIDER_VOLC_ENGINE,
			err:    serrors.NewUpstreamError(403, nil, []byte(`{"error":{"code":"AccountOverdueError","message":"account 210000 overdue","type":"Forbidden"}}`), errors.New("x")),
			status: 403, code: "AccountOverdueError", codePath: "error.code", excludes: "210000",
		},
		{
			name: "火山任务不存在", provider: sconsts.PROVIDER_VOLC_ENGINE,
			err: NewVideoTaskNotFound("video_1"), status: 404, code: "NotFound.TaskId", codePath: "error.code", contains: "video_1",
		},
		{
			name: "百炼限流", provider: sconsts.PROVIDER_BAILIAN,
			err:    serrors.NewUpstreamError(429, nil, []byte(`{"code":"Throttling.RateQuota","message":"Requests rate limit exceeded","request_id":"up-1"}`), serrors.ERR_RATE_LIMIT_EXCEEDED),
			status: 429, code: "Throttling.RateQuota", codePath: "code", contains: "rate limit", excludes: "up-1",
		},
		{
			name: "百炼网关密钥错误", provider: sconsts.PROVIDER_BAILIAN,
			err: errors.ERR_INVALID_API_KEY, status: 401, code: "InvalidApiKey", codePath: "code",
		},
		{
			name: "提交结果不明要告诉客户端", provider: sconsts.PROVIDER_BAILIAN,
			err: &SubmitUnknownError{Err: errors.New("dial 10.0.0.1 timeout")}, status: 500, code: "InternalError", codePath: "code", contains: "may or may not have been created", excludes: "10.0.0.1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			var native *VideoNative
			for _, n := range videoNatives {
				if n.Provider == tt.provider {
					native = n
				}
			}

			e := native.convError(context.Background(), tt.err)
			body := gjson.MustEncodeString(native.Body(context.Background(), e))

			if e.Status != tt.status || gjson.New(body).Get(tt.codePath).String() != tt.code {
				t.Fatalf("status: %d, body: %s", e.Status, body)
			}

			if !strings.Contains(body, tt.contains) || (tt.excludes != "" && strings.Contains(body, tt.excludes)) {
				t.Fatalf("body: %s", body)
			}
		})
	}
}

func TestGetVideoNative(t *testing.T) {
	for path, want := range map[string]string{
		"/api/v3/contents/generations/tasks":                     sconsts.PROVIDER_VOLC_ENGINE,
		"/api/v3/contents/generations/tasks/video_1":             sconsts.PROVIDER_VOLC_ENGINE,
		"/api/v1/services/aigc/video-generation/video-synthesis": sconsts.PROVIDER_BAILIAN,
		"/api/v1/tasks/video_1/cancel":                           sconsts.PROVIDER_BAILIAN,
		"/api/v3/images/generations":                             "",
		"/api/v1/services/aigc/multimodal-generation/generation": "",
		"/v1/videos": "",
	} {
		got := ""
		if native := getVideoNative(path); native != nil {
			got = native.Provider
		}
		if got != want {
			t.Errorf("%s => %q, want %q", path, got, want)
		}
	}
}

func TestTrimInlineMedia(t *testing.T) {

	data := trimInlineMedia(map[string]any{"content": []any{map[string]any{"url": "data:image/png;base64," + strings.Repeat("A", http.DefaultMaxHeaderBytes)}}, "model": "m"})

	if len(gjson.MustEncode(data)) > 200 || !strings.Contains(gjson.MustEncodeString(data), `"model":"m"`) {
		t.Fatalf("data = %s", gjson.MustEncodeString(data))
	}
}

func TestHideUpstreamCost(t *testing.T) {

	initTestConfig()

	data := []byte(`{"id":1234567890123456789,"billing":[{"amount":"1"}],"usage":{"tokens":1,"cost_in_usd_ticks":5},"data":[{"final_unit_deduction":"2","ok":1.0}]}`)

	if got := string(HideUpstreamCost(data)); got != `{"data":[{"ok":1.0}],"id":1234567890123456789,"usage":{"tokens":1}}` {
		t.Fatalf("got %s", got)
	}

	config.Cfg.VideoTask = &mcommon.VideoTask{IsShowUpstreamCost: true}

	if got := string(HideUpstreamCost(data)); got != string(data) {
		t.Fatalf("got %s", got)
	}
}
