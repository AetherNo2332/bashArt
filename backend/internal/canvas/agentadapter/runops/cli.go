package runops

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/kernel"
)

const CLICommandMaxRunes = 16000
const CLIEngine = "canvas-cli"

type CLIApproval struct {
	ID, Decision string
	Call         canvasruntime.Call
	Preview      json.RawMessage
}

// CLIExecution binds the canonical writer to the existing run checkpoint. Begin
// compares its canonical baseline before clearing messages; Commit uses row CAS.
type CLIExecution interface {
	RunID() string
	Approval() (*CLIApproval, error)
	Begin(canvasruntime.Call) error
	InjectToken(canvasruntime.Call) (canvasruntime.Call, error)
	RecordTokenError(canvasruntime.Call, error) error
	Dispatch(canvasruntime.Call) error
	CanonicalContent(callID string) string
	Close() error
}

func CLIPending(runID string, approval *CLIApproval) canvas.CLIResult {
	raw, err := json.Marshal(map[string]any{"status": "waiting_approval", "approvalId": approval.ID, "preview": approval.Preview, "message": "本次操作需要审批；请在 Agent 审批卡片确认后用同一会话重发命令"})
	if err != nil {
		raw = []byte(`{"status":"waiting_approval","message":"本次操作需要审批"}`)
	}
	return canvas.CLIResult{SessionID: runID, RunID: runID, Status: "waiting_approval", ApprovalID: approval.ID, Receipt: string(raw)}
}
func DispatchCLI(operation CLIExecution, call canvasruntime.Call) (canvas.CLIResult, error) {
	if missing(operation) {
		return canvas.CLIResult{}, ErrUnavailable
	}
	approval, err := operation.Approval()
	if err != nil {
		return canvas.CLIResult{}, err
	}
	if approval != nil {
		switch approval.Decision {
		case "reject":
			return canvas.CLIResult{SessionID: operation.RunID(), RunID: operation.RunID(), Status: "rejected", Receipt: `{"status":"rejected","message":"本次操作已拒绝，未执行"}`}, nil
		case "":
			return CLIPending(operation.RunID(), approval), nil
		case "approve":
			approved := approval.Call
			if approved.Function.Name != call.Function.Name || approved.Function.Arguments != call.Function.Arguments {
				return canvas.CLIResult{}, kernel.BadAuthRequest("待执行操作与本次命令不一致，请重新输入确认")
			}
			call = approved
		}
	}
	if err = operation.Begin(call); err != nil {
		return canvas.CLIResult{}, err
	}
	execCall := call
	var tokenErr error
	if canvasruntime.WriteCall(call) {
		execCall, tokenErr = operation.InjectToken(call)
	}
	if tokenErr != nil {
		err = operation.RecordTokenError(call, tokenErr)
	} else {
		err = operation.Dispatch(execCall)
	}
	if err != nil {
		return canvas.CLIResult{}, err
	}
	approval, err = operation.Approval()
	if err != nil {
		return canvas.CLIResult{}, err
	}
	if approval != nil && approval.Decision == "" {
		return CLIPending(operation.RunID(), approval), nil
	}
	content := operation.CanonicalContent(call.ID)
	if content == "" {
		content = CLIReceipt(call.Function.Name, nil, kernel.BadAuthRequest("命令未被执行"))
	}
	if err = operation.Close(); err != nil {
		return canvas.CLIResult{}, err
	}
	return canvas.CLIResult{SessionID: operation.RunID(), Receipt: content, Status: cliReceiptStatus(content)}, nil
}
func CLIReceipt(toolName string, result any, err error) string {
	raw, marshalErr := json.Marshal(canvasruntime.CloudAgentReceiptForAgent(toolName, result, err))
	if marshalErr != nil {
		return `{"error":"工具执行失败，请检查输入或稍后重试"}`
	}
	return string(raw)
}
func CLIMakeCall(command string, host canvasruntime.CLIHost) (canvasruntime.Call, bool, error) {
	trimmed := strings.TrimSpace(command)
	if trimmed == "" {
		return canvasruntime.Call{}, false, kernel.BadAuthRequest("命令不能为空")
	}
	if missing(host) {
		return canvasruntime.Call{}, false, ErrUnavailable
	}
	if invocation, ok := canvasruntime.CanvasCLIResolveToolInvocation(trimmed, host); ok {
		call, err := canvasruntime.NewCanvasCLIToolCall(invocation, host)
		return call, err == nil, err
	}
	raw, err := json.Marshal(map[string]string{"command": trimmed})
	if err != nil {
		return canvasruntime.Call{}, false, err
	}
	call := canvasruntime.Call{ID: host.NextCallID()}
	call.Function.Name = "canvas"
	call.Function.Arguments = string(raw)
	return call, true, nil
}
func ValidateCLICommand(canvasID, command string) (string, error) {
	canvasID = strings.TrimSpace(canvasID)
	if canvasID == "" {
		return "", kernel.BadAuthRequest("CLI 必须绑定画布：canvasId 不能为空")
	}
	if utf8.RuneCountInString(command) > CLICommandMaxRunes {
		return "", kernel.BadAuthRequest("命令过长，最多 16000 个字符")
	}
	return canvasID, nil
}

func cliReceiptStatus(content string) string {
	var receipt map[string]json.RawMessage
	if json.Unmarshal([]byte(content), &receipt) != nil {
		return "ok"
	}
	for _, key := range []string{"error", "err"} {
		if value := receipt[key]; len(value) > 0 && string(value) != "null" {
			return "error"
		}
	}
	return "ok"
}
