package context

import (
	"encoding/json"
	"math"
	agentbudget "yingce/backend/internal/agent/budget"
)

const MaxCompactionsPerRun = 4
const KeepContextPairs = 2
const CompactionOperation = "cloud_agent_context_compaction"

type PressureReading struct {
	ProjectedTokens   int     `json:"projectedTokens"`
	UsableInputTokens int     `json:"usableInputTokens"`
	Ratio             float64 `json:"ratio"`
	TokenSource       string  `json:"tokenSource"`
	CompactAtTokens   int     `json:"compactAtTokens,omitempty"`
	OverheadTokens    int     `json:"overheadTokens,omitempty"`
	BudgetSource      string  `json:"budgetSource,omitempty"`
}
type CompactionRequest struct {
	Status            string  `json:"status"`
	SourceBytes       int     `json:"sourceBytes"`
	TurnCount         int     `json:"turnCount"`
	Resume            bool    `json:"resume,omitempty"`
	ProjectedTokens   int     `json:"projectedTokens,omitempty"`
	UsableInputTokens int     `json:"usableInputTokens,omitempty"`
	Ratio             float64 `json:"ratio,omitempty"`
	TokenSource       string  `json:"tokenSource,omitempty"`
}
type CompactionFacts struct {
	Pending         bool
	ActiveTaskID    string
	Count           int
	Budget          agentbudget.ContextBudget
	EstimatedTokens int
	Anchor          *agentbudget.TokenAnchor
	Messages        []HistoryMessage
	SourceBytes     int
}

func CompactionReading(budget agentbudget.ContextBudget, estimate int, anchor *agentbudget.TokenAnchor) (PressureReading, bool) {
	tokens, source := agentbudget.ProjectedInputTokens(estimate, anchor)
	reading := PressureReading{ProjectedTokens: tokens, UsableInputTokens: budget.InputBudgetTokens, CompactAtTokens: budget.CompactAtTokens, OverheadTokens: budget.OverheadTokens, BudgetSource: budget.Source, TokenSource: source}
	if budget.InputBudgetTokens > 0 {
		reading.Ratio = math.Round(float64(tokens)/float64(budget.InputBudgetTokens)*10000) / 10000
	}
	return reading, budget.Source != "" && budget.Source != "default"
}
func ConversationTurnCount(messages []HistoryMessage) int {
	count := 0
	for _, message := range messages {
		if message.Role != "user" || message.Transient {
			continue
		}
		if message.Source == "checkpoint" {
			if checkpoint, err := ParseFrame(message.Content); err == nil {
				count = max(count, checkpoint.CompactedTurnCount)
				continue
			}
		}
		count++
	}
	return count
}
func PlanCompaction(facts CompactionFacts) (CompactionRequest, json.RawMessage, bool) {
	if facts.Pending || facts.ActiveTaskID != "" || facts.Count >= MaxCompactionsPerRun {
		return CompactionRequest{}, nil, false
	}
	reading, known := CompactionReading(facts.Budget, facts.EstimatedTokens, facts.Anchor)
	needed := ShouldCompact(len(facts.Messages), facts.SourceBytes, ThresholdHistoryMessages, ThresholdBytes)
	if known {
		needed = reading.ProjectedTokens >= reading.CompactAtTokens
	}
	if !needed {
		return CompactionRequest{}, nil, false
	}
	turns := ConversationTurnCount(facts.Messages)
	request := CompactionRequest{Status: "requested", SourceBytes: facts.SourceBytes, TurnCount: turns, Resume: true, ProjectedTokens: reading.ProjectedTokens, UsableInputTokens: reading.UsableInputTokens, Ratio: reading.Ratio, TokenSource: reading.TokenSource}
	return request, CompactionEvent(reading, known, facts.SourceBytes, turns), true
}
func CompactionEvent(reading PressureReading, known bool, bytes, turns int) json.RawMessage {
	payload := map[string]any{"reason": "threshold", "sourceBytes": bytes, "turnCount": turns}
	if !known {
		payload["basis"] = "bytes"
	} else {
		payload["basis"] = "tokens"
		payload["projectedTokens"] = reading.ProjectedTokens
		payload["usableInputTokens"] = reading.UsableInputTokens
		payload["compactAtTokens"] = reading.CompactAtTokens
		payload["pressureRatio"] = math.Round(reading.Ratio*10000) / 10000
		payload["budgetSource"] = reading.BudgetSource
		payload["thresholdRatio"] = CompactionRatio
		payload["tokenSource"] = reading.TokenSource
		if reading.OverheadTokens > 0 {
			payload["overheadTokens"] = reading.OverheadTokens
		}
	}
	raw, _ := json.Marshal(payload)
	return raw
}
