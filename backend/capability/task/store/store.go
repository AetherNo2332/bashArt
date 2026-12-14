// Package store is the SQL adapter of capability/task. It owns the single
// atomic submission transaction and every fenced conditional write.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"bashart/backend/capability/task/api"
)

// Dialect selects qmark versus numbered placeholders.
type Dialect string

const (
	Postgres Dialect = "postgres"
	SQLite   Dialect = "sqlite"
)

// ReserveRequest is the task's narrow billing reservation input. Assembly
// adapts it to billing's ReserveRequest and runs it on the same *sql.Tx.
type ReserveRequest struct {
	UserID                  string
	Capability              string
	IdempotencyKey          string
	Microcredits            int64
	ChargeLimitSet          bool
	ChargeLimitMicrocredits int64
	MultiplierBPS           int64
}

// ReserveTx is implemented in assembly using the billing order facade bound to
// the supplied transaction. The transaction token stays in store/assembly.
type ReserveTx interface {
	Reserve(ctx context.Context, tx *sql.Tx, request ReserveRequest) (orderID string, err error)
}

// Deps is the task store's complete dependency statement.
type Deps struct {
	DB      *sql.DB
	Dialect Dialect
	Now     func() time.Time
	NewID   func() (string, error)
	Reserve ReserveTx
}

// S is the task SQL store.
type S struct {
	db      *sql.DB
	dialect Dialect
	now     func() time.Time
	newID   func() (string, error)
	reserve ReserveTx
}

// New validates the store dependencies.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, errors.New("task/store: DB is required")
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, errors.New("task/store: Now and NewID are required")
	}
	if deps.Reserve == nil {
		return nil, errors.New("task/store: Reserve transaction port is required")
	}
	if deps.Dialect == "" {
		deps.Dialect = Postgres
	}
	if deps.Dialect != Postgres && deps.Dialect != SQLite {
		return nil, errors.New("task/store: dialect must be postgres or sqlite")
	}
	return &S{db: deps.DB, dialect: deps.Dialect, now: deps.Now, newID: deps.NewID, reserve: deps.Reserve}, nil
}

func (s *S) sql(statement string) string { return rebind(statement, string(s.dialect)) }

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
	rows, err := s.db.QueryContext(ctx, s.sql(`SELECT i.fingerprint, i.task_id, t.billing_order_id, t.status
FROM task_idempotency i JOIN tasks t ON t.id = i.task_id WHERE i.key_hash = ?`), keyHash)
	if err != nil {
		return api.Handle{}, false, fmt.Errorf("task/store: check idempotency: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return api.Handle{}, false, rows.Err()
	}
	var storedFingerprint, taskID, orderID, status string
	if err := rows.Scan(&storedFingerprint, &taskID, &orderID, &status); err != nil {
		return api.Handle{}, false, fmt.Errorf("task/store: scan idempotency: %w", err)
	}
	if err := rows.Err(); err != nil {
		return api.Handle{}, false, err
	}
	if storedFingerprint != fingerprint {
		return api.Handle{}, false, api.ErrFingerprintMismatch
	}
	return api.Handle{TaskID: taskID, OrderID: orderID, Status: status, Replayed: true}, true, nil
}

// Submit runs Reserve + task + control binding + idempotency in one transaction.
func (s *S) Submit(ctx context.Context, draft api.Draft) (api.Handle, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return api.Handle{}, false, fmt.Errorf("task/store: begin submit: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	// Re-check inside the transaction: two concurrent submissions can both miss
	// the early CheckIdempotency and only one may commit a new task.
	var storedFingerprint, existingTaskID, existingOrderID, existingStatus string
	err = tx.QueryRowContext(ctx, s.sql(`SELECT i.fingerprint, i.task_id, t.billing_order_id, t.status
FROM task_idempotency i JOIN tasks t ON t.id = i.task_id WHERE i.key_hash = ?`), draft.KeyHash).
		Scan(&storedFingerprint, &existingTaskID, &existingOrderID, &existingStatus)
	if err == nil {
		if storedFingerprint != draft.Fingerprint {
			return api.Handle{}, false, api.ErrFingerprintMismatch
		}
		if err := tx.Commit(); err != nil {
			return api.Handle{}, false, err
		}
		committed = true
		return api.Handle{TaskID: existingTaskID, OrderID: existingOrderID, Status: existingStatus, Replayed: true}, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return api.Handle{}, false, fmt.Errorf("task/store: submit idempotency read: %w", err)
	}

	orderID, err := s.reserve.Reserve(ctx, tx, ReserveRequest{
		UserID: draft.Principal.UserID, Capability: draft.Prepared.Capability,
		IdempotencyKey: "task:" + draft.TaskID, Microcredits: draft.Prepared.ChargeMicrocredits,
		ChargeLimitSet: true, ChargeLimitMicrocredits: draft.Prepared.ChargeMicrocredits,
		MultiplierBPS: draft.Prepared.MultiplierBPS,
	})
	if err != nil {
		return api.Handle{}, false, err
	}
	if strings.TrimSpace(orderID) == "" {
		return api.Handle{}, false, fmt.Errorf("%w: reserve returned an empty order id", api.ErrBillingUnavailable)
	}
	now := draft.Now.UTC()
	if now.IsZero() {
		now = s.now().UTC()
	}
	capabilities, err := json.Marshal(draft.Principal.Capabilities)
	if err != nil || len(draft.Principal.Capabilities) == 0 {
		capabilities = []byte(`["write"]`)
	}
	if _, err := tx.ExecContext(ctx, s.sql(`INSERT INTO tasks
(id, owner_kind, user_id, target_kind, target_id, consumer_kind, grant_id, grant_subject, control_epoch,
 workbench_kind, application, business_ref, authorized_charge_microcredits, type, capability, model, protocol,
 status, stage, progress, operation, logical_model_id, logical_model_revision_id, route_id, channel_model_id,
 channel_id, route_run, billing_order_id, provider_request_id, provider_cancel_status, media_recovery_json,
 input_json, plan_json, result_json, error_text, poll_state_json, lease_owner, lease_expires_at, attempts,
 created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?, ?, ?, ?, ?, ?, 'queued', 'queued', 0, ?, ?, ?, ?, ?, ?, 0, ?, '', '', '',
 ?, ?, '', '', '', '', NULL, 0, ?, ?)`),
		draft.TaskID, draft.Principal.OwnerKind, draft.Principal.UserID,
		draft.Submission.Target.Kind, draft.Submission.Target.ID, draft.Submission.ConsumerKind,
		draft.Grant.ID, "user:"+draft.Principal.UserID,
		draft.Submission.WorkbenchKind, draft.Submission.Application, draft.Submission.BusinessRef,
		draft.Prepared.ChargeMicrocredits, draft.Prepared.TaskType, draft.Prepared.Capability,
		draft.Prepared.Model, draft.Prepared.Protocol, draft.Prepared.Operation,
		draft.Prepared.LogicalModelID, draft.Prepared.LogicalModelRevisionID, draft.Prepared.RouteID,
		draft.Prepared.ChannelModelID, draft.Prepared.ChannelID, orderID,
		draft.Prepared.InputJSON, draft.Prepared.PlanJSON, stamp(now), stamp(now)); err != nil {
		// A unique race is resolved after rollback by re-reading the winner.
		rollbackErr := tx.Rollback()
		committed = true
		_ = rollbackErr
		if handle, ok, checkErr := s.CheckIdempotency(ctx, draft.KeyHash, draft.Fingerprint); checkErr != nil {
			return api.Handle{}, false, checkErr
		} else if ok {
			return handle, true, nil
		}
		return api.Handle{}, false, fmt.Errorf("task/store: insert task: %w", err)
	}
	if _, err := tx.ExecContext(ctx, s.sql(`INSERT INTO task_control_bindings
(task_id, owner_kind, owner_id, target_kind, target_id, consumer_kind, grant_id, grant_subject,
 capabilities_json, epoch, grant_expires_at, idempotency_key_hash, resolution_version, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, 1, ?, ?)`),
		draft.TaskID, draft.Principal.OwnerKind, draft.Principal.UserID,
		draft.Submission.Target.Kind, draft.Submission.Target.ID, draft.Submission.ConsumerKind,
		draft.Grant.ID, "user:"+draft.Principal.UserID, string(capabilities),
		stamp(draft.Grant.ExpiresAt), draft.KeyHash, stamp(now), stamp(now)); err != nil {
		return api.Handle{}, false, fmt.Errorf("task/store: insert binding: %w", err)
	}
	idempotencyID, err := s.newID()
	if err != nil {
		return api.Handle{}, false, err
	}
	if _, err := tx.ExecContext(ctx, s.sql(`INSERT INTO task_idempotency
(id, key_hash, fingerprint, task_id, owner_kind, owner_id, consumer_kind, target_kind, target_id,
 actor, client_id, operation_id, application, business_ref, max_charge_set, max_charge_microcredits, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`),
		idempotencyID, draft.KeyHash, draft.Fingerprint, draft.TaskID,
		draft.Principal.OwnerKind, draft.Principal.UserID, draft.Submission.ConsumerKind,
		draft.Submission.Target.Kind, draft.Submission.Target.ID, draft.Principal.Actor,
		draft.Submission.ClientID, draft.Submission.OperationID, draft.Submission.Application,
		draft.Submission.BusinessRef, true, draft.Prepared.ChargeMicrocredits, stamp(now)); err != nil {
		return api.Handle{}, false, fmt.Errorf("task/store: insert idempotency: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return api.Handle{}, false, fmt.Errorf("task/store: commit submit: %w", err)
	}
	committed = true
	return api.Handle{TaskID: draft.TaskID, OrderID: orderID, Status: "queued"}, false, nil
}

// ReadTask returns the durable task projection; the view facade joins billing.
func (s *S) ReadTask(ctx context.Context, taskID string) (api.TaskSnapshot, error) {
	row := s.db.QueryRowContext(ctx, s.sql(`SELECT id, user_id, type, consumer_kind, target_kind, target_id,
 workbench_kind, application, business_ref, status, stage, progress, attempts, provider_request_id,
 error_text, result_json, billing_order_id, created_at, updated_at, COALESCE(completed_at, '')
FROM tasks WHERE id = ?`), taskID)
	var (
		snap                                   api.TaskSnapshot
		progress, attempts                     int
		providerRequestID, errText, resultJSON string
		createdRaw, updatedRaw, completedRaw   string
	)
	if err := row.Scan(&snap.ID, &snap.UserID, &snap.Type, &snap.ConsumerKind, &snap.TargetKind,
		&snap.TargetID, &snap.WorkbenchKind, &snap.Application, &snap.BusinessRef,
		&snap.Execution.Status, &snap.Execution.Stage, &progress, &attempts, &providerRequestID,
		&errText, &resultJSON, &snap.Billing.OrderID, &createdRaw, &updatedRaw, &completedRaw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return api.TaskSnapshot{}, api.ErrNotFound
		}
		return api.TaskSnapshot{}, fmt.Errorf("task/store: read task: %w", err)
	}
	snap.Execution.Progress = progress
	snap.Execution.Attempts = attempts
	snap.Execution.ProviderRequestID = providerRequestID
	snap.Execution.Error = errText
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
	var err error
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
 t.input_json, t.plan_json, t.billing_order_id, t.provider_request_id, t.consumer_kind, t.target_kind,
 t.target_id, t.grant_id, b.grant_subject, b.capabilities_json, b.grant_expires_at, b.epoch,
 t.control_epoch, t.lease_owner, COALESCE(t.lease_expires_at, ''), t.status, t.stage, t.attempts,
 t.authorized_charge_microcredits`

func scanExecution(scanner interface{ Scan(...any) error }) (api.ExecutionTask, error) {
	var (
		task                       api.ExecutionTask
		grantExpires, leaseExpires string
	)
	if err := scanner.Scan(&task.TaskID, &task.UserID, &task.OwnerKind, &task.Capability,
		&task.Operation, &task.Model, &task.Protocol, &task.ChannelID, &task.InputJSON, &task.PlanJSON,
		&task.BillingOrderID, &task.ProviderRequestID, &task.ConsumerKind, &task.TargetKind,
		&task.TargetID, &task.GrantID, &task.GrantSubject, &task.CapabilitiesJSON, &grantExpires,
		&task.BindingEpoch, &task.TaskEpoch, &task.LeaseOwner, &leaseExpires, &task.Status,
		&task.Stage, &task.Attempts, &task.AuthorizedMicrocredits); err != nil {
		return api.ExecutionTask{}, err
	}
	var err error
	if task.GrantExpiresAt, err = parseStamp(grantExpires); err != nil {
		return api.ExecutionTask{}, err
	}
	if task.LeaseExpiresAt, err = parseStamp(leaseExpires); err != nil {
		return api.ExecutionTask{}, err
	}
	return task, nil
}

// ClaimNext claims a queued task or reclaims one expired running lease. The
// query is deliberately joined to the binding table: a task without a binding
// is never claimable and there is no legacy unbound path.
func (s *S) ClaimNext(ctx context.Context, workerID string, now time.Time, lease time.Duration) (api.Claim, bool, error) {
	for attempt := 0; attempt < 6; attempt++ {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return api.Claim{}, false, err
		}
		rows, err := tx.QueryContext(ctx, s.sql(`SELECT `+executionColumns+`
FROM tasks t JOIN task_control_bindings b ON b.task_id = t.id
 AND b.owner_kind = t.owner_kind AND b.owner_id = t.user_id
 AND b.target_kind = t.target_kind AND b.target_id = t.target_id
 AND b.consumer_kind = t.consumer_kind AND b.grant_id = t.grant_id
WHERE t.status = 'queued' OR (t.status = 'running' AND t.lease_expires_at IS NOT NULL)
ORDER BY t.created_at LIMIT 50`))
		if err != nil {
			_ = tx.Rollback()
			return api.Claim{}, false, err
		}
		var chosen *api.ExecutionTask
		for rows.Next() {
			task, scanErr := scanExecution(rows)
			if scanErr != nil {
				_ = rows.Close()
				_ = tx.Rollback()
				return api.Claim{}, false, scanErr
			}
			if task.Status == "running" && !task.LeaseExpiresAt.Before(now) {
				continue
			}
			if task.BindingEpoch != task.TaskEpoch || task.BindingEpoch <= 0 {
				continue
			}
			if !task.GrantExpiresAt.After(now) || task.OwnerKind != "user" || strings.TrimSpace(task.BillingOrderID) == "" {
				continue
			}
			copy := task
			chosen = &copy
			break
		}
		_ = rows.Close()
		if chosen == nil {
			_ = tx.Rollback()
			return api.Claim{}, false, nil
		}
		newEpoch := chosen.TaskEpoch + 1
		newExpiry := now.Add(lease)
		res, err := tx.ExecContext(ctx, s.sql(`UPDATE tasks SET status = 'running', stage = 'claimed',
 lease_owner = ?, lease_expires_at = ?, control_epoch = ?, attempts = attempts + 1, updated_at = ?
 WHERE id = ? AND control_epoch = ? AND status = ?`),
			workerID, stamp(newExpiry), newEpoch, stamp(now), chosen.TaskID, chosen.TaskEpoch, chosen.Status)
		if err != nil {
			_ = tx.Rollback()
			return api.Claim{}, false, err
		}
		affected, _ := res.RowsAffected()
		if affected == 0 {
			_ = tx.Rollback()
			continue
		}
		if _, err := tx.ExecContext(ctx, s.sql(`UPDATE task_control_bindings SET epoch = ?, updated_at = ? WHERE task_id = ?`),
			newEpoch, stamp(now), chosen.TaskID); err != nil {
			_ = tx.Rollback()
			return api.Claim{}, false, err
		}
		if err := tx.Commit(); err != nil {
			return api.Claim{}, false, err
		}
		updated := *chosen
		updated.TaskEpoch = newEpoch
		updated.BindingEpoch = newEpoch
		updated.LeaseOwner = workerID
		updated.LeaseExpiresAt = newExpiry
		updated.Status = "running"
		updated.Stage = "claimed"
		updated.Attempts++
		claim := api.Claim{Task: updated, Lease: leaseFromTask(updated)}
		return claim, true, nil
	}
	return api.Claim{}, false, nil
}

func leaseFromTask(task api.ExecutionTask) api.Lease {
	return api.Lease{
		TaskID: task.TaskID, WorkerID: task.LeaseOwner, UserID: task.UserID,
		BillingOrderID: task.BillingOrderID, ConsumerKind: task.ConsumerKind,
		TargetKind: task.TargetKind, TargetID: task.TargetID, Epoch: task.TaskEpoch,
		ExpiresAt: task.LeaseExpiresAt, GrantExpiresAt: task.GrantExpiresAt,
		AuthorizedMicrocredits: task.AuthorizedMicrocredits,
	}
}

// LoadExecution reads the task and its binding for fencing.
func (s *S) LoadExecution(ctx context.Context, taskID string) (api.ExecutionTask, error) {
	row := s.db.QueryRowContext(ctx, s.sql(`SELECT `+executionColumns+`
FROM tasks t JOIN task_control_bindings b ON b.task_id = t.id
 AND b.owner_kind = t.owner_kind AND b.owner_id = t.user_id
 AND b.target_kind = t.target_kind AND b.target_id = t.target_id
 AND b.consumer_kind = t.consumer_kind AND b.grant_id = t.grant_id
WHERE t.id = ?`), taskID)
	task, err := scanExecution(row)
	if errors.Is(err, sql.ErrNoRows) {
		return api.ExecutionTask{}, api.ErrNotFound
	}
	if err != nil {
		return api.ExecutionTask{}, fmt.Errorf("task/store: load execution: %w", err)
	}
	return task, nil
}

// MarkAccepted records provider acceptance under the still-live lease.
func (s *S) MarkAccepted(ctx context.Context, taskID, workerID, providerRequestID string, epoch int64, now time.Time) error {
	result, err := s.db.ExecContext(ctx, s.sql(`UPDATE tasks SET provider_request_id = ?, stage = 'provider_accepted',
 progress = CASE WHEN progress < 20 THEN 20 ELSE progress END, updated_at = ?
 WHERE id = ? AND lease_owner = ? AND control_epoch = ? AND status = 'running'`),
		providerRequestID, stamp(now), taskID, workerID, epoch)
	if err != nil {
		return fmt.Errorf("task/store: mark accepted: %w", err)
	}
	affected, _ := result.RowsAffected()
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
	switch status {
	case "succeeded":
		stage, progressExpr, errorText = "completed", "100", ""
	case "canceled":
		stage = "canceled"
	}
	query := `UPDATE tasks SET status = ?, stage = ?, progress = ` + progressExpr + `,
 result_json = ?, error_text = ?, completed_at = ?, lease_owner = '', lease_expires_at = NULL, updated_at = ?
 WHERE id = ? AND lease_owner = ? AND control_epoch = ? AND status = 'running'`
	result, err := s.db.ExecContext(ctx, s.sql(query), status, stage, resultJSON, errorText,
		stamp(now), stamp(now), taskID, workerID, epoch)
	if err != nil {
		return fmt.Errorf("task/store: finish task: %w", err)
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		return api.ErrLeaseLost
	}
	return nil
}

// ReleaseLease returns a failed fence to the queue and invalidates the old
// epoch on both rows in one transaction.
func (s *S) ReleaseLease(ctx context.Context, taskID, workerID string, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, s.sql(`UPDATE tasks SET status = 'queued', stage = 'lease_released',
 lease_owner = '', lease_expires_at = NULL, control_epoch = control_epoch + 1, updated_at = ?
 WHERE id = ? AND lease_owner = ? AND status = 'running'`), stamp(now), taskID, workerID)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return nil
	}
	var epoch int64
	if err := tx.QueryRowContext(ctx, s.sql(`SELECT control_epoch FROM tasks WHERE id = ?`), taskID).Scan(&epoch); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, s.sql(`UPDATE task_control_bindings SET epoch = ?, updated_at = ? WHERE task_id = ?`),
		epoch, stamp(now), taskID); err != nil {
		return err
	}
	return tx.Commit()
}

// LoadRetry returns the persisted retry authorization evidence.
func (s *S) LoadRetry(ctx context.Context, userID, taskID string) (maxCharge int64, maxChargeSet, mediaRecovery bool, billingOrderID string, found bool, err error) {
	row := s.db.QueryRowContext(ctx, s.sql(`SELECT i.max_charge_set, i.max_charge_microcredits, t.media_recovery_json, t.billing_order_id
FROM task_idempotency i JOIN tasks t ON t.id = i.task_id WHERE t.id = ? AND t.user_id = ?`), taskID, userID)
	var mediaJSON string
	if scanErr := row.Scan(&maxChargeSet, &maxCharge, &mediaJSON, &billingOrderID); scanErr != nil {
		if errors.Is(scanErr, sql.ErrNoRows) {
			return 0, false, false, "", false, nil
		}
		return 0, false, false, "", false, fmt.Errorf("task/store: load retry: %w", scanErr)
	}
	return maxCharge, maxChargeSet, strings.TrimSpace(mediaJSON) != "", billingOrderID, true, nil
}

// TaskFactForOrder reports the task evidence behind one billing order.
func (s *S) TaskFactForOrder(ctx context.Context, orderID string) (status string, mediaRestored, found bool, err error) {
	row := s.db.QueryRowContext(ctx, s.sql(`SELECT status, media_recovery_json FROM tasks WHERE billing_order_id = ? LIMIT 1`), orderID)
	var media string
	if scanErr := row.Scan(&status, &media); scanErr != nil {
		if errors.Is(scanErr, sql.ErrNoRows) {
			return "", false, false, nil
		}
		return "", false, false, fmt.Errorf("task/store: task fact: %w", scanErr)
	}
	return status, strings.TrimSpace(media) != "", true, nil
}

// rebind converts qmark placeholders for PostgreSQL; literals stay untouched.
func rebind(statement, dialect string) string {
	if dialect != string(Postgres) || strings.Contains(statement, "$1") {
		return statement
	}
	var out strings.Builder
	var (
		index          int
		single, double bool
	)
	for i := 0; i < len(statement); i++ {
		ch := statement[i]
		switch {
		case single:
			out.WriteByte(ch)
			if ch == '\'' {
				if i+1 < len(statement) && statement[i+1] == '\'' {
					out.WriteByte(statement[i+1])
					i++
					continue
				}
				single = false
			}
		case double:
			out.WriteByte(ch)
			if ch == '"' {
				if i+1 < len(statement) && statement[i+1] == '"' {
					out.WriteByte(statement[i+1])
					i++
					continue
				}
				double = false
			}
		case ch == '\'':
			single = true
			out.WriteByte(ch)
		case ch == '"':
			double = true
			out.WriteByte(ch)
		case ch == '?':
			index++
			out.WriteByte('$')
			out.WriteString(strconv.Itoa(index))
		default:
			out.WriteByte(ch)
		}
	}
	return out.String()
}
