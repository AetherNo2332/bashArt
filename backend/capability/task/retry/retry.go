// axis: task.retry | root: T

// Package retry hardens the retry ceiling. A retry without an idempotency row,
// without an explicitly authorized maximum charge, or without a valid billing
// order fails closed. There is no silent nil return in those cases. The same
// package enforces the authorized retry gate: it re-checks the live target owner
// and permission, reads the unified snapshot for the canonical retry action
// and applies the ceiling. It never changes task state or money.
package retry

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	billingapi "bashart/backend/capability/billing/api"
	"bashart/backend/capability/task/api"
	"bashart/backend/foundation/tx"
)

type store interface {
	ReadTask(ctx context.Context, taskID string) (api.TaskSnapshot, error)
	LoadRetry(ctx context.Context, userID, taskID string) (maxCharge int64, maxChargeSet, mediaRecovery bool, billingOrderID string, found bool, err error)
	GetRetryRequest(ctx context.Context, taskID, idempotencyKey string) (api.RequeueResult, bool, error)
	RequeueTx(ctx context.Context, txn tx.Tx, draft api.RequeueDraft) (api.RequeueResult, error)
	RequeueTask(ctx context.Context, draft api.RequeueDraft) (api.RequeueResult, error)
	ListAttempts(ctx context.Context, taskID string) ([]api.AttemptRecord, error)
}

type retryPreparer interface {
	PrepareRetry(ctx context.Context, orderID, taskID, idempotencyKey string, then func(tx.Tx) error) error
}

type wake interface {
	Wake(ctx context.Context, taskID string) error
}

type billing interface {
	Order(ctx context.Context, orderID string) (billingapi.Order, error)
}

type snapshots interface {
	Snapshot(ctx context.Context, principal api.Principal, taskID string) (api.TaskSnapshot, error)
}

type authorizer interface {
	AuthorizeCancel(ctx context.Context, principal api.Principal, target api.Target, consumerKind, capability string) error
}

// identityWriteCapability is the identity permission the retry gate asks for:
// retrying is a write-side control decision on the task target, never the
// task's semantic capability.
const identityWriteCapability = "write"

// Deps is the retry facade's dependency statement. RetryPreparer, Wake and Now
// are optional so standalone callers and existing retry-gate tests stay intact;
// module.go always supplies Wake and Now, and assembly/ may wire RetryPreparer.
type Deps struct {
	Store         store
	Billing       billing
	Snapshots     snapshots
	Authorizer    authorizer
	RetryPreparer retryPreparer
	Wake          wake
	Now           func() time.Time
}

// T is the retry-cap facade.
type T struct {
	store         store
	billing       billing
	snapshots     snapshots
	authorizer    authorizer
	retryPreparer retryPreparer
	wake          wake
	now           func() time.Time
}

// New validates the retry dependencies.
func New(deps Deps) (*T, error) {
	if deps.Store == nil || deps.Billing == nil || deps.Snapshots == nil || deps.Authorizer == nil {
		return nil, fmt.Errorf("%w: retry Store, Billing, Snapshots and Authorizer are required", api.ErrInvalid)
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &T{
		store: deps.Store, billing: deps.Billing, snapshots: deps.Snapshots,
		authorizer: deps.Authorizer, retryPreparer: deps.RetryPreparer,
		wake: deps.Wake, now: now,
	}, nil
}

// ApplyRetryCap returns the approved maximum charge or a classified error.
func (t *T) ApplyRetryCap(ctx context.Context, userID, taskID, orderID string, requestedMicrocredits int64) (int64, error) {
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(taskID) == "" {
		return 0, fmt.Errorf("%w: user_id and task_id are required", api.ErrInvalid)
	}
	if requestedMicrocredits <= 0 {
		return 0, fmt.Errorf("%w: requested retry charge must be positive", api.ErrChargeLimitExceeded)
	}
	maxCharge, maxChargeSet, mediaRecovery, billingOrderID, found, err := t.store.LoadRetry(ctx, userID, taskID)
	if err != nil {
		return 0, err
	}
	if !found {
		return 0, fmt.Errorf("%w: idempotency record is missing", api.ErrRetryCapUnavailable)
	}
	if !maxChargeSet || maxCharge <= 0 {
		return 0, fmt.Errorf("%w: no authorized maximum charge was recorded", api.ErrRetryCapUnavailable)
	}
	if strings.TrimSpace(billingOrderID) == "" {
		return 0, fmt.Errorf("%w: task has no billing order", api.ErrRetryCapUnavailable)
	}
	if strings.TrimSpace(orderID) != "" && orderID != billingOrderID {
		return 0, fmt.Errorf("%w: billing order does not belong to this task", api.ErrRetryCapUnavailable)
	}
	order, err := t.billing.Order(ctx, billingOrderID)
	if err != nil || order.ID == "" || order.ID != billingOrderID || order.UserID != userID {
		return 0, fmt.Errorf("%w: billing order evidence is missing or inconsistent", api.ErrRetryCapUnavailable)
	}
	if order.Status == "refunded" {
		if mediaRecovery {
			// The owner self-service gate carries no billing decision, so it still
			// refuses a refunded task. Recovery is possible only through the
			// administrator recovery axis, which runs an explicit restore_charge /
			// waive decision under a persisted idempotency key.
			return 0, fmt.Errorf("%w: refunded task must be recovered through the administrator recovery axis with an explicit billing decision", api.ErrMediaRecoveryRefunded)
		}
		return 0, fmt.Errorf("%w: refunded billing order is not a valid retry base", api.ErrRetryCapUnavailable)
	}
	// Only an in-flight hold (reserved or running) can back a retry ceiling: a
	// settled order is terminal and an uncertain order is parked for review;
	// neither can be reserved, marked running or settled again, so approving a
	// retry against them would authorize work the current order cannot pay for.
	if order.Status != "reserved" && order.Status != "running" {
		return 0, fmt.Errorf("%w: billing order status %q is not an in-flight retry base", api.ErrRetryCapUnavailable, order.Status)
	}
	if order.ReservedMicrocredits <= 0 {
		return 0, fmt.Errorf("%w: billing order holds no positive reservation", api.ErrRetryCapUnavailable)
	}
	if requestedMicrocredits > maxCharge {
		return 0, fmt.Errorf("%w: requested %d exceeds the recorded cap %d", api.ErrChargeLimitExceeded,
			requestedMicrocredits, maxCharge)
	}
	if order.ChargeLimitSet && requestedMicrocredits > order.ChargeLimitMicrocredits {
		return 0, fmt.Errorf("%w: requested %d exceeds the order charge limit %d", api.ErrChargeLimitExceeded,
			requestedMicrocredits, order.ChargeLimitMicrocredits)
	}
	return maxCharge, nil
}

// Retry is the fail-closed retry authorization gate for one of the caller's
// own tasks. It reads the unified owner-scoped snapshot (a foreign or missing
// task is ErrNotFound), re-checks the consuming domain's live target owner and
// identity write permission, requires the snapshot's canonical retry action
// and applies the existing authorized retry ceiling against the charge
// authorized at submission. A queued/running/succeeded task is ErrConflict; a
// control lease carries no billing order; only an in-flight billing order
// (reserved or running) with a recorded cap and positive hold is a valid retry
// base; refunded, settled and uncertain orders fail closed (a refunded media
// recovery keeps the classified ErrMediaRecoveryRefunded: it can be recovered
// only through the administrator recovery axis with an explicit billing
// decision and persisted idempotency key). Nothing is mutated: no task status,
// epoch, order or money changes in this gate.
func (t *T) Retry(ctx context.Context, principal api.Principal, taskID string) (api.RetryAuthorization, error) {
	if strings.TrimSpace(principal.UserID) == "" || principal.OwnerKind != "user" {
		return api.RetryAuthorization{}, fmt.Errorf("%w: an owner user principal is required", api.ErrInvalid)
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return api.RetryAuthorization{}, fmt.Errorf("%w: task id is required", api.ErrInvalid)
	}
	snapshot, err := t.snapshots.Snapshot(ctx, principal, taskID)
	if err != nil {
		return api.RetryAuthorization{}, err
	}
	if err := t.authorizer.AuthorizeCancel(ctx, principal,
		api.Target{Kind: snapshot.TargetKind, ID: snapshot.TargetID}, snapshot.ConsumerKind, identityWriteCapability); err != nil {
		if errors.Is(err, api.ErrDenied) {
			return api.RetryAuthorization{}, fmt.Errorf("%w: %w", api.ErrDenied, err)
		}
		return api.RetryAuthorization{}, err
	}
	maxCharge, err := t.authorizeRetryCap(ctx, principal.UserID, taskID, snapshot)
	if err != nil {
		return api.RetryAuthorization{}, err
	}
	return api.RetryAuthorization{
		TaskID: taskID, OrderID: snapshot.Billing.OrderID, Status: snapshot.Execution.Status, MaxChargeMicrocredits: maxCharge,
	}, nil
}

// Requeue authorizes the owner, replays an already recorded (task_id,
// idempotency_key) without mutating task state or epoch, otherwise verifies the
// retry action and billing retry cap and atomically transitions failed/canceled
// -> queued while recording task_retry_requests and the next queued
// task_attempts row. When RetryPreparer is wired, billing preparation and the
// task requeue execute inside one transaction.
func (t *T) Requeue(ctx context.Context, principal api.Principal, req api.RequeueRequest) (api.RequeueResult, error) {
	if strings.TrimSpace(principal.UserID) == "" || principal.OwnerKind != "user" {
		return api.RequeueResult{}, fmt.Errorf("%w: an owner user principal is required", api.ErrInvalid)
	}
	taskID := strings.TrimSpace(req.TaskID)
	if taskID == "" {
		return api.RequeueResult{}, fmt.Errorf("%w: task id is required", api.ErrInvalid)
	}
	key := strings.TrimSpace(req.IdempotencyKey)
	if key == "" {
		return api.RequeueResult{}, fmt.Errorf("%w: idempotency_key is required", api.ErrInvalid)
	}
	actor := strings.TrimSpace(req.ActorUserID)
	if actor == "" {
		actor = principal.UserID
	} else if actor != principal.UserID {
		return api.RequeueResult{}, fmt.Errorf("%w: actor_user_id must match authenticated principal", api.ErrDenied)
	}
	snapshot, err := t.snapshots.Snapshot(ctx, principal, taskID)
	if err != nil {
		return api.RequeueResult{}, err
	}
	if err := t.authorizer.AuthorizeCancel(ctx, principal,
		api.Target{Kind: snapshot.TargetKind, ID: snapshot.TargetID}, snapshot.ConsumerKind, identityWriteCapability); err != nil {
		if errors.Is(err, api.ErrDenied) {
			return api.RequeueResult{}, fmt.Errorf("%w: %w", api.ErrDenied, err)
		}
		return api.RequeueResult{}, err
	}
	// Check idempotent replay before state/cap checks so a retried request with
	// the same key still succeeds after the task moved to queued/running/done.
	if existing, found, err := t.store.GetRetryRequest(ctx, taskID, key); err != nil {
		return api.RequeueResult{}, err
	} else if found {
		return existing, nil
	}
	if _, err := t.authorizeRetryCap(ctx, principal.UserID, taskID, snapshot); err != nil {
		return api.RequeueResult{}, err
	}
	draft := api.RequeueDraft{
		TaskID:         taskID,
		UserID:         principal.UserID,
		IdempotencyKey: key,
		ActorUserID:    actor,
		Reason:         strings.TrimSpace(req.Reason),
		Now:            t.now().UTC(),
	}
	var res api.RequeueResult
	if t.retryPreparer != nil {
		err = t.retryPreparer.PrepareRetry(ctx, snapshot.Billing.OrderID, taskID, key, func(txn tx.Tx) error {
			var txErr error
			res, txErr = t.store.RequeueTx(ctx, txn, draft)
			return txErr
		})
	} else {
		res, err = t.store.RequeueTask(ctx, draft)
	}
	if err != nil {
		return api.RequeueResult{}, err
	}
	if !res.Replayed && t.wake != nil {
		_ = t.wake.Wake(ctx, res.TaskID)
	}
	return res, nil
}

// ListAttempts returns the owner-scoped execution attempt history for one task.
// Foreign and missing tasks both answer ErrNotFound.
func (t *T) ListAttempts(ctx context.Context, principal api.Principal, taskID string) ([]api.AttemptRecord, error) {
	if strings.TrimSpace(principal.UserID) == "" || principal.OwnerKind != "user" {
		return nil, fmt.Errorf("%w: an owner user principal is required", api.ErrInvalid)
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return nil, fmt.Errorf("%w: task id is required", api.ErrInvalid)
	}
	snapshot, err := t.store.ReadTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if snapshot.UserID != principal.UserID {
		return nil, api.ErrNotFound
	}
	items, err := t.store.ListAttempts(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if items == nil {
		return []api.AttemptRecord{}, nil
	}
	return items, nil
}

func (t *T) authorizeRetryCap(ctx context.Context, userID, taskID string, snapshot api.TaskSnapshot) (int64, error) {
	action, found := retryAction(snapshot.Actions)
	if !found {
		return 0, fmt.Errorf("%w: task status %q is not retryable", api.ErrConflict, snapshot.Execution.Status)
	}
	if !action.Enabled {
		if snapshot.Execution.Unbilled {
			return 0, fmt.Errorf("%w: control lease carries no billing order", api.ErrRetryCapUnavailable)
		}
		// A disabled retry action still routes through the retry ceiling so a
		// refunded media-recovery task keeps its distinct classified refusal.
		// Approval from the ceiling can never override a disabled action.
		if _, capErr := t.ApplyRetryCap(ctx, userID, taskID, snapshot.Billing.OrderID, snapshot.Billing.Amount); capErr != nil {
			return 0, capErr
		}
		return 0, fmt.Errorf("%w: retry is disabled for this task", api.ErrRetryCapUnavailable)
	}
	return t.ApplyRetryCap(ctx, userID, taskID, snapshot.Billing.OrderID, snapshot.Billing.Amount)
}

// retryAction reads the canonical retry action the unified snapshot advertises.
// The retry gate never re-implements the status/refund/control-lease rules.
func retryAction(actions []api.Action) (api.Action, bool) {
	for _, action := range actions {
		if action.Name == "retry" {
			return action, true
		}
	}
	return api.Action{}, false
}
