package conversation

import (
	"encoding/json"
)

const HandoffFrameBytes = 8 << 10
const HandoffKind = "run_handoff"

type HandoffChange struct {
	Operation   string   `json:"operation"`
	NodeIDs     []string `json:"nodeIds,omitempty"`
	NodeTitles  []string `json:"nodeTitles,omitempty"`
	ActionCount int      `json:"actionCount"`
}
type DeliveredInterjection struct {
	MessageID string
	Text      string
}

func IsDeliveredInterjection(role, source, content string, events []DeliveredInterjection, committedIDs []string) bool {
	if role != "user" {
		return false
	}
	if source == "user_interjection" {
		return true
	}
	for _, event := range events {
		if event.MessageID == "" || event.Text == "" || content != "【用户插话】"+event.Text {
			continue
		}
		for _, id := range committedIDs {
			if id == event.MessageID {
				return true
			}
		}
	}
	return false
}
func truncateHandoffRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) > limit {
		return string(runes[:limit]) + "..."
	}
	return value
}

// HandoffFrame is a bounded server-authored handoff. It reports
// observed facts and never authorizes replaying a write or paid task.
type HandoffFrame struct {
	Source               string          `json:"source"`
	Kind                 string          `json:"kind"`
	ParentRunID          string          `json:"parentRunId"`
	Status               string          `json:"status"`
	FailureReason        string          `json:"failureReason,omitempty"`
	SubmittedTaskIDs     []string        `json:"submittedTaskIds,omitempty"`
	CanvasChanges        []HandoffChange `json:"canvasChanges,omitempty"`
	OmittedCanvasChanges int             `json:"omittedCanvasChanges,omitempty"`
	Authority            string          `json:"authority"`
}

func EncodeHandoffFrame(frame HandoffFrame) string {
	encoded, _ := json.Marshal(frame)
	if len(encoded) <= HandoffFrameBytes {
		return string(encoded)
	}
	dropped := 0
	for len(frame.CanvasChanges) > 0 {
		frame.CanvasChanges = frame.CanvasChanges[1:]
		dropped++
		frame.OmittedCanvasChanges += 1
		if len(frame.CanvasChanges) == 0 {
			frame.CanvasChanges = nil
		}
		encoded, _ = json.Marshal(frame)
		if len(encoded) <= HandoffFrameBytes {
			return string(encoded)
		}
	}
	// 连一条改动都放不下：保留事实字段本身（状态/失败原因/已提交任务）。
	encoded, _ = json.Marshal(frame)
	if len(encoded) > HandoffFrameBytes {
		frame.FailureReason = truncateHandoffRunes(frame.FailureReason, 120)
		encoded, _ = json.Marshal(frame)
	}
	_ = dropped
	return string(encoded)
}
