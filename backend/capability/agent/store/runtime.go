package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"bashart/backend/foundation/tx"
)

// TerminalUsage is the measured token usage reported by the worker's terminal
// frame. It is persisted in the terminal event payload (the run table has no
// usage columns) and never contains money.
type TerminalUsage struct {
	InputTokens      int64 `json:"input_tokens"`
	OutputTokens     int64 `json:"output_tokens"`
	CachedTokens     int64 `json:"cached_tokens,omitempty"`
	CacheWriteTokens int64 `json:"cache_write_tokens,omitempty"`
}

// TerminalInput is the single worker-reported terminal fact.
type TerminalInput struct {
	Status         string
	FinalText      string
	ErrorCode      string
	ErrorMessage   string
	ErrorRetryable bool
	Usage          *TerminalUsage
}

// FinishRunTerminal writes one terminal state together with its classified
// error, optional final text and measured usage. The run status CAS and the
// queue/message closure happen in one transaction with a terminal event append.
// Repeating the same terminal status is an idempotent duplicate; a different
// terminal status conflicts and leaves the first terminal untouched.
func (s *S) FinishRunTerminal(ctx context.Context, userID, runID string, in TerminalInput) (bool, error) {
	if in.Status != "succeeded" && in.Status != "failed" && in.Status != "canceled" {
		return false, fmt.Errorf("%w: invalid terminal status %q", ErrInvalid, in.Status)
	}
	duplicate := false
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		r, err := s.getRunQuery(ctx, txn, userID, runID)
		if err != nil {
			return err
		}
		if r.Status == "succeeded" || r.Status == "failed" || r.Status == "canceled" {
			if r.Status != in.Status {
				return fmt.Errorf("%w: run is already terminal as %s", ErrConflict, r.Status)
			}
			duplicate = true
			return nil
		}
		payload := map[string]any{"status": in.Status}
		if strings.TrimSpace(in.FinalText) != "" {
			payload["final_text"] = in.FinalText
		}
		if strings.TrimSpace(in.ErrorCode) != "" || strings.TrimSpace(in.ErrorMessage) != "" {
			e := map[string]any{"code": in.ErrorCode, "message": in.ErrorMessage}
			if in.ErrorRetryable {
				e["retryable"] = true
			}
			payload["error"] = e
		}
		if in.Usage != nil {
			payload["usage"] = in.Usage
		}
		body, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("%w: encode terminal event: %v", ErrInvalid, err)
		}
		now := s.nowUTC()
		nowStr := stamp(now)
		seq := r.LatestSeq + 1
		if _, err := txn.Exec(ctx, s.sql(`INSERT INTO agent_run_events (run_id, seq, kind, payload_json, created_at)
 VALUES (?,?,?,?,?)`), runID, seq, "terminal", string(body), nowStr); err != nil {
			return fmt.Errorf("%w: insert terminal event: %v", ErrConflict, err)
		}
		n, err := txn.Exec(ctx, s.sql(`UPDATE agent_runs SET status=?, error_code=?, error_message=?,
 error_retryable=?, latest_seq=?, event_count=event_count+1, completed_at=?, updated_at=?
 WHERE id=? AND user_id=? AND status=? AND latest_seq=?`),
			in.Status, in.ErrorCode, in.ErrorMessage, truth(in.ErrorRetryable), seq, nowStr, nowStr,
			runID, userID, r.Status, r.LatestSeq)
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrConflict
		}
		if _, err := txn.Exec(ctx, s.sql(`UPDATE agent_session_queues SET active_run_id='', updated_at=?
 WHERE session_id=? AND user_id=? AND active_run_id=?`), nowStr, r.SessionID, userID, runID); err != nil {
			return err
		}
		if r.MessageID != "" {
			if _, err := txn.Exec(ctx, s.sql(`UPDATE agent_messages SET status='completed', completed_at=?, updated_at=?
 WHERE id=? AND user_id=? AND session_id=? AND status='claimed'`), nowStr, nowStr, r.MessageID, userID, r.SessionID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	return duplicate, nil
}

// WorkerEvent is one validated worker event from the events.request frame.
type WorkerEvent struct {
	EventID string `json:"event_id"`
	Kind    string `json:"kind"`
	Text    string `json:"text,omitempty"`
	CallID  string `json:"call_id,omitempty"`
	Name    string `json:"name,omitempty"`
	Status  string `json:"status,omitempty"`
}

// AppendWorkerEvents appends the not-yet-seen worker events in their request
// order. event_id is the idempotency key: an already-seen id with identical
// content is confirmed again (counted in accepted) without a new row, while
// reusing an id with different content is ErrDuplicateEvent. This matches the
// worker outbox: accepted is the prefix length of the batch now durably
// confirmed. Accepted events advance the server-confirmed sequence
// monotonically; a terminal run accepts no event.
func (s *S) AppendWorkerEvents(ctx context.Context, userID, runID string, events []WorkerEvent) (int, int64, error) {
	for _, ev := range events {
		if strings.TrimSpace(ev.EventID) == "" || strings.TrimSpace(ev.Kind) == "" {
			return 0, 0, fmt.Errorf("%w: worker event id and kind are required", ErrInvalid)
		}
	}
	accepted := 0
	latest := int64(0)
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		r, err := s.getRunQuery(ctx, txn, userID, runID)
		if err != nil {
			return err
		}
		if r.Status == "succeeded" || r.Status == "failed" || r.Status == "canceled" {
			return fmt.Errorf("%w: terminal run accepts no event", ErrConflict)
		}
		rows, err := txn.Query(ctx, s.sql(`SELECT payload_json FROM agent_run_events WHERE run_id=? ORDER BY seq`), runID)
		if err != nil {
			return err
		}
		seen := map[string]string{}
		for rows.Next() {
			var payload string
			if err := rows.Scan(&payload); err != nil {
				rows.Close()
				return err
			}
			var probe struct {
				EventID string `json:"event_id"`
			}
			if json.Unmarshal([]byte(payload), &probe) == nil && strings.TrimSpace(probe.EventID) != "" {
				seen[probe.EventID] = payload
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		seq := r.LatestSeq
		now := s.nowUTC()
		nowStr := stamp(now)
		inserted := 0
		for _, ev := range events {
			body, err := json.Marshal(ev)
			if err != nil {
				return fmt.Errorf("%w: encode worker event: %v", ErrInvalid, err)
			}
			if existing, ok := seen[ev.EventID]; ok {
				if existing != string(body) {
					return fmt.Errorf("%w: event %s", ErrDuplicateEvent, ev.EventID)
				}
				accepted++
				continue
			}
			seq++
			if _, err := txn.Exec(ctx, s.sql(`INSERT INTO agent_run_events (run_id, seq, kind, payload_json, created_at)
 VALUES (?,?,?,?,?)`), runID, seq, ev.Kind, string(body), nowStr); err != nil {
				return fmt.Errorf("%w: insert worker event: %v", ErrConflict, err)
			}
			seen[ev.EventID] = string(body)
			accepted++
			inserted++
		}
		if inserted > 0 {
			n, err := txn.Exec(ctx, s.sql(`UPDATE agent_runs SET latest_seq=?,
 confirmed_seq=CASE WHEN confirmed_seq < ? THEN ? ELSE confirmed_seq END,
 event_count=event_count+?, updated_at=?
 WHERE id=? AND user_id=? AND latest_seq=?`),
				seq, seq, seq, inserted, nowStr, runID, userID, r.LatestSeq)
			if err != nil {
				return err
			}
			if n != 1 {
				return ErrConflict
			}
		}
		latest = seq
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	return accepted, latest, nil
}

// CheckpointInput is the compaction checkpoint as carried by compaction.request.
// The existing agent_run_checkpoints table stores the id, summary, an opaque
// through-entry token and the server-confirmed sequence; the full token counts
// are also appended to the run event log so nothing from the request is lost.
type CheckpointInput struct {
	CompactionID         string
	Summary              string
	ReplacesThroughIndex int64
	TokensBefore         int64
	TokensAfter          int64
}

// SaveRunCheckpoint persists at most one current checkpoint per run. Replaying
// the same compaction id with the same content is accepted idempotently; the
// same id with different content, or a same-or-older-confirmed replacement, is
// stale and leaves the old row untouched. Every failure rolls back the row and
// its event together, so a failed compaction never destroys the old checkpoint.
func (s *S) SaveRunCheckpoint(ctx context.Context, userID, runID string, in CheckpointInput) (string, string, error) {
	if strings.TrimSpace(in.CompactionID) == "" || strings.TrimSpace(in.Summary) == "" ||
		in.ReplacesThroughIndex < 0 || in.TokensBefore < 0 || in.TokensAfter < 0 {
		return "", "", fmt.Errorf("%w: compaction checkpoint fields are invalid", ErrInvalid)
	}
	through := fmt.Sprintf("index:%d", in.ReplacesThroughIndex)
	status, checkpointID := "", ""
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		r, err := s.getRunQuery(ctx, txn, userID, runID)
		if err != nil {
			return err
		}
		if r.Status == "succeeded" || r.Status == "failed" || r.Status == "canceled" {
			return fmt.Errorf("%w: terminal run accepts no checkpoint", ErrConflict)
		}
		rows, err := txn.Query(ctx, s.sql(`SELECT checkpoint_id, summary, through_entry_id, confirmed_seq
 FROM agent_run_checkpoints WHERE run_id=?`), runID)
		if err != nil {
			return err
		}
		exists := false
		var oldID, oldSummary, oldThrough string
		var oldConfirmed int64
		if rows.Next() {
			exists = true
			if err := rows.Scan(&oldID, &oldSummary, &oldThrough, &oldConfirmed); err != nil {
				rows.Close()
				return err
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		if exists {
			if oldID == in.CompactionID {
				if oldSummary != in.Summary || oldThrough != through {
					status = "stale"
					return nil
				}
				status, checkpointID = "accepted", oldID
				return nil
			}
			if oldConfirmed >= r.ConfirmedSeq {
				status = "stale"
				return nil
			}
		}
		now := s.nowUTC()
		nowStr := stamp(now)
		if exists {
			n, err := txn.Exec(ctx, s.sql(`UPDATE agent_run_checkpoints SET checkpoint_id=?, summary=?,
 through_entry_id=?, confirmed_seq=?, updated_at=? WHERE run_id=? AND checkpoint_id=?`),
				in.CompactionID, in.Summary, through, r.ConfirmedSeq, nowStr, runID, oldID)
			if err != nil {
				return err
			}
			if n != 1 {
				return ErrConflict
			}
		} else {
			if _, err := txn.Exec(ctx, s.sql(`INSERT INTO agent_run_checkpoints
 (run_id, checkpoint_id, summary, through_entry_id, confirmed_seq, created_at, updated_at)
 VALUES (?,?,?,?,?,?,?)`), runID, in.CompactionID, in.Summary, through, r.ConfirmedSeq, nowStr, nowStr); err != nil {
				return fmt.Errorf("%w: insert run checkpoint: %v", ErrConflict, err)
			}
		}
		payload, err := json.Marshal(map[string]any{
			"checkpoint_id": in.CompactionID, "summary": in.Summary,
			"replaces_through_index": in.ReplacesThroughIndex,
			"tokens_before":          in.TokensBefore, "tokens_after": in.TokensAfter,
			"confirmed_seq": r.ConfirmedSeq,
		})
		if err != nil {
			return err
		}
		seq := r.LatestSeq + 1
		if _, err := txn.Exec(ctx, s.sql(`INSERT INTO agent_run_events (run_id, seq, kind, payload_json, created_at)
 VALUES (?,?,?,?,?)`), runID, seq, "checkpoint", string(payload), nowStr); err != nil {
			return fmt.Errorf("%w: insert checkpoint event: %v", ErrConflict, err)
		}
		n, err := txn.Exec(ctx, s.sql(`UPDATE agent_runs SET latest_seq=?, event_count=event_count+1, updated_at=?
 WHERE id=? AND user_id=? AND latest_seq=?`), seq, nowStr, runID, userID, r.LatestSeq)
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrConflict
		}
		status, checkpointID = "accepted", in.CompactionID
		return nil
	})
	if err != nil {
		return "", "", err
	}
	return status, checkpointID, nil
}

// RunCheckpoint is the durable current checkpoint projection of one run.
type RunCheckpoint struct {
	CheckpointID string
	Summary      string
	ThroughEntry string
	ConfirmedSeq int64
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// GetRunCheckpoint reads the owner's current checkpoint (none is not an error).
func (s *S) GetRunCheckpoint(ctx context.Context, userID, runID string) (RunCheckpoint, bool, error) {
	if _, err := s.GetRun(ctx, userID, runID); err != nil {
		return RunCheckpoint{}, false, err
	}
	rows, err := s.db.Query(ctx, s.sql(`SELECT checkpoint_id, summary, through_entry_id, confirmed_seq,
 created_at, updated_at FROM agent_run_checkpoints WHERE run_id=?`), runID)
	if err != nil {
		return RunCheckpoint{}, false, err
	}
	defer rows.Close()
	if !rows.Next() {
		return RunCheckpoint{}, false, rows.Err()
	}
	var out RunCheckpoint
	var created, updated string
	if err := rows.Scan(&out.CheckpointID, &out.Summary, &out.ThroughEntry, &out.ConfirmedSeq, &created, &updated); err != nil {
		return RunCheckpoint{}, false, err
	}
	if out.CreatedAt, err = parseStamp(created); err != nil {
		return RunCheckpoint{}, false, err
	}
	if out.UpdatedAt, err = parseStamp(updated); err != nil {
		return RunCheckpoint{}, false, err
	}
	return out, true, rows.Err()
}
