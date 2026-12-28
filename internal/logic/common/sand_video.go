package common

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/gogf/gf/v2/os/gctx"
	"github.com/gogf/gf/v2/os/gmlock"
	sdk "github.com/iimeta/fastapi-sdk/v2"
	sconsts "github.com/iimeta/fastapi-sdk/v2/consts"
	serrors "github.com/iimeta/fastapi-sdk/v2/errors"
	smodel "github.com/iimeta/fastapi-sdk/v2/model"
	"github.com/iimeta/fastapi-sdk/v2/options"
	"github.com/iimeta/fastapi-sdk/v2/sand"
	"github.com/iimeta/fastapi/v2/internal/config"
	"github.com/iimeta/fastapi/v2/internal/consts"
	"github.com/iimeta/fastapi/v2/internal/dao"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/internal/model/entity"
	"github.com/iimeta/fastapi/v2/utility/logger"
	"github.com/iimeta/fastapi/v2/utility/redis"
	"github.com/iimeta/fastapi/v2/utility/util"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	sandUrlRefreshAhead = 5 * time.Minute // 链接剩余有效期不足时提前刷新, 避免返回给用户后很快失效
	sandNoUrlSeconds    = 300             // 上游已没有链接(如审核下架、超过保留期)时, 多久后才再次查询上游
)

// RefreshSandVideo 上游的视频链接只有1小时有效期, 没有转存的任务在链接失效前重新向上游查询.
// 同一任务的并发查询合并为一次; 刷新失败但原链接仍有效时继续使用原链接
func RefreshSandVideo(ctx context.Context, task *entity.TaskVideo) (err error) {

	if !isSandUrlExpiring(task) {
		return nil
	}

	gmlock.LockFunc("sand_video_refresh_"+task.Id, func() {
		err = refreshSandVideo(gctx.NeverDone(ctx), task)
	})

	if err != nil {
		logger.Errorf(ctx, "RefreshSandVideo video_id: %s, error: %v", task.VideoId, err)
		if task.VideoUrl != "" && task.ExpiresAt > time.Now().Unix() {
			return nil
		}

		// 限速错误按 429 返回给客户端
		limited := &UpstreamLimitedError{}
		if errors.As(err, &limited) {
			return limited.Err
		}
	}

	return err
}

func isSandUrlExpiring(task *entity.TaskVideo) bool {
	return task.ProviderCode == sconsts.PROVIDER_SAND && task.Status == "completed" && task.FilePath == "" &&
		(task.VideoUrl == "" || task.ExpiresAt <= time.Now().Add(sandUrlRefreshAhead).Unix())
}

func refreshSandVideo(ctx context.Context, task *entity.TaskVideo) error {

	// 等待期间可能已被其他请求刷新
	latest, err := dao.TaskVideo.FindById(ctx, task.Id)
	if err != nil {
		return err
	}

	if *task = *latest; !isSandUrlExpiring(task) {
		return nil
	}

	noUrlKey := fmt.Sprintf(consts.SAND_NO_URL_KEY, task.Id)

	if value, err := redis.GetStr(ctx, noUrlKey); err == nil && value != "" {
		task.VideoUrl = ""
		return nil
	}

	job, err := retrieveSandVideo(ctx, task)

	upstream := &serrors.UpstreamError{}
	if errors.As(err, &upstream) && upstream.HttpStatusCode == http.StatusNotFound {
		job, err = smodel.VideoJobResponse{}, nil
	}

	if err != nil {
		return err
	}

	if job.VideoUrl == "" {
		task.VideoUrl = ""
		return redis.SetEX(ctx, noUrlKey, "1", sandNoUrlSeconds)
	}

	task.VideoUrl, task.ExpiresAt, task.ResponseData = job.VideoUrl, *job.ExpiresAt, util.ConvToMap(job.ResponseBytes)

	return dao.TaskVideo.UpdateById(ctx, task.Id, bson.M{
		"video_url":     task.VideoUrl,
		"expires_at":    task.ExpiresAt,
		"response_data": task.ResponseData,
		"updated_at":    task.UpdatedAt,
	})
}

// 用创建任务时的渠道、密钥和接口查询
func retrieveSandVideo(ctx context.Context, task *entity.TaskVideo) (job smodel.VideoJobResponse, err error) {

	channel, err := GetVideoTaskChannel(ctx, task)
	if err != nil {
		return job, err
	}

	// OpenAI 格式的任务通过方舟兼容接口创建
	path := sand.ARK_PATH
	if task.Format == consts.VIDEO_FORMAT_OFFICIAL {
		path = sand.TaskPath(task.RequestData)
	}

	adapter := sdk.NewAdapter(ctx, &options.AdapterOptions{
		Provider: channel.Provider,
		Model:    task.Model,
		Key:      channel.Key,
		BaseUrl:  channel.BaseUrl,
		Path:     path,
		Timeout:  config.Cfg.Base.ShortTimeout * time.Second,
		ProxyUrl: config.Cfg.Http.ProxyUrl,
	})

	err = WithSandLimit(ctx, task.ModelAgentId, SAND_LIMIT_QUERY, func() (err error) {
		job, err = adapter.VideoRetrieve(ctx, smodel.VideoRetrieveRequest{VideoId: task.JobId})
		return err
	})

	return job, err
}

// NewSandAdapter 用任务或素材所在的渠道和密钥创建适配器
func NewSandAdapter(ctx context.Context, provider, baseUrl, key string, header map[string]string, timeout time.Duration) *sand.Sand {
	return sand.NewAdapter(ctx, &options.AdapterOptions{
		Provider: provider,
		Key:      key,
		BaseUrl:  baseUrl,
		Header:   header,
		Timeout:  timeout,
		ProxyUrl: config.Cfg.Http.ProxyUrl,
	})
}

// MaskSandAsset 上游错误文案中的素材号换成网关素材号
func MaskSandAsset(err error, upstreamId, assetId string) {
	maskUpstreamError(err, upstreamId, assetId)
}
