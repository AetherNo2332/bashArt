package context

import (
	"errors"
	"fmt"
	"yingce/backend/internal/kernel"
)

var ErrContextOverBudget = errors.New("Agent model context exceeds input budget")

// FitPort exposes only the operations needed to remove an entire tool round.
// Remove must retain the host's original message values and unknown fields.
type FitPort interface {
	EstimatedTokens() (int, error)
	MessageCount() int
	Role(int) string
	Remove(start, end int)
}

func removableToolRound(port FitPort) (int, int, bool) {
	count := port.MessageCount()
	for index := 0; index < count-3; index++ {
		if port.Role(index) != "assistant" {
			continue
		}
		end := index + 1
		for end < count && port.Role(end) == "tool" {
			end++
		}
		if end < count-2 {
			return index, end, true
		}
	}
	return 0, 0, false
}
func FitModelContext(port FitPort, maxTokens int) error {
	if missingContextPort(port) {
		return kernel.WrapAppError(400, "Agent 模型上下文端口不可用", ErrContextOverBudget)
	}
	for {
		tokens, err := port.EstimatedTokens()
		if err != nil {
			return err
		}
		if tokens <= maxTokens {
			return nil
		}
		start, end, ok := removableToolRound(port)
		if !ok {
			return kernel.WrapAppError(400, fmt.Sprintf("用户指令与当前执行事实超过模型输入预算（%d Token），请缩小本轮范围", maxTokens), ErrContextOverBudget)
		}
		port.Remove(start, end)
	}
}
