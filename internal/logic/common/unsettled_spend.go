package common

import (
	"context"
	"slices"
	"strings"

	"github.com/gogf/gf/v2/encoding/gjson"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/gtrace"
	"github.com/gogf/gf/v2/os/gtime"
	"github.com/iimeta/fastapi/v2/internal/model/common"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/logger"
	"github.com/iimeta/fastapi/v2/utility/unsettled"
)

// 扣费步骤, 按 RecordSpend 的执行顺序排列
const (
	spendStepUserRedis     = "user_redis"
	spendStepUserMongo     = "user_mongo"
	spendStepResellerRedis = "reseller_redis"
	spendStepResellerMongo = "reseller_mongo"
	spendStepAppRedis      = "app_redis"
	spendStepAppMongo      = "app_mongo"
	spendStepAppKeyRedis   = "app_key_redis"
	spendStepAppKeyMongo   = "app_key_mongo"
	spendStepKeyMongo      = "key_mongo"
	spendStepGroupRedis    = "group_redis"
	spendStepGroupMongo    = "group_mongo"
)

// 未扣成功的账
type unsettledSpend struct {
	Time         string   `json:"time"`
	TraceId      string   `json:"trace_id"`
	Rid          int      `json:"rid,omitempty"`
	UserId       int      `json:"user_id"`
	AppId        int      `json:"app_id"`
	AppKeyId     string   `json:"app_key_id,omitempty"` // 只记录ID, 不记录密钥
	KeyId        string   `json:"key_id,omitempty"`
	GroupId      string   `json:"group_id,omitempty"`
	SpendTokens  int      `json:"spend_tokens"`
	DoneSteps    []string `json:"done_steps"`    // 已扣成功的步骤
	FailedStep   string   `json:"failed_step"`   // 重试后仍失败的步骤, 连接中断时可能已生效, 补扣前需核对
	PendingSteps []string `json:"pending_steps"` // 未执行的步骤
	Error        string   `json:"error"`
}

// 本次请求需要执行的扣费步骤
func spendSteps(ctx context.Context, mak *MAK) []string {

	steps := []string{spendStepUserRedis, spendStepUserMongo}

	if service.Session().GetRid(ctx) != 0 {
		steps = append(steps, spendStepResellerRedis, spendStepResellerMongo)
	}

	if service.Session().GetAppIsLimitQuota(ctx) {
		steps = append(steps, spendStepAppRedis)
	}
	steps = append(steps, spendStepAppMongo)

	if service.Session().GetKeyIsLimitQuota(ctx) {
		steps = append(steps, spendStepAppKeyRedis)
	}
	steps = append(steps, spendStepAppKeyMongo, spendStepKeyMongo)

	if mak.Group != nil {
		if mak.Group.IsLimitQuota {
			steps = append(steps, spendStepGroupRedis)
		}
		steps = append(steps, spendStepGroupMongo)
	}

	return steps
}

// 记录重试后仍未扣成功的账, 不自动补扣: 无法确认失败的步骤是否已生效, 重复执行会多扣
func saveUnsettledSpend(ctx context.Context, spend common.Spend, mak *MAK, step string, spendErr error) {

	record := unsettledSpend{
		Time:        gtime.Now().String(),
		TraceId:     gtrace.GetTraceID(ctx),
		Rid:         service.Session().GetRid(ctx),
		UserId:      service.Session().GetUserId(ctx),
		AppId:       service.Session().GetAppId(ctx),
		KeyId:       mak.Key.Id,
		SpendTokens: spend.TotalSpendTokens,
		FailedStep:  step,
		Error:       spendErr.Error(),
	}

	if appKey := service.Session().GetAppKey(ctx); appKey != nil {
		record.AppKeyId = appKey.Id
	}

	if mak.Group != nil {
		record.GroupId = mak.Group.Id
	}

	steps := spendSteps(ctx, mak)
	if i := slices.Index(steps, step); i >= 0 {
		record.DoneSteps, record.PendingSteps = steps[:i], steps[i+1:]
	}

	// Redis 错误带有完整命令, 其中的字段名可能包含应用密钥
	if secretKey := service.Session().GetSecretKey(ctx); secretKey != "" {
		record.Error = strings.ReplaceAll(record.Error, secretKey, "****")
	}

	// 运行日志和本地文件各留一份, 其中一处写入失败时仍可查
	logger.Errorf(ctx, "RecordSpend unsettled: %s", gjson.MustEncodeString(record))

	dir := g.Log().GetPath()
	if dir == "" {
		dir = "./log/"
	}

	if err := unsettled.Append(dir, record); err != nil {
		logger.Errorf(ctx, "RecordSpend unsettled save error: %v", err)
	}
}
