package common

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net/http"
	"time"

	"github.com/gogf/gf/v2/util/grand"
	serrors "github.com/iimeta/fastapi-sdk/v2/errors"
	"github.com/iimeta/fastapi/v2/internal/config"
	"github.com/iimeta/fastapi/v2/internal/consts"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/utility/logger"
	"github.com/iimeta/fastapi/v2/utility/redis"
)

// Sand.ai 按上游组织限速: 每60秒内创建、查询、上传等各20次, 原生接口和方舟兼容接口共用.
// 网关和后台共用 Redis 中的计数, 以渠道为单位, 因此同一个上游组织应只配置一个渠道

const (
	SAND_LIMIT_CREATE = "create"
	SAND_LIMIT_QUERY  = "query"
	SAND_LIMIT_UPLOAD = "upload"
	SAND_LIMIT_ASSET  = "asset" // 素材查询和删除合计

	sandDefaultRateLimit = 20
)

// 滑动窗口计数, 窗口比官方的60秒略长, 避免网络延迟变化造成上游窗口内超出. 返回需要等待的毫秒数, 0表示允许
const sandLimitScript = `
local blocked = redis.call('PTTL', KEYS[2])
if blocked > 0 then return blocked end
local t = redis.call('TIME')
local now = t[1] * 1000 + math.floor(t[2] / 1000)
local window = 63000
redis.call('ZREMRANGEBYSCORE', KEYS[1], 0, now - window)
if redis.call('ZCARD', KEYS[1]) >= tonumber(ARGV[1]) then
	local oldest = redis.call('ZRANGE', KEYS[1], 0, 0, 'WITHSCORES')
	return math.max(oldest[2] + window - now, 1)
end
redis.call('ZADD', KEYS[1], now, ARGV[2])
redis.call('PEXPIRE', KEYS[1], window)
return 0`

// WithSandLimit 在限速内执行一次上游调用, 次数用完时不发出请求并返回 UpstreamLimitedError.
// 上游返回 429 时该渠道的同类调用按 10、20、40、60 秒退避
func WithSandLimit(ctx context.Context, modelAgentId, kind string, call func() error) error {

	// 给其他使用者(如控制台)和误差留出余量; 后台轮询只用到更低的比例, 剩余的留给用户查询时刷新链接
	limit := sandDefaultRateLimit
	if config.Cfg.VideoTask != nil && config.Cfg.VideoTask.SandRateLimit > 0 {
		limit = config.Cfg.VideoTask.SandRateLimit
	}
	limit = max(limit*9/10, 1)

	keys := []string{fmt.Sprintf(consts.SAND_LIMIT_KEY, modelAgentId, kind), fmt.Sprintf(consts.SAND_LIMIT_BLOCK_KEY, modelAgentId, kind)}

	wait, err := redis.UniversalClient.Eval(ctx, sandLimitScript, keys, limit, grand.S(16)).Int64()
	if err != nil {
		// 计数不可用时不阻断业务, 由上游限速
		logger.Error(ctx, err)
	}

	if wait > 0 {
		logger.Infof(ctx, "WithSandLimit model_agent: %s, kind: %s, limited, retry after %d ms", modelAgentId, kind, wait)
		return &UpstreamLimitedError{Err: errors.NewError(http.StatusTooManyRequests, "rate_limit_exceeded", "Rate limit exceeded, please retry later.", "fastapi_request_error", nil)}
	}

	err = call()

	retryKey := fmt.Sprintf(consts.SAND_LIMIT_RETRY_KEY, modelAgentId, kind)

	upstream := &serrors.UpstreamError{}
	if errors.As(err, &upstream) && upstream.HttpStatusCode == http.StatusTooManyRequests {

		count, e := redis.Incr(ctx, retryKey)
		if e == nil {
			_, e = redis.Expire(ctx, retryKey, 300)
		}

		if e == nil {
			e = redis.UniversalClient.Set(ctx, keys[1], 1, sandBackoff(count)).Err()
		}

		if e != nil {
			logger.Error(ctx, e)
		}

	} else if err == nil {
		if _, e := redis.Del(ctx, retryKey); e != nil {
			logger.Error(ctx, e)
		}
	}

	return err
}

// 官方建议的退避时间: 10、20、40秒, 上限60秒, 加随机抖动
func sandBackoff(count int64) time.Duration {
	delay := min(10*time.Second<<min(max(count-1, 0), 3), 60*time.Second)
	return delay + rand.N(3*time.Second)
}
