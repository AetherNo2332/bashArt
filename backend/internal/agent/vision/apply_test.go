package vision

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"testing"
)

// projectionMapHost mirrors the bootstrap adapter: message fields keep their
// concrete Go values, cloned parts are shallow copies, and projection content
// is decoded with UseNumber so integers keep their literal text.
func projectionMapHost(clones *int) TranscriptHost[map[string]any] {
	return TranscriptHost[map[string]any]{
		Clone: func(message map[string]any) map[string]any {
			if clones != nil {
				*clones = *clones + 1
			}
			clone := make(map[string]any, len(message))
			for key, value := range message {
				clone[key] = value
			}
			if parts, ok := message["content"].([]any); ok {
				clone["content"] = append([]any(nil), parts...)
			}
			return clone
		},
		PartCount: func(message map[string]any) int {
			parts, _ := message["content"].([]any)
			return len(parts)
		},
		ReplacePart: func(message map[string]any, index int, content json.RawMessage) (map[string]any, error) {
			parts, ok := message["content"].([]any)
			if !ok || index < 0 || index >= len(parts) {
				return nil, errors.New("test host part out of range")
			}
			var part map[string]any
			if err := projectionMapDecode(content, &part); err != nil {
				return nil, err
			}
			parts[index] = part
			return message, nil
		},
		DecodeMessage: func(raw json.RawMessage) (map[string]any, error) {
			var message map[string]any
			err := projectionMapDecode(raw, &message)
			return message, err
		},
	}
}

func projectionMapDecode(raw json.RawMessage, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("test host: trailing projection JSON")
	}
	return nil
}

func projectionMapIdentity(message map[string]any) uintptr {
	return reflect.ValueOf(message).Pointer()
}

func projectionPartsIdentity(parts []any) uintptr {
	return reflect.ValueOf(parts).Pointer()
}

func TestApplyProjectionReplacesOnlyIndexedPartsAndAppends(t *testing.T) {
	parts := []any{
		map[string]any{"type": "text", "text": "receipt"},
		map[string]any{"type": "image_url", "image_url": map[string]string{"url": "resource:r"}},
	}
	otherParts := []any{map[string]any{"type": "text", "text": "tool"}}
	messages := []map[string]any{
		{"role": "user", "content": parts},
		{"role": "tool", "content": otherParts},
	}
	sourceFirstParts := parts[1]
	second := messages[1]
	clones := 0
	projection := MessageProjection{
		Replacements: []Replacement{
			{MessageIndex: 0, PartIndex: 1, Content: json.RawMessage(`{"type":"text","text":"replaced","bytes":12}`)},
			{MessageIndex: 0, PartIndex: 0, Content: json.RawMessage(`{"type":"text","text":"replaced-first"}`)},
		},
		AppendMessages: []json.RawMessage{
			json.RawMessage(`{"role":"user","content":"appended"}`),
			json.RawMessage(`{"role":"tool","content":"appended-2"}`),
		},
	}
	result, err := ApplyProjection(messages, projection, projectionMapHost(&clones))
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 4 || clones != 1 {
		t.Fatalf("wrong transcript shape: len=%d clones=%d", len(result), clones)
	}
	if projectionMapIdentity(result[0]) == projectionMapIdentity(messages[0]) {
		t.Fatal("replaced message was mutated in place")
	}
	if projectionMapIdentity(result[1]) != projectionMapIdentity(second) || projectionPartsIdentity(result[1]["content"].([]any)) != projectionPartsIdentity(otherParts) {
		t.Fatal("unnamed message was not preserved")
	}
	if projectionMapIdentity(parts[1].(map[string]any)) != projectionMapIdentity(sourceFirstParts.(map[string]any)) || parts[0].(map[string]any)["text"] != "receipt" {
		t.Fatal("source parts changed")
	}
	replaced := result[0]["content"].([]any)
	if replaced[1].(map[string]any)["text"] != "replaced" || replaced[0].(map[string]any)["text"] != "replaced-first" {
		t.Fatalf("positional replacement lost: %v", replaced)
	}
	if number, ok := replaced[1].(map[string]any)["bytes"].(json.Number); !ok || string(number) != "12" {
		t.Fatalf("replacement content was not host-decoded with UseNumber: %#v", replaced[1])
	}
	appended := result[2]
	if appended["role"] != "user" || appended["content"] != "appended" {
		t.Fatalf("appended message lost: %v", appended)
	}
	if result[3]["role"] != "tool" || result[3]["content"] != "appended-2" {
		t.Fatalf("appended message order lost: %v", result[3])
	}
}

func TestApplyProjectionRejectsNonPartsContent(t *testing.T) {
	messages := []map[string]any{{"role": "user", "content": "plain text"}}
	projection := MessageProjection{Replacements: []Replacement{{MessageIndex: 0, PartIndex: 0}}}
	if _, err := ApplyProjection(messages, projection, projectionMapHost(nil)); err == nil {
		t.Fatal("replacement into non-array content accepted")
	}
}

func TestApplyProjectionWithoutEditsKeepsSource(t *testing.T) {
	messages := []map[string]any{{"role": "user", "content": []any{map[string]any{"type": "text"}}}}
	for _, projection := range []MessageProjection{{}, {Messages: json.RawMessage(`[]`), Inspections: json.RawMessage(`null`)}} {
		result, err := ApplyProjection(messages, projection, TranscriptHost[map[string]any]{})
		if err != nil {
			t.Fatal(err)
		}
		if len(result) != 1 || projectionMapIdentity(result[0]) != projectionMapIdentity(messages[0]) {
			t.Fatal("empty projection changed the transcript")
		}
		if &result[0] != &messages[0] {
			t.Fatal("empty projection copied the transcript slice")
		}
	}
}

func TestApplyProjectionRejectsInvalidPositions(t *testing.T) {
	messages := []map[string]any{{"role": "user", "content": []any{map[string]any{"type": "text"}}}}
	cases := map[string]MessageProjection{
		"negative message": {Replacements: []Replacement{{MessageIndex: -1, PartIndex: 0}}},
		"past message":     {Replacements: []Replacement{{MessageIndex: 1, PartIndex: 0}}},
		"negative part":    {Replacements: []Replacement{{MessageIndex: 0, PartIndex: -1}}},
		"past part":        {Replacements: []Replacement{{MessageIndex: 0, PartIndex: 1}}},
	}
	for name, projection := range cases {
		if _, err := ApplyProjection(messages, projection, projectionMapHost(nil)); err == nil {
			t.Fatalf("%s: invalid position accepted", name)
		}
	}
}

func TestApplyProjectionRequiresHost(t *testing.T) {
	messages := []map[string]any{{"role": "user", "content": []any{map[string]any{"type": "text"}}}}
	projection := MessageProjection{Replacements: []Replacement{{MessageIndex: 0, PartIndex: 0, Content: json.RawMessage(`{}`)}}}
	if _, err := ApplyProjection(messages, projection, TranscriptHost[map[string]any]{}); !errors.Is(err, ErrProjectionHostUnavailable) {
		t.Fatalf("missing host not reported: %v", err)
	}
}

func TestApplyProjectionPropagatesHostErrors(t *testing.T) {
	host := projectionMapHost(nil)
	broken := host
	broken.ReplacePart = func(map[string]any, int, json.RawMessage) (map[string]any, error) {
		return nil, errors.New("replace failed")
	}
	messages := []map[string]any{{"role": "user", "content": []any{map[string]any{"type": "text"}}}}
	projection := MessageProjection{Replacements: []Replacement{{MessageIndex: 0, PartIndex: 0, Content: json.RawMessage(`{}`)}}}
	if _, err := ApplyProjection(messages, projection, broken); err == nil {
		t.Fatal("replace error swallowed")
	}
	appended := MessageProjection{AppendMessages: []json.RawMessage{json.RawMessage(`{"role":"user"}`)}}
	if _, err := ApplyProjection(messages, appended, host); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyProjection(messages, MessageProjection{AppendMessages: []json.RawMessage{json.RawMessage(`{`)}}, host); err == nil {
		t.Fatal("append decode error swallowed")
	}
}

func TestApplyProjectionPreservesConcreteMessageValues(t *testing.T) {
	nested := []any{map[string]any{"width": 512}}
	parts := []any{
		map[string]any{"type": "text", "text": "receipt"},
		map[string]any{"type": "image_url", "image_url": map[string]string{"url": "resource:r"}},
	}
	messages := []map[string]any{
		{"role": "user", "content": parts, "count": 3, "bytes": int64(9007199254740993), "ratio": 1.25, "literal": json.Number("9007199254740993"), "nested": nested},
	}
	result, err := ApplyProjection(messages, MessageProjection{Replacements: []Replacement{{MessageIndex: 0, PartIndex: 1, Content: json.RawMessage(`{"type":"text","text":"replaced"}`)}}}, projectionMapHost(nil))
	if err != nil {
		t.Fatal(err)
	}
	message := result[0]
	for key, want := range map[string]any{"count": 3, "bytes": int64(9007199254740993), "ratio": 1.25, "literal": json.Number("9007199254740993")} {
		got := message[key]
		if reflect.TypeOf(got) != reflect.TypeOf(want) || got != want {
			t.Fatalf("%s degraded: %#v", key, got)
		}
	}
	if projectionPartsIdentity(message["nested"].([]any)) != projectionPartsIdentity(nested) || projectionMapIdentity(nested[0].(map[string]any)) != projectionMapIdentity(message["nested"].([]any)[0].(map[string]any)) {
		t.Fatal("nested object array was re-encoded")
	}
	replaced := message["content"].([]any)
	if replaced[0].(map[string]any)["text"] != "receipt" || projectionMapIdentity(replaced[0].(map[string]any)) != projectionMapIdentity(parts[0].(map[string]any)) {
		t.Fatal("untouched part lost its identity")
	}
	if projectionPartsIdentity(parts) == projectionPartsIdentity(replaced) {
		t.Fatal("source parts slice was shared with the changed message")
	}
	if parts[1].(map[string]any)["type"] != "image_url" {
		t.Fatal("source parts slice was mutated")
	}
}
