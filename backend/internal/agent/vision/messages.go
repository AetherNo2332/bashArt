package vision

import (
	"bytes"
	"encoding/json"
	"fmt"

	"yingce/backend/internal/provider"
)

// MessageProjection includes positional edits for hosts retaining concrete Go values.
// Messages is a JSON view; hosts with an existing transcript should apply only
// Replacements and AppendMessages rather than decode that view over their state.
type MessageProjection struct {
	Messages       json.RawMessage
	Inspections    json.RawMessage
	Replacements   []Replacement
	AppendMessages []json.RawMessage
}

type messageJSON struct {
	fields map[string]json.RawMessage
	parts  []json.RawMessage
}

// ProjectMessages owns caption parsing, batching and replacement of image parts.
func ProjectMessages(messages json.RawMessage, budget Budget, delivered ...map[string]string) (MessageProjection, error) {
	encoded, parsed, err := parseMessages(messages)
	if err != nil {
		return MessageProjection{}, err
	}
	facts := make([]Message, len(parsed))
	for i, message := range parsed {
		facts[i] = Message{Role: rawString(message.fields["role"]), Content: rawString(message.fields["content"])}
		for index, raw := range message.parts {
			var part struct {
				Type  string `json:"type"`
				Image struct {
					URL string `json:"url"`
				} `json:"image_url"`
			}
			if json.Unmarshal(raw, &part) != nil || part.Type != "image_url" {
				continue
			}
			caption := partCaption(message.parts, index)
			receipt := PendingReceipt(caption)
			facts[i].Parts = append(facts[i].Parts, Part{Index: index, Kind: part.Type, URL: part.Image.URL, Caption: caption, Receipt: receipt, Stats: receiptStats(receipt)})
		}
	}
	projection, inspections, err := Project(facts, budget, delivered...)
	if err != nil {
		return MessageProjection{}, err
	}
	next, err := applyProjection(messages, encoded, parsed, projection)
	result := MessageProjection{Messages: next, Inspections: inspections, Replacements: projection.Replacements}
	if projection.AppendMessage != nil {
		result.AppendMessages = append(result.AppendMessages, bytes.Clone(projection.AppendMessage))
	}
	return result, err
}

func parseMessages(raw json.RawMessage) ([]json.RawMessage, []messageJSON, error) {
	if len(raw) == 0 {
		return nil, nil, nil
	}
	var encoded []json.RawMessage
	if err := json.Unmarshal(raw, &encoded); err != nil {
		return nil, nil, fmt.Errorf("decode vision messages: %w", err)
	}
	parsed := make([]messageJSON, len(encoded))
	for i, message := range encoded {
		if err := json.Unmarshal(message, &parsed[i].fields); err != nil {
			return nil, nil, fmt.Errorf("decode vision message %d: %w", i, err)
		}
		content := bytes.TrimSpace(parsed[i].fields["content"])
		if len(content) > 0 && content[0] == '[' {
			if err := json.Unmarshal(content, &parsed[i].parts); err != nil {
				return nil, nil, err
			}
		}
	}
	return encoded, parsed, nil
}

func applyProjection(original json.RawMessage, encoded []json.RawMessage, parsed []messageJSON, projection Projection) (json.RawMessage, error) {
	if len(projection.Replacements) == 0 && projection.AppendMessage == nil {
		return bytes.Clone(original), nil
	}
	changed := map[int]bool{}
	for _, replacement := range projection.Replacements {
		i, j := replacement.MessageIndex, replacement.PartIndex
		if i < 0 || i >= len(parsed) || j < 0 || j >= len(parsed[i].parts) {
			return nil, fmt.Errorf("vision replacement position out of range: %d:%d", i, j)
		}
		parsed[i].parts[j] = bytes.Clone(replacement.Content)
		changed[i] = true
	}
	for i := range changed {
		content, err := json.Marshal(parsed[i].parts)
		if err != nil {
			return nil, err
		}
		parsed[i].fields["content"] = content
		encoded[i], err = json.Marshal(parsed[i].fields)
		if err != nil {
			return nil, err
		}
	}
	if projection.AppendMessage != nil {
		encoded = append(encoded, projection.AppendMessage)
	}
	return json.Marshal(encoded)
}

func partCaption(parts []json.RawMessage, index int) string {
	if index <= 0 || index >= len(parts) {
		return ""
	}
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(parts[index-1], &fields)
	return rawString(fields["text"])
}

func rawString(raw json.RawMessage) string {
	var value any
	_ = json.Unmarshal(raw, &value)
	return stringValue(value)
}

func receiptStats(raw json.RawMessage) provider.VisionImageStats {
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(raw, &fields)
	number := func(key string) float64 {
		var value float64
		_ = json.Unmarshal(fields[key], &value)
		return value
	}
	return provider.VisionImageStats{Bytes: int64(number("bytes")), Width: number("width"), Height: number("height")}
}
