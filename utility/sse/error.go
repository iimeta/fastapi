// Package sse 按各协议的官方格式生成流式中途错误的 SSE 内容
package sse

import (
	"bytes"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/gogf/gf/v2/encoding/gjson"
)

type Error struct {
	Status  int    // HTTP状态码
	Code    any    // 错误码
	Type    string // 错误类型
	Message string // 错误信息(已屏蔽)
}

var anthropicErrorTypes = []string{
	"invalid_request_error", "authentication_error", "billing_error", "permission_error", "not_found_error",
	"request_too_large", "rate_limit_error", "api_error", "timeout_error", "overloaded_error",
}

// response.error.code 的官方枚举(图片类除外)
var responsesErrorCodes = []string{
	"server_error", "rate_limit_exceeded", "invalid_prompt", "data_residency_mismatch",
	"bio_policy", "misalignment_policy_violation", "vector_store_timeout",
}

var interactionErrorCode = regexp.MustCompile(`^[a-z]+(_[a-z]+)*$`)

// Anthropic Messages: event: error
func AnthropicError(e Error) (data, event string) {

	typ, _ := e.Code.(string)
	if !slices.Contains(anthropicErrorTypes, typ) {
		switch e.Status {
		case http.StatusBadRequest:
			typ = "invalid_request_error"
		case http.StatusUnauthorized:
			typ = "authentication_error"
		case http.StatusPaymentRequired:
			typ = "billing_error"
		case http.StatusForbidden:
			typ = "permission_error"
		case http.StatusNotFound:
			typ = "not_found_error"
		case http.StatusRequestEntityTooLarge:
			typ = "request_too_large"
		case http.StatusTooManyRequests:
			typ = "rate_limit_error"
		case http.StatusGatewayTimeout:
			typ = "timeout_error"
		case 529:
			typ = "overloaded_error"
		default:
			typ = "api_error"
		}
	}

	return gjson.MustEncodeString(map[string]any{
		"type": "error",
		"error": map[string]any{
			"type":    typ,
			"message": e.Message,
		},
	}), "error"
}

// OpenAI Responses: event: response.failed, 响应对象沿用流中最近一次的内容
// responseEvent 为最近一个携带响应对象的事件, lastEvent 为已输出的最后一个事件, 均可为空
func ResponsesError(e Error, responseEvent, lastEvent []byte) (data, event string) {

	code, _ := e.Code.(string)
	if !slices.Contains(responsesErrorCodes, code) {
		switch e.Status {
		case http.StatusBadRequest:
			code = "invalid_prompt"
		case http.StatusTooManyRequests:
			code = "rate_limit_exceeded"
		default:
			code = "server_error"
		}
	}

	// 必填字段的默认值, 以流中的响应对象为准
	payload := map[string]any{
		"id":                  "",
		"object":              "response",
		"created_at":          time.Now().Unix(),
		"incomplete_details":  nil,
		"instructions":        nil,
		"metadata":            map[string]any{},
		"model":               "",
		"output":              []any{},
		"parallel_tool_calls": true,
		"temperature":         nil,
		"tool_choice":         "auto",
		"tools":               []any{},
		"top_p":               nil,
	}

	if response, ok := decode(responseEvent)["response"].(map[string]any); ok {
		for k, v := range response {
			payload[k] = v
		}
	}

	payload["status"] = "failed"
	payload["error"] = map[string]any{
		"code":    code,
		"message": e.Message,
	}

	sequence := int64(0)
	if number, ok := decode(lastEvent)["sequence_number"].(json.Number); ok {
		if last, err := number.Int64(); err == nil {
			sequence = last + 1
		}
	}

	return gjson.MustEncodeString(map[string]any{
		"type":            "response.failed",
		"sequence_number": sequence,
		"response":        payload,
	}), "response.failed"
}

// OpenAI Chat Completions: 只有 data, 官方只规定带 error 字段, 内部字段沿用普通错误对象. 之后不发 [DONE], 它是正常完成的标记
func ChatError(e Error) (data, event string) {

	code, _ := e.Code.(string)

	payload := map[string]any{
		"message": e.Message,
		"type":    e.Type,
		"param":   nil,
		"code":    nil,
	}

	if code != "" {
		payload["code"] = code
	}

	if e.Type == "" {
		payload["type"] = "server_error"
	}

	return gjson.MustEncodeString(map[string]any{"error": payload}), ""
}

// Gemini generateContent: 官方没有规定, 采用普通错误对象. 不能带 event 行或注释, code 必须为 400~599 的整数, 否则官方SDK无法识别
func GoogleError(e Error) (data, event string) {

	code := e.Status
	if code < 400 || code > 599 {
		code = http.StatusInternalServerError
	}

	status := "INTERNAL"
	switch code {
	case http.StatusBadRequest:
		status = "INVALID_ARGUMENT"
	case http.StatusUnauthorized:
		status = "UNAUTHENTICATED"
	case http.StatusForbidden:
		status = "PERMISSION_DENIED"
	case http.StatusNotFound:
		status = "NOT_FOUND"
	case http.StatusConflict:
		status = "ABORTED"
	case http.StatusTooManyRequests:
		status = "RESOURCE_EXHAUSTED"
	case 499:
		status = "CANCELLED"
	case http.StatusServiceUnavailable:
		status = "UNAVAILABLE"
	case http.StatusGatewayTimeout:
		status = "DEADLINE_EXCEEDED"
	}

	return gjson.MustEncodeString(map[string]any{
		"error": map[string]any{
			"code":    code,
			"message": e.Message,
			"status":  status,
		},
	}), ""
}

// Gemini Interactions: event: error, code 为蛇形字符串
func InteractionError(e Error) (data, event string) {

	code, _ := e.Code.(string)
	if !interactionErrorCode.MatchString(code) {
		code = interactionStatusCode(e.Status)
	}

	return gjson.MustEncodeString(map[string]any{
		"event_type": "error",
		"error": map[string]any{
			"code":    code,
			"message": e.Message,
		},
	}), "error"
}

func interactionStatusCode(status int) string {

	switch status {
	case http.StatusBadRequest:
		return "invalid_request"
	case http.StatusUnauthorized:
		return "authentication"
	case http.StatusPaymentRequired:
		return "payment_required"
	case http.StatusForbidden:
		return "permission_denied"
	case http.StatusNotFound:
		return "not_found"
	case http.StatusConflict:
		return "aborted"
	case http.StatusTooManyRequests:
		return "rate_limit_exceeded"
	case 499:
		return "cancelled"
	case http.StatusServiceUnavailable:
		return "service_unavailable"
	case http.StatusGatewayTimeout:
		return "deadline_exceeded"
	}

	return "api_error"
}

// 解析事件, 数字保持原样
func decode(data []byte) map[string]any {

	event := make(map[string]any)

	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()

	if err := decoder.Decode(&event); err != nil {
		return nil
	}

	return event
}

// 部分厂商的错误信息是整个响应的JSON, 只取其中的 error.message, 保留末尾的 TraceId
func PlainMessage(message string) string {

	if !strings.HasPrefix(message, "{") {
		return message
	}

	res := struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}{}

	decoder := json.NewDecoder(strings.NewReader(message))
	if err := decoder.Decode(&res); err != nil || res.Error.Message == "" {
		return message
	}

	return res.Error.Message + message[decoder.InputOffset():]
}
