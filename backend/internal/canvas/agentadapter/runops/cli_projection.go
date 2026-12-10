package runops

import (
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
)

// CLIApprovalFromCheckpoint keeps approval projection next to CLI admission.
// No checkpoint fields are written by this read-only projection.
func CLIApprovalFromCheckpoint(checkpoint json.RawMessage) (*CLIApproval, error) {
	var state struct {
		Approval *struct {
			ID       string             `json:"approvalId"`
			Decision string             `json:"decision"`
			Call     canvasruntime.Call `json:"call"`
			Preview  json.RawMessage    `json:"preview"`
		} `json:"approval"`
	}
	if err := json.Unmarshal(checkpoint, &state); err != nil {
		return nil, err
	}
	if state.Approval == nil {
		return nil, nil
	}
	a := state.Approval
	return &CLIApproval{ID: a.ID, Decision: a.Decision, Call: a.Call, Preview: a.Preview}, nil
}
