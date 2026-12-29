package sand

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/gogf/gf/v2/encoding/gjson"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/net/gtrace"
	"github.com/gogf/gf/v2/os/gctx"
	"github.com/gogf/gf/v2/os/grpool"
	"github.com/gogf/gf/v2/os/gtime"
	"github.com/gogf/gf/v2/util/gconv"
	sconsts "github.com/iimeta/fastapi-sdk/v2/consts"
	serrors "github.com/iimeta/fastapi-sdk/v2/errors"
	ssand "github.com/iimeta/fastapi-sdk/v2/sand"
	"github.com/iimeta/fastapi/v2/internal/config"
	"github.com/iimeta/fastapi/v2/internal/consts"
	"github.com/iimeta/fastapi/v2/internal/dao"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	"github.com/iimeta/fastapi/v2/internal/model"
	"github.com/iimeta/fastapi/v2/internal/model/do"
	"github.com/iimeta/fastapi/v2/internal/model/entity"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/logger"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// AssetUpload 上传素材, 返回网关素材号. 素材接口没有模型参数, 用请求头 X-Model 指定模型,
// 没有指定时使用当前密钥可用的第一个 Sand.ai 模型的渠道; 之后引用该素材的任务固定使用这个渠道
func (s *sSand) AssetUpload(ctx context.Context, request *ghttp.Request) (responseBytes []byte, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sSand AssetUpload time: %d", gtime.TimestampMilli()-now)
	}()

	var (
		mak     *common.MAK
		assetId string
	)

	defer func() {
		logAsset(ctx, now, mak, consts.ACTION_UPLOAD, assetId, responseBytes, err)
	}()

	if mak, err = pickAssetChannel(ctx, request.Header.Get("X-Model")); err != nil {
		logger.Error(ctx, err)
		return nil, err
	}

	var (
		body     = request.GetBody()
		adapter  = common.NewSandAdapter(ctx, sconsts.PROVIDER_SAND, mak.BaseUrl, mak.RealKey, upstreamHeader(request), config.Cfg.Base.LongTimeout*time.Second)
		upstream []byte
	)

	// 重复上传会产生不同的素材, 失败时由客户端决定是否重试
	err = common.WithSandLimit(ctx, mak.ModelAgent.Id, common.SAND_LIMIT_UPLOAD, func() (err error) {
		upstream, err = adapter.AssetUpload(gctx.NeverDone(ctx), body)
		return err
	})
	if err != nil {

		logger.Error(ctx, err)

		if _, isDisabled := common.IsNeedRetry(err); isDisabled {
			disabledErrMsg := err.Error()
			if err := grpool.AddWithRecover(gctx.NeverDone(ctx), func(ctx context.Context) {
				service.ModelAgent().DisabledKey(ctx, mak.Key, disabledErrMsg)
			}, nil); err != nil {
				logger.Error(ctx, err)
			}
		}

		return nil, err
	}

	res := struct {
		Id json.Number `json:"id"`
	}{}
	if e := json.Unmarshal(upstream, &res); e != nil || !assetIdRegexp.MatchString(res.Id.String()) {
		logger.Errorf(ctx, "sSand AssetUpload invalid upstream response: %s, error: %v", upstream, e)
		err = errors.NewError(502, "invalid_upstream_response", "The upstream response does not contain an asset id.", "server_error", nil)
		return nil, err
	}

	id := newAssetId()

	if _, err = dao.SandAsset.Insert(gctx.NeverDone(ctx), do.SandAsset{
		Id:           strconv.FormatInt(id, 10),
		TraceId:      gtrace.GetTraceID(ctx),
		UserId:       service.Session().GetUserId(ctx),
		AppId:        service.Session().GetAppId(ctx),
		Model:        mak.ReqModel.Model,
		UpstreamId:   res.Id.String(),
		Bytes:        len(body),
		ModelAgentId: mak.ModelAgent.Id,
		ModelAgent: &do.ModelAgent{
			ProviderId: mak.ModelAgent.ProviderId,
			Name:       mak.ModelAgent.Name,
			BaseUrl:    mak.ModelAgent.BaseUrl,
			Path:       mak.ModelAgent.Path,
		},
		Key:     mak.RealKey,
		Rid:     service.Session().GetRid(ctx),
		Creator: service.Session().GetSecretKey(ctx),
	}); err != nil {
		logger.Errorf(ctx, "sSand AssetUpload save asset failed, upstream id: %s, error: %v", res.Id, err)
		return nil, err
	}

	assetId = strconv.FormatInt(id, 10)

	return convAssetRes(upstream, assetId), nil
}

// AssetRetrieve 查询素材, 每次查询都会得到新的链接
func (s *sSand) AssetRetrieve(ctx context.Context, assetId string) (responseBytes []byte, err error) {
	return s.callAsset(ctx, consts.ACTION_RETRIEVE, assetId, func(adapter *ssand.Sand, upstreamId string) ([]byte, error) {
		return adapter.AssetRetrieve(ctx, upstreamId)
	})
}

// AssetDelete 删除素材, 之后不能再引用
func (s *sSand) AssetDelete(ctx context.Context, assetId string) (responseBytes []byte, err error) {

	responseBytes, err = s.callAsset(ctx, consts.ACTION_DELETE, assetId, func(adapter *ssand.Sand, upstreamId string) ([]byte, error) {
		return adapter.AssetDelete(gctx.NeverDone(ctx), upstreamId)
	})

	// 上游已不存在的素材也不能再引用
	upstream := &serrors.UpstreamError{}
	if err == nil || errors.As(err, &upstream) && upstream.HttpStatusCode == http.StatusNotFound {
		if _, e := dao.SandAsset.DeleteById(gctx.NeverDone(ctx), assetId); e != nil {
			logger.Error(ctx, e)
			return nil, e
		}
	}

	return responseBytes, err
}

func (s *sSand) callAsset(ctx context.Context, action, assetId string, call func(adapter *ssand.Sand, upstreamId string) ([]byte, error)) (responseBytes []byte, err error) {

	now := gtime.TimestampMilli()
	defer func() {
		logger.Debugf(ctx, "sSand callAsset %s time: %d", action, gtime.TimestampMilli()-now)
	}()

	mak := &common.MAK{}

	defer func() {
		logAsset(ctx, now, mak, action, assetId, responseBytes, err)
	}()

	if !assetIdRegexp.MatchString(assetId) {
		return nil, &common.VideoNativeError{Status: http.StatusBadRequest, Code: "00003", Message: "Invalid asset id."}
	}

	asset, err := findAsset(ctx, assetId)
	if err != nil {
		logger.Error(ctx, err)
		return nil, err
	}

	task := &entity.TaskVideo{Model: asset.Model, ProviderCode: sconsts.PROVIDER_SAND, ModelAgentId: asset.ModelAgentId, ModelAgent: asset.ModelAgent, Key: asset.Key}
	mak.InitTaskMAK(ctx, task)

	adapter := common.NewSandAdapter(ctx, sconsts.PROVIDER_SAND, asset.ModelAgent.BaseUrl, asset.Key, nil, config.Cfg.Base.ShortTimeout*time.Second)

	if err = common.WithSandLimit(ctx, asset.ModelAgentId, common.SAND_LIMIT_ASSET, func() (err error) {
		responseBytes, err = call(adapter, asset.UpstreamId)
		return err
	}); err != nil {
		logger.Error(ctx, err)
		common.MaskSandAsset(err, asset.UpstreamId, assetId)
		return nil, err
	}

	return convAssetRes(responseBytes, assetId), nil
}

// 只能使用当前密钥上传的素材, 别人的素材与不存在的素材返回相同的错误
func findAsset(ctx context.Context, assetId string) (*entity.SandAsset, error) {

	asset, err := dao.SandAsset.FindOne(ctx, bson.M{"_id": assetId, "creator": service.Session().GetSecretKey(ctx)})
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, errors.NewError(http.StatusNotFound, consts.VIDEO_TASK_NOT_FOUND, "Asset "+strconv.Quote(assetId)+" not found.", "invalid_request_error", nil)
		}
		return nil, err
	}

	return asset, nil
}

// 与官方一样是正整数, 不超过 2^53, 避免客户端用浮点数解析时丢失精度
func newAssetId() int64 {
	return 1000000000000000 + rand.Int64N(8000000000000000)
}

// 只替换素材号, 其余字段原样返回
func convAssetRes(upstream []byte, assetId string) []byte {

	fields := make(map[string]json.RawMessage)
	if err := json.Unmarshal(upstream, &fields); err != nil || fields == nil {
		fields = make(map[string]json.RawMessage)
	}

	fields["id"] = json.RawMessage(assetId)

	return gjson.MustEncode(fields)
}

// 按模型选择渠道, 权限、分组、额度等检查与创建任务一致
func pickAssetChannel(ctx context.Context, modelName string) (mak *common.MAK, err error) {

	models := []string{modelName}
	if modelName == "" {
		if models, err = listSandModels(ctx); err != nil {
			return nil, err
		}
	}

	err = errors.ERR_MODEL_NOT_FOUND

	for _, name := range models {

		mak = &common.MAK{Model: name, Endpoint: consts.ENDPOINT_VIDEO_GENERATIONS}

		if err = mak.InitMAK(ctx); err != nil {
			logger.Error(ctx, err)
			continue
		}

		if common.GetProviderCode(ctx, mak.Provider) == sconsts.PROVIDER_SAND {
			return mak, nil
		}

		err = errors.ERR_UNSUPPORTED_ENDPOINT
	}

	return nil, err
}

// 当前密钥可用的 Sand.ai 视频模型, 按分组中的顺序. 是否真的可用由 InitMAK 检查
func listSandModels(ctx context.Context) (names []string, err error) {

	app, err := service.App().GetCache(ctx, service.Session().GetAppId(ctx))
	if err != nil {
		return nil, err
	}

	appKey, err := service.AppKey().GetCache(ctx, service.Session().GetSecretKey(ctx))
	if err != nil {
		return nil, err
	}

	groupIds := service.Session().GetUser(ctx).Groups
	if appKey.IsBindGroup {
		groupIds = common.BindGroups(appKey.Group, appKey.Groups)
	} else if app.IsBindGroup {
		groupIds = common.BindGroups(app.Group, app.Groups)
	}

	if len(groupIds) == 0 {
		return nil, nil
	}

	groups, err := service.Group().GetCacheList(ctx, groupIds...)
	if err != nil {
		return nil, err
	}

	for _, group := range groups {

		if len(group.Models) == 0 {
			continue
		}

		models, err := service.Model().GetCacheList(ctx, group.Models...)
		if err != nil || len(models) != len(group.Models) {
			if models, err = service.Model().GetModelListAndSaveCacheList(ctx, group.Models); err != nil {
				return nil, err
			}
		}

		for _, m := range models {
			if m.Status == 1 && m.Type == 8 && common.GetProviderCode(ctx, m.ProviderId) == sconsts.PROVIDER_SAND && !slices.Contains(names, m.Model) {
				names = append(names, m.Model)
			}
		}
	}

	return names, nil
}

// 素材接口官方不收费, 只记录日志
func logAsset(ctx context.Context, now int64, mak *common.MAK, action, assetId string, responseBytes []byte, err error) {

	if mak == nil || mak.ReqModel == nil || mak.RealModel == nil {
		return
	}

	totalTime := gtime.TimestampMilli() - now

	if err := grpool.Add(gctx.NeverDone(ctx), func(ctx context.Context) {
		service.Log().File(ctx, model.LogFile{
			ReqModel:   mak.ReqModel,
			RealModel:  mak.RealModel,
			ModelAgent: mak.ModelAgent,
			Key:        mak.Key,
			FileReq:    &model.FileReq{Action: action, RequestData: map[string]any{"asset_id": assetId}},
			FileRes: &model.FileRes{
				FileId:       assetId,
				ResponseData: gconv.Map(responseBytes),
				Error:        err,
				TotalTime:    totalTime,
				EnterTime:    now,
			},
		})
	}); err != nil {
		logger.Error(ctx, err)
	}
}
