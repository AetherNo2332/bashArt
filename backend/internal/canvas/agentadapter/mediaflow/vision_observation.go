package mediaflow

import (
	"strings"
	"yingce/backend/internal/kernel"
)

func cloudAgentObservationForNode(text, nodeID string, singleImageBatch bool) string {
	if strings.TrimSpace(text) == "" || strings.TrimSpace(nodeID) == "" {
		return ""
	}
	short := cloudAgentNodeIDShort(nodeID)
	for _, line := range strings.Split(text, "\n") {
		for _, sentence := range cloudAgentSplitSentences(line) {
			trimmed := strings.TrimSpace(sentence)
			if trimmed == "" || cloudAgentLooksLikeViewingPlan(trimmed) {
				continue
			}
			switch {
			case strings.Contains(trimmed, nodeID):
				return cloudAgentCleanObservation(strings.ReplaceAll(trimmed, nodeID, ""))
			case short != "" && strings.Contains(trimmed, short):
				return cloudAgentCleanObservation(strings.ReplaceAll(trimmed, short, ""))
			case singleImageBatch && cloudAgentRefersToTheImage(trimmed):
				return cloudAgentCleanObservation(trimmed)
			}
		}
	}
	return ""
}

func cloudAgentLooksLikeViewingPlan(sentence string) bool {
	for _, marker := range cloudAgentViewingPlanMarkers {
		if strings.Contains(sentence, marker) {
			return true
		}
	}
	return false
}

func cloudAgentRefersToTheImage(sentence string) bool {
	for _, reference := range cloudAgentImageReferenceWords {
		if strings.Contains(sentence, reference) {
			return true
		}
	}
	return false
}

func cloudAgentNodeIDShort(nodeID string) string {
	parts := strings.Split(strings.TrimSpace(nodeID), "-")
	if len(parts) < 2 {
		return ""
	}
	short := strings.TrimSpace(parts[len(parts)-1])
	if len(short) < 4 {
		return ""
	}
	return short
}

func cloudAgentSplitSentences(line string) []string {
	return strings.FieldsFunc(line, func(r rune) bool {
		switch r {
		case '。', '；', '！', '？', '.', ';', '!', '?', '\r':
			return true
		}
		return false
	})
}

func cloudAgentCleanObservation(sentence string) string {
	cleaned := strings.TrimSpace(sentence)
	cleaned = strings.TrimLeft(cleaned, "：:，,、-—（）()[]【】\"'“” ")
	cleaned = strings.TrimRight(cleaned, "：:，,、-—（）()[]【】\"'“” ")
	cleaned = strings.Join(strings.Fields(cleaned), " ")
	return kernel.TruncateRunes(cleaned, cloudAgentObservationMaxRunes)
}

const cloudAgentObservationMaxRunes = 240

var cloudAgentViewingPlanMarkers = []string{"接下来", "下一步", "然后", "先看", "再看", "待看", "继续看", "准备看", "需要看", "还需", "尚未", "看一下", "查看一下", "重新查看", "refresh=true", "需要重新确认"}
var cloudAgentImageReferenceWords = []string{"这张图", "该图", "此图", "图中", "画面中", "这张画面"}

func ObservationForNode(text, nodeID string, single bool) string {
	return cloudAgentObservationForNode(text, nodeID, single)
}
