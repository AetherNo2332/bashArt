package text

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"yingce/backend/internal/generation"
)

func TestStreamingTextDeltaParserSurvivesSplitFrames(t *testing.T) {
	var deltas strings.Builder
	parser := NewStreamingTextDeltaParser("chat-completion", func(delta string) { deltas.WriteString(delta) })
	stream := "data: {\"choices\":[{\"delta\":{\"content\":\"hel\"}}]}\n\n" +
		"data: {\"choices\":[{\"delta\":{\"content\":\"lo\"}}]}\n\ndata: [DONE]\n\n"
	// 逐字节喂入：每个 JSON 帧都被切开，解析器只能在完整帧上产出增量。
	for index := 0; index < len(stream); index++ {
		parser.Consume("text/event-stream", []byte{stream[index]})
	}
	parser.Flush()
	if deltas.String() != "hello" {
		t.Fatalf("deltas = %q, want hello", deltas.String())
	}
}

func TestParseTextEventStreamMergesProtocols(t *testing.T) {
	cases := []struct {
		name, protocol, body, want string
	}{
		{"chat", "chat-completion", "data: {\"choices\":[{\"delta\":{\"content\":\"a\"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"b\"}}]}\n\ndata: [DONE]\n\n", "ab"},
		{"responses split", "responses", "data: {\"type\":\"response.output_text.delta\",\"delta\":\"a\"}\n\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"b\"}\n\n", "ab"},
		{"claude", "claude-api", "data: {\"delta\":{\"type\":\"text_delta\",\"text\":\"a\"}}\n\ndata: {\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"x\"}}\n\ndata: {\"delta\":{\"type\":\"text_delta\",\"text\":\"b\"}}\n\n", "ab"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseTextEventStream([]byte(tc.body), tc.protocol)
			if err != nil || got != tc.want {
				t.Fatalf("ParseTextEventStream() = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
	if _, err := ParseTextEventStream([]byte("data: {\"choices\":[]}\n\n"), "chat-completion"); err == nil {
		t.Fatal("empty stream must be rejected")
	}
}

func TestStreamingTextDeltaSkipsUnknownEvents(t *testing.T) {
	if got := StreamingTextDelta("responses", "response.reasoning.delta", map[string]interface{}{"delta": "x"}); got != "" {
		t.Fatalf("reasoning event leaked into text delta: %q", got)
	}
	payload := map[string]interface{}{"delta": map[string]interface{}{"type": "thinking_delta", "thinking": "x"}}
	if got := StreamingTextDelta("claude-api", "", payload); got != "" {
		t.Fatalf("thinking delta leaked into text delta: %q", got)
	}
}

func TestValidatePayloadKeepsProviderErrorClassification(t *testing.T) {
	err := ValidatePayload(map[string]interface{}{"error": map[string]interface{}{"message": "insufficient balance"}})
	var payloadErr generation.PayloadError
	if !errors.As(err, &payloadErr) || payloadErr.Raw() != "insufficient balance" {
		t.Fatalf("payload error = %v", err)
	}
	if err := ValidatePayload(map[string]interface{}{"code": float64(0), "msg": "ok"}); err != nil {
		t.Fatalf("zero code must not be an error: %v", err)
	}
}

func TestParseAgentPayloadLeavesMissingUsageUnknown(t *testing.T) {
	hooks := StopReasonHooks{
		ApplyStopReason:       func(map[string]interface{}, string) {},
		ApplyStopFacts:        func(map[string]interface{}, bool, bool, bool) {},
		ResponsesStopReason:   func(string, map[string]interface{}) string { return "" },
		ResponsesStatusFailed: func(string) bool { return false },
	}
	result, err := ParseAgentPayload(map[string]interface{}{
		"choices": []interface{}{map[string]interface{}{"message": map[string]interface{}{"content": "answer"}, "finish_reason": "stop"}},
	}, "chat-completion", hooks)
	if err != nil {
		t.Fatal(err)
	}
	if result["text"] != "answer" {
		t.Fatalf("text = %#v", result["text"])
	}
	if _, exists := result["usage"]; exists {
		t.Fatalf("missing provider usage must stay unknown: %#v", result["usage"])
	}
}

func TestParseAgentPayloadReportsUsageWhenPresent(t *testing.T) {
	hooks := StopReasonHooks{
		ApplyStopReason:       func(map[string]interface{}, string) {},
		ApplyStopFacts:        func(map[string]interface{}, bool, bool, bool) {},
		ResponsesStopReason:   func(string, map[string]interface{}) string { return "" },
		ResponsesStatusFailed: func(string) bool { return false },
	}
	result, err := ParseAgentPayload(map[string]interface{}{
		"choices": []interface{}{map[string]interface{}{"message": map[string]interface{}{"content": "answer"}}},
		"usage":   map[string]interface{}{"prompt_tokens": json.Number("10"), "completion_tokens": json.Number("4"), "total_tokens": json.Number("14")},
	}, "chat-completion", hooks)
	if err != nil {
		t.Fatal(err)
	}
	usage, _ := result["usage"].(map[string]any)
	if usage["input"] != int64(10) || usage["output"] != int64(4) || usage["totalTokens"] != int64(14) {
		t.Fatalf("usage = %#v", result["usage"])
	}
}

func TestReadableToolMentionsRestoresEncodedLabels(t *testing.T) {
	got := ReadableToolMentions("@[tool:image:12:%E7%94%BB%E5%B8%83:image]")
	if got != "@[tool:image:12:画布:image]" {
		t.Fatalf("ReadableToolMentions() = %q", got)
	}
	// 令牌结构和 JSON 文本里的转义字符必须保持转义。
	got = ReadableToolMentions("@[tool:image:12:a%25b:icon]")
	if got != "@[tool:image:12:a%25b:icon]" {
		t.Fatalf("structural escape was rewritten: %q", got)
	}
}
