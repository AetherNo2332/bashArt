package vision

import (
	"encoding/json"

	"yingce/backend/internal/provider"
)

type contentInspection struct {
	Receipt     map[string]json.RawMessage
	ImageURL    string
	ResourceSHA string
}

// ContentParts renders alternating receipt captions and image references.
func ContentParts(inspections json.RawMessage) (json.RawMessage, error) {
	var items []contentInspection
	if len(inspections) > 0 {
		if err := json.Unmarshal(inspections, &items); err != nil {
			return nil, err
		}
	}
	return inspectionContentParts(items)
}

func inspectionContentParts(items []contentInspection) (json.RawMessage, error) {
	parts := make([]json.RawMessage, 0, len(items)*2)
	for index, item := range items {
		receipt, err := json.Marshal(item.Receipt)
		if err != nil {
			return nil, err
		}
		text, _ := json.Marshal(struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}{Type: "text", Text: provider.VisionImageCaption(index) + string(receipt)})
		image, _ := json.Marshal(struct {
			Type  string            `json:"type"`
			Image map[string]string `json:"image_url"`
		}{Type: "image_url", Image: map[string]string{"url": item.ImageURL}})
		parts = append(parts, text, image)
	}
	return json.Marshal(parts)
}

// DeliveredImageSHA256 extracts valid node/SHA receipts paired with user images.
func DeliveredImageSHA256(messages json.RawMessage) (map[string]string, error) {
	_, parsed, err := parseMessages(messages)
	if err != nil {
		return nil, err
	}
	result := map[string]string{}
	for _, message := range parsed {
		if rawString(message.fields["role"]) != "user" {
			continue
		}
		var receipt map[string]any
		for _, raw := range message.parts {
			var part struct {
				Type string `json:"type"`
				Text string `json:"text"`
			}
			if json.Unmarshal(raw, &part) != nil {
				continue
			}
			switch part.Type {
			case "text":
				receipt = cloudAgentImageReceipt(part.Text)
			case "image_url":
				if nodeID, sha := stringValue(receipt["nodeId"]), stringValue(receipt["sha256"]); nodeID != "" && cloudAgentSHA256(sha) {
					result[nodeID] = sha
				}
				receipt = nil
			}
		}
	}
	return result, nil
}
