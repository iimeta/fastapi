package typesafe

import (
	"context"
	"slices"

	"github.com/gogf/gf/v2/container/gset"
	"github.com/gogf/gf/v2/os/gtime"
	sconsts "github.com/iimeta/fastapi-sdk/v2/consts"
	"github.com/iimeta/fastapi/v2/internal/consts"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	"github.com/iimeta/fastapi/v2/internal/model"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/logger"
)

// 模型列表, 与鉴权(InitMAK)逻辑保持一致, 只返回当前密钥可以请求的 TypeSafe 模型
// 分组和模型的过滤条件与 /v1/models 相同, 修改时需同步
func (s *sTypeSafe) Models(ctx context.Context) (*model.TypeSafeModelsRes, error) {

	user := service.Session().GetUser(ctx)

	app, err := service.App().GetCache(ctx, service.Session().GetAppId(ctx))
	if err != nil {
		logger.Error(ctx, err)
		return nil, err
	}

	appKey, err := service.AppKey().GetCache(ctx, service.Session().GetSecretKey(ctx))
	if err != nil {
		logger.Error(ctx, err)
		return nil, err
	}

	groupIds := user.Groups
	if appKey.IsBindGroup {
		groupIds = common.BindGroups(appKey.Group, appKey.Groups)
	} else if app.IsBindGroup {
		groupIds = common.BindGroups(app.Group, app.Groups)
	}

	response := &model.TypeSafeModelsRes{Models: []model.TypeSafeModel{}}

	if len(groupIds) == 0 {
		return response, nil
	}

	groups, err := service.Group().GetCacheList(ctx, groupIds...)
	if err != nil {
		if errors.Is(err, errors.ERR_GROUP_IS_NIL) {
			return response, nil
		}
		logger.Error(ctx, err)
		return nil, err
	}

	now := gtime.TimestampMilli()
	names := gset.NewStrSet()

	for _, group := range groups {

		if !slices.Contains(user.Groups, group.Id) || group.Status != 1 || (group.ExpiresAt != 0 && group.ExpiresAt < now) || len(group.Models) == 0 {
			continue
		}

		if len(group.BillingMethods) == 1 && len(appKey.BillingMethods) == 1 && group.BillingMethods[0] != appKey.BillingMethods[0] {
			continue
		}

		models, err := service.Model().GetCacheList(ctx, group.Models...)
		if err != nil || len(models) != len(group.Models) {
			if models, err = service.Model().GetModelListAndSaveCacheList(ctx, group.Models); err != nil {
				logger.Error(ctx, err)
				return nil, err
			}
		}

		for _, m := range models {

			if m.Status != 1 || common.GetProviderCode(ctx, m.ProviderId) != sconsts.PROVIDER_TYPESAFE {
				continue
			}

			if len(m.Endpoints) > 0 && !slices.Contains(m.Endpoints, consts.ENDPOINT_TYPESAFE_SYSTEMONE) {
				continue
			}

			if len(group.BillingMethods) == 1 && len(m.Pricing.BillingMethods) == 1 && group.BillingMethods[0] != m.Pricing.BillingMethods[0] {
				continue
			}

			if (len(app.Models) > 0 && !slices.Contains(app.Models, m.Id)) || (len(appKey.Models) > 0 && !slices.Contains(appKey.Models, m.Id)) {
				continue
			}

			if !names.AddIfNotExist(m.Model) {
				continue
			}

			// 后台没有模型发布日期, 用模型的创建日期代替
			response.Models = append(response.Models, model.TypeSafeModel{
				Name:        m.Model,
				Description: m.Remark,
				ReleaseDate: gtime.NewFromTimeStamp(m.CreatedAt).Format("Y-m-d"),
			})
		}
	}

	return response, nil
}
