package store

import (
	"encoding/json"
	"fmt"
	"strings"

	"bashart/backend/capability/channeladmin/api"
)

// 本文件是 store 内部的 JSON 文本 ↔ 领域值序列化/解析 helper。DB 列名保留
// 原有 *_json TEXT 列；空/缺省归一到现有 "[]" / "{}"，库内非法 JSON 显式报错。

func encodeStringSlice(v []string) string {
	if len(v) == 0 {
		return "[]"
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func decodeStringSlice(raw string) ([]string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	var out []string
	if err := json.Unmarshal([]byte(trimmed), &out); err != nil {
		return nil, fmt.Errorf("decode string slice: %w", err)
	}
	return out, nil
}

func encodeStringMap(v map[string]string) string {
	if len(v) == 0 {
		return "{}"
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func decodeStringMap(raw string) (map[string]string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	var out map[string]string
	if err := json.Unmarshal([]byte(trimmed), &out); err != nil {
		return nil, fmt.Errorf("decode headers map: %w", err)
	}
	return out, nil
}

func encodeTags(v []api.ModelTag) string {
	if len(v) == 0 {
		return "[]"
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func decodeTags(raw string) ([]api.ModelTag, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	var out []api.ModelTag
	if err := json.Unmarshal([]byte(trimmed), &out); err != nil {
		return nil, fmt.Errorf("decode tags: %w", err)
	}
	return out, nil
}

// encodeRawMessage serializes an opaque JSON snapshot; nil stores as "{}".
func encodeRawMessage(v json.RawMessage) string {
	trimmed := strings.TrimSpace(string(v))
	if trimmed == "" || trimmed == "null" {
		return "{}"
	}
	return trimmed
}

func decodeRawMessage(raw string) (json.RawMessage, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	var out json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &out); err != nil {
		return nil, fmt.Errorf("decode raw JSON: %w", err)
	}
	return out, nil
}

func encodeSelector(v api.PriceTierSelector) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func decodeSelector(raw string) (api.PriceTierSelector, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" || trimmed == "{}" {
		return api.PriceTierSelector{}, nil
	}
	var out api.PriceTierSelector
	if err := json.Unmarshal([]byte(trimmed), &out); err != nil {
		return api.PriceTierSelector{}, fmt.Errorf("decode selector: %w", err)
	}
	return out, nil
}
