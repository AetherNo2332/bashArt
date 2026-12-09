package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"time"
	agentscheduler "yingce/backend/internal/agent/scheduler"
	"yingce/backend/internal/agent/watchdog"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const cloudAgentStuckAfter = 5 * time.Minute
const cloudAgentConflictLogThreshold = 15

func (s *Service) terminateStuckCloudAgent(run *model.CloudAgentExecution) bool {
	if run == nil || run.CleanupPending || (run.Status != "running" && run.Status != "queued") {
		return false
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return false
	}
	if s.cloudAgentHasLiveWork(run, &state) {
		return false
	}
	last := cloudAgentLastEventAt(&state)
	if last.IsZero() || time.Since(last) < cloudAgentStuckAfter {
		return false
	}
	idle := time.Since(last)
	if err := s.terminateCloudAgent(run, fmt.Sprintf("运行已 %.0f 分钟没有任何进展（既没有新事件、也没有在跑的任务），已判定为卡住并停止；可以重新发起", idle.Minutes())); err != nil {
		if !errors.Is(err, repository.ErrCreationConflict) {
			log.Printf("agent stuck cleanup %s: %v", run.ID, err)
		}
		return false
	}
	log.Printf("agent scheduler: run=%s 判定卡死并收尾（最后一条事件在 %.0f 分钟前）", run.ID, idle.Minutes())
	return true
}

func (s *Service) cloudAgentHasLiveWork(run *model.CloudAgentExecution, state *cloudAgentRuntime) bool {
	if cloudAgentMediaBatchActive(state) {
		return true
	}
	taskIDs := []string{state.ActiveTaskID, state.MediaTaskID, state.StoryboardTaskID}
	for _, taskID := range taskIDs {
		if taskID == "" {
			continue
		}
		task, err := s.repo.TaskForUser(run.UserID, taskID)
		if err != nil {
			return true
		}
		if model.TaskStatusActive(task.Status) {
			return true
		}
	}
	return false
}

func cloudAgentLastEventAt(state *cloudAgentRuntime) time.Time {
	if state == nil || len(state.Events) == 0 {
		return time.Time{}
	}
	return state.Events[len(state.Events)-1].CreatedAt
}

func (s *Service) noteCloudAgentSchedulerConflict(runID string) {
	if s.agentConflictStreak == nil {
		s.agentConflictStreak = map[string]int{}
	}
	s.agentConflictStreak[runID]++
	if streak := s.agentConflictStreak[runID]; streak == cloudAgentConflictLogThreshold {
		log.Printf("agent scheduler: run=%s 连续 %d 次 CAS 冲突（另有写者持续占用该行），这一轮很可能卡住了", runID, streak)
	}
}

func (s *Service) clearCloudAgentSchedulerConflict(runID string) {
	if s.agentConflictStreak == nil {
		return
	}
	delete(s.agentConflictStreak, runID)
}

func (s *Service) wakeAgentMessages() {
	s.AgentMessageRuntime.Wake()
}

func (s *Service) startAgentMessages() {
	if err := s.AgentMessageRuntime.Start(); err != nil {
		slog.Error("agent messages start failed", "error", err)
	}
}

func (s *Service) dispatchAgentConversation(userID, conversationID string) (bool, error) {
	return s.AgentMessageRuntime.DispatchConversation(userID, conversationID)
}

func (s *Service) recoverAgentMessageClaim(row model.AgentQueuedMessage, cause error) error {
	return s.AgentMessageRuntime.RecoverClaim(row, cause)
}

func (s *Service) pauseAgentMessagesForStop(userID string, run *model.CloudAgentExecution) (*model.CloudAgentExecution, error) {
	return s.AgentMessageRuntime.PauseForStop(userID, run)
}

func (s *Service) finishAgentToolOperation(op *model.AgentToolOperation, owner, status, message string) {
	s.AgentOperationsRuntime.Finish(op, owner, status, message)
}

func (s *Service) runAgentToolOperationTask(op *model.AgentToolOperation, owner string) {
	s.AgentOperationsRuntime.Run(op, owner)
}

func agentToolOperationOutcome(receipt *PiToolReceipt, err error) (string, string) {
	return agentscheduler.OperationOutcome(agentOperationReceiptToOwner(receipt), err)
}

func (s *Service) advanceAgentToolOperation(op *model.AgentToolOperation, owner string, run *model.CloudAgentExecution, epoch int64) (*PiToolReceipt, error) {
	v, err := s.AgentOperationsRuntime.Advance(op, owner, run, epoch)
	return agentOperationReceiptFromOwner(v), err
}

func (s *Service) wakeAgentTools() {
	s.AgentOperationsRuntime.Wake()
}

func (s *Service) startAgentToolOperations() {
	if err := s.AgentOperationsRuntime.Start(); err != nil {
		slog.Error("agent tools start failed", "error", err)
	}
}

func (s *Service) startAgentWatchdog() {
	if err := watchdog.Start(s.WorkerRuntime(), watchdog.Binding{Retired: s.SweepRetiredSubagentRuns, Recoveries: s.SweepWorkerRecoveries, Stalled: s.SweepStalledPiAgentRuns, Unclaimed: s.SweepUnclaimedPiAgentRuns, Generations: s.SettlePendingCloudAgentGenerations, Cleanups: s.DrainPendingPiAgentCleanups}); err != nil {
		slog.Error("agent watchdog start failed", "error", err)
	}
}

// Historical in-process query result codec; no query or pricing decisions.
func decodeCloudAgentQuery[T any](raw json.RawMessage) (any, error) {
	var err error
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	if _, multi := fields["groups"]; !multi {
		var result T
		err = json.Unmarshal(raw, &result)
		return &result, err
	}
	var result map[string]any
	if err = json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	var groups []json.RawMessage
	if err = json.Unmarshal(fields["groups"], &groups); err != nil {
		return nil, err
	}
	values := make([]map[string]any, 0, len(groups))
	for _, body := range groups {
		var group map[string]any
		var encoded struct {
			Group, RowCount int
			RowIDs          []string `json:"rowIds"`
			Catalog         T
		}
		if err = json.Unmarshal(body, &group); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(body, &encoded); err != nil {
			return nil, err
		}
		group["group"], group["rowCount"], group["rowIds"], group["catalog"] = encoded.Group, encoded.RowCount, encoded.RowIDs, &encoded.Catalog
		values = append(values, group)
	}
	result["groups"] = values
	for _, key := range []string{"totalRows", "requestedRows", "resolvedRows", "failedRows"} {
		var value int
		if err = json.Unmarshal(fields[key], &value); err != nil {
			return nil, err
		}
		result[key] = value
	}
	if rows, ok := result["rows"].([]any); ok {
		for _, item := range rows {
			if row, ok := item.(map[string]any); ok {
				if group, ok := row["group"].(float64); ok {
					row["group"] = int(group)
				}
			}
		}
	}
	return result, nil
}
