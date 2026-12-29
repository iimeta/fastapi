//go:build integration

package volcengine_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gogf/gf/v2/encoding/gjson"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/util/grand"
	sconsts "github.com/iimeta/fastapi-sdk/v2/consts"
	"github.com/iimeta/fastapi/v2/internal/config"
	"github.com/iimeta/fastapi/v2/internal/dao"
	_ "github.com/iimeta/fastapi/v2/internal/logic/app"
	_ "github.com/iimeta/fastapi/v2/internal/logic/app_key"
	_ "github.com/iimeta/fastapi/v2/internal/logic/auth"
	_ "github.com/iimeta/fastapi/v2/internal/logic/group"
	_ "github.com/iimeta/fastapi/v2/internal/logic/key"
	_ "github.com/iimeta/fastapi/v2/internal/logic/log"
	_ "github.com/iimeta/fastapi/v2/internal/logic/model"
	_ "github.com/iimeta/fastapi/v2/internal/logic/model_agent"
	_ "github.com/iimeta/fastapi/v2/internal/logic/provider"
	_ "github.com/iimeta/fastapi/v2/internal/logic/session"
	_ "github.com/iimeta/fastapi/v2/internal/logic/session_keep"
	_ "github.com/iimeta/fastapi/v2/internal/logic/user"
	_ "github.com/iimeta/fastapi/v2/internal/logic/volcengine"
	mcommon "github.com/iimeta/fastapi/v2/internal/model/common"
	"github.com/iimeta/fastapi/v2/internal/model/entity"
	"github.com/iimeta/fastapi/v2/internal/service"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// 素材号由上游校验, 网关不检查归属, 原样提交
func TestVideoCreateKeepsAsset(t *testing.T) {

	config.Cfg = &config.Config{SysConfig: &entity.SysConfig{
		Core:              &mcommon.Core{SecretKeyPrefix: "sk-", ErrorPrefix: "fastapi"},
		Http:              &mcommon.Http{Timeout: 5},
		Base:              &mcommon.Base{ShortTimeout: 5, LongTimeout: 5},
		Log:               &mcommon.Log{},
		VideoTask:         &mcommon.VideoTask{},
		VideoUrl:          &mcommon.VideoUrl{},
		AutoRetryError:    &mcommon.AutoRetryError{},
		NotRetryError:     &mcommon.NotRetryError{},
		NotShieldError:    &mcommon.NotShieldError{},
		AutoDisabledError: &mcommon.AutoDisabledError{},
	}}

	bodies := make(chan string, 1)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		bodies <- string(body)
		_, _ = w.Write([]byte(`{"id":"cgt-1"}`))
	}))
	defer upstream.Close()

	var (
		ctx    = context.Background()
		id     = grand.S(8)
		userId = grand.N(100000, 999999)
		appId  = grand.N(100000, 999999)
		secret = "sk-" + gjson.New(userId).String() + strings.Repeat("a", 20) + gjson.New(appId).String()
	)

	insert := func(doc any, update func(ctx context.Context, id, update any, isUpsert ...bool) error, del func(ctx context.Context, id any) (int64, error)) {
		if err := update(ctx, id, doc, true); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = del(ctx, id) })
	}

	insert(&entity.Provider{Code: sconsts.PROVIDER_VOLC_ENGINE, Name: id, Status: 1}, dao.Provider.UpdateById, dao.Provider.DeleteById)
	insert(&entity.Model{ProviderId: id, Name: "m-" + id, Model: "m-" + id, Type: 8, Status: 1, LbStrategy: 1, Pricing: mcommon.Pricing{
		BillingRule: 2, BillingMethods: []int{2}, BillingItems: []string{"video_generation"}, VideoGeneration: []*mcommon.VideoGenerationPricing{{Mode: "all", OnceRatio: 1, IsDefault: true}},
	}}, dao.Model.UpdateById, dao.Model.DeleteById)
	insert(&entity.ModelAgent{ProviderId: id, Name: id, BaseUrl: upstream.URL, Weight: 1, LbStrategy: 1, BillingMethods: []int{1, 2}, Models: []string{id}, Status: 1}, dao.ModelAgent.UpdateById, dao.ModelAgent.DeleteById)
	insert(&entity.Key{ProviderId: id, Key: "sk-up", Weight: 1, ModelAgents: []string{id}, Status: 1}, dao.Key.UpdateById, dao.Key.DeleteById)
	insert(&entity.Group{Name: id, Models: []string{id}, BillingMethods: []int{1, 2}, IsDefault: true, Status: 1}, dao.Group.UpdateById, dao.Group.DeleteById)
	insert(&entity.User{UserId: userId, Quota: 1000000000, Groups: []string{id}, Status: 1}, dao.User.UpdateById, dao.User.DeleteById)
	insert(&entity.App{UserId: userId, AppId: appId, Status: 1}, dao.App.UpdateById, dao.App.DeleteById)
	insert(&entity.AppKey{UserId: userId, AppId: appId, Key: secret, BillingMethods: []int{1, 2}, Status: 1}, dao.AppKey.UpdateById, dao.AppKey.DeleteById)

	if _, err := service.Group().GetAndSaveCache(ctx, id); err != nil {
		t.Fatal(err)
	}

	s := g.Server(id)
	s.SetAddr("127.0.0.1:0")
	s.SetDumpRouterMap(false)
	s.BindHandler("POST:/tasks", func(r *ghttp.Request) {

		if err := service.Auth().Authenticator(r.GetCtx(), secret); err != nil {
			t.Errorf("auth: %v", err)
			return
		}

		if res, err := service.VolcEngine().VideoCreate(r.GetCtx(), r, nil, nil); err != nil {
			t.Errorf("create: %v", err)
		} else {
			r.Response.Write(res)
		}
	})

	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Shutdown() }()

	content := `[{"type":"text","text":"a"},{"type":"image_url","image_url":{"url":"asset://asset-` + id + `"},"role":"reference_image"}]`

	response := g.Client().Timeout(10*time.Second).ContentJson().PostContent(ctx, "http://127.0.0.1:"+gjson.New(s.GetListenedPort()).String()+"/tasks", `{"model":"m-`+id+`","content":`+content+`,"duration":5}`)

	videoId := gjson.New(response).Get("id").String()
	if videoId == "" {
		t.Fatalf("response = %s", response)
	}

	if got := gjson.New(<-bodies).GetJson("content").MustToJsonString(); got != gjson.New(content).MustToJsonString() {
		t.Fatalf("content = %s", got)
	}

	task, err := dao.TaskVideo.FindOne(ctx, bson.M{"video_id": videoId})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = dao.TaskVideo.DeleteById(ctx, task.Id) })

	if task.JobId != "cgt-1" || task.Status == "failed" {
		t.Fatalf("job: %s, status: %s", task.JobId, task.Status)
	}
}
