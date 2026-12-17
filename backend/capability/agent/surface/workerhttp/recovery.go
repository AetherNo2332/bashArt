package workerhttp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	agentapi "bashart/backend/capability/agent/api"
	"bashart/backend/capability/agent/snapshot"
	"bashart/backend/capability/agent/store"
)

// priorToolBatch mirrors the tool_batch event payload persisted by the tool
// runner, keeping only the fields needed to rebuild recovery entries.
type priorToolBatch struct {
	BatchID string `json:"batch_id"`
	Calls   []struct {
		CallID string      `json:"call_id"`
		Name   string      `json:"name"`
		Args   json.RawMessage `json:"args"`
		Done   bool        `json:"done"`
		Result *ToolResult `json:"result"`
	} `json:"calls"`
}

// buildRecovery reconstructs the confirmed prior branch of a continuation
// from durable store state. Every prior run must already be terminal: a
// non-terminal prior run means the queue/active-run invariant is broken and
// continuation must fail closed instead of guessing a branch.
func (d *Dispatcher) buildRecovery(ctx context.Context, run store.Run) (*snapshot.RecoveryInput, error) {
	if run.ID == "" {
		return nil, fmt.Errorf("%w: continuation run id is required", agentapi.ErrRecoveryUnavailable)
	}
	prior, err := d.deps.Store.ListSessionRuns(ctx, run.UserID, run.SessionID, 200)
	if err != nil {
		return nil, err
	}
	// ListSessionRuns is newest first; rebuild chronologically.
	ordered := make([]store.Run, 0, len(prior))
	for i := len(prior) - 1; i >= 0; i-- {
		if prior[i].ID == run.ID {
			continue
		}
		ordered = append(ordered, prior[i])
	}
	if len(ordered) == 0 {
		return nil, nil
	}
	if len(prior) >= 200 {
		return nil, fmt.Errorf("%w: session run history exceeds the recovery rebuild limit", agentapi.ErrRecoveryUnavailable)
	}
	entries := make([]snapshot.RecoveryEntry, 0, 64)
	injected := make([]string, 0, 8)
	confirmed := int64(0)
	var checkpoint *snapshot.RecoveryCheckpoint

	for _, pr := range ordered {
		if pr.Status != "succeeded" && pr.Status != "failed" && pr.Status != "canceled" {
			return nil, fmt.Errorf("%w: prior run %s is not terminal (%s)", agentapi.ErrRecoveryUnavailable, pr.ID, pr.Status)
		}
		if pr.ConfirmedSeq > confirmed {
			confirmed = pr.ConfirmedSeq
		}
		msg, err := d.deps.Store.GetMessage(ctx, pr.UserID, pr.MessageID)
		if err != nil {
			return nil, fmt.Errorf("%w: prior run %s message: %v", agentapi.ErrRecoveryUnavailable, pr.ID, err)
		}
		if strings.TrimSpace(msg.Text) == "" {
			return nil, fmt.Errorf("%w: prior run %s has an empty user message", agentapi.ErrRecoveryUnavailable, pr.ID)
		}
		entries = append(entries, snapshot.RecoveryEntry{
			ID: nextRecoveryEntryID(entries), ParentID: lastRecoveryEntryID(entries),
			RunID: pr.ID, Role: "user", MessageID: msg.ID, Content: msg.Text,
		})
		injected = append(injected, msg.ID)

		// Collect the latest tool batch state per batch id in first-seen order.
		batches := make([]*priorToolBatch, 0, 4)
		batchIndex := map[string]int{}
		after := int64(0)
		finalText := ""
		finalStatus := ""
		for {
			events, err := d.deps.Store.ListRunEventsAfter(ctx, pr.UserID, pr.ID, after, 500)
			if err != nil {
				return nil, fmt.Errorf("%w: prior run %s events: %v", agentapi.ErrRecoveryUnavailable, pr.ID, err)
			}
			if len(events) == 0 {
				break
			}
			for _, ev := range events {
				after = ev.Seq
				switch ev.Kind {
				case "tool_batch":
					var batch priorToolBatch
					if err := json.Unmarshal([]byte(ev.PayloadJSON), &batch); err != nil || strings.TrimSpace(batch.BatchID) == "" {
						return nil, fmt.Errorf("%w: prior run %s has a corrupt tool batch event", agentapi.ErrRecoveryUnavailable, pr.ID)
					}
					if idx, ok := batchIndex[batch.BatchID]; ok {
						batches[idx] = &batch
					} else {
						batchIndex[batch.BatchID] = len(batches)
						batches = append(batches, &batch)
					}
				case "terminal":
					var term struct {
						Status    string `json:"status"`
						FinalText string `json:"final_text"`
					}
					if err := json.Unmarshal([]byte(ev.PayloadJSON), &term); err == nil {
						finalStatus = term.Status
						finalText = term.FinalText
					}
				}
			}
			if len(events) < 500 {
				break
			}
		}
		for _, batch := range batches {
			if len(batch.Calls) == 0 {
				return nil, fmt.Errorf("%w: prior run %s has a tool batch without calls", agentapi.ErrRecoveryUnavailable, pr.ID)
			}
			assistant := snapshot.RecoveryEntry{
				ID: nextRecoveryEntryID(entries), ParentID: lastRecoveryEntryID(entries),
				RunID: pr.ID, Role: "assistant",
			}
			for _, call := range batch.Calls {
				assistant.ToolCalls = append(assistant.ToolCalls, snapshot.RecoveryToolCall{
					CallID: call.CallID, Name: call.Name, Args: call.Args,
				})
			}
			entries = append(entries, assistant)
			for _, call := range batch.Calls {
				if !call.Done || call.Result == nil {
					continue
				}
				isError := call.Result.Status != "completed" || call.Result.Error != nil
				entries = append(entries, snapshot.RecoveryEntry{
					ID: nextRecoveryEntryID(entries), ParentID: lastRecoveryEntryID(entries),
					RunID: pr.ID, Role: "tool", ToolCallID: call.CallID, Name: call.Name,
					IsError: isError, Content: toolResultText(call.Result),
				})
			}
		}
		if finalStatus == "succeeded" && strings.TrimSpace(finalText) != "" {
			entries = append(entries, snapshot.RecoveryEntry{
				ID: nextRecoveryEntryID(entries), ParentID: lastRecoveryEntryID(entries),
				RunID: pr.ID, Role: "assistant", Content: finalText,
			})
		}

		cp, ok, err := d.deps.Store.GetRunCheckpoint(ctx, pr.UserID, pr.ID)
		if err != nil {
			return nil, fmt.Errorf("%w: prior run %s checkpoint: %v", agentapi.ErrRecoveryUnavailable, pr.ID, err)
		}
		if ok {
			through := strings.TrimSpace(cp.ThroughEntry)
			if strings.HasPrefix(through, "index:") {
				var idx int
				if _, err := fmt.Sscanf(through, "index:%d", &idx); err == nil && idx >= 0 && idx < len(entries) {
					through = entries[idx].ID
				} else {
					through = ""
				}
			}
			if through != "" && recoveryEntryExists(entries, through) && cp.ConfirmedSeq <= confirmed {
				checkpoint = &snapshot.RecoveryCheckpoint{
					ID: cp.CheckpointID, Summary: cp.Summary,
					ThroughEntryID: through, ConfirmedSeq: cp.ConfirmedSeq,
				}
			}
		}
	}
	return &snapshot.RecoveryInput{
		Entries: entries, InjectedMessageIDs: injected, Checkpoint: checkpoint, ConfirmedSeq: confirmed,
	}, nil
}

func toolResultText(r *ToolResult) string {
	if r == nil {
		return ""
	}
	parts := make([]string, 0, len(r.Content))
	for _, c := range r.Content {
		if c.Kind == "text" && c.Text != "" {
			parts = append(parts, c.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func nextRecoveryEntryID(entries []snapshot.RecoveryEntry) string {
	return fmt.Sprintf("e_%d", len(entries)+1)
}

func lastRecoveryEntryID(entries []snapshot.RecoveryEntry) *string {
	if len(entries) == 0 {
		return nil
	}
	id := entries[len(entries)-1].ID
	return &id
}

func recoveryEntryExists(entries []snapshot.RecoveryEntry, id string) bool {
	for _, e := range entries {
		if e.ID == id {
			return true
		}
	}
	return false
}