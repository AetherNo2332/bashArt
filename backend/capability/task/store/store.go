// Package store is the SQL adapter of capability/task. It owns the task
// tables' SQL and every fenced conditional write. The single submission commit
// is owned by the billing reserve transaction: InsertSubmitted only executes
// against the caller's tx.Tx and never opens, commits or rolls back a
// transaction itself.
package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"bashart/backend/capability/task/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
)

// Deps is the task store's complete dependency statement. The dialect is frozen
// by the injected sqldb handle (foundation/sqldb.Open), not stored here.
type Deps struct {
	DB    tx.DB
	Now   func() time.Time
	NewID func() (string, error)
}

// S is the task SQL store.
type S struct {
	db    tx.DB
	now   func() time.Time
	newID func() (string, error)
}

// New validates the store dependencies.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, errors.New("task/store: Deps.DB is required")
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, errors.New("task/store: Now and NewID are required")
	}
	return &S{db: deps.DB, now: deps.Now, newID: deps.NewID}, nil
}

// CheckIdempotency answers a replay without writing anything. A mismatched
// fingerprint is an explicit conflict, never a silent second task.
func (s *S) CheckIdempotency(ctx context.Context, keyHash, fingerprint string) (api.Handle, bool, error) {
	rows, err := s.db.Query(ctx, `SELECT i.fingerprint, i.task_id, t.billing_order_id, t.status
FROM task_idempotency i JOIN tasks t ON t.id = i.task_id WHERE i.key_hash = ?`, keyHash)
	if err != nil {
		return api.Handle{}, false, fmt.Errorf("task/store: check idempotency: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.Handle{}, false, fmt.Errorf("task/store: check idempotency: %w", err)
		}
		return api.Handle{}, false, nil
	}
	var storedFingerprint, taskID, orderID, status string
	if err := rows.Scan(&storedFingerprint, &taskID, &orderID, &status); err != nil {
		return api.Handle{}, false, fmt.Errorf("task/store: scan idempotency: %w", err)
	}
	if err := rows.Err(); err != nil {
		return api.Handle{}, false, fmt.Errorf("task/store: check idempotency: %w", err)
	}
	if storedFingerprint != fingerprint {
		return api.Handle{}, false, api.ErrFingerprintMismatch
	}
	return api.Handle{TaskID: taskID, OrderID: orderID, Status: status, Replayed: true}, true, nil
}

// InsertSubmitted writes tasks / task_control_bindings / task_idempotency in
// that order through the billing reserve callback's open transaction. It must
// not open, commit or roll back a transaction: the billing store owns the unit
// of work, so any error here rolls back the order, the hold and every row
// written so far.
func (s *S) InsertSubmitted(ctx context.Context, txn tx.Tx, draft api.Draft) error {
	if txn == nil {
		return fmt.Errorf("%w: insert submitted requires the caller transaction", api.ErrInvalid)
	}
	if strings.TrimSpace(draft.TaskID) == "" || strings.TrimSpace(draft.OrderID) == "" ||
		strings.TrimSpace(draft.KeyHash) == "" || strings.TrimSpace(draft.Fingerprint) == "" {
		return fmt.Errorf("%w: draft task id, order id, key hash and fingerprint are required", api.ErrInvalid)
	}
	if draft.Prepared.Unbilled {
		return fmt.Errorf("%w: an unbilled control plan requires InsertControlTask", api.ErrInvalid)
	}
	authorized := draft.Prepared.ChargeMicrocredits
	if draft.Prepared.Reserve.Microcredits > 0 {
		authorized = draft.Prepared.Reserve.Microcredits
	}
	if authorized <= 0 {
		return fmt.Errorf("%w: a paid task requires a positive authorized charge", api.ErrInvalid)
	}
	return s.insertTaskRows(ctx, txn, draft, "order", draft.OrderID, authorized)
}

// InsertControlTask writes an explicitly unbilled control lease task in one
// store-owned transaction. It never creates a billing order and never calls
// Billing: the plan must be marked Unbilled and carry no price or reservation.
func (s *S) InsertControlTask(ctx context.Context, draft api.Draft) error {
	if strings.TrimSpace(draft.TaskID) == "" || strings.TrimSpace(draft.KeyHash) == "" ||
		strings.TrimSpace(draft.Fingerprint) == "" {
		return fmt.Errorf("%w: control draft task id, key hash and fingerprint are required", api.ErrInvalid)
	}
	if draft.OrderID != "" || !draft.Prepared.Unbilled || draft.Prepared.ChargeMicrocredits != 0 ||
		draft.Prepared.Reserve.Microcredits != 0 {
		return fmt.Errorf("%w: a control lease must be unbilled and carry no order or price", api.ErrInvalid)
	}
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		return s.insertTaskRows(ctx, txn, draft, "none", "", 0)
	})
}

func (s *S) insertTaskRows(ctx context.Context, txn tx.Tx, draft api.Draft, billingKind, orderID string, authorized int64) error {
	// The binding is written from the minted control grant, never from a
	// default subject or the principal's capability list. Missing fields fail
	// closed before a single row is attempted.
	capabilityCount := 0
	for _, capability := range draft.Grant.Capabilities {
		if strings.TrimSpace(string(capability)) != "" {
			capabilityCount++
		}
	}
	if strings.TrimSpace(draft.Grant.ID) == "" || strings.TrimSpace(draft.Grant.Subject) == "" ||
		capabilityCount == 0 || draft.Grant.ExpiresAt.IsZero() {
		return fmt.Errorf("%w: draft control grant is incomplete", api.ErrDenied)
	}
	capabilities, err := json.Marshal(draft.Grant.Capabilities)
	if err != nil {
		return fmt.Errorf("%w: cannot encode control grant capabilities", api.ErrInvalid)
	}
	now := draft.Now.UTC()
	if now.IsZero() {
		now = s.now().UTC()
	}
	idempotencyID, err := s.newID()
	if err != nil {
		return fmt.Errorf("task/store: mint idempotency id: %w", err)
	}
	if strings.TrimSpace(idempotencyID) == "" {
		return errors.New("task/store: minted empty idempotency id")
	}
	maxChargeSet := billingKind != "none"

	if _, err := txn.Exec(ctx, `INSERT INTO tasks
(id, owner_kind, user_id, target_kind, target_id, consumer_kind, grant_id, grant_subject, control_epoch,
 workbench_kind, application, business_ref, authorized_charge_microcredits, type, capability, model, protocol,
 status, stage, progress, operation, logical_model_id, logical_model_revision_id, route_id, channel_model_id,
 channel_id, route_run, billing_order_id, billing_kind, provider_request_id, provider_cancel_status, media_recovery_json,
 input_json, plan_json, result_json, error_text, poll_state_json, lease_owner, lease_expires_at, attempts,
 created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?, ?, ?, ?, ?, ?, 'queued', 'queued', 0, ?, ?, ?, ?, ?, ?, 0, ?, ?, '', '', '',
 ?, ?, '', '', '', '', NULL, 0, ?, ?)`,
		draft.TaskID, draft.Principal.OwnerKind, draft.Principal.UserID,
		draft.Submission.Target.Kind, draft.Submission.Target.ID, draft.Submission.ConsumerKind,
		draft.Grant.ID, draft.Grant.Subject,
		draft.Submission.WorkbenchKind, draft.Submission.Application, draft.Submission.BusinessRef,
		authorized, draft.Prepared.TaskType, draft.Prepared.Capability,
		draft.Prepared.Model, draft.Prepared.Protocol, draft.Prepared.Operation,
		draft.Prepared.LogicalModelID, draft.Prepared.LogicalModelRevisionID, draft.Prepared.RouteID,
		draft.Prepared.ChannelModelID, draft.Prepared.ChannelID, orderID, billingKind,
		string(draft.Prepared.InputJSON), string(draft.Prepared.PlanJSON), sqldb.TimeText(now), sqldb.TimeText(now)); err != nil {
		return fmt.Errorf("task/store: insert task: %w", err)
	}
	if _, err := txn.Exec(ctx, `INSERT INTO task_control_bindings
(task_id, owner_kind, owner_id, target_kind, target_id, consumer_kind, grant_id, grant_subject,
 capabilities_json, epoch, grant_expires_at, idempotency_key_hash, resolution_version, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, 1, ?, ?)`,
		draft.TaskID, draft.Principal.OwnerKind, draft.Principal.UserID,
		draft.Submission.Target.Kind, draft.Submission.Target.ID, draft.Submission.ConsumerKind,
		draft.Grant.ID, draft.Grant.Subject, string(capabilities),
		sqldb.TimeText(draft.Grant.ExpiresAt), draft.KeyHash, sqldb.TimeText(now), sqldb.TimeText(now)); err != nil {
		return fmt.Errorf("task/store: insert binding: %w", err)
	}
	if _, err := txn.Exec(ctx, `INSERT INTO task_idempotency
(id, key_hash, fingerprint, task_id, owner_kind, owner_id, consumer_kind, target_kind, target_id,
 actor, client_id, operation_id, application, business_ref, max_charge_set, max_charge_microcredits, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		idempotencyID, draft.KeyHash, draft.Fingerprint, draft.TaskID,
		draft.Principal.OwnerKind, draft.Principal.UserID, draft.Submission.ConsumerKind,
		draft.Submission.Target.Kind, draft.Submission.Target.ID, draft.Principal.Actor,
		draft.Submission.ClientID, draft.Submission.OperationID, draft.Submission.Application,
		draft.Submission.BusinessRef, maxChargeSet, authorized, sqldb.TimeText(now)); err != nil {
		return fmt.Errorf("task/store: insert idempotency: %w", err)
	}
	return nil
}

// ReadTask returns the durable task projection; the view facade joins billing.
func (s *S) ReadTask(ctx context.Context, taskID string) (api.TaskSnapshot, error) {
	rows, err := s.db.Query(ctx, `SELECT id, user_id, type, consumer_kind, target_kind, target_id,
 workbench_kind, application, business_ref, input_json, status, stage, progress, attempts, provider_request_id,
 error_text, result_json, billing_order_id, billing_kind, created_at, updated_at, COALESCE(completed_at, ''),
 COALESCE(cancel_requested_at, ''), cancel_reason, provider_cancel_status, delivery_state,
 delivery_attempts, delivery_last_error
FROM tasks WHERE id = ?`, taskID)
	if err != nil {
		return api.TaskSnapshot{}, fmt.Errorf("task/store: read task: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.TaskSnapshot{}, fmt.Errorf("task/store: read task: %w", err)
		}
		return api.TaskSnapshot{}, api.ErrNotFound
	}
	var (
		snap                                                api.TaskSnapshot
		progress, attempts, deliveryAttempts                int
		providerRequestID, errText, inputJSON, resultJSON, billingKind string
		createdRaw, updatedRaw, completedRaw, cancelRaw     string
		deliveryState, deliveryLastError                    string
	)
	if err := rows.Scan(&snap.ID, &snap.UserID, &snap.Type, &snap.ConsumerKind, &snap.TargetKind,
		&snap.TargetID, &snap.WorkbenchKind, &snap.Application, &snap.BusinessRef, &inputJSON,
		&snap.Execution.Status, &snap.Execution.Stage, &progress, &attempts, &providerRequestID,
		&errText, &resultJSON, &snap.Billing.OrderID, &billingKind, &createdRaw, &updatedRaw, &completedRaw,
		&cancelRaw, &snap.Execution.CancelReason, &snap.Execution.ProviderCancelStatus,
		&deliveryState, &deliveryAttempts, &deliveryLastError); err != nil {
		return api.TaskSnapshot{}, fmt.Errorf("task/store: read task: %w", err)
	}
	if err := rows.Err(); err != nil {
		return api.TaskSnapshot{}, fmt.Errorf("task/store: read task: %w", err)
	}
	snap.Execution.Progress = progress
	snap.Execution.Attempts = attempts
	// PollCount projects the only attempt counter persisted on the task row;
	// ProviderStatus has no persisted upstream status fact on this row and
	// stays "" (unknown) rather than being derived from provider_succeeded or
	// the task stage.
	snap.Execution.PollCount = attempts
	snap.Execution.ProviderRequestID = providerRequestID
	snap.Execution.Error = errText
	snap.Execution.Unbilled = billingKind == "none"
	snap.Execution.DeliveryState = deliveryState
	snap.Execution.DeliveryAttempts = deliveryAttempts
	snap.Execution.DeliveryLastError = deliveryLastError
	if snap.Execution.CancelRequestedAt, err = sqldb.ParseTimeText(cancelRaw); err != nil {
		return api.TaskSnapshot{}, err
	}
	snap.Execution.CancelRequested = !snap.Execution.CancelRequestedAt.IsZero()
	if strings.TrimSpace(inputJSON) != "" {
		snap.Input = json.RawMessage(inputJSON)
	}
	if strings.TrimSpace(resultJSON) != "" {
		snap.Result = json.RawMessage(resultJSON)
		var envelope struct {
			Resources []api.TaskResource `json:"resources"`
		}
		if err := json.Unmarshal([]byte(resultJSON), &envelope); err == nil && len(envelope.Resources) > 0 {
			snap.Resources = envelope.Resources
		}
	}
	if snap.Resources == nil {
		snap.Resources = []api.TaskResource{}
	}
	if snap.CreatedAt, err = sqldb.ParseTimeText(createdRaw); err != nil {
		return api.TaskSnapshot{}, err
	}
	if snap.UpdatedAt, err = sqldb.ParseTimeText(updatedRaw); err != nil {
		return api.TaskSnapshot{}, err
	}
	if snap.CompletedAt, err = sqldb.ParseTimeText(completedRaw); err != nil {
		return api.TaskSnapshot{}, err
	}
	return snap, nil
}

const executionColumns = `t.id, t.user_id, t.owner_kind, t.capability, t.operation, t.model, t.protocol, t.channel_id,
 t.input_json, t.plan_json, t.billing_order_id, t.billing_kind, t.provider_request_id, t.consumer_kind, t.target_kind,
 t.target_id, t.type, t.business_ref, t.grant_id, b.grant_subject, b.capabilities_json, b.grant_expires_at, b.epoch,
 t.control_epoch, t.lease_owner, COALESCE(t.lease_expires_at, ''), t.status, t.stage, t.attempts,
 t.authorized_charge_microcredits, COALESCE(t.cancel_requested_at, ''), t.cancel_reason, t.provider_cancel_status`

func scanExecution(scanner interface{ Scan(...any) error }) (api.ExecutionTask, error) {
	var (
		task                                  api.ExecutionTask
		grantExpires, leaseExpires, cancelRaw string
		billingKind                           string
		capsRaw                               string
		inputRaw, planRaw                     string
	)
	if err := scanner.Scan(&task.TaskID, &task.UserID, &task.OwnerKind, &task.Capability,
		&task.Operation, &task.Model, &task.Protocol, &task.ChannelID, &inputRaw, &planRaw,
		&task.BillingOrderID, &billingKind, &task.ProviderRequestID, &task.ConsumerKind, &task.TargetKind,
		&task.TargetID, &task.TaskType, &task.BusinessRef, &task.GrantID, &task.GrantSubject, &capsRaw, &grantExpires,
		&task.BindingEpoch, &task.TaskEpoch, &task.LeaseOwner, &leaseExpires, &task.Status,
		&task.Stage, &task.Attempts, &task.AuthorizedMicrocredits, &cancelRaw, &task.CancelReason,
		&task.ProviderCancelStatus); err != nil {
		return api.ExecutionTask{}, err
	}
	task.InputJSON = json.RawMessage(inputRaw)
	task.PlanJSON = json.RawMessage(planRaw)
	if capsRaw != "" && capsRaw != "null" {
		if err := json.Unmarshal([]byte(capsRaw), &task.Capabilities); err != nil {
			return api.ExecutionTask{}, fmt.Errorf("task/store: scan capabilities: %w", err)
		}
	}
	var err error
	if task.GrantExpiresAt, err = sqldb.ParseTimeText(grantExpires); err != nil {
		return api.ExecutionTask{}, err
	}
	if task.LeaseExpiresAt, err = sqldb.ParseTimeText(leaseExpires); err != nil {
		return api.ExecutionTask{}, err
	}
	if task.CancelRequestedAt, err = sqldb.ParseTimeText(cancelRaw); err != nil {
		return api.ExecutionTask{}, err
	}
	task.Unbilled = billingKind == "none"
	return task, nil
}

// errClaimContended is an internal signal that the conditional claim update
// lost a race; the enclosing Atomic rolls back and the loop retries.
var errClaimContended = errors.New("task/store: claim contended")

// ClaimNext claims a queued task or reclaims one expired running lease inside
// the trusted execution scope supplied by assembly. The scope and every
// eligibility condition are part of the WHERE clause, before the LIMIT: an
// ineligible head of the table (another consumer, a live lease, an expired
// grant) can never starve a later claimable task. The query is deliberately
// joined to the binding table: a task without a binding is never claimable and
// there is no legacy unbound path.
func (s *S) ClaimNext(ctx context.Context, consumerKind, capability, taskType, workerID string, now time.Time, lease time.Duration) (api.Claim, bool, error) {
	consumer := strings.TrimSpace(consumerKind)
	if consumer == "" {
		return api.Claim{}, false, fmt.Errorf("%w: claim scope consumer kind is required", api.ErrInvalid)
	}
	capability = strings.TrimSpace(capability)
	taskType = strings.TrimSpace(taskType)
	nowStamp := sqldb.TimeText(now)
	for attempt := 0; attempt < 6; attempt++ {
		var (
			claim   api.Claim
			claimed bool
		)
		err := s.db.Atomic(ctx, func(txn tx.Tx) error {
			dialect := sqldb.DialectOf(txn)
			query := `SELECT ` + executionColumns + `
FROM tasks t JOIN task_control_bindings b ON b.task_id = t.id
 AND b.owner_kind = t.owner_kind AND b.owner_id = t.user_id
 AND b.target_kind = t.target_kind AND b.target_id = t.target_id
 AND b.consumer_kind = t.consumer_kind AND b.grant_id = t.grant_id
WHERE t.consumer_kind = ?
 AND t.owner_kind = 'user'
 AND (t.billing_kind = 'none' OR t.billing_order_id <> '')
 AND b.epoch = t.control_epoch AND b.epoch > 0
 AND ` + sqldb.TimeAfter("b.grant_expires_at", dialect) + `
 AND (t.status = 'queued' OR (t.status = 'running' AND t.lease_expires_at IS NOT NULL AND ` + sqldb.TimeBefore("t.lease_expires_at", dialect) + `))`
			args := []any{consumer, nowStamp, nowStamp}
			if capability != "" {
				query += ` AND t.capability = ?`
				args = append(args, capability)
			}
			if taskType != "" {
				query += ` AND t.type = ?`
				args = append(args, taskType)
			}
			query += ` ORDER BY t.created_at LIMIT 50`
			rows, err := txn.Query(ctx, query, args...)
			if err != nil {
				return err
			}
			var chosen *api.ExecutionTask
			for rows.Next() {
				task, scanErr := scanExecution(rows)
				if scanErr != nil {
					_ = rows.Close()
					return scanErr
				}
				if task.Status == "running" && !task.LeaseExpiresAt.Before(now) {
					continue
				}
				if task.BindingEpoch != task.TaskEpoch || task.BindingEpoch <= 0 {
					continue
				}
				if !task.GrantExpiresAt.After(now) || task.OwnerKind != "user" ||
					(!task.Unbilled && strings.TrimSpace(task.BillingOrderID) == "") {
					continue
				}
				copy := task
				chosen = &copy
				break
			}
			if err := rows.Err(); err != nil {
				_ = rows.Close()
				return err
			}
			if err := rows.Close(); err != nil {
				return err
			}
			if chosen == nil {
				return nil
			}
			newEpoch := chosen.TaskEpoch + 1
			newExpiry := now.Add(lease)
			// An expired running lease may only be reclaimed while it is still
			// expired at the moment of the write: a concurrent renewal that
			// wins the race must make this conditional update miss instead of
			// handing the task to a second worker.
			update := `UPDATE tasks SET status = 'running', stage = 'claimed',
 lease_owner = ?, lease_expires_at = ?, control_epoch = ?, attempts = attempts + 1, updated_at = ?
 WHERE id = ? AND control_epoch = ? AND status = ?`
			updateArgs := []any{workerID, sqldb.TimeText(newExpiry), newEpoch, sqldb.TimeText(now), chosen.TaskID, chosen.TaskEpoch, chosen.Status}
			if chosen.Status == "running" {
				update += ` AND lease_expires_at IS NOT NULL AND ` + sqldb.TimeBefore("lease_expires_at", dialect)
				updateArgs = append(updateArgs, nowStamp)
			}
			affected, err := txn.Exec(ctx, update, updateArgs...)
			if err != nil {
				return err
			}
			if affected == 0 {
				return errClaimContended
			}
			if _, err := txn.Exec(ctx, `UPDATE task_control_bindings SET epoch = ?, updated_at = ? WHERE task_id = ?`,
				newEpoch, nowStamp, chosen.TaskID); err != nil {
				return err
			}
			nextAttemptNo := chosen.Attempts + 1
			if chosen.Status == "running" {
				if _, err := txn.Exec(ctx, `UPDATE task_attempts
SET status = 'released',
    error_code = CASE WHEN error_code = '' THEN 'lease_expired' ELSE error_code END,
    error_message = CASE WHEN error_message = '' THEN 'execution lease expired' ELSE error_message END,
    finished_at = ?
WHERE task_id = ? AND attempt_no = ? AND status = 'running'`,
					nowStamp, chosen.TaskID, chosen.Attempts); err != nil {
					return fmt.Errorf("task/store: release expired attempt: %w", err)
				}
			}
			// RequeueTx pre-inserts a queued attempt row for nextAttemptNo; promote
			// it in place instead of colliding on idx_task_attempts_task_no.
			attemptAffected, err := txn.Exec(ctx, `UPDATE task_attempts
SET worker_id = ?, lease_epoch = ?, status = 'running',
    error_code = '', error_message = '', started_at = ?, finished_at = ''
WHERE task_id = ? AND attempt_no = ? AND status = 'queued'`,
				workerID, newEpoch, nowStamp, chosen.TaskID, nextAttemptNo)
			if err != nil {
				return fmt.Errorf("task/store: start queued attempt: %w", err)
			}
			if attemptAffected == 0 {
				attemptID, idErr := s.newID()
				if idErr != nil || strings.TrimSpace(attemptID) == "" {
					return fmt.Errorf("task/store: mint attempt id: %w", errOrEmpty(idErr))
				}
				if _, err := txn.Exec(ctx, `INSERT INTO task_attempts
(attempt_id, task_id, attempt_no, worker_id, lease_epoch, status, error_code, error_message, started_at, finished_at)
VALUES (?, ?, ?, ?, ?, 'running', '', '', ?, '')`,
					attemptID, chosen.TaskID, nextAttemptNo, workerID, newEpoch, nowStamp); err != nil {
					return fmt.Errorf("task/store: insert running attempt: %w", err)
				}
			}
			updated := *chosen
			updated.TaskEpoch = newEpoch
			updated.BindingEpoch = newEpoch
			updated.LeaseOwner = workerID
			updated.LeaseExpiresAt = newExpiry
			updated.Status = "running"
			updated.Stage = "claimed"
			updated.Attempts = nextAttemptNo
			claim = api.Claim{Task: updated, Lease: leaseFromTask(updated)}
			claimed = true
			return nil
		})
		if errors.Is(err, errClaimContended) {
			continue
		}
		if err != nil {
			return api.Claim{}, false, err
		}
		if !claimed {
			return api.Claim{}, false, nil
		}
		return claim, true, nil
	}
	return api.Claim{}, false, nil
}

// RenewLease extends a claimed task's lease only while the same worker still
// holds the same epoch, the task is running, the lease and control grant have
// not expired, and the binding still agrees with the task epoch. Every check
// and the write happen in one transaction; the row is locked on PostgreSQL so
// a concurrent reclaim/release either waits or wins the epoch check and the
// renewal returns ErrLeaseLost. An expired lease cannot renew itself.
func (s *S) RenewLease(ctx context.Context, taskID, workerID string, epoch int64, now time.Time, extend time.Duration) (api.Lease, error) {
	var out api.Lease
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		task, err := s.loadExecutionTx(ctx, txn, taskID, true)
		if err != nil {
			return err
		}
		if task.Status != "running" || task.LeaseOwner != workerID || task.TaskEpoch != epoch ||
			task.BindingEpoch != task.TaskEpoch || task.BindingEpoch <= 0 {
			return fmt.Errorf("%w: worker no longer owns the current epoch", api.ErrLeaseLost)
		}
		if task.LeaseExpiresAt.IsZero() || !task.LeaseExpiresAt.After(now) {
			return fmt.Errorf("%w: execution lease expired and cannot renew itself", api.ErrLeaseLost)
		}
		if task.GrantExpiresAt.IsZero() || !task.GrantExpiresAt.After(now) {
			return fmt.Errorf("%w: control grant expired", api.ErrLeaseInvalid)
		}
		newExpiry := now.Add(extend)
		if newExpiry.After(task.GrantExpiresAt) {
			newExpiry = task.GrantExpiresAt
		}
		affected, err := txn.Exec(ctx, `UPDATE tasks SET lease_expires_at = ?, updated_at = ?
 WHERE id = ? AND lease_owner = ? AND control_epoch = ? AND status = 'running'`,
			sqldb.TimeText(newExpiry), sqldb.TimeText(now), taskID, workerID, epoch)
		if err != nil {
			return fmt.Errorf("task/store: renew lease: %w", err)
		}
		if affected == 0 {
			return api.ErrLeaseLost
		}
		task.LeaseExpiresAt = newExpiry
		out = leaseFromTask(task)
		return nil
	})
	if err != nil {
		return api.Lease{}, err
	}
	return out, nil
}

// loadExecutionTx reads the execution row inside a caller transaction. On
// PostgreSQL forUpdate takes a row lock so a fenced check and the following
// conditional write observe one state; SQLite serializes writers itself.
func (s *S) loadExecutionTx(ctx context.Context, txn tx.Tx, taskID string, forUpdate bool) (api.ExecutionTask, error) {
	query := `SELECT ` + executionColumns + `
FROM tasks t JOIN task_control_bindings b ON b.task_id = t.id
 AND b.owner_kind = t.owner_kind AND b.owner_id = t.user_id
 AND b.target_kind = t.target_kind AND b.target_id = t.target_id
 AND b.consumer_kind = t.consumer_kind AND b.grant_id = t.grant_id
WHERE t.id = ?`
	if forUpdate {
		query += sqldb.LockRow(query, sqldb.DialectOf(txn))
	}
	rows, err := txn.Query(ctx, query, taskID)
	if err != nil {
		return api.ExecutionTask{}, fmt.Errorf("task/store: load execution: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.ExecutionTask{}, fmt.Errorf("task/store: load execution: %w", err)
		}
		return api.ExecutionTask{}, api.ErrNotFound
	}
	task, err := scanExecution(rows)
	if err != nil {
		return api.ExecutionTask{}, fmt.Errorf("task/store: load execution: %w", err)
	}
	if err := rows.Err(); err != nil {
		return api.ExecutionTask{}, fmt.Errorf("task/store: load execution: %w", err)
	}
	if err := rows.Close(); err != nil {
		return api.ExecutionTask{}, err
	}
	return task, nil
}

func leaseFromTask(task api.ExecutionTask) api.Lease {
	return api.Lease{
		TaskID: task.TaskID, WorkerID: task.LeaseOwner, UserID: task.UserID,
		BillingOrderID: task.BillingOrderID, ConsumerKind: task.ConsumerKind,
		TargetKind: task.TargetKind, TargetID: task.TargetID, Epoch: task.TaskEpoch,
		ExpiresAt: task.LeaseExpiresAt, GrantExpiresAt: task.GrantExpiresAt,
		AuthorizedMicrocredits: task.AuthorizedMicrocredits,
		CancelRequested:        !task.CancelRequestedAt.IsZero(),
		ProviderCancelStatus:   task.ProviderCancelStatus,
	}
}

// LoadExecution reads the task and its binding for fencing.
func (s *S) LoadExecution(ctx context.Context, taskID string) (api.ExecutionTask, error) {
	rows, err := s.db.Query(ctx, `SELECT `+executionColumns+`
FROM tasks t JOIN task_control_bindings b ON b.task_id = t.id
 AND b.owner_kind = t.owner_kind AND b.owner_id = t.user_id
 AND b.target_kind = t.target_kind AND b.target_id = t.target_id
 AND b.consumer_kind = t.consumer_kind AND b.grant_id = t.grant_id
WHERE t.id = ?`, taskID)
	if err != nil {
		return api.ExecutionTask{}, fmt.Errorf("task/store: load execution: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.ExecutionTask{}, fmt.Errorf("task/store: load execution: %w", err)
		}
		return api.ExecutionTask{}, api.ErrNotFound
	}
	task, err := scanExecution(rows)
	if err != nil {
		return api.ExecutionTask{}, fmt.Errorf("task/store: load execution: %w", err)
	}
	if err := rows.Err(); err != nil {
		return api.ExecutionTask{}, fmt.Errorf("task/store: load execution: %w", err)
	}
	return task, nil
}

// MarkAccepted records provider acceptance under the still-live lease.
func (s *S) MarkAccepted(ctx context.Context, taskID, workerID, providerRequestID string, epoch int64, now time.Time) error {
	affected, err := s.db.Exec(ctx, `UPDATE tasks SET provider_request_id = ?, stage = 'provider_accepted',
 progress = CASE WHEN progress < 20 THEN 20 ELSE progress END, updated_at = ?
 WHERE id = ? AND lease_owner = ? AND control_epoch = ? AND status = 'running'`,
		providerRequestID, sqldb.TimeText(now), taskID, workerID, epoch)
	if err != nil {
		return fmt.Errorf("task/store: mark accepted: %w", err)
	}
	if affected == 0 {
		return api.ErrLeaseLost
	}
	return nil
}

// FinishTask writes a terminal state only for the still-owning epoch.
func (s *S) FinishTask(ctx context.Context, taskID, workerID string, epoch int64, completion api.Completion, now time.Time) error {
	status := strings.ToLower(strings.TrimSpace(completion.Status))
	if status == "cancelled" {
		status = "canceled"
	}
	if status != "succeeded" && status != "failed" && status != "canceled" {
		return fmt.Errorf("%w: terminal status %q is not allowed", api.ErrInvalid, completion.Status)
	}
	resultJSON := completion.ResultJSON
	if strings.TrimSpace(string(resultJSON)) == "" && len(completion.Resources) > 0 {
		encoded, err := json.Marshal(struct {
			Resources []api.TaskResource `json:"resources"`
		}{Resources: completion.Resources})
		if err != nil {
			return err
		}
		resultJSON = json.RawMessage(encoded)
	}
	stage, progressExpr := "failed", "progress"
	errorText := completion.Error
	providerSucceeded := completion.ProviderSucceeded
	resultPersistenceFailed := completion.ResultPersistenceFailed
	switch status {
	case "succeeded":
		stage, progressExpr, errorText = "completed", "100", ""
		providerSucceeded = true
		resultPersistenceFailed = false
	case "canceled":
		stage = "canceled"
	}
	query := `UPDATE tasks SET status = ?, stage = ?, progress = ` + progressExpr + `,
 result_json = ?, error_text = ?, completed_at = ?, lease_owner = '', lease_expires_at = NULL, updated_at = ?,
 provider_succeeded = ?, result_persist_failed = ?,
 delivery_state = 'pending', delivery_attempts = 0, delivery_next_attempt_at = ?, delivery_lease_owner = '',
 delivery_lease_expires_at = NULL, delivery_last_error = '', delivered_at = ''
 WHERE id = ? AND lease_owner = ? AND control_epoch = ? AND status = 'running'`
	nowStamp := sqldb.TimeText(now)
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		affected, err := txn.Exec(ctx, query, status, stage, string(resultJSON), errorText,
			nowStamp, nowStamp, providerSucceeded, resultPersistenceFailed, nowStamp, taskID, workerID, epoch)
		if err != nil {
			return fmt.Errorf("task/store: finish task: %w", err)
		}
		if affected == 0 {
			return api.ErrLeaseLost
		}
		_, attemptNo, err := readTaskEpochAndAttemptTx(ctx, txn, taskID, "finish task")
		if err != nil {
			return err
		}
		if _, err := txn.Exec(ctx, `UPDATE task_attempts
SET status = ?, error_code = '', error_message = ?, finished_at = ?
WHERE task_id = ? AND attempt_no = ? AND lease_epoch = ? AND status = 'running'`,
			status, errorText, nowStamp, taskID, attemptNo, epoch); err != nil {
			return fmt.Errorf("task/store: finish attempt: %w", err)
		}
		return nil
	})
}

// ReleaseLease returns a failed fence to the queue and invalidates the old
// epoch on both rows in one transaction.
func (s *S) ReleaseLease(ctx context.Context, taskID, workerID string, now time.Time) error {
	nowStamp := sqldb.TimeText(now)
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		affected, err := txn.Exec(ctx, `UPDATE tasks SET status = 'queued', stage = 'lease_released',
 lease_owner = '', lease_expires_at = NULL, control_epoch = control_epoch + 1, updated_at = ?
 WHERE id = ? AND lease_owner = ? AND status = 'running'`, nowStamp, taskID, workerID)
		if err != nil {
			return err
		}
		if affected == 0 {
			return nil
		}
		epoch, attemptNo, err := readTaskEpochAndAttemptTx(ctx, txn, taskID, "release lease")
		if err != nil {
			return err
		}
		if _, err := txn.Exec(ctx, `UPDATE task_control_bindings SET epoch = ?, updated_at = ? WHERE task_id = ?`,
			epoch, nowStamp, taskID); err != nil {
			return err
		}
		if _, err := txn.Exec(ctx, `UPDATE task_attempts
SET status = 'released', error_code = '', error_message = '', finished_at = ?
WHERE task_id = ? AND attempt_no = ? AND worker_id = ? AND lease_epoch = ? AND status = 'running'`,
			nowStamp, taskID, attemptNo, workerID, epoch-1); err != nil {
			return fmt.Errorf("task/store: release attempt: %w", err)
		}
		return nil
	})
}

// FinishCanceled moves a queued task, or a running task whose lease has
// already expired, to terminal canceled in one transaction. The conditional
// epoch check is a compare-and-set: if a claim or completion won the race
// first, changed=false and the caller re-reads the durable state. The control
// epoch is bumped on both rows so every pre-existing lease is invalidated.
func (s *S) FinishCanceled(ctx context.Context, taskID string, epoch int64, fromStatus, actor, reason string, now time.Time) (bool, error) {
	if fromStatus != "queued" && fromStatus != "running" {
		return false, fmt.Errorf("%w: cancel source status %q", api.ErrInvalid, fromStatus)
	}
	errorText := strings.TrimSpace(reason)
	if errorText == "" {
		errorText = "canceled by owner"
	}
	nowStamp := sqldb.TimeText(now)
	changed := false
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		affected, err := txn.Exec(ctx, `UPDATE tasks
SET status = 'canceled', stage = 'canceled', completed_at = ?, updated_at = ?,
    error_text = ?, control_epoch = control_epoch + 1, lease_owner = '', lease_expires_at = NULL,
    cancel_requested_at = CASE WHEN cancel_requested_at = '' THEN ? ELSE cancel_requested_at END,
    cancel_reason = CASE WHEN cancel_reason = '' THEN ? ELSE cancel_reason END,
    cancel_requested_by = CASE WHEN cancel_requested_by = '' THEN ? ELSE cancel_requested_by END,
    delivery_state = 'pending', delivery_attempts = 0, delivery_next_attempt_at = ?, delivery_lease_owner = '',
    delivery_lease_expires_at = NULL, delivery_last_error = '', delivered_at = ''
WHERE id = ? AND status = ? AND control_epoch = ?`,
			nowStamp, nowStamp, errorText, nowStamp, errorText, actor, nowStamp, taskID, fromStatus, epoch)
		if err != nil {
			return fmt.Errorf("task/store: finish canceled: %w", err)
		}
		if affected == 0 {
			return nil
		}
		newEpoch, attemptNo, err := readTaskEpochAndAttemptTx(ctx, txn, taskID, "finish canceled")
		if err != nil {
			return err
		}
		if _, err := txn.Exec(ctx, `UPDATE task_control_bindings SET epoch = ?, updated_at = ? WHERE task_id = ?`,
			newEpoch, nowStamp, taskID); err != nil {
			return err
		}
		if fromStatus == "running" {
			if _, err := txn.Exec(ctx, `UPDATE task_attempts
SET status = 'canceled', error_code = '', error_message = ?, finished_at = ?
WHERE task_id = ? AND attempt_no = ? AND lease_epoch = ? AND status = 'running'`,
				errorText, nowStamp, taskID, attemptNo, epoch); err != nil {
				return fmt.Errorf("task/store: cancel attempt: %w", err)
			}
		}
		changed = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return changed, nil
}

func readTaskEpochAndAttemptTx(ctx context.Context, txn tx.Tx, taskID, op string) (int64, int, error) {
	rows, err := txn.Query(ctx, `SELECT control_epoch, attempts FROM tasks WHERE id = ?`, taskID)
	if err != nil {
		return 0, 0, err
	}
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return 0, 0, err
		}
		_ = rows.Close()
		return 0, 0, fmt.Errorf("task/store: %s: task disappeared", op)
	}
	var (
		epoch     int64
		attemptNo int
	)
	if err := rows.Scan(&epoch, &attemptNo); err != nil {
		_ = rows.Close()
		return 0, 0, err
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, 0, err
	}
	if err := rows.Close(); err != nil {
		return 0, 0, err
	}
	return epoch, attemptNo, nil
}

// RequestCancel records the durable cancellation request for a running task
// whose lease is still live. It never writes a terminal state and never moves
// money: the owning worker observes the request through its next lease renewal
// and either stops (fail canceled) or reports the upstream terminal fact.
// When the provider already accepted the task, provider_cancel_status records
// "requested" so the unresolved upstream outcome stays inspectable.
func (s *S) RequestCancel(ctx context.Context, taskID string, epoch int64, actor, reason string, providerAccepted bool, now time.Time) (bool, error) {
	reasonText := strings.TrimSpace(reason)
	if reasonText == "" {
		reasonText = "canceled by owner"
	}
	set := `cancel_requested_at = CASE WHEN cancel_requested_at = '' THEN ? ELSE cancel_requested_at END,
 cancel_reason = CASE WHEN cancel_reason = '' THEN ? ELSE cancel_reason END,
 cancel_requested_by = CASE WHEN cancel_requested_by = '' THEN ? ELSE cancel_requested_by END,
 updated_at = ?`
	args := []any{sqldb.TimeText(now), reasonText, actor, sqldb.TimeText(now)}
	if providerAccepted {
		set += `, provider_cancel_status = CASE WHEN provider_cancel_status = '' THEN 'requested' ELSE provider_cancel_status END`
	}
	args = append(args, taskID, epoch)
	affected, err := s.db.Exec(ctx, `UPDATE tasks SET `+set+`
WHERE id = ? AND control_epoch = ? AND status = 'running'`, args...)
	if err != nil {
		return false, fmt.Errorf("task/store: request cancel: %w", err)
	}
	return affected > 0, nil
}

// LoadRetry returns the persisted retry authorization evidence.
func (s *S) LoadRetry(ctx context.Context, userID, taskID string) (maxCharge int64, maxChargeSet, mediaRecovery bool, billingOrderID string, found bool, err error) {
	rows, err := s.db.Query(ctx, `SELECT i.max_charge_set, i.max_charge_microcredits, t.media_recovery_json, t.billing_order_id
FROM task_idempotency i JOIN tasks t ON t.id = i.task_id WHERE t.id = ? AND t.user_id = ?`, taskID, userID)
	if err != nil {
		return 0, false, false, "", false, fmt.Errorf("task/store: load retry: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return 0, false, false, "", false, fmt.Errorf("task/store: load retry: %w", err)
		}
		return 0, false, false, "", false, nil
	}
	var mediaJSON string
	if err := rows.Scan(&maxChargeSet, &maxCharge, &mediaJSON, &billingOrderID); err != nil {
		return 0, false, false, "", false, fmt.Errorf("task/store: load retry: %w", err)
	}
	if err := rows.Err(); err != nil {
		return 0, false, false, "", false, fmt.Errorf("task/store: load retry: %w", err)
	}
	return maxCharge, maxChargeSet, strings.TrimSpace(mediaJSON) != "", billingOrderID, true, nil
}

// TaskFactForOrder reports the task evidence behind one billing order,
// including the two facts billing's refund rule needs beyond failed/canceled:
// whether the provider call actually succeeded and whether result persistence
// failed.
func (s *S) TaskFactForOrder(ctx context.Context, orderID string) (status string, mediaRestored, providerSucceeded, resultPersistenceFailed, found bool, err error) {
	rows, err := s.db.Query(ctx, `SELECT status, media_recovery_json, provider_succeeded, result_persist_failed
 FROM tasks WHERE billing_order_id = ? LIMIT 1`, orderID)
	if err != nil {
		return "", false, false, false, false, fmt.Errorf("task/store: task fact: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return "", false, false, false, false, fmt.Errorf("task/store: task fact: %w", err)
		}
		return "", false, false, false, false, nil
	}
	var statusRaw, media string
	if err := rows.Scan(&statusRaw, &media, &providerSucceeded, &resultPersistenceFailed); err != nil {
		return "", false, false, false, false, fmt.Errorf("task/store: task fact: %w", err)
	}
	if err := rows.Err(); err != nil {
		return "", false, false, false, false, fmt.Errorf("task/store: task fact: %w", err)
	}
	return statusRaw, strings.TrimSpace(media) != "", providerSucceeded, resultPersistenceFailed, true, nil
}

// LoadRescueFacts reads the owner-scoped rescue eligibility projection. The row
// must belong to userID; a missing or foreign row answers found=false. The
// produced resources are read back from the persisted result envelope, the
// same shape the snapshot read projects.
func (s *S) LoadRescueFacts(ctx context.Context, userID, taskID string) (api.RescueFacts, bool, error) {
	rows, err := s.db.Query(ctx, `SELECT status, billing_order_id, target_kind, target_id, consumer_kind,
 provider_succeeded, result_persist_failed, media_recovery_json, result_json
 FROM tasks WHERE id = ? AND user_id = ?`, taskID, userID)
	if err != nil {
		return api.RescueFacts{}, false, fmt.Errorf("task/store: load rescue facts: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.RescueFacts{}, false, fmt.Errorf("task/store: load rescue facts: %w", err)
		}
		return api.RescueFacts{}, false, nil
	}
	var facts api.RescueFacts
	var mediaJSON, resultJSON string
	if err := rows.Scan(&facts.Status, &facts.OrderID, &facts.TargetKind, &facts.TargetID, &facts.ConsumerKind,
		&facts.ProviderSucceeded, &facts.ResultPersistFailed, &mediaJSON, &resultJSON); err != nil {
		return api.RescueFacts{}, false, fmt.Errorf("task/store: scan rescue facts: %w", err)
	}
	if err := rows.Err(); err != nil {
		return api.RescueFacts{}, false, fmt.Errorf("task/store: load rescue facts: %w", err)
	}
	facts.CheckpointJSON = strings.TrimSpace(mediaJSON)
	if strings.TrimSpace(resultJSON) != "" {
		var envelope struct {
			Resources []api.TaskResource `json:"resources"`
		}
		if err := json.Unmarshal([]byte(resultJSON), &envelope); err == nil && len(envelope.Resources) > 0 {
			facts.Resources = envelope.Resources
		}
	}
	if facts.Resources == nil {
		facts.Resources = []api.TaskResource{}
	}
	return facts, true, nil
}

// SaveRescueCheckpoint persists the manual-attempt gate checkpoint on the
// owner's own row. The guarded update leaves another owner's row untouched;
// a zero matched rows answers ErrNotFound.
func (s *S) SaveRescueCheckpoint(ctx context.Context, userID, taskID, checkpointJSON string, now time.Time) error {
	affected, err := s.db.Exec(ctx, `UPDATE tasks SET media_recovery_json = ?, updated_at = ?
 WHERE id = ? AND user_id = ?`, checkpointJSON, sqldb.TimeText(now), taskID, userID)
	if err != nil {
		return fmt.Errorf("task/store: save rescue checkpoint: %w", err)
	}
	if affected == 0 {
		return api.ErrNotFound
	}
	return nil
}

// ListInFlightByTarget returns every non-terminal (queued/running) task of
// one owner for one target, oldest first. It is deliberately not paged: a
// delete gate must see the complete occupancy set, not a list's first page.
func (s *S) ListInFlightByTarget(ctx context.Context, userID, targetKind, targetID string) ([]api.TaskSnapshot, error) {
	rows, err := s.db.Query(ctx, `SELECT id FROM tasks
 WHERE user_id = ? AND target_kind = ? AND target_id = ? AND status IN ('queued', 'running')
 ORDER BY created_at, id`, userID, targetKind, targetID)
	if err != nil {
		return nil, fmt.Errorf("task/store: list in-flight: %w", err)
	}
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("task/store: list in-flight scan: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("task/store: list in-flight: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("task/store: list in-flight close: %w", err)
	}
	out := make([]api.TaskSnapshot, 0, len(ids))
	for _, id := range ids {
		snapshot, err := s.ReadTask(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("task/store: list in-flight read %s: %w", id, err)
		}
		out = append(out, snapshot)
	}
	return out, nil
}

// ActiveCount returns how many of one owner's tasks are still non-terminal
// (queued or running). The wording matches the legacy active-task ceiling: a
// queued task occupies a slot until it reaches a terminal state, so a completed,
// failed or canceled task frees it. Unbilled control-lease tasks (billing_kind
// 'none', the agent.run control path) are excluded for the same reason the
// legacy count skipped agent-internal operations: an agent run is limited by
// the agent scheduler, and counting its control task against the per-account
// generation ceiling would block the very step that drives the run.
func (s *S) ActiveCount(ctx context.Context, userID string) (int, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return 0, fmt.Errorf("%w: active count requires an owner user id", api.ErrInvalid)
	}
	rows, err := s.db.Query(ctx, `SELECT COUNT(*) FROM tasks
 WHERE user_id = ? AND status IN ('queued', 'running') AND billing_kind <> 'none'`, userID)
	if err != nil {
		return 0, fmt.Errorf("task/store: active count: %w", err)
	}
	defer rows.Close()
	total := 0
	if rows.Next() {
		if err := rows.Scan(&total); err != nil {
			return 0, fmt.Errorf("task/store: scan active count: %w", err)
		}
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("task/store: active count: %w", err)
	}
	return total, nil
}

// AdminTaskCounts returns the platform-wide status buckets of generation
// tasks for the admin overview. Unbilled control-lease tasks (billing_kind
// 'none', the agent.run control path) are excluded the same way ActiveCount
// excludes them: they are internal control work, not generation tasks. The
// five per-status buckets are computed on one row over the same exclusion, so
// their sum equals Total by construction. The read joins no other capability's
// table and writes nothing.
func (s *S) AdminTaskCounts(ctx context.Context) (api.AdminTaskCounts, error) {
	rows, err := s.db.Query(ctx, `SELECT COUNT(*),
	 COUNT(CASE WHEN status = 'queued' THEN 1 END),
	 COUNT(CASE WHEN status = 'running' THEN 1 END),
	 COUNT(CASE WHEN status = 'succeeded' THEN 1 END),
	 COUNT(CASE WHEN status = 'failed' THEN 1 END),
	 COUNT(CASE WHEN status = 'canceled' THEN 1 END)
	FROM tasks WHERE billing_kind <> 'none'`)
	if err != nil {
		return api.AdminTaskCounts{}, fmt.Errorf("task/store: admin counts: %w", err)
	}
	defer rows.Close()
	var out api.AdminTaskCounts
	if rows.Next() {
		if err := rows.Scan(&out.Total, &out.Queued, &out.Running, &out.Succeeded, &out.Failed, &out.Canceled); err != nil {
			return api.AdminTaskCounts{}, fmt.Errorf("task/store: scan admin counts: %w", err)
		}
	}
	if err := rows.Err(); err != nil {
		return api.AdminTaskCounts{}, fmt.Errorf("task/store: admin counts: %w", err)
	}
	return out, nil
}

// ListQueuedTasks returns one page of the current non-terminal (queued/running)
// tasks, global scope, oldest first with the stable id tie-breaker, plus the
// total non-terminal count. It excludes unbilled control-lease tasks the same
// way ActiveCount does. The summary row projection reuses the same
// TaskListItem the owner-scoped list derives; there is no owner predicate and
// no other-capability join here.
func (s *S) ListQueuedTasks(ctx context.Context, query api.AdminQueueQuery) (api.TaskListPage, error) {
	if query.Page < 1 || query.PageSize < 1 || query.PageSize > api.MaxTaskPageSize {
		return api.TaskListPage{}, fmt.Errorf("%w: page must be >= 1 and page_size must be between 1 and %d", api.ErrInvalid, api.MaxTaskPageSize)
	}
	if query.Page-1 > math.MaxInt/query.PageSize {
		return api.TaskListPage{}, fmt.Errorf("%w: page is out of range", api.ErrInvalid)
	}
	where := ` WHERE billing_kind <> 'none' AND status IN ('queued', 'running')`

	countRows, err := s.db.Query(ctx, `SELECT COUNT(*) FROM tasks`+where)
	if err != nil {
		return api.TaskListPage{}, fmt.Errorf("task/store: queued tasks count: %w", err)
	}
	var total int64
	if countRows.Next() {
		if err := countRows.Scan(&total); err != nil {
			_ = countRows.Close()
			return api.TaskListPage{}, fmt.Errorf("task/store: scan queued tasks total: %w", err)
		}
	}
	if err := countRows.Err(); err != nil {
		_ = countRows.Close()
		return api.TaskListPage{}, fmt.Errorf("task/store: queued tasks count: %w", err)
	}
	if err := countRows.Close(); err != nil {
		return api.TaskListPage{}, fmt.Errorf("task/store: queued tasks count close: %w", err)
	}

	rows, err := s.db.Query(ctx, `SELECT id, type, capability, operation, consumer_kind, target_kind, target_id,
	 workbench_kind, application, business_ref, logical_model_id, model, status, stage, progress, attempts,
	 error_text, COALESCE(cancel_requested_at, ''), provider_cancel_status, authorized_charge_microcredits,
	 result_json, created_at, updated_at, COALESCE(completed_at, '')
	FROM tasks`+where+` ORDER BY created_at ASC, id ASC LIMIT ? OFFSET ?`,
		query.PageSize, (query.Page-1)*query.PageSize)
	if err != nil {
		return api.TaskListPage{}, fmt.Errorf("task/store: queued tasks: %w", err)
	}
	defer rows.Close()
	items := make([]api.TaskListItem, 0, query.PageSize)
	for rows.Next() {
		item, err := scanTaskListItem(rows)
		if err != nil {
			return api.TaskListPage{}, fmt.Errorf("task/store: scan queued task item: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return api.TaskListPage{}, fmt.Errorf("task/store: queued tasks: %w", err)
	}
	return api.TaskListPage{Items: items, Total: total, Page: query.Page, PageSize: query.PageSize}, nil
}

// ListTasks returns one owner-scoped page of task summaries matching the
// normalized query, newest first with the stable id tie-breaker, plus the
// total matching count for that owner. Canvas scope must already be resolved
// to target kind/id by the caller: the store never guesses a scope and always
// ANDs the owner predicate. Every filter value is a bound parameter and the
// only interpolated SQL is the fixed column-name whitelist below.
func (s *S) ListTasks(ctx context.Context, userID string, query api.TaskListQuery) (api.TaskListPage, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return api.TaskListPage{}, fmt.Errorf("%w: list tasks requires an owner user id", api.ErrInvalid)
	}
	if strings.TrimSpace(query.CanvasID) != "" {
		return api.TaskListPage{}, fmt.Errorf("%w: canvas scope must be resolved to target kind and id before the store", api.ErrInvalid)
	}
	if query.Page < 1 || query.PageSize < 1 || query.PageSize > api.MaxTaskPageSize {
		return api.TaskListPage{}, fmt.Errorf("%w: page must be >= 1 and page_size must be between 1 and %d", api.ErrInvalid, api.MaxTaskPageSize)
	}
	if query.Page-1 > math.MaxInt/query.PageSize {
		return api.TaskListPage{}, fmt.Errorf("%w: page is out of range", api.ErrInvalid)
	}
	where := ` WHERE user_id = ?`
	args := []any{userID}
	addFilter := func(column, value string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		where += ` AND ` + column + ` = ?`
		args = append(args, value)
	}
	addFilter("status", query.Status)
	addFilter("target_kind", query.TargetKind)
	addFilter("target_id", query.TargetID)
	addFilter("consumer_kind", query.ConsumerKind)
	addFilter("type", query.Type)
	addFilter("capability", query.Capability)
	addFilter("logical_model_id", query.LogicalModelID)
	addFilter("model", query.Model)
	if keyword := strings.TrimSpace(query.Keyword); keyword != "" {
		like := "%" + sqldb.EscapeLike(keyword) + "%"
		where += ` AND (input_json LIKE ? ESCAPE '\' OR model LIKE ? ESCAPE '\' OR logical_model_id LIKE ? ESCAPE '\' OR type LIKE ? ESCAPE '\' OR capability LIKE ? ESCAPE '\' OR operation LIKE ? ESCAPE '\' OR target_id LIKE ? ESCAPE '\' OR business_ref LIKE ? ESCAPE '\')`
		for range 8 {
			args = append(args, like)
		}
	}

	countRows, err := s.db.Query(ctx, `SELECT COUNT(*) FROM tasks`+where, args...)
	if err != nil {
		return api.TaskListPage{}, fmt.Errorf("task/store: list tasks count: %w", err)
	}
	var total int64
	if countRows.Next() {
		if err := countRows.Scan(&total); err != nil {
			_ = countRows.Close()
			return api.TaskListPage{}, fmt.Errorf("task/store: scan task list total: %w", err)
		}
	}
	if err := countRows.Err(); err != nil {
		_ = countRows.Close()
		return api.TaskListPage{}, fmt.Errorf("task/store: list tasks count: %w", err)
	}
	if err := countRows.Close(); err != nil {
		return api.TaskListPage{}, fmt.Errorf("task/store: list tasks count close: %w", err)
	}

	listArgs := make([]any, 0, len(args)+2)
	listArgs = append(listArgs, args...)
	listArgs = append(listArgs, query.PageSize, (query.Page-1)*query.PageSize)
	rows, err := s.db.Query(ctx, `SELECT id, type, capability, operation, consumer_kind, target_kind, target_id,
 workbench_kind, application, business_ref, logical_model_id, model, status, stage, progress, attempts,
 error_text, COALESCE(cancel_requested_at, ''), provider_cancel_status, authorized_charge_microcredits,
 result_json, created_at, updated_at, COALESCE(completed_at, '')
FROM tasks`+where+` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`, listArgs...)
	if err != nil {
		return api.TaskListPage{}, fmt.Errorf("task/store: list tasks: %w", err)
	}
	defer rows.Close()
	items := make([]api.TaskListItem, 0, query.PageSize)
	for rows.Next() {
		item, err := scanTaskListItem(rows)
		if err != nil {
			return api.TaskListPage{}, fmt.Errorf("task/store: scan task list item: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return api.TaskListPage{}, fmt.Errorf("task/store: list tasks: %w", err)
	}
	return api.TaskListPage{Items: items, Total: total, Page: query.Page, PageSize: query.PageSize}, nil
}

// scanTaskListItem reads one summary row. The result envelope contributes only
// its resource list (the same shape the snapshot read exposes); a missing or
// non-envelope result leaves Resources as an empty slice rather than failing
// the whole listing.
func scanTaskListItem(scanner interface{ Scan(...any) error }) (api.TaskListItem, error) {
	var (
		item                                          api.TaskListItem
		cancelRaw, resultJSON, createdRaw, updatedRaw string
		completedRaw                                  string
	)
	if err := scanner.Scan(&item.ID, &item.Type, &item.Capability, &item.Operation, &item.ConsumerKind,
		&item.TargetKind, &item.TargetID, &item.WorkbenchKind, &item.Application, &item.BusinessRef,
		&item.LogicalModelID, &item.Model, &item.Status, &item.Stage, &item.Progress, &item.Attempts,
		&item.Error, &cancelRaw, &item.ProviderCancelStatus, &item.AuthorizedMicrocredits,
		&resultJSON, &createdRaw, &updatedRaw, &completedRaw); err != nil {
		return api.TaskListItem{}, err
	}
	var err error
	cancelAt, err := sqldb.ParseTimeText(cancelRaw)
	if err != nil {
		return api.TaskListItem{}, err
	}
	item.CancelRequested = !cancelAt.IsZero()
	item.Resources = []api.TaskResource{}
	if strings.TrimSpace(resultJSON) != "" {
		var envelope struct {
			Resources []api.TaskResource `json:"resources"`
		}
		if err := json.Unmarshal([]byte(resultJSON), &envelope); err == nil && len(envelope.Resources) > 0 {
			item.Resources = envelope.Resources
		}
	}
	if item.CreatedAt, err = sqldb.ParseTimeText(createdRaw); err != nil {
		return api.TaskListItem{}, err
	}
	if item.UpdatedAt, err = sqldb.ParseTimeText(updatedRaw); err != nil {
		return api.TaskListItem{}, err
	}
	if item.CompletedAt, err = sqldb.ParseTimeText(completedRaw); err != nil {
		return api.TaskListItem{}, err
	}
	return item, nil
}

// ListTaskLogs returns one page of one task's durable run log, newest first
// with the stable id tie-breaker, plus the total row count for that task. It
// does not check task ownership: the log facade verifies the authenticated
// principal owns the task before calling it, the same owner-scoped read
// pattern as ReadTask. Every filter value is a bound parameter.
func (s *S) ListTaskLogs(ctx context.Context, taskID string, query api.TaskLogQuery) (api.TaskLogPage, error) {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return api.TaskLogPage{}, fmt.Errorf("%w: list task logs requires a task id", api.ErrInvalid)
	}
	if query.Page < 1 || query.PageSize < 1 || query.PageSize > api.MaxTaskLogPageSize {
		return api.TaskLogPage{}, fmt.Errorf("%w: page must be >= 1 and page_size must be between 1 and %d",
			api.ErrInvalid, api.MaxTaskLogPageSize)
	}
	if query.Page-1 > math.MaxInt/query.PageSize {
		return api.TaskLogPage{}, fmt.Errorf("%w: page is out of range", api.ErrInvalid)
	}
	countRows, err := s.db.Query(ctx, `SELECT COUNT(*) FROM task_logs WHERE task_id = ?`, taskID)
	if err != nil {
		return api.TaskLogPage{}, fmt.Errorf("task/store: list task logs count: %w", err)
	}
	var total int64
	if countRows.Next() {
		if err := countRows.Scan(&total); err != nil {
			_ = countRows.Close()
			return api.TaskLogPage{}, fmt.Errorf("task/store: scan task log total: %w", err)
		}
	}
	if err := countRows.Err(); err != nil {
		_ = countRows.Close()
		return api.TaskLogPage{}, fmt.Errorf("task/store: list task logs count: %w", err)
	}
	if err := countRows.Close(); err != nil {
		return api.TaskLogPage{}, fmt.Errorf("task/store: list task logs count close: %w", err)
	}

	rows, err := s.db.Query(ctx, `SELECT id, level, message, payload_json, created_at
FROM task_logs WHERE task_id = ? ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`,
		taskID, query.PageSize, (query.Page-1)*query.PageSize)
	if err != nil {
		return api.TaskLogPage{}, fmt.Errorf("task/store: list task logs: %w", err)
	}
	defer rows.Close()
	items := make([]api.TaskLogEntry, 0, query.PageSize)
	for rows.Next() {
		var (
			entry                  api.TaskLogEntry
			payloadRaw, createdRaw string
		)
		if err := rows.Scan(&entry.ID, &entry.Level, &entry.Message, &payloadRaw, &createdRaw); err != nil {
			return api.TaskLogPage{}, fmt.Errorf("task/store: scan task log: %w", err)
		}
		if entry.CreatedAt, err = sqldb.ParseTimeText(createdRaw); err != nil {
			return api.TaskLogPage{}, fmt.Errorf("task/store: parse task log time: %w", err)
		}
		// payload_json is diagnostic detail, not the log's identity: expose it
		// only when it is real JSON, and never fail the whole page on a legacy
		// malformed payload.
		if payload := strings.TrimSpace(payloadRaw); payload != "" && payload != "{}" && payload != "null" && json.Valid([]byte(payload)) {
			entry.Payload = json.RawMessage(payload)
		}
		items = append(items, entry)
	}
	if err := rows.Err(); err != nil {
		return api.TaskLogPage{}, fmt.Errorf("task/store: list task logs: %w", err)
	}
	return api.TaskLogPage{Items: items, Total: total, Page: query.Page, PageSize: query.PageSize}, nil
}

// ListDueDeliveries returns pending terminal-result deliveries whose lease is
// free or expired and whose next attempt is due. Delivery rows live on the
// task row itself; the terminal write enqueues them in the same transaction.
func (s *S) ListDueDeliveries(ctx context.Context, now time.Time, limit int) ([]api.TaskSnapshot, error) {
	if limit <= 0 {
		limit = 10
	}
	dialect := sqldb.DialectOf(s.db)
	nowStamp := sqldb.TimeText(now)
	rows, err := s.db.Query(ctx, `SELECT id FROM tasks
 WHERE delivery_state = 'pending'
   AND (delivery_lease_expires_at IS NULL OR delivery_lease_expires_at = '' OR `+sqldb.TimeBefore("delivery_lease_expires_at", dialect)+`)
   AND (delivery_next_attempt_at = '' OR NOT (`+sqldb.TimeAfter("delivery_next_attempt_at", dialect)+`))
 ORDER BY delivery_next_attempt_at, id LIMIT ?`, nowStamp, nowStamp, limit)
	if err != nil {
		return nil, fmt.Errorf("task/store: list due deliveries: %w", err)
	}
	ids := make([]string, 0, limit)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("task/store: list due deliveries scan: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("task/store: list due deliveries: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("task/store: list due deliveries close: %w", err)
	}
	out := make([]api.TaskSnapshot, 0, len(ids))
	for _, id := range ids {
		snapshot, err := s.ReadTask(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("task/store: list due deliveries read %s: %w", id, err)
		}
		out = append(out, snapshot)
	}
	return out, nil
}

// ClaimDelivery takes the delivery lease for one pending task. A lost lease or
// another dispatcher holding it answers false; there is no double delivery
// claim without an expiry.
func (s *S) ClaimDelivery(ctx context.Context, taskID, workerID string, now time.Time, lease time.Duration) (bool, error) {
	dialect := sqldb.DialectOf(s.db)
	nowStamp := sqldb.TimeText(now)
	affected, err := s.db.Exec(ctx, `UPDATE tasks
SET delivery_lease_owner = ?, delivery_lease_expires_at = ?, updated_at = ?
WHERE id = ? AND delivery_state = 'pending'
  AND (delivery_lease_expires_at IS NULL OR delivery_lease_expires_at = '' OR `+sqldb.TimeBefore("delivery_lease_expires_at", dialect)+`)`,
		workerID, sqldb.TimeText(now.Add(lease)), nowStamp, taskID, nowStamp)
	if err != nil {
		return false, fmt.Errorf("task/store: claim delivery: %w", err)
	}
	return affected > 0, nil
}

// MarkDelivered completes one delivery lease exactly once. Repeated calls or a
// stale lease change nothing (false).
func (s *S) MarkDelivered(ctx context.Context, taskID, workerID string, now time.Time) (bool, error) {
	affected, err := s.db.Exec(ctx, `UPDATE tasks
SET delivery_state = 'delivered', delivered_at = ?, delivery_lease_owner = '',
    delivery_lease_expires_at = NULL, delivery_last_error = '', updated_at = ?
WHERE id = ? AND delivery_lease_owner = ? AND delivery_state = 'pending'`,
		sqldb.TimeText(now), sqldb.TimeText(now), taskID, workerID)
	if err != nil {
		return false, fmt.Errorf("task/store: mark delivered: %w", err)
	}
	return affected > 0, nil
}

// RecordDeliveryFailure releases the delivery lease, counts the attempt and
// schedules the next due time. At the configured attempt ceiling the state
// becomes "failed" so an unknown consumer or a permanently failing sink stays
// inspectable instead of retrying forever.
func (s *S) RecordDeliveryFailure(ctx context.Context, taskID, workerID, state, lastError string, next, now time.Time) (bool, error) {
	affected, err := s.db.Exec(ctx, `UPDATE tasks
SET delivery_state = ?, delivery_attempts = delivery_attempts + 1, delivery_next_attempt_at = ?,
    delivery_last_error = ?, delivery_lease_owner = '', delivery_lease_expires_at = NULL, updated_at = ?
WHERE id = ? AND delivery_lease_owner = ? AND delivery_state = 'pending'`,
		state, sqldb.TimeText(next), lastError, sqldb.TimeText(now), taskID, workerID)
	if err != nil {
		return false, fmt.Errorf("task/store: record delivery failure: %w", err)
	}
	return affected > 0, nil
}

// LoadRecoveryRequest returns one persisted recovery request by its key hash.
// found is false when no row exists; an empty result is never a not-found error.
func (s *S) LoadRecoveryRequest(ctx context.Context, keyHash string) (api.RecoveryRecord, bool, error) {
	rows, err := s.db.Query(ctx, `SELECT id, idempotency_key, key_hash, fingerprint, task_id, actor,
 decision, amount_microcredits, reason, status, result_json, created_at, updated_at
FROM task_recovery_requests WHERE key_hash = ?`, keyHash)
	if err != nil {
		return api.RecoveryRecord{}, false, fmt.Errorf("task/store: load recovery request: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.RecoveryRecord{}, false, fmt.Errorf("task/store: load recovery request: %w", err)
		}
		return api.RecoveryRecord{}, false, nil
	}
	var rec api.RecoveryRecord
	var createdRaw, updatedRaw, resultRaw string
	if err := rows.Scan(&rec.ID, &rec.IdempotencyKey, &rec.KeyHash, &rec.Fingerprint, &rec.TaskID, &rec.Actor,
		&rec.Decision, &rec.AmountMicrocredits, &rec.Reason, &rec.Status, &resultRaw, &createdRaw, &updatedRaw); err != nil {
		return api.RecoveryRecord{}, false, fmt.Errorf("task/store: scan recovery request: %w", err)
	}
	rec.ResultJSON = json.RawMessage(resultRaw)
	if err := rows.Err(); err != nil {
		return api.RecoveryRecord{}, false, fmt.Errorf("task/store: load recovery request: %w", err)
	}
	if rec.CreatedAt, err = sqldb.ParseTimeText(createdRaw); err != nil {
		return api.RecoveryRecord{}, false, err
	}
	if rec.UpdatedAt, err = sqldb.ParseTimeText(updatedRaw); err != nil {
		return api.RecoveryRecord{}, false, err
	}
	return rec, true, nil
}

// InsertRecoveryPending persists a fresh recovery request as pending. A unique
// key-hash conflict answers conflict=true (the caller replays or reports a
// fingerprint conflict); every other write error is classified unavailable.
func (s *S) InsertRecoveryPending(ctx context.Context, rec api.RecoveryRecord) (bool, error) {
	if strings.TrimSpace(rec.ID) == "" || strings.TrimSpace(rec.KeyHash) == "" ||
		strings.TrimSpace(rec.Fingerprint) == "" || strings.TrimSpace(rec.TaskID) == "" {
		return false, fmt.Errorf("%w: recovery request id, key hash, fingerprint and task id are required", api.ErrInvalid)
	}
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		_, err := txn.Exec(ctx, `INSERT INTO task_recovery_requests
(id, idempotency_key, key_hash, fingerprint, task_id, actor, decision, amount_microcredits, reason,
 status, result_json, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			rec.ID, rec.IdempotencyKey, rec.KeyHash, rec.Fingerprint, rec.TaskID, rec.Actor,
			rec.Decision, rec.AmountMicrocredits, rec.Reason, rec.Status, string(rec.ResultJSON),
			sqldb.TimeText(rec.CreatedAt), sqldb.TimeText(rec.UpdatedAt))
		return err
	})
	if err != nil {
		if sqldb.IsUniqueViolation(err) {
			return true, nil
		}
		return false, fmt.Errorf("task/store: insert recovery request: %w", err)
	}
	return false, nil
}

// MarkRecoveryRecovered records the durable recovered outcome and its result JSON.
func (s *S) MarkRecoveryRecovered(ctx context.Context, keyHash, resultJSON string, now time.Time) error {
	_, err := s.db.Exec(ctx, `UPDATE task_recovery_requests
SET status = 'recovered', result_json = ?, updated_at = ? WHERE key_hash = ?`,
		resultJSON, sqldb.TimeText(now), keyHash)
	if err != nil {
		return fmt.Errorf("task/store: mark recovery recovered: %w", err)
	}
	return nil
}

// MarkRecoveryFailed records the recovery failure so a later retry under the
// same idempotency key does not repeat the billing decision or salvage.
func (s *S) MarkRecoveryFailed(ctx context.Context, keyHash, errText string, now time.Time) error {
	_, err := s.db.Exec(ctx, `UPDATE task_recovery_requests
SET status = 'failed', reason = reason, result_json = ?, updated_at = ? WHERE key_hash = ?`,
		errText, sqldb.TimeText(now), keyHash)
	if err != nil {
		return fmt.Errorf("task/store: mark recovery failed: %w", err)
	}
	return nil
}

// CompleteRecovered seals a failed task as succeeded with the salvaged resource
// registered by the assets seam. The guarded UPDATE migrates only failed rows; a
// canceled, running or otherwise moved task leaves moved=false and skips then.
// The previous error text is cleared and the delivery state is reset for the
// consumer sinks.
func (s *S) CompleteRecovered(ctx context.Context, taskID, actor string, resource api.TaskResource, now time.Time, then func(tx.Tx) error) (bool, error) {
	resultJSON, err := json.Marshal(struct {
		Resources []api.TaskResource `json:"resources"`
	}{Resources: []api.TaskResource{resource}})
	if err != nil {
		return false, err
	}
	moved := false
	err = s.db.Atomic(ctx, func(txn tx.Tx) error {
		affected, err := txn.Exec(ctx, `UPDATE tasks SET
 status = 'succeeded', stage = 'completed', progress = 100, result_json = ?,
 error_text = '', completed_at = ?, lease_owner = '', lease_expires_at = NULL,
 provider_succeeded = 1, result_persist_failed = 0,
 delivery_state = 'pending', delivery_attempts = 0, delivery_next_attempt_at = ?,
 delivery_lease_owner = '', delivery_lease_expires_at = NULL, delivery_last_error = '', delivered_at = '',
 updated_at = ?
 WHERE id = ? AND status = 'failed'`,
			string(resultJSON), sqldb.TimeText(now), sqldb.TimeText(now), sqldb.TimeText(now), taskID)
		if err != nil {
			return fmt.Errorf("task/store: complete recovered: %w", err)
		}
		if affected == 0 {
			return nil
		}
		if then != nil {
			if err := then(txn); err != nil {
				return err
			}
		}
		moved = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return moved, nil
}

// ClaimRecovery takes the administrator query-upstream recovery lease on a
// failed task. The guarded UPDATE migrates only failed rows whose previous
// recovery lease is free or expired; claimed is false when a concurrent
// recovery holds the lease or the task moved out of failed. It reuses the
// existing worker lease columns; the worker claim only touches queued/running
// rows, so the two leases never collide.
func (s *S) ClaimRecovery(ctx context.Context, taskID, owner string, now time.Time, lease time.Duration) (bool, error) {
	if strings.TrimSpace(taskID) == "" || strings.TrimSpace(owner) == "" {
		return false, fmt.Errorf("%w: recovery claim requires task id and owner", api.ErrInvalid)
	}
	dialect := sqldb.DialectOf(s.db)
	nowStamp := sqldb.TimeText(now)
	affected, err := s.db.Exec(ctx, `UPDATE tasks SET lease_owner = ?, lease_expires_at = ?, updated_at = ?
WHERE id = ? AND status = 'failed'
  AND (lease_owner = '' OR lease_expires_at IS NULL OR lease_expires_at = '' OR `+sqldb.TimeBefore("lease_expires_at", dialect)+`)`,
		owner, sqldb.TimeText(now.Add(lease)), nowStamp, taskID, nowStamp)
	if err != nil {
		return false, fmt.Errorf("task/store: claim recovery: %w", err)
	}
	return affected > 0, nil
}

// ReleaseRecoveryLease clears the recovery lease only while owner still holds
// it; a stale or foreign owner leaves the lease untouched.
func (s *S) ReleaseRecoveryLease(ctx context.Context, taskID, owner string) error {
	_, err := s.db.Exec(ctx, `UPDATE tasks SET lease_owner = '', lease_expires_at = NULL, updated_at = ?
WHERE id = ? AND lease_owner = ?`, sqldb.TimeText(s.now().UTC()), taskID, owner)
	if err != nil {
		return fmt.Errorf("task/store: release recovery lease: %w", err)
	}
	return nil
}

// RequeueForRecovery moves a terminal failed/canceled task back to queued under a
// fresh epoch, resets lease and delivery state, and runs then(txn) inside the
// same transaction (the audit write). moved is false when the task state was
// not recoverable; then is skipped in that case. The previous result and
// media facts are left intact for inspection.
func (s *S) RequeueForRecovery(ctx context.Context, taskID, actor string, now time.Time, then func(tx.Tx) error) (bool, error) {
	moved := false
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		affected, err := txn.Exec(ctx, `UPDATE tasks SET
 status = 'queued', stage = 'recovery', progress = 0, error_text = '', completed_at = NULL,
 lease_owner = '', lease_expires_at = NULL, control_epoch = control_epoch + 1,
 cancel_requested_at = '', cancel_reason = '', cancel_requested_by = '', provider_cancel_status = '',
 delivery_state = 'pending', delivery_attempts = 0, delivery_next_attempt_at = '',
 delivery_lease_owner = '', delivery_lease_expires_at = NULL, delivery_last_error = '', delivered_at = '',
 updated_at = ?
 WHERE id = ? AND status IN ('failed', 'canceled')`,
			sqldb.TimeText(now), taskID)
		if err != nil {
			return fmt.Errorf("task/store: requeue for recovery: %w", err)
		}
		if affected == 0 {
			return nil
		}
		rows, err := txn.Query(ctx, `SELECT control_epoch FROM tasks WHERE id = ?`, taskID)
		if err != nil {
			return err
		}
		var newEpoch int64
		if rows.Next() {
			if err := rows.Scan(&newEpoch); err != nil {
				_ = rows.Close()
				return err
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if _, err := txn.Exec(ctx, `UPDATE task_control_bindings SET epoch = ?, updated_at = ? WHERE task_id = ?`,
			newEpoch, sqldb.TimeText(now), taskID); err != nil {
			return err
		}
		if then != nil {
			if err := then(txn); err != nil {
				return err
			}
		}
		moved = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return moved, nil
}
