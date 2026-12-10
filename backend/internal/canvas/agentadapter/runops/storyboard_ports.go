package runops

import (
	"encoding/json"
	"fmt"
	"yingce/backend/internal/agent/checkpointpatch"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/model"
)

// StoryboardCommit changes only owned checkpoint fields and stages receipts/events.
type StoryboardCommit struct {
	Changes         []checkpointpatch.Change
	Call            canvasruntime.Call
	Result          json.RawMessage
	Cause           error
	HasReceipt      bool
	EventKind       string
	Event           json.RawMessage
	WaitingApproval bool
	SplitReceipt    bool
}
type StoryboardBridge struct {
	Read     func(canvasruntime.Call) (json.RawMessage, error)
	Commit   func(*model.CloudAgentExecution, StoryboardCommit) error
	Recorder canvasruntime.MutationRecorder
}

func StoryboardApproval(checkpoint json.RawMessage, runID string, preview agentadapter.MutationPreview) (StoryboardCommit, error) {
	var view SplitView
	if err := json.Unmarshal(checkpoint, &view); err != nil {
		return StoryboardCommit{}, err
	}
	if view.CallIndex < 0 || view.CallIndex >= len(view.Calls) {
		return StoryboardCommit{}, ErrUnavailable
	}
	call := view.Calls[view.CallIndex]
	approval := struct {
		ID        string                       `json:"approvalId"`
		Call      canvasruntime.Call           `json:"call"`
		CallHash  string                       `json:"callHash"`
		Preview   agentadapter.MutationPreview `json:"preview"`
		QuoteHash string                       `json:"quoteHash"`
	}{fmt.Sprintf("%s-%d-%d", runID, view.Step, view.CallIndex), call, canvasruntime.ApprovalCallHash(call), preview, ""}
	raw, err := json.Marshal(approval)
	if err != nil {
		return StoryboardCommit{}, err
	}
	changes, err := splitChanges(checkpoint, map[string]json.RawMessage{"approval": raw})
	if err != nil {
		return StoryboardCommit{}, err
	}
	event, err := json.Marshal(struct {
		ApprovalID string                       `json:"approvalId"`
		ToolName   string                       `json:"toolName"`
		Arguments  json.RawMessage              `json:"arguments"`
		Preview    agentadapter.MutationPreview `json:"preview"`
		Text       string                       `json:"text"`
	}{approval.ID, "storyboard", json.RawMessage(call.Function.Arguments), preview, preview.Description})
	return StoryboardCommit{Changes: changes, EventKind: "approval_requested", Event: event, WaitingApproval: true}, err
}
