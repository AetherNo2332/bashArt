package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"bashart/backend/foundation/tx"
)

// Run is one durable run projection (control plane state lives here; the
// frozen wire snapshot is stored separately by agent_run_snapshots).
type Run struct {
	ID                 string
	SessionID          string
	UserID             string
	ScopeType          string
	ScopeID            string
	MessageID          string
	Status             string
	Model              string
	SkillIDsJSON       string
	BudgetMicrocredits int64
	DefinitionID       string
	DefinitionVersion  int
	LatestSeq          int64
	EventCount         int64
	ConfirmedSeq       int64
	CleanupPending     bool
	ErrorCode          string
	ErrorMessage       string
	ErrorRetryable     bool
	CreatedAt          time.Time
	UpdatedAt          time.Time
	StartedAt          *time.Time
	CompletedAt        *time.Time
}

const runColumns = `id, session_id, user_id, scope_type, scope_id, message_id, status, model,
 skill_ids_json, budget_microcredits, definition_id, definition_version, latest_seq, event_count,
 confirmed_seq, cleanup_pending, error_code, error_message, error_retryable, created_at, updated_at,
 started_at, completed_at`

func scanRun(sc scanner) (Run, error) {
	var r Run
	var skillIDs, created, updated string
	var cleanup, retryable int
	var started, completed sql.NullString
	err := sc.Scan(&r.ID, &r.SessionID, &r.UserID, &r.ScopeType, &r.ScopeID, &r.MessageID, &r.Status,
		&r.Model, &skillIDs, &r.BudgetMicrocredits, &r.DefinitionID, &r.DefinitionVersion,
		&r.LatestSeq, &r.EventCount, &r.ConfirmedSeq, &cleanup, &r.ErrorCode, &r.ErrorMessage,
		&retryable, &created, &updated, &started, &completed)
	if err != nil {
		return Run{}, err
	}
	r.SkillIDsJSON = skillIDs
	r.CleanupPending = cleanup != 0
	r.ErrorRetryable = retryable != 0
	if r.CreatedAt, err = parseStamp(created); err != nil {
		return Run{}, err
	}
	if r.UpdatedAt, err = parseStamp(updated); err != nil {
		return Run{}, err
	}
	if r.StartedAt, err = parseNullableStamp(started); err != nil {
		return Run{}, err
	}
	if r.CompletedAt, err = parseNullableStamp(completed); err != nil {
		return Run{}, err
	}
	return r, nil
}

// CreateRun inserts one queued run owned by a session's user. It creates no
// task lease and no event; scheduling/lease booking is the caller's job.
func (s *S) CreateRun(ctx context.Context, run Run) error {
	if strings.TrimSpace(run.ID) == "" || strings.TrimSpace(run.SessionID) == "" ||
		strings.TrimSpace(run.UserID) == "" || strings.TrimSpace(run.ScopeType) == "" ||
		strings.TrimSpace(run.ScopeID) == "" || strings.TrimSpace(run.DefinitionID) == "" ||
		run.DefinitionVersion < 1 {
		return fmt.Errorf("%w: run id/session/owner/scope/definition are required", ErrInvalid)
	}
	// A new Run is new dispatchable work: a suspended account may not create it.
	if err := s.requireActiveOwner(ctx, run.UserID); err != nil {
		return err
	}
	now := s.nowUTC()
	if run.Status == "" {
		run.Status = "queued"
	}
	if run.CreatedAt.IsZero() {
		run.CreatedAt = now
	}
	if run.UpdatedAt.IsZero() {
		run.UpdatedAt = run.CreatedAt
	}
	skills := run.SkillIDsJSON
	if strings.TrimSpace(skills) == "" {
		skills = "[]"
	}
	_, err := s.db.Exec(ctx, s.sql(`INSERT INTO agent_runs
 (id, session_id, user_id, scope_type, scope_id, message_id, status, model, skill_ids_json,
  budget_microcredits, definition_id, definition_version, latest_seq, event_count, confirmed_seq,
  cleanup_pending, error_code, error_message, error_retryable, created_at, updated_at,
  started_at, completed_at)
 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`),
		run.ID, run.SessionID, run.UserID, run.ScopeType, run.ScopeID, run.MessageID, run.Status,
		run.Model, skills, run.BudgetMicrocredits, run.DefinitionID, run.DefinitionVersion,
		run.LatestSeq, run.EventCount, run.ConfirmedSeq, truth(run.CleanupPending), run.ErrorCode,
		run.ErrorMessage, truth(run.ErrorRetryable), stamp(run.CreatedAt), stamp(run.UpdatedAt),
		isoPtr(run.StartedAt), isoPtr(run.CompletedAt))
	if err != nil {
		return fmt.Errorf("%w: create run: %v", ErrConflict, err)
	}
	return nil
}

func (s *S) getRunQuery(ctx context.Context, q queryer, userID, id string) (Run, error) {
	rows, err := q.Query(ctx, s.sql(`SELECT `+runColumns+` FROM agent_runs WHERE id=? AND user_id=?`), id, userID)
	if err != nil {
		return Run{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return Run{}, err
		}
		return Run{}, ErrNotFound
	}
	r, err := scanRun(rows)
	if err != nil {
		return Run{}, err
	}
	return r, rows.Err()
}

// GetRun reads a run only for its owner (another account = not found).
func (s *S) GetRun(ctx context.Context, userID, id string) (Run, error) {
	return s.getRunQuery(ctx, s.db, userID, id)
}

// ListSessionRuns lists the owner's runs of one session, newest first.
func (s *S) ListSessionRuns(ctx context.Context, userID, sessionID string, limit int) ([]Run, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := s.db.Query(ctx, s.sql(`SELECT `+runColumns+` FROM agent_runs
 WHERE user_id=? AND session_id=? ORDER BY created_at DESC, id DESC LIMIT ?`), userID, sessionID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Run, 0)
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// AppendRunEvent appends the next authoritative event for the owner's run. The
// sequence is assigned under a CAS on latest_seq; concurrent writers cannot
// both take the same seq.
func (s *S) AppendRunEvent(ctx context.Context, userID, runID, kind, payloadJSON string) (int64, error) {
	if strings.TrimSpace(kind) == "" {
		return 0, fmt.Errorf("%w: event kind is required", ErrInvalid)
	}
	if strings.TrimSpace(payloadJSON) == "" {
		payloadJSON = "{}"
	}
	var seq int64
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		r, err := s.getRunQuery(ctx, txn, userID, runID)
		if err != nil {
			return err
		}
		now := stamp(s.nowUTC())
		seq = r.LatestSeq + 1
		if _, err := txn.Exec(ctx, s.sql(`INSERT INTO agent_run_events (run_id, seq, kind, payload_json, created_at)
 VALUES (?,?,?,?,?)`), runID, seq, kind, payloadJSON, now); err != nil {
			return fmt.Errorf("%w: insert run event: %v", ErrConflict, err)
		}
		n, err := txn.Exec(ctx, s.sql(`UPDATE agent_runs SET latest_seq=?, event_count=event_count+1, updated_at=?
 WHERE id=? AND user_id=? AND latest_seq=?`), seq, now, runID, userID, r.LatestSeq)
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrConflict
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return seq, nil
}

// SaveRunSnapshot stores or replaces the frozen run snapshot for the owner's run.
func (s *S) SaveRunSnapshot(ctx context.Context, userID, runID, snapshotJSON string) error {
	if strings.TrimSpace(snapshotJSON) == "" || !json.Valid([]byte(snapshotJSON)) {
		return fmt.Errorf("%w: snapshot must be valid json", ErrInvalid)
	}
	if _, err := s.GetRun(ctx, userID, runID); err != nil {
		return err
	}
	now := stamp(s.nowUTC())
	_, err := s.db.Exec(ctx, s.sql(`INSERT INTO agent_run_snapshots (run_id, snapshot_json, updated_at)
 VALUES (?,?,?)
 ON CONFLICT (run_id) DO UPDATE SET snapshot_json=excluded.snapshot_json, updated_at=excluded.updated_at`), runID, snapshotJSON, now)
	if err != nil {
		return fmt.Errorf("%w: save run snapshot: %v", ErrConflict, err)
	}
	return nil
}

// GetRunSnapshot returns the frozen snapshot only for the owner of the run.
func (s *S) GetRunSnapshot(ctx context.Context, userID, runID string) (string, error) {
	rows, err := s.db.Query(ctx, s.sql(`SELECT s.snapshot_json FROM agent_run_snapshots s
 JOIN agent_runs r ON r.id = s.run_id AND r.user_id = ? WHERE s.run_id = ?`), userID, runID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return "", err
		}
		return "", ErrNotFound
	}
	var body string
	if err := rows.Scan(&body); err != nil {
		return "", err
	}
	return body, rows.Err()
}

// ConfirmRunSeq advances confirmed_seq monotonically for the owner's run. A
// stale/lower confirmation is a no-op and never moves the watermark backwards.
func (s *S) ConfirmRunSeq(ctx context.Context, userID, runID string, seq int64) error {
	if seq < 0 {
		return fmt.Errorf("%w: confirmed seq must not be negative", ErrInvalid)
	}
	n, err := s.db.Exec(ctx, s.sql(`UPDATE agent_runs SET confirmed_seq = CASE WHEN confirmed_seq < ? THEN ? ELSE confirmed_seq END, updated_at = ?
 WHERE id = ? AND user_id = ?`), seq, seq, stamp(s.nowUTC()), runID, userID)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// CancelRun moves a non-terminal run to canceled with a single conditional
// terminal write. An already terminal run is returned unchanged (no second
// terminal state); a writer racing a terminal change gets a conflict.
func (s *S) CancelRun(ctx context.Context, userID, runID, reason string) (string, error) {
	if strings.TrimSpace(reason) == "" {
		reason = "canceled"
	}
	var status string
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		r, err := s.getRunQuery(ctx, txn, userID, runID)
		if err != nil {
			return err
		}
		switch r.Status {
		case "succeeded", "failed", "canceled":
			status = r.Status
			return nil
		}
		now := stamp(s.nowUTC())
		n, err := txn.Exec(ctx, s.sql(`UPDATE agent_runs SET status='canceled', error_code='canceled', error_message=?, updated_at=?, completed_at=?
 WHERE id=? AND user_id=? AND status=?`), reason, now, now, runID, userID, r.Status)
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrConflict
		}
		// A terminal run releases the queue and closes its claimed message in
		// the same transaction, so a recovery scan can never see a finished run
		// as a fresh claimed message.
		if _, err := txn.Exec(ctx, s.sql(`UPDATE agent_session_queues SET active_run_id='', updated_at=?
 WHERE session_id=? AND user_id=? AND active_run_id=?`), now, r.SessionID, userID, runID); err != nil {
			return err
		}
		if r.MessageID != "" {
			if _, err := txn.Exec(ctx, s.sql(`UPDATE agent_messages SET status='completed', completed_at=?, updated_at=?
 WHERE id=? AND user_id=? AND session_id=? AND status='claimed'`), now, now, r.MessageID, userID, r.SessionID); err != nil {
				return err
			}
		}
		status = "canceled"
		return nil
	})
	if err != nil {
		return "", err
	}
	return status, nil
}

// StartRunForMessage atomically binds one claimed queued message to a new
// queued run for the session: message must belong to the session and be
// "claimed", the session has no active run, the run is inserted and the queue
// active_run_id is set in the same transaction. A second bind conflicts.
func (s *S) StartRunForMessage(ctx context.Context, userID, sessionID, messageID string, run Run) (Run, error) {
	return s.startRunForMessage(ctx, userID, sessionID, messageID, run, "")
}

// StartRunForMessageWithSnapshot is the claim-to-run transaction used by the
// real dispatcher: the queued run, its frozen initial snapshot and the queue
// active_run_id binding commit together or not at all. A run can therefore
// never become claimable without the exact snapshot the worker will read.
func (s *S) StartRunForMessageWithSnapshot(ctx context.Context, userID, sessionID, messageID string, run Run, snapshotJSON string) (Run, error) {
	if strings.TrimSpace(snapshotJSON) == "" || !json.Valid([]byte(snapshotJSON)) {
		return Run{}, fmt.Errorf("%w: initial snapshot must be valid json", ErrInvalid)
	}
	return s.startRunForMessage(ctx, userID, sessionID, messageID, run, snapshotJSON)
}

func (s *S) startRunForMessage(ctx context.Context, userID, sessionID, messageID string, run Run, snapshotJSON string) (Run, error) {
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(sessionID) == "" || strings.TrimSpace(messageID) == "" {
		return Run{}, fmt.Errorf("%w: owner, session and message are required", ErrInvalid)
	}
	// Binding a claimed message to a Run is the durable dispatch step; a
	// suspended account may not create the Run or its frozen snapshot.
	if err := s.requireActiveOwner(ctx, userID); err != nil {
		return Run{}, err
	}
	if strings.TrimSpace(run.ID) == "" {
		id, err := s.newID()
		if err != nil {
			return Run{}, err
		}
		run.ID = id
	}
	if snapshotJSON != "" {
		var probe struct {
			RunID     string `json:"run_id"`
			SessionID string `json:"session_id"`
		}
		if err := json.Unmarshal([]byte(snapshotJSON), &probe); err != nil ||
			probe.RunID != run.ID || probe.SessionID != sessionID {
			return Run{}, fmt.Errorf("%w: initial snapshot does not belong to this run/session", ErrInvalid)
		}
	}
	var out Run
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		q, err := s.queueInTx(ctx, txn, userID, sessionID)
		if err != nil {
			return err
		}
		if q.ActiveRunID != "" {
			return fmt.Errorf("%w: session already has an active run", ErrConflict)
		}
		m, err := s.getMessageQuery(ctx, txn, userID, messageID)
		if err != nil {
			return err
		}
		if m.SessionID != sessionID {
			return ErrNotFound
		}
		if m.Status != "claimed" {
			return fmt.Errorf("%w: message is %s", ErrConflict, m.Status)
		}
		if q.Paused && !m.Promoted {
			return ErrQueuePaused
		}
		sess, err := s.liveSessionTx(ctx, txn, userID, sessionID)
		if err != nil {
			return err
		}
		run.SessionID, run.UserID = sessionID, userID
		run.ScopeType, run.ScopeID = sess.ScopeType, sess.ScopeID
		run.DefinitionID, run.DefinitionVersion = sess.DefinitionID, sess.DefinitionVersion
		if run.MessageID == "" {
			run.MessageID = messageID
		}
		if run.Model == "" {
			run.Model = m.ModelID
		}
		if run.SkillIDsJSON == "" {
			run.SkillIDsJSON = m.SkillIDsJSON
		}
		if run.BudgetMicrocredits == 0 {
			run.BudgetMicrocredits = m.BudgetMicrocredits
		}
		now := s.nowUTC()
		if run.Status == "" {
			run.Status = "queued"
		}
		if run.CreatedAt.IsZero() {
			run.CreatedAt = now
		}
		if run.UpdatedAt.IsZero() {
			run.UpdatedAt = run.CreatedAt
		}
		skills := run.SkillIDsJSON
		if strings.TrimSpace(skills) == "" {
			skills = "[]"
		}
		if _, err := txn.Exec(ctx, s.sql(`INSERT INTO agent_runs
 (id, session_id, user_id, scope_type, scope_id, message_id, status, model, skill_ids_json,
  budget_microcredits, definition_id, definition_version, latest_seq, event_count, confirmed_seq,
  cleanup_pending, error_code, error_message, error_retryable, created_at, updated_at,
  started_at, completed_at)
 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`),
			run.ID, run.SessionID, run.UserID, run.ScopeType, run.ScopeID, run.MessageID, run.Status,
			run.Model, skills, run.BudgetMicrocredits, run.DefinitionID, run.DefinitionVersion,
			run.LatestSeq, run.EventCount, run.ConfirmedSeq, truth(run.CleanupPending), run.ErrorCode,
			run.ErrorMessage, truth(run.ErrorRetryable), stamp(run.CreatedAt), stamp(run.UpdatedAt),
			isoPtr(run.StartedAt), isoPtr(run.CompletedAt)); err != nil {
			return fmt.Errorf("%w: insert run: %v", ErrConflict, err)
		}
		nowStr := stamp(now)
		if snapshotJSON != "" {
			if _, err := txn.Exec(ctx, s.sql(`INSERT INTO agent_run_snapshots (run_id, snapshot_json, updated_at)
 VALUES (?,?,?)`), run.ID, snapshotJSON, nowStr); err != nil {
				return fmt.Errorf("%w: insert initial snapshot: %v", ErrConflict, err)
			}
		}
		n, err := txn.Exec(ctx, s.sql(`UPDATE agent_session_queues SET active_run_id=?, updated_at=?
 WHERE session_id=? AND user_id=? AND revision=? AND COALESCE(active_run_id,'')=''`), run.ID, nowStr, sessionID, userID, q.Revision)
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrConflict
		}
		out = run
		out.UserID, out.SessionID = userID, sessionID
		out.ScopeType, out.ScopeID = sess.ScopeType, sess.ScopeID
		out.DefinitionID, out.DefinitionVersion = sess.DefinitionID, sess.DefinitionVersion
		out.MessageID, out.SkillIDsJSON = run.MessageID, skills
		return nil
	})
	if err != nil {
		return Run{}, err
	}
	return out, nil
}

// FinishRun applies one terminal transition (succeeded|failed|canceled) from a
// non-terminal run, sets completed_at, and releases the session queue's active
// run binding. Repeating the same terminal is a no-op; a different terminal
// conflicts (there is only one terminal state).
func (s *S) FinishRun(ctx context.Context, userID, runID, status string) error {
	if status != "succeeded" && status != "failed" && status != "canceled" {
		return fmt.Errorf("%w: invalid terminal status %q", ErrInvalid, status)
	}
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		r, err := s.getRunQuery(ctx, txn, userID, runID)
		if err != nil {
			return err
		}
		if r.Status == "succeeded" || r.Status == "failed" || r.Status == "canceled" {
			if r.Status == status {
				return nil
			}
			return fmt.Errorf("%w: run is already %s", ErrConflict, r.Status)
		}
		now := stamp(s.nowUTC())
		n, err := txn.Exec(ctx, s.sql(`UPDATE agent_runs SET status=?, completed_at=?, updated_at=?
 WHERE id=? AND user_id=? AND status=?`), status, now, now, runID, userID, r.Status)
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrConflict
		}
		// Release the active-run marker only when it still points at this run.
		// A run created without a queue binding simply has no row to release.
		_, err = txn.Exec(ctx, s.sql(`UPDATE agent_session_queues SET active_run_id='', updated_at=?
 WHERE session_id=? AND user_id=? AND active_run_id=?`), now, r.SessionID, userID, runID)
		if err != nil {
			return err
		}
		if r.MessageID != "" {
			if _, err := txn.Exec(ctx, s.sql(`UPDATE agent_messages SET status='completed', completed_at=?, updated_at=?
 WHERE id=? AND user_id=? AND session_id=? AND status='claimed'`), now, now, r.MessageID, userID, r.SessionID); err != nil {
				return err
			}
		}
		return nil
	})
}

// DispatchableMessage is one queued message whose session is ready for a
// dispatcher: queued, owning a queue with no active run, queue not paused (or
// the message is promoted), and the session is neither archived nor deleted.
type DispatchableMessage struct {
	UserID          string
	SessionID       string
	MessageID       string
	QueueRevision   int64
	MessageRevision int64
	Promoted        bool
}

// NextDispatchableMessages returns the oldest ready queued messages across all
// owners for the scheduler. The dispatcher still claims each via
// ClaimQueuedMessage(queue revision)/StartRunForMessage, which re-check all CAS
// conditions.
func (s *S) NextDispatchableMessages(ctx context.Context, limit int) ([]DispatchableMessage, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := s.db.Query(ctx, s.sql(`SELECT m.user_id, m.session_id, m.id, q.revision, m.revision, m.promoted
 FROM agent_messages m
 JOIN agent_session_queues q ON q.session_id=m.session_id AND q.user_id=m.user_id
 JOIN agent_sessions s ON s.id=m.session_id AND s.user_id=m.user_id
 WHERE m.status='queued' AND COALESCE(q.active_run_id,'')='' AND (q.paused=0 OR m.promoted=1)
   AND s.deleted_at IS NULL AND s.archived_at IS NULL
 ORDER BY m.promoted DESC, m.created_at ASC, m.id ASC LIMIT ?`), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]DispatchableMessage, 0)
	for rows.Next() {
		var d DispatchableMessage
		if err := rows.Scan(&d.UserID, &d.SessionID, &d.MessageID, &d.QueueRevision, &d.MessageRevision, &d.Promoted); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
