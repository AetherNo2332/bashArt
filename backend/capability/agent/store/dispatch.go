package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"bashart/backend/foundation/tx"
)

// runControlTaskEventKind is the durable association between one run and the
// Task control lease created for it. It lives in the authoritative agent run
// event log (there is no second agent table and no task-table read).
const runControlTaskEventKind = "control_task"

type runControlTaskPayload struct {
	TaskID string `json:"task_id"`
}

// NextClaimedMessagesWithoutRun returns claimed messages whose queue has no
// active run: the crash window between ClaimQueuedMessage and the atomic
// run+snapshot bind. A paused queue is skipped unless the message was
// explicitly promoted, matching the normal claim policy.
func (s *S) NextClaimedMessagesWithoutRun(ctx context.Context, limit int) ([]DispatchableMessage, error) {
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
 WHERE m.status='claimed' AND COALESCE(q.active_run_id,'')='' AND (q.paused=0 OR m.promoted=1)
   AND s.deleted_at IS NULL AND s.archived_at IS NULL
 ORDER BY m.created_at ASC, m.id ASC LIMIT ?`), limit)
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

// NextQueuedRunsWithoutControlTask returns queued runs whose claimed message
// and active queue binding are durable but whose Task control lease is not yet
// associated. The dispatcher re-submits `agent.run:<runID>` for these runs; the
// Task idempotency record makes a lost response converge on the same Task.
func (s *S) NextQueuedRunsWithoutControlTask(ctx context.Context, limit int) ([]Run, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := s.db.Query(ctx, s.sql(`SELECT `+runColumns+` FROM agent_runs
 WHERE status='queued' AND id IN (
   SELECT r.id FROM agent_runs r
   JOIN agent_messages m ON m.id=r.message_id AND m.session_id=r.session_id AND m.user_id=r.user_id
   JOIN agent_session_queues q ON q.session_id=r.session_id AND q.user_id=r.user_id AND q.active_run_id=r.id
   WHERE r.status='queued' AND m.status='claimed'
     AND NOT EXISTS (SELECT 1 FROM agent_run_events e WHERE e.run_id=r.id AND e.kind='control_task')
 )
 ORDER BY created_at ASC, id ASC LIMIT ?`), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Run, 0)
	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, run)
	}
	return out, rows.Err()
}

func (s *S) getRunControlTaskQuery(ctx context.Context, q queryer, userID, runID string) (string, bool, error) {
	rows, err := q.Query(ctx, s.sql(`SELECT e.payload_json FROM agent_run_events e
 JOIN agent_runs r ON r.id=e.run_id AND r.user_id=?
 WHERE e.run_id=? AND e.kind='control_task' ORDER BY e.seq DESC LIMIT 1`), userID, runID)
	if err != nil {
		return "", false, err
	}
	defer rows.Close()
	if !rows.Next() {
		return "", false, rows.Err()
	}
	var payload string
	if err := rows.Scan(&payload); err != nil {
		return "", false, err
	}
	var doc runControlTaskPayload
	if err := json.Unmarshal([]byte(payload), &doc); err != nil || strings.TrimSpace(doc.TaskID) == "" {
		return "", false, fmt.Errorf("%w: corrupt control_task association", ErrInvalid)
	}
	return doc.TaskID, true, rows.Err()
}

// GetRunControlTask reads the durable Task id associated with the owner's run.
// A missing association is ErrNotFound, never an empty success.
func (s *S) GetRunControlTask(ctx context.Context, userID, runID string) (string, error) {
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(runID) == "" {
		return "", fmt.Errorf("%w: owner and run are required", ErrInvalid)
	}
	taskID, ok, err := s.getRunControlTaskQuery(ctx, s.db, userID, runID)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", ErrNotFound
	}
	return taskID, nil
}

// BindRunControlTask atomically records the Task control lease id for one run
// when it is missing. Re-binding the same task id is idempotent; a different
// task id is a conflict and never overwrites the first association. The update
// uses the same latest_seq CAS as every other run event append.
func (s *S) BindRunControlTask(ctx context.Context, userID, runID, taskID string) error {
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(runID) == "" || strings.TrimSpace(taskID) == "" {
		return fmt.Errorf("%w: owner, run and task are required", ErrInvalid)
	}
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		r, err := s.getRunQuery(ctx, txn, userID, runID)
		if err != nil {
			return err
		}
		existing, ok, err := s.getRunControlTaskQuery(ctx, txn, userID, runID)
		if err != nil {
			return err
		}
		if ok {
			if existing == taskID {
				return nil
			}
			return fmt.Errorf("%w: run already bound to another control task", ErrConflict)
		}
		payload, err := json.Marshal(runControlTaskPayload{TaskID: taskID})
		if err != nil {
			return err
		}
		now := s.nowUTC()
		seq := r.LatestSeq + 1
		if _, err := txn.Exec(ctx, s.sql(`INSERT INTO agent_run_events (run_id, seq, kind, payload_json, created_at)
 VALUES (?,?,?,?,?)`), runID, seq, runControlTaskEventKind, string(payload), stamp(now)); err != nil {
			return fmt.Errorf("%w: insert control_task association: %v", ErrConflict, err)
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
	if err != nil {
		// Two claimers may bind the same task at once: the loser's unique
		// (run_id, seq) insert rolls back, then re-read to converge on the
		// winner when it is the same task.
		if existing, gerr := s.GetRunControlTask(ctx, userID, runID); gerr == nil && existing == taskID {
			return nil
		}
		return err
	}
	return nil
}

// MarkRunRunning moves a claimed run from queued to running once, recording
// started_at. A terminal run is never revived; repeated calls for an already
// running run are idempotent and return its current row.
func (s *S) MarkRunRunning(ctx context.Context, userID, runID string) (Run, error) {
	// Starting execution is a claim: a suspended account's Run is not marked
	// running. The call fails before any durable write, so an in-flight Run
	// keeps its current state and evidence for an operator or re-activation.
	if err := s.requireActiveOwner(ctx, userID); err != nil {
		return Run{}, err
	}
	var out Run
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		r, err := s.getRunQuery(ctx, txn, userID, runID)
		if err != nil {
			return err
		}
		switch r.Status {
		case "running":
			out = r
			return nil
		case "queued":
		default:
			return fmt.Errorf("%w: run status %q cannot start", ErrConflict, r.Status)
		}
		now := s.nowUTC()
		nowStr := stamp(now)
		n, err := txn.Exec(ctx, s.sql(`UPDATE agent_runs SET status='running', started_at=COALESCE(started_at, ?), updated_at=?
 WHERE id=? AND user_id=? AND status='queued'`), nowStr, nowStr, runID, userID)
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrConflict
		}
		r.Status = "running"
		if r.StartedAt == nil {
			t := now
			r.StartedAt = &t
		}
		r.UpdatedAt = now
		out = r
		return nil
	})
	if err != nil {
		return Run{}, err
	}
	return out, nil
}
