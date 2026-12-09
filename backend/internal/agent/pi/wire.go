// Package pi 是 Pi Harness 的传输中立协议层：Worker 协议 DTO、消息检查点校验、
// 消息正文投影与参数/用量等价判断。
//
// 它不依赖 repository、app 或业务域包；Worker 领取、持久化与画布工具执行留在调用方，
// 这里只保证"两边看到的消息、检查点与等价判据是同一套规则"。
package pi

import (
	"encoding/json"
	"time"
)

// ToolSpec is the frozen schema and current permission decision sent to a worker.
// Parameters contains the JSON schema object without exposing runtime maps.
type ToolSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
	Category    string          `json:"category,omitempty"`
	Allowed     bool            `json:"allowed"`
}

// PendingContextCompaction 是 Worker 可见的待压缩操作。
type PendingContextCompaction struct {
	OperationID     string `json:"operationId"`
	SessionRevision int64  `json:"sessionRevision"`
	ActiveLeafID    string `json:"activeLeafId"`
	Reason          string `json:"reason"`
	WillRetry       bool   `json:"willRetry"`
	TokensBefore    int    `json:"tokensBefore"`
}

// PendingInterjection 是尚未被 Worker 交付的用户插话。
type PendingInterjection struct {
	Source    string    `json:"source,omitempty"`
	ID        string    `json:"id"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"createdAt"`
}

// SessionEntry 是一条 Pi 会话条目及其所属运行。
type SessionEntry struct {
	RunID string          `json:"runId"`
	Entry json.RawMessage `json:"entry"`
}

// SystemPromptSection 是 SDK 实际物化的系统提示分段。
type SystemPromptSection struct {
	ID    string `json:"id,omitempty"`
	Label string `json:"label,omitempty"`
	Text  string `json:"text"`
}

// RunContextMessage 是 Go 已渲染的 Run 上下文消息及其在 canonical 中的位置；
// Node 原样传递，省去两端独立渲染 JSON 的字节差异。
type RunContextMessage struct {
	Source  string `json:"source"`
	Content string `json:"content"`
	Index   int    `json:"index"`
}

// HistoricalToolReceipt 是从历史 Pi 会话恢复的 finish_run 回执。
type HistoricalToolReceipt struct {
	RunID              string          `json:"runId"`
	AssistantEntryID   string          `json:"assistantEntryId"`
	AssistantTimestamp int64           `json:"assistantTimestamp"`
	CallID             string          `json:"callId"`
	Result             json.RawMessage `json:"result"`
	IsError            bool            `json:"isError,omitempty"`
}

// MessageCheckpoint 是 Worker 提交的一条 Pi 消息检查点。
type MessageCheckpoint struct {
	Sequence        int               `json:"sequence"`
	Message         json.RawMessage   `json:"message"`
	TaskID          string            `json:"taskId,omitempty"`
	InterjectionIDs []string          `json:"interjectionIds,omitempty"`
	SessionRevision int64             `json:"sessionRevision,omitempty"`
	ActiveLeafID    string            `json:"activeLeafId,omitempty"`
	SessionEntries  []json.RawMessage `json:"sessionEntries,omitempty"`
}
