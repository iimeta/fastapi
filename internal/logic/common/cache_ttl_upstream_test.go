//go:build integration

// 运行方式见 billing_audio_test.go

package common_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/util/guid"
	"github.com/iimeta/fastapi/v2/internal/config"
	"github.com/iimeta/fastapi/v2/internal/consts"
	"github.com/iimeta/fastapi/v2/internal/controller/chat"
	"github.com/iimeta/fastapi/v2/internal/controller/general"
	"github.com/iimeta/fastapi/v2/internal/controller/openai"
	_ "github.com/iimeta/fastapi/v2/internal/logic/chat"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	_ "github.com/iimeta/fastapi/v2/internal/logic/general"
	_ "github.com/iimeta/fastapi/v2/internal/logic/openai"
	_ "github.com/iimeta/fastapi/v2/internal/logic/session"
	"github.com/iimeta/fastapi/v2/internal/model"
	mcommon "github.com/iimeta/fastapi/v2/internal/model/common"
	"github.com/iimeta/fastapi/v2/internal/model/entity"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/redis"
)

// 只替换读写数据库的服务, 请求转换、提交上游和扣费走真实代码
type (
	fakeUser struct{ service.IUser }
	fakeApp  struct{ service.IApp }
	fakeKey  struct{ service.IAppKey }
	fakePool struct{ service.IKey }

	fakeGroup struct {
		service.IGroup
		charged chan int
	}

	fakeAgent struct {
		service.IModelAgent
		baseUrl string
	}

	fakeProvider struct{ service.IProvider }

	fakeLog struct {
		service.ILog
		logs chan model.LogText
	}
)

func (fakeUser) GetCache(context.Context, int) (*model.User, error) {
	return &model.User{Groups: []string{"group"}}, nil
}
func (fakeUser) SaveCacheQuota(context.Context, int, int) error   { return nil }
func (fakeUser) SpendQuota(context.Context, int, int, int) error  { return nil }
func (fakeApp) GetCache(context.Context, int) (*model.App, error) { return new(model.App), nil }
func (fakeApp) UsedQuota(context.Context, int, int) error         { return nil }
func (fakeKey) GetCache(context.Context, string) (*model.AppKey, error) {
	return new(model.AppKey), nil
}
func (fakeKey) UsedQuota(context.Context, string, int) error          { return nil }
func (fakePool) UsedQuota(context.Context, string, int) error         { return nil }
func (f fakeLog) Text(_ context.Context, log model.LogText, _ ...int) { f.logs <- log }
func (f fakeGroup) UsedQuota(_ context.Context, _ string, quota int) error {
	f.charged <- quota
	return nil
}
func (fakeProvider) GetCache(_ context.Context, id string) (*model.Provider, error) {
	return &model.Provider{Code: id}, nil
}

// 倍率取整数方便核对: 输入 10, 输出 50, 读取 1, 30 分钟写入 13, 12 小时写入 25
func (fakeGroup) PickGroupAndModel(context.Context, *model.AppKey, string, ...string) (*model.Model, *model.Group, error) {
	return &model.Model{Model: "gpt-6.2-sol", Type: 1, Pricing: mcommon.Pricing{
		BillingItems: []string{"text", "text_cache"},
		Text:         []*mcommon.TextPricing{{InputRatio: 10, OutputRatio: 50}},
		TextCache:    []*mcommon.CachePricing{{ReadRatio: 1, Write30MRatio: 13, Write12HRatio: 25}},
	}}, &model.Group{Id: "group"}, nil
}

func (f fakeAgent) Pick(context.Context, *model.Model) (int, *model.ModelAgent, error) {
	return 1, &model.ModelAgent{Id: "agent", ProviderId: "OpenAI", BaseUrl: f.baseUrl + "/v1"}, nil
}

func (fakeAgent) PickKey(context.Context, *model.ModelAgent) (int, *model.Key, error) {
	return 1, &model.Key{Key: "key"}, nil
}

// 官方 Chat 只支持 30 分钟, 12 小时只有 Responses 支持: 发往 Chat 上游时去掉 12h 并按 30 分钟计费, 发往 Responses 上游时保持不变
func TestCacheTTLUpstream(t *testing.T) {

	type upstreamReq struct {
		path string
		body map[string]any
	}

	var (
		reqs    = make(chan upstreamReq, 1)
		logs    = make(chan model.LogText, 1)
		charged = make(chan int, 1)
	)

	// 假上游只返回写入总数, 不返回分档明细: 输入 12000, 读取 4000, 写入 7000, 输出 100
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		req := upstreamReq{path: r.URL.Path}
		_ = json.NewDecoder(r.Body).Decode(&req.body)
		reqs <- req

		usage := `"usage":{"prompt_tokens":12000,"completion_tokens":100,"total_tokens":12100,"prompt_tokens_details":{"cached_tokens":4000,"cache_write_tokens":7000}}`
		body := `{"id":"1","object":"chat.completion","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"ok"}}],` + usage + `}`
		stream := []string{`{"id":"1","model":"m","choices":[{"index":0,"delta":{"content":"ok"}}]}`, `{"id":"1","model":"m","choices":[],` + usage + `}`, `[DONE]`}

		if strings.HasSuffix(r.URL.Path, "/responses") {
			body = `{"id":"1","object":"response","model":"m","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":12000,"output_tokens":100,"total_tokens":12100,"input_tokens_details":{"cached_tokens":4000,"cache_write_tokens":7000}}}`
			stream = []string{`{"type":"response.completed","response":` + body + `}`}
		}

		if req.body["stream"] != true {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, body)
			return
		}

		w.Header().Set("Content-Type", "text/event-stream")
		for _, data := range stream {
			_, _ = fmt.Fprintf(w, "data: %s\n\n", data)
		}
	}))
	t.Cleanup(upstream.Close)

	service.RegisterUser(fakeUser{})
	service.RegisterApp(fakeApp{})
	service.RegisterAppKey(fakeKey{})
	service.RegisterKey(fakePool{})
	service.RegisterGroup(fakeGroup{charged: charged})
	service.RegisterModelAgent(fakeAgent{baseUrl: upstream.URL})
	service.RegisterProvider(fakeProvider{})
	service.RegisterLog(fakeLog{logs: logs})

	config.Cfg.SysConfig = &entity.SysConfig{
		Core:       new(mcommon.Core),
		Http:       new(mcommon.Http),
		Base:       &mcommon.Base{ShortTimeout: 10, LongTimeout: 10},
		Quota:      new(mcommon.Quota),
		Log:        new(mcommon.Log),
		GeneralApi: &mcommon.GeneralApi{Open: true},
	}

	server := g.Server(guid.S())
	server.SetAddr("127.0.0.1:0")
	server.SetDumpRouterMap(false)
	server.Group("/v1", func(v1 *ghttp.RouterGroup) {
		v1.Middleware(func(r *ghttp.Request) {
			for key, value := range map[any]any{
				consts.USER_ID_KEY: 0, consts.APP_ID_KEY: 0, consts.SECRET_KEY: "",
				consts.APP_IS_LIMIT_QUOTA_KEY: false, consts.KEY_IS_LIMIT_QUOTA_KEY: false,
			} {
				r.SetCtxVar(key, value)
			}
			r.Middleware.Next()
		})
		v1.Bind(openai.NewV1(), general.NewV1())
		v1.Group("/chat", func(group *ghttp.RouterGroup) { group.Bind(chat.NewV1()) })
	})
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = server.Shutdown()
		_, _ = redis.Del(context.Background(), fmt.Sprintf(consts.API_USER_USAGE_KEY, 0))
	})

	const (
		base       = 1000*10 + 100*50 + 4000*1 // 普通输入 + 输出 + 读取
		charge30M  = base + 7000*13
		charge12H  = base + 7000*25
		chatPath   = "/v1/chat/completions"
		otherPath  = "/v1/other/chat/completions" // 没有单独的接口, 由通用API转发
		respPath   = "/v1/responses"
		text       = `"content":[{"type":"text","text":"hi"}]`
		breakpoint = `"content":[{"type":"text","text":"hi","prompt_cache_breakpoint":%s}]`
	)

	for _, c := range []struct {
		name, path, upstreamPath string
		extra                    string // 请求里的其他参数
		options, wantOptions     string // 请求级选项, 空表示没有
		mark, wantMark           string // 断点, 空表示没有
		want                     int
	}{
		{"Chat 12h", chatPath, chatPath, "", `{"mode":"explicit","ttl":"12h"}`, `{"mode":"explicit"}`, "", "", charge30M},
		{"Chat 只有12h", chatPath, chatPath, "", `{"ttl":"12h"}`, "", "", "", charge30M},
		{"Chat 断点12h", chatPath, chatPath, "", `{"ttl":"12h"}`, "", `{"mode":"explicit","ttl":"12h"}`, `{"mode":"explicit"}`, charge30M},
		{"Chat 30m", chatPath, chatPath, "", `{"mode":"explicit","ttl":"30m"}`, `{"mode":"explicit","ttl":"30m"}`, `{"mode":"explicit","ttl":"30m"}`, `{"mode":"explicit","ttl":"30m"}`, charge30M},
		{"Chat 没有选项", chatPath, chatPath, "", "", "", "", "", charge30M},

		{"通用API 12h", otherPath, otherPath, "", `{"mode":"explicit","ttl":"12h"}`, `{"mode":"explicit"}`, `{"mode":"explicit","ttl":"12h"}`, `{"mode":"explicit"}`, charge30M},
		{"通用API 只有12h", otherPath, otherPath, "", `{"ttl":"12h"}`, "", "", "", charge30M},
		{"通用API 30m", otherPath, otherPath, "", `{"mode":"explicit","ttl":"30m"}`, `{"mode":"explicit","ttl":"30m"}`, "", "", charge30M},

		// 上游是 Responses, 12h 照常提交并按 12 小时计费
		{"Responses 12h", respPath, respPath, "", `{"mode":"explicit","ttl":"12h"}`, `{"mode":"explicit","ttl":"12h"}`, `{"mode":"explicit","ttl":"12h"}`, `{"mode":"explicit","ttl":"12h"}`, charge12H},
		{"Responses 30m", respPath, respPath, "", `{"ttl":"30m"}`, `{"ttl":"30m"}`, "", "", charge30M},
		{"Chat 转 Responses 12h", chatPath, respPath, `"is_to_responses":true,`, `{"mode":"explicit","ttl":"12h"}`, `{"mode":"explicit","ttl":"12h"}`, `{"mode":"explicit","ttl":"12h"}`, `{"mode":"explicit","ttl":"12h"}`, charge12H},
	} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stream=%v", c.name, stream), func(t *testing.T) {

				content := text
				if c.mark != "" {
					content = fmt.Sprintf(breakpoint, c.mark)
				}

				list := "messages"
				if c.path == respPath {
					list, content = "input", strings.Replace(content, `"text","text"`, `"input_text","text"`, 1)
				}

				body := fmt.Sprintf(`{"model":"gpt-6.2-sol","stream":%v,%s"%s":[{"role":"user",%s}]`, stream, c.extra, list, content)
				if c.options != "" {
					body += `,"prompt_cache_options":` + c.options
				}

				res, err := http.Post(fmt.Sprintf("http://127.0.0.1:%d%s", server.GetListenedPort(), c.path), "application/json", bytes.NewBufferString(body+"}"))
				if err != nil {
					t.Fatal(err)
				}
				data, _ := io.ReadAll(res.Body)
				_ = res.Body.Close()

				req := receive(t, reqs, string(data))
				log := receive(t, logs, string(data))

				if req.path != c.upstreamPath {
					t.Errorf("上游路径 = %s, 应为 %s", req.path, c.upstreamPath)
				}

				if got := toJson(req.body["prompt_cache_options"]); got != c.wantOptions {
					t.Errorf("提交上游的 prompt_cache_options = %s, 应为 %s", got, c.wantOptions)
				}

				if c.upstreamPath == respPath {
					list = "input"
				}
				part := req.body[list].([]any)[0].(map[string]any)["content"].([]any)[0].(map[string]any)
				if got := toJson(part["prompt_cache_breakpoint"]); got != c.wantMark {
					t.Errorf("提交上游的 prompt_cache_breakpoint = %s, 应为 %s", got, c.wantMark)
				}

				// 日志保持客户传的内容
				if c.path == chatPath && !strings.Contains(toJson(log.CompletionsReq.Messages), c.mark) {
					t.Errorf("日志里的断点应为 %s, 实际 %s", c.mark, toJson(log.CompletionsReq.Messages))
				}

				if got := receive(t, charged, string(data)); got != c.want || log.Spend.TotalSpendTokens != c.want {
					t.Errorf("扣费 = %d, 日志 = %d, 应为 %d", got, log.Spend.TotalSpendTokens, c.want)
				}
			})
		}
	}
}

// 通用API直接提交请求体: 除了 12h 其他内容都要保留, 没有 12h 或不是 Chat 格式时一个字节都不能变
func TestChatUpstreamBody(t *testing.T) {

	for body, want := range map[string]string{
		`{"seed":9007199254740993,"x":{"n":1.50},"prompt_cache_options":{"mode":"explicit","ttl":"12h"},"messages":[{"role":"user","y":1,"content":[{"prompt_cache_breakpoint":{"ttl":"12h"},"text":"12h"},{"text":"b","prompt_cache_breakpoint":{"mode":"explicit","ttl":"30m"}}]},{"content":"12h"},{"content":null}]}`: `{"messages":[{"content":[{"text":"12h"},{"prompt_cache_breakpoint":{"mode":"explicit","ttl":"30m"},"text":"b"}],"role":"user","y":1},{"content":"12h"},{"content":null}],"prompt_cache_options":{"mode":"explicit"},"seed":9007199254740993,"x":{"n":1.50}}`,

		`{ "prompt_cache_options": {"ttl":"30m"}, "messages": [] }`:                  "",
		`{ "prompt_cache_options": {"ttl":"30m"}, "messages": [{"content":"12h"}] }`: "",
		`{ "prompt_cache_options": {"ttl":"12h"}, "input": "hi" }`:                   "",
		`{ "prompt_cache_options": {"ttl":"12h"}, "messages": "x" }`:                 "",
		`["12h"]`: "",
		`{"12h"`:  "",
	} {
		if want == "" {
			want = body
		}
		if got := string(common.ChatUpstreamBody([]byte(body))); got != want {
			t.Errorf("\n请求体 %s\n得到   %s\n应为   %s", body, got, want)
		}
	}
}

func receive[T any](t *testing.T, ch <-chan T, response string) (v T) {

	t.Helper()

	select {
	case v = <-ch:
	case <-time.After(10 * time.Second):
		t.Fatalf("等待超时, 接口返回: %s", response)
	}

	return v
}

func toJson(v any) string {

	if v == nil {
		return ""
	}

	data, _ := json.Marshal(v)

	return string(data)
}
