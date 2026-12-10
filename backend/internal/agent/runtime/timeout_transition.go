package runtime

import (
	"encoding/json"
	"yingce/backend/internal/kernel"
)

type TimeoutDecision struct {
	Status, FailureMessage      string
	CleanupPending              bool
	FailureTaskID, FailureNudge string
	DropInterjectionReason      string
	EventPayload                json.RawMessage
}

func FailStepTimeout(taskID, text, reason string) TimeoutDecision {
	raw, _ := json.Marshal(struct {
		Reason string `json:"reason"`
		Text   string `json:"text"`
		TaskID string `json:"taskId"`
	}{reason, text, taskID})
	return TimeoutDecision{Status: "failed", FailureMessage: kernel.TruncateRunes(text, 1000), CleanupPending: true, FailureTaskID: taskID, DropInterjectionReason: "本轮已结束：" + kernel.TruncateRunes(text, 120), EventPayload: raw}
}
