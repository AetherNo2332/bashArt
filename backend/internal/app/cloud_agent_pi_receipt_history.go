package app

import (
	"encoding/json"
	"yingce/backend/internal/kernel"

	"yingce/backend/internal/agent/pi"
	"yingce/backend/internal/model"
)

type PiHistoricalToolReceipt = pi.HistoricalToolReceipt

// The assistant entry and model-task acknowledgement commit in one transaction.
// Preserve that exact entry ID rather than guessing a batch from reused call IDs.
func piCheckpointAssistantEntryID(input PiMessageCheckpoint) string {
	return pi.CheckpointAssistantEntryID(input)
}

// piHistoricalFinishEnvelope is the shape of a stored Pi assistant message
// entry, reduced to the finish_run tool-call fields the receipt restore needs.
type piHistoricalFinishEnvelope struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Message struct {
		Role      string `json:"role"`
		Timestamp int64  `json:"timestamp"`
		Content   []struct {
			Type      string          `json:"type"`
			ID        string          `json:"id"`
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		} `json:"content"`
	} `json:"message"`
}

// Only restore an exact finish_run call from the same conversation. Historical
// receipts are data for the model projection, never permission to execute a call.
func (s *Service) piHistoricalFinishReceipts(current *model.CloudAgentExecution, entries []PiAgentSessionEntry) ([]PiHistoricalToolReceipt, error) {
	result := []PiHistoricalToolReceipt{}
	states := map[string]*cloudAgentRuntime{}
	missing := piMissingHistoricalFinishCalls(entries)
	for _, entry := range entries {
		if entry.RunID == current.ID {
			continue
		}
		var envelope piHistoricalFinishEnvelope
		if json.Unmarshal(entry.Entry, &envelope) != nil || envelope.Type != "message" || envelope.Message.Role != "assistant" {
			continue
		}
		for _, part := range envelope.Message.Content {
			if part.Type != "toolCall" || part.Name != "finish_run" || !missing[entry.RunID+"\x00"+envelope.ID+"\x00"+part.ID] {
				continue
			}
			previous, err := s.piHistoricalRunState(current, entry.RunID, states)
			if err != nil {
				return nil, err
			}
			if previous == nil {
				continue
			}
			if previous.PiToolBatchAssistantEntryID == "" || envelope.ID != previous.PiToolBatchAssistantEntryID {
				continue
			}
			for _, call := range previous.Calls {
				if call.ID != part.ID || call.Function.Name != "finish_run" || !cloudAgentFinishArgumentsEquivalent(call.Function.Arguments, part.Arguments) {
					continue
				}
				if receipt := piToolReceipt(previous, previous.PiToolBatchTaskID, part.ID); receipt != nil {
					result = append(result, PiHistoricalToolReceipt{RunID: entry.RunID, AssistantEntryID: envelope.ID, AssistantTimestamp: envelope.Message.Timestamp, CallID: part.ID, Result: receipt.Result, IsError: receipt.IsError})
				}
			}
		}
	}
	return result, nil
}

// finish_run idempotent recovery must compare the complete arguments, not just
// the summary: a restored call cannot silently drop or rewrite continuation.
func cloudAgentFinishArgumentsEquivalent(callArguments string, recorded json.RawMessage) bool {
	return pi.FinishArgumentsEquivalent(callArguments, recorded)
}

// piHistoricalRunState loads (once per run) the terminal Pi run of the same
// conversation that owns a historical entry; nil means it cannot supply receipts.
func (s *Service) piHistoricalRunState(current *model.CloudAgentExecution, runID string, states map[string]*cloudAgentRuntime) (*cloudAgentRuntime, error) {
	if previous, loaded := states[runID]; loaded {
		return previous, nil
	}
	row, err := s.repo.CloudAgent(current.UserID, runID)
	if err != nil {
		if s.repo.IsMissing(err) {
			states[runID] = nil
			return nil, nil
		}
		return nil, err
	}
	if row.Engine != "pi" || !cloudAgentRunTerminal(row.Status) || kernel.FirstNonEmpty(row.ConversationID, row.ID) != kernel.FirstNonEmpty(current.ConversationID, current.ID) {
		states[runID] = nil
		return nil, nil
	}
	decoded, err := cloudAgentDecode(row)
	if err != nil {
		return nil, err
	}
	states[runID] = &decoded
	return &decoded, nil
}

// Match results only within their assistant batch; providers can reuse call IDs
// in later steps. Already complete history needs no database recovery or payload.
func piMissingHistoricalFinishCalls(entries []PiAgentSessionEntry) map[string]bool {
	return pi.MissingHistoricalFinishCalls(entries)
}
