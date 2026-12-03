package app

import (
	"context"
	"encoding/json"
	"errors"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const retiredSubagentReason = "agent_subagent_retired"
const retiredSubagentMessage = "旧版子代理机制已退役，本轮已停止；请新建消息继续。"

// Inspect only the legacy envelope; historical decoding remains available even
// when a retired execution is no longer eligible to run.
func retiredSubagentRuntime(raw string) bool {
	var legacy struct {
		Subagent        json.RawMessage `json:"subagent"`
		ActiveSubagents int             `json:"activeSubagents"`
		Request         struct {
			Enabled bool `json:"subagentEnabled"`
			Write   bool `json:"subagentWriteEnabled"`
		} `json:"request"`
		Capabilities struct {
			Tools map[string]int `json:"tools"`
		} `json:"capabilities"`
	}
	if json.Unmarshal([]byte(raw), &legacy) != nil {
		return false
	}
	if legacy.Request.Enabled || legacy.Request.Write || legacy.ActiveSubagents > 0 ||
		(len(legacy.Subagent) > 0 && string(legacy.Subagent) != "null") {
		return true
	}
	for _, name := range []string{"spawn_subagent", "wait_subagents", "message_subagent", "subagent_status", "send_parent_message", "finish_subagent"} {
		if legacy.Capabilities.Tools[name] > 0 {
			return true
		}
	}
	return false
}

func (s *Service) stopRetiredSubagentRun(run *model.CloudAgentExecution) error {
	return s.mutatePiControl(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		if cloudAgentRunTerminal(current.Status) {
			return nil
		}
		current.Status = "failed"
		current.FailureMessage = retiredSubagentMessage
		current.CleanupPending = true
		current.NextRecoveryAt = nil
		current.RecoveryStatus = "exhausted"
		return appendWorkerEvent(current, "run_failed", map[string]any{"reason": retiredSubagentReason, "text": retiredSubagentMessage})
	})
}

func (s *Service) SweepRetiredSubagentRuns(ctx context.Context) (int, error) {
	count, after := 0, ""
	for {
		runs, err := s.repo.RetiredSubagentCandidates(after, 100)
		if err != nil {
			return count, err
		}
		for _, candidate := range runs {
			if err := ctx.Err(); err != nil {
				return count, err
			}
			after = candidate.ID
			if !candidate.LegacyFamily && candidate.WaitKind != "subagents" && !retiredSubagentRuntime(candidate.StateJSON) {
				continue
			}
			if err := s.stopRetiredSubagentRun(&candidate.CloudAgentExecution); err != nil {
				if errors.Is(err, repository.ErrCreationConflict) {
					continue
				}
				return count, err
			}
			count++
		}
		if len(runs) < 100 {
			return count, nil
		}
	}
}

func retiredSubagentExecutionError(run *model.CloudAgentExecution) error {
	if run.WaitKind == "subagents" || retiredSubagentRuntime(run.StateJSON) {
		return kernel.NewAppError(409, retiredSubagentMessage)
	}
	return nil
}
