package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"bashart/backend/capability/task/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
)

// errRetryContended signals a concurrent unique violation on
// (task_id, idempotency_key); RequeueTask retries once to return the committed
// replay row, while direct RequeueTx callers observe api.ErrConflict.
var errRetryContended = errors.New("task/store: retry request contended")

// GetRetryRequest returns the durable result recorded for (task_id,
// idempotency_key) with Replayed=true when present.
func (s *S) GetRetryRequest(ctx context.Context, taskID, idempotencyKey string) (api.RequeueResult, bool, error) {
	taskID = strings.TrimSpace(taskID)
	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if taskID == "" || idempotencyKey == "" {
		return api.RequeueResult{}, false, fmt.Errorf("%w: task_id and idempotency_key are required", api.ErrInvalid)
	}
	return getRetryRequest(ctx, s.db, taskID, idempotencyKey)
}

func getRetryRequest(ctx context.Context, q interface {
	Query(ctx context.Context, query string, args ...any) (tx.Rows, error)
}, taskID, idempotencyKey string) (api.RequeueResult, bool, error) {
	rows, err := q.Query(ctx, `SELECT attempt_no, lease_epoch
FROM task_retry_requests
WHERE task_id = ? AND idempotency_key = ?`, taskID, idempotencyKey)
	if err != nil {
		return api.RequeueResult{}, false, fmt.Errorf("task/store: get retry request: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.RequeueResult{}, false, fmt.Errorf("task/store: get retry request: %w", err)
		}
		return api.RequeueResult{}, false, nil
	}
	var (
		attemptNo  int
		leaseEpoch int64
	)
	if err := rows.Scan(&attemptNo, &leaseEpoch); err != nil {
		return api.RequeueResult{}, false, fmt.Errorf("task/store: scan retry request: %w", err)
	}
	if err := rows.Err(); err != nil {
		return api.RequeueResult{}, false, fmt.Errorf("task/store: get retry request: %w", err)
	}
	return api.RequeueResult{
		TaskID: taskID, Status: "queued", AttemptNo: attemptNo, LeaseEpoch: leaseEpoch, Replayed: true,
	}, true, nil
}

// RequeueTask executes RequeueTx in a store-owned Atomic transaction. If two
// writers race on the same (task_id, idempotency_key), the loser retries once
// and observes the committed Replayed=true result.
func (s *S) RequeueTask(ctx context.Context, draft api.RequeueDraft) (api.RequeueResult, error) {
	for attempt := 0; attempt < 2; attempt++ {
		var out api.RequeueResult
		err := s.db.Atomic(ctx, func(txn tx.Tx) error {
			var txErr error
			out, txErr = s.RequeueTx(ctx, txn, draft)
			return txErr
		})
		if errors.Is(err, errRetryContended) && attempt == 0 {
			continue
		}
		if err != nil {
			return api.RequeueResult{}, err
		}
		return out, nil
	}
	return api.RequeueResult{}, fmt.Errorf("%w: requeue contended", api.ErrConflict)
}

// RequeueTx performs the guarded CAS transition failed|canceled -> queued,
// increments control_epoch on both tasks and task_control_bindings, clears
// stale lease/cancel/delivery state, records task_retry_requests, and inserts
// the next queued task_attempts row — all inside the caller's open transaction.
// It never opens, commits or rolls back a transaction itself.
func (s *S) RequeueTx(ctx context.Context, txn tx.Tx, draft api.RequeueDraft) (api.RequeueResult, error) {
	if txn == nil {
		return api.RequeueResult{}, fmt.Errorf("%w: requeue requires the caller transaction", api.ErrInvalid)
	}
	taskID := strings.TrimSpace(draft.TaskID)
	userID := strings.TrimSpace(draft.UserID)
	key := strings.TrimSpace(draft.IdempotencyKey)
	if taskID == "" || userID == "" || key == "" {
		return api.RequeueResult{}, fmt.Errorf("%w: task_id, user_id and idempotency_key are required", api.ErrInvalid)
	}
	actor := strings.TrimSpace(draft.ActorUserID)
	if actor == "" {
		actor = userID
	} else if actor != userID {
		return api.RequeueResult{}, fmt.Errorf("%w: actor_user_id must match task owner", api.ErrDenied)
	}
	reason := strings.TrimSpace(draft.Reason)
	now := draft.Now.UTC()
	if now.IsZero() {
		now = s.now().UTC()
	}
	nowText := sqldb.TimeText(now)

	task, err := s.loadExecutionTx(ctx, txn, taskID, true)
	if err != nil {
		return api.RequeueResult{}, err
	}
	if task.UserID != userID {
		return api.RequeueResult{}, api.ErrNotFound
	}
	if existing, found, err := getRetryRequest(ctx, txn, taskID, key); err != nil {
		return api.RequeueResult{}, err
	} else if found {
		return existing, nil
	}
	if task.Status != "failed" && task.Status != "canceled" {
		return api.RequeueResult{}, fmt.Errorf("%w: task status %q cannot be requeued", api.ErrConflict, task.Status)
	}

	maxAttempt, err := maxAttemptNoTx(ctx, txn, taskID)
	if err != nil {
		return api.RequeueResult{}, err
	}
	baseAttempt := task.Attempts
	if maxAttempt > baseAttempt {
		baseAttempt = maxAttempt
	}
	nextAttemptNo := baseAttempt + 1
	nextEpoch := task.TaskEpoch + 1

	requestID, err := s.newID()
	if err != nil || strings.TrimSpace(requestID) == "" {
		return api.RequeueResult{}, fmt.Errorf("task/store: mint retry request id: %w", errOrEmpty(err))
	}
	attemptID, err := s.newID()
	if err != nil || strings.TrimSpace(attemptID) == "" {
		return api.RequeueResult{}, fmt.Errorf("task/store: mint attempt id: %w", errOrEmpty(err))
	}

	affected, err := txn.Exec(ctx, `UPDATE tasks
SET status = 'queued', stage = 'requeued', progress = 0,
    result_json = '', error_text = '',
    provider_request_id = '', provider_cancel_status = '',
    provider_succeeded = ?, result_persist_failed = ?,
    cancel_requested_at = '', cancel_reason = '', cancel_requested_by = '',
    lease_owner = '', lease_expires_at = NULL,
    started_at = NULL, completed_at = NULL,
    control_epoch = control_epoch + 1,
    delivery_state = '', delivery_attempts = 0, delivery_next_attempt_at = '',
    delivery_lease_owner = '', delivery_lease_expires_at = NULL,
    delivery_last_error = '', delivered_at = '',
    updated_at = ?
WHERE id = ? AND user_id = ? AND status = ? AND control_epoch = ?`,
		false, false, nowText, taskID, userID, task.Status, task.TaskEpoch)
	if err != nil {
		return api.RequeueResult{}, fmt.Errorf("task/store: requeue task: %w", err)
	}
	if affected == 0 {
		return api.RequeueResult{}, fmt.Errorf("%w: task state or epoch changed concurrently", api.ErrConflict)
	}
	bindingAffected, err := txn.Exec(ctx,
		`UPDATE task_control_bindings SET epoch = ?, updated_at = ? WHERE task_id = ?`,
		nextEpoch, nowText, taskID)
	if err != nil {
		return api.RequeueResult{}, fmt.Errorf("task/store: update binding epoch on requeue: %w", err)
	}
	if bindingAffected == 0 {
		return api.RequeueResult{}, fmt.Errorf("%w: task control binding is missing", api.ErrLeaseInvalid)
	}
	if _, err := txn.Exec(ctx, `INSERT INTO task_retry_requests
(request_id, task_id, idempotency_key, actor_user_id, reason, attempt_no, lease_epoch, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		requestID, taskID, key, actor, reason, nextAttemptNo, nextEpoch, nowText); err != nil {
		if sqldb.IsUniqueViolation(err) {
			return api.RequeueResult{}, fmt.Errorf("%w: %w", api.ErrConflict, errRetryContended)
		}
		return api.RequeueResult{}, fmt.Errorf("task/store: insert retry request: %w", err)
	}
	if _, err := txn.Exec(ctx, `INSERT INTO task_attempts
(attempt_id, task_id, attempt_no, worker_id, lease_epoch, status, error_code, error_message, started_at, finished_at)
VALUES (?, ?, ?, '', ?, 'queued', '', '', '', '')`,
		attemptID, taskID, nextAttemptNo, nextEpoch); err != nil {
		return api.RequeueResult{}, fmt.Errorf("task/store: insert queued attempt: %w", err)
	}
	return api.RequeueResult{
		TaskID: taskID, Status: "queued", AttemptNo: nextAttemptNo, LeaseEpoch: nextEpoch, Replayed: false,
	}, nil
}

func maxAttemptNoTx(ctx context.Context, txn tx.Tx, taskID string) (int, error) {
	rows, err := txn.Query(ctx, `SELECT COALESCE(MAX(attempt_no), 0) FROM task_attempts WHERE task_id = ?`, taskID)
	if err != nil {
		return 0, fmt.Errorf("task/store: max attempt no: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return 0, fmt.Errorf("task/store: max attempt no: %w", err)
		}
		return 0, nil
	}
	var maxNo int
	if err := rows.Scan(&maxNo); err != nil {
		return 0, fmt.Errorf("task/store: scan max attempt no: %w", err)
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("task/store: max attempt no: %w", err)
	}
	return maxNo, nil
}

func errOrEmpty(err error) error {
	if err != nil {
		return err
	}
	return errors.New("minted empty id")
}

// ListAttempts returns all recorded attempt rows for one task ordered by
// attempt_no ascending. Ownership is verified by the retry facade before calling.
func (s *S) ListAttempts(ctx context.Context, taskID string) ([]api.AttemptRecord, error) {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return nil, fmt.Errorf("%w: task_id is required", api.ErrInvalid)
	}
	rows, err := s.db.Query(ctx, `SELECT attempt_id, task_id, attempt_no, worker_id, lease_epoch, status,
 error_code, error_message, started_at, finished_at
FROM task_attempts
WHERE task_id = ?
ORDER BY attempt_no ASC, attempt_id ASC`, taskID)
	if err != nil {
		return nil, fmt.Errorf("task/store: list attempts: %w", err)
	}
	defer rows.Close()
	items := make([]api.AttemptRecord, 0)
	for rows.Next() {
		var (
			rec         api.AttemptRecord
			startedRaw  string
			finishedRaw string
		)
		if err := rows.Scan(&rec.AttemptID, &rec.TaskID, &rec.AttemptNo, &rec.WorkerID, &rec.LeaseEpoch,
			&rec.Status, &rec.ErrorCode, &rec.ErrorMessage, &startedRaw, &finishedRaw); err != nil {
			return nil, fmt.Errorf("task/store: scan attempt: %w", err)
		}
		if rec.StartedAt, err = sqldb.ParseTimeText(startedRaw); err != nil {
			return nil, fmt.Errorf("task/store: parse attempt started_at: %w", err)
		}
		if rec.FinishedAt, err = sqldb.ParseTimeText(finishedRaw); err != nil {
			return nil, fmt.Errorf("task/store: parse attempt finished_at: %w", err)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("task/store: list attempts: %w", err)
	}
	return items, nil
}
