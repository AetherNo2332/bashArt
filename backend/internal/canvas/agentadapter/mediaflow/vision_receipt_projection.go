package mediaflow

import (
	"encoding/json"
	"strings"
)

type DeliveredReceiptProjection interface {
	MessageCount() int
	PartCount(int) int
	Part(message, part int) (kind, text string)
	MarkDelivered(string)
}

func ProjectDeliveredReceipts(port DeliveredReceiptProjection) {
	if missingVisionProjection(port) {
		return
	}
	for message := 0; message < port.MessageCount(); message++ {
		pending := ""
		for part := 0; part < port.PartCount(message); part++ {
			kind, text := port.Part(message, part)
			switch kind {
			case "text":
				if id := projectionReceiptNodeID(text); id != "" {
					pending = id
				}
			case "image_url":
				if pending != "" {
					port.MarkDelivered(pending)
				}
			}
		}
	}
}

func projectionReceiptNodeID(value string) string {
	if start := strings.Index(value, "{"); start >= 0 {
		var receipt map[string]any
		if json.NewDecoder(strings.NewReader(value[start:])).Decode(&receipt) == nil && receipt != nil {
			return stringValue(receipt["nodeId"])
		}
	}
	const marker = `{"nodeId":"`
	index := strings.Index(value, marker)
	if index < 0 {
		return ""
	}
	rest := value[index+len(marker):]
	end := strings.Index(rest, `"`)
	if end <= 0 {
		return ""
	}
	return rest[:end]
}

type ImageNodeProjection interface {
	NodeCount() int
	NodeKind(int) string
}

func CountImageNodes(port ImageNodeProjection) int {
	if missingVisionProjection(port) {
		return 0
	}
	count := 0
	for index := 0; index < port.NodeCount(); index++ {
		if port.NodeKind(index) == "image" {
			count++
		}
	}
	return count
}
