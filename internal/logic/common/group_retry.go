package common

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/os/gtime"
	"github.com/iimeta/fastapi/v2/internal/consts"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/internal/model"
	mcommon "github.com/iimeta/fastapi/v2/internal/model/common"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/logger"
)

// 分组重试
//
// 应用/密钥绑定多个分组时, 按绑定顺序依次使用分组:
// 当前分组(含其下模型代理的重试、降级、计费方式切换)整个流程走完仍失败, 才切换到下一个分组,
// 用下一个分组重新发起整个请求, 相当于模拟用户重新请求一次; 有一个分组成功即返回, 全部失败才返回失败.
//
// 日志: 中间分组的失败记为重试日志(is_retry, 用户不可见), 最后一个分组的失败照常记录(用户可见).

// 每轮分组尝试的上下文, 由 GroupRetryV 创建并放入请求上下文, InitMAK 选定分组后回填
type GroupAttempt struct {
	Start     int    // 本轮从第几个绑定分组开始选
	Index     int    // 本轮实际使用的绑定分组下标
	Total     int    // 绑定分组总数, <= 1 时不会切换分组
	GroupId   string // 本轮使用的分组ID
	GroupName string // 本轮使用的分组名称

	done     chan struct{}
	once     sync.Once
	switched bool
}

func newGroupAttempt(start int) *GroupAttempt {
	return &GroupAttempt{
		Start: start,
		Index: start,
		done:  make(chan struct{}),
	}
}

// 外层给出本轮结论: 是否切换到下一个分组
func (a *GroupAttempt) decide(switched bool) {
	a.once.Do(func() {
		a.switched = switched
		close(a.done)
	})
}

// 等待外层结论(请求函数返回后会立即给出), 返回本轮失败后是否会切换到下一个分组
func (a *GroupAttempt) WaitSwitched() bool {

	if a == nil || a.Total <= 1 {
		return false
	}

	select {
	case <-a.done:
		return a.switched
	case <-time.After(time.Minute):
		return false
	}
}

// 获取请求上下文中的当前分组尝试
func GetGroupAttempt(ctx context.Context) *GroupAttempt {

	r := g.RequestFromCtx(ctx)
	if r == nil {
		return nil
	}

	attempt, _ := r.GetCtxVar(consts.GROUP_ATTEMPT_KEY).Val().(*GroupAttempt)

	return attempt
}

// 绑定分组兼容处理: groups 不为空以 groups 为准(去重并保持顺序), 否则兼容旧的单个 group
func BindGroups(group string, groups []string) []string {

	ids := make([]string, 0, len(groups)+1)

	if len(groups) > 0 {
		for _, id := range groups {
			if id != "" && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
		return ids
	}

	if group != "" {
		ids = append(ids, group)
	}

	return ids
}

// 按绑定顺序选择分组: 从本轮起始分组开始, 依次跳过当前请求不可用的分组(禁用、过期、额度不足、无此模型、计费方式不匹配等)
func (mak *MAK) pickBindGroup(ctx context.Context, ids []string) (group *model.Group, reqModel *model.Model, err error) {

	if len(ids) == 0 {
		return nil, nil, errors.ERR_GROUP_NOT_FOUND
	}

	start := 0
	attempt := GetGroupAttempt(ctx)
	if attempt != nil {
		mak.GroupAttempt = attempt
		attempt.Total = len(ids)
		start = attempt.Start
	}

	if start >= len(ids) {
		return nil, nil, errors.ERR_GROUP_NOT_FOUND
	}

	for i := start; i < len(ids); i++ {

		if attempt != nil {
			attempt.Index = i
			attempt.GroupId = ids[i]
			attempt.GroupName = ""
		}

		if group, reqModel, err = mak.checkBindGroup(ctx, ids[i]); err == nil {

			if attempt != nil {
				attempt.GroupName = group.Name
			}

			if len(ids) > 1 {
				logger.Infof(ctx, "MAK pickBindGroup 绑定分组 %d/%d 使用分组: %s(%s)", i+1, len(ids), group.Name, group.Id)
			}

			return group, reqModel, nil
		}

		if i+1 < len(ids) {
			logger.Infof(ctx, "MAK pickBindGroup 绑定分组 %d/%d %s 不可用, 跳过, 错误: %v", i+1, len(ids), ids[i], err)
		}
	}

	return nil, nil, err
}

// 检查绑定分组对当前请求是否可用, 检查项与 InitMAK 中选定分组后的检查一致
func (mak *MAK) checkBindGroup(ctx context.Context, id string) (group *model.Group, reqModel *model.Model, err error) {

	if group, err = service.Group().GetCache(ctx, id); err != nil {
		return nil, nil, err
	}

	if group == nil {
		return nil, nil, errors.ERR_GROUP_IS_NIL
	}

	if !slices.Contains(mak.User.Groups, group.Id) {
		return nil, nil, errors.ERR_GROUP_NOT_FOUND
	}

	if group.Status == 2 {
		return nil, nil, errors.ERR_GROUP_DISABLED
	}

	if group.ExpiresAt != 0 && group.ExpiresAt < gtime.TimestampMilli() {
		return nil, nil, errors.ERR_GROUP_EXPIRED
	}

	if group.IsLimitQuota && service.Group().GetCacheQuota(ctx, group.Id) <= 0 {
		return nil, nil, errors.ERR_GROUP_INSUFFICIENT_QUOTA
	}

	if len(group.BillingMethods) == 1 && len(mak.AppKey.BillingMethods) == 1 && group.BillingMethods[0] != mak.AppKey.BillingMethods[0] {
		return nil, nil, errors.ERR_UNSUPPORTED_BILLING_METHOD_GROUP
	}

	reqModel = mak.ReqModel
	if reqModel == nil {
		if reqModel, err = service.Model().GetModelByGroup(ctx, mak.Model, group); err != nil {
			return nil, nil, err
		}
	}

	if len(group.BillingMethods) == 1 && len(reqModel.Pricing.BillingMethods) == 1 && group.BillingMethods[0] != reqModel.Pricing.BillingMethods[0] {
		return nil, nil, errors.ERR_UNSUPPORTED_BILLING_METHOD_MODEL
	}

	return group, reqModel, nil
}

// 一定切换分组的错误: 分组本身不可用, 或分组下没有可用的模型/代理/密钥
var groupSwitchErrors = []error{
	errors.ERR_GROUP_NOT_FOUND,
	errors.ERR_GROUP_IS_NIL,
	errors.ERR_GROUP_DISABLED,
	errors.ERR_GROUP_EXPIRED,
	errors.ERR_GROUP_INSUFFICIENT_QUOTA,
	errors.ERR_GROUP_NO_AVAILABLE_MODEL_AGENT,
	errors.ERR_UNSUPPORTED_BILLING_METHOD_GROUP,
	errors.ERR_UNSUPPORTED_BILLING_METHOD_MODEL,
	errors.ERR_UNSUPPORTED_ENDPOINT,
	errors.ERR_MODEL_NOT_FOUND,
	errors.ERR_MODEL_DISABLED,
	errors.ERR_MODEL_HAS_BEEN_DISABLED,
	errors.ERR_NO_AVAILABLE_KEY,
	errors.ERR_ALL_KEY,
	errors.ERR_NO_AVAILABLE_MODEL_AGENT,
	errors.ERR_ALL_MODEL_AGENT,
	errors.ERR_MODEL_AGENT_HAS_BEEN_DISABLED,
	errors.ERR_NO_AVAILABLE_MODEL_AGENT_KEY,
	errors.ERR_ALL_MODEL_AGENT_KEY,
}

// 是否需要切换到下一个分组
//   - 客户端中止: 不切换
//   - 分组不可用、分组下无可用模型/代理/密钥: 切换
//   - 网关自身的其他错误: 5xx 切换; 4xx(参数错误、用户/应用/密钥额度不足等, 换分组也没用) 不切换
//   - 上游错误: 按系统配置的自动重试错误/不重试错误判断(与模型代理重试一致)
func IsGroupSwitchError(err error) bool {

	if err == nil || IsAborted(err) || errors.Is(err, errors.ERR_CLIENT_ABORTED) {
		return false
	}

	for _, e := range groupSwitchErrors {
		if errors.Is(err, e) {
			return true
		}
	}

	var fastApiError errors.IFastApiError
	if errors.As(err, &fastApiError) {
		return fastApiError.Status() >= 500
	}

	isRetry, _ := IsNeedRetry(err)

	return isRetry
}

// 是否已开始向客户端输出响应(流式已输出内容后无法再切换分组)
func IsResponseStarted(r *ghttp.Request) bool {

	if r == nil {
		return false
	}

	return r.GetCtxVar(consts.RESPONSE_STARTED_KEY).Bool() || r.Response.IsHeaderWrote() || r.Response.BytesWritten() > 0 || r.Response.BufferLength() > 0
}

// 切换分组前重置上一分组在本次请求中留下的状态, 让新分组从头开始
func resetGroupState(r *ghttp.Request) {
	r.SetCtxVar(consts.SESSION_ERROR_MODEL_AGENTS, []string{})
	r.SetCtxVar(consts.SESSION_ERROR_KEYS, []string{})
	r.SetCtxVar(consts.SESSION_MODEL_AGENT_BILLING_METHOD, 0)
	r.SetCtxVar(consts.SESSION_KEEP_PREFERRED_KEY, "")
	r.SetCtxVar(consts.SESSION_KEEP_HIT, false)
	r.SetCtxVar(imageSizeRetryKey, 0)
}

// 分组重试(只返回错误的请求, 如流式)
func GroupRetry(ctx context.Context, fn func(ctx context.Context) error) error {

	_, err := GroupRetryV(ctx, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, fn(ctx)
	})

	return err
}

// 分组重试(带返回值的请求)
func GroupRetryV[T any](ctx context.Context, fn func(ctx context.Context) (T, error)) (response T, err error) {

	r := g.RequestFromCtx(ctx)
	if r == nil {
		return fn(ctx)
	}

	for start, round := 0, 1; ; round++ {

		attempt := newGroupAttempt(start)
		r.SetCtxVar(consts.GROUP_ATTEMPT_KEY, attempt)

		response, err = fn(r.GetCtx())

		switched := err != nil && attempt.Index+1 < attempt.Total && IsGroupSwitchError(err) && !IsResponseStarted(r)
		attempt.decide(switched)

		if !switched {

			if round > 1 {
				if err != nil {
					logger.Errorf(ctx, "GroupRetry 分组重试 %d 次后仍失败, 最后分组 %d/%d: %s(%s), 错误: %v", round-1, attempt.Index+1, attempt.Total, attempt.GroupName, attempt.GroupId, err)
				} else {
					logger.Infof(ctx, "GroupRetry 分组重试 %d 次后成功, 分组 %d/%d: %s(%s)", round-1, attempt.Index+1, attempt.Total, attempt.GroupName, attempt.GroupId)
				}
			}

			return response, err
		}

		logger.Infof(ctx, "GroupRetry 分组 %d/%d: %s(%s) 请求失败, 切换到下一个分组重试, 错误: %v", attempt.Index+1, attempt.Total, attempt.GroupName, attempt.GroupId, err)

		resetGroupState(r)
		start = attempt.Index + 1

		var zero T
		response = zero
	}
}

// 本次分组最终失败且会切换到下一个分组时, 将日志标记为重试日志(用户不可见)
func markGroupRetry(mak *MAK, after *mcommon.AfterHandler) {

	if mak == nil || after == nil || after.RetryInfo != nil || after.Error == nil {
		return
	}

	attempt := mak.GroupAttempt
	if !attempt.WaitSwitched() {
		return
	}

	after.RetryInfo = &mcommon.Retry{
		IsRetry:    true,
		RetryCount: attempt.Index + 1,
		ErrMsg:     fmt.Sprintf("group retry %d/%d [%s]: %s", attempt.Index+1, attempt.Total, attempt.GroupName, after.Error.Error()),
	}
}
