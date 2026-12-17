package store

import (
	"context"
	"fmt"
	"strings"
)

// ListSessionRunsForRecovery lists at most limit of the owner's runs of one
// session, newest first, for rebuilding a recovery ledger. Unlike
// ListSessionRuns it does not clamp the limit: the recovery builder asks for
// one row beyond its cap so that reaching the cap is detectable and a longer
// history fails closed instead of being silently truncated. Callers must treat
// len(result) == limit as "possibly more rows exist".
func (s *S) ListSessionRunsForRecovery(ctx context.Context, userID, sessionID string, limit int) ([]Run, error) {
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(sessionID) == "" || limit <= 0 {
		return nil, fmt.Errorf("%w: owner, session and a positive limit are required", ErrInvalid)
	}
	rows, err := s.db.Query(ctx, s.sql(`SELECT `+runColumns+` FROM agent_runs
 WHERE user_id=? AND session_id=? ORDER BY created_at DESC, id DESC LIMIT ?`), userID, sessionID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Run, 0, limit)
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ListRunReceipts returns every receipt-journal row of one owner's run, in
// creation order. It includes intent rows (unknown outcome) so recovery can
// distinguish "never dispatched", "unknown outcome" and "completed with a
// durable result". Another owner's run always yields an empty list.
func (s *S) ListRunReceipts(ctx context.Context, userID, runID string) ([]Receipt, error) {
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(runID) == "" {
		return nil, fmt.Errorf("%w: owner and run are required", ErrInvalid)
	}
	rows, err := s.db.Query(ctx, s.sql(`SELECT `+receiptColumns+` FROM agent_receipts
 WHERE owner_user_id=? AND run_id=? ORDER BY created_at ASC, operation_key ASC`), userID, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Receipt, 0, 8)
	for rows.Next() {
		r, err := scanReceipt(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
