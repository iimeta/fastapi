package sse

import (
	"encoding/json"
	"testing"
)

func decodeData(t *testing.T, data string) map[string]any {
	t.Helper()
	m := make(map[string]any)
	if err := json.Unmarshal([]byte(data), &m); err != nil {
		t.Fatalf("%s: %v", data, err)
	}
	return m
}

func TestAnthropicError(t *testing.T) {
	for _, c := range []struct {
		e   Error
		typ string
	}{
		{Error{Status: 500, Code: "overloaded_error"}, "overloaded_error"}, // 保留上游类型
		{Error{Status: 500, Code: -1}, "api_error"},                        // 已屏蔽
		{Error{Status: 429, Code: "fastapi_error"}, "rate_limit_error"},
		{Error{Status: 504, Code: -1}, "timeout_error"},
	} {
		data, event := AnthropicError(c.e)
		m := decodeData(t, data)
		if event != "error" || m["type"] != "error" || m["error"].(map[string]any)["type"] != c.typ {
			t.Errorf("%+v: %s %s", c.e, event, data)
		}
	}
}

func TestResponsesError(t *testing.T) {

	created := []byte(`{"type":"response.created","sequence_number":0,"response":{"id":"resp_1","object":"response","created_at":1700000000,"status":"in_progress","error":null}}`)
	delta := []byte(`{"type":"response.output_text.delta","sequence_number":5,"delta":"x"}`)

	data, event := ResponsesError(Error{Status: 500, Code: -1, Message: "x"}, created, delta)
	m := decodeData(t, data)
	r := m["response"].(map[string]any)
	e := r["error"].(map[string]any)

	if event != "response.failed" || m["type"] != "response.failed" || m["sequence_number"] != 6.0 ||
		r["id"] != "resp_1" || r["status"] != "failed" || e["code"] != "server_error" || e["message"] != "x" {
		t.Errorf("%s %s", event, data)
	}

	for _, k := range []string{"created_at", "output", "tools", "tool_choice", "metadata", "instructions"} {
		if _, ok := r[k]; !ok {
			t.Errorf("缺少必填字段 %s: %s", k, data)
		}
	}

	// 上游没有给出响应对象和序号
	data, _ = ResponsesError(Error{Status: 429}, nil, nil)
	m = decodeData(t, data)
	if m["sequence_number"] != 0.0 || m["response"].(map[string]any)["error"].(map[string]any)["code"] != "rate_limit_exceeded" {
		t.Error(data)
	}
}

func TestChatError(t *testing.T) {
	data, event := ChatError(Error{Status: 500, Code: -1, Type: "fastapi_error", Message: "x"})
	e := decodeData(t, data)["error"].(map[string]any)
	if event != "" || e["code"] != nil || e["type"] != "fastapi_error" || e["message"] != "x" {
		t.Errorf("%q %s", event, data)
	}
}

func TestGoogleError(t *testing.T) {
	for status, want := range map[int]float64{503: 503, 0: 500, 200: 500, 429: 429, 600: 500} {
		data, event := GoogleError(Error{Status: status, Code: "abc"})
		e := decodeData(t, data)["error"].(map[string]any)
		if event != "" || e["code"] != want || e["status"] == "" {
			t.Errorf("%d: %q %s", status, event, data)
		}
	}
}

func TestInteractionError(t *testing.T) {
	for code, want := range map[any]string{-1: "api_error", "quota_exceeded": "quota_exceeded", "UNAVAILABLE": "api_error"} {
		data, _ := InteractionError(Error{Status: 500, Code: code})
		if got := decodeData(t, data)["error"].(map[string]any)["code"]; got != want {
			t.Errorf("%v: %v", code, got)
		}
	}

	data, event := InteractionError(Error{Status: 503, Code: 503, Message: "x"})
	m := decodeData(t, data)
	if event != "error" || m["event_type"] != "error" || m["error"].(map[string]any)["code"] != "service_unavailable" {
		t.Errorf("%s %s", event, data)
	}
}

func TestPlainMessage(t *testing.T) {
	for in, want := range map[string]string{
		`Unknown Error. TraceId: a`:                                    `Unknown Error. TraceId: a`,
		`{"id":"","error":{"code":1,"message":"too long"}} TraceId: a`: `too long TraceId: a`,
		`{"id":""} TraceId: a`:                                         `{"id":""} TraceId: a`,
		`{broken`:                                                      `{broken`,
	} {
		if got := PlainMessage(in); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}
