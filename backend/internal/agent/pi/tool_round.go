package pi

import (
	"encoding/json"
	"fmt"
	"strings"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
)

// ToolRoundFacts projects only this round's immutable admission facts.
type ToolRoundFacts struct {
	TaskID       string
	LastTaskID   string
	NativeSkills bool
	StopRetry    agentruntime.StopRetryState
}
type ToolRoundPort interface {
	Limits() (int, error)
	ValidateEnvelope(json.RawMessage) error
	ReadResult(string) (string, json.RawMessage, error)
}
type toolCall struct {
	ID       string `json:"id"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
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

func SameCalls(left, right json.RawMessage) bool {
	var a, b []toolCall
	if json.Unmarshal(left, &a) != nil || json.Unmarshal(right, &b) != nil || len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID || a[i].Function.Name != b[i].Function.Name || !SameToolArguments(a[i].Function.Arguments, b[i].Function.Arguments) {
			return false
		}
	}
	return true
}
func BatchContainsCall(raw json.RawMessage, id string) bool {
	var calls []toolCall
	if json.Unmarshal(raw, &calls) != nil {
		return false
	}
	for _, c := range calls {
		if c.ID == id {
			return true
		}
	}
	return false
}
func AdmitToolRound(port ToolRoundPort, facts ToolRoundFacts, calls json.RawMessage) (string, int, error) {
	if missingPort(port) {
		return "", 0, ErrRuntimeUnavailable
	}
	limit, err := port.Limits()
	if err != nil {
		return "", 0, err
	}
	var batch []toolCall
	if port.ValidateEnvelope(calls) != nil || json.Unmarshal(calls, &batch) != nil || len(batch) == 0 {
		return "", limit, kernel.BadAuthRequest("Pi 工具调用批次无效")
	}
	if len(batch) > limit {
		return "", limit, kernel.BadAuthRequest(fmt.Sprintf("单步工具调用数量 %d 超过后台配置上限 %d", len(batch), limit))
	}
	if facts.LastTaskID != facts.TaskID {
		return "", limit, kernel.Forbidden("Pi 工具批次与模型步骤不匹配")
	}
	status, result, err := port.ReadResult(facts.TaskID)
	if err != nil {
		return "", limit, err
	}
	if status != "succeeded" {
		return "", limit, kernel.Forbidden("Pi 模型步骤未成功")
	}
	text, err := admitToolResult(result, batch, limit, facts)
	return text, limit, err
}
func admitToolResult(raw json.RawMessage, batch []toolCall, limit int, facts ToolRoundFacts) (string, error) {
	var output struct {
		Text   string     `json:"text"`
		Calls  []toolCall `json:"toolCalls"`
		Legacy []toolCall `json:"tool_calls"`
		Stop   string     `json:"stopReasonKind"`
	}
	if err := json.Unmarshal(raw, &output); err != nil {
		return "", err
	}
	stop := strings.TrimSpace(output.Stop)
	if stop == "" {
		stop = agentruntime.CloudAgentStopKindUnknown
	}
	if agentruntime.CloudAgentStepStopDisposition(&facts.StopRetry, stop) != agentruntime.CloudAgentStepDispositionAccept {
		return "", kernel.Forbidden("模型终止原因不允许执行工具")
	}
	expected := output.Calls
	if len(expected) == 0 {
		expected = output.Legacy
	}
	if len(expected) > limit {
		return "", kernel.BadAuthRequest(fmt.Sprintf("模型回复包含 %d 个工具调用，超过后台配置上限 %d", len(expected), limit))
	}
	if facts.NativeSkills {
		filtered := make([]toolCall, 0, len(expected))
		for _, c := range expected {
			if c.Function.Name != "read" {
				filtered = append(filtered, c)
			}
		}
		expected = filtered
	}
	a, err := json.Marshal(expected)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(batch)
	if err != nil {
		return "", err
	}
	if !SameCalls(a, b) {
		return "", kernel.Forbidden("Pi 工具批次与模型结果不一致")
	}
	return output.Text, nil
}

type receiptMessage struct {
	Role    string          `json:"role"`
	CallID  string          `json:"tool_call_id"`
	Content string          `json:"content"`
	Calls   json.RawMessage `json:"tool_calls"`
}
type ReceiptEvent struct {
	Kind    string
	Payload json.RawMessage
}

func AssistantBatchIndex(raw json.RawMessage, callID string) int {
	var messages []json.RawMessage
	if json.Unmarshal(raw, &messages) != nil {
		return -1
	}
	for i := len(messages) - 1; i >= 0; i-- {
		var message struct {
			Role  string          `json:"role"`
			Calls json.RawMessage `json:"tool_calls"`
		}
		if json.Unmarshal(messages[i], &message) == nil && message.Role == "assistant" && BatchContainsCall(message.Calls, callID) {
			return i
		}
	}
	return -1
}
func FindToolReceipt(raw json.RawMessage, events []ReceiptEvent, batchTaskID, taskID, callID string) *ToolReceipt {
	if batchTaskID != taskID {
		return nil
	}
	index := AssistantBatchIndex(raw, callID)
	if index < 0 {
		return nil
	}
	var messages []json.RawMessage
	if json.Unmarshal(raw, &messages) != nil {
		return nil
	}
	for _, raw := range messages[index+1:] {
		var message receiptMessage
		if json.Unmarshal(raw, &message) != nil || message.Role != "tool" || message.CallID != callID {
			continue
		}
		receipt := &ToolReceipt{CallID: callID, Result: json.RawMessage(message.Content)}
		receipt.IsError = receiptFailed(events, taskID, callID)
		return receipt
	}
	return nil
}
func receiptFailed(events []ReceiptEvent, taskID, callID string) bool {
	for i := len(events) - 1; i >= 0; i-- {
		var payload struct {
			TaskID string `json:"taskId"`
			CallID string `json:"callId"`
		}
		if json.Unmarshal(events[i].Payload, &payload) == nil && payload.CallID == callID && (payload.TaskID == "" || payload.TaskID == taskID) {
			return events[i].Kind == "tool_failed"
		}
	}
	return false
}
