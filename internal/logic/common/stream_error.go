package common

import (
	"context"
	"net"
	"net/http"

	"github.com/gogf/gf/v2/frame/g"
	serrors "github.com/iimeta/fastapi-sdk/v2/errors"
	smodel "github.com/iimeta/fastapi-sdk/v2/model"
	"github.com/iimeta/fastapi/v2/internal/config"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/utility/logger"
	"github.com/iimeta/fastapi/v2/utility/sse"
	"github.com/iimeta/fastapi/v2/utility/util"
)

// 流式中途失败时按协议格式写出一次错误. 未输出过内容时不写, 由中间件返回正常的HTTP错误; 客户端已断开时不写.
// 只写出错误, 不改变 streamErr, 日志和计费仍以原始错误为准. 返回是否已写出
func WriteStreamError(ctx context.Context, streamErr error, build func(e sse.Error) (data, event string)) bool {

	if streamErr == nil || !IsResponseStarted(g.RequestFromCtx(ctx)) || IsClientAborted(streamErr) {
		return false
	}

	apiErr := errors.Error(ctx, streamErr)

	// 网络错误带有上游地址, 即使开启了不屏蔽错误也不对外输出
	var netErr net.Error
	if errors.As(streamErr, &netErr) {
		apiErr = errors.Error(ctx, errors.ERR_UNKNOWN)
	}

	e := sse.Error{
		Status:  apiErr.Status(),
		Code:    apiErr.ErrCode(),
		Type:    apiErr.ErrType(),
		Message: sse.PlainMessage(apiErr.ErrMessage()),
	}

	if isTimeout(streamErr) {
		e.Status = http.StatusGatewayTimeout
	}

	data, event := build(e)
	if err := util.SSEServer(ctx, data, event); err != nil {
		logger.Error(ctx, err)
		return false
	}

	return true
}

// 未收到结束标记就被关闭的流按失败处理(需开启"检查流式结束标记"开关), 其它情况原样返回
func CheckStreamEnd(streamErr error, isEnd bool) error {

	if isEnd || !config.Cfg.Base.IsCheckStreamEnd || !errors.Is(streamErr, serrors.ErrStreamClosed) {
		return streamErr
	}

	return serrors.NewStreamError(errors.New("stream closed before completion"))
}

// 流式中途失败是否仍计费. 只针对原来被记为成功的失败(流中携带的错误、缺少结束标记、Interactions 失败),
// 其它失败本来就不计费, 不受影响. 流式失败计费规则[1:照常计费(默认), 2:不计费, 3:上游返回了usage才计费]
func IsBillStreamFailed(ctx context.Context, streamErr error, usage *smodel.Usage) bool {

	e := &serrors.StreamError{}
	if !errors.As(streamErr, &e) {
		return false
	}

	// 没有向客户端输出过任何内容, 返回的是HTTP错误, 不计费
	if !IsResponseStarted(g.RequestFromCtx(ctx)) {
		return false
	}

	switch config.Cfg.Base.StreamFailedBillingRule {
	case 2:
		return false
	case 3:
		return hasUsage(usage)
	}

	return true
}
