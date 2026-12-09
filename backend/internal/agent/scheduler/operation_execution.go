// Execution preserves session lease fencing, deadline handling and the
// operation heartbeat while the application advances its own checkpoint.
package scheduler

import (
	"errors"
	"fmt"
	"log"
	"time"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/agent/watchdog"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *Operations) Finish(op *model.AgentToolOperation, owner, status, message string) {
	if s.Ready() != nil || op == nil {
		return
	}
	log.Printf("agent tool operation finish: op=%s run=%s call=%s status=%s queued=%s message=%q", op.ID, op.RunID, op.CallID, status, time.Since(op.CreatedAt), message)
	if err := s.store.FinishAgentToolOperation(*op, owner, status, message); err != nil {
		log.Printf("agent tool completion: %v", err)
	}
}
func (s *Operations) Run(op *model.AgentToolOperation, owner string) {
	if s.Ready() != nil || op == nil {
		return
	}
	failed := func(message string) {
		if s.state.TimeoutReceipt(op) {
			message += "；已补写失败回执"
		}
		s.Finish(op, owner, "failed", message)
	}
	run, err := s.store.CloudAgent(op.UserID, op.RunID)
	if err != nil {
		s.Finish(op, owner, "pending", "工具执行暂时失败，等待恢复")
		return
	}
	if agentruntime.TerminalStatus(run.Status) {
		failed("运行已结束，本次调用没有产生回执")
		return
	}
	expiry, epoch, err := s.store.SessionLease(op.UserID, kernel.FirstNonEmpty(run.ConversationID, run.ID))
	if err != nil {
		s.Finish(op, owner, "pending", "工具执行暂时失败，等待恢复")
		return
	}
	if !watchdog.LeaseUsable(run.LeaseOwner, expiry, time.Now()) {
		s.Finish(op, owner, "pending", "租约暂不可用，等待恢复")
		return
	}
	if time.Since(op.CreatedAt) > ToolOperationTimeout {
		failed("工具执行超时")
		return
	}
	receipt, err := s.Advance(op, owner, run, epoch)
	status, text := OperationOutcome(receipt, err)
	if status == "failed" {
		failed(text)
		return
	}
	s.Finish(op, owner, status, text)
}

func OperationOutcome(receipt *ToolReceipt, err error) (string, string) {
	switch {
	case receipt != nil && receipt.Pending:
		return "pending", ""
	case receipt != nil && receipt.Terminated && receipt.Result == nil:
		return "failed", "运行已结束，本次调用没有产生回执"
	case err != nil:
		var app *kernel.AppError
		if errors.As(err, &app) && app.Status >= 400 && app.Status < 500 && app.Status != 409 && app.Status != 429 && app.Reason != kernel.ReasonAgentLeaseLost {
			return "failed", app.Message
		}
		return "pending", "工具执行暂时失败，等待恢复"
	}
	return "succeeded", ""
}
func (s *Operations) Advance(op *model.AgentToolOperation, owner string, run *model.CloudAgentExecution, epoch int64) (*ToolReceipt, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	done := make(chan struct{})
	go func() {
		tick := time.NewTicker(15 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				_ = s.store.RenewAgentToolOperation(op.ID, owner)
			}
		}
	}()
	started := time.Now()
	receipt, err := s.state.Advance(run.UserID, run.ID, fmt.Sprintf("%s@%d", run.LeaseOwner, epoch), op.TaskID, op.CallID)
	close(done)
	log.Printf("agent tool operation advance: op=%s run=%s call=%s duration=%s err=%v", op.ID, run.ID, op.CallID, time.Since(started), err)
	return receipt, err
}
