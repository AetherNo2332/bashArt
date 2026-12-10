package pi

import (
	"strings"
	"yingce/backend/internal/kernel"
)

// ToolAdvanceFacts is a view of one loaded checkpoint, not a second run state.
type ToolAdvanceFacts struct {
	BatchTaskID     string
	ContainsCall    bool
	Terminal        bool
	CurrentCall     bool
	ApprovalPending bool
	BatchPending    bool
}

type ToolAdvancePort interface {
	Open(string) (ToolAdvanceFacts, error)
	Receipt(string, string) *ToolReceipt
	ResumeBatch() error
	Execute() error
	Result(string, string) (*ToolReceipt, error)
}

func AdvanceTool(port ToolAdvancePort, taskID, callID string) (*ToolReceipt, error) {
	if missingPort(port) {
		return nil, ErrRuntimeUnavailable
	}
	facts, err := port.Open(callID)
	if err != nil {
		return nil, err
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" || facts.BatchTaskID != taskID {
		return nil, kernel.Forbidden("Pi 工具调用不属于当前模型步骤")
	}
	if !facts.ContainsCall {
		return nil, kernel.Forbidden("Pi 工具调用顺序或标识无效")
	}
	if receipt := port.Receipt(taskID, callID); receipt != nil {
		receipt.Terminated = facts.Terminal
		return receipt, nil
	}
	if facts.Terminal {
		return &ToolReceipt{CallID: callID, Terminated: true}, nil
	}
	if !facts.CurrentCall {
		return nil, kernel.Forbidden("Pi 工具调用顺序或标识无效")
	}
	return advanceCurrentTool(port, facts, taskID, callID)
}

func advanceCurrentTool(port ToolAdvancePort, facts ToolAdvanceFacts, taskID, callID string) (*ToolReceipt, error) {
	if facts.ApprovalPending {
		return &ToolReceipt{CallID: callID, Pending: true}, nil
	}
	if facts.BatchPending {
		if err := port.ResumeBatch(); err != nil {
			return nil, err
		}
		return &ToolReceipt{CallID: callID, Pending: true}, nil
	}
	if err := port.Execute(); err != nil {
		return nil, err
	}
	return port.Result(taskID, callID)
}
