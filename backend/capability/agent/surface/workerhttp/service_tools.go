package workerhttp

import (
	"context"
	"encoding/json"

	"bashart/backend/foundation/agentprotocol"
)

type ToolCall struct {
	CallID string          `json:"call_id"`
	Name   string          `json:"name"`
	Args   json.RawMessage `json:"args"`
}

type ToolBatchDecision struct {
	CallID     string `json:"call_id"`
	Status     string `json:"status"`
	ApprovalID string `json:"approval_id,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

type ToolBatchRequest struct {
	Lease   Lease      `json:"lease"`
	BatchID string     `json:"batch_id"`
	StepID  string     `json:"step_id"`
	Calls   []ToolCall `json:"calls"`
}

type ToolBatchResult struct {
	BatchID   string              `json:"batch_id"`
	Decisions []ToolBatchDecision `json:"decisions"`
	NextIndex int64               `json:"next_index"`
}

type ToolAdvanceRequest struct {
	Lease      Lease  `json:"lease"`
	BatchID    string `json:"batch_id"`
	AfterIndex int64  `json:"after_index"`
}

type ToolContent struct {
	Kind string `json:"kind"`
	Text string `json:"text,omitempty"`
	Ref  string `json:"ref,omitempty"`
}

type ToolError struct {
	Class     string `json:"class"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable,omitempty"`
}

type ToolCost struct {
	Unit   string `json:"unit"`
	Amount int64  `json:"amount"`
	Ledger string `json:"ledger"`
}

type ToolResult struct {
	CallID  string        `json:"call_id"`
	Status  string        `json:"status"`
	Content []ToolContent `json:"content,omitempty"`
	Error   *ToolError    `json:"error,omitempty"`
	Cost    []ToolCost    `json:"cost,omitempty"`
}

type ToolApproval struct {
	ApprovalID string `json:"approval_id"`
	Status     string `json:"status"`
}

type ToolAdvanceResult struct {
	BatchID   string        `json:"batch_id"`
	Status    string        `json:"status"`
	Results   []ToolResult  `json:"results"`
	NextIndex int64         `json:"next_index"`
	Approval  *ToolApproval `json:"approval,omitempty"`
}

type ToolBatchInput struct {
	WorkerID          string
	OwnerUserID       string
	RunID             string
	LeaseID           string
	ScopeType         string
	ScopeID           string
	DefinitionID      string
	DefinitionVersion int
	BatchID           string
	StepID            string
	Calls             []ToolCall
}

type ToolAdvanceInput struct {
	WorkerID    string
	OwnerUserID string
	RunID       string
	LeaseID     string
	BatchID     string
	AfterIndex  int64
}

type ToolRunner interface {
	ToolBatch(ctx context.Context, in ToolBatchInput) (ToolBatchResult, error)
	ToolAdvance(ctx context.Context, in ToolAdvanceInput) (ToolAdvanceResult, error)
}

type ToolBatchService interface {
	ToolBatch(ctx context.Context, workerID string, req ToolBatchRequest) (ToolBatchResult, error)
}

type ToolAdvanceService interface {
	ToolAdvance(ctx context.Context, workerID string, req ToolAdvanceRequest) (ToolAdvanceResult, error)
}

func (c *StoreControl) ToolBatch(ctx context.Context, workerID string, req ToolBatchRequest) (ToolBatchResult, error) {
	fenced, run, err := c.authorizeLease(ctx, workerID, req.Lease)
	if err != nil {
		return ToolBatchResult{}, err
	}
	if runTerminal(run.Status) {
		return ToolBatchResult{}, terminalLeaseError()
	}
	if c.tools == nil {
		return ToolBatchResult{}, &FrameError{Code: agentprotocol.CodeInternal, Message: "tool runner is not wired"}
	}
	return c.tools.ToolBatch(ctx, ToolBatchInput{
		WorkerID: workerID, OwnerUserID: fenced.UserID, RunID: req.Lease.RunID, LeaseID: fenced.LeaseID,
		ScopeType: run.ScopeType, ScopeID: run.ScopeID, DefinitionID: run.DefinitionID,
		DefinitionVersion: run.DefinitionVersion, BatchID: req.BatchID, StepID: req.StepID, Calls: req.Calls,
	})
}

func (c *StoreControl) ToolAdvance(ctx context.Context, workerID string, req ToolAdvanceRequest) (ToolAdvanceResult, error) {
	fenced, run, err := c.authorizeLease(ctx, workerID, req.Lease)
	if err != nil {
		return ToolAdvanceResult{}, err
	}
	if runTerminal(run.Status) {
		return ToolAdvanceResult{}, terminalLeaseError()
	}
	if c.tools == nil {
		return ToolAdvanceResult{}, &FrameError{Code: agentprotocol.CodeInternal, Message: "tool runner is not wired"}
	}
	return c.tools.ToolAdvance(ctx, ToolAdvanceInput{
		WorkerID: workerID, OwnerUserID: fenced.UserID, RunID: req.Lease.RunID,
		LeaseID: fenced.LeaseID, BatchID: req.BatchID, AfterIndex: req.AfterIndex,
	})
}

var (
	_ ToolBatchService   = (*StoreControl)(nil)
	_ ToolAdvanceService = (*StoreControl)(nil)
)
