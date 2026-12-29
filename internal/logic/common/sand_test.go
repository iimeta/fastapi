//go:build integration

package common

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gogf/gf/v2/encoding/gjson"
	"github.com/gogf/gf/v2/util/grand"
	sconsts "github.com/iimeta/fastapi-sdk/v2/consts"
	serrors "github.com/iimeta/fastapi-sdk/v2/errors"
	"github.com/iimeta/fastapi/v2/internal/consts"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/utility/redis"
)

func TestSandLimit(t *testing.T) {

	initTestConfig()

	ctx, agent := context.Background(), "test_"+grand.S(8)

	var (
		calls atomic.Int64
		wg    sync.WaitGroup
	)

	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := WithSandLimit(ctx, agent, SAND_LIMIT_CREATE, func() error { calls.Add(1); return nil })
			limited := &UpstreamLimitedError{}
			if err != nil && (!errors.As(err, &limited) || errors.Error(ctx, limited.Err).Status() != http.StatusTooManyRequests) {
				t.Errorf("err = %v", err)
			}
		}()
	}

	if wg.Wait(); calls.Load() != 18 {
		t.Fatalf("calls = %d, want 18", calls.Load())
	}

	// 各类接口分开计数; 上游返回 429 后退避
	tooMany := &serrors.UpstreamError{HttpStatusCode: http.StatusTooManyRequests, Err: serrors.ERR_RATE_LIMIT_EXCEEDED}
	if err := WithSandLimit(ctx, agent, SAND_LIMIT_QUERY, func() error { return tooMany }); IsUpstreamLimited(err) {
		t.Fatal("first query must reach the upstream")
	}

	if err := WithSandLimit(ctx, agent, SAND_LIMIT_QUERY, func() error { t.Error("must not be called"); return nil }); !IsUpstreamLimited(err) {
		t.Fatalf("err = %v", err)
	}

	if ttl, err := redis.UniversalClient.TTL(ctx, fmt.Sprintf(consts.SAND_LIMIT_BLOCK_KEY, agent, SAND_LIMIT_QUERY)).Result(); err != nil || ttl < 9*time.Second || ttl > 13*time.Second {
		t.Fatalf("ttl = %v, err: %v", ttl, err)
	}
}

func TestSandBackoff(t *testing.T) {
	for count, want := range map[int64]time.Duration{1: 10, 2: 20, 3: 40, 4: 60, 100: 60} {
		if got := sandBackoff(count); got < want*time.Second || got > (want+3)*time.Second {
			t.Errorf("sandBackoff(%d) = %v", count, got)
		}
	}
}

func TestSandNativeError(t *testing.T) {

	initTestConfig()
	ctx := context.Background()

	const native, ark = "/v2/generations", "/compatible/ark/api/v3/contents/generations/tasks"

	for _, item := range []struct {
		path   string
		err    error
		status int
		want   string
	}{
		// 上游的错误码、详情、参数名原样返回
		{native, &serrors.UpstreamError{HttpStatusCode: 400, Err: serrors.New("upstream"), Body: []byte(`{"code":"invalid_parameter","message":"Invalid request.","details":{"parts[1].role":"unknown field"}}`)}, 400,
			`{"code":"invalid_parameter","details":{"parts[1].role":"unknown field"},"message":"Invalid request."}`},
		{ark, &serrors.UpstreamError{HttpStatusCode: 400, Err: serrors.New("upstream"), Body: []byte(`{"error":{"code":"InvalidParameter","type":"BadRequest","param":"draft","message":"Unsupported."}}`)}, 400,
			`{"error":{"code":"InvalidParameter","message":"Unsupported.","param":"draft","type":"BadRequest"}}`},
		{ark, &serrors.UpstreamError{HttpStatusCode: 429, Err: serrors.New("upstream"), Body: []byte(`{"error":{"code":"RateLimitExceeded","type":"TooManyRequests","message":"Slow down."}}`)}, 429,
			`{"error":{"code":"RateLimitExceeded","message":"Slow down.","type":"TooManyRequests"}}`},
		{native, &serrors.UpstreamError{HttpStatusCode: 415, Err: serrors.New("upstream"), Body: []byte(`{"code":"invalid_request","message":"Unsupported media type."}`)}, 415,
			`{"code":"invalid_request","message":"Unsupported media type."}`},
		// 网关自身的错误使用同类官方错误码
		{native + "/1", NewVideoTaskNotFound("1"), 404, `{"code":"generation_not_found","message":"Video with id '1' not found."}`},
		{ark + "/1", NewVideoTaskNotFound("1"), 404, `{"error":{"code":"ResourceNotFound","message":"Video with id '1' not found.","type":"NotFound"}}`},
	} {
		n := getVideoNative(item.path)
		if n == nil || n.Provider != sconsts.PROVIDER_SAND {
			t.Fatalf("%s: native = %v", item.path, n)
		}
		e := n.convError(ctx, item.err)
		// 网关自身的错误文案末尾带追踪号
		if got := regexp.MustCompile(` TraceId: .*? Timestamp: \d+`).ReplaceAllString(gjson.MustEncodeString(n.Body(ctx, e)), ""); e.Status != item.status || got != item.want {
			t.Errorf("%s: got %d %s\nwant %s", item.path, e.Status, got, item.want)
		}
	}

	for _, item := range []struct {
		path string
		err  error
		code string
	}{
		{native, errors.ERR_INSUFFICIENT_QUOTA, "insufficient_credits"},
		{ark, errors.ERR_INSUFFICIENT_QUOTA, "InsufficientBalance"},
		{native, errors.ERR_MODEL_NOT_FOUND, "model_not_supported"},
		{ark, errors.ERR_MODEL_NOT_FOUND, "InvalidEndpointOrModel.NotFound"},
		{native, errors.ERR_GROUP_IS_NIL, "model_not_supported"},
	} {
		if e := getVideoNative(item.path).convError(ctx, item.err); e.Status != 400 || e.Code != item.code {
			t.Errorf("%s: %+v", item.path, e)
		}
	}

	if header := sandErrorHeader(ctx, &VideoNativeError{Status: 401}); header["WWW-Authenticate"] != "Bearer" {
		t.Errorf("header = %v", header)
	}

	// /v2 下的 MiniMax 接口不受影响
	for _, path := range []string{"/v2/video_generation", "/v2/query/video_generation/1"} {
		if native := getVideoNative(path); native != nil && native.Provider == sconsts.PROVIDER_SAND {
			t.Errorf("%s must not match Sand.ai", path)
		}
	}
}
