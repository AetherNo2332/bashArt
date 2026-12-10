package pi

import (
	"encoding/json"
	"errors"
	"unicode/utf8"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
)

type ToolCall struct {
	ID       string `json:"id"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

func ValidateToolBatchEnvelope(calls []ToolCall) error {
	seen := make(map[string]bool, len(calls))
	for _, call := range calls {
		if agentruntime.ValidateIdentifier(call.ID, "工具调用 ID", 160) != nil || seen[call.ID] || call.Function.Name == "" || len(call.Function.Name) > 80 || !utf8.ValidString(call.Function.Name) {
			return errors.New("invalid Pi tool call")
		}
		if len(call.Function.Arguments) > 32000 || !utf8.ValidString(call.Function.Arguments) {
			return errors.New("invalid Pi tool argument envelope")
		}
		seen[call.ID] = true
	}
	return nil
}

type NativeReadBlock struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
	Invalid   json.RawMessage `json:"canvasInvalidArguments"`
}

func NativeReadRawArguments(block NativeReadBlock, isError bool, strict func(string) error) (string, bool) {
	if strict == nil {
		return "", false
	}
	var raw *string
	var invalid map[string]json.RawMessage
	var arguments map[string]any
	if !isError || json.Unmarshal(block.Invalid, &invalid) != nil || len(invalid) != 1 || json.Unmarshal(invalid["rawArguments"], &raw) != nil || raw == nil || json.Unmarshal(block.Arguments, &arguments) != nil || len(arguments) != 1 || arguments["__canvasInvalidToolArguments"] != true || strict(*raw) == nil {
		return "", false
	}
	return *raw, true
}

func NativeReadMatchesBilledCall(result json.RawMessage, callID, raw string, accepted func(string) bool) bool {
	if accepted == nil {
		return false
	}
	var output struct {
		Calls          []ToolCall `json:"toolCalls"`
		Legacy         []ToolCall `json:"tool_calls"`
		StopReasonKind string     `json:"stopReasonKind"`
	}
	if json.Unmarshal(result, &output) != nil {
		return false
	}
	stop := output.StopReasonKind
	if stop == "" {
		stop = agentruntime.CloudAgentStopKindUnknown
	}
	if !accepted(stop) {
		return false
	}
	calls := output.Calls
	if len(calls) == 0 {
		calls = output.Legacy
	}
	matches := 0
	for _, original := range calls {
		if original.ID == callID && original.Function.Name == "read" {
			if original.Function.Arguments != raw || ValidateToolBatchEnvelope([]ToolCall{original}) != nil {
				return false
			}
			matches++
		}
	}
	return matches == 1
}

type NativeReadTask struct {
	Succeeded bool
	ProjectID string
	Result    json.RawMessage
}
type NativeReadPorts struct {
	StrictArguments func(string) error
	Task            func(string) (NativeReadTask, error)
	Accepted        func(string) bool
}

func ValidateNativeRawRead(messages []json.RawMessage, taskID, projectID, callID string, isError bool, p NativeReadPorts) error {
	if p.StrictArguments == nil || p.Task == nil || p.Accepted == nil {
		return ErrOwnerUnavailable
	}
	for index := len(messages) - 1; index >= 0; index-- {
		var message struct {
			Role    string            `json:"role"`
			Content []NativeReadBlock `json:"content"`
		}
		if json.Unmarshal(messages[index], &message) != nil || message.Role != "assistant" {
			continue
		}
		for _, block := range message.Content {
			if block.Type != "toolCall" || block.ID != callID || block.Name != "read" {
				continue
			}
			return VerifyNativeReadRejection(block, taskID, projectID, callID, isError, p)
		}
		return nil
	}
	return nil
}
func VerifyNativeReadRejection(block NativeReadBlock, taskID, projectID, callID string, isError bool, p NativeReadPorts) error {
	if len(block.Invalid) == 0 {
		return nil
	}
	denied := func() error { return kernel.Forbidden("Pi native read argument rejection is not verified") }
	raw, ok := NativeReadRawArguments(block, isError, p.StrictArguments)
	if !ok || taskID == "" || p.Task == nil || p.Accepted == nil {
		return denied()
	}
	task, err := p.Task(taskID)
	if err != nil {
		return kernel.WrapAppError(403, "Pi native read argument rejection is not verified", err)
	}
	if !task.Succeeded || task.ProjectID != projectID || !NativeReadMatchesBilledCall(task.Result, callID, raw, p.Accepted) {
		return denied()
	}
	return nil
}
