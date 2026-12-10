package pi

import (
	"encoding/json"
	"strings"
	"testing"
)

func rawMessage(t *testing.T, value any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestPiValidateMessageCheckpoint(t *testing.T) {
	input := MessageCheckpoint{
		Sequence: 1, Message: json.RawMessage(`{"role":"assistant","text":"done"}`),
		SessionRevision: 3, SessionEntries: []json.RawMessage{json.RawMessage(`{"id":"e1","type":"message"}`)},
	}
	message, err := ValidateMessageCheckpoint(input)
	if err != nil || message.Role != "assistant" || message.Text != "done" {
		t.Fatalf("ValidateMessageCheckpoint() = %+v, %v", message, err)
	}
}

func TestPiValidateMessageCheckpointFailClosed(t *testing.T) {
	valid := json.RawMessage(`{"role":"user","content":"hi"}`)
	cases := []struct {
		name  string
		input MessageCheckpoint
	}{
		{"zero sequence", MessageCheckpoint{Message: valid}},
		{"oversized message", MessageCheckpoint{Sequence: 1, Message: json.RawMessage(`"` + strings.Repeat("a", 1<<20) + `"`)}},
		{"invalid message json", MessageCheckpoint{Sequence: 1, Message: json.RawMessage(`{`)}},
		{"unknown role", MessageCheckpoint{Sequence: 1, Message: json.RawMessage(`{"role":"developer"}`)}},
		{"negative revision", MessageCheckpoint{Sequence: 1, Message: valid, SessionRevision: -1}},
		{"invalid session entry", MessageCheckpoint{Sequence: 1, Message: valid, SessionEntries: []json.RawMessage{json.RawMessage(`{`)}}},
		{"interjection on assistant", MessageCheckpoint{Sequence: 1, Message: json.RawMessage(`{"role":"assistant"}`), InterjectionIDs: []string{"i1"}}},
		{"blank interjection", MessageCheckpoint{Sequence: 1, Message: valid, InterjectionIDs: []string{" "}}},
		{"duplicate interjection", MessageCheckpoint{Sequence: 1, Message: valid, InterjectionIDs: []string{"i1", "i1"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ValidateMessageCheckpoint(tc.input); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestPiAssistantAndReasoningText(t *testing.T) {
	content := []any{
		map[string]any{"type": "text", "text": "你好"},
		map[string]any{"type": "thinking", "thinking": "先检查"},
		map[string]any{"type": "text", "text": "完成"},
		map[string]any{"type": "toolCall", "name": "read"},
	}
	if got := AssistantText(content); got != "你好\n完成" {
		t.Fatalf("AssistantText() = %q", got)
	}
	if got := ReasoningText(content); got != "先检查" {
		t.Fatalf("ReasoningText() = %q", got)
	}
	if AssistantText("plain") != "plain" || ReasoningText("plain") != "" {
		t.Fatal("scalar content projection changed")
	}
}

func TestPiSameToolArguments(t *testing.T) {
	if SameToolArguments("[]", " []") || SameToolArguments("{", "{}") {
		t.Fatal("invalid or non-object arguments must compare literally")
	}
	if !SameToolArguments(`{"a":1}`, `{ "a":1 }`) {
		t.Fatal("object argument whitespace must not matter")
	}
}

func TestPiFinishArgumentsEquivalent(t *testing.T) {
	if FinishArgumentsEquivalent(`{"a":1}`, nil) {
		t.Fatal("missing recorded arguments must not match")
	}
	if !FinishArgumentsEquivalent(`{"a":1}`, json.RawMessage(`{"a":1}`)) {
		t.Fatal("equivalent arguments must match")
	}
	if FinishArgumentsEquivalent(`{"a":1}`, json.RawMessage(`{"a":2}`)) {
		t.Fatal("different arguments must not match")
	}
}

func TestPiNativeUsageMatches(t *testing.T) {
	if !NativeUsageMatches(nil, json.RawMessage(`null`)) {
		t.Fatal("absent usage must match null")
	}
	if !NativeUsageMatches(json.RawMessage(`{"in":1}`), json.RawMessage(`{ "in": 1 }`)) {
		t.Fatal("normalized usage must match")
	}
	if NativeUsageMatches(json.RawMessage(`{"in":1}`), json.RawMessage(`{}`)) {
		t.Fatal("different usage must not match")
	}
	if NativeUsageMatches(json.RawMessage(`{`), json.RawMessage(`{}`)) {
		t.Fatal("invalid usage must not match")
	}
}

func TestPiModelTaskContextOverflow(t *testing.T) {
	if !ModelTaskContextOverflow("failed", "Error: maximum context length is 128k") {
		t.Fatal("context overflow marker must match")
	}
	if ModelTaskContextOverflow("succeeded", "maximum context length") {
		t.Fatal("successful task is not an overflow")
	}
	if ModelTaskContextOverflow("failed", "rate limit exceeded") {
		t.Fatal("rate limit must not be classified as overflow")
	}
}

func TestPiSameFailure(t *testing.T) {
	long := strings.Repeat("错", 1200)
	if !SameFailure(strings.Repeat("错", 1000)+"...", long) {
		t.Fatal("task error must be truncated before comparison")
	}
	if SameFailure("other", "boom") {
		t.Fatal("different errors must not match")
	}
}

func TestPiHasUnboundImage(t *testing.T) {
	authorized := map[string]bool{"resource:one": true}
	if !HasUnboundImage([]string{"resource:one", "resource:two"}, authorized) {
		t.Fatal("unbound resource must be detected")
	}
	if HasUnboundImage([]string{"resource:one", "https://example.com/a.png"}, authorized) {
		t.Fatal("non-resource keys are not unbound resources")
	}
}

func TestPiCheckpointAssistantEntryID(t *testing.T) {
	message := json.RawMessage(`{"role":"assistant","text":"done"}`)
	input := MessageCheckpoint{Message: message, SessionEntries: []json.RawMessage{
		rawMessage(t, map[string]any{"id": "other", "type": "message", "message": map[string]any{"role": "user"}}),
		rawMessage(t, map[string]any{"id": "e1", "type": "message", "message": map[string]any{"role": "assistant", "text": "done"}}),
	}}
	if got := CheckpointAssistantEntryID(input); got != "e1" {
		t.Fatalf("CheckpointAssistantEntryID() = %q", got)
	}
	if got := CheckpointAssistantEntryID(MessageCheckpoint{Message: json.RawMessage(`{`)}); got != "" {
		t.Fatalf("invalid message returned %q", got)
	}
}

func TestPiMissingHistoricalFinishCalls(t *testing.T) {
	entries := []SessionEntry{
		{RunID: "run-1", Entry: rawMessage(t, map[string]any{"id": "a1", "type": "message", "message": map[string]any{
			"role": "assistant", "toolCallId": "", "content": []map[string]any{{"type": "toolCall", "id": "call-1", "name": "finish_run"}},
		}})},
	}
	missing := MissingHistoricalFinishCalls(entries)
	key := "run-1\x00a1\x00call-1"
	if !missing[key] {
		t.Fatalf("missing finish call not detected: %#v", missing)
	}
	entries = append(entries, SessionEntry{RunID: "run-1", Entry: rawMessage(t, map[string]any{"id": "t1", "type": "message", "message": map[string]any{
		"role": "toolResult", "toolCallId": "call-1", "content": "",
	}})})
	if missing := MissingHistoricalFinishCalls(entries); len(missing) != 0 {
		t.Fatalf("paired result must clear missing: %#v", missing)
	}
}

func TestPiDecodePreparationMetadata(t *testing.T) {
	raw := rawMessage(t, map[string]any{
		"protocolVersion": PreparationProtocol, "firstKeptEntryId": "e1", "tokensBefore": 24000,
		"isSplitTurn": false, "messagesToSummarizeCount": 2, "turnPrefixMessagesCount": 0,
		"previousSummary": "", "fileOps": map[string]any{"read": []string{}, "written": []string{}, "edited": []string{}},
	})
	prep, err := DecodePreparationMetadata(raw, 24000)
	if err != nil || prep.FirstKeptEntryID != "e1" {
		t.Fatalf("DecodePreparationMetadata() = %+v, %v", prep, err)
	}
	if _, err := DecodePreparationMetadata(raw, 1); err == nil {
		t.Fatal("token mismatch must fail")
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	fields["extra"] = true
	if _, err := DecodePreparationMetadata(rawMessage(t, fields), 24000); err == nil {
		t.Fatal("unknown field must fail")
	}
}
