package scheduler

import (
	"encoding/json"

	"yingce/backend/internal/model"
)

// HostPorts adapts composition callbacks to the lease and operation-state
// ports. Every field is required; a nil callback fails closed in Ready.
type HostPorts struct {
	LeaseRowFn             func(string, string, string, bool) (*model.CloudAgentExecution, error)
	LeasedRunFn            func(string, string, string) (*model.CloudAgentExecution, error)
	TerminalAfterFailureFn func(string, string, string) (*model.CloudAgentExecution, bool)
	ParseOwnerFn           func(string) (string, int64, error)
	ViewFn                 func(*model.CloudAgentExecution, string, string) (OperationView, error)
	AdvanceFn              func(string, string, string, string, string) (*ToolReceipt, error)
	AppendEventFn          func(string, string, string, json.RawMessage) error
	TimeoutReceiptFn       func(*model.AgentToolOperation) bool
}

var _ LeasePort = HostPorts{}
var _ OperationState = HostPorts{}

func (p HostPorts) LeaseRow(userID, runID, owner string, strict bool) (*model.CloudAgentExecution, error) {
	return p.LeaseRowFn(userID, runID, owner, strict)
}

func (p HostPorts) LeasedRun(userID, runID, owner string) (*model.CloudAgentExecution, error) {
	return p.LeasedRunFn(userID, runID, owner)
}

func (p HostPorts) TerminalAfterFailure(userID, runID, owner string) (*model.CloudAgentExecution, bool) {
	return p.TerminalAfterFailureFn(userID, runID, owner)
}

func (p HostPorts) ParseOwner(owner string) (string, int64, error) {
	return p.ParseOwnerFn(owner)
}

func (p HostPorts) View(run *model.CloudAgentExecution, taskID, callID string) (OperationView, error) {
	return p.ViewFn(run, taskID, callID)
}

func (p HostPorts) Advance(userID, runID, owner, taskID, callID string) (*ToolReceipt, error) {
	return p.AdvanceFn(userID, runID, owner, taskID, callID)
}

func (p HostPorts) AppendEvent(userID, runID, kind string, raw json.RawMessage) error {
	return p.AppendEventFn(userID, runID, kind, raw)
}

func (p HostPorts) TimeoutReceipt(op *model.AgentToolOperation) bool {
	return p.TimeoutReceiptFn(op)
}
