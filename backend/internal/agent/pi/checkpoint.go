package pi

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
)

// MaxCheckpointInterjections 是单条检查点可确认的插话数量上限；超过说明 Worker
// 状态已漂移，必须拒绝而不是截断。
const MaxCheckpointInterjections = 32

var (
	// ErrCheckpointInvalid 表示 Pi 消息检查点不符合协议。
	ErrCheckpointInvalid = errors.New("Pi 消息检查点无效")
	// ErrSessionCheckpointInvalid 表示随消息提交的会话条目不符合协议。
	ErrSessionCheckpointInvalid = errors.New("Pi 会话检查点无效")
	// ErrSessionRevisionInvalid 表示会话版本越界。
	ErrSessionRevisionInvalid = errors.New("Pi 会话版本无效")
	// ErrMessageTypeInvalid 表示检查点消息的角色不受支持。
	ErrMessageTypeInvalid = errors.New("Pi 消息类型无效")
	// ErrInterjectionCheckpointInvalid 表示插话确认与消息角色不匹配。
	ErrInterjectionCheckpointInvalid = errors.New("Pi 插话检查点无效")
)

// CheckpointMessage 是检查点里 Go 需要校验并投影进运行事件的最小消息视图。
type CheckpointMessage struct {
	Role         string `json:"role"`
	Text         string `json:"text"`
	Content      any    `json:"content"`
	StopReason   string `json:"stopReason"`
	ErrorMessage string `json:"errorMessage"`
}

// ValidateMessageCheckpoint 校验检查点的序号、体积、会话条目与消息角色。
// 任何不合规都返回错误；调用方必须 fail closed，不能保存半截检查点。
func ValidateMessageCheckpoint(input MessageCheckpoint) (CheckpointMessage, error) {
	var message CheckpointMessage
	if input.Sequence < 1 || input.Sequence > 1000 || len(input.Message) == 0 || len(input.Message) > 1<<20 || !json.Valid(input.Message) || len(input.SessionEntries) > 128 {
		return message, ErrCheckpointInvalid
	}
	if err := validateSessionEntries(input.SessionEntries); err != nil {
		return message, err
	}
	if input.SessionRevision < 0 || input.SessionRevision > 1<<62 {
		return message, ErrSessionRevisionInvalid
	}
	if json.Unmarshal(input.Message, &message) != nil || !knownRole(message.Role) {
		return message, ErrMessageTypeInvalid
	}
	if err := validateInterjections(input, message); err != nil {
		return message, err
	}
	return message, nil
}

func validateSessionEntries(entries []json.RawMessage) error {
	var total int
	for _, entry := range entries {
		total += len(entry)
		if len(entry) == 0 || len(entry) > 1<<20 || !json.Valid(entry) || total > 512<<10 {
			return ErrSessionCheckpointInvalid
		}
	}
	return nil
}

func knownRole(role string) bool {
	switch role {
	case "user", "assistant", "toolResult", "system":
		return true
	default:
		return false
	}
}

func validateInterjections(input MessageCheckpoint, message CheckpointMessage) error {
	if len(input.InterjectionIDs) > MaxCheckpointInterjections || (len(input.InterjectionIDs) > 0 && message.Role != "user") {
		return ErrInterjectionCheckpointInvalid
	}
	seen := make(map[string]struct{}, len(input.InterjectionIDs))
	for _, id := range input.InterjectionIDs {
		if strings.TrimSpace(id) == "" {
			return ErrInterjectionCheckpointInvalid
		}
		if _, duplicate := seen[id]; duplicate {
			return ErrInterjectionCheckpointInvalid
		}
		seen[id] = struct{}{}
	}
	return nil
}

// CheckpointAssistantEntryID 找出与检查点消息正文一致的会话条目 ID。
//
// assistant 条目与模型任务确认在同一事务提交；恢复回执必须复用它，不能按复用的
// call ID 猜批次。
func CheckpointAssistantEntryID(input MessageCheckpoint) string {
	var message any
	if json.Unmarshal(input.Message, &message) != nil {
		return ""
	}
	for _, raw := range input.SessionEntries {
		var entry struct {
			ID      string `json:"id"`
			Type    string `json:"type"`
			Message any    `json:"message"`
		}
		if json.Unmarshal(raw, &entry) == nil && entry.Type == "message" && reflect.DeepEqual(entry.Message, message) {
			return entry.ID
		}
	}
	return ""
}
