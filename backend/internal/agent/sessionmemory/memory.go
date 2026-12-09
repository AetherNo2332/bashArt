// Package sessionmemory owns run-local memory admission and tool receipts.
// Document revision/CAS and scope ownership remain with the supplied writer.
package sessionmemory

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"unicode/utf8"
	"yingce/backend/internal/agent/runtime"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/agentmemory"
	"yingce/backend/internal/agentmemory/document"
	"yingce/backend/internal/kernel"
)

var ErrUnavailable = errors.New("Agent memory port is not configured")

const ContextSource = "agent_memory_doc"

// AttachSnapshotMessages retains each original message value and inserts only
// the new snapshot. It never serializes unrelated canonical message fields.
func AttachSnapshotMessages[T any](messages []T, memory Snapshot, source func(T) string, create func(Snapshot) T) []T {
	if strings.TrimSpace(memory.Text) == "" || len(messages) == 0 {
		return messages
	}
	for _, message := range messages {
		if source(message) == ContextSource {
			return messages
		}
	}
	result := append([]T{}, messages[:len(messages)-1]...)
	return append(result, create(memory), messages[len(messages)-1])
}

type Snapshot struct {
	Source   string `json:"source,omitempty"`
	Mode     string `json:"mode,omitempty"`
	Revision int64  `json:"revision,omitempty"`
	Text     string `json:"text,omitempty"`
}

type RunView struct {
	ReadOnly   bool
	Mode       string
	WriteCalls int
	Scoped     bool
}

type WriteRequest struct {
	UserID, RunID, CallID string
	Operations            []document.Operation
	Reason                string
	Scoped                bool
}

// Writer must recheck live document mode and scoped ownership. An implementation
// may not substitute user memory when a requested scope cannot be authorized.
type Writer interface {
	WriteMemory(WriteRequest) (document.WriteOutcome, *document.CapacityDetail, error)
}

type WriteFunc func(WriteRequest) (document.WriteOutcome, *document.CapacityDetail, error)

func (write WriteFunc) WriteMemory(req WriteRequest) (document.WriteOutcome, *document.CapacityDetail, error) {
	if write == nil {
		return document.WriteOutcome{}, nil, ErrUnavailable
	}
	return write(req)
}

type ToolResult struct {
	Status     string   `json:"status"`
	Usage      string   `json:"usage"`
	Changes    []Change `json:"changes"`
	Duplicates int      `json:"duplicates,omitempty"`
	Text       string   `json:"text"`
}

type CapacityResult struct {
	Usage    string                  `json:"usage"`
	OverBy   int                     `json:"overBy"`
	Entries  []document.EntrySummary `json:"entries"`
	Guidance string                  `json:"guidance"`
}

type UpdatedEvent struct {
	Status     string   `json:"status"`
	RevisionID string   `json:"revisionId"`
	Summary    string   `json:"summary"`
	Changes    []Change `json:"changes"`
	CharCount  int      `json:"charCount"`
	Capacity   int      `json:"capacity"`
	CallID     string   `json:"callId"`
	Text       string   `json:"text"`
}

type UpdateResult struct {
	WriteCalls int
	Result     *ToolResult
	Capacity   *CapacityResult
	Event      *UpdatedEvent
}

type updateArgs struct {
	Operations []document.Operation `json:"operations"`
	Reason     string               `json:"reason"`
}

// Change deliberately fixes the historical tool/event wire independently of
// document.Change, whose persistence contract can evolve separately.
type Change struct {
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	Section string `json:"section"`
	Before  string `json:"before,omitempty"`
	After   string `json:"after,omitempty"`
}

func unavailable(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	default:
		return false
	}
}

func validateRun(view *RunView) error {
	if view == nil {
		return kernel.BadAuthRequest("当前运行状态无效")
	}
	if view.ReadOnly {
		return kernel.BadAuthRequest("只读配置不能修改长期记忆")
	}
	if mode := strings.TrimSpace(view.Mode); mode == "" || mode == "off" {
		return kernel.BadAuthRequest("本轮没有开启长期记忆，不要调用 memory_update")
	}
	if view.WriteCalls >= document.CallsPerRun {
		return kernel.BadAuthRequest(fmt.Sprintf("本轮修改记忆已达 %d 次上限；需要的修改请合并到一次调用里", document.CallsPerRun))
	}
	return nil
}

func decodeArgs(raw string) (updateArgs, error) {
	var args updateArgs
	if err := agenttool.DecodeJSONObject(raw, &args); err != nil {
		return args, runtime.JSONArgumentError(err)
	}
	if utf8.RuneCountInString(args.Reason) > document.ReasonMaxRunes {
		return args, kernel.BadAuthRequest(fmt.Sprintf("reason 不超过 %d 字", document.ReasonMaxRunes))
	}
	if strings.TrimSpace(args.Reason) != "" {
		if _, err := agentmemory.ValidateText(args.Reason, "reason"); err != nil {
			return args, err
		}
	}
	return args, nil
}

func Update(writer Writer, view *RunView, userID, runID, callID, arguments string) (UpdateResult, error) {
	result := UpdateResult{}
	if view != nil {
		result.WriteCalls = view.WriteCalls
	}
	if err := validateRun(view); err != nil {
		return result, err
	}
	if unavailable(writer) {
		return result, ErrUnavailable
	}
	args, err := decodeArgs(arguments)
	if err != nil {
		return result, err
	}
	result.WriteCalls++
	outcome, capacity, err := writer.WriteMemory(WriteRequest{UserID: userID, RunID: runID, CallID: callID, Operations: args.Operations, Reason: args.Reason, Scoped: view.Scoped})
	if err != nil {
		if capacity != nil {
			result.Capacity = &CapacityResult{Usage: capacity.Usage, OverBy: capacity.OverBy, Entries: capacity.Entries, Guidance: capacity.Guidance}
		}
		return result, err
	}
	result.Result, result.Event = describe(outcome, callID, view.Scoped)
	return result, nil
}

func describe(outcome document.WriteOutcome, callID string, scoped bool) (*ToolResult, *UpdatedEvent) {
	changes := make([]Change, 0, len(outcome.Changes))
	for _, change := range outcome.Changes {
		changes = append(changes, Change{Kind: change.Kind, ID: change.ID, Section: change.Section, Before: change.Before, After: change.After})
	}
	result := &ToolResult{Status: outcome.Status, Usage: fmt.Sprintf("%d/%d", outcome.CharCount, outcome.Capacity), Changes: changes, Duplicates: outcome.Duplicates}
	event := &UpdatedEvent{Status: outcome.Status, RevisionID: outcome.RevisionID, Summary: outcome.Summary, Changes: changes, CharCount: outcome.CharCount, Capacity: outcome.Capacity, CallID: callID, Text: "长期记忆已更新"}
	switch outcome.Status {
	case document.OutcomeApplied:
		result.Text = "已写入长期记忆，下一轮对话起出现在记忆快照里；本轮快照不会刷新，以本结果为准。用户可以在聊天里撤销。"
		if scoped {
			result.Text = "已写入当前业务对象的长期记忆，下次启用该业务记忆的运行可读取；本轮快照不会刷新。"
		}
	case document.OutcomePending:
		result.Text = "已提交给用户确认，确认前不会生效；不要对用户说已经记住。"
		event.Text = "Agent 想修改长期记忆，等你确认"
	default:
		result.Text = "没有变化：这些内容已经在记忆里。"
		return result, nil
	}
	return result, event
}

// AttachSnapshot changes only the canonical message list supplied by its owner.
// Opaque per-message fields retain their exact JSON values.
func AttachSnapshot(messages []json.RawMessage, memory Snapshot, sourceKey string) ([]json.RawMessage, error) {
	if strings.TrimSpace(memory.Text) == "" || len(messages) == 0 {
		return messages, nil
	}
	for _, raw := range messages {
		var message map[string]json.RawMessage
		if err := json.Unmarshal(raw, &message); err != nil {
			return nil, err
		}
		var source string
		_ = json.Unmarshal(message[sourceKey], &source)
		if source == ContextSource {
			return messages, nil
		}
	}
	message, err := json.Marshal(map[string]string{"role": "user", "content": memory.Text, sourceKey: ContextSource})
	if err != nil {
		return nil, err
	}
	result := append([]json.RawMessage{}, messages[:len(messages)-1]...)
	result = append(result, message, messages[len(messages)-1])
	return result, nil
}
