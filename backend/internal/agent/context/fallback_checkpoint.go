package context

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"yingce/backend/internal/kernel"
)

type DecisionFact struct{ Key, Value string }
type FallbackFacts struct {
	Turns                                     int
	Messages                                  []HistoryMessage
	UserPrompt, CurrentPrompt, PermissionMode string
	MaxCredits                                float64
	Decisions                                 []DecisionFact
	Events                                    []json.RawMessage
}

func fallbackHistory(checkpoint Checkpoint, messages []HistoryMessage) (Checkpoint, string) {
	var history []string
	for _, message := range messages {
		if message.Transient {
			continue
		}
		content := strings.TrimSpace(message.Content)
		if message.Source == "checkpoint" {
			if previous, err := ParseFrame(content); err == nil {
				checkpoint = previous
				continue
			}
		}
		if (message.Role == "user" || message.Role == "assistant") && content != "" {
			history = append(history, message.Role+": "+kernel.TruncateRunes(content, 1800))
		}
	}
	if len(history) > 8 {
		history = history[len(history)-8:]
	}
	return checkpoint, strings.Join(history, "\n")
}
func FallbackCheckpoint(facts FallbackFacts) Checkpoint {
	checkpoint, history := fallbackHistory(Checkpoint{Version: Version, CompactedTurnCount: facts.Turns}, facts.Messages)
	checkpoint.HistorySummary = kernel.TruncateRunes(strings.TrimSpace(checkpoint.HistorySummary+"\n"+history), 10000)
	checkpoint.ScriptDesign = kernel.TruncateRunes(strings.TrimSpace(checkpoint.ScriptDesign+"\n"+facts.UserPrompt+"\n"+history), 10000)
	checkpoint.CurrentWork = kernel.TruncateRunes(facts.CurrentPrompt, 3000)
	checkpoint.NextStep = "继续当前工作；执行前重新读取画布和任务状态，并优先处理未完成任务。"
	checkpoint.Constraints = append(checkpoint.Constraints, fmt.Sprintf("权限模式：%s；本轮预算上限：%.4f credits", facts.PermissionMode, facts.MaxCredits))
	decisions := append([]DecisionFact(nil), facts.Decisions...)
	sort.Slice(decisions, func(i, j int) bool { return decisions[i].Key < decisions[j].Key })
	for _, decision := range decisions {
		checkpoint.Decisions = append(checkpoint.Decisions, decision.Key+": "+kernel.TruncateRunes(decision.Value, 1200))
	}
	for _, raw := range facts.Events {
		encoded := kernel.TruncateRunes(string(raw), 1200)
		checkpoint.OperationHistory = append(checkpoint.OperationHistory, encoded)
		var event struct{ Event, Status string }
		_ = json.Unmarshal(raw, &event)
		if event.Event == "generation_task_created" || event.Status == "running" {
			checkpoint.PendingTasks = append(checkpoint.PendingTasks, encoded)
		}
	}
	if len(checkpoint.OperationHistory) > 24 {
		checkpoint.OperationHistory = checkpoint.OperationHistory[len(checkpoint.OperationHistory)-24:]
	}
	if len(checkpoint.PendingTasks) > 12 {
		checkpoint.PendingTasks = checkpoint.PendingTasks[len(checkpoint.PendingTasks)-12:]
	}
	return checkpoint
}
func boundCheckpointList(values []string, count, runes int) []string {
	if len(values) > count {
		values = values[len(values)-count:]
	}
	result := make([]string, 0, len(values))
	for _, value := range values {
		result = append(result, kernel.TruncateRunes(value, runes))
	}
	return result
}
func BoundCheckpoint(checkpoint Checkpoint) Checkpoint {
	checkpoint.HistorySummary = kernel.TruncateRunes(checkpoint.HistorySummary, 3000)
	checkpoint.ScriptDesign = kernel.TruncateRunes(checkpoint.ScriptDesign, 4000)
	checkpoint.CurrentWork = kernel.TruncateRunes(checkpoint.CurrentWork, 800)
	checkpoint.NextStep = kernel.TruncateRunes(checkpoint.NextStep, 500)
	checkpoint.OperationHistory = boundCheckpointList(checkpoint.OperationHistory, 10, 150)
	checkpoint.PendingTasks = boundCheckpointList(checkpoint.PendingTasks, 6, 150)
	checkpoint.Decisions = boundCheckpointList(checkpoint.Decisions, 8, 150)
	checkpoint.Constraints = boundCheckpointList(checkpoint.Constraints, 8, 150)
	checkpoint.UserPreferences = boundCheckpointList(checkpoint.UserPreferences, 6, 300)
	return checkpoint
}
