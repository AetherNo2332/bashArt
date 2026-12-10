package runops

import (
	"encoding/json"
	"errors"
	"fmt"
	"yingce/backend/internal/agent/checkpointpatch"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/kernel"
)

type ApprovalPreparation struct {
	Call                     canvasruntime.Call
	Preview                  agentadapter.MutationPreview
	ModelName                string
	Prepared, PublicPrepared json.RawMessage
}
type ApprovalCheckpoint interface {
	PrepareMedia(canvasruntime.Call) (ApprovalPreparation, error)
	PrepareCanvas(canvasruntime.Call) (ApprovalPreparation, error)
	PrepareWrite(canvasruntime.Call) (ApprovalPreparation, error)
	Apply([]checkpointpatch.Change) error
	PrepareCanvasOperations(canvasruntime.Call) (agentadapter.MutationPreview, error)
	PinPrepared(approvalID string, prepared json.RawMessage) error
	Requested(event json.RawMessage) error
	Save() error
	Failure(canvasruntime.Call, error) error
}
type ApprovalView struct {
	Calls     []canvasruntime.Call `json:"calls"`
	CallIndex int                  `json:"callIndex"`
	Step      int                  `json:"step"`
}
type ApprovalRecord struct {
	ID        string                       `json:"approvalId"`
	Call      canvasruntime.Call           `json:"call"`
	CallHash  string                       `json:"callHash,omitempty"`
	Preview   agentadapter.MutationPreview `json:"preview"`
	ModelName string                       `json:"modelName,omitempty"`
	Prepared  json.RawMessage              `json:"prepared,omitempty"`
}

// CheckpointWriteApproval performs preparation and approval identity selection
// in the caller's transaction. Only owned approval/call fields are patched.
func CheckpointWriteApproval(op ApprovalCheckpoint, checkpoint json.RawMessage, runID string, call canvasruntime.Call, media bool) error {
	if missing(op) {
		return ErrUnavailable
	}
	var view ApprovalView
	if err := json.Unmarshal(checkpoint, &view); err != nil {
		return err
	}
	prepared, err := prepareApproval(op, call, media)
	if err != nil {
		if media {
			return err
		}
		return op.Failure(call, err)
	}
	call = prepared.Call
	if !media {
		call = approvalPublicCall(view, call)
	}
	if media && (view.CallIndex < 0 || view.CallIndex >= len(view.Calls)) {
		return ErrUnavailable
	}
	approval := ApprovalRecord{ID: fmt.Sprintf("%s-%d-%d", runID, view.Step, view.CallIndex), Call: call, CallHash: canvasruntime.ApprovalCallHash(call), Preview: prepared.Preview, ModelName: prepared.ModelName, Prepared: prepared.Prepared}
	changes, err := approvalChanges(checkpoint, approval, media, view)
	if err != nil {
		return err
	}
	if err = op.Apply(changes); err != nil {
		return err
	}
	if call.Function.Name == "canvas" {
		preview, err := op.PrepareCanvasOperations(call)
		if err != nil {
			return err
		}
		prepared.Preview = preview
	}
	if len(prepared.Prepared) > 0 && string(prepared.Prepared) != "null" {
		if err = op.PinPrepared(approval.ID, prepared.Prepared); err != nil {
			return err
		}
	}
	event, err := json.Marshal(struct {
		ApprovalID string                       `json:"approvalId"`
		ToolName   string                       `json:"toolName"`
		ModelName  string                       `json:"modelName"`
		Arguments  json.RawMessage              `json:"arguments"`
		Preview    agentadapter.MutationPreview `json:"preview"`
		Prepared   json.RawMessage              `json:"prepared"`
		Text       string                       `json:"text"`
	}{approval.ID, call.Function.Name, prepared.ModelName, json.RawMessage(call.Function.Arguments), prepared.Preview, prepared.PublicPrepared, prepared.Preview.Description})
	if err != nil {
		return err
	}
	if err = op.Requested(event); err != nil {
		return err
	}
	return op.Save()
}
func approvalChanges(checkpoint json.RawMessage, approval ApprovalRecord, media bool, view ApprovalView) ([]checkpointpatch.Change, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(checkpoint, &fields); err != nil {
		return nil, err
	}
	if fields == nil {
		return nil, ErrUnavailable
	}
	raw, err := json.Marshal(approval)
	if err != nil {
		return nil, err
	}
	changes := []checkpointpatch.Change{{Path: []string{"approval"}, Before: fields["approval"], After: raw}}
	if media {
		view.Calls[view.CallIndex] = approval.Call
		raw, err = json.Marshal(view.Calls)
		if err != nil {
			return nil, err
		}
		changes = append(changes, checkpointpatch.Change{Path: []string{"calls"}, Before: fields["calls"], After: raw})
	}
	return changes, nil
}

type ApprovalFailureKind string

const (
	ApprovalFailureInfrastructure ApprovalFailureKind = "infrastructure"
	ApprovalFailureArgument       ApprovalFailureKind = "argument"
	ApprovalFailureStale          ApprovalFailureKind = "stale"
	ApprovalFailureAdmission      ApprovalFailureKind = "admission"
)

func ClassifyApprovalFailure(err error) ApprovalFailureKind {
	var argument *canvasruntime.ArgumentError
	if errors.As(err, &argument) {
		return ApprovalFailureArgument
	}
	if canvasruntime.SnapshotConflict(err) {
		return ApprovalFailureStale
	}
	var app *kernel.AppError
	if errors.As(err, &app) && app != nil {
		return ApprovalFailureAdmission
	}
	return ApprovalFailureInfrastructure
}

func prepareApproval(op ApprovalCheckpoint, call canvasruntime.Call, media bool) (ApprovalPreparation, error) {
	if media {
		return op.PrepareMedia(call)
	}
	if call.Function.Name == "canvas" {
		return op.PrepareCanvas(call)
	}
	return op.PrepareWrite(call)
}

func approvalPublicCall(view ApprovalView, call canvasruntime.Call) canvasruntime.Call {
	if view.CallIndex < 0 || view.CallIndex >= len(view.Calls) {
		return call
	}
	if view.Calls[view.CallIndex].ID == call.ID {
		return view.Calls[view.CallIndex]
	}
	return call
}
