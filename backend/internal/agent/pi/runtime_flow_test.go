package pi

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/model"
)

type advanceProbe struct {
	facts                     ToolAdvanceFacts
	receipt                   *ToolReceipt
	executeCount, resumeCount int
	cause                     error
}

func (p *advanceProbe) Open(string) (ToolAdvanceFacts, error) { return p.facts, nil }
func (p *advanceProbe) Receipt(string, string) *ToolReceipt   { return p.receipt }
func (p *advanceProbe) ResumeBatch() error                    { p.resumeCount++; return p.cause }
func (p *advanceProbe) Execute() error                        { p.executeCount++; return p.cause }
func (p *advanceProbe) Result(string, string) (*ToolReceipt, error) {
	return &ToolReceipt{CallID: "call", Pending: true}, nil
}

func TestAdvanceToolTerminalRejectionCannotExecute(t *testing.T) {
	probe := &advanceProbe{facts: ToolAdvanceFacts{BatchTaskID: "task", ContainsCall: true, Terminal: agentruntime.TerminalStatus("rejected"), CurrentCall: true, BatchPending: true}}
	receipt, err := AdvanceTool(probe, "task", "call")
	if err != nil || receipt == nil || !receipt.Terminated || probe.executeCount != 0 || probe.resumeCount != 0 {
		t.Fatalf("terminal rejection reached effects: %+v %v %+v", receipt, err, probe)
	}
}
func TestAdvanceToolReplayedReceiptPrecedesPendingBatch(t *testing.T) {
	probe := &advanceProbe{facts: ToolAdvanceFacts{BatchTaskID: "task", ContainsCall: true, CurrentCall: true, BatchPending: true}, receipt: &ToolReceipt{CallID: "call", Result: json.RawMessage(`{"ok":true}`)}}
	receipt, err := AdvanceTool(probe, "task", "call")
	if err != nil || receipt != probe.receipt || probe.executeCount != 0 || probe.resumeCount != 0 {
		t.Fatalf("replay executed twice: %+v %v", receipt, err)
	}
}
func TestAdvanceToolBatchResumePreservesCause(t *testing.T) {
	cause := errors.New("directory unavailable")
	probe := &advanceProbe{facts: ToolAdvanceFacts{BatchTaskID: "task", ContainsCall: true, CurrentCall: true, BatchPending: true}, cause: cause}
	_, err := AdvanceTool(probe, "task", "call")
	if !errors.Is(err, cause) || probe.executeCount != 0 {
		t.Fatalf("resume error lost: %v", err)
	}
}

type recoveryProbe struct {
	leaseErr, eventErr error
	events             int
}

func (p *recoveryProbe) SetLease(*model.CloudAgentExecution, string, int64, time.Time) error {
	return p.leaseErr
}
func (p *recoveryProbe) Event(*model.CloudAgentExecution, string, json.RawMessage) error {
	p.events++
	return p.eventErr
}
func TestRecoveryLeaseFailureDoesNotPublishSchedule(t *testing.T) {
	now := time.Now().UTC()
	cause := errors.New("CAS fence moved")
	probe := &recoveryProbe{leaseErr: cause}
	row := &model.CloudAgentExecution{RecoveryAttempts: 1, RecoveryStartedAt: &now}
	err := ScheduleWorkerRecovery(row, probe, WorkerRecoveryRequest{}, "worker", 1, now)
	if !errors.Is(err, cause) || probe.events != 0 || row.NextRecoveryAt != nil {
		t.Fatalf("lease failure scheduled recovery: %v %+v", err, row)
	}
}
func TestRecoveryTerminalJournalFailureRetainsCause(t *testing.T) {
	cause := errors.New("journal append failed")
	probe := &recoveryProbe{eventErr: cause}
	err := FailWorkerRecovery(probe, &model.CloudAgentExecution{}, "pi_worker_result_unknown", "unknown")
	if !errors.Is(err, cause) || probe.events != 1 {
		t.Fatalf("journal failure swallowed: %v events=%d", err, probe.events)
	}
}
func TestFailureReplayAfterActiveTaskCleared(t *testing.T) {
	decision, err := AdmitFailure(FailureAdmission{Status: "running", FailureTaskID: "task", TaskID: "task", TaskStatus: "failed", ContextOverflow: true})
	if err != nil || decision == nil || decision.Status != "continue" || decision.Reason != "context_overflow" {
		t.Fatalf("lost recovered task replay: %+v %v", decision, err)
	}
}
func TestRuntimePortsRejectTypedNil(t *testing.T) {
	var probe *advanceProbe
	if _, err := AdvanceTool(probe, "task", "call"); !errors.Is(err, ErrRuntimeUnavailable) {
		t.Fatalf("typed nil port accepted: %v", err)
	}
}

type failureCommitProbe struct {
	cause                              error
	clearActive                        bool
	recoverCount, saveCount, failCount int
}

func (p *failureCommitProbe) RestoreRetry() (FailureRetry, error) { return FailureRetry{}, nil }
func (p *failureCommitProbe) Facts() FailureFacts                 { return FailureFacts{ContextOverflow: true} }
func (p *failureCommitProbe) Recover(_ FailureRetry, _ TurnDecision, clearActive bool) error {
	p.recoverCount++
	p.clearActive = clearActive
	return nil
}
func (p *failureCommitProbe) Fail() error { p.failCount++; return nil }
func (p *failureCommitProbe) Save() error { p.saveCount++; return p.cause }
func TestFailureCommitPreservesContextOverflowTaskAndSaveCause(t *testing.T) {
	cause := errors.New("CAS revision changed")
	probe := &failureCommitProbe{cause: cause}
	decision, err := CommitModelFailure(probe)
	if !errors.Is(err, cause) || decision.Reason != "context_overflow" || probe.clearActive || probe.recoverCount != 1 || probe.saveCount != 1 || probe.failCount != 0 {
		t.Fatalf("overflow commit changed task or lost error: %+v %v %+v", decision, err, probe)
	}
}
