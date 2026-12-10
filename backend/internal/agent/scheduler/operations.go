package scheduler

import (
	"context"
	"encoding/json"
	"time"
	"yingce/backend/internal/agent/pi"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/model"
)

const ToolOperationTimeout = 5 * time.Minute

type RuntimePhaseRequest struct {
	Phase  string `json:"phase"`
	Kind   string `json:"kind"`
	WaitID string `json:"waitId"`
	Reason string `json:"reason"`
}

type ToolReceipt struct {
	Suspended   bool            `json:"suspended,omitempty"`
	OperationID string          `json:"operationId,omitempty"`
	CallID      string          `json:"callId"`
	Pending     bool            `json:"pending"`
	Result      json.RawMessage `json:"result,omitempty"`
	IsError     bool            `json:"isError,omitempty"`
	Terminated  bool            `json:"terminated,omitempty"`
}

type OperationCall struct {
	ID, Name string
}

type OperationView struct {
	BatchTaskID string
	CallIndex   int
	Calls       []OperationCall
	Receipt     *ToolReceipt
}

type PendingToolEvent struct {
	ToolName    string `json:"toolName"`
	CallID      string `json:"callId"`
	OperationID string `json:"operationId"`
	QueuedAt    string `json:"queuedAt"`
	Text        string `json:"text"`
}

type Control struct {
	Status                   string                       `json:"status"`
	PendingInterjections     []pi.PendingInterjection     `json:"pendingInterjections,omitempty"`
	PendingContextCompaction *pi.PendingContextCompaction `json:"pendingContextCompaction,omitempty"`
}

type OperationStore interface {
	CloudAgent(string, string) (*model.CloudAgentExecution, error)
	AgentWakeEvents(int64, int, ...string) ([]model.AgentWakeEvent, error)
	AgentCapacity(string, int, int) error
	SetAgentPhase(string, string, string, int64, string, string, string, string) error
	ReleasePiAgentLease(string, string, string, int64) error
	PrepareAgentToolOperation(*model.AgentToolOperation) (bool, error)
	FinishAgentToolOperation(model.AgentToolOperation, string, string, string) error
	RenewAgentToolOperation(string, string) error
	AgentToolOperations(int) ([]model.AgentToolOperation, error)
	ClaimAgentToolOperation(string, string) (bool, error)
	SessionLease(string, string) (*time.Time, int64, error)
}

type LeasePort interface {
	LeaseRow(string, string, string, bool) (*model.CloudAgentExecution, error)
	LeasedRun(string, string, string) (*model.CloudAgentExecution, error)
	TerminalAfterFailure(string, string, string) (*model.CloudAgentExecution, bool)
	ParseOwner(string) (string, int64, error)
}

type OperationState interface {
	View(*model.CloudAgentExecution, string, string) (OperationView, error)
	Advance(string, string, string, string, string) (*ToolReceipt, error)
	AppendEvent(string, string, string, json.RawMessage) error
	TimeoutReceipt(*model.AgentToolOperation) bool
}

type OperationRuntime interface {
	GoLoop(func(context.Context)) bool
	GoTask(func()) bool
	IsDraining() bool
}

type Operations struct {
	store    OperationStore
	lease    LeasePort
	state    OperationState
	runtime  OperationRuntime
	workerID string
	wake     chan struct{}
}

func NewOperations(store OperationStore, lease LeasePort, state OperationState, runtime OperationRuntime, workerID string) *Operations {
	return &Operations{store: store, lease: lease, state: state, runtime: runtime, workerID: workerID, wake: make(chan struct{}, 1)}
}
func (s *Operations) Ready() error {
	if s == nil || nilPolicyPort(s.store) || nilPolicyPort(s.lease) || nilPolicyPort(s.state) || nilPolicyPort(s.runtime) || s.workerID == "" {
		return ErrUnavailable
	}
	return nil
}

func TimeoutRunEligible(status string) bool {
	return !(agentruntime.TerminalStatus(status) && status != "cancelled" && status != "failed") && status != "waiting_approval"
}

func TimeoutCallEligible(view OperationView, op *model.AgentToolOperation) bool {
	return op != nil && view.BatchTaskID == op.TaskID && view.CallIndex >= 0 && view.CallIndex < len(view.Calls) && view.Calls[view.CallIndex].ID == op.CallID && view.Receipt == nil
}
func (s *Operations) AppendOperationEvent(userID, runID, kind string, raw json.RawMessage) {
	if s.Ready() != nil {
		return
	}
	for attempt := 0; attempt < 2; attempt++ {
		run, err := s.store.CloudAgent(userID, runID)
		if err != nil || agentruntime.TerminalStatus(run.Status) {
			return
		}
		if err := s.state.AppendEvent(userID, runID, kind, raw); err == nil {
			return
		}
	}
}
func (s *Operations) RecordTimeout(op *model.AgentToolOperation) bool {
	if s.Ready() != nil || op == nil {
		return false
	}
	return s.state.TimeoutReceipt(op)
}
