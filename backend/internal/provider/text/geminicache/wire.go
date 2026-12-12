package geminicache

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Keep every non-body field as raw JSON, including request file metadata.
// UseNumber prevents a stable prefix integer from becoming a float64.
type requestWire struct {
	fields map[string]json.RawMessage
	body   map[string]any
}

func decodeRequest(raw json.RawMessage) (*requestWire, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, fmt.Errorf("复制 Gemini Agent 请求体失败：%w", err)
	}
	if fields == nil {
		return nil, errors.New("Gemini Agent 请求必须是 JSON 对象")
	}
	var body map[string]any
	if value := fields["body"]; len(value) > 0 {
		decoder := json.NewDecoder(bytes.NewReader(value))
		decoder.UseNumber()
		if err := decoder.Decode(&body); err != nil {
			return nil, fmt.Errorf("Gemini Agent 请求体必须是 JSON 对象：%w", err)
		}
	}
	return &requestWire{fields: fields, body: body}, nil
}
func (w *requestWire) cached(name string) (json.RawMessage, error) {
	delete(w.body, "systemInstruction")
	delete(w.body, "tools")
	delete(w.body, "toolConfig")
	w.body["cachedContent"] = name
	raw, err := json.Marshal(w.body)
	if err != nil {
		return nil, err
	}
	w.fields["body"] = raw
	return json.Marshal(w.fields)
}
func cachedName(raw json.RawMessage) string {
	w, err := decodeRequest(raw)
	if err != nil {
		return ""
	}
	name, _ := w.body["cachedContent"].(string)
	return strings.TrimSpace(name)
}
