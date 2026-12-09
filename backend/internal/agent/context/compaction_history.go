package context

import (
	"strings"
	"yingce/backend/internal/generation"
)

// HistoryMessage is a scalar projection; the host classifies source lifetimes.
type HistoryMessage struct {
	Role         string
	Content      string
	ContentValid bool
	Source       string
	Transient    bool
	HasToolCalls bool
}

// CompleteTurnTail 取会话尾部最近 pairs 轮**完整**对话。
//
// 按轮次裁剪时必须成立的不变量（与上游既有口径一致；轮内已不再做正文卸载，这里是压缩
// 唯一的裁剪口径）：
//   - 绝不以 assistant(tool_calls) 或 tool 回执开头：不制造"有调用没结果"的半截轮次；
//   - 带工具调用的 assistant 一律不进这里——它的调用参数与结果不在纯文本对里，
//     留下来会让下一轮收到一个永远闭合不了的调用；
//   - 检查点正文（带 checkpoint 来源标记）不算一轮，避免把摘要当成用户原话，
//     也不把运行时帧/续轮交接帧当成用户要求。
func CompleteTurnTail(messages []HistoryMessage, pairs int) []generation.TextMessage {
	complete := make([]generation.TextMessage, 0, max(0, pairs)*2)
	var pending *generation.TextMessage
	for _, message := range messages {
		role, content := message.Role, strings.TrimSpace(message.Content)
		if (role != "user" && role != "assistant") || content == "" || message.Transient {
			continue
		}
		if message.Source == "checkpoint" {
			if _, err := ParseFrame(content); err == nil {
				continue
			}
		}
		if role == "user" {
			candidate := generation.TextMessage{Role: role, Content: content}
			pending = &candidate
			continue
		}
		if message.HasToolCalls || pending == nil {
			continue
		}
		complete = append(complete, *pending, generation.TextMessage{Role: role, Content: content})
		pending = nil
	}
	start := max(0, len(complete)-max(0, pairs)*2)
	result := append([]generation.TextMessage(nil), complete[start:]...)
	// 尚未收到回答的最后一条用户要求也必须原样保留；否则压缩会把当前目标
	// 只交给不可信的模型摘要，模型漏写时下一步便静默失去用户指令。
	if pending != nil {
		result = append(result, *pending)
	}
	return result
}

// RetainedTurnCount 数的是"压缩后仍原样留在上下文里的用户轮次"。
func RetainedTurnCount(retained []generation.TextMessage) int {
	count := 0
	for _, message := range retained {
		if message.Role == "user" {
			count++
		}
	}
	return count
}

// RecentConversation 是"只留最近两轮"的语义化别名，保留给既有调用点。
func RecentConversation(messages []HistoryMessage, pairs int) []generation.TextMessage {
	return CompleteTurnTail(messages, pairs)
}

// CheckpointHistory 组装压缩后的历史：检查点 + 回执 + 最近 N 对原文。
// 回执是必须的——它让检查点这段 user 消息后面紧跟 assistant，历史仍保持正常交替。
func CheckpointHistory(checkpoint Checkpoint, recent []generation.TextMessage) ([]generation.TextMessage, error) {
	framed, err := Frame(checkpoint)
	if err != nil {
		return nil, err
	}
	history := []generation.TextMessage{{Role: "user", Content: framed, AgentContextSource: "checkpoint"}, {Role: "assistant", Content: Acknowledgement}}
	return append(history, recent...), nil
}

// 旧运行记录没有单独保存历史；只从模型请求中当前用户消息之前的严格交替前缀恢复。
func LegacyHistory(messages []HistoryMessage, currentPrompt string) []generation.TextMessage {
	filtered := make([]HistoryMessage, 0, len(messages))
	for _, message := range messages {
		if message.Transient {
			continue
		}
		filtered = append(filtered, message)
	}
	messages = filtered
	currentIndex := -1
	for index, message := range messages {
		role := message.Role
		content := message.Content
		if role != "user" && role != "assistant" {
			break
		}
		if role == "user" && content == currentPrompt {
			currentIndex = index
		}
	}
	if currentIndex < 0 || currentIndex%2 != 0 {
		return nil
	}
	history := make([]generation.TextMessage, 0, currentIndex)
	for index := 0; index < currentIndex; index++ {
		role := messages[index].Role
		content, ok := messages[index].Content, messages[index].ContentValid
		if !ok || role != []string{"user", "assistant"}[index%2] {
			return nil
		}
		// 来源标记必须一起搬：丢了它，旧会话里的运行时交接消息会被当成真人轮次参与裁剪。
		message := generation.TextMessage{Role: role, Content: content}
		if source := messages[index].Source; source != "" && source != "runtime" {
			message.AgentContextSource = source
		}
		history = append(history, message)
	}
	return history
}
