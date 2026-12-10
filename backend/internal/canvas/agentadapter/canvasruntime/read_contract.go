package canvasruntime

import (
	"fmt"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/canvas/agentadapter"
)

type agentCanvasArgs = CanvasArgs
type agentCanvasOp = CanvasOp
type cloudAgentApprovalPreviewItem = agentadapter.MutationPreviewItem
type cloudAgentCanvasReadLedger = CanvasReadLedger
type cloudAgentReadSetSpec = ReadSetSpec
type cloudAgentCanvasReadOptions = CanvasReadOptions
type cloudAgentArgumentError = ArgumentError
type cloudAgentFieldArgumentError = FieldArgumentError
type cloudAgentCallAdmission = CloudAgentCallAdmission
type cloudAgentCallAdmissionError = CallAdmissionError
type canvasNodeProjectedWriteError = NodeProjectedWriteError
type cloudAgentEnvironmentConflict = CloudAgentEnvironmentConflict
type cloudAgentToolRepair = CloudAgentToolRepair

func (e *ReadLoopError) Error() string {
	if e == nil {
		return "Agent 重复读取护栏已触发"
	}
	if e.Budget {
		return fmt.Sprintf("Agent 本轮只读工具调用已达到安全上限（%d 次），本轮已停止；请基于已读到的内容答复，或请用户确认后开新一轮", e.Count)
	}
	return fmt.Sprintf("Agent 连续多次读取同一份%s且结果未变，本轮已停止；请基于已读到的内容继续", e.ToolName)
}

func NewArgumentError(cause error) *ArgumentError {
	return agentruntime.NewArgumentError(cause)
}

func NewFieldArgumentError(cause error, field, issue string) *FieldArgumentError {
	return agentruntime.NewFieldArgumentError(cause, field, issue)
}

func NewCallAdmissionError(cause error, admission, field string) *CallAdmissionError {
	return &CallAdmissionError{error: cause, Admission: admission, Field: field}
}

func (e *ReadLoopError) Reason() string {
	if e == nil || e.ReasonCode == "" {
		if e != nil && e.Budget {
			return "read_budget_exceeded"
		}
		return "repeated_read_guard"
	}
	return e.ReasonCode
}
