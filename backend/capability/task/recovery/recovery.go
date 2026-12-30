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
	"strings"
	"time"

	billingapi "bashart/backend/capability/billing/api"
	providerapi "bashart/backend/capability/provider/api"
	"bashart/backend/capability/task/api"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/id"
	outbound "bashart/backend/foundation/outbound"
	"bashart/backend/foundation/tx"
)

// recoverURLWriteTimeout bounds the detached write phase of the recover-by-URL
// action: salvage download, billing decision, task seal and audit must not roll
// back when the inbound request disconnects.
const recoverURLWriteTimeout = 5 * time.Minute

// store is the minimal task-owned persistence seam. It is declared locally so
// the axis can be faked in tests without naming an api/deps.go port (G3): the
// concrete dependency is the task store, injected by the module.
type store interface {
	ReadTask(ctx context.Context, taskID string) (api.TaskSnapshot, error)
	LoadExecution(ctx context.Context, taskID string) (api.ExecutionTask, error)
	LoadRecoveryRequest(ctx context.Context, keyHash string) (api.RecoveryRecord, bool, error)
	InsertRecoveryPending(ctx context.Context, rec api.RecoveryRecord) (conflict bool, err error)
	MarkRecoveryRecovered(ctx context.Context, keyHash, resultJSON string, now time.Time) error
	MarkRecoveryFailed(ctx context.Context, keyHash, errText string, now time.Time) error
	RequeueForRecovery(ctx context.Context, taskID, actor string, now time.Time, then func(tx.Tx) error) (bool, error)
	CompleteRecovered(ctx context.Context, taskID, actor string, resource api.TaskResource, now time.Time, then func(tx.Tx) error) (bool, error)
	ClaimRecovery(ctx context.Context, taskID, owner string, now time.Time, lease time.Duration) (bool, error)
	ReleaseRecoveryLease(ctx context.Context, taskID, owner string) error
}

// decision is the narrow billing seam for the two administrator decisions on a
// refunded order. Calls are idempotent on referenceKey; the task side never
// recomputes a price. The amount is an int64 microcredit value.
type decision interface {
	RestoreCharge(ctx context.Context, orderID, actor string, amountMicrocredits int64, reason, referenceKey string) error
	Waive(ctx context.Context, orderID, actor, reason, referenceKey string) error
}

// orderReader is the narrow billing read seam the query-upstream axis consumes
// to learn whether the task's order was refunded. Billing keeps the status
// fact; the task side never recomputes a price.
type orderReader interface {
	Order(ctx context.Context, orderID string) (billingapi.Order, error)
}

// salvage is the narrow assets seam that re-seals the produced media back into
// object storage and registers the resulting resources.
type salvage interface {
	Salvage(ctx context.Context, req api.TaskSalvageRequest) (api.SalvageResult, error)
}

// upstreamQuery is the narrow provider read seam the query-upstream axis
// consumes: it looks up one upstream job by the frozen task identity. The
// task capability never opens an upstream HTTP connection itself. A nil port
// fails closed with ErrRecoveryUnavailable.
type upstreamQuery interface {
	QueryTask(ctx context.Context, req api.UpstreamQueryRequest) (api.UpstreamQueryResult, error)
}

// auditSink is the governance write seam. It is optional: a nil sink leaves
// the audit write out, the business outcome still commits. AppendTx records
// inside the business transaction; Append records a failure-path entry that
// has no open caller transaction.
type auditSink interface {
	AppendTx(ctx context.Context, txn tx.Tx, entry auditmodel.Entry) error
	Append(ctx context.Context, entry auditmodel.Entry) error
}

// Deps is the recovery axis's complete dependency statement. Store, Now and
// NewID are required; Decision, Salvage, Audit, UpstreamQuery and Order may be
// nil, in which case a call that needs the missing port fails closed with a
// classified unavailable error instead of acting on a missing dependency.
type Deps struct {
	Store         store
	Decision      decision
	Salvage       salvage
	Audit         auditSink
	UpstreamQuery upstreamQuery
	Order         orderReader
	Now           func() time.Time
	NewID         func() (string, error)
}

// T is the stateless facade of the administrator recovery axis. Its only fields
// are immutable port references, so every method is safe for concurrent use.
type T struct {
	store    store
	decision decision
	salvage  salvage
	audit    auditSink
	upstream upstreamQuery
	order    orderReader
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
		upstream: deps.UpstreamQuery, order: deps.Order, now: deps.Now, newID: deps.NewID,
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

// AdminRecoverMediaByURL runs one recover-by-URL action on a failed video task:
// the pasted upstream media URL is copied into object storage through the
// injected salvage seam, the refunded order is closed by the explicit billing
// decision, and the task is sealed succeeded with the registered resource.
// Canceled, running, queued and non-video tasks refuse with a state conflict.
// The task capability never opens an upstream HTTP connection itself.
//
// The write phase runs on a detached context (WithoutCancel + bounded timeout)
// so the salvage download, billing decision, task seal and audit do not roll
// back when the inbound request disconnects. The recovery row is persisted
// pending before the billing call; a later retry under the same reference key
// is idempotent on the billing side.
func (t *T) AdminRecoverMediaByURL(ctx context.Context, actor string, req api.MediaRecoverByURLRequest) (api.MediaRecoverURLResult, error) {
	actor = strings.TrimSpace(actor)
	if actor == "" {
		return api.MediaRecoverURLResult{}, fmt.Errorf("%w: actor is required", api.ErrInvalid)
	}
	taskID := strings.TrimSpace(req.TaskID)

	decision, amount, reason, reqErr := validateRecoveryDecision(req.Decision, req.Reason, req.AmountMicrocredits)
	redactedURL, urlErr := validateMediaURL(req.SourceURL)
	if reqErr != nil || urlErr != nil {
		err := firstRecoveryError(reqErr, urlErr)
		t.recordAuditFailure(ctx, actor, taskID, decision, reason, err, redactedURL)
		return api.MediaRecoverURLResult{}, err
	}

	snapshot, err := t.store.ReadTask(ctx, taskID)
	if err != nil {
		if errors.Is(err, api.ErrNotFound) {
			return api.MediaRecoverURLResult{}, api.ErrNotFound
		}
		return api.MediaRecoverURLResult{}, errclass.Wrap(errclass.ClassUnavailable, "task.store", "task recovery: read task unavailable", err)
	}

	now := t.now().UTC()
	key := strings.TrimSpace(req.IdempotencyKey)
	if key == "" {
		key, err = t.newID()
		if err != nil {
			return api.MediaRecoverURLResult{}, fmt.Errorf("task recovery: mint idempotency key: %w", err)
		}
	}
	keyHash := id.HashHex("task.recover_url.idem", actor, taskID, key)
	urlHash := id.HashHex("task.recover_url.url", strings.TrimSpace(req.SourceURL))
	fingerprint := id.HashHex("task.recover_url.fp", taskID, decision, fmt.Sprint(amount), reason, urlHash)

	// The idempotency lookup runs before the state short path: a reused key
	// with a mismatched fingerprint (different URL / decision) must surface as
	// an idempotency conflict even when the task has already sealed succeeded.
	if existing, found, loadErr := t.store.LoadRecoveryRequest(ctx, keyHash); loadErr != nil {
		return api.MediaRecoverURLResult{}, errclass.Wrap(errclass.ClassUnavailable, "task.store", "task recovery: load request unavailable", loadErr)
	} else if found {
		return t.replayExistingURL(existing, fingerprint)
	}

	// An already succeeded task with no prior recovery record answers the
	// replay shape without a second decision, salvage or task write.
	if snapshot.Execution.Status == "succeeded" {
		return api.MediaRecoverURLResult{
			TaskID: taskID, OrderID: strings.TrimSpace(snapshot.Billing.OrderID),
			Status: "replayed", Replayed: true,
		}, nil
	}
	// The recover-by-URL seam only rescues a failed video task: canceled,
	// running, queued and every other terminal/in-flight state refuse.
	if snapshot.Execution.Status != "failed" {
		stateErr := fmt.Errorf("%w: task status %q does not allow url recovery", api.ErrRecoveryStateConflict, snapshot.Execution.Status)
		t.recordAuditFailure(ctx, actor, taskID, decision, reason, stateErr, redactedURL)
		return api.MediaRecoverURLResult{}, stateErr
	}
	if !isVideoTaskType(snapshot.Type) {
		stateErr := fmt.Errorf("%w: task type %q is not a recoverable video task", api.ErrRecoveryStateConflict, snapshot.Type)
		t.recordAuditFailure(ctx, actor, taskID, decision, reason, stateErr, redactedURL)
		return api.MediaRecoverURLResult{}, stateErr
	}

	recoveryID, err := t.newID()
	if err != nil {
		return api.MediaRecoverURLResult{}, fmt.Errorf("task recovery: mint request id: %w", err)
	}
	rec := api.RecoveryRecord{
		ID: recoveryID, IdempotencyKey: key, KeyHash: keyHash, Fingerprint: fingerprint,
		TaskID: taskID, Actor: actor, Decision: decision, AmountMicrocredits: amount,
		Reason: reason, Status: "pending", CreatedAt: now, UpdatedAt: now,
	}
	conflict, insertErr := t.store.InsertRecoveryPending(ctx, rec)
	if insertErr != nil {
		return api.MediaRecoverURLResult{}, errclass.Wrap(errclass.ClassUnavailable, "task.store", "task recovery: persist request unavailable", insertErr)
	}
	if conflict {
		if existing, found, loadErr := t.store.LoadRecoveryRequest(ctx, keyHash); loadErr != nil {
			return api.MediaRecoverURLResult{}, errclass.Wrap(errclass.ClassUnavailable, "task.store", "task recovery: load request unavailable", loadErr)
		} else if found {
			return t.replayExistingURL(existing, fingerprint)
		}
	}

	orderID := strings.TrimSpace(snapshot.Billing.OrderID)
	if snapshot.Execution.Unbilled || orderID == "" {
		_ = t.store.MarkRecoveryFailed(ctx, keyHash, "unbilled control task cannot be recovered", now)
		stateErr := fmt.Errorf("%w: unbilled control task cannot be recovered", api.ErrRecoveryStateConflict)
		t.recordAuditFailure(ctx, actor, taskID, decision, reason, stateErr, redactedURL)
		return api.MediaRecoverURLResult{}, stateErr
	}

	// Detach the write phase from the request cancellation so the ledger,
	// salvage ingest, task seal and audit survive an inbound disconnect.
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recoverURLWriteTimeout)
	defer cancel()

	if err := t.applyDecision(writeCtx, decision, orderID, actor, amount, reason, recoveryID); err != nil {
		_ = t.store.MarkRecoveryFailed(writeCtx, keyHash, "billing decision failed", now)
		t.recordAuditFailure(writeCtx, actor, taskID, decision, reason, err, redactedURL)
		return api.MediaRecoverURLResult{}, err
	}

	resource, err := t.applySalvageURL(writeCtx, snapshot, recoveryID, strings.TrimSpace(req.SourceURL))
	if err != nil {
		_ = t.store.MarkRecoveryFailed(writeCtx, keyHash, "media salvage failed", now)
		t.recordAuditFailure(writeCtx, actor, taskID, decision, reason, err, redactedURL)
		return api.MediaRecoverURLResult{}, err
	}

	entry := auditmodel.Entry{
		ActorUserID: actor,
		Action:      api.AuditActionMediaRecoverURL,
		TargetType:  api.AuditTargetTypeTask,
		TargetID:    taskID,
		Summary:     "recover task media by url",
		Reason:      reason,
		Metadata: map[string]string{
			auditmodel.MetadataMethod:     "admin",
			"decision":                    decision,
			auditmodel.MetadataResult:     auditmodel.ResultSuccess,
			api.MetadataRecoverySourceURL: redactedURL,
		},
	}
	moved, sealErr := t.store.CompleteRecovered(writeCtx, taskID, actor, resource, now, func(txn tx.Tx) error {
		if t.audit == nil {
			return nil
		}
		return t.audit.AppendTx(writeCtx, txn, entry)
	})
	if sealErr != nil {
		_ = t.store.MarkRecoveryFailed(writeCtx, keyHash, "seal recovered task failed", now)
		t.recordAuditFailure(writeCtx, actor, taskID, decision, reason, sealErr, redactedURL)
		return api.MediaRecoverURLResult{}, errclass.Wrap(errclass.ClassUnavailable, "task.store", "task recovery: seal recovered task unavailable", sealErr)
	}
	if !moved {
		_ = t.store.MarkRecoveryFailed(writeCtx, keyHash, "task state changed during recovery", now)
		stateErr := fmt.Errorf("%w: task state changed during recovery", api.ErrRecoveryStateConflict)
		t.recordAuditFailure(writeCtx, actor, taskID, decision, reason, stateErr, redactedURL)
		return api.MediaRecoverURLResult{}, stateErr
	}

	result := api.MediaRecoverURLResult{TaskID: taskID, OrderID: orderID, Status: "recovered", Resource: resource}
	resultJSON, err := json.Marshal(result)
	if err != nil {
		_ = t.store.MarkRecoveryFailed(writeCtx, keyHash, "encode recovery result failed", now)
		return api.MediaRecoverURLResult{}, fmt.Errorf("%w: encode recovery result", api.ErrInvalid)
	}
	if err := t.store.MarkRecoveryRecovered(writeCtx, keyHash, string(resultJSON), now); err != nil {
		return api.MediaRecoverURLResult{}, errclass.Wrap(errclass.ClassUnavailable, "task.store", "task recovery: persist result unavailable", err)
	}
	return result, nil
}

// recoveryLeaseDuration bounds the administrator query-upstream recovery lease:
// it matches the detached write phase so a crashed recovery releases the
// failed task for another attempt after the lease expires.
const recoveryLeaseDuration = 5 * time.Minute

// AdminQueryUpstreamTask runs one administrator query-upstream action on a
// failed video task: the frozen task identity is looked up on the injected
// provider seam. When the upstream job already succeeded, its media is salvaged
// back into object storage and the terminal task is sealed succeeded; pending
// or upstream-failed tasks are left untouched and reported as explicit
// non-recovered results. Canceled, running, queued and non-video tasks refuse
// with a state conflict. The task capability never opens an upstream HTTP
// connection itself.
//
// The write phase runs on a detached context (WithoutCancel + bounded timeout)
// so the upstream lookup, salvage, billing decision, task seal and audit do
// not roll back when the inbound request disconnects. The recovery row is
// persisted pending before the upstream call; a later retry under the same
// reference key is idempotent on the billing side.
func (t *T) AdminQueryUpstreamTask(ctx context.Context, actor string, req api.MediaQueryUpstreamRequest) (api.MediaQueryUpstreamResult, error) {
	actor = strings.TrimSpace(actor)
	if actor == "" {
		return api.MediaQueryUpstreamResult{}, fmt.Errorf("%w: actor is required", api.ErrInvalid)
	}
	taskID := strings.TrimSpace(req.TaskID)
	if taskID == "" {
		return api.MediaQueryUpstreamResult{}, fmt.Errorf("%w: task id is required", api.ErrRecoveryInvalidRequest)
	}

	snapshot, err := t.store.ReadTask(ctx, taskID)
	if err != nil {
		if errors.Is(err, api.ErrNotFound) {
			return api.MediaQueryUpstreamResult{}, api.ErrNotFound
		}
		return api.MediaQueryUpstreamResult{}, errclass.Wrap(errclass.ClassUnavailable, "task.store", "task recovery: read task unavailable", err)
	}
	exec, err := t.store.LoadExecution(ctx, taskID)
	if err != nil {
		if errors.Is(err, api.ErrNotFound) {
			return api.MediaQueryUpstreamResult{}, api.ErrNotFound
		}
		return api.MediaQueryUpstreamResult{}, errclass.Wrap(errclass.ClassUnavailable, "task.store", "task recovery: load execution unavailable", err)
	}

	now := t.now().UTC()
	key := strings.TrimSpace(req.IdempotencyKey)
	if key == "" {
		key, err = t.newID()
		if err != nil {
			return api.MediaQueryUpstreamResult{}, fmt.Errorf("task recovery: mint idempotency key: %w", err)
		}
	}
	fingerprint := id.HashHex("task.query_upstream.fp", taskID, strings.TrimSpace(req.Decision),
		fmt.Sprint(req.AmountMicrocredits), strings.TrimSpace(req.Reason), exec.ProviderRequestID)
	keyHash := id.HashHex("task.query_upstream.idem", actor, taskID, key)

	// The idempotency lookup runs before the state short path: a reused key with
	// a mismatched fingerprint must surface as an idempotency conflict even when
	// the task has already sealed succeeded.
	if existing, found, loadErr := t.store.LoadRecoveryRequest(ctx, keyHash); loadErr != nil {
		return api.MediaQueryUpstreamResult{}, errclass.Wrap(errclass.ClassUnavailable, "task.store", "task recovery: load request unavailable", loadErr)
	} else if found {
		return t.replayExistingQueryUpstream(existing, fingerprint)
	}

	// An already succeeded task with no prior recovery record answers the
	// replay shape without a second upstream query, salvage or task write.
	if snapshot.Execution.Status == "succeeded" {
		return api.MediaQueryUpstreamResult{
			TaskID: taskID, OrderID: strings.TrimSpace(snapshot.Billing.OrderID),
			UpstreamStatus: "succeeded", TaskStatus: "succeeded", Recovered: true, Replayed: true,
		}, nil
	}
	// The query-upstream seam only rescues a failed video task: canceled,
	// running, queued and every other in-flight state refuse.
	if snapshot.Execution.Status != "failed" {
		stateErr := fmt.Errorf("%w: task status %q does not allow upstream recovery", api.ErrRecoveryStateConflict, snapshot.Execution.Status)
		t.recordQueryUpstreamFailure(ctx, actor, taskID, "", strings.TrimSpace(req.Reason), "", exec.ProviderRequestID, stateErr)
		return api.MediaQueryUpstreamResult{}, stateErr
	}
	if !isVideoTaskType(snapshot.Type) {
		stateErr := fmt.Errorf("%w: task type %q is not a recoverable video task", api.ErrRecoveryStateConflict, snapshot.Type)
		t.recordQueryUpstreamFailure(ctx, actor, taskID, "", strings.TrimSpace(req.Reason), "", exec.ProviderRequestID, stateErr)
		return api.MediaQueryUpstreamResult{}, stateErr
	}
	if strings.TrimSpace(exec.ProviderRequestID) == "" {
		invalidErr := fmt.Errorf("%w: upstream provider request id is missing", api.ErrRecoveryInvalidRequest)
		t.recordQueryUpstreamFailure(ctx, actor, taskID, "", strings.TrimSpace(req.Reason), "", "", invalidErr)
		return api.MediaQueryUpstreamResult{}, invalidErr
	}

	orderID := strings.TrimSpace(snapshot.Billing.OrderID)
	if snapshot.Execution.Unbilled || orderID == "" {
		_ = t.store.MarkRecoveryFailed(ctx, keyHash, "unbilled control task cannot be recovered", now)
		stateErr := fmt.Errorf("%w: unbilled control task cannot be recovered", api.ErrRecoveryStateConflict)
		t.recordQueryUpstreamFailure(ctx, actor, taskID, "", strings.TrimSpace(req.Reason), "", exec.ProviderRequestID, stateErr)
		return api.MediaQueryUpstreamResult{}, stateErr
	}

	// The order status decides whether a billing decision is required: a
	// refunded order must carry one explicit decision, a non-refunded order
	// refuses any decision.
	var order billingapi.Order
	if t.order == nil {
		return api.MediaQueryUpstreamResult{}, errclass.Wrap(errclass.ClassUnavailable, "task.billing", "task recovery: billing order port not wired", api.ErrRecoveryUnavailable)
	}
	order, err = t.order.Order(ctx, orderID)
	if err != nil || order.ID == "" {
		_ = t.store.MarkRecoveryFailed(ctx, keyHash, "billing order unavailable", now)
		unavailable := errclass.Wrap(errclass.ClassUnavailable, "task.billing", "task recovery: billing order unavailable", api.ErrRecoveryUnavailable)
		t.recordQueryUpstreamFailure(ctx, actor, taskID, "", strings.TrimSpace(req.Reason), "", exec.ProviderRequestID, unavailable)
		return api.MediaQueryUpstreamResult{}, unavailable
	}
	refunded := order.Status == "refunded"

	var decision, reason string
	var amount int64
	if refunded {
		decision, amount, reason, err = validateRecoveryDecision(req.Decision, req.Reason, req.AmountMicrocredits)
		if err != nil {
			t.recordQueryUpstreamFailure(ctx, actor, taskID, decision, strings.TrimSpace(req.Reason), "", exec.ProviderRequestID, err)
			return api.MediaQueryUpstreamResult{}, err
		}
	} else {
		if strings.TrimSpace(req.Decision) != "" || req.AmountMicrocredits != 0 {
			invalidErr := fmt.Errorf("%w: a non-refunded task carries no billing decision", api.ErrRecoveryInvalidRequest)
			t.recordQueryUpstreamFailure(ctx, actor, taskID, strings.TrimSpace(req.Decision), strings.TrimSpace(req.Reason), "", exec.ProviderRequestID, invalidErr)
			return api.MediaQueryUpstreamResult{}, invalidErr
		}
		reason = strings.TrimSpace(req.Reason)
	}

	if t.upstream == nil {
		unavailable := errclass.Wrap(errclass.ClassUnavailable, "task.provider", "task recovery: upstream query port not wired", api.ErrRecoveryUnavailable)
		t.recordQueryUpstreamFailure(ctx, actor, taskID, decision, reason, "", exec.ProviderRequestID, unavailable)
		return api.MediaQueryUpstreamResult{}, unavailable
	}

	recoveryID, err := t.newID()
	if err != nil {
		return api.MediaQueryUpstreamResult{}, fmt.Errorf("task recovery: mint request id: %w", err)
	}
	rec := api.RecoveryRecord{
		ID: recoveryID, IdempotencyKey: key, KeyHash: keyHash, Fingerprint: fingerprint,
		TaskID: taskID, Actor: actor, Decision: decision, AmountMicrocredits: amount,
		Reason: reason, Status: "pending", CreatedAt: now, UpdatedAt: now,
	}
	conflict, insertErr := t.store.InsertRecoveryPending(ctx, rec)
	if insertErr != nil {
		return api.MediaQueryUpstreamResult{}, errclass.Wrap(errclass.ClassUnavailable, "task.store", "task recovery: persist request unavailable", insertErr)
	}
	if conflict {
		if existing, found, loadErr := t.store.LoadRecoveryRequest(ctx, keyHash); loadErr != nil {
			return api.MediaQueryUpstreamResult{}, errclass.Wrap(errclass.ClassUnavailable, "task.store", "task recovery: load request unavailable", loadErr)
		} else if found {
			return t.replayExistingQueryUpstream(existing, fingerprint)
		}
	}

	// Detach the write phase from the request cancellation so the upstream
	// lookup, salvage, billing decision, task seal and audit survive an
	// inbound disconnect.
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recoverURLWriteTimeout)
	defer cancel()

	qres, qerr := t.upstream.QueryTask(writeCtx, api.UpstreamQueryRequest{
		ChannelID:         exec.ChannelID,
		Model:             exec.Model,
		Protocol:          exec.Protocol,
		Capability:        exec.Capability,
		TaskType:          exec.TaskType,
		Operation:         exec.Operation,
		ProviderRequestID: exec.ProviderRequestID,
	})
	if errors.Is(qerr, providerapi.ErrTaskNotFound) {
		// An upstream 404 is an explicit conclusion: the recorded provider
		// request id no longer exists on the upstream side. It is not a
		// dependency failure, and no refund or billing decision is implied — a
		// refunded task still needs the administrator's explicit decision. The
		// task and order are left untouched; this is the same non-recovered
		// result shape as the pending/failed upstream branches.
		_ = t.store.MarkRecoveryFailed(writeCtx, keyHash, "upstream_not_found", now)
		t.recordQueryUpstreamAudit(writeCtx, actor, taskID, decision, reason, "not_found", "", exec.ProviderRequestID, auditmodel.ResultFailure)
		return api.MediaQueryUpstreamResult{
			TaskID: taskID, OrderID: orderID, UpstreamStatus: "not_found", TaskStatus: "failed", Recovered: false,
		}, nil
	}
	if qerr != nil {
		_ = t.store.MarkRecoveryFailed(writeCtx, keyHash, "upstream query failed", now)
		// The upstream driver text and body never leave this boundary: the
		// returned error carries only the classified unavailable sentinel.
		unavailable := errclass.Wrap(errclass.ClassUnavailable, "task.provider", "task recovery: upstream query failed", api.ErrRecoveryUnavailable)
		t.recordQueryUpstreamFailure(writeCtx, actor, taskID, decision, reason, "", exec.ProviderRequestID, unavailable)
		return api.MediaQueryUpstreamResult{}, unavailable
	}

	upstreamStatus := normalizeUpstreamStatus(qres.Status)

	// Still pending or processing upstream: leave the task, order and salvage
	// untouched and report the explicit non-recovered result. The recovery row
	// is marked failed, so this idempotency key replays as a conflict; a caller
	// re-querying should use a new key or omit the key.
	if upstreamStatus == "pending" || upstreamStatus == "processing" {
		_ = t.store.MarkRecoveryFailed(writeCtx, keyHash, "upstream_processing", now)
		t.recordQueryUpstreamAudit(writeCtx, actor, taskID, decision, reason, upstreamStatus, qres.Stage, exec.ProviderRequestID, auditmodel.ResultFailure)
		return api.MediaQueryUpstreamResult{
			TaskID: taskID, OrderID: orderID, UpstreamStatus: upstreamStatus, TaskStatus: "failed", Recovered: false,
		}, nil
	}

	// Upstream failed or canceled: leave the task and order untouched, report
	// the explicit non-recovered result and record the failure.
	if upstreamStatus == "failed" || upstreamStatus == "cancelled" {
		_ = t.store.MarkRecoveryFailed(writeCtx, keyHash, "upstream_"+upstreamStatus, now)
		t.recordQueryUpstreamAudit(writeCtx, actor, taskID, decision, reason, upstreamStatus, qres.Stage, exec.ProviderRequestID, auditmodel.ResultFailure)
		return api.MediaQueryUpstreamResult{
			TaskID: taskID, OrderID: orderID, UpstreamStatus: upstreamStatus, TaskStatus: "failed", Recovered: false,
		}, nil
	}

	// Upstream reported the record as not found (driver returns the status
	// string rather than a 404 error). Same explicit non-recovered result:
	// task and order untouched, no claim/salvage and no refund decision.
	if upstreamStatus == "not_found" {
		_ = t.store.MarkRecoveryFailed(writeCtx, keyHash, "upstream_not_found", now)
		t.recordQueryUpstreamAudit(writeCtx, actor, taskID, decision, reason, upstreamStatus, qres.Stage, exec.ProviderRequestID, auditmodel.ResultFailure)
		return api.MediaQueryUpstreamResult{
			TaskID: taskID, OrderID: orderID, UpstreamStatus: upstreamStatus, TaskStatus: "failed", Recovered: false,
		}, nil
	}

	// Upstream succeeded: take the first produced media carrying a non-empty
	// URL; a success without a usable media entry is classified unavailable.
	media := upstreamQueryMediaWithURL(qres.Media)
	if media == nil {
		_ = t.store.MarkRecoveryFailed(writeCtx, keyHash, "upstream returned success without media", now)
		unavailable := errclass.Wrap(errclass.ClassUnavailable, "task.provider", "task recovery: upstream returned success without media", api.ErrRecoveryUnavailable)
		t.recordQueryUpstreamFailure(writeCtx, actor, taskID, decision, reason, upstreamStatus, exec.ProviderRequestID, unavailable)
		return api.MediaQueryUpstreamResult{}, unavailable
	}

	claimed, claimErr := t.store.ClaimRecovery(writeCtx, taskID, actor, now, recoveryLeaseDuration)
	if claimErr != nil {
		_ = t.store.MarkRecoveryFailed(writeCtx, keyHash, "recovery lease unavailable", now)
		unavailable := errclass.Wrap(errclass.ClassUnavailable, "task.store", "task recovery: claim recovery unavailable", claimErr)
		t.recordQueryUpstreamFailure(writeCtx, actor, taskID, decision, reason, upstreamStatus, exec.ProviderRequestID, unavailable)
		return api.MediaQueryUpstreamResult{}, unavailable
	}
	if !claimed {
		_ = t.store.MarkRecoveryFailed(writeCtx, keyHash, "concurrent recovery holds the task", now)
		stateErr := fmt.Errorf("%w: concurrent recovery holds the task", api.ErrRecoveryStateConflict)
		t.recordQueryUpstreamFailure(writeCtx, actor, taskID, decision, reason, upstreamStatus, exec.ProviderRequestID, stateErr)
		return api.MediaQueryUpstreamResult{}, stateErr
	}

	releaseLease := func() { _ = t.store.ReleaseRecoveryLease(writeCtx, taskID, actor) }

	resource, salvageErr := t.applySalvageURL(writeCtx, snapshot, recoveryID, media.URL)
	if salvageErr != nil {
		releaseLease()
		_ = t.store.MarkRecoveryFailed(writeCtx, keyHash, "media salvage failed", now)
		t.recordQueryUpstreamFailure(writeCtx, actor, taskID, decision, reason, upstreamStatus, exec.ProviderRequestID, salvageErr)
		return api.MediaQueryUpstreamResult{}, salvageErr
	}

	if refunded {
		if err := t.applyDecision(writeCtx, decision, orderID, actor, amount, reason, recoveryID); err != nil {
			releaseLease()
			_ = t.store.MarkRecoveryFailed(writeCtx, keyHash, "billing decision failed", now)
			t.recordQueryUpstreamFailure(writeCtx, actor, taskID, decision, reason, upstreamStatus, exec.ProviderRequestID, err)
			return api.MediaQueryUpstreamResult{}, err
		}
	}

	entry := auditmodel.Entry{
		ActorUserID: actor,
		Action:      api.AuditActionMediaQueryUpstream,
		TargetType:  api.AuditTargetTypeTask,
		TargetID:    taskID,
		Summary:     "query upstream and recover task media",
		Reason:      reason,
		Metadata: map[string]string{
			auditmodel.MetadataMethod:                  "admin",
			"decision":                                 decision,
			auditmodel.MetadataResult:                  auditmodel.ResultSuccess,
			api.MetadataQueryUpstreamProviderStatus:    upstreamStatus,
			api.MetadataQueryUpstreamProviderStage:     qres.Stage,
			api.MetadataQueryUpstreamProviderRequestID: exec.ProviderRequestID,
		},
	}
	moved, sealErr := t.store.CompleteRecovered(writeCtx, taskID, actor, resource, now, func(txn tx.Tx) error {
		if t.audit == nil {
			return nil
		}
		return t.audit.AppendTx(writeCtx, txn, entry)
	})
	if sealErr != nil {
		releaseLease()
		_ = t.store.MarkRecoveryFailed(writeCtx, keyHash, "seal recovered task failed", now)
		unavailable := errclass.Wrap(errclass.ClassUnavailable, "task.store", "task recovery: seal recovered task unavailable", sealErr)
		t.recordQueryUpstreamFailure(writeCtx, actor, taskID, decision, reason, upstreamStatus, exec.ProviderRequestID, unavailable)
		return api.MediaQueryUpstreamResult{}, unavailable
	}
	if !moved {
		releaseLease()
		_ = t.store.MarkRecoveryFailed(writeCtx, keyHash, "task state changed during recovery", now)
		stateErr := fmt.Errorf("%w: task state changed during recovery", api.ErrRecoveryStateConflict)
		t.recordQueryUpstreamFailure(writeCtx, actor, taskID, decision, reason, upstreamStatus, exec.ProviderRequestID, stateErr)
		return api.MediaQueryUpstreamResult{}, stateErr
	}

	result := api.MediaQueryUpstreamResult{
		TaskID: taskID, OrderID: orderID, UpstreamStatus: "succeeded", TaskStatus: "succeeded",
		Recovered: true, Resource: &resource,
	}
	resultJSON, err := json.Marshal(result)
	if err != nil {
		return api.MediaQueryUpstreamResult{}, fmt.Errorf("%w: encode recovery result", api.ErrInvalid)
	}
	if err := t.store.MarkRecoveryRecovered(writeCtx, keyHash, string(resultJSON), now); err != nil {
		return api.MediaQueryUpstreamResult{}, errclass.Wrap(errclass.ClassUnavailable, "task.store", "task recovery: persist result unavailable", err)
	}
	return result, nil
}

// applySalvageURL runs the assets salvage with the pasted source URL. A nil
// salvage port is classified unavailable: the recovered media must be sealed
// through the ingest chain before the task can complete.
func (t *T) applySalvageURL(ctx context.Context, snapshot api.TaskSnapshot, recoveryID, sourceURL string) (api.TaskResource, error) {
	if t.salvage == nil {
		return api.TaskResource{}, errclass.Wrap(errclass.ClassUnavailable, "task.assets", "task recovery: assets salvage port not wired", api.ErrRecoveryUnavailable)
	}
	result, err := t.salvage.Salvage(ctx, api.TaskSalvageRequest{
		SourceURL:    sourceURL,
		OwnerUserID:  snapshot.UserID,
		Kind:         salvageKindForTaskType(snapshot.Type),
		ReferenceKey: recoveryID,
	})
	if err != nil {
		return api.TaskResource{}, errclass.Wrap(errclass.ClassUnavailable, "task.assets", "task recovery: media salvage failed", err)
	}
	// The task TaskResource is the read-face subset of the assets row: only ID
	// and Kind survive the task boundary; Role/Name are task-envelope facts.
	return api.TaskResource{ID: result.Resource.ID, Kind: result.Resource.Kind}, nil
}

// recordAuditFailure writes the failure-path audit entry through the plain Append
// seam: the failure has no open business transaction. It is a no-op when the
// audit port is unwired or the target task is unknown. The entry carries the
// classified short code and the redacted URL only; the raw URL and driver text
// never reach the ledger.
func (t *T) recordAuditFailure(ctx context.Context, actor, taskID, decision, reason string, outcomeErr error, redactedURL string) {
	if t.audit == nil || strings.TrimSpace(taskID) == "" {
		return
	}
	entry := auditmodel.Entry{
		ActorUserID: actor,
		Action:      api.AuditActionMediaRecoverURL,
		TargetType:  api.AuditTargetTypeTask,
		TargetID:    taskID,
		Summary:     "recover task media by url failed",
		Reason:      reason,
		Metadata: map[string]string{
			auditmodel.MetadataMethod:     "admin",
			"decision":                    decision,
			auditmodel.MetadataResult:     auditmodel.ResultFailure,
			api.MetadataRecoveryError:     recoveryErrorCode(outcomeErr),
			api.MetadataRecoverySourceURL: redactedURL,
		},
	}
	_ = t.audit.Append(ctx, entry)
}

// replayExistingURL answers a repeated idempotency key for the URL recovery. A
// matching fingerprint replays the stored recovered result; a pending/failed
// record and a mismatched fingerprint are classified conflicts, never a second
// decision or salvage.
func (t *T) replayExistingURL(existing api.RecoveryRecord, fingerprint string) (api.MediaRecoverURLResult, error) {
	if existing.Fingerprint != fingerprint {
		return api.MediaRecoverURLResult{}, fmt.Errorf("%w: idempotency key was reused with a different recovery request", api.ErrRecoveryIdempotencyConflict)
	}
	switch existing.Status {
	case "recovered":
		result := api.MediaRecoverURLResult{TaskID: existing.TaskID, Status: "replayed", Replayed: true}
		if len(existing.ResultJSON) != 0 {
			var stored api.MediaRecoverURLResult
			if err := json.Unmarshal(existing.ResultJSON, &stored); err == nil {
				stored.Replayed = true
				stored.Status = "replayed"
				return stored, nil
			}
		}
		return result, nil
	case "pending":
		return api.MediaRecoverURLResult{}, fmt.Errorf("%w: a recovery for this request is already in progress", api.ErrRecoveryStateConflict)
	default:
		return api.MediaRecoverURLResult{}, fmt.Errorf("%w: a previous recovery attempt failed; use a new idempotency key", api.ErrRecoveryStateConflict)
	}
}

// replayExistingQueryUpstream answers a repeated idempotency key for the
// query-upstream recovery. A matching fingerprint replays the stored recovered
// result; a pending/failed record and a mismatched fingerprint are classified
// conflicts, never a second upstream query, salvage or billing decision.
func (t *T) replayExistingQueryUpstream(existing api.RecoveryRecord, fingerprint string) (api.MediaQueryUpstreamResult, error) {
	if existing.Fingerprint != fingerprint {
		return api.MediaQueryUpstreamResult{}, fmt.Errorf("%w: idempotency key was reused with a different recovery request", api.ErrRecoveryIdempotencyConflict)
	}
	switch existing.Status {
	case "recovered":
		result := api.MediaQueryUpstreamResult{TaskID: existing.TaskID, UpstreamStatus: "succeeded", TaskStatus: "succeeded", Recovered: true, Replayed: true}
		if len(existing.ResultJSON) != 0 {
			var stored api.MediaQueryUpstreamResult
			if err := json.Unmarshal(existing.ResultJSON, &stored); err == nil {
				stored.Replayed = true
				return stored, nil
			}
		}
		return result, nil
	case "pending":
		return api.MediaQueryUpstreamResult{}, fmt.Errorf("%w: a recovery for this request is already in progress", api.ErrRecoveryStateConflict)
	default:
		return api.MediaQueryUpstreamResult{}, fmt.Errorf("%w: a previous recovery attempt failed; use a new idempotency key", api.ErrRecoveryStateConflict)
	}
}

// normalizeUpstreamStatus maps the provider status onto the fixed query-upstream
// vocabulary. An empty or unknown status surfaces as failed so the task and
// order are never sealed on an unrecognized upstream signal.
func normalizeUpstreamStatus(status string) string {
	switch strings.TrimSpace(strings.ToLower(status)) {
	case "pending", "processing", "queued", "waiting":
		return "processing"
	case "succeeded", "success", "done", "completed", "ok":
		return "succeeded"
	case "failed", "error", "rejected":
		return "failed"
	case "cancelled", "canceled":
		return "cancelled"
	case "not_found", "not found":
		return "not_found"
	default:
		return "failed"
	}
}

// upstreamQueryMediaWithURL returns the first produced media entry carrying a
// non-empty URL. Kind, MIME type and name are carried as-is from the provider.
func upstreamQueryMediaWithURL(media []api.UpstreamQueryMedia) *api.UpstreamQueryMedia {
	for i := range media {
		if strings.TrimSpace(media[i].URL) != "" {
			return &media[i]
		}
	}
	return nil
}

// recordQueryUpstreamAudit writes the query-upstream ledger entry through the
// plain Append seam for explicit non-recovered outcomes; the audit port is
// optional. The entry carries the provider status, stage and request id, but
// never the raw media URL, upstream body or credentials.
func (t *T) recordQueryUpstreamAudit(ctx context.Context, actor, taskID, decision, reason, providerStatus, providerStage, providerRequestID, result string) {
	if t.audit == nil || strings.TrimSpace(taskID) == "" {
		return
	}
	entry := auditmodel.Entry{
		ActorUserID: actor,
		Action:      api.AuditActionMediaQueryUpstream,
		TargetType:  api.AuditTargetTypeTask,
		TargetID:    taskID,
		Summary:     "query upstream and recover task media",
		Reason:      reason,
		Metadata: map[string]string{
			auditmodel.MetadataMethod:                  "admin",
			"decision":                                 decision,
			auditmodel.MetadataResult:                  result,
			api.MetadataQueryUpstreamProviderStatus:    providerStatus,
			api.MetadataQueryUpstreamProviderStage:     providerStage,
			api.MetadataQueryUpstreamProviderRequestID: providerRequestID,
		},
	}
	if err := t.audit.Append(ctx, entry); err != nil {
		_ = err
	}
}

// recordQueryUpstreamFailure writes the failure-path audit entry. The
// classified short code is recorded; the underlying upstream message, body
// and credentials never reach the ledger.
func (t *T) recordQueryUpstreamFailure(ctx context.Context, actor, taskID, decision, reason, providerStatus, providerRequestID string, outcomeErr error) {
	if t.audit == nil || strings.TrimSpace(taskID) == "" {
		return
	}
	metadata := map[string]string{
		auditmodel.MetadataMethod:                  "admin",
		"decision":                                 decision,
		auditmodel.MetadataResult:                  auditmodel.ResultFailure,
		api.MetadataQueryUpstreamProviderStatus:    providerStatus,
		api.MetadataQueryUpstreamProviderRequestID: providerRequestID,
		api.MetadataRecoveryError:                  recoveryErrorCode(outcomeErr),
	}
	if err := t.audit.Append(ctx, auditmodel.Entry{
		ActorUserID: actor,
		Action:      api.AuditActionMediaQueryUpstream,
		TargetType:  api.AuditTargetTypeTask,
		TargetID:    taskID,
		Summary:     "query upstream and recover task media",
		Reason:      reason,
		Metadata:    metadata,
	}); err != nil {
		_ = err
	}
}

// firstRecoveryError returns the first non-nil classified recovery error.
func firstRecoveryError(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return api.ErrInvalid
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
	return validateRecoveryDecision(req.Decision, req.Reason, req.AmountMicrocredits)
}

// validateRecoveryDecision normalizes the shared decision vocabulary for both
// recovery actions: restore_charge needs a positive amount, waive carries no
// amount, and the reason is mandatory on every recovery request.
func validateRecoveryDecision(decision, reason string, amount int64) (string, int64, string, error) {
	decision = strings.TrimSpace(decision)
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return "", 0, "", fmt.Errorf("%w: recovery reason is required", api.ErrRecoveryInvalidRequest)
	}
	switch decision {
	case api.MediaRecoveryDecisionRestoreCharge:
		if amount <= 0 {
			return "", 0, "", fmt.Errorf("%w: restore_charge requires a positive amount", api.ErrRecoveryInvalidRequest)
		}
		return decision, amount, reason, nil
	case api.MediaRecoveryDecisionWaive:
		return decision, 0, reason, nil
	default:
		return "", 0, "", fmt.Errorf("%w: decision must be restore_charge or waive", api.ErrRecoveryInvalidRequest)
	}
}

// isVideoTaskType mirrors the video task-type prefix rule in
// policy/internal/logic.go hasTaskPrefix: canvas_video or video_... with case
// and whitespace normalized. The recovery axis cannot import policy/internal, so
// the same prefix predicate lives here as the single local source for this seam.
func isVideoTaskType(taskType string) bool {
	normalized := strings.ToLower(strings.TrimSpace(taskType))
	return strings.HasPrefix(normalized, "canvas_video") || strings.HasPrefix(normalized, "video_")
}

// salvageKindForTaskType maps a task type to the assets salvage kind. Assets'
// salvage validator accepts only image|video|audio|file, so the consumer
// canvas_* prefix is reduced to its media kind; generic <kind>_ names and any
// unrecognized type pass through unchanged, and assets fails closed on those.
func salvageKindForTaskType(taskType string) string {
	normalized := strings.ToLower(strings.TrimSpace(taskType))
	switch {
	case strings.HasPrefix(normalized, "canvas_video") || strings.HasPrefix(normalized, "video_"):
		return "video"
	case strings.HasPrefix(normalized, "canvas_image") || strings.HasPrefix(normalized, "image_"):
		return "image"
	case strings.HasPrefix(normalized, "canvas_audio") || strings.HasPrefix(normalized, "audio_"):
		return "audio"
	default:
		return taskType
	}
}

// validateMediaURL checks the pasted upstream URL through the shared foundation
// outbound guard: only http/https with a non-empty host is accepted, and no
// outbound request is made here. The salvage port owns the fetch, size cap,
// redirect policy and storage quota. The returned redacted form keeps scheme,
// host and path only; userinfo, query and fragment are dropped so the raw URL
// never reaches the audit ledger or the recovery record.
func validateMediaURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("%w: source url is required", api.ErrRecoveryInvalidRequest)
	}
	if _, err := outbound.CheckURL(raw, outbound.Policy{AllowInsecure: true, AllowPrivate: true}); err != nil {
		return "", fmt.Errorf("%w: source url must be an allowed http(s) URL with a host", api.ErrRecoveryInvalidRequest)
	}
	return outbound.RedactURL(raw), nil
}

// applyDecision runs the billing decision. A nil decision port is classified
// unavailable: the recovery cannot proceed without the ledger's decision.
func (t *T) applyDecision(ctx context.Context, decision, orderID, actor string, amount int64, reason, recoveryID string) error {
	if t.decision == nil {
		return errclass.Wrap(errclass.ClassUnavailable, "task.billing", "task recovery: billing decision port not wired", api.ErrRecoveryUnavailable)
	}
	var err error
	if decision == api.MediaRecoveryDecisionRestoreCharge {
		err = t.decision.RestoreCharge(ctx, orderID, actor, amount, reason, recoveryID)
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
	if _, err := t.salvage.Salvage(ctx, api.TaskSalvageRequest{
		ResourceID:   resourceID,
		OwnerUserID:  snapshot.UserID,
		Kind:         salvageKindForTaskType(snapshot.Type),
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
		if len(existing.ResultJSON) != 0 {
			var stored api.MediaRecoveryResult
			if err := json.Unmarshal(existing.ResultJSON, &stored); err == nil {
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
// code carried in a batch answer. The codes are the api.RecoveryErrorCode*
// vocabulary; the more specific sentinels are tested before the generic
// conflict/invalid ones so a wrapped error resolves to its narrowest class.
func recoveryErrorCode(err error) string {
	switch {
	case errors.Is(err, api.ErrFingerprintMismatch),
		errors.Is(err, api.ErrRecoveryIdempotencyConflict):
		return api.RecoveryErrorCodeIdempotencyConflict
	case errors.Is(err, api.ErrConflict),
		errors.Is(err, api.ErrRecoveryStateConflict):
		return api.RecoveryErrorCodeStateConflict
	case errors.Is(err, api.ErrNotFound):
		return api.RecoveryErrorCodeNotFound
	case errors.Is(err, api.ErrMediaRecoveryRefunded),
		errors.Is(err, api.ErrRecoveryInvalidRequest),
		errors.Is(err, api.ErrInvalid):
		return api.RecoveryErrorCodeInvalid
	case errors.Is(err, api.ErrRecoveryUnavailable):
		return api.RecoveryErrorCodeUnavailable
	default:
		return api.RecoveryErrorCodeInternal
	}
}
