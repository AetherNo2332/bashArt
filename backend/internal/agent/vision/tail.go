package vision

import (
	"bytes"
	"encoding/json"
	"strings"
)

type Delivery struct {
	NodeID    string `json:"nodeId"`
	SHA256    string `json:"sha256"`
	Signature string `json:"signature,omitempty"`
}

type TailProjection struct {
	// Messages is a JSON view. AppendMessages lets hosts retain their original prefix.
	Messages       json.RawMessage
	Deliveries     []Delivery
	AppendMessages []json.RawMessage
}

// AppendDeliveryMessages updates receipt delivery flags and appends model-facing
// messages. Its caller must first validate each image's current business binding.
func AppendDeliveryMessages(messages, inspections json.RawMessage, notes []string) (TailProjection, error) {
	encoded, _, err := parseMessages(messages)
	if err != nil {
		return TailProjection{}, err
	}
	var items []contentInspection
	if len(inspections) > 0 {
		if err := json.Unmarshal(inspections, &items); err != nil {
			return TailProjection{}, err
		}
	}
	result := TailProjection{}
	appendContent := func(content json.RawMessage) error {
		message := struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
			Source  string          `json:"agentContextSource"`
		}{Role: "user", Content: content, Source: "runtime"}
		raw, err := json.Marshal(message)
		if err == nil {
			encoded = append(encoded, raw)
			result.AppendMessages = append(result.AppendMessages, bytes.Clone(raw))
		}
		return err
	}
	if len(notes) > 0 {
		content, err := json.Marshal("【本次图片交付】" + strings.Join(notes, "\n"))
		if err != nil {
			return TailProjection{}, err
		}
		if err := appendContent(content); err != nil {
			return TailProjection{}, err
		}
	}
	for index, item := range items {
		receipt := item.Receipt
		if receipt == nil {
			receipt = map[string]json.RawMessage{}
		}
		result.Deliveries = append(result.Deliveries, Delivery{NodeID: rawString(receipt["nodeId"]), SHA256: item.ResourceSHA, Signature: rawString(receipt["contentSignature"])})
		delete(receipt, "imagePending")
		receipt["imageAttached"] = json.RawMessage(`true`)
		receipt["note"], _ = json.Marshal("本次已附送此图。观察后可提交 nodeId、sha256 和 summary 保存摘要。")
		items[index].Receipt = receipt
	}
	if len(items) > 0 {
		content, err := inspectionContentParts(items)
		if err != nil {
			return TailProjection{}, err
		}
		if err := appendContent(content); err != nil {
			return TailProjection{}, err
		}
	}
	if len(notes) == 0 && len(items) == 0 {
		result.Messages = bytes.Clone(messages)
		return result, nil
	}
	result.Messages, err = json.Marshal(encoded)
	return result, err
}
