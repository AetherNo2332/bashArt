package runlife

import (
	"context"
	"encoding/json"
	"errors"
	"yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
)

const RetiredReason = "agent_subagent_retired"
const RetiredMessage = "旧版子代理机制已退役，本轮已停止；请新建消息继续。"

var ErrUnavailable = errors.New("Agent run lifecycle port unavailable")

type RetiredCandidate[T any] struct {
	ID, WaitKind string
	LegacyFamily bool
	Checkpoint   json.RawMessage
	Value        T
}
type Retirement[T any] struct {
	Candidates func(after string, limit int) ([]RetiredCandidate[T], error)
	Stop       func(T) error
	Conflict   func(error) bool
}

func RetiredCheckpoint(raw json.RawMessage) bool {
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
	if json.Unmarshal(raw, &legacy) != nil {
		return false
	}
	if legacy.Request.Enabled || legacy.Request.Write || legacy.ActiveSubagents > 0 || (len(legacy.Subagent) > 0 && string(legacy.Subagent) != "null") {
		return true
	}
	for _, name := range []string{"spawn_subagent", "wait_subagents", "message_subagent", "subagent_status", "send_parent_message", "finish_subagent"} {
		if legacy.Capabilities.Tools[name] > 0 {
			return true
		}
	}
	return false
}
func RetiredExecutionError(waitKind string, raw json.RawMessage) error {
	if waitKind == "subagents" || RetiredCheckpoint(raw) {
		return kernel.NewAppError(409, RetiredMessage)
	}
	return nil
}
func RetireStatus(status string) bool { return !runtime.TerminalStatus(status) }
func SweepRetired[T any](ctx context.Context, port Retirement[T]) (int, error) {
	if port.Candidates == nil || port.Stop == nil || port.Conflict == nil {
		return 0, ErrUnavailable
	}
	count, after := 0, ""
	for {
		runs, err := port.Candidates(after, 100)
		if err != nil {
			return count, err
		}
		for _, candidate := range runs {
			if err := ctx.Err(); err != nil {
				return count, err
			}
			after = candidate.ID
			if !candidate.LegacyFamily && candidate.WaitKind != "subagents" && !RetiredCheckpoint(candidate.Checkpoint) {
				continue
			}
			if err := port.Stop(candidate.Value); err != nil {
				if port.Conflict(err) {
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
