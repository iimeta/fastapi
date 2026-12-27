package dashboard

import (
	"context"
	"slices"

	"github.com/gogf/gf/v2/container/gset"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/os/gtime"
	"github.com/gogf/gf/v2/text/gstr"
	"github.com/gogf/gf/v2/util/gconv"
	"github.com/iimeta/fastapi/v2/api/dashboard/v1"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	"github.com/iimeta/fastapi/v2/internal/model"
	"github.com/iimeta/fastapi/v2/internal/service"
)

// 模型列表, 与鉴权(InitMAK)逻辑保持一致, 只返回当前密钥实际可以请求的模型
func (c *ControllerV1) Models(ctx context.Context, req *v1.ModelsReq) (res *v1.ModelsRes, err error) {

	user := service.Session().GetUser(ctx)

	app, err := service.App().GetCache(ctx, service.Session().GetAppId(ctx))
	if err != nil {
		return nil, err
	}

	appKey, err := service.AppKey().GetCache(ctx, service.Session().GetSecretKey(ctx))
	if err != nil {
		return nil, err
	}

	// 分组: 密钥绑定分组优先于应用绑定分组, 都未绑定时用用户的分组
	groupIds := user.Groups
	if appKey.IsBindGroup {
		groupIds = common.BindGroups(appKey.Group, appKey.Groups)
	} else if app.IsBindGroup {
		groupIds = common.BindGroups(app.Group, app.Groups)
	}

	modelsRes := &model.DashboardModelsRes{
		Object: "list",
		Data:   []model.DashboardModelsData{},
	}

	var groups []*model.Group
	if len(groupIds) > 0 {
		if groups, err = service.Group().GetCacheList(ctx, groupIds...); err != nil {
			if !errors.Is(err, errors.ERR_GROUP_IS_NIL) {
				return nil, err
			}
			// 一个分组都找不到时返回空列表, 不作为错误; 必须清空, 否则 err 是命名返回值, 末尾的裸 return 会把它带出去
			err = nil
		}
	}

	now := gtime.TimestampMilli()
	ids := gset.NewStrSet()

	// 官方原生请求返回 ElevenLabs 格式, 其余客户端保持 OpenAI 格式
	isElevenLabs := common.IsElevenLabsNative(g.RequestFromCtx(ctx))
	elevenLabsModels := make([]*model.Model, 0)

	for _, group := range groups {

		// 分组检查项与鉴权一致: 用户有此分组、未禁用、未过期、计费方式与密钥匹配; 额度会变化, 不在此过滤
		if !slices.Contains(user.Groups, group.Id) || group.Status != 1 || (group.ExpiresAt != 0 && group.ExpiresAt < now) {
			continue
		}

		if len(group.BillingMethods) == 1 && len(appKey.BillingMethods) == 1 && group.BillingMethods[0] != appKey.BillingMethods[0] {
			continue
		}

		if len(group.Models) == 0 {
			continue
		}

		// 与 GetModelByGroup 一致: 缓存不全时回库加载
		models, err := service.Model().GetCacheList(ctx, group.Models...)
		if err != nil || len(models) != len(group.Models) {
			if models, err = service.Model().GetModelListAndSaveCacheList(ctx, group.Models); err != nil {
				return nil, err
			}
		}

		for _, m := range models {

			if m.Status != 1 {
				continue
			}

			if len(group.BillingMethods) == 1 && len(m.Pricing.BillingMethods) == 1 && group.BillingMethods[0] != m.Pricing.BillingMethods[0] {
				continue
			}

			// 模型权限: 应用和密钥设置了的, 都要包含
			if len(app.Models) > 0 && !slices.Contains(app.Models, m.Id) {
				continue
			}

			if len(appKey.Models) > 0 && !slices.Contains(appKey.Models, m.Id) {
				continue
			}

			if !ids.AddIfNotExist(m.Model) {
				continue
			}

			if isElevenLabs {
				elevenLabsModels = append(elevenLabsModels, m)
				continue
			}

			provider, err := service.Provider().GetCache(ctx, m.ProviderId)
			if err != nil {
				return nil, err
			}

			modelsData := model.DashboardModelsData{
				Id:      m.Model,
				Object:  "model",
				OwnedBy: gstr.ToLower(provider.Code),
				Created: gconv.Int(m.CreatedAt / 1000),
				Root:    m.Model,
				Permission: []model.Permission{{
					Id:                "modelperm-" + m.Model,
					Object:            "model_permission",
					Created:           gconv.Int(m.CreatedAt / 1000),
					AllowCreateEngine: true,
					AllowSampling:     true,
					AllowLogprobs:     true,
					AllowView:         true,
					Organization:      "*",
				}},
			}

			if req.IsFastAPI {
				modelsData.FastAPI = &model.FastAPI{
					Provider: provider.Name,
					Code:     provider.Code,
					Model:    m.Model,
					Type:     m.Type,
					Pricing:  m.Pricing,
					Remark:   m.Remark,
				}
			}

			modelsRes.Data = append(modelsRes.Data, modelsData)
		}
	}

	if isElevenLabs {
		g.RequestFromCtx(ctx).Response.WriteJson(service.ElevenLabs().Models(ctx, elevenLabsModels))
		return
	}

	g.RequestFromCtx(ctx).Response.WriteJson(modelsRes)

	return
}
