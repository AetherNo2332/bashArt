package runops

import (
	"encoding/json"
	"yingce/backend/internal/agent/checkpointpatch"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
)

type ApprovalBinding struct {
	State  ApprovalStatePort
	Canvas ApprovalCanvas
	Media  func(canvasruntime.Call) (ApprovalPreparation, error)
}

func CheckpointApproval(binding ApprovalBinding, runID string, call canvasruntime.Call, media bool) error {
	s := binding.State
	if missing(binding.Canvas) || binding.Media == nil || s.Checkpoint == nil || s.Apply == nil || s.CanvasOperations == nil || s.Requested == nil || s.Save == nil || s.Failure == nil {
		return ErrUnavailable
	}
	raw, err := s.Checkpoint()
	if err != nil {
		return err
	}
	return CheckpointWriteApproval(&boundApproval{binding}, raw, runID, call, media)
}

type boundApproval struct{ ApprovalBinding }

func (b *boundApproval) PrepareMedia(call canvasruntime.Call) (ApprovalPreparation, error) {
	return b.Media(call)
}
func (b *boundApproval) PrepareCanvas(call canvasruntime.Call) (ApprovalPreparation, error) {
	return b.Canvas.PrepareCanvas(call)
}
func (b *boundApproval) PrepareWrite(call canvasruntime.Call) (ApprovalPreparation, error) {
	return b.Canvas.PrepareWrite(call)
}
func (b *boundApproval) Apply(changes []checkpointpatch.Change) error { return b.State.Apply(changes) }
func (b *boundApproval) PrepareCanvasOperations(call canvasruntime.Call) (agentadapter.MutationPreview, error) {
	return b.State.CanvasOperations(call)
}
func (b *boundApproval) PinPrepared(id string, prepared json.RawMessage) error {
	return b.Canvas.PinPrepared(id, prepared)
}
func (b *boundApproval) Requested(event json.RawMessage) error { return b.State.Requested(event) }
func (b *boundApproval) Save() error                           { return b.State.Save() }
func (b *boundApproval) Failure(call canvasruntime.Call, err error) error {
	return b.State.Failure(call, err)
}
