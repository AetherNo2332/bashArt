// Tool admission checks batch identity, replays receipts and verifies the
// cursor before creating a durable operation and publishing its pending event.
package scheduler

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *Operations) PiToolAdvanceAsync(userID, runID, owner, taskID, callID string) (*ToolReceipt, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	run, err := s.lease.LeasedRun(userID, runID, owner)
	if err != nil {
		if _, terminal := s.lease.TerminalAfterFailure(userID, runID, owner); terminal {
			return &ToolReceipt{CallID: callID, Terminated: true}, nil
		}
		return nil, err
	}
	view, err := s.state.View(run, taskID, callID)
	if err != nil {
		return nil, err
	}
	receipt, err := operationReplay(run, view, taskID, callID)
	if err != nil || receipt != nil {
		return receipt, err
	}
	return s.prepareOperation(userID, runID, taskID, callID, view)
}

func operationReplay(run *model.CloudAgentExecution, view OperationView, taskID, callID string) (*ToolReceipt, error) {
	found := false
	for _, call := range view.Calls {
		if call.ID == callID {
			found = true
		}
	}
	if taskID == "" || view.BatchTaskID != taskID || !found {
		return nil, kernel.Forbidden("Invalid Agent tool operation identity")
	}
	if view.Receipt != nil {
		return view.Receipt, nil
	}
	if agentruntime.TerminalStatus(run.Status) {
		return &ToolReceipt{CallID: callID, Terminated: true}, nil
	}
	if view.CallIndex < 0 || view.CallIndex >= len(view.Calls) || view.Calls[view.CallIndex].ID != callID {
		return nil, kernel.Forbidden("Invalid Agent tool operation order")
	}
	return nil, nil
}

func (s *Operations) prepareOperation(userID, runID, taskID, callID string, view OperationView) (*ToolReceipt, error) {
	id := fmt.Sprintf("ato_%x", sha256.Sum256([]byte(runID+"\x00"+taskID+"\x00"+callID)))
	op := model.AgentToolOperation{ID: id, UserID: userID, RunID: runID, TaskID: taskID, CallID: callID, Status: "queued"}
	created, err := s.store.PrepareAgentToolOperation(&op)
	if err != nil {
		return nil, err
	}
	if op.Status == "failed" {
		return nil, kernel.BadAuthRequest("Agent 工具执行失败：" + op.Error)
	}
	if created {
		raw, err := json.Marshal(PendingToolEvent{ToolName: view.Calls[view.CallIndex].Name, CallID: callID, OperationID: id, QueuedAt: op.CreatedAt.UTC().Format(time.RFC3339), Text: "工具已接单，正在后台执行"})
		if err != nil {
			return nil, err
		}
		s.AppendOperationEvent(userID, runID, "tool_pending", raw)
		s.Wake()
	}
	return &ToolReceipt{CallID: callID, Pending: true, OperationID: id}, nil
}
