package pi

import (
	"encoding/json"
	"strings"
)

type HistoricalImage struct{ Key, Caption string }

// HistoricalMessageImages is a read projection. The owner returns only the
// image positions to redact; the canonical codec retains every other value.
type HistoricalMessageImages struct {
	Role   string
	Images []HistoricalImagePosition
}
type HistoricalImagePosition struct {
	Index int
	Image HistoricalImage
}
type HistoricalImageReplacement struct{ MessageIndex, PartIndex int }

func HistoricalImageReplacements(messages []HistoricalMessageImages, historical map[HistoricalImage]bool, authorized map[string]bool) []HistoricalImageReplacement {
	var changes []HistoricalImageReplacement
	for i, message := range messages {
		if message.Role != "user" {
			continue
		}
		for _, part := range message.Images {
			if historical[part.Image] && !authorized[part.Image.Key] {
				changes = append(changes, HistoricalImageReplacement{MessageIndex: i, PartIndex: part.Index})
			}
		}
	}
	return changes
}

func HistoricalImageAt(parts []json.RawMessage, index int) HistoricalImage {
	if index == 0 || index >= len(parts) {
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

func HistoricalCanvasImages(branch []CompactionEntry, owners map[string]string, runID string) (map[HistoricalImage]bool, error) {
	images := map[HistoricalImage]bool{}
	for _, entry := range branch {
		if entry.Type != "message" || !strings.Contains(string(entry.Message), "image_url") {
			continue
		}
		var message struct {
			Role          string            `json:"role"`
			CanvasContent []json.RawMessage `json:"canvasContent"`
		}
		if err := json.Unmarshal(entry.Message, &message); err != nil {
			return nil, err
		}
		if message.Role != "user" {
			continue
		}
		for index := range message.CanvasContent {
			if image := HistoricalImageAt(message.CanvasContent, index); image.Key != "" {
				images[image] = owners[entry.ID] != "" && owners[entry.ID] != runID
			}
		}
	}
	return images, nil
}
