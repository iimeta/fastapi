package cmd

import (
	"bytes"
	"encoding/json"
	stderrors "errors"
	"io"
	"net/http"

	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/text/gstr"
	"github.com/iimeta/fastapi-sdk/v2/elevenlabs"
	"github.com/iimeta/fastapi/v2/internal/config"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	mcommon "github.com/iimeta/fastapi/v2/internal/model/common"
)

const (
	elevenLabsKeyHeader  = "xi-api-key"
	elevenLabsFormMemory = 1 << 20 // 表单在内存中的最大字节数, 超出部分写入临时文件
)

// 识别官方原生请求, 未接入的官方路径直接返回不支持, 不进入通用转发
func elevenLabsHook(r *ghttp.Request) {

	if r.Method == http.MethodOptions {
		return
	}

	var (
		endpoint, isMatch = mcommon.MatchElevenLabs(r.Method, r.URL.Path)
		isOpen            = config.Cfg.ElevenLabs.IsOpen()
		isOnlyXiKey       = isOnlyElevenLabsKey(r)
	)

	// 与现有接口路径相同, 只有明确使用官方 SDK 的鉴权头时才返回官方格式
	if endpoint == mcommon.ENDPOINT_ELEVENLABS_MODELS {
		if isOpen && isOnlyXiKey {
			common.SetElevenLabsNative(r)
		}
		return
	}

	if isMatch {

		common.SetElevenLabsNative(r)

		if !isOpen {
			common.WriteElevenLabsError(r, elevenlabs.NewLocalError(http.StatusNotFound, "not_enabled", "ElevenLabs endpoints are not enabled.", ""))
			r.ExitAll()
		}

		return
	}

	if isOpen && (mcommon.IsElevenLabsPath(r.URL.Path) || (isOnlyXiKey && (gstr.HasPrefix(r.URL.Path, "/v1/") || gstr.HasPrefix(r.URL.Path, "/v2/")))) {
		common.SetElevenLabsNative(r)
		common.WriteElevenLabsError(r, elevenlabs.NewLocalError(http.StatusNotFound, "unsupported_endpoint", "This ElevenLabs endpoint is not supported: "+r.Method+" "+r.URL.Path, ""))
		r.ExitAll()
	}
}

// 只带有 xi-api-key, 没有其它鉴权头
func isOnlyElevenLabsKey(r *ghttp.Request) bool {

	if r.Header.Get(elevenLabsKeyHeader) == "" {
		return false
	}

	for _, name := range []string{"Authorization", "x-api-key", "api-key", "x-goog-api-key"} {
		if r.Header.Get(name) != "" {
			return false
		}
	}

	return true
}

// 读取请求体. 框架在请求体超出限制或格式错误时会直接 panic, 因此先行读取, 读取后框架不会重复解析
func readElevenLabsBody(r *ghttp.Request) (err error) {

	if gstr.Contains(r.Header.Get("Content-Type"), "multipart/") {
		err = r.Request.ParseMultipartForm(elevenLabsFormMemory)
	} else {
		var body []byte
		body, err = io.ReadAll(r.Request.Body)
		r.Request.Body = io.NopCloser(bytes.NewReader(body))

		// 框架解析失败的错误无法区分原因, 在此先行检查
		if err == nil && len(body) > 0 && !json.Valid(body) {
			return elevenlabs.NewLocalError(http.StatusBadRequest, "invalid_request", "The request body must be a valid JSON object.", "")
		}
	}

	if err == nil {
		return nil
	}

	var maxBytesError *http.MaxBytesError
	if stderrors.As(err, &maxBytesError) {
		return elevenlabs.NewLocalError(http.StatusRequestEntityTooLarge, "request_too_large", "The request body is too large.", "")
	}

	return elevenlabs.NewLocalError(http.StatusBadRequest, "invalid_request", "Failed to read the request body.", "")
}
