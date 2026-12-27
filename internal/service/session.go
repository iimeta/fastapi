// ================================================================================
// Code generated and maintained by GoFrame CLI tool. DO NOT EDIT.
// You can delete these comments if you wish manually maintain this interface file.
// ================================================================================

package service

import (
	"context"

	"github.com/iimeta/fastapi/v2/internal/model"
	"github.com/iimeta/fastapi/v2/internal/model/common"
)

type (
	ISession interface {
		// 保存会话
		Save(ctx context.Context, secretKey string) error
		// 保存应用和密钥是否限制额度
		SaveIsLimitQuota(ctx context.Context, app bool, key bool)
		// 保存代理商ID到会话中
		SaveRid(ctx context.Context, rid int)
		// 获取代理商ID
		GetRid(ctx context.Context) int
		// 获取用户ID
		GetUserId(ctx context.Context) int
		// 获取应用ID
		GetAppId(ctx context.Context) int
		// 获取密钥
		GetSecretKey(ctx context.Context) string
		// 获取应用是否限制额度
		GetAppIsLimitQuota(ctx context.Context) bool
		// 获取密钥是否限制额度
		GetKeyIsLimitQuota(ctx context.Context) bool
		// 保存代理商信息到会话中
		SaveReseller(ctx context.Context, reseller *model.Reseller)
		// 获取会话中的代理商信息
		GetReseller(ctx context.Context) *model.Reseller
		// 保存用户信息到会话中
		SaveUser(ctx context.Context, user *model.User)
		// 获取会话中的用户信息
		GetUser(ctx context.Context) *model.User
		// 保存应用信息到会话中
		SaveApp(ctx context.Context, app *model.App)
		// 获取会话中的应用信息
		GetApp(ctx context.Context) *model.App
		// 保存应用密钥信息到会话中
		SaveAppKey(ctx context.Context, key *model.AppKey)
		// 获取会话中的应用密钥信息
		GetAppKey(ctx context.Context) *model.AppKey
		// 记录错误模型代理ID到会话中
		RecordErrorModelAgent(ctx context.Context, id string)
		// 清空会话中的错误模型代理Ids
		ClearErrorModelAgents(ctx context.Context)
		// 获取会话中的错误模型代理Ids
		GetErrorModelAgents(ctx context.Context) []string
		// 记录错误密钥ID到会话中
		RecordErrorKey(ctx context.Context, id string)
		// 获取会话中的错误密钥Ids
		GetErrorKeys(ctx context.Context) []string
		// 是否健康检查
		IsHealthCheck(ctx context.Context) (string, bool)
		// 是否已选定模型代理
		IsSelectedModelAgent(ctx context.Context) (string, bool)
		// 保存模型代理计费方式
		SaveModelAgentBillingMethod(ctx context.Context, billingMethod int)
		// 获取模型代理计费方式
		GetModelAgentBillingMethod(ctx context.Context) int
		// 保存当前请求端点
		SaveEndpoint(ctx context.Context, endpoint string)
		// 获取当前请求端点
		GetEndpoint(ctx context.Context) string
		// 保存本次请求可用的模型代理范围
		SaveModelAgentFilter(ctx context.Context, filter func(modelAgent *model.ModelAgent) bool)
		// 获取本次请求可用的模型代理范围
		GetModelAgentFilter(ctx context.Context) func(modelAgent *model.ModelAgent) bool
		// 保存会话保持首选密钥ID
		SaveSessionKeepPreferredKey(ctx context.Context, keyId string)
		// 获取会话保持首选密钥ID
		GetSessionKeepPreferredKey(ctx context.Context) string
		// 保存会话保持命中标记
		SaveSessionKeepHit(ctx context.Context, hit bool)
		// 获取会话保持命中标记
		GetSessionKeepHit(ctx context.Context) bool
		// 保存会话保持SessionKey到上下文
		SaveSessionKey(ctx context.Context, sk *common.SessionKey)
		// 获取会话保持SessionKey
		GetSessionKey(ctx context.Context) *common.SessionKey
		// 获取上游请求ID
		GetUpstreamRequestIds(ctx context.Context) map[string]string
	}
)

var (
	localSession ISession
)

func Session() ISession {
	if localSession == nil {
		panic("implement not found for interface ISession, forgot register?")
	}
	return localSession
}

func RegisterSession(i ISession) {
	localSession = i
}
