package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"bashart/backend/foundation/tx"
)

const toolBatchEventKind = "tool_batch"

// GetToolBatch returns the latest persisted state of one tool batch. Batch
// state is append-only in the authoritative run event log (no new migration);
// only the owner's run is visible.
func (s *S) GetToolBatch(ctx context.Context, userID, runID, batchID string) (json.RawMessage, bool, error) {
	if strings.TrimSpace(batchID) == "" {
		return nil, false, fmt.Errorf("%w: batch id is required", ErrInvalid)
	}
	if _, err := s.GetRun(ctx, userID, runID); err != nil {
		return nil, false, err
	}
	rows, err := s.db.Query(ctx, s.sql(`SELECT payload_json FROM agent_run_events
 WHERE run_id=? AND kind='tool_batch' ORDER BY seq`), runID)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	var latest json.RawMessage
	found := false
	for rows.Next() {
		var payload string
		if err := rows.Scan(&payload); err != nil {
			return nil, false, err
		}
		var probe struct {
			BatchID string `json:"batch_id"`
		}
		if json.Unmarshal([]byte(payload), &probe) == nil && probe.BatchID == batchID {
			latest = json.RawMessage(payload)
			found = true
		}
	}
	return latest, found, rows.Err()
}

// SaveToolBatch appends one new state snapshot for a batch. Concurrent writers
// use the run latest_seq CAS; the loser gets ErrConflict and must re-read.
func (s *S) SaveToolBatch(ctx context.Context, userID, runID, batchID string, payload json.RawMessage) error {
	if strings.TrimSpace(batchID) == "" || len(payload) == 0 || !json.Valid(payload) {
		return fmt.Errorf("%w: batch id and valid payload are required", ErrInvalid)
	}
	var probe struct {
		BatchID string `json:"batch_id"`
	}
	if err := json.Unmarshal(payload, &probe); err != nil || probe.BatchID != batchID {
		return fmt.Errorf("%w: payload batch_id does not match", ErrInvalid)
	}
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		r, err := s.getRunQuery(ctx, txn, userID, runID)
		if err != nil {
			return err
		}
		if r.Status == "succeeded" || r.Status == "failed" || r.Status == "canceled" {
			return fmt.Errorf("%w: terminal run accepts no tool batch", ErrConflict)
		}
		now := s.nowUTC()
		seq := r.LatestSeq + 1
		if _, err := txn.Exec(ctx, s.sql(`INSERT INTO agent_run_events (run_id, seq, kind, payload_json, created_at)
 VALUES (?,?,?,?,?)`), runID, seq, toolBatchEventKind, string(payload), stamp(now)); err != nil {
			return fmt.Errorf("%w: insert tool batch state: %v", ErrConflict, err)
		}
		n, err := txn.Exec(ctx, s.sql(`UPDATE agent_runs SET latest_seq=?, event_count=event_count+1, updated_at=?
 WHERE id=? AND user_id=? AND latest_seq=?`), seq, stamp(now), runID, userID, r.LatestSeq)
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrConflict
		}
		return nil
	})
}
