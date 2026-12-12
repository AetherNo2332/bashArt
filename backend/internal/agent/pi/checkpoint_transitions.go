package pi

import (
	"encoding/json"
	"yingce/backend/internal/agent/interjection"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
)

// DeliverCheckpointInterjections is called inside the message/session CAS. It
// keeps opaque pending entries intact while acknowledging only verified text.
func DeliverCheckpointInterjections(checkpoint agentruntime.Checkpoint, ids []string, content json.RawMessage, pending []InterjectionDelivery) (agentruntime.Checkpoint, []InterjectionDelivery, error) {
	if len(ids) == 0 {
		return checkpoint, nil, nil
	}
	_, delivered, err := AcknowledgeInterjections(ids, content, pending)
	if err != nil {
		return agentruntime.Checkpoint{}, nil, err
	}
	var view struct {
		Pending []json.RawMessage `json:"pendingInterjections"`
		Recent  []string          `json:"interjectionIds"`
	}
	if err := json.Unmarshal(checkpoint.Raw, &view); err != nil {
		return agentruntime.Checkpoint{}, nil, err
	}
	acknowledged := make(map[string]bool, len(delivered))
	for _, item := range delivered {
		acknowledged[item.ID] = true
		view.Recent = interjection.Remember(view.Recent, item.ID)
	}
	remaining := make([]json.RawMessage, 0, len(view.Pending))
	matched := make(map[string]bool, len(delivered))
	for _, raw := range view.Pending {
		var item struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			return agentruntime.Checkpoint{}, nil, err
		}
		if !acknowledged[item.ID] {
			remaining = append(remaining, raw)
		} else {
			if matched[item.ID] {
				return agentruntime.Checkpoint{}, nil, kernel.Forbidden("Pi pending interjection identity is duplicated")
			}
			matched[item.ID] = true
		}
	}
	if len(matched) != len(acknowledged) {
		return agentruntime.Checkpoint{}, nil, kernel.Forbidden("Pi pending interjection checkpoint changed")
	}
	next, err := patchCheckpoint(checkpoint, fieldValue("pendingInterjections", remaining), fieldValue("interjectionIds", view.Recent),
		fieldValue("completionNudgeAttempt", 0), fieldValue("completionNudges", 0), fieldValue("completionNudgeFingerprint", ""),
		checkpointValue{path: []string{"canonical", "toolChoice"}, value: "auto"})
	return next, delivered, err
}

// RecoverOverflowCheckpoint binds a task-less overflow message to the exact
// failed active task. The caller supplies an owner-scoped task read.
func RecoverOverflowCheckpoint(checkpoint agentruntime.Checkpoint, read func(string) (NativeTask, string, error)) (agentruntime.Checkpoint, error) {
	if read == nil {
		return agentruntime.Checkpoint{}, ErrOwnerUnavailable
	}
	var view struct {
		Active  string `json:"activeTaskId"`
		Failure string `json:"piModelFailureTaskId"`
	}
	if err := json.Unmarshal(checkpoint.Raw, &view); err != nil {
		return agentruntime.Checkpoint{}, err
	}
	task, taskError, err := read(view.Failure)
	if err != nil || view.Failure == "" || task.ID != view.Failure || view.Active != task.ID || !ModelTaskContextOverflow(task.Status, taskError) {
		return agentruntime.Checkpoint{}, kernel.Forbidden("Pi overflow recovery checkpoint has no matching failed task")
	}
	return patchCheckpoint(checkpoint, fieldValue("activeTaskId", ""), fieldValue("piModelStepFingerprint", ""))
}

// ApplyFailureRecovery records the retry ladder decision without clearing an
// overflow task before its recovery message has been checkpointed.
func ApplyFailureRecovery(checkpoint agentruntime.Checkpoint, taskID string, retry FailureRetry, decision TurnDecision, clearActive bool) (agentruntime.Checkpoint, error) {
	values := []checkpointValue{fieldValue("emptyOutputNudged", retry.EmptyNudged), fieldValue("emptyOutputEscalated", retry.EmptyEscalated),
		fieldValue("streamStallRetried", retry.StallRetried), fieldValue("forceThinkingOff", retry.ForceThinkingOff),
		fieldValue("boostStepOutputBudget", retry.BoostOutput), fieldValue("piModelFailureTaskId", taskID), fieldValue("piModelFailureNudge", decision.Nudge)}
	if decision.Status == "continue" {
		values = append(values, fieldValue("calls", nil), fieldValue("callIndex", 0))
		if clearActive {
			values = append(values, fieldValue("activeTaskId", ""), fieldValue("piModelStepFingerprint", ""))
		}
	}
	return patchCheckpoint(checkpoint, values...)
}
