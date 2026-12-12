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

// TimeoutTransition clears approval but deliberately retains active task/call
// identity: cleanup uses those bindings to settle children and reserved usage.
type TimeoutTransition struct {
	Decision      TimeoutDecision
	ClearApproval bool
	Event         RuntimeEvent
}

func PlanStepTimeout(taskID, text, reason string) TimeoutTransition {
	decision := FailStepTimeout(taskID, text, reason)
	return TimeoutTransition{Decision: decision, ClearApproval: true,
		Event: RuntimeEvent{Kind: "run_failed", Payload: decision.EventPayload}}
}

func FailStepTimeout(taskID, text, reason string) TimeoutDecision {
	raw, _ := json.Marshal(struct {
		Reason string `json:"reason"`
		Text   string `json:"text"`
		TaskID string `json:"taskId"`
	}{reason, text, taskID})
	return TimeoutDecision{Status: "failed", FailureMessage: kernel.TruncateRunes(text, 1000), CleanupPending: true, FailureTaskID: taskID, DropInterjectionReason: "本轮已结束：" + kernel.TruncateRunes(text, 120), EventPayload: raw}
}
