package sse

import "testing"

func TestIsEnd(t *testing.T) {
	for data, want := range map[string]bool{
		`{"is_end":true}`:  true,
		`{"is_end":false}`: false,
		`{"output":{"finish_reason":"null","text":""}}`:                    false,
		`{"output":{"choices":[{"finish_reason":"stop"}]}}`:                true,
		`{"type":"message_stop"}`:                                          true,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn"}}`:      false,
		`{"type":"content_block_delta","delta":{"text":"message_stop"}}`:   false,
		`{"type":"response.completed","response":{}}`:                      true,
		`{"type":"response.incomplete","response":{}}`:                     true,
		`{"type":"response.output_text.delta","delta":"x"}`:                false,
		`{"event_type":"interaction.completed"}`:                           true,
		`{"event_type":"step.delta"}`:                                      false,
		`{"choices":[{"finish_reason":"stop"}]}`:                           true,
		`{"choices":[{"finish_reason":null}]}`:                             false,
		`{"choices":[{"finish_reason":""}]}`:                               false,
		`{"candidates":[{"finishReason":"STOP"}]}`:                         true,
		`{"candidates":[{"content":{"parts":[{"text":"finishReason"}]}}]}`: false,
		`{"promptFeedback":{"blockReason":"SAFETY"},"usageMetadata":{}}`:   true,
	} {
		if got := IsEnd([]byte(data)); got != want {
			t.Errorf("%s: %v", data, got)
		}
	}
}

func TestInteractionFailed(t *testing.T) {

	data := []byte(`{"event_type":"interaction.completed","interaction":{"status":"failed","error":{"code":"x","message":"secret"},"usage":{"total_tokens":12345678901}}}`)

	if e := InteractionFailed(data); e == nil || e.Message != "secret" {
		t.Fatal(e)
	}
	if e := InteractionFailed([]byte(`{"event_type":"interaction.completed","interaction":{"status":"completed","output":"\"failed\""}}`)); e != nil {
		t.Fatal(e)
	}

	interaction := decodeData(t, string(ReplaceInteractionError(data, Error{Status: 500, Code: -1, Message: "ok"})))["interaction"].(map[string]any)
	if interaction["status"] != "failed" || interaction["error"].(map[string]any)["message"] != "ok" || interaction["usage"].(map[string]any)["total_tokens"] != 12345678901.0 {
		t.Error(interaction)
	}
}
