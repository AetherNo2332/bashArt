package canvasruntime

import (
	"strings"
	"yingce/backend/internal/agent/conversation"
)

const handoffChangeLimit = 12
const handoffNodeIDRunes = 64

type HandoffAction struct {
	NodeID       string
	TargetNodeID string
	Title        string
	TargetTitle  string
}
type HandoffEvent struct {
	Type      string
	Operation string
	Actions   []HandoffAction
}

func ContinuationChanges(events []HandoffEvent) ([]conversation.HandoffChange, int) {
	if events == nil {
		return nil, 0
	}
	changes := make([]conversation.HandoffChange, 0, handoffChangeLimit)
	total := 0
	for _, event := range events {
		if event.Type != "canvas_updated" {
			continue
		}
		total++
		if len(changes) >= handoffChangeLimit {
			continue
		}
		actions := event.Actions
		change := conversation.HandoffChange{
			Operation:   handoffOperation(event.Operation),
			ActionCount: len(actions), NodeIDs: []string{}, NodeTitles: []string{},
		}
		seenIDs, seenTitles := map[string]bool{}, map[string]bool{}
		for _, action := range actions {
			for _, value := range []string{action.NodeID, action.TargetNodeID} {
				if id := strings.TrimSpace(value); id != "" && !seenIDs[id] && len(change.NodeIDs) < 8 {
					seenIDs[id] = true
					change.NodeIDs = append(change.NodeIDs, truncateHandoffCanvasRunes(id, handoffNodeIDRunes))
				}
			}
			for _, value := range []string{action.Title, action.TargetTitle} {
				title := strings.TrimSpace(value)
				if title != "" && !seenTitles[title] && len(change.NodeTitles) < 4 {
					seenTitles[title] = true
					change.NodeTitles = append(change.NodeTitles, truncateHandoffCanvasRunes(title, 120))
				}
			}
		}
		changes = append(changes, change)
	}
	return changes, max(0, total-len(changes))
}

func truncateHandoffCanvasRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) > limit {
		return string(runes[:limit]) + "..."
	}
	return value
}

func handoffOperation(value string) string {
	if value != "" {
		return value
	}
	return "canvas_ops"
}
