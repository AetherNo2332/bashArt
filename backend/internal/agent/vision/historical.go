package vision

import (
	"encoding/json"
	"strings"
)

// HistoricalImage identifies a previously delivered image, including its caption.
type HistoricalImage struct{ Key, Caption string }

// HistoricalImageAt reads an image/receipt pair without interpreting business bindings.
func HistoricalImageAt(parts []json.RawMessage, index int) HistoricalImage {
	if index <= 0 || index >= len(parts) {
		return HistoricalImage{}
	}
	var part struct {
		Type  string `json:"type"`
		Image struct {
			URL string `json:"url"`
		} `json:"image_url"`
	}
	var caption struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(parts[index], &part) != nil || part.Type != "image_url" || json.Unmarshal(parts[index-1], &caption) != nil || caption.Type != "text" || !strings.HasPrefix(part.Image.URL, "resource:") {
		return HistoricalImage{}
	}
	start := strings.Index(caption.Text, "{")
	if start < 0 {
		return HistoricalImage{}
	}
	var receipt struct {
		NodeID string `json:"nodeId"`
	}
	if json.NewDecoder(strings.NewReader(caption.Text[start:])).Decode(&receipt) != nil || receipt.NodeID == "" {
		return HistoricalImage{}
	}
	return HistoricalImage{Key: part.Image.URL, Caption: caption.Text}
}

// ProjectHistoricalMessages redacts only images identified by the host as historical
// and absent from its current authorization set. Business scope remains host-owned.
func ProjectHistoricalMessages(messages json.RawMessage, historical map[HistoricalImage]bool, authorized map[string]bool) (MessageProjection, error) {
	encoded, parsed, err := parseMessages(messages)
	if err != nil {
		return MessageProjection{}, err
	}
	projection := Projection{}
	for i, message := range parsed {
		if rawString(message.fields["role"]) != "user" {
			continue
		}
		for j := range message.parts {
			image := HistoricalImageAt(message.parts, j)
			if historical[image] && !authorized[image.Key] {
				projection.Replacements = append(projection.Replacements, Replacement{MessageIndex: i, PartIndex: j, Content: json.RawMessage(`{"type":"text","text":"这张历史图片已不再绑定于当前画布，未发送原图；需要图片时请重新读取当前节点。"}`)})
			}
		}
	}
	next, err := applyProjection(messages, encoded, parsed, projection)
	return MessageProjection{Messages: next, Replacements: projection.Replacements}, err
}
