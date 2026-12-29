package common

import (
	"encoding/json"
	"net/url"
)

// SplitVideoCallback 从官方格式的请求体中取出回调地址, 返回去掉该字段的请求体, 其余字段逐字节保留.
// 上游回调带的是上游任务号, 所以不能把地址交给上游, 由后台用网关任务号通知
func SplitVideoCallback(body []byte) (upstreamBody []byte, callbackUrl string, err error) {

	fields := make(map[string]json.RawMessage)
	if err = json.Unmarshal(body, &fields); err != nil {
		return nil, "", err
	}

	if fields["callback_url"] == nil {
		return body, "", nil
	}

	if err = json.Unmarshal(fields["callback_url"], &callbackUrl); err != nil {
		return nil, "", err
	}

	delete(fields, "callback_url")

	upstreamBody, err = json.Marshal(fields)

	return upstreamBody, callbackUrl, err
}

func IsHttpUrl(rawUrl string) bool {
	u, err := url.Parse(rawUrl)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}
