package common

import (
	"context"
	"fmt"
	"slices"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/os/gctx"
	"github.com/gogf/gf/v2/os/grpool"
	"github.com/gogf/gf/v2/os/gtime"
	sconsts "github.com/iimeta/fastapi-sdk/v2/consts"
	smodel "github.com/iimeta/fastapi-sdk/v2/model"
	sutil "github.com/iimeta/fastapi-sdk/v2/util"
	"github.com/iimeta/fastapi/v2/internal/config"
	"github.com/iimeta/fastapi/v2/internal/consts"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/internal/model"
	mcommon "github.com/iimeta/fastapi/v2/internal/model/common"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/logger"
)

type MAK struct {
	Provider           string
	Model              string
	Endpoint           string
	Messages           []smodel.ChatCompletionMessage
	ReqModel           *model.Model
	RealModel          *model.Model
	ModelAgent         *model.ModelAgent
	Key                *model.Key
	FallbackModelAgent *model.ModelAgent
	FallbackModel      *model.Model
	AgentTotal         int
	KeyTotal           int
	RealKey            string
	BaseUrl            string
	Path               string
	User               *model.User
	App                *model.App
	AppKey             *model.AppKey
	Group              *model.Group
	GroupAttempt       *GroupAttempt                           // 分组重试: 当前分组尝试
	Passthrough        *EffectivePassthrough                   // 有效透传配置
	DisableReasoning   bool                                    // 是否关闭推理(Model 与 ModelAgent 同时开启才生效)
	ModelAgentFilter   func(modelAgent *model.ModelAgent) bool // 本次请求可用的模型代理范围, 为空表示不限
	IsPinned           bool                                    // 是否锁定上游账号, 锁定后不换渠道重试
	binding            *mcommon.ElevenLabsBinding              // 请求引用的 ElevenLabs 上游资源所限定的账号范围
}

func (mak *MAK) InitMAK(ctx context.Context, retry ...int) (err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "MAK InitMAK time: %d", gtime.TimestampMilli()-now)
	}()

	sutil.ResetUpstreamRequestIds(ctx)
	if r := g.RequestFromCtx(ctx); r != nil {
		r.SetCtxVar(consts.ATTEMPT_START_KEY, now)
		r.SetCtxVar(consts.ATTEMPT_INDEX_KEY, r.GetCtxVar(consts.ATTEMPT_INDEX_KEY).Int()+1)
	}

	if mak.RealModel == nil {
		mak.RealModel = new(model.Model)
	}

	if mak.Key == nil {
		mak.Key = new(model.Key)
	}

	if mak.User == nil {
		if mak.User, err = service.User().GetCache(ctx, service.Session().GetUserId(ctx)); err != nil {
			logger.Error(ctx, err)
			return err
		}
	}

	if mak.App == nil {
		if mak.App, err = service.App().GetCache(ctx, service.Session().GetAppId(ctx)); err != nil {
			logger.Error(ctx, err)
			return err
		}
	}

	if mak.AppKey == nil {
		if mak.AppKey, err = service.AppKey().GetCache(ctx, service.Session().GetSecretKey(ctx)); err != nil {
			logger.Error(ctx, err)
			return err
		}
	}

	if mak.Group == nil {

		if !mak.AppKey.IsBindGroup && !mak.App.IsBindGroup {

			if mak.ReqModel, mak.Group, err = service.Group().PickGroupAndModel(ctx, mak.AppKey, mak.Model, mak.User.Groups...); err != nil {
				logger.Error(ctx, err)
				return err
			}

		} else {

			// 绑定分组: 密钥优先于应用; groups 不为空以 groups 为准, 否则兼容旧的单个 group
			ids := BindGroups(mak.App.Group, mak.App.Groups)
			if mak.AppKey.IsBindGroup {
				ids = BindGroups(mak.AppKey.Group, mak.AppKey.Groups)
			}

			if mak.Group, mak.ReqModel, err = mak.pickBindGroup(ctx, ids); err != nil {
				logger.Error(ctx, err)
				return err
			}
		}
	}

	if mak.Group == nil {
		err = errors.ERR_GROUP_IS_NIL
		logger.Error(ctx, err)
		return err
	}

	if !slices.Contains(mak.User.Groups, mak.Group.Id) {
		err = errors.ERR_GROUP_NOT_FOUND
		logger.Error(ctx, err)
		return err
	}

	if mak.Group.Status == 2 {
		err = errors.ERR_GROUP_DISABLED
		logger.Error(ctx, err)
		return err
	}

	if mak.Group.ExpiresAt != 0 && mak.Group.ExpiresAt < gtime.TimestampMilli() {
		err = errors.ERR_GROUP_EXPIRED
		logger.Error(ctx, err)
		return err
	}

	if mak.Group.IsLimitQuota && service.Group().GetCacheQuota(ctx, mak.Group.Id) <= 0 {
		err = errors.ERR_GROUP_INSUFFICIENT_QUOTA
		logger.Error(ctx, err)
		return err
	}

	if len(mak.Group.BillingMethods) == 1 && len(mak.AppKey.BillingMethods) == 1 && mak.Group.BillingMethods[0] != mak.AppKey.BillingMethods[0] {
		err = errors.ERR_UNSUPPORTED_BILLING_METHOD_GROUP
		logger.Error(ctx, err)
		return err
	}

	if mak.ReqModel == nil {
		if mak.ReqModel, err = service.Model().GetModelByGroup(ctx, mak.Model, mak.Group); err != nil {
			logger.Error(ctx, err)
			return err
		}
	}

	if len(mak.Group.BillingMethods) == 1 && len(mak.ReqModel.Pricing.BillingMethods) == 1 && mak.Group.BillingMethods[0] != mak.ReqModel.Pricing.BillingMethods[0] {
		err = errors.ERR_UNSUPPORTED_BILLING_METHOD_MODEL
		logger.Error(ctx, err)
		return err
	}

	if mak.Group != nil && mak.ReqModel != nil {
		if len(mak.App.Models) > 0 && !slices.Contains(mak.App.Models, mak.ReqModel.Id) {
			err = errors.ERR_MODEL_NOT_FOUND
			logger.Info(ctx, err)
			return err
		} else if len(mak.AppKey.Models) > 0 && !slices.Contains(mak.AppKey.Models, mak.ReqModel.Id) {
			err = errors.ERR_MODEL_NOT_FOUND
			logger.Info(ctx, err)
			return err
		}
	}

	if mak.Endpoint != "" {

		service.Session().SaveEndpoint(ctx, mak.Endpoint)

		if len(mak.ReqModel.Endpoints) > 0 && !slices.Contains(mak.ReqModel.Endpoints, mak.Endpoint) {
			err = errors.ERR_UNSUPPORTED_ENDPOINT
			logger.Errorf(ctx, "MAK InitMAK model: %s, unsupported endpoint: %s, supported: %+v", mak.ReqModel.Model, mak.Endpoint, mak.ReqModel.Endpoints)
			return err
		}
	}

	if mak.FallbackModel != nil {
		*mak.RealModel = *mak.FallbackModel
	} else {
		*mak.RealModel = *mak.ReqModel
	}

	if mak.Group != nil && mak.Group.IsEnableForward {
		if mak.RealModel, err = service.Model().GetGroupTargetModel(ctx, mak.Group, mak.RealModel, mak.Messages); err != nil {
			logger.Error(ctx, err)
			return err
		}
	} else if mak.RealModel.IsEnableForward {
		if mak.RealModel, err = service.Model().GetTargetModel(ctx, mak.RealModel, mak.Messages); err != nil {
			logger.Error(ctx, err)
			return err
		}
	}

	mak.Provider = mak.RealModel.ProviderId

	if mak.ModelAgentFilter != nil {
		service.Session().SaveModelAgentFilter(ctx, mak.ModelAgentFilter)
	}

	if mak.Group != nil && mak.Group.IsEnableModelAgent {

		if service.Session().GetModelAgentBillingMethod(ctx) == 0 {
			if useOnceBillingFromMAK(mak) {
				service.Session().SaveModelAgentBillingMethod(ctx, 2)
			} else {
				service.Session().SaveModelAgentBillingMethod(ctx, 1)
			}
		}

		if mak.AgentTotal, mak.ModelAgent, err = service.ModelAgent().PickGroup(g.RequestFromCtx(ctx).GetCtx(), mak.RealModel, mak.Group); err != nil {

			if errors.Is(err, errors.ERR_NO_AVAILABLE_MODEL_AGENT) && service.Session().GetModelAgentBillingMethod(g.RequestFromCtx(ctx).GetCtx()) == 2 && slices.Contains(mak.RealModel.Pricing.BillingMethods, 1) {
				service.Session().SaveModelAgentBillingMethod(ctx, 1)
				mak.AgentTotal, mak.ModelAgent, err = service.ModelAgent().PickGroup(g.RequestFromCtx(ctx).GetCtx(), mak.RealModel, mak.Group)
			}

			if err != nil {
				logger.Error(ctx, err)
				return mak.pinnedError(err)
			}
		}

	} else {

		if mak.FallbackModelAgent != nil {

			if mak.ModelAgentFilter != nil && !mak.ModelAgentFilter(mak.FallbackModelAgent) {
				return errors.ERR_UNSUPPORTED_ENDPOINT
			}

			mak.ModelAgent = mak.FallbackModelAgent
			mak.AgentTotal = 1
		} else {

			if service.Session().GetModelAgentBillingMethod(ctx) == 0 {
				if useOnceBillingFromMAK(mak) {
					service.Session().SaveModelAgentBillingMethod(ctx, 2)
				} else {
					service.Session().SaveModelAgentBillingMethod(ctx, 1)
				}
			}

			if mak.AgentTotal, mak.ModelAgent, err = service.ModelAgent().Pick(g.RequestFromCtx(ctx).GetCtx(), mak.RealModel); err != nil {

				if errors.Is(err, errors.ERR_NO_AVAILABLE_MODEL_AGENT) && service.Session().GetModelAgentBillingMethod(g.RequestFromCtx(ctx).GetCtx()) == 2 && slices.Contains(mak.RealModel.Pricing.BillingMethods, 1) {
					service.Session().SaveModelAgentBillingMethod(ctx, 1)
					mak.AgentTotal, mak.ModelAgent, err = service.ModelAgent().Pick(g.RequestFromCtx(ctx).GetCtx(), mak.RealModel)
				}

				if err != nil {
					logger.Error(ctx, err)

					if mak.RealModel.IsEnableFallback && !mak.IsPinned {

						if mak.RealModel.FallbackConfig.ModelAgent != "" && mak.FallbackModelAgent == nil {
							if mak.FallbackModelAgent, _ = service.ModelAgent().GetFallback(ctx, mak.RealModel); mak.FallbackModelAgent != nil {
								return mak.InitMAK(ctx)
							}
						}

						if mak.RealModel.FallbackConfig.Model != "" && mak.FallbackModel == nil {
							if mak.FallbackModel, _ = service.Model().GetFallbackModel(ctx, mak.RealModel); mak.FallbackModel != nil {
								return mak.InitMAK(ctx)
							}
						}
					}

					return mak.pinnedError(err)
				}
			}
		}
	}

	if mak.ModelAgent == nil {
		return errors.ERR_NO_AVAILABLE_MODEL_AGENT
	}

	mak.Provider = mak.ModelAgent.ProviderId

	// TypeSafe 不是聊天模型, 与其它端点互不兼容, 不能发往对方的渠道
	if (GetProviderCode(ctx, mak.Provider) == sconsts.PROVIDER_TYPESAFE) != (mak.Endpoint == consts.ENDPOINT_TYPESAFE_SYSTEMONE) {
		err = errors.ERR_UNSUPPORTED_ENDPOINT
		logger.Errorf(ctx, "MAK InitMAK model: %s, model agent: %s, unsupported endpoint: %s", mak.Model, mak.ModelAgent.Name, mak.Endpoint)
		return err
	}

	mak.BaseUrl = mak.ModelAgent.BaseUrl
	mak.Path = mak.ModelAgent.Path

	pinnedKeyId := ""
	if mak.binding != nil && IsElevenLabsProvider(ctx, mak.Provider) {
		pinnedKeyId, mak.IsPinned = mak.binding.KeyId, mak.binding.IsPinned
	}

	// PickModelAgent 通过 r.SetCtxVar 设置了会话保持首选密钥等变量,
	// 但 ctx 是调用前的快照, 需要刷新才能读到最新值
	if r := g.RequestFromCtx(ctx); r != nil {
		ctx = r.GetCtx()
	}

	if pinnedKeyId != "" {
		if mak.Key, err = service.ModelAgent().GetAvailableKey(ctx, mak.ModelAgent, pinnedKeyId); err != nil {
			logger.Error(ctx, err)
			return errors.ERR_PINNED_ACCOUNT_UNAVAILABLE
		}
		mak.KeyTotal = 1
	} else if mak.KeyTotal, mak.Key, err = service.ModelAgent().PickKey(ctx, mak.ModelAgent); err != nil {
		logger.Error(ctx, err)

		if mak.IsPinned {
			return errors.ERR_PINNED_ACCOUNT_UNAVAILABLE
		}

		if errors.Is(err, errors.ERR_ALL_MODEL_AGENT_KEY) && service.Session().GetSessionKeepHit(ctx) {

			service.Session().RecordErrorModelAgent(ctx, mak.ModelAgent.Id)

			if sk := service.Session().GetSessionKey(ctx); sk != nil {
				if delErr := service.SessionKeepModelAgent().Delete(ctx, sk, mak.ModelAgent.Id); delErr != nil {
					logger.Error(ctx, delErr)
				}
			}

			service.Session().SaveSessionKeepHit(ctx, false)
			service.Session().SaveSessionKeepPreferredKey(ctx, "")
			mak.ModelAgent = nil

			return mak.InitMAK(ctx)
		}

		service.ModelAgent().RecordError(ctx, mak.RealModel, mak.ModelAgent)

		if errors.Is(err, errors.ERR_NO_AVAILABLE_MODEL_AGENT_KEY) {
			service.ModelAgent().Disabled(ctx, mak.ModelAgent, errors.ERR_NO_AVAILABLE_MODEL_AGENT_KEY.(errors.IFastApiError).ErrMessage())
			return mak.InitMAK(ctx)
		}

		if mak.RealModel.IsEnableFallback {

			if mak.RealModel.FallbackConfig.ModelAgent != "" && mak.RealModel.FallbackConfig.ModelAgent != mak.ModelAgent.Id && mak.FallbackModelAgent == nil {
				if mak.FallbackModelAgent, _ = service.ModelAgent().GetFallback(ctx, mak.RealModel); mak.FallbackModelAgent != nil {
					return mak.InitMAK(ctx)
				}
			}

			if mak.RealModel.FallbackConfig.Model != "" && mak.FallbackModel == nil {
				if mak.FallbackModel, _ = service.Model().GetFallbackModel(ctx, mak.RealModel); mak.FallbackModel != nil {
					return mak.InitMAK(ctx)
				}
			}
		}

		return err
	}

	if err = getRealKey(ctx, mak); err != nil {
		logger.Error(ctx, err)

		// 记录错误次数和禁用
		service.Common().RecordError(ctx, mak.RealModel, mak.Key, mak.ModelAgent)

		isRetry, isDisabled := IsNeedRetry(err)

		if isDisabled {
			// 闭包异步执行, 先取出本次失败的密钥和错误信息: 重试复用 mak, PickKey 会覆盖 mak.Key, 外层 err 也会被覆盖
			disabledKey, disabledErrMsg := mak.Key, err.Error()
			if err := grpool.AddWithRecover(gctx.NeverDone(ctx), func(ctx context.Context) {

				service.ModelAgent().DisabledKey(ctx, disabledKey, disabledErrMsg)

			}, nil); err != nil {
				logger.Error(ctx, err)
			}
		}

		if isRetry {
			if IsMaxRetry(mak.AgentTotal, len(retry)) {
				return err
			}
			return mak.InitMAK(ctx, append(retry, 1)...)
		}

		return err
	}

	mak.Passthrough = GetEffectivePassthrough(ctx, mak.ReqModel, mak.ModelAgent)

	// 关闭推理: 与数据透传一致, 模型和模型代理同时开启才生效
	mak.DisableReasoning = mak.ReqModel != nil && mak.ModelAgent != nil && mak.ReqModel.IsDisableReasoning && mak.ModelAgent.IsDisableReasoning

	return nil
}

// 锁定上游账号时, 没有可用的模型代理统一返回账号不可用
func (mak *MAK) pinnedError(err error) error {
	if mak.IsPinned {
		return errors.ERR_PINNED_ACCOUNT_UNAVAILABLE
	}
	return err
}

func getRealKey(ctx context.Context, mak *MAK) error {

	provider := mak.RealModel.ProviderId

	if mak.ModelAgent != nil {
		provider = mak.ModelAgent.ProviderId
	}

	providerCode := GetProviderCode(ctx, provider)

	if providerCode == sconsts.PROVIDER_GCP_CLAUDE || providerCode == sconsts.PROVIDER_GCP_GEMINI {

		projectId, key, err := getGcpToken(ctx, mak.Key, config.Cfg.Http.ProxyUrl)
		if err != nil {
			logger.Error(ctx, err)
			return err
		}

		mak.RealKey = key

		if mak.ModelAgent != nil && mak.ModelAgent.IsEnableModelReplace {
			for i, replaceModel := range mak.ModelAgent.ReplaceModels {
				if replaceModel == mak.RealModel.Model {
					logger.Infof(ctx, "getRealKey mak.RealModel.Model: %s replaced %s", mak.RealModel.Model, mak.ModelAgent.TargetModels[i])
					mak.RealModel.Model = mak.ModelAgent.TargetModels[i]
					break
				}
			}
		}

		mak.Path = fmt.Sprintf(mak.Path, projectId, mak.RealModel.Model)

	} else if providerCode == sconsts.PROVIDER_BAIDU {
		mak.RealKey = getBaiduToken(ctx, mak.Key.Key, mak.BaseUrl, config.Cfg.Http.ProxyUrl)
	} else {
		mak.RealKey = mak.Key.Key
	}

	return nil
}

func useOnceBillingFromMAK(mak *MAK) bool {

	var (
		billingItems                []string
		groupMethods, appKeyMethods []int
	)

	if mak.ReqModel != nil {
		billingItems = mak.ReqModel.Pricing.BillingItems
	}

	if mak.Group != nil {
		groupMethods = mak.Group.BillingMethods
	}

	if mak.AppKey != nil {
		appKeyMethods = mak.AppKey.BillingMethods
	}

	_, billOnce := onceBillingFlags(billingItems, groupMethods, appKeyMethods)

	return billOnce
}
