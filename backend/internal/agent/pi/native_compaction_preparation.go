package pi

import (
	"encoding/json"
	"fmt"
	agentcontext "yingce/backend/internal/agent/context"
)

// cloudAgentNativeCompactionKeptIndex locates Pi's first kept entry among the
// projected messages; a trailing invisible context_edit maps past the end.
func cloudAgentNativeCompactionKeptIndex(prep PreparationMetadata, source *cloudAgentPiCompactionSource, branch []CompactionEntry) (int, error) {
	index := -1
	for i, id := range source.MessageEntryIDs {
		if id == prep.FirstKeptEntryID && (stringField(source.Messages[i], "role") == "user" || stringField(source.Messages[i], "role") == "assistant") {
			index = i
			break
		}
	}
	if index < 0 {
		index = cloudAgentNativeCompactionVisibleBoundary(prep, source, branch)
	}
	if index < 0 {
		// 分支里完全不存在的切点意味着 Pi 端边界元数据已过期，按建议性信息
		// 处理，交由调用方回退服务端确定性裁切；已在会话中登记、但不能作为
		// 保留边界的条目（例如 toolResult）仍按错误拒绝。
		for _, entry := range branch {
			if entry.ID == prep.FirstKeptEntryID {
				return index, fmt.Errorf("Pi 保留切点不在当前可见消息边界")
			}
		}
		return index, ErrPreparationInvalid
	}
	return index, nil
}

// cloudAgentNativeCompactionVisibleBoundary allows an invisible recovery
// context_edit suffix when no context-producing entry follows the boundary.
func cloudAgentNativeCompactionVisibleBoundary(prep PreparationMetadata, source *cloudAgentPiCompactionSource, branch []CompactionEntry) int {
	index := -1
	for i, entry := range branch {
		if entry.ID != prep.FirstKeptEntryID || entry.Type != "context_edit" {
			continue
		}
		visibleAfter := false
		for _, suffix := range branch[i:] {
			for _, id := range source.MessageEntryIDs {
				if suffix.ID == id {
					visibleAfter = true
				}
			}
		}
		if !visibleAfter {
			index = len(source.Messages)
		}
	}
	return index
}

// cloudAgentNativeCompactionHistoryEnd returns where summarized history stops: the
// kept index, or for a split turn the start of that turn.
func cloudAgentNativeCompactionHistoryEnd(prep PreparationMetadata, source *cloudAgentPiCompactionSource, index, start int) (int, error) {
	historyEnd := index
	if prep.IsSplitTurn {
		historyEnd = -1
		for i := index - 1; i >= start; i-- {
			if stringField(source.Messages[i], "role") == "user" {
				historyEnd = i
				break
			}
		}
		if historyEnd < start || prep.TurnPrefixMessagesCount == 0 {
			return historyEnd, fmt.Errorf("Pi 长轮压缩缺少有效的轮次前缀")
		}
	} else if prep.TurnPrefixMessagesCount != 0 {
		return historyEnd, fmt.Errorf("Pi 普通压缩不能包含轮次前缀")
	}
	return historyEnd, nil
}

func cloudAgentNativeCompactionPiMessages(source *cloudAgentPiCompactionSource, branch []CompactionEntry, start, end int) ([]json.RawMessage, error) {
	entries := make(map[string]CompactionEntry, len(branch))
	replacements := make(map[string]json.RawMessage)
	for _, entry := range branch {
		entries[entry.ID] = entry
		if entry.Type == "context_edit" {
			replacements[entry.TargetID] = entry.EditReplacement
		}
	}
	messages := make([]json.RawMessage, 0, end-start)
	for index := start; index < end; index++ {
		entryID := source.MessageEntryIDs[index]
		entry, ok := entries[entryID]
		if !ok || entry.Type != "message" {
			return nil, fmt.Errorf("Pi 消息条目 %q 不在活动分支", entryID)
		}
		if replacement, exists := replacements[entryID]; exists {
			if string(replacement) == "null" {
				return nil, fmt.Errorf("Pi 可见消息 %q 被恢复编辑移除", entryID)
			}
			var edit struct {
				Content json.RawMessage `json:"content"`
			}
			if json.Unmarshal(replacement, &edit) != nil || len(edit.Content) == 0 {
				return nil, fmt.Errorf("Pi 恢复编辑内容无效")
			}
			var message map[string]json.RawMessage
			if json.Unmarshal(entry.Message, &message) != nil {
				return nil, fmt.Errorf("Pi 消息正文无效")
			}
			message["content"] = edit.Content
			entry.Message, _ = json.Marshal(message)
		}
		var body map[string]json.RawMessage
		if json.Unmarshal(entry.Message, &body) != nil {
			return nil, fmt.Errorf("Pi 消息正文无效")
		}
		var role string
		_ = json.Unmarshal(body["role"], &role)
		if role == "toolResult" {
			delete(body, "details")
		}
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		entry.Message = encoded
		projected, visible, err := cloudAgentPiEntryMessage(entry)
		if err != nil || !visible {
			return nil, fmt.Errorf("Pi 消息无法投影到压缩源")
		}
		expected := make(map[string]any, len(source.Messages[index]))
		for key, value := range source.Messages[index] {
			if key != agentcontext.ContextSourceKey {
				expected[key] = value
			}
		}
		actualJSON, _ := json.Marshal(projected.Value)
		expectedJSON, _ := json.Marshal(expected)
		if string(actualJSON) != string(expectedJSON) {
			return nil, fmt.Errorf("Pi 原始消息与压缩源投影不一致")
		}
		messages = append(messages, encoded)
	}
	return messages, nil
}

// cloudAgentNativeCompactionToolPairs requires retained calls and results to stay paired.
func cloudAgentNativeCompactionToolPairs(retained []map[string]any) error {
	pending := map[string]bool{}
	for _, message := range retained {
		for _, call := range creationMaps(message["tool_calls"]) {
			id := stringField(call, "id")
			if id == "" || pending[id] {
				return fmt.Errorf("Pi 保留工具调用无效")
			}
			pending[id] = true
		}
		if stringField(message, "role") == "tool" {
			id := stringField(message, "tool_call_id")
			if !pending[id] {
				return fmt.Errorf("Pi 保留工具结果缺少调用")
			}
			delete(pending, id)
		}
	}
	if len(pending) != 0 {
		return fmt.Errorf("Pi 保留工具调用缺少结果")
	}
	return nil
}

func NativeCompactionKeptIndex(prep PreparationMetadata, raw json.RawMessage, branch []CompactionEntry) (int, error) {
	var source cloudAgentPiCompactionSource
	if err := json.Unmarshal(raw, &source); err != nil {
		return -1, err
	}
	return cloudAgentNativeCompactionKeptIndex(prep, &source, branch)
}
func NativeCompactionHistoryEnd(prep PreparationMetadata, raw json.RawMessage, index, start int) (int, error) {
	var source cloudAgentPiCompactionSource
	if err := json.Unmarshal(raw, &source); err != nil {
		return -1, err
	}
	return cloudAgentNativeCompactionHistoryEnd(prep, &source, index, start)
}
func NativeCompactionPiMessages(raw json.RawMessage, branch []CompactionEntry, start, end int) ([]json.RawMessage, error) {
	var source cloudAgentPiCompactionSource
	if err := json.Unmarshal(raw, &source); err != nil {
		return nil, err
	}
	return cloudAgentNativeCompactionPiMessages(&source, branch, start, end)
}
func NativeCompactionToolPairs(raw json.RawMessage) error {
	var messages []map[string]any
	if err := json.Unmarshal(raw, &messages); err != nil {
		return err
	}
	return cloudAgentNativeCompactionToolPairs(messages)
}
