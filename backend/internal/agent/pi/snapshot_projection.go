package pi

import (
	"encoding/json"
)

type SnapshotToolsPort interface {
	Allowed(string) bool
	Category(string) string
}

func SnapshotToolSpecs(raw json.RawMessage, port SnapshotToolsPort) ([]ToolSpec, error) {
	if missingPort(port) {
		return nil, ErrRuntimeUnavailable
	}
	var tools []json.RawMessage
	if err := json.Unmarshal(raw, &tools); err != nil {
		return nil, err
	}
	out := make([]ToolSpec, 0, len(tools))
	for _, raw := range tools {
		var tool struct {
			Function struct {
				Name        string          `json:"name"`
				Description string          `json:"description"`
				Parameters  json.RawMessage `json:"parameters"`
			} `json:"function"`
		}
		if err := json.Unmarshal(raw, &tool); err != nil {
			return nil, err
		}
		f := tool.Function
		var schema map[string]json.RawMessage
		if f.Name == "" || json.Unmarshal(f.Parameters, &schema) != nil || schema == nil {
			continue
		}
		out = append(out, ToolSpec{Name: f.Name, Description: f.Description, Parameters: f.Parameters, Category: port.Category(f.Name), Allowed: port.Allowed(f.Name)})
	}
	return out, nil
}
func RunContextMessages(raw json.RawMessage, sourceKey string) ([]RunContextMessage, error) {
	var fields []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	out := make([]RunContextMessage, 0, len(fields))
	// Decode text fields independently: non-text content is ignored as before.
	for i, field := range fields {
		var source, content string
		_ = json.Unmarshal(field[sourceKey], &source)
		if source == "" {
			continue
		}
		_ = json.Unmarshal(field["content"], &content)
		out = append(out, RunContextMessage{Source: source, Content: content, Index: i})
	}
	return out, nil
}
func CanonicalImageKeys(raw json.RawMessage) []string {
	var canonical struct {
		Messages []json.RawMessage `json:"messages"`
	}
	if json.Unmarshal(raw, &canonical) != nil {
		return nil
	}
	var keys []string
	for _, raw := range canonical.Messages {
		keys = append(keys, imageMessageKeys(raw)...)
	}
	return keys
}
func imageMessageKeys(raw json.RawMessage) []string {
	var message struct {
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &message) != nil {
		return nil
	}
	var parts []json.RawMessage
	if json.Unmarshal(message.Content, &parts) != nil {
		return nil
	}
	var keys []string
	for _, raw := range parts {
		var part struct {
			Type  string          `json:"type"`
			Image json.RawMessage `json:"image_url"`
		}
		if json.Unmarshal(raw, &part) != nil || part.Type != "image_url" {
			continue
		}
		var image struct {
			URL string `json:"url"`
		}
		if json.Unmarshal(part.Image, &image) == nil {
			keys = append(keys, image.URL)
		}
	}
	return keys
}
