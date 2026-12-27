package sse

import (
	"bytes"
	"encoding/json"
	"strings"
)

var endKeywords = [][]byte{
	[]byte("message_stop"), []byte("response."), []byte("interaction.complete"),
	[]byte("finish_reason"), []byte("finishReason"), []byte("blockReason"), []byte("is_end"),
}

// 是否为各协议的终态数据:
//   - Anthropic Messages: message_stop
//   - OpenAI Responses: response.completed / response.incomplete / response.failed
//   - Gemini Interactions: interaction.completed
//   - OpenAI Chat Completions: 非空的 finish_reason
//   - 百度、阿里原生接口: is_end, output 中的 finish_reason
//   - Gemini generateContent: 非空的 finishReason, 或提示词被拦截的 blockReason
func IsEnd(data []byte) bool {

	isCandidate := false
	for _, keyword := range endKeywords {
		if bytes.Contains(data, keyword) {
			isCandidate = true
			break
		}
	}

	if !isCandidate {
		return false
	}

	type choice struct {
		FinishReason any `json:"finish_reason"`
	}

	res := struct {
		Type       string   `json:"type"`
		EventType  string   `json:"event_type"`
		IsEnd      bool     `json:"is_end"`
		Choices    []choice `json:"choices"`
		Output     any      `json:"output"`
		Candidates []struct {
			FinishReason any `json:"finishReason"`
		} `json:"candidates"`
		PromptFeedback struct {
			BlockReason any `json:"blockReason"`
		} `json:"promptFeedback"`
	}{}

	if err := json.Unmarshal(data, &res); err != nil {
		return false
	}

	switch res.Type {
	case "message_stop", "response.completed", "response.incomplete", "response.failed":
		return true
	}

	if res.IsEnd || strings.HasPrefix(res.EventType, "interaction.complete") {
		return true
	}

	// 只有阿里原生接口的 output 是对象
	if output, ok := res.Output.(map[string]any); ok {
		if isFinishReason(output["finish_reason"]) {
			return true
		}
		if choices, ok := output["choices"].([]any); ok {
			for _, c := range choices {
				if c, ok := c.(map[string]any); ok && isFinishReason(c["finish_reason"]) {
					return true
				}
			}
		}
	}

	for _, choice := range res.Choices {
		if isFinishReason(choice.FinishReason) {
			return true
		}
	}

	for _, candidate := range res.Candidates {
		if isFinishReason(candidate.FinishReason) {
			return true
		}
	}

	return isFinishReason(res.PromptFeedback.BlockReason)
}

// 部分厂商未结束时返回字符串 "null"
func isFinishReason(reason any) bool {
	return reason != nil && reason != "" && reason != "null"
}

// Interactions 完成事件的状态为 failed 时返回其中的错误, 否则返回 nil
func InteractionFailed(data []byte) *Error {

	if !bytes.Contains(data, []byte(`"failed"`)) {
		return nil
	}

	res := struct {
		EventType   string `json:"event_type"`
		Interaction struct {
			Status string `json:"status"`
			Error  struct {
				Code    any    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		} `json:"interaction"`
	}{}

	if err := json.Unmarshal(data, &res); err != nil || !strings.HasPrefix(res.EventType, "interaction.complete") || res.Interaction.Status != "failed" {
		return nil
	}

	return &Error{Code: res.Interaction.Error.Code, Message: res.Interaction.Error.Message}
}

// 替换完成事件中的错误信息, 其余内容(usage 等)保持原样
func ReplaceInteractionError(data []byte, e Error) []byte {

	event := decode(data)

	interaction, ok := event["interaction"].(map[string]any)
	if !ok || interaction["error"] == nil {
		return data
	}

	errorData, _ := InteractionError(e)
	interaction["error"] = decode([]byte(errorData))["error"]

	replaced, err := json.Marshal(event)
	if err != nil {
		return data
	}

	return replaced
}
