package common

import (
	"context"
	"net"
	"net/http"

	"github.com/gogf/gf/v2/frame/g"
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
