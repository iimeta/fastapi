package common

import (
	"github.com/gogf/gf/v2/text/gstr"
	"github.com/iimeta/fastapi-sdk/v2"
	"github.com/iimeta/fastapi/v2/internal/config"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/utility/typesafe"
)

// TypeSafe 上游错误按状态码判断是否重试, 不按错误文字(错误体会回显用户输入, 可能误命中关键词)
func typeSafeNeedRetry(err error) (isTypeSafe, isRetry, isDisabled bool) {

	var e *sdk.TypeSafeError
	if !errors.As(err, &e) {
		return false, false, false
	}

	if typesafe.Classify(e.StatusCode) == typesafe.KindRequest {
		return true, false, false
	}

	if config.Cfg.AutoDisabledError.Open {
		for _, autoDisabledError := range config.Cfg.AutoDisabledError.Errors {
			if gstr.Contains(err.Error(), autoDisabledError) {
				isDisabled = true
				break
			}
		}
	}

	return true, config.Cfg.AutoRetryError.Open, isDisabled
}

// 是否为客户端请求本身导致的 TypeSafe 上游错误, 不能计入渠道和密钥的错误
func IsTypeSafeRequestError(err error) bool {
	var e *sdk.TypeSafeError
	return errors.As(err, &e) && typesafe.Classify(e.StatusCode) == typesafe.KindRequest
}
