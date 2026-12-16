// Package store is the SQL adapter of capability/task. It owns the task
// tables' SQL and every fenced conditional write. The single submission commit
// is owned by the billing reserve transaction: InsertSubmitted only executes
// against the caller's tx.Tx and never opens, commits or rolls back a
// transaction itself.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/task/api"
	"bashart/backend/foundation/sqltext"
	"bashart/backend/foundation/tx"
)

// Dialect selects placeholder numbering. It is the shared pure
// foundation/sqltext vocabulary, aliased here so this store's Deps surface
// keeps its package-local name.
type Dialect = sqltext.Dialect

const (
	Postgres = sqltext.Postgres
	SQLite   = sqltext.SQLite
)

// Deps is the task store's complete dependency statement.
type Deps struct {
	DB      tx.DB
	Dialect Dialect
	Now     func() time.Time
	NewID   func() (string, error)
}

// S is the task SQL store.
type S struct {
	db      tx.DB
	dialect Dialect
	now     func() time.Time
	newID   func() (string, error)
}

// New validates the store dependencies.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, errors.New("task/store: Deps.DB is required")
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, errors.New("task/store: Now and NewID are required")
	}
	dialect := deps.Dialect
	if dialect == "" {
		dialect = Postgres
	}
	if dialect != Postgres && dialect != SQLite {
		return nil, fmt.Errorf("task/store: unsupported dialect %q", dialect)
	}
	return &S{db: deps.DB, dialect: dialect, now: deps.Now, newID: deps.NewID}, nil
}

func (s *S) sql(statement string) string {
	return sqltext.Rebind(statement, string(s.dialect))
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func parseStamp(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}, err
	}
	return t, nil
}

// CheckIdempotency answers a replay without writing anything. A mismatched
// fingerprint is an explicit conflict, never a silent second task.
func (s *S) CheckIdempotency(ctx context.Context, keyHash, fingerprint string) (api.Handle, bool, error) {
	rows, err := s.db.Query(ctx, s.sql(`SELECT i.fingerprint, i.task_id, t.billing_order_id, t.status
FROM task_idempotency i JOIN tasks t ON t.id = i.task_id WHERE i.key_hash = ?`), keyHash)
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
		if strings.TrimSpace(capability) != "" {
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

	if _, err := txn.Exec(ctx, s.sql(`INSERT INTO tasks
(id, owner_kind, user_id, target_kind, target_id, consumer_kind, grant_id, grant_subject, control_epoch,
 workbench_kind, application, business_ref, authorized_charge_microcredits, type, capability, model, protocol,
 status, stage, progress, operation, logical_model_id, logical_model_revision_id, route_id, channel_model_id,
 channel_id, route_run, billing_order_id, billing_kind, provider_request_id, provider_cancel_status, media_recovery_json,
 input_json, plan_json, result_json, error_text, poll_state_json, lease_owner, lease_expires_at, attempts,
 created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?, ?, ?, ?, ?, ?, 'queued', 'queued', 0, ?, ?, ?, ?, ?, ?, 0, ?, ?, '', '', '',
 ?, ?, '', '', '', '', NULL, 0, ?, ?)`),
		draft.TaskID, draft.Principal.OwnerKind, draft.Principal.UserID,
		draft.Submission.Target.Kind, draft.Submission.Target.ID, draft.Submission.ConsumerKind,
		draft.Grant.ID, draft.Grant.Subject,
		draft.Submission.WorkbenchKind, draft.Submission.Application, draft.Submission.BusinessRef,
		authorized, draft.Prepared.TaskType, draft.Prepared.Capability,
		draft.Prepared.Model, draft.Prepared.Protocol, draft.Prepared.Operation,
		draft.Prepared.LogicalModelID, draft.Prepared.LogicalModelRevisionID, draft.Prepared.RouteID,
		draft.Prepared.ChannelModelID, draft.Prepared.ChannelID, orderID, billingKind,
		draft.Prepared.InputJSON, draft.Prepared.PlanJSON, stamp(now), stamp(now)); err != nil {
		return fmt.Errorf("task/store: insert task: %w", err)
	}
	if _, err := txn.Exec(ctx, s.sql(`INSERT INTO task_control_bindings
(task_id, owner_kind, owner_id, target_kind, target_id, consumer_kind, grant_id, grant_subject,
 capabilities_json, epoch, grant_expires_at, idempotency_key_hash, resolution_version, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, 1, ?, ?)`),
		draft.TaskID, draft.Principal.OwnerKind, draft.Principal.UserID,
		draft.Submission.Target.Kind, draft.Submission.Target.ID, draft.Submission.ConsumerKind,
		draft.Grant.ID, draft.Grant.Subject, string(capabilities),
		stamp(draft.Grant.ExpiresAt), draft.KeyHash, stamp(now), stamp(now)); err != nil {
		return fmt.Errorf("task/store: insert binding: %w", err)
	}
	if _, err := txn.Exec(ctx, s.sql(`INSERT INTO task_idempotency
(id, key_hash, fingerprint, task_id, owner_kind, owner_id, consumer_kind, target_kind, target_id,
 actor, client_id, operation_id, application, business_ref, max_charge_set, max_charge_microcredits, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`),
		idempotencyID, draft.KeyHash, draft.Fingerprint, draft.TaskID,
		draft.Principal.OwnerKind, draft.Principal.UserID, draft.Submission.ConsumerKind,
		draft.Submission.Target.Kind, draft.Submission.Target.ID, draft.Principal.Actor,
		draft.Submission.ClientID, draft.Submission.OperationID, draft.Submission.Application,
		draft.Submission.BusinessRef, maxChargeSet, authorized, stamp(now)); err != nil {
		return fmt.Errorf("task/store: insert idempotency: %w", err)
	}
	return nil
}

// ReadTask returns the durable task projection; the view facade joins billing.
func (s *S) ReadTask(ctx context.Context, taskID string) (api.TaskSnapshot, error) {
	rows, err := s.db.Query(ctx, s.sql(`SELECT id, user_id, type, consumer_kind, target_kind, target_id,
 workbench_kind, application, business_ref, status, stage, progress, attempts, provider_request_id,
 error_text, result_json, billing_order_id, billing_kind, created_at, updated_at, COALESCE(completed_at, ''),
 COALESCE(cancel_requested_at, ''), cancel_reason, provider_cancel_status, delivery_state,
 delivery_attempts, delivery_last_error
FROM tasks WHERE id = ?`), taskID)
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
		providerRequestID, errText, resultJSON, billingKind string
		createdRaw, updatedRaw, completedRaw, cancelRaw     string
		deliveryState, deliveryLastError                    string
	)
	if err := rows.Scan(&snap.ID, &snap.UserID, &snap.Type, &snap.ConsumerKind, &snap.TargetKind,
		&snap.TargetID, &snap.WorkbenchKind, &snap.Application, &snap.BusinessRef,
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
	snap.Execution.ProviderRequestID = providerRequestID
	snap.Execution.Error = errText
	snap.Execution.Unbilled = billingKind == "none"
	snap.Execution.DeliveryState = deliveryState
	snap.Execution.DeliveryAttempts = deliveryAttempts
	snap.Execution.DeliveryLastError = deliveryLastError
	if snap.Execution.CancelRequestedAt, err = parseStamp(cancelRaw); err != nil {
		return api.TaskSnapshot{}, err
	}
	snap.Execution.CancelRequested = !snap.Execution.CancelRequestedAt.IsZero()
	if strings.TrimSpace(resultJSON) != "" {
		snap.Result = json.RawMessage(resultJSON)
		var envelope struct {
			Resources []api.Resource `json:"resources"`
		}
		if err := json.Unmarshal([]byte(resultJSON), &envelope); err == nil && len(envelope.Resources) > 0 {
			snap.Resources = envelope.Resources
		}
	}
	if snap.Resources == nil {
		snap.Resources = []api.Resource{}
	}
	if snap.CreatedAt, err = parseStamp(createdRaw); err != nil {
		return api.TaskSnapshot{}, err
	}
	if snap.UpdatedAt, err = parseStamp(updatedRaw); err != nil {
		return api.TaskSnapshot{}, err
	}
	if snap.CompletedAt, err = parseStamp(completedRaw); err != nil {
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
	)
	if err := scanner.Scan(&task.TaskID, &task.UserID, &task.OwnerKind, &task.Capability,
		&task.Operation, &task.Model, &task.Protocol, &task.ChannelID, &task.InputJSON, &task.PlanJSON,
		&task.BillingOrderID, &billingKind, &task.ProviderRequestID, &task.ConsumerKind, &task.TargetKind,
		&task.TargetID, &task.TaskType, &task.BusinessRef, &task.GrantID, &task.GrantSubject, &task.CapabilitiesJSON, &grantExpires,
		&task.BindingEpoch, &task.TaskEpoch, &task.LeaseOwner, &leaseExpires, &task.Status,
		&task.Stage, &task.Attempts, &task.AuthorizedMicrocredits, &cancelRaw, &task.CancelReason,
		&task.ProviderCancelStatus); err != nil {
		return api.ExecutionTask{}, err
	}
	var err error
	if task.GrantExpiresAt, err = parseStamp(grantExpires); err != nil {
		return api.ExecutionTask{}, err
	}
	if task.LeaseExpiresAt, err = parseStamp(leaseExpires); err != nil {
		return api.ExecutionTask{}, err
	}
	if task.CancelRequestedAt, err = parseStamp(cancelRaw); err != nil {
		return api.ExecutionTask{}, err
	}
	task.Unbilled = billingKind == "none"
	return task, nil
}

// errClaimContended is an internal signal that the conditional claim update
// lost a race; the enclosing Atomic rolls back and the loop retries.
var errClaimContended = errors.New("task/store: claim contended")

// timeAfter / timeBefore compare a stored timestamp column with one parameter.
// Timestamps are variable-width RFC3339Nano text ("...00Z" sorts after
// "...00.5Z" as a string), so each dialect parses them with its native
// timestamp function. NULL expiry values never match either comparison.
func (s *S) timeAfter(column string) string {
	if s.dialect == Postgres {
		return "(" + column + ")::timestamptz > (?::timestamptz)"
	}
	return "julianday(" + column + ") > julianday(?)"
}

func (s *S) timeBefore(column string) string {
	if s.dialect == Postgres {
		return "(" + column + ")::timestamptz < (?::timestamptz)"
	}
	return "julianday(" + column + ") < julianday(?)"
}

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
	nowStamp := stamp(now)
	for attempt := 0; attempt < 6; attempt++ {
		var (
			claim   api.Claim
			claimed bool
		)
		err := s.db.Atomic(ctx, func(txn tx.Tx) error {
			query := `SELECT ` + executionColumns + `
FROM tasks t JOIN task_control_bindings b ON b.task_id = t.id
 AND b.owner_kind = t.owner_kind AND b.owner_id = t.user_id
 AND b.target_kind = t.target_kind AND b.target_id = t.target_id
 AND b.consumer_kind = t.consumer_kind AND b.grant_id = t.grant_id
WHERE t.consumer_kind = ?
 AND t.owner_kind = 'user'
 AND (t.billing_kind = 'none' OR t.billing_order_id <> '')
 AND b.epoch = t.control_epoch AND b.epoch > 0
 AND ` + s.timeAfter("b.grant_expires_at") + `
 AND (t.status = 'queued' OR (t.status = 'running' AND t.lease_expires_at IS NOT NULL AND ` + s.timeBefore("t.lease_expires_at") + `))`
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
			rows, err := txn.Query(ctx, s.sql(query), args...)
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
			updateArgs := []any{workerID, stamp(newExpiry), newEpoch, stamp(now), chosen.TaskID, chosen.TaskEpoch, chosen.Status}
			if chosen.Status == "running" {
				update += ` AND lease_expires_at IS NOT NULL AND ` + s.timeBefore("lease_expires_at")
				updateArgs = append(updateArgs, nowStamp)
			}
			affected, err := txn.Exec(ctx, s.sql(update), updateArgs...)
			if err != nil {
				return err
			}
			if affected == 0 {
				return errClaimContended
			}
			if _, err := txn.Exec(ctx, s.sql(`UPDATE task_control_bindings SET epoch = ?, updated_at = ? WHERE task_id = ?`),
				newEpoch, stamp(now), chosen.TaskID); err != nil {
				return err
			}
			updated := *chosen
			updated.TaskEpoch = newEpoch
			updated.BindingEpoch = newEpoch
			updated.LeaseOwner = workerID
			updated.LeaseExpiresAt = newExpiry
			updated.Status = "running"
			updated.Stage = "claimed"
			updated.Attempts++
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
		affected, err := txn.Exec(ctx, s.sql(`UPDATE tasks SET lease_expires_at = ?, updated_at = ?
 WHERE id = ? AND lease_owner = ? AND control_epoch = ? AND status = 'running'`),
			stamp(newExpiry), stamp(now), taskID, workerID, epoch)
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
	query := s.executionSelect(forUpdate)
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

// executionSelect renders the one fenced read. The row lock is dialect-gated:
// PostgreSQL takes FOR UPDATE so the following conditional write observes the
// state the check saw; SQLite has no row locks and must never receive the
// clause (its single writer already serializes transactions).
func (s *S) executionSelect(forUpdate bool) string {
	query := `SELECT ` + executionColumns + `
FROM tasks t JOIN task_control_bindings b ON b.task_id = t.id
 AND b.owner_kind = t.owner_kind AND b.owner_id = t.user_id
 AND b.target_kind = t.target_kind AND b.target_id = t.target_id
 AND b.consumer_kind = t.consumer_kind AND b.grant_id = t.grant_id
WHERE t.id = ?`
	if forUpdate && s.dialect == Postgres {
		query += ` FOR UPDATE`
	}
	return s.sql(query)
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
	rows, err := s.db.Query(ctx, s.sql(`SELECT `+executionColumns+`
FROM tasks t JOIN task_control_bindings b ON b.task_id = t.id
 AND b.owner_kind = t.owner_kind AND b.owner_id = t.user_id
 AND b.target_kind = t.target_kind AND b.target_id = t.target_id
 AND b.consumer_kind = t.consumer_kind AND b.grant_id = t.grant_id
WHERE t.id = ?`), taskID)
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
	affected, err := s.db.Exec(ctx, s.sql(`UPDATE tasks SET provider_request_id = ?, stage = 'provider_accepted',
 progress = CASE WHEN progress < 20 THEN 20 ELSE progress END, updated_at = ?
 WHERE id = ? AND lease_owner = ? AND control_epoch = ? AND status = 'running'`),
		providerRequestID, stamp(now), taskID, workerID, epoch)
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
	if strings.TrimSpace(resultJSON) == "" && len(completion.Resources) > 0 {
		encoded, err := json.Marshal(struct {
			Resources []api.Resource `json:"resources"`
		}{Resources: completion.Resources})
		if err != nil {
			return err
		}
		resultJSON = string(encoded)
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
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		affected, err := txn.Exec(ctx, s.sql(query), status, stage, resultJSON, errorText,
			stamp(now), stamp(now), providerSucceeded, resultPersistenceFailed, stamp(now), taskID, workerID, epoch)
		if err != nil {
			return fmt.Errorf("task/store: finish task: %w", err)
		}
		if affected == 0 {
			return api.ErrLeaseLost
		}
		return nil
	})
}

// ReleaseLease returns a failed fence to the queue and invalidates the old
// epoch on both rows in one transaction.
func (s *S) ReleaseLease(ctx context.Context, taskID, workerID string, now time.Time) error {
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		affected, err := txn.Exec(ctx, s.sql(`UPDATE tasks SET status = 'queued', stage = 'lease_released',
 lease_owner = '', lease_expires_at = NULL, control_epoch = control_epoch + 1, updated_at = ?
 WHERE id = ? AND lease_owner = ? AND status = 'running'`), stamp(now), taskID, workerID)
		if err != nil {
			return err
		}
		if affected == 0 {
			return nil
		}
		rows, err := txn.Query(ctx, s.sql(`SELECT control_epoch FROM tasks WHERE id = ?`), taskID)
		if err != nil {
			return err
		}
		if !rows.Next() {
			if err := rows.Err(); err != nil {
				_ = rows.Close()
				return err
			}
			_ = rows.Close()
			return fmt.Errorf("task/store: release lease: task disappeared")
		}
		var epoch int64
		if err := rows.Scan(&epoch); err != nil {
			_ = rows.Close()
			return err
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if _, err := txn.Exec(ctx, s.sql(`UPDATE task_control_bindings SET epoch = ?, updated_at = ? WHERE task_id = ?`),
			epoch, stamp(now), taskID); err != nil {
			return err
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
	changed := false
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		affected, err := txn.Exec(ctx, s.sql(`UPDATE tasks
SET status = 'canceled', stage = 'canceled', completed_at = ?, updated_at = ?,
    error_text = ?, control_epoch = control_epoch + 1, lease_owner = '', lease_expires_at = NULL,
    cancel_requested_at = CASE WHEN cancel_requested_at = '' THEN ? ELSE cancel_requested_at END,
    cancel_reason = CASE WHEN cancel_reason = '' THEN ? ELSE cancel_reason END,
    cancel_requested_by = CASE WHEN cancel_requested_by = '' THEN ? ELSE cancel_requested_by END,
    delivery_state = 'pending', delivery_attempts = 0, delivery_next_attempt_at = ?, delivery_lease_owner = '',
    delivery_lease_expires_at = NULL, delivery_last_error = '', delivered_at = ''
WHERE id = ? AND status = ? AND control_epoch = ?`),
			stamp(now), stamp(now), errorText, stamp(now), errorText, actor, stamp(now), taskID, fromStatus, epoch)
		if err != nil {
			return fmt.Errorf("task/store: finish canceled: %w", err)
		}
		if affected == 0 {
			return nil
		}
		rows, err := txn.Query(ctx, s.sql(`SELECT control_epoch FROM tasks WHERE id = ?`), taskID)
		if err != nil {
			return err
		}
		if !rows.Next() {
			if err := rows.Err(); err != nil {
				_ = rows.Close()
				return err
			}
			_ = rows.Close()
			return fmt.Errorf("task/store: finish canceled: task disappeared")
		}
		var newEpoch int64
		if err := rows.Scan(&newEpoch); err != nil {
			_ = rows.Close()
			return err
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if _, err := txn.Exec(ctx, s.sql(`UPDATE task_control_bindings SET epoch = ?, updated_at = ? WHERE task_id = ?`),
			newEpoch, stamp(now), taskID); err != nil {
			return err
		}
		changed = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return changed, nil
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
	args := []any{stamp(now), reasonText, actor, stamp(now)}
	if providerAccepted {
		set += `, provider_cancel_status = CASE WHEN provider_cancel_status = '' THEN 'requested' ELSE provider_cancel_status END`
	}
	args = append(args, taskID, epoch)
	affected, err := s.db.Exec(ctx, s.sql(`UPDATE tasks SET `+set+`
WHERE id = ? AND control_epoch = ? AND status = 'running'`), args...)
	if err != nil {
		return false, fmt.Errorf("task/store: request cancel: %w", err)
	}
	return affected > 0, nil
}

// LoadRetry returns the persisted retry authorization evidence.
func (s *S) LoadRetry(ctx context.Context, userID, taskID string) (maxCharge int64, maxChargeSet, mediaRecovery bool, billingOrderID string, found bool, err error) {
	rows, err := s.db.Query(ctx, s.sql(`SELECT i.max_charge_set, i.max_charge_microcredits, t.media_recovery_json, t.billing_order_id
FROM task_idempotency i JOIN tasks t ON t.id = i.task_id WHERE t.id = ? AND t.user_id = ?`), taskID, userID)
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
	rows, err := s.db.Query(ctx, s.sql(`SELECT status, media_recovery_json, provider_succeeded, result_persist_failed
 FROM tasks WHERE billing_order_id = ? LIMIT 1`), orderID)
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

// ListInFlightByTarget returns every non-terminal (queued/running) task of
// one owner for one target, oldest first. It is deliberately not paged: a
// delete gate must see the complete occupancy set, not a list's first page.
func (s *S) ListInFlightByTarget(ctx context.Context, userID, targetKind, targetID string) ([]api.TaskSnapshot, error) {
	rows, err := s.db.Query(ctx, s.sql(`SELECT id FROM tasks
 WHERE user_id = ? AND target_kind = ? AND target_id = ? AND status IN ('queued', 'running')
 ORDER BY created_at, id`), userID, targetKind, targetID)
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

// ListDueDeliveries returns pending terminal-result deliveries whose lease is
// free or expired and whose next attempt is due. Delivery rows live on the
// task row itself; the terminal write enqueues them in the same transaction.
func (s *S) ListDueDeliveries(ctx context.Context, now time.Time, limit int) ([]api.TaskSnapshot, error) {
	if limit <= 0 {
		limit = 10
	}
	nowStamp := stamp(now)
	rows, err := s.db.Query(ctx, s.sql(`SELECT id FROM tasks
 WHERE delivery_state = 'pending'
   AND (delivery_lease_expires_at IS NULL OR delivery_lease_expires_at = '' OR `+s.timeBefore("delivery_lease_expires_at")+`)
   AND (delivery_next_attempt_at = '' OR NOT (`+s.timeAfter("delivery_next_attempt_at")+`))
 ORDER BY delivery_next_attempt_at, id LIMIT ?`), nowStamp, nowStamp, limit)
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
	nowStamp := stamp(now)
	affected, err := s.db.Exec(ctx, s.sql(`UPDATE tasks
SET delivery_lease_owner = ?, delivery_lease_expires_at = ?, updated_at = ?
WHERE id = ? AND delivery_state = 'pending'
  AND (delivery_lease_expires_at IS NULL OR delivery_lease_expires_at = '' OR `+s.timeBefore("delivery_lease_expires_at")+`)`),
		workerID, stamp(now.Add(lease)), nowStamp, taskID, nowStamp)
	if err != nil {
		return false, fmt.Errorf("task/store: claim delivery: %w", err)
	}
	return affected > 0, nil
}

// MarkDelivered completes one delivery lease exactly once. Repeated calls or a
// stale lease change nothing (false).
func (s *S) MarkDelivered(ctx context.Context, taskID, workerID string, now time.Time) (bool, error) {
	affected, err := s.db.Exec(ctx, s.sql(`UPDATE tasks
SET delivery_state = 'delivered', delivered_at = ?, delivery_lease_owner = '',
    delivery_lease_expires_at = NULL, delivery_last_error = '', updated_at = ?
WHERE id = ? AND delivery_lease_owner = ? AND delivery_state = 'pending'`),
		stamp(now), stamp(now), taskID, workerID)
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
	affected, err := s.db.Exec(ctx, s.sql(`UPDATE tasks
SET delivery_state = ?, delivery_attempts = delivery_attempts + 1, delivery_next_attempt_at = ?,
    delivery_last_error = ?, delivery_lease_owner = '', delivery_lease_expires_at = NULL, updated_at = ?
WHERE id = ? AND delivery_lease_owner = ? AND delivery_state = 'pending'`),
		state, stamp(next), lastError, stamp(now), taskID, workerID)
	if err != nil {
		return false, fmt.Errorf("task/store: record delivery failure: %w", err)
	}
	return affected > 0, nil
}

// sqlDB adapts *sql.DB to the neutral store port. It is local by design:
// foundation may not import database/sql, so each store owns this small
// adapter (see backend/ARCHITECTURE.md).
type sqlDB struct{ conn *sql.DB }

// WrapSQL adapts a standard library connection pool to the store port.
func WrapSQL(conn *sql.DB) tx.DB { return &sqlDB{conn: conn} }

func (s *sqlDB) Exec(ctx context.Context, statement string, args ...any) (int64, error) {
	result, err := s.conn.ExecContext(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (s *sqlDB) Query(ctx context.Context, statement string, args ...any) (tx.Rows, error) {
	return s.conn.QueryContext(ctx, statement, args...)
}

// Atomic runs fn inside one transaction: commit only when fn returns nil,
// rollback otherwise. The closure receives the neutral transaction view.
func (s *sqlDB) Atomic(ctx context.Context, fn func(tx.Tx) error) error {
	txn, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(&sqlTx{tx: txn}); err != nil {
		_ = txn.Rollback()
		return err
	}
	return txn.Commit()
}

// sqlTx is the transactional handle satisfied by *sql.Tx.
type sqlTx struct{ tx *sql.Tx }

func (s *sqlTx) Exec(ctx context.Context, statement string, args ...any) (int64, error) {
	result, err := s.tx.ExecContext(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (s *sqlTx) Query(ctx context.Context, statement string, args ...any) (tx.Rows, error) {
	return s.tx.QueryContext(ctx, statement, args...)
}

var (
	_ tx.Tx = (*sqlTx)(nil)
	_ tx.DB = (*sqlDB)(nil)
)
