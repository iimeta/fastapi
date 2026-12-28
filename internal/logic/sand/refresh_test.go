//go:build integration

package sand

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gogf/gf/v2/encoding/gjson"
	"github.com/gogf/gf/v2/util/grand"
	sconsts "github.com/iimeta/fastapi-sdk/v2/consts"
	"github.com/iimeta/fastapi/v2/internal/config"
	"github.com/iimeta/fastapi/v2/internal/consts"
	"github.com/iimeta/fastapi/v2/internal/dao"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	_ "github.com/iimeta/fastapi/v2/internal/logic/session"
	mcommon "github.com/iimeta/fastapi/v2/internal/model/common"
	"github.com/iimeta/fastapi/v2/internal/model/do"
	"github.com/iimeta/fastapi/v2/internal/model/entity"
	"github.com/iimeta/fastapi/v2/utility/redis"
)

func TestRefreshSandVideo(t *testing.T) {

	config.Cfg.Base.ShortTimeout = 5
	config.Cfg.Http = &mcommon.Http{}

	var (
		ctx     = context.Background()
		calls   atomic.Int64
		videoId atomic.Value
	)
	videoId.Store("https://up/new.mp4")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		calls.Add(1)

		if r.URL.Path != "/v2/generations/987" || r.Header.Get("Authorization") != "Bearer sk-up" {
			t.Errorf("request = %s %s", r.URL.Path, r.Header.Get("Authorization"))
		}

		output := map[string]any{"videoUrl": nil, "urlExpiresAt": nil, "duration": 5}
		if url := videoId.Load().(string); url != "" {
			output = map[string]any{"videoUrl": url, "urlExpiresAt": time.Now().Add(time.Hour).UTC().Format(time.RFC3339), "duration": 5}
		}

		_, _ = w.Write(gjson.MustEncode(map[string]any{"id": "987", "status": "succeeded", "output": output, "error": nil, "createdAt": "2026-11-02T01:55:00.000Z", "safetyIdentifier": nil}))
	}))
	defer server.Close()

	insert := func(expiresAt int64, filePath string) *entity.TaskVideo {

		id, err := dao.TaskVideo.Insert(ctx, do.TaskVideo{
			VideoId: "test_" + grand.S(8), JobId: "987", Status: "completed", VideoUrl: "https://up/old.mp4", ExpiresAt: expiresAt, FilePath: filePath,
			ProviderCode: sconsts.PROVIDER_SAND, RequestData: map[string]any{"parts": []any{}}, Key: "sk-up", Creator: "test", Format: consts.VIDEO_FORMAT_OFFICIAL,
			ModelAgentId: "test_" + grand.S(8), ModelAgent: &do.ModelAgent{BaseUrl: server.URL},
		})
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() { _, _ = dao.TaskVideo.DeleteById(ctx, id) })

		task, err := dao.TaskVideo.FindById(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return task
	}

	// 链接仍有效、已转存的任务不查询上游
	for _, task := range []*entity.TaskVideo{insert(time.Now().Add(30*time.Minute).Unix(), ""), insert(1, "/a.mp4")} {
		if err := common.RefreshSandVideo(ctx, task); err != nil || task.VideoUrl != "https://up/old.mp4" || calls.Load() != 0 {
			t.Fatalf("task = %+v, calls: %d, err: %v", task, calls.Load(), err)
		}
	}

	// 并发查询已失效的任务只向上游查询一次
	task := insert(1, "")

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			current := *task
			if err := common.RefreshSandVideo(ctx, &current); err != nil || current.VideoUrl != "https://up/new.mp4" || current.ExpiresAt < time.Now().Add(50*time.Minute).Unix() {
				t.Errorf("url = %s, err: %v", current.VideoUrl, err)
			}
		}()
	}

	if wg.Wait(); calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1", calls.Load())
	}

	// 上游已没有链接时返回空, 短时间内不重复查询
	videoId.Store("")
	task = insert(1, "")
	for i := 0; i < 3; i++ {
		current := *task
		if err := common.RefreshSandVideo(ctx, &current); err != nil || current.VideoUrl != "" {
			t.Fatalf("url = %s, err: %v", current.VideoUrl, err)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("calls = %d, want 2", calls.Load())
	}

	// 查询次数用完时, 原链接仍有效就继续使用, 已失效则返回 429
	for expiresAt, limited := range map[int64]bool{time.Now().Add(2 * time.Minute).Unix(): false, 1: true} {

		task = insert(expiresAt, "")
		if err := redis.SetEX(ctx, fmt.Sprintf(consts.SAND_LIMIT_BLOCK_KEY, task.ModelAgentId, common.SAND_LIMIT_QUERY), "1", 60); err != nil {
			t.Fatal(err)
		}

		if err := common.RefreshSandVideo(ctx, task); (err != nil) != limited || limited && errors.Error(ctx, err).Status() != http.StatusTooManyRequests {
			t.Errorf("err = %v, limited: %t", err, limited)
		}
	}
}
