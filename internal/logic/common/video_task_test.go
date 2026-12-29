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
	"github.com/gogf/gf/v2/errors/gcode"
	"github.com/gogf/gf/v2/errors/gerror"
	sconsts "github.com/iimeta/fastapi-sdk/v2/consts"
	serrors "github.com/iimeta/fastapi-sdk/v2/errors"
	smodel "github.com/iimeta/fastapi-sdk/v2/model"
	"github.com/iimeta/fastapi/v2/internal/config"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/internal/model"
	mcommon "github.com/iimeta/fastapi/v2/internal/model/common"
	"github.com/iimeta/fastapi/v2/internal/model/entity"
	"go.mongodb.org/mongo-driver/v2/bson"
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

func TestResolveVideoModel(t *testing.T) {

	mak := &MAK{
		RealModel:  &model.Model{Model: "public"},
		ModelAgent: &model.ModelAgent{IsEnableModelReplace: true, ReplaceModels: []string{"public"}, TargetModels: []string{"ep-1"}},
	}

	if got := resolveVideoModel(mak, "public"); got != "ep-1" {
		t.Fatalf("replaced model = %s", got)
	}

	// 模型名带通配符时使用客户端请求的模型
	mak = &MAK{RealModel: &model.Model{Model: "kling-*"}, ModelAgent: &model.ModelAgent{}}
	if got := resolveVideoModel(mak, "kling-4.0"); got != "kling-4.0" {
		t.Fatalf("wildcard model = %s", got)
	}
}

// 除模型名外逐字节保留: 重复字段、字段顺序和数字写法都由上游判断
func TestReplaceVideoModelKeepsBytes(t *testing.T) {

	mak := &MAK{RealModel: &model.Model{Model: "up"}, ModelAgent: &model.ModelAgent{}}

	for body, want := range map[string]string{
		`{ "seed": 1, "model" : "m", "seed":2, "n":1.0, "parts":[{"model":"keep"}, "model"] }`: `{ "seed": 1, "model" : "up", "seed":2, "n":1.0, "parts":[{"model":"keep"}, "model"] }`,
		`{"model":"\u006d\"","model":"m"}`: `{"model":"up","model":"up"}`,
	} {
		if got, err := replaceVideoModel(mak, []byte(body)); err != nil || string(got) != want {
			t.Errorf("got %s, err: %v", got, err)
		}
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
			name: "请求体不是合法 JSON 是请求错误, 不是服务故障", provider: sconsts.PROVIDER_VOLC_ENGINE,
			err: gerror.WrapCode(gcode.CodeInvalidParameter, errors.New("unexpected end"), "Parse JSON body failed"), status: 400, code: "InvalidParameter", codePath: "error.code",
		},
		{
			name: "可灵参数错误原样返回, 错误码为整数", provider: sconsts.PROVIDER_KLING,
			err:    &serrors.UpstreamError{HttpStatusCode: 400, Body: []byte(`{"code":1201,"message":"duration is invalid","request_id":"up-1"}`), Err: errors.New("x")},
			status: 400, code: "1201", codePath: "code", contains: `"code":1201`, excludes: "up-1",
		},
		{
			name: "可灵内容安全策略", provider: sconsts.PROVIDER_KLING,
			err:    &serrors.UpstreamError{HttpStatusCode: 400, Body: []byte(`{"code":1301,"message":"Trigger the content security policy"}`), Err: errors.New("x")},
			status: 400, code: "1301", codePath: "code", contains: "content security",
		},
		{
			name: "可灵渠道欠费不是用户欠费", provider: sconsts.PROVIDER_KLING,
			err:    &serrors.UpstreamError{HttpStatusCode: 429, Body: []byte(`{"code":1101,"message":"Account in arrears"}`), Err: errors.New("x"), IsAccountError: true},
			status: 503, code: "5001", codePath: "code", excludes: "arrears",
		},
		{name: "可灵没有传密钥", provider: sconsts.PROVIDER_KLING, err: errors.ERR_NOT_API_KEY, status: 401, code: "1001", codePath: "code"},
		{name: "可灵密钥错误", provider: sconsts.PROVIDER_KLING, err: errors.ERR_INVALID_API_KEY, status: 401, code: "1002", codePath: "code"},
		{name: "可灵用户额度不足", provider: sconsts.PROVIDER_KLING, err: errors.ERR_INSUFFICIENT_QUOTA, status: 429, code: "1101", codePath: "code"},
		{name: "可灵路径不支持", provider: sconsts.PROVIDER_KLING, err: errors.ERR_NOT_FOUND, status: 404, code: "1202", codePath: "code"},
		{name: "可灵渠道厂商不符", provider: sconsts.PROVIDER_KLING, err: errors.ERR_UNSUPPORTED_ENDPOINT, status: 404, code: "1203", codePath: "code"},
		{name: "可灵任务不存在", provider: sconsts.PROVIDER_KLING, err: NewVideoTaskNotFound("video_1"), status: 404, code: "1203", codePath: "code"},
		{
			name: "提交结果不明要告诉客户端", provider: sconsts.PROVIDER_BAILIAN,
			err: &SubmitUnknownError{Err: errors.New("dial 10.0.0.1 timeout")}, status: 500, code: "InternalError", codePath: "code", contains: "may or may not have been created", excludes: "10.0.0.1",
		},
		{
			name: "xAI 参数错误原样返回", provider: sconsts.PROVIDER_X,
			err:    serrors.NewUpstreamError(400, nil, []byte(`{"code":"invalid-argument","error":"duration must be between 1 and 15"}`), errors.New("x")),
			status: 400, code: "invalid-argument", codePath: "code", contains: `"error":"duration must`,
		},
		{
			name: "xAI 任务失败对象", provider: sconsts.PROVIDER_X,
			err:    serrors.NewUpstreamError(400, nil, []byte(`{"status":"failed","error":{"code":"imagine:video:input-moderated","message":"moderated"},"usage":{"cost_in_usd_ticks":500000000}}`), errors.New("x")),
			status: 400, code: "imagine:video:input-moderated", codePath: "code", contains: "moderated", excludes: "ticks",
		},
		{
			name: "MiniMax 余额不足不外露账号信息", provider: sconsts.PROVIDER_MINIMAX,
			err:    serrors.NewUpstreamError(402, nil, []byte(`{"type":"error","error":{"type":"insufficient_balance_error","message":"group 210000 has no balance","http_code":"402"},"request_id":"up-1"}`), errors.New("x")),
			status: 402, code: "insufficient_balance_error", codePath: "error.type", excludes: "210000",
		},
		{
			name: "MiniMax 参数错误", provider: sconsts.PROVIDER_MINIMAX,
			err:    serrors.NewUpstreamError(422, nil, []byte(`{"type":"error","error":{"type":"unprocessable_entity_error","message":"sensitive input","http_code":"422"},"request_id":"up-1"}`), errors.New("x")),
			status: 422, code: "unprocessable_entity_error", codePath: "error.type", contains: `"http_code":"422"`, excludes: "up-1",
		},
		{
			name: "MiniMax 任务不存在", provider: sconsts.PROVIDER_MINIMAX,
			err: NewVideoTaskNotFound("video_1"), status: 400, code: "bad_request_error", codePath: "error.type", contains: "video_1",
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
		"/v1/videos/generations":                                 sconsts.PROVIDER_X,
		"/v2/video_generation":                                   sconsts.PROVIDER_MINIMAX,
		"/v2/query/video_generation/video_1":                     sconsts.PROVIDER_MINIMAX,
		"/v1/videos":                                             "",
		"/v1/videos/video_1":                                     "",
		"/kling/tasks":                                           sconsts.PROVIDER_KLING,
		"/kling/text-to-video/kling-4.0":                         sconsts.PROVIDER_KLING,
		"/kling/v1/videos/text2video":                            sconsts.PROVIDER_KLING,
		"/klingon/v1/files":                                      "",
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

// 部分厂商的 Base64 不带 data: 前缀, 超过单文档大小上限会导致落库失败、已提交的任务丢失
func TestTrimInlineMediaWithoutPrefix(t *testing.T) {

	prompt := strings.Repeat("字", 4000)

	data := trimInlineMedia(map[string]any{"contents": []any{map[string]any{"url": strings.Repeat("A", 20<<20)}}, "prompt": prompt})

	if len(gjson.MustEncode(data)) > 20000 || data.(map[string]any)["prompt"] != prompt {
		t.Fatalf("size = %d", len(gjson.MustEncode(data)))
	}
}

// 渠道欠费时不能让客户端误以为是自己欠费
func TestUpstreamAccountError(t *testing.T) {

	initTestConfig()

	native := &VideoNative{
		AccountError: &VideoNativeError{Status: 503, Code: "unavailable", Message: "unavailable"},
		Parse: func(body []byte) *VideoNativeError {
			return &VideoNativeError{Code: "1101", Message: string(body)}
		},
	}

	upstream := &serrors.UpstreamError{HttpStatusCode: 429, Body: []byte("arrears"), Err: errors.New("arrears"), IsAccountError: true}

	if e := native.convError(context.Background(), upstream); e.Status != 503 || e.Code != "unavailable" || e.Message != "unavailable" {
		t.Fatalf("e = %+v", e)
	}

	if upstream.IsAccountError = false; native.convError(context.Background(), upstream).Status != 429 {
		t.Fatal("other errors must keep the upstream status")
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

func TestSplitVideoCallback(t *testing.T) {

	plain := `{ "model":"m", "unknown": 1.0 }`
	if body, callbackUrl, err := SplitVideoCallback([]byte(plain)); err != nil || callbackUrl != "" || string(body) != plain {
		t.Fatalf("body: %s, err: %v", body, err)
	}

	body, callbackUrl, err := SplitVideoCallback([]byte(`{"callback_url":"https://a.com/cb","seed":9007199254740993}`))
	if err != nil || callbackUrl != "https://a.com/cb" || string(body) != `{"seed":9007199254740993}` {
		t.Fatalf("body: %s, callback: %s, err: %v", body, callbackUrl, err)
	}

	for _, invalid := range []string{`[]`, `{"callback_url":1}`} {
		if _, _, err = SplitVideoCallback([]byte(invalid)); err == nil {
			t.Errorf("%s must be rejected", invalid)
		}
	}

	if !IsHttpUrl("https://a.com/cb") || IsHttpUrl("ftp://a.com") || IsHttpUrl("a.com") {
		t.Error("IsHttpUrl")
	}
}

func TestXAIVideoResponse(t *testing.T) {

	initTestConfig()
	config.Cfg.VideoTask = &mcommon.VideoTask{}

	tests := []struct {
		name string
		task entity.TaskVideo
		want string
	}{
		{
			name: "刚创建", task: entity.TaskVideo{Status: "queued", ResponseData: map[string]any{"request_id": "up-1"}},
			want: `{"model":"public","progress":0,"request_id":"video_1","status":"pending"}`,
		},
		{
			name: "完成时保留官方字段并隐藏成本",
			task: entity.TaskVideo{Status: "completed", VideoUrl: "https://cdn/v.mp4", ResponseData: map[string]any{
				"status": "done", "model": "ep-1", "progress": 100, "usage": map[string]any{"cost_in_usd_ticks": 5},
				"video": bson.D{{Key: "url", Value: "https://up/v.mp4"}, {Key: "duration", Value: 6}, {Key: "respect_moderation", Value: true}},
			}},
			want: `{"model":"public","progress":100,"request_id":"video_1","status":"done","usage":{},"video":{"duration":6,"respect_moderation":true,"url":"https://cdn/v.mp4"}}`,
		},
		{
			name: "失败原因原样返回",
			task: entity.TaskVideo{Status: "failed", Error: &smodel.VideoError{Code: "invalid_argument", Message: "bad image"}, ResponseData: map[string]any{"status": "failed", "error": bson.D{{Key: "code", Value: "invalid_argument"}}}},
			want: `{"error":{"code":"invalid_argument","message":"bad image"},"model":"public","request_id":"video_1","status":"failed"}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.task.VideoId, tt.task.Model = "video_1", "public"
			got, _ := json.Marshal(XAIVideoResponse(context.Background(), &tt.task))
			if string(got) != tt.want {
				t.Fatalf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}
