package canvasruntime

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
)

var truncateRunes = kernel.TruncateRunes

func stringValue(value any) string {
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "<nil>" {
		return ""
	}
	return text
}

func stringField(payload map[string]interface{}, key string) string {
	return generation.StringField(payload, key)
}

func creationMaps(value any) []map[string]any {
	result := []map[string]any{}
	switch items := value.(type) {
	case []any:
		for _, v := range items {
			if m, ok := v.(map[string]any); ok {
				result = append(result, m)
			}
		}
	case []map[string]any:
		result = items
	}
	return result
}

func creationObjects(value any) (map[string]map[string]any, error) {
	list, ok := value.([]any)
	if !ok {
		return nil, BadAuthRequest("画布节点或连线格式无效")
	}
	out := map[string]map[string]any{}
	for _, raw := range list {
		item, ok := raw.(map[string]any)
		if !ok {
			return nil, BadAuthRequest("画布对象格式无效")
		}
		id := stringValue(item["id"])
		if id == "" || out[id] != nil {
			return nil, BadAuthRequest("画布对象 ID 缺失或重复")
		}
		out[id] = item
	}
	return out, nil
}

func creationDocument(raw string) (map[string]any, error) {
	var doc map[string]any
	err := json.Unmarshal([]byte(raw), &doc)
	if doc == nil && err == nil {
		return nil, BadAuthRequest("画布文档格式无效")
	}
	return doc, err
}

func creationHash(value any) string {
	b, _ := json.Marshal(value)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func marshalJSONNoHTMLEscape(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte("\n")), nil
}

func cloudAgentNodeMetadata(node map[string]any) map[string]any {
	meta, _ := node["metadata"].(map[string]any)
	if meta == nil {
		meta = map[string]any{}
		node["metadata"] = meta
	}
	return meta
}

func cloudAgentApprovalNodeTitle(node map[string]any, typeLabel string) string {
	title := truncateRunes(strings.TrimSpace(stringValue(node["title"])), 120)
	if title != "" {
		return title
	}
	return "未命名" + typeLabel
}
