package app

import (
	"context"

	"github.com/gogf/gf/v2/encoding/gjson"
	"github.com/gogf/gf/v2/os/gtime"
	"github.com/iimeta/fastapi-sdk/v2/mask"
	"github.com/iimeta/fastapi/v2/internal/consts"
	"github.com/iimeta/fastapi/v2/internal/dao"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/internal/model"
	"github.com/iimeta/fastapi/v2/internal/model/entity"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/cache"
	"github.com/iimeta/fastapi/v2/utility/logger"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type sApp struct {
	appCache      *cache.Cache // [appId]App
	appQuotaCache *cache.Cache // [appId]Quota
}

func init() {
	service.RegisterApp(New())
}

func New() service.IApp {
	return &sApp{
		appCache:      cache.New(),
		appQuotaCache: cache.New(),
	}
}

// 根据应用ID获取应用信息
func (s *sApp) GetByAppId(ctx context.Context, appId int) (*model.App, error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sApp GetByAppId time: %d", gtime.TimestampMilli()-now)
	}()

	app, err := dao.App.FindOne(ctx, bson.M{"app_id": appId, "status": 1})
	if err != nil {
		logger.Error(ctx, err)
		return nil, err
	}

	return &model.App{
		Id:             app.Id,
		UserId:         app.UserId,
		AppId:          app.AppId,
		Name:           app.Name,
		Models:         app.Models,
		IsLimitQuota:   app.IsLimitQuota,
		Quota:          app.Quota,
		UsedQuota:      app.UsedQuota,
		QuotaExpiresAt: app.QuotaExpiresAt,
		IsBindGroup:    app.IsBindGroup,
		Group:          app.Group,
		Groups:         app.Groups,
		IpWhitelist:    app.IpWhitelist,
		IpBlacklist:    app.IpBlacklist,
		Remark:         app.Remark,
		Status:         app.Status,
		Rid:            app.Rid,
	}, nil
}

// 应用列表
func (s *sApp) List(ctx context.Context) ([]*model.App, error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sApp List time: %d", gtime.TimestampMilli()-now)
	}()

	filter := bson.M{}

	results, err := dao.App.Find(ctx, filter, &dao.FindOptions{SortFields: []string{"status", "-updated_at"}})
	if err != nil {
		logger.Error(ctx, err)
		return nil, err
	}

	items := make([]*model.App, 0)
	for _, result := range results {
		items = append(items, &model.App{
			Id:             result.Id,
			UserId:         result.UserId,
			AppId:          result.AppId,
			Name:           result.Name,
			Models:         result.Models,
			IsLimitQuota:   result.IsLimitQuota,
			Quota:          result.Quota,
			UsedQuota:      result.UsedQuota,
			QuotaExpiresAt: result.QuotaExpiresAt,
			IsBindGroup:    result.IsBindGroup,
			Group:          result.Group,
			Groups:         result.Groups,
			IpWhitelist:    result.IpWhitelist,
			IpBlacklist:    result.IpBlacklist,
			Remark:         result.Remark,
			Status:         result.Status,
			Rid:            result.Rid,
		})
	}

	return items, nil
}

// 应用花费额度
func (s *sApp) SpendQuota(ctx context.Context, appId, spendQuota, currentQuota int) error {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sApp SpendQuota time: %d", gtime.TimestampMilli()-now)
	}()

	if err := dao.App.UpdateOne(ctx, bson.M{"app_id": appId}, bson.M{
		"$inc": bson.M{
			"quota":      -spendQuota,
			"used_quota": spendQuota,
		},
	}); err != nil {
		logger.Error(ctx, err)
		return err
	}

	if err := s.SaveCacheQuota(ctx, appId, currentQuota); err != nil {
		logger.Error(ctx, err)
	}

	return nil
}

// 应用已用额度
func (s *sApp) UsedQuota(ctx context.Context, appId, quota int) error {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sApp UsedQuota time: %d", gtime.TimestampMilli()-now)
	}()

	if err := dao.App.UpdateOne(ctx, bson.M{"app_id": appId}, bson.M{
		"$inc": bson.M{
			"used_quota": quota,
		},
	}); err != nil {
		logger.Error(ctx, err)
		return err
	}

	return nil
}

// 保存应用额度到缓存
func (s *sApp) SaveCacheQuota(ctx context.Context, appId, quota int) error {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sApp SaveCacheQuota time: %d", gtime.TimestampMilli()-now)
	}()

	if err := s.appQuotaCache.Set(ctx, appId, quota, 0); err != nil {
		logger.Error(ctx, err)
		return err
	}

	return nil
}

// 获取缓存中的应用额度
func (s *sApp) GetCacheQuota(ctx context.Context, appId int) int {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sApp GetCacheQuota time: %d", gtime.TimestampMilli()-now)
	}()

	if appQuotaValue := s.appQuotaCache.GetVal(ctx, appId); appQuotaValue != nil {
		return appQuotaValue.(int)
	}

	return 0
}

// 保存应用信息到缓存
func (s *sApp) SaveCache(ctx context.Context, app *model.App) error {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sApp SaveCache time: %d", gtime.TimestampMilli()-now)
	}()

	if app == nil {
		return errors.New("app is nil")
	}

	service.Session().SaveApp(ctx, app)

	if err := s.appCache.Set(ctx, app.AppId, app, 0); err != nil {
		logger.Error(ctx, err)
		return err
	}

	if err := s.appQuotaCache.Set(ctx, app.AppId, app.Quota, 0); err != nil {
		logger.Error(ctx, err)
		return err
	}

	return nil
}

// 获取缓存中的应用信息
func (s *sApp) GetCache(ctx context.Context, appId int) (*model.App, error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sApp GetCache time: %d", gtime.TimestampMilli()-now)
	}()

	if app := service.Session().GetApp(ctx); app != nil {
		return app, nil
	}

	if appCacheValue := s.appCache.GetVal(ctx, appId); appCacheValue != nil {
		app := appCacheValue.(*model.App)
		service.Session().SaveApp(ctx, app)
		return app, nil
	}

	return nil, errors.New("app is nil")
}

// 更新缓存中的应用信息
func (s *sApp) UpdateCache(ctx context.Context, app *entity.App) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sApp UpdateCache time: %d", gtime.TimestampMilli()-now)
	}()

	if err := s.SaveCache(ctx, &model.App{
		Id:             app.Id,
		UserId:         app.UserId,
		AppId:          app.AppId,
		Name:           app.Name,
		Models:         app.Models,
		IsLimitQuota:   app.IsLimitQuota,
		Quota:          app.Quota,
		UsedQuota:      app.UsedQuota,
		QuotaExpiresAt: app.QuotaExpiresAt,
		IsBindGroup:    app.IsBindGroup,
		Group:          app.Group,
		Groups:         app.Groups,
		IpWhitelist:    app.IpWhitelist,
		IpBlacklist:    app.IpBlacklist,
		Status:         app.Status,
		Rid:            app.Rid,
	}); err != nil {
		logger.Error(ctx, err)
	}
}

// 移除缓存中的应用信息
func (s *sApp) RemoveCache(ctx context.Context, appId int) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sApp RemoveCache time: %d", gtime.TimestampMilli()-now)
	}()

	if _, err := s.appCache.Remove(ctx, appId); err != nil {
		logger.Error(ctx, err)
	}

	if _, err := s.appQuotaCache.Remove(ctx, appId); err != nil {
		logger.Error(ctx, err)
	}
}

// 变更订阅
func (s *sApp) Subscribe(ctx context.Context, msg string) error {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sApp Subscribe time: %d", gtime.TimestampMilli()-now)
	}()

	message := new(model.SubMessage)
	if err := gjson.Unmarshal([]byte(msg), &message); err != nil {
		logger.Error(ctx, err)
		return err
	}
	logger.Infof(ctx, "sApp Subscribe: %s", mask.JSON(message))

	var app *entity.App
	switch message.Action {
	case consts.ACTION_UPDATE, consts.ACTION_STATUS, consts.ACTION_MODELS:

		if err := gjson.Unmarshal(gjson.MustEncode(message.NewData), &app); err != nil {
			logger.Error(ctx, err)
			return err
		}

		s.UpdateCache(ctx, app)

	case consts.ACTION_DELETE:

		if err := gjson.Unmarshal(gjson.MustEncode(message.OldData), &app); err != nil {
			logger.Error(ctx, err)
			return err
		}

		s.RemoveCache(ctx, app.AppId)
	}

	return nil
}
