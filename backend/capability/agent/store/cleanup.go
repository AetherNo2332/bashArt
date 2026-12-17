package store

import (
	"context"
	"database/sql"

	"bashart/backend/foundation/tx"
)

// CleanupDeletedSessions purges dependent rows of soft-deleted sessions. It is
// an idempotent maintenance pass: it does not need the owner to authorize
// again (a disabled account's deleted conversation still gets cleaned), and a
// session with a live run or an unresolved receipt intent is left with its
// delete marker so a later pass can retry. It never resurrects a terminal run
// or drops a pending settlement record.
func (s *S) CleanupDeletedSessions(ctx context.Context, limit int) (int, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	rows, err := s.db.Query(ctx, s.sql(`SELECT id, user_id FROM agent_sessions
 WHERE deleted_at IS NOT NULL ORDER BY updated_at ASC LIMIT ?`), limit)
	if err != nil {
		return 0, err
	}
	type target struct {
		id     string
		userID string
	}
	targets := make([]target, 0)
	for rows.Next() {
		var t target
		if err := rows.Scan(&t.id, &t.userID); err != nil {
			rows.Close()
			return 0, err
		}
		targets = append(targets, t)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	cleaned := 0
	for _, t := range targets {
		done, err := s.cleanupDeletedTarget(ctx, t.userID, t.id)
		if err != nil {
			return cleaned, err
		}
		if done {
			cleaned++
		}
	}
	return cleaned, nil
}

// CleanupSession attempts the same purge for one already soft-deleted session
// of the owner. It returns false when the session still has a live run or an
// unresolved receipt intent, keeping the delete marker for a later pass.
func (s *S) CleanupSession(ctx context.Context, userID, sessionID string) (bool, error) {
	rows, err := s.db.Query(ctx, s.sql(`SELECT deleted_at FROM agent_sessions WHERE id=? AND user_id=?`), sessionID, userID)
	if err != nil {
		return false, err
	}
	if !rows.Next() {
		rows.Close()
		if err := rows.Err(); err != nil {
			return false, err
		}
		return true, nil
	}
	var deleted sql.NullString
	if err := rows.Scan(&deleted); err != nil {
		rows.Close()
		return false, err
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return false, err
	}
	if !deleted.Valid {
		return false, nil
	}
	return s.cleanupDeletedTarget(ctx, userID, sessionID)
}

func (s *S) cleanupDeletedTarget(ctx context.Context, userID, sessionID string) (bool, error) {
	done := false
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		done = false
		rows, err := txn.Query(ctx, s.sql(`SELECT id, status FROM agent_runs WHERE session_id=? AND user_id=?`), sessionID, userID)
		if err != nil {
			return err
		}
		runIDs := make([]string, 0)
		for rows.Next() {
			var id, status string
			if err := rows.Scan(&id, &status); err != nil {
				rows.Close()
				return err
			}
			if status != "succeeded" && status != "failed" && status != "canceled" {
				// Still executing: keep the marker for a later pass.
				rows.Close()
				return nil
			}
			runIDs = append(runIDs, id)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		for _, runID := range runIDs {
			pending, err := s.receiptIntentExistsTx(ctx, txn, userID, runID)
			if err != nil {
				return err
			}
			if pending {
				// Unresolved side effect: never drop the receipt journal.
				return nil
			}
		}
		for _, runID := range runIDs {
			if err := s.purgeRunTx(ctx, txn, userID, runID); err != nil {
				return err
			}
		}
		for _, stmt := range []string{
			`DELETE FROM agent_messages WHERE user_id=? AND session_id=?`,
			`DELETE FROM agent_session_queues WHERE user_id=? AND session_id=?`,
			`DELETE FROM agent_send_requests WHERE user_id=? AND session_id=?`,
			`DELETE FROM agent_sessions WHERE user_id=? AND id=?`,
		} {
			if _, err := txn.Exec(ctx, s.sql(stmt), userID, sessionID); err != nil {
				return err
			}
		}
		done = true
		return nil
	})
	return done, err
}

func (s *S) receiptIntentExistsTx(ctx context.Context, txn tx.Tx, userID, runID string) (bool, error) {
	rows, err := txn.Query(ctx, s.sql(`SELECT 1 FROM agent_receipts
 WHERE owner_user_id=? AND run_id=? AND status='intent' LIMIT 1`), userID, runID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	return rows.Next(), rows.Err()
}

func (s *S) purgeRunTx(ctx context.Context, txn tx.Tx, userID, runID string) error {
	steps := []struct {
		stmt string
		args []any
	}{
		{`DELETE FROM agent_approval_decisions
 WHERE approval_id IN (SELECT id FROM agent_approvals WHERE owner_user_id=? AND run_id=?)`, []any{userID, runID}},
		{`DELETE FROM agent_approvals WHERE owner_user_id=? AND run_id=?`, []any{userID, runID}},
		{`DELETE FROM agent_receipts WHERE owner_user_id=? AND run_id=?`, []any{userID, runID}},
		{`DELETE FROM agent_run_events WHERE run_id=? AND run_id IN (SELECT id FROM agent_runs WHERE user_id=?)`, []any{runID, userID}},
		{`DELETE FROM agent_run_snapshots WHERE run_id=? AND run_id IN (SELECT id FROM agent_runs WHERE user_id=?)`, []any{runID, userID}},
		{`DELETE FROM agent_run_checkpoints WHERE run_id=? AND run_id IN (SELECT id FROM agent_runs WHERE user_id=?)`, []any{runID, userID}},
		{`DELETE FROM agent_runs WHERE user_id=? AND id=?`, []any{userID, runID}},
	}
	for _, step := range steps {
		if _, err := txn.Exec(ctx, s.sql(step.stmt), step.args...); err != nil {
			return err
		}
	}
	return nil
}