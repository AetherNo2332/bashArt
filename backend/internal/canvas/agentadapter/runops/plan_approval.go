package runops

import (
	"encoding/json"
	"fmt"
	"yingce/backend/internal/agent/checkpointpatch"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
)

type PlanApprovalTransition struct {
	Status  string
	Changes []checkpointpatch.Change
	Event   FacadeEvent
}

// RequestPlanApproval constructs the pending approval and event together. The
// caller applies both under the original run revision CAS, before saving.
func RequestPlanApproval(checkpoint json.RawMessage, runID string, step, callIndex int, call canvasruntime.Call, preview agentadapter.MutationPreview) (PlanApprovalTransition, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(checkpoint, &fields); err != nil {
		return PlanApprovalTransition{}, err
	}
	if fields == nil {
		return PlanApprovalTransition{}, ErrUnavailable
	}
	id := fmt.Sprintf("%s-%d-%d", runID, step, callIndex)
	approval, err := json.Marshal(struct {
		ID       string                       `json:"approvalId"`
		Call     canvasruntime.Call           `json:"call"`
		CallHash string                       `json:"callHash"`
		Preview  agentadapter.MutationPreview `json:"preview"`
	}{id, call, canvasruntime.ApprovalCallHash(call), preview})
	if err != nil {
		return PlanApprovalTransition{}, err
	}
	payload, err := json.Marshal(struct {
		ApprovalID string                       `json:"approvalId"`
		ToolName   string                       `json:"toolName"`
		Arguments  json.RawMessage              `json:"arguments"`
		Preview    agentadapter.MutationPreview `json:"preview"`
		Text       string                       `json:"text"`
	}{id, call.Function.Name, json.RawMessage(call.Function.Arguments), preview, preview.Description})
	if err != nil {
		return PlanApprovalTransition{}, err
	}
	return PlanApprovalTransition{Status: "waiting_approval", Changes: []checkpointpatch.Change{
		{Path: []string{"approval"}, Before: fields["approval"], After: approval},
	}, Event: FacadeEvent{RunID: runID, Kind: "approval_requested", Payload: payload}}, nil
}
