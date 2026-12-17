package store

import (
	"context"
	"fmt"
	"time"
)

// RunEvent is one persisted authoritative run-stream event. Seq is allocated
// by the agent store only; CreatedAt is the stored timestamp.
type RunEvent struct {
	Seq         int64
	RunID       string
	Kind        string
	PayloadJSON string
	CreatedAt   time.Time
}

// ListRunEventsAfter returns the owner's run events whose seq is strictly
// greater than afterSeq, in ascending seq order. Another account always sees
// ErrNotFound. Limit bounds one page (default 100, max 500).
func (s *S) ListRunEventsAfter(ctx context.Context, userID, runID string, afterSeq int64, limit int) ([]RunEvent, error) {
	if afterSeq < 0 {
		return nil, fmt.Errorf("%w: after seq must not be negative", ErrInvalid)
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	if _, err := s.getRunQuery(ctx, s.db, userID, runID); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, s.sql(`SELECT seq, kind, payload_json, created_at FROM agent_run_events
 WHERE run_id=? AND seq>? ORDER BY seq ASC LIMIT ?`), runID, afterSeq, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]RunEvent, 0)
	for rows.Next() {
		var ev RunEvent
		var created string
		if err := rows.Scan(&ev.Seq, &ev.Kind, &ev.PayloadJSON, &created); err != nil {
			return nil, err
		}
		ev.RunID = runID
		at, err := parseStamp(created)
		if err != nil {
			return nil, err
		}
		ev.CreatedAt = at
		out = append(out, ev)
	}
	return out, rows.Err()
}