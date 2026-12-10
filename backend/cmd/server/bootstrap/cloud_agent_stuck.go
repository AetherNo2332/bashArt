package bootstrap

import (
	"encoding/json"
	"errors"
	"log"
	"log/slog"
	"math"
	"time"
	"yingce/backend/internal/agent/runlife"
	agentscheduler "yingce/backend/internal/agent/scheduler"
	"yingce/backend/internal/agent/watchdog"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const cloudAgentStuckAfter = runlife.StuckAfter
const cloudAgentConflictLogThreshold = runlife.ConflictLogThreshold

func cloudAgentProgress(run *model.CloudAgentExecution, state *cloudAgentRuntime) runlife.Progress {
	return runlife.Progress{CleanupPending: run.CleanupPending, Status: run.Status, LastEvent: cloudAgentLastEventAt(state), BatchActive: cloudAgentMediaBatchActive(state), TaskIDs: []string{state.ActiveTaskID, state.MediaTaskID, state.StoryboardTaskID}}
}
func (s *Host) cloudAgentTaskActive(userID, taskID string) (bool, error) {
	task, err := s.repo.TaskForUser(userID, taskID)
	if err != nil {
		return false, err
	}
	return model.TaskStatusActive(task.Status), nil
}
func (s *Host) terminateStuckCloudAgent(run *model.CloudAgentExecution) bool {
	if run == nil {
		return false
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return false
	}
	return runlife.TerminateStuck(run.ID, cloudAgentProgress(run, &state), time.Now(), runlife.StuckPort{
		TaskActive: func(id string) (bool, error) { return s.cloudAgentTaskActive(run.UserID, id) },
		Terminate:  func(message string) error { return s.terminateCloudAgent(run, message) },
		Conflict:   func(err error) bool { return errors.Is(err, repository.ErrCreationConflict) }, Log: log.Printf,
	})
}
func (s *Host) cloudAgentHasLiveWork(run *model.CloudAgentExecution, state *cloudAgentRuntime) bool {
	return runlife.HasLiveWork(cloudAgentProgress(run, state), func(id string) (bool, error) { return s.cloudAgentTaskActive(run.UserID, id) })
}
func cloudAgentLastEventAt(state *cloudAgentRuntime) time.Time {
	if state == nil || len(state.Events) == 0 {
		return time.Time{}
	}
	return state.Events[len(state.Events)-1].CreatedAt
}
func (s *Host) noteCloudAgentSchedulerConflict(runID string) {
	s.agentConflictStreak = runlife.NoteConflict(s.agentConflictStreak, runID, log.Printf)
}
func (s *Host) clearCloudAgentSchedulerConflict(runID string) { delete(s.agentConflictStreak, runID) }

func (s *Host) wakeAgentMessages() {
	s.AgentMessageRuntime.Wake()
}

func (s *Host) startAgentMessages() {
	if err := s.AgentMessageRuntime.Start(); err != nil {
		slog.Error("agent messages start failed", "error", err)
	}
}

func (s *Host) dispatchAgentConversation(userID, conversationID string) (bool, error) {
	return s.AgentMessageRuntime.DispatchConversation(userID, conversationID)
}

func (s *Host) recoverAgentMessageClaim(row model.AgentQueuedMessage, cause error) error {
	return s.AgentMessageRuntime.RecoverClaim(row, step17AgentMessageError(cause))
}

func (s *Host) pauseAgentMessagesForStop(userID string, run *model.CloudAgentExecution) (*model.CloudAgentExecution, error) {
	return s.AgentMessageRuntime.PauseForStop(userID, run)
}

func (s *Host) finishAgentToolOperation(op *model.AgentToolOperation, owner, status, message string) {
	s.AgentOperationsRuntime.Finish(op, owner, status, message)
}

func (s *Host) runAgentToolOperationTask(op *model.AgentToolOperation, owner string) {
	s.AgentOperationsRuntime.Run(op, owner)
}

func agentToolOperationOutcome(receipt *PiToolReceipt, err error) (string, string) {
	return agentscheduler.OperationOutcome(agentOperationReceiptToOwner(receipt), err)
}

func (s *Host) advanceAgentToolOperation(op *model.AgentToolOperation, owner string, run *model.CloudAgentExecution, epoch int64) (*PiToolReceipt, error) {
	v, err := s.AgentOperationsRuntime.Advance(op, owner, run, epoch)
	return agentOperationReceiptFromOwner(v), err
}

func (s *Host) wakeAgentTools() {
	s.AgentOperationsRuntime.Wake()
}

func (s *Host) startAgentToolOperations() {
	if err := s.AgentOperationsRuntime.Start(); err != nil {
		slog.Error("agent tools start failed", "error", err)
	}
}

func (s *Host) startAgentWatchdog() {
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
		normalizeCloudAgentModelQuery(any(&result))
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
			Quote           *legacyStoryboardGroupQuote `json:"quote"`
		}
		if err = json.Unmarshal(body, &group); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(body, &encoded); err != nil {
			return nil, err
		}
		normalizeCloudAgentModelQuery(any(&encoded.Catalog))
		group["group"], group["rowCount"], group["rowIds"], group["catalog"] = encoded.Group, encoded.RowCount, encoded.RowIDs, &encoded.Catalog
		if specs, ok := group["resolvedSpecs"].(map[string]any); ok {
			group["resolvedSpecs"] = legacyIntegralNumbers(specs)
		}
		if encoded.Quote != nil {
			group["quote"] = encoded.Quote.compatibilityValue()
		}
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

// normalizeCloudAgentModelQuery restores the typed detail fields that the
// historical query projection returned before the domain port switched to
// json.RawMessage.
func normalizeCloudAgentModelQuery(value any) {
	result, ok := value.(*cloudAgentModelQueryResult)
	if !ok || result == nil {
		return
	}
	for index := range result.Models {
		detail := result.Models[index].Details
		if detail == nil {
			continue
		}
		for _, combination := range detail.BillableCombinations {
			selector, ok := combination["selector"].(map[string]any)
			if !ok {
				continue
			}
			typed := make(map[string]string, len(selector))
			for key, item := range selector {
				if text, ok := item.(string); ok {
					typed[key] = text
				}
			}
			combination["selector"] = typed
		}
	}
}

// legacyIntegralNumbers restores the concrete number types that the historical
// query projection used before the domain port switched to json.RawMessage.
func legacyIntegralNumbers(value any) any {
	switch item := value.(type) {
	case map[string]any:
		for key, field := range item {
			item[key] = legacyIntegralNumbers(field)
		}
		return item
	case []any:
		for index, field := range item {
			item[index] = legacyIntegralNumbers(field)
		}
		return item
	case float64:
		if item == math.Trunc(item) && item >= math.MinInt32 && item <= math.MaxInt32 {
			return int(item)
		}
		return item
	}
	return value
}

type legacyStoryboardGroupQuote struct {
	RowCount int  `json:"rowCount"`
	Complete bool `json:"complete"`
	Quotes   []struct {
		SelectionID        string `json:"selectionId"`
		RowCount           int    `json:"rowCount"`
		AmountMicrocredits int64  `json:"amountMicrocredits"`
		Estimated          bool   `json:"estimated"`
	} `json:"quotes"`
}

func (quote legacyStoryboardGroupQuote) compatibilityValue() map[string]any {
	values := make([]map[string]any, 0, len(quote.Quotes))
	for _, item := range quote.Quotes {
		values = append(values, map[string]any{
			"selectionId": item.SelectionID, "rowCount": item.RowCount,
			"amountMicrocredits": item.AmountMicrocredits, "estimated": item.Estimated,
		})
	}
	return map[string]any{"rowCount": quote.RowCount, "complete": quote.Complete, "quotes": values}
}
