package common

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/net/gtrace"
	"github.com/gogf/gf/v2/util/gconv"
	sconsts "github.com/iimeta/fastapi-sdk/v2/consts"
	"github.com/iimeta/fastapi-sdk/v2/elevenlabs"
	"github.com/iimeta/fastapi/v2/internal/consts"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/internal/model"
	mcommon "github.com/iimeta/fastapi/v2/internal/model/common"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/logger"
	"github.com/iimeta/fastapi/v2/utility/redis"
	"github.com/iimeta/fastapi/v2/utility/util"
)

const (
	elevenLabsNativeKey  = "elevenlabs_native"
	elevenLabsRequestTtl = 30 * 60 // 官方 request_id 的有效时间, 单位: 秒
)

// 返回给客户端的上游响应头, 其余按响应头透传配置处理
var elevenLabsHeaders = []string{
	"Content-Type", "Content-Disposition", "Character-Cost", "Request-Id", "X-Trace-Id", "X-Region", "History-Item-Id",
	"Current-Concurrent-Requests", "Maximum-Concurrent-Requests", "Retry-After",
}

// 标记为官方原生请求, 错误按官方格式返回
func SetElevenLabsNative(r *ghttp.Request) {
	r.SetCtxVar(elevenLabsNativeKey, true)
}

func IsElevenLabsNative(r *ghttp.Request) bool {
	return r != nil && r.GetCtxVar(elevenLabsNativeKey).Bool()
}

func IsElevenLabsProvider(ctx context.Context, providerId string) bool {
	return providerId != "" && GetProviderCode(ctx, providerId) == sconsts.PROVIDER_ELEVENLABS
}

// 按请求引用的上游资源限定模型代理和密钥
//
//	isNative: 官方原生请求只能使用 ElevenLabs 的模型代理; OpenAI 格式的请求可以使用其它提供商的模型代理
func (mak *MAK) BindElevenLabs(ctx context.Context, binding mcommon.ElevenLabsBinding, isNative bool) {

	// OpenAI 格式的请求可能选中其它提供商, 选中 ElevenLabs 后才锁定账号
	mak.binding = &binding
	mak.IsPinned = isNative && binding.IsPinned

	if !isNative && len(binding.ModelAgents) == 0 {
		return
	}

	mak.ModelAgentFilter = func(modelAgent *model.ModelAgent) bool {

		if !IsElevenLabsProvider(ctx, modelAgent.ProviderId) {
			return !isNative
		}

		return len(binding.ModelAgents) == 0 || slices.Contains(binding.ModelAgents, modelAgent.Id)
	}
}

// 核对所需的计费项已配置, 避免悄悄免费
func CheckAudioPricing(ctx context.Context, mak *MAK, unit string) error {

	pricing := mak.ReqModel.Pricing

	var groupMethods, appKeyMethods []int
	if mak.Group != nil {
		groupMethods = mak.Group.BillingMethods
	}
	if mak.AppKey != nil {
		appKeyMethods = mak.AppKey.BillingMethods
	}

	if _, billOnce := onceBillingFlags(pricing.BillingItems, groupMethods, appKeyMethods); billOnce && slices.Contains(pricing.BillingItems, "once") && pricing.Once != nil {
		return nil
	}

	if slices.Contains(pricing.BillingItems, "audio") && pricing.Audio != nil {
		if (unit == mcommon.AUDIO_UNIT_CHARACTER && pricing.Audio.InputRatio > 0) || (unit == mcommon.AUDIO_UNIT_SECOND && pricing.Audio.OutputRatio > 0) {
			return nil
		}
	}

	logger.Errorf(ctx, "CheckAudioPricing model: %s, audio pricing of unit %s is not configured", mak.ReqModel.Model, unit)

	return elevenlabs.NewLocalError(http.StatusForbidden, "pricing_not_configured", "Pricing for this model is not configured, please contact the administrator.", "model_id")
}

// 记录错误次数和禁用. ElevenLabs 只有渠道自身的问题才计入, 限流只在本次请求内避开
func RecordError(ctx context.Context, mak *MAK, err error) {

	e := &elevenlabs.Error{}
	if !errors.As(err, &e) {
		service.Common().RecordError(ctx, mak.RealModel, mak.Key, mak.ModelAgent)
		return
	}

	if e.HttpStatusCode == http.StatusTooManyRequests {

		service.Session().RecordErrorModelAgent(ctx, mak.ModelAgent.Id)
		service.Session().RecordErrorKey(ctx, mak.Key.Id)

		if e.IsRetryable() {
			select {
			case <-ctx.Done():
			case <-time.After(300 * time.Millisecond):
			}
		}

		return
	}

	if e.IsAccountError() || e.HttpStatusCode == http.StatusForbidden || (!e.IsLocal && e.HttpStatusCode >= http.StatusInternalServerError) {
		service.Common().RecordError(ctx, mak.RealModel, mak.Key, mak.ModelAgent)
	}
}

// 锁定上游账号的请求不换渠道重试
func PinError(mak *MAK, err error) error {

	e := &elevenlabs.Error{}
	if mak.IsPinned && errors.As(err, &e) && !e.IsLocal {
		e.IsPinned = true
	}

	return err
}

// 记录 request_id 所属的上游账号, 供后续请求用 previous_request_ids / next_request_ids 引用
func SaveElevenLabsRequest(ctx context.Context, mak *MAK, requestId string) {

	if requestId == "" || mak.ModelAgent == nil || mak.Key == nil {
		return
	}

	key := fmt.Sprintf(consts.ELEVENLABS_REQUEST_KEY, service.Session().GetUserId(ctx), requestId)
	if err := redis.SetEX(ctx, key, mak.ModelAgent.Id+":"+mak.Key.Id, elevenLabsRequestTtl); err != nil {
		logger.Error(ctx, err)
	}
}

// 查询 request_id 所属的上游账号, 不属于当前用户或已过期时返回 false
func GetElevenLabsRequest(ctx context.Context, requestId string) (modelAgentId, keyId string, ok bool) {

	value, err := redis.GetStr(ctx, fmt.Sprintf(consts.ELEVENLABS_REQUEST_KEY, service.Session().GetUserId(ctx), requestId))
	if err != nil {
		logger.Error(ctx, err)
		return "", "", false
	}

	return strings.Cut(value, ":")
}

// 去掉查询参数中的网关密钥, 其余参数保持原样和原顺序
func ElevenLabsQuery(rawQuery, secretKey string) string {

	params := make([]string, 0)

	for _, param := range strings.Split(rawQuery, "&") {

		name, value, _ := strings.Cut(param, "=")

		if name, _ = url.QueryUnescape(name); name == "" || slices.Contains([]string{"key", "token", "xi-api-key", "authorization", "single_use_token"}, strings.ToLower(name)) {
			continue
		}

		if value, _ = url.QueryUnescape(value); secretKey != "" && strings.Contains(value, secretKey) {
			continue
		}

		params = append(params, param)
	}

	return strings.Join(params, "&")
}

// 写入上游响应头
func WriteElevenLabsHeaders(ctx context.Context, header http.Header) {

	r := g.RequestFromCtx(ctx)

	for _, name := range elevenLabsHeaders {
		if value := header.Get(name); value != "" {
			r.Response.Header().Set(name, value)
		}
	}

	passthrough, _ := r.GetCtxVar("passthrough").Val().(*EffectivePassthrough)
	WritePassthroughHeaders(ctx, passthrough, header)
}

// 边收边发音频流, 不缓存. 上游中途断开时直接断开客户端连接, 让客户端得知内容不完整, 不在音频后追加任何内容
func CopyAudioStream(ctx context.Context, stream io.ReadCloser, length int64, usage *mcommon.AudioUsage) (size int64, err error) {

	defer stream.Close()

	var (
		r       = g.RequestFromCtx(ctx)
		writer  = r.Response.RawWriter()
		buf     = make([]byte, 32*1024)
		n       int
		readErr error
	)

	r.SetCtxVar("stream", true)

	if length > 0 {
		r.Response.Header().Set("Content-Length", gconv.String(length))
	}

	for {

		if n, readErr = stream.Read(buf); n > 0 {

			r.SetCtxVar(consts.RESPONSE_STARTED_KEY, true)

			if _, err = writer.Write(buf[:n]); err != nil {
				logger.Errorf(ctx, "CopyAudioStream write size: %d, error: %v", size, err)
				return size, fmt.Errorf("%w: %w", errors.ERR_CLIENT_ABORTED, err)
			}

			if flusher, ok := writer.(http.Flusher); ok {
				flusher.Flush()
			}

			size += int64(n)
			usage.HasOutput = true
		}

		if readErr == io.EOF {
			return size, nil
		}

		if readErr != nil {
			logger.Errorf(ctx, "CopyAudioStream read size: %d, error: %v", size, readErr)
			if size > 0 {
				closeConnection(r)
			} else {
				r.Response.Header().Del("Content-Length")
			}
			return size, readErr
		}
	}
}

func closeConnection(r *ghttp.Request) {

	if r.ProtoMajor != 1 || r.Response.IsHijacked() {
		return
	}

	if conn, _, err := r.Response.Hijack(); err != nil {
		logger.Error(r.GetCtx(), err)
	} else {
		_ = conn.Close()
	}
}

// 按官方格式返回错误
func WriteElevenLabsError(r *ghttp.Request, err error) {

	// 已输出内容或已断开连接, 不能再追加
	if r.Response.IsHijacked() || r.GetCtxVar(consts.RESPONSE_STARTED_KEY).Bool() {
		return
	}

	status, body, retryAfter := elevenLabsError(r.GetCtx(), err)

	// 清除已写入的音频响应头, 以错误内容为准
	for _, name := range elevenLabsHeaders {
		if name != "Request-Id" && name != "X-Trace-Id" && name != "X-Region" {
			r.Response.Header().Del(name)
		}
	}

	if retryAfter != "" {
		r.Response.Header().Set("Retry-After", retryAfter)
	}

	r.Response.ClearBuffer()
	r.Response.Header().Set("Content-Type", "application/json")
	r.Response.WriteStatus(status, body)
}

func elevenLabsError(ctx context.Context, err error) (status int, body []byte, retryAfter string) {

	requestId := gtrace.GetTraceID(ctx)

	e := &elevenlabs.Error{}
	if errors.As(err, &e) {

		// 渠道账号的问题保留状态码和错误码, 不透露渠道的余额和密钥信息, 也避免用户误以为是自己的密钥有问题
		if e.IsAccountError() {
			code := e.Code
			if code == "" {
				code = "upstream_account_error"
			}
			return e.HttpStatusCode, elevenlabs.ErrorBody(e.HttpStatusCode, code, "The upstream service is currently unavailable for this request, please contact the administrator.", "", requestId), e.RetryAfter
		}

		if len(e.Body) > 0 && json.Valid(e.Body) {
			return e.HttpStatusCode, e.Body, e.RetryAfter
		}

		code, message := e.Code, e.Message
		if code == "" {
			code = elevenlabs.ErrorType(e.HttpStatusCode)
		}
		if message == "" {
			message = "The upstream service returned an error."
		}

		return e.HttpStatusCode, elevenlabs.ErrorBody(e.HttpStatusCode, code, message, e.Param, requestId), e.RetryAfter
	}

	// 网关额度不足: 官方用 402, 且官方 SDK 遇到 429 会自动重试
	for _, quotaError := range []error{
		errors.ERR_INSUFFICIENT_QUOTA, errors.ERR_RESELLER_INSUFFICIENT_QUOTA, errors.ERR_RESELLER_QUOTA_EXPIRED, errors.ERR_ACCOUNT_QUOTA_EXPIRED,
		errors.ERR_APP_QUOTA_EXPIRED, errors.ERR_KEY_QUOTA_EXPIRED, errors.ERR_GROUP_INSUFFICIENT_QUOTA,
	} {
		if errors.Is(err, quotaError) {
			return http.StatusPaymentRequired, elevenlabs.ErrorBody(http.StatusPaymentRequired, "insufficient_credits", quotaError.(errors.IFastApiError).ErrMessage(), "", requestId), ""
		}
	}

	var fastApiError errors.IFastApiError
	if !errors.As(err, &fastApiError) {

		// 连接上游失败或超时
		status, code, message := http.StatusBadGateway, "upstream_error", "Failed to reach the upstream service."
		if isTimeout(err) {
			status, code, message = http.StatusGatewayTimeout, "upstream_timeout", "The upstream service timed out."
		}

		return status, elevenlabs.ErrorBody(status, code, message, "", requestId), ""
	}

	// 没有分组可以使用此模型
	if errors.Is(err, errors.ERR_GROUP_IS_NIL) || errors.Is(err, errors.ERR_MODEL_NOT_FOUND) {
		return http.StatusNotFound, elevenlabs.ErrorBody(http.StatusNotFound, "model_not_found", "The requested model was not found or is not available.", "model_id", requestId), ""
	}

	// 沿用网关的错误屏蔽规则
	res := errors.Error(ctx, err)

	code := gconv.String(res.ErrCode())
	if gconv.Int(code) != 0 || code == "" {
		code = "internal_error"
	} else if errors.Is(err, errors.ERR_NOT_API_KEY) {
		code = "missing_api_key"
	}

	return res.Status(), elevenlabs.ErrorBody(res.Status(), code, res.ErrMessage(), "", requestId), ""
}

// 音色不在名单内、属于其他用户和不存在时返回相同的错误, 不透露音色是否存在
func VoiceNotFound(param string) error {
	return elevenlabs.NewLocalError(http.StatusNotFound, "voice_not_found", "A voice with the given ID was not found or is not available.", param)
}

const estimatedAudioBytesPerSecond = 16000 // 无法解析时长时按 128kbps 估算

// 由上传的文件得出音频时长, 单位: 秒
func AudioFileSeconds(header *multipart.FileHeader, fileFormat string) (seconds float64, source string) {

	// 16kHz 16位单声道裸数据
	if fileFormat == "pcm_s16le_16" {
		return float64(header.Size) / 32000, mcommon.AUDIO_SOURCE_REQUEST
	}

	estimated := float64(header.Size) / estimatedAudioBytesPerSecond

	file, err := header.Open()
	if err != nil {
		return estimated, mcommon.AUDIO_SOURCE_ESTIMATED
	}

	defer file.Close()

	// 以文件内容为准, 识别不出时才用文件扩展名
	head := make([]byte, 12)
	n, _ := file.ReadAt(head, 0)

	name := header.Filename
	if ext := mcommon.AudioExt(head[:n]); ext != "" {
		name = "audio" + ext
	}

	if duration, err := util.GetAudioDuration(file, name, header.Size); err == nil && duration > 0 {
		return duration.Seconds(), mcommon.AUDIO_SOURCE_REQUEST
	}

	return estimated, mcommon.AUDIO_SOURCE_ESTIMATED
}
