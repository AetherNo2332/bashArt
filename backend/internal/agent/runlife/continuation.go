package runlife

import (
	"strings"
	"yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
)

type ParentFacts struct {
	SameScope, SameDefinition bool
	Status                    string
	RequireContext            func() error
}

func ValidateParent(facts ParentFacts) error {
	if !facts.SameScope {
		return kernel.Forbidden("不能跨业务对象追加 Agent 消息")
	}
	if facts.RequireContext == nil {
		return ErrUnavailable
	}
	if err := facts.RequireContext(); err != nil {
		return err
	}
	if !facts.SameDefinition {
		return kernel.Forbidden("不能更换同一 Agent 会话的配置身份")
	}
	if facts.Status == "queued" || facts.Status == "running" {
		return kernel.NewAppError(409, "上一轮仍在执行，请等待结束")
	}
	return nil
}
func ValidateParentFinished(status string, cleanupPending bool) error {
	if !runtime.TerminalStatus(status) || cleanupPending {
		return kernel.NewAppError(409, "上一轮 Agent 尚未结束")
	}
	return nil
}

type HistoryMessage struct {
	Role, Content                       string
	DeliveredInterjection, HasToolCalls bool
}

func ContinuationHistory(history []generation.TextMessage, messages []HistoryMessage, includesCurrent bool, historyCount int, prompt, reply string) []generation.TextMessage {
	if !includesCurrent {
		history = append(history, generation.TextMessage{Role: "user", Content: prompt})
		history = appendInterjections(history, messages)
		return append(history, generation.TextMessage{Role: "assistant", Content: reply})
	}
	after := messages[historyCount:]
	history = appendInterjections(history, after)
	if strings.TrimSpace(reply) != "" {
		for index := len(after) - 1; index >= 0; index-- {
			message := after[index]
			if message.Role == "assistant" && message.Content == reply {
				if !message.HasToolCalls {
					history = append(history, generation.TextMessage{Role: "assistant", Content: reply})
				}
				break
			}
		}
	}
	return history
}
func appendInterjections(history []generation.TextMessage, messages []HistoryMessage) []generation.TextMessage {
	for _, message := range messages {
		if message.DeliveredInterjection {
			history = append(history, generation.TextMessage{Role: "user", Content: message.Content})
		}
	}
	return history
}
