package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"bashart/backend/foundation/tx"
)

const (
	// cleanupPageSize bounds one candidate read; cleanupMaxScan bounds how many
	// soft-deleted sessions one pass may inspect so a long tail of retained
	// rows cannot turn maintenance into an unbounded scan.
	cleanupPageSize = 50
	cleanupMaxScan  = 2000
)

type deletedSessionTarget struct {
	id        string
	userID    string
	updatedAt string
}

// CleanupDeletedSessions purges dependent rows of soft-deleted sessions. It is
// an idempotent maintenance pass: it does not need the owner to authorize again
// (a disabled account's deleted conversation still gets cleaned), and a session
// with unresolved evidence is left with its delete marker so a later pass can
// retry it. Evidence that keeps the marker includes a live run, an unresolved
// receipt intent, a pending approval, a bound control Task whose release has not
// converged, and any non-terminal Task (control lease or model-step) still
// bound to one of the session's runs. The Task fact comes from the injected
// RunOccupancy gate; no other domain table is read or deleted here. Terminal
// Task rows and billing orders (including provider_succeeded /
// result-persistence-failed evidence) stay owned by capability/task and Billing,
// so purging an agent session never removes the evidence their reconciliation
// needs.
//
// The candidate scan is recomputable keyset order over (updated_at, id), so a
// stopped process resumes from the durable delete markers on the next pass.
// Retained and failed rows never consume the cleaned budget, so one blocked
// session cannot starve the rest of the table.
func (s *S) CleanupDeletedSessions(ctx context.Context, limit int) (int, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	cleaned := 0
	var firstErr error
	scanned := 0
	cursorUpdated, cursorID := "", ""
	for cleaned < limit && scanned < cleanupMaxScan {
		page, err := s.listDeletedTargets(ctx, cursorUpdated, cursorID, cleanupPageSize)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			break
		}
		if len(page) == 0 {
			break
		}
		for _, t := range page {
			if cleaned >= limit || scanned >= cleanupMaxScan {
				break
			}
			scanned++
			cursorUpdated, cursorID = t.updatedAt, t.id
			done, err := s.cleanupDeletedTarget(ctx, t.userID, t.id)
			if err != nil {
				// The row keeps its deleted_at marker and durable evidence; a
				// later pass retries it. Continue so one failing target does not
				// block other owners' sessions.
				if firstErr == nil {
					firstErr = fmt.Errorf("agent/store: cleanup session %s: %w", t.id, err)
				}
				continue
			}
			if done {
				cleaned++
			}
		}
	}
	return cleaned, firstErr
}

func (s *S) listDeletedTargets(ctx context.Context, cursorUpdated, cursorID string, limit int) ([]deletedSessionTarget, error) {
	rows, err := s.db.Query(ctx, s.sql(`SELECT id, user_id, updated_at FROM agent_sessions
 WHERE deleted_at IS NOT NULL AND (updated_at > ? OR (updated_at = ? AND id > ?))
 ORDER BY updated_at ASC, id ASC LIMIT ?`), cursorUpdated, cursorUpdated, cursorID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]deletedSessionTarget, 0, limit)
	for rows.Next() {
		var t deletedSessionTarget
		if err := rows.Scan(&t.id, &t.userID, &t.updatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// CleanupSession attempts the same purge for one already soft-deleted session
// of the owner. It returns false when the session still has unresolved evidence,
// keeping the delete marker for a later pass.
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
	// Phase 1: read the agent-side evidence and ask the Task-domain occupancy
	// gate outside any write transaction. The gate uses a different store/pool
	// in production and must never wait on this transaction's connection.
	runIDs, blocked, err := s.cleanupBlockedRuns(ctx, s.db, userID, sessionID)
	if err != nil || blocked {
		return false, err
	}
	for _, runID := range runIDs {
		busy, err := s.occupancy.InFlightForRun(ctx, userID, runID)
		if err != nil {
			// Unknown occupancy is not clear: keep the marker and retry later.
			return false, fmt.Errorf("agent/store: run %s task occupancy is unknown: %w", runID, err)
		}
		if busy {
			return false, nil
		}
	}
	// Phase 2: re-check the agent-side evidence and purge atomically. A
	// terminal run cannot create new Tasks, so the occupancy answer stays valid
	// for the short window between the two phases.
	done := false
	err = s.db.Atomic(ctx, func(txn tx.Tx) error {
		done = false
		txRunIDs, txBlocked, err := s.cleanupBlockedRuns(ctx, txn, userID, sessionID)
		if err != nil {
			return err
		}
		if txBlocked {
			return nil
		}
		// Claim the purge by removing the session's delete-marked row first.
		// Only the transaction that actually removes it reports done, so two
		// concurrent passes cannot both count the same session as cleaned and
		// a session whose marker disappeared is never purged as a live one.
		// All later steps stay in this transaction and roll back together.
		n, err := txn.Exec(ctx, s.sql(`DELETE FROM agent_sessions WHERE user_id=? AND id=? AND deleted_at IS NOT NULL`),
			userID, sessionID)
		if err != nil {
			return err
		}
		if n == 0 {
			return nil
		}
		for _, runID := range txRunIDs {
			if err := s.purgeRunTx(ctx, txn, userID, runID); err != nil {
				return err
			}
		}
		for _, stmt := range []string{
			`DELETE FROM agent_messages WHERE user_id=? AND session_id=?`,
			`DELETE FROM agent_session_queues WHERE user_id=? AND session_id=?`,
			`DELETE FROM agent_send_requests WHERE user_id=? AND session_id=?`,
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

// cleanupBlockedRuns returns every run of the session when none of them blocks
// cleanup. blocked=true means durable evidence is still unresolved: a live run,
// an unresolved receipt, a pending approval, or a bound control Task whose
// release has not converged.
func (s *S) cleanupBlockedRuns(ctx context.Context, q queryer, userID, sessionID string) ([]string, bool, error) {
	rows, err := q.Query(ctx, s.sql(`SELECT id, status FROM agent_runs WHERE session_id=? AND user_id=?`), sessionID, userID)
	if err != nil {
		return nil, false, err
	}
	runIDs := make([]string, 0)
	for rows.Next() {
		var id, status string
		if err := rows.Scan(&id, &status); err != nil {
			rows.Close()
			return nil, false, err
		}
		if status != "succeeded" && status != "failed" && status != "canceled" {
			// Still executing: keep the marker for a later pass.
			rows.Close()
			return nil, true, nil
		}
		runIDs = append(runIDs, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, false, err
	}
	rows.Close()
	for _, runID := range runIDs {
		unresolved, err := s.receiptUnresolvedExists(ctx, q, userID, runID)
		if err != nil {
			return nil, false, err
		}
		if unresolved {
			// Unresolved side effect: never drop the receipt journal.
			return nil, true, nil
		}
		unresolved, err = s.approvalUnresolvedExists(ctx, q, userID, runID)
		if err != nil {
			return nil, false, err
		}
		if unresolved {
			// A pending decision is durable evidence the owner may still need.
			return nil, true, nil
		}
		unreleased, err := s.controlTaskUnreleased(ctx, q, userID, runID)
		if err != nil {
			return nil, false, err
		}
		if unreleased {
			// A bound control Task that has not converged its release would
			// become an orphan without its Run association. Keep both rows.
			return nil, true, nil
		}
	}
	return runIDs, false, nil
}

// receiptUnresolvedExists reports whether a run still has a receipt that is not
// explicitly terminal (any non-succeeded/failed state, including the durable
// intent written before a side effect). Unknown status values fail closed.
func (s *S) receiptUnresolvedExists(ctx context.Context, q queryer, userID, runID string) (bool, error) {
	rows, err := q.Query(ctx, s.sql(`SELECT 1 FROM agent_receipts
 WHERE owner_user_id=? AND run_id=? AND status NOT IN ('succeeded','failed') LIMIT 1`), userID, runID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	return rows.Next(), rows.Err()
}

// approvalUnresolvedExists reports whether a run still has an approval that is
// neither approved, denied nor expired (pending, or any unknown status).
func (s *S) approvalUnresolvedExists(ctx context.Context, q queryer, userID, runID string) (bool, error) {
	rows, err := q.Query(ctx, s.sql(`SELECT 1 FROM agent_approvals
 WHERE owner_user_id=? AND run_id=? AND status NOT IN ('approved','denied','expired') LIMIT 1`), userID, runID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	return rows.Next(), rows.Err()
}

// controlTaskUnreleased reports whether the run has a bound control Task whose
// latest durable release trace is not a matching "released" outcome. A missing
// trace, a pending trace and a bounded "abandoned" trace are all unresolved:
// the Task may still be held and its release needs the Run association.
func (s *S) controlTaskUnreleased(ctx context.Context, q queryer, userID, runID string) (bool, error) {
	taskID, ok, err := s.getRunControlTaskQuery(ctx, q, userID, runID)
	if err != nil {
		return false, err
	}
	if !ok || strings.TrimSpace(taskID) == "" {
		return false, nil
	}
	release, has, err := s.getControlLeaseReleaseQuery(ctx, q, userID, runID)
	if err != nil {
		return false, err
	}
	if !has {
		return true, nil
	}
	return release.payload.TaskID != taskID || release.payload.State != "released", nil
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
