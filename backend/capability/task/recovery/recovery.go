// axis: task.recovery | root: T

// Package recovery owns the administrator manual recovery / rescue axis: a
// terminal failed or canceled task can be re-run through an explicit billing
// decision (restore_charge / waive) under a persisted idempotency key. Billing
// keeps the ledger and decision boundary, assets keeps the salvage and storage
// rules; this package only sequences the recovery, audits the action and
// requeues the task through the existing retry/epoch machinery.
package recovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"bashart/backend/capability/task/api"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/id"
	"bashart/backend/foundation/tx"
)

// store is the minimal task-owned persistence seam. It is declared locally so
// the axis can be faked in tests without naming an api/deps.go port (G3): the
// concrete dependency is the task store, injected by the module.
type store interface {
	ReadTask(ctx context.Context, taskID string) (api.TaskSnapshot, error)
	LoadRecoveryRequest(ctx context.Context, keyHash string) (api.RecoveryRecord, bool, error)
	InsertRecoveryPending(ctx context.Context, rec api.RecoveryRecord) (conflict bool, err error)
	MarkRecoveryRecovered(ctx context.Context, keyHash, resultJSON string, now time.Time) error
	MarkRecoveryFailed(ctx context.Context, keyHash, errText string, now time.Time) error
	RequeueForRecovery(ctx context.Context, taskID, actor string, now time.Time, then func(tx.Tx) error) (bool, error)
}

// decision is the narrow billing seam for the two administrator decisions on a
// refunded order. Calls are idempotent on referenceKey; the task side never
// recomputes a price. The amount uses billing's fixed microcredit caliber.
type decision interface {
	RestoreCharge(ctx context.Context, orderID, actor string, amountMicrocredits big.Int, reason, referenceKey string) error
	Waive(ctx context.Context, orderID, actor, reason, referenceKey string) error
}

// salvage is the narrow assets seam that re-seals the produced media back into
// object storage and registers the resulting resources.
type salvage interface {
	Salvage(ctx context.Context, req api.SalvageRequest) (api.SalvageResult, error)
}

// auditSink is the governance write seam. It is optional: a nil sink leaves
// the audit write out, the business outcome still commits.
type auditSink interface {
	AppendTx(ctx context.Context, txn tx.Tx, entry auditmodel.Entry) error
}

// Deps is the recovery axis's complete dependency statement. Store, Now and
// NewID are required; Decision, Salvage and Audit may be nil, in which case a
// call that needs the missing port fails closed with a classified unavailable
// error instead of acting on a missing dependency.
type Deps struct {
	Store    store
	Decision decision
	Salvage  salvage
	Audit    auditSink
	Now      func() time.Time
	NewID    func() (string, error)
}

// T is the stateless facade of the administrator recovery axis. Its only fields
// are immutable port references, so every method is safe for concurrent use.
type T struct {
	store    store
	decision decision
	salvage  salvage
	audit    auditSink
	now      func() time.Time
	newID    func() (string, error)
}

// New validates the required dependencies and freezes them. There is exactly
// one constructor on this capability axis.
func New(deps Deps) (*T, error) {
	if deps.Store == nil || deps.Now == nil || deps.NewID == nil {
		return nil, errclass.NewError(errclass.ClassInternal, "task.recovery.wiring", "task recovery: Store, Now and NewID are required")
	}
	return &T{
		store: deps.Store, decision: deps.Decision, salvage: deps.Salvage, audit: deps.Audit,
		now: deps.Now, newID: deps.NewID,
	}, nil
}

// AdminRecoverMedia runs one recovery action: ownership and state validation,
// idempotency check, billing decision, media salvage, requeue and audit. The
// actor resolves from the admin gate and never travels in the request body.
//
// Compensation order: the recovery request row is persisted pending before the
// billing call. If billing succeeded but salvage or requeue failed, the row is
// marked failed; the billing referenceKey is the persisted recovery id, so a
// later billing call under the same reference is idempotent and a retry must
// not double-charge.
func (t *T) AdminRecoverMedia(ctx context.Context, actor string, req api.MediaRecoveryRequest) (api.MediaRecoveryResult, error) {
	actor = strings.TrimSpace(actor)
	if actor == "" {
		return api.MediaRecoveryResult{}, fmt.Errorf("%w: actor is required", api.ErrInvalid)
	}
	taskID := strings.TrimSpace(req.TaskID)
	if taskID == "" {
		return api.MediaRecoveryResult{}, fmt.Errorf("%w: task id is required", api.ErrRecoveryInvalidRequest)
	}
	decision, amount, reason, err := t.validateRequest(req)
	if err != nil {
		return api.MediaRecoveryResult{}, err
	}

	snapshot, err := t.store.ReadTask(ctx, taskID)
	if err != nil {
		if errors.Is(err, api.ErrNotFound) {
			return api.MediaRecoveryResult{}, api.ErrNotFound
		}
		return api.MediaRecoveryResult{}, errclass.Wrap(errclass.ClassUnavailable, "task.store", "task recovery: read task unavailable", err)
	}
	if snapshot.Execution.Status != "failed" && snapshot.Execution.Status != "canceled" {
		return api.MediaRecoveryResult{}, fmt.Errorf("%w: task status %q does not allow recovery", api.ErrRecoveryStateConflict, snapshot.Execution.Status)
	}

	now := t.now().UTC()
	key := strings.TrimSpace(req.IdempotencyKey)
	if key == "" {
		key, err = t.newID()
		if err != nil {
			return api.MediaRecoveryResult{}, fmt.Errorf("task recovery: mint idempotency key: %w", err)
		}
	}
	keyHash := id.HashHex("task.recovery.idem", actor, taskID, key)
	fingerprint := id.HashHex("task.recovery.fp", taskID, decision, fmt.Sprint(amount), reason)

	if existing, found, loadErr := t.store.LoadRecoveryRequest(ctx, keyHash); loadErr != nil {
		return api.MediaRecoveryResult{}, errclass.Wrap(errclass.ClassUnavailable, "task.store", "task recovery: load request unavailable", loadErr)
	} else if found {
		return t.replayExisting(existing, fingerprint)
	}

	recoveryID, err := t.newID()
	if err != nil {
		return api.MediaRecoveryResult{}, fmt.Errorf("task recovery: mint request id: %w", err)
	}
	rec := api.RecoveryRecord{
		ID: recoveryID, IdempotencyKey: key, KeyHash: keyHash, Fingerprint: fingerprint,
		TaskID: taskID, Actor: actor, Decision: decision, AmountMicrocredits: amount,
		Reason: reason, Status: "pending", CreatedAt: now, UpdatedAt: now,
	}
	conflict, insertErr := t.store.InsertRecoveryPending(ctx, rec)
	if insertErr != nil {
		return api.MediaRecoveryResult{}, errclass.Wrap(errclass.ClassUnavailable, "task.store", "task recovery: persist request unavailable", insertErr)
	}
	if conflict {
		if existing, found, loadErr := t.store.LoadRecoveryRequest(ctx, keyHash); loadErr != nil {
			return api.MediaRecoveryResult{}, errclass.Wrap(errclass.ClassUnavailable, "task.store", "task recovery: load request unavailable", loadErr)
		} else if found {
			return t.replayExisting(existing, fingerprint)
		}
	}

	orderID := strings.TrimSpace(snapshot.Billing.OrderID)
	if snapshot.Execution.Unbilled || orderID == "" {
		_ = t.store.MarkRecoveryFailed(ctx, keyHash, "unbilled control task cannot be recovered", now)
		return api.MediaRecoveryResult{}, fmt.Errorf("%w: unbilled control task cannot be recovered", api.ErrRecoveryStateConflict)
	}

	if err := t.applyDecision(ctx, decision, orderID, actor, amount, reason, recoveryID); err != nil {
		_ = t.store.MarkRecoveryFailed(ctx, keyHash, "billing decision failed", now)
		return api.MediaRecoveryResult{}, err
	}

	if err := t.applySalvage(ctx, snapshot, recoveryID); err != nil {
		_ = t.store.MarkRecoveryFailed(ctx, keyHash, "media salvage failed", now)
		return api.MediaRecoveryResult{}, err
	}

	entry := auditmodel.Entry{
		ActorUserID: actor,
		Action:      api.AuditActionMediaRecover,
		TargetType:  api.AuditTargetTypeTask,
		TargetID:    taskID,
		Summary:     "recover task media",
		Reason:      reason,
		Metadata: map[string]string{
			auditmodel.MetadataMethod: "admin",
			"decision":                decision,
		},
	}
	moved, requeueErr := t.store.RequeueForRecovery(ctx, taskID, actor, now, func(txn tx.Tx) error {
		if t.audit == nil {
			return nil
		}
		return t.audit.AppendTx(ctx, txn, entry)
	})
	if requeueErr != nil {
		_ = t.store.MarkRecoveryFailed(ctx, keyHash, "requeue failed", now)
		return api.MediaRecoveryResult{}, errclass.Wrap(errclass.ClassUnavailable, "task.store", "task recovery: requeue unavailable", requeueErr)
	}
	if !moved {
		_ = t.store.MarkRecoveryFailed(ctx, keyHash, "task state changed during recovery", now)
		return api.MediaRecoveryResult{}, fmt.Errorf("%w: task state changed during recovery", api.ErrRecoveryStateConflict)
	}

	result := api.MediaRecoveryResult{TaskID: taskID, OrderID: orderID, Status: "recovered"}
	resultJSON, err := json.Marshal(result)
	if err != nil {
		_ = t.store.MarkRecoveryFailed(ctx, keyHash, "encode result failed", now)
		return api.MediaRecoveryResult{}, fmt.Errorf("%w: encode recovery result", api.ErrInvalid)
	}
	if err := t.store.MarkRecoveryRecovered(ctx, keyHash, string(resultJSON), now); err != nil {
		return api.MediaRecoveryResult{}, errclass.Wrap(errclass.ClassUnavailable, "task.store", "task recovery: persist result unavailable", err)
	}
	return result, nil
}

// RecoverMediaBatch runs up to MaxMediaRecoveryBatchSize recovery actions. The
// batch answers partial success: one failing item never aborts the rest, and
// every item gets a receipt. A structurally invalid batch (empty or over the
// ceiling) is rejected up front with ErrInvalid.
func (t *T) RecoverMediaBatch(ctx context.Context, actor string, req api.MediaRecoveryBatchRequest) (api.MediaRecoveryBatchResult, error) {
	if len(req.Items) == 0 {
		return api.MediaRecoveryBatchResult{}, fmt.Errorf("%w: recovery batch requires at least one item", api.ErrInvalid)
	}
	if len(req.Items) > api.MaxMediaRecoveryBatchSize {
		return api.MediaRecoveryBatchResult{}, fmt.Errorf("%w: recovery batch exceeds %d items", api.ErrInvalid, api.MaxMediaRecoveryBatchSize)
	}
	receipts := make([]api.MediaRecoveryReceipt, 0, len(req.Items))
	for _, item := range req.Items {
		result, err := t.AdminRecoverMedia(ctx, actor, item)
		if err != nil {
			receipts = append(receipts, api.MediaRecoveryReceipt{
				TaskID: strings.TrimSpace(item.TaskID),
				Error:  recoveryErrorCode(err),
			})
			continue
		}
		receipts = append(receipts, api.MediaRecoveryReceipt{TaskID: result.TaskID, Result: &result})
	}
	return api.MediaRecoveryBatchResult{Items: receipts}, nil
}

// validateRequest normalizes and checks the decision, amount and reason.
func (t *T) validateRequest(req api.MediaRecoveryRequest) (decision string, amount int64, reason string, err error) {
	decision = strings.TrimSpace(req.Decision)
	reason = strings.TrimSpace(req.Reason)
	if reason == "" {
		return "", 0, "", fmt.Errorf("%w: recovery reason is required", api.ErrRecoveryInvalidRequest)
	}
	switch decision {
	case api.MediaRecoveryDecisionRestoreCharge:
		if req.AmountMicrocredits <= 0 {
			return "", 0, "", fmt.Errorf("%w: restore_charge requires a positive amount", api.ErrRecoveryInvalidRequest)
		}
		return decision, req.AmountMicrocredits, reason, nil
	case api.MediaRecoveryDecisionWaive:
		return decision, 0, reason, nil
	default:
		return "", 0, "", fmt.Errorf("%w: decision must be restore_charge or waive", api.ErrRecoveryInvalidRequest)
	}
}

// applyDecision runs the billing decision. A nil decision port is classified
// unavailable: the recovery cannot proceed without the ledger's decision.
func (t *T) applyDecision(ctx context.Context, decision, orderID, actor string, amount int64, reason, recoveryID string) error {
	if t.decision == nil {
		return errclass.Wrap(errclass.ClassUnavailable, "task.billing", "task recovery: billing decision port not wired", api.ErrRecoveryUnavailable)
	}
	var err error
	if decision == api.MediaRecoveryDecisionRestoreCharge {
		err = t.decision.RestoreCharge(ctx, orderID, actor, *big.NewInt(amount), reason, recoveryID)
	} else {
		err = t.decision.Waive(ctx, orderID, actor, reason, recoveryID)
	}
	if err != nil {
		return errclass.Wrap(errclass.ClassUnavailable, "task.billing", "task recovery: billing decision failed", err)
	}
	return nil
}

// applySalvage runs the assets salvage. A nil salvage port is classified
// unavailable: the recovered media must be re-sealed before requeue.
func (t *T) applySalvage(ctx context.Context, snapshot api.TaskSnapshot, recoveryID string) error {
	if t.salvage == nil {
		return errclass.Wrap(errclass.ClassUnavailable, "task.assets", "task recovery: assets salvage port not wired", api.ErrRecoveryUnavailable)
	}
	var resourceID string
	if len(snapshot.Resources) > 0 {
		resourceID = snapshot.Resources[0].ID
	}
	if _, err := t.salvage.Salvage(ctx, api.SalvageRequest{
		ResourceID:   resourceID,
		OwnerUserID:  snapshot.UserID,
		Kind:         snapshot.Type,
		ReferenceKey: recoveryID,
	}); err != nil {
		return errclass.Wrap(errclass.ClassUnavailable, "task.assets", "task recovery: media salvage failed", err)
	}
	return nil
}

// replayExisting answers a repeated idempotency key. A matching fingerprint
// replays the stored recovered result; a pending/failed record and a mismatched
// fingerprint are classified conflicts, never a second decision or salvage.
func (t *T) replayExisting(existing api.RecoveryRecord, fingerprint string) (api.MediaRecoveryResult, error) {
	if existing.Fingerprint != fingerprint {
		return api.MediaRecoveryResult{}, fmt.Errorf("%w: idempotency key was reused with a different recovery request", api.ErrRecoveryIdempotencyConflict)
	}
	switch existing.Status {
	case "recovered":
		result := api.MediaRecoveryResult{TaskID: existing.TaskID, Status: "replayed", Replayed: true}
		if strings.TrimSpace(existing.ResultJSON) != "" {
			var stored api.MediaRecoveryResult
			if err := json.Unmarshal([]byte(existing.ResultJSON), &stored); err == nil {
				stored.Replayed = true
				stored.Status = "replayed"
				return stored, nil
			}
		}
		return result, nil
	case "pending":
		return api.MediaRecoveryResult{}, fmt.Errorf("%w: a recovery for this request is already in progress", api.ErrRecoveryStateConflict)
	default:
		return api.MediaRecoveryResult{}, fmt.Errorf("%w: a previous recovery attempt failed; use a new idempotency key", api.ErrRecoveryStateConflict)
	}
}

// recoveryErrorCode maps a classified recovery error to the stable receipt
// code carried in a batch answer.
func recoveryErrorCode(err error) string {
	switch {
	case errors.Is(err, api.ErrRecoveryIdempotencyConflict):
		return "task.recovery_idempotency_conflict"
	case errors.Is(err, api.ErrRecoveryStateConflict):
		return "task.recovery_state_conflict"
	case errors.Is(err, api.ErrNotFound):
		return "task.not_found"
	case errors.Is(err, api.ErrRecoveryInvalidRequest):
		return "task.invalid"
	case errors.Is(err, api.ErrInvalid):
		return "task.invalid"
	case errors.Is(err, api.ErrRecoveryUnavailable):
		return "task.recovery_unavailable"
	default:
		return "task.internal"
	}
}
