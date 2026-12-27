package typesafe

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
)

// 上游状态码分类
type ErrorKind int

const (
	KindUpstream   ErrorKind = iota // 限流、过载、服务异常: 可换渠道重试
	KindRequest                     // 请求本身有问题: 不重试, 不计入渠道错误
	KindCredential                  // 网关配置的上游密钥或账户有问题: 可换渠道重试, 不能让客户端误以为是自己的密钥
)

func Classify(status int) ErrorKind {
	switch status {
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType, http.StatusUnprocessableEntity:
		return KindRequest
	case http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusForbidden:
		return KindCredential
	}
	return KindUpstream
}

// 上游错误体是否可以原样返回客户端: 4xx(密钥和账户问题除外)和 529
func IsPassthroughError(status int) bool {
	return Classify(status) != KindCredential && (status == 529 || (status >= 400 && status < 500))
}

// 日志中超过此长度的 base64 会被省略
const maxLogBase64 = 1024

var (
	dataUriRegexp = regexp.MustCompile(`data:[\w.+-]+/[\w.+-]+(?:;[\w=.+-]+)*;base64,[A-Za-z0-9+/=_\-]+`)
	base64Regexp  = regexp.MustCompile(`^[A-Za-z0-9+/_\-\r\n]+={0,2}\s*$`)
)

// 用于写日志的请求数据, 省略其中的 base64 内容
func LogData(body []byte) map[string]any {

	data := make(map[string]any)
	if err := json.Unmarshal(body, &data); err != nil {
		return nil
	}

	for k, v := range data {
		data[k] = omitBase64(v)
	}

	return data
}

func omitBase64(value any) any {
	switch v := value.(type) {
	case string:

		if len(v) <= maxLogBase64 {
			return v
		}

		if base64Regexp.MatchString(v) {
			return fmt.Sprintf("[base64 omitted, %d bytes]", len(v))
		}

		if strings.Contains(v, ";base64,") {
			return dataUriRegexp.ReplaceAllStringFunc(v, func(s string) string {
				if len(s) <= maxLogBase64 {
					return s
				}
				return fmt.Sprintf("%s[base64 omitted, %d bytes]", s[:strings.Index(s, ",")+1], len(s))
			})
		}

	case map[string]any:
		for k, item := range v {
			v[k] = omitBase64(item)
		}
	case []any:
		for i, item := range v {
			v[i] = omitBase64(item)
		}
	}

	return value
}
