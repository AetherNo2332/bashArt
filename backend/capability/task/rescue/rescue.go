// axis: task.rescue | root: T

// Package rescue is the owner self-service resave axis. It re-persists a task
// whose provider call already succeeded but whose result persistence failed:
// the already-produced media is re-sealed through the assets salvage seam and the
// terminal failed task is sealed succeeded. It never re-runs the provider,
// never restores or waives a charge, and never salvages an upstream-not-produced
// or half-produced result — those stay on the administrator recovery axis.
package rescue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	billingapi "bashart/backend/capability/billing/api"
	"bashart/backend/capability/task/api"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/tx"
)

// rescueMaxManualAttempts caps the owner self-service resave attempts per task;
// rescueMinInterval is the minimum gap between two manual resave attempts.
const (
	rescueMaxManualAttempts = 3
	rescueMinInterval       = time.Minute
)

// identityWriteCapability is the identity permission the resave gate asks for:
// resaving is a write-side control decision on the task target, never the
// task's semantic capability.
const identityWriteCapability = "write"

type store interface {
	LoadRescueFacts(ctx context.Context, userID, taskID string) (api.RescueFacts, bool, error)
	SaveRescueCheckpoint(ctx context.Context, userID, taskID, checkpointJSON string, now time.Time) error
	CompleteRecovered(ctx context.Context, taskID, actor string, resource api.TaskResource, now time.Time, then func(tx.Tx) error) (bool, error)
}

type billing interface {
	Order(ctx context.Context, orderID string) (billingapi.Order, error)
}

type salvage interface {
	Salvage(ctx context.Context, req api.TaskSalvageRequest) (api.SalvageResult, error)
}

type authorizer interface {
	AuthorizeCancel(ctx context.Context, principal api.Principal, target api.Target, consumerKind, capability string) error
}

type auditSink interface {
	AppendTx(ctx context.Context, txn tx.Tx, entry auditmodel.Entry) error
}

// Deps is the rescue facade's dependency statement.
type Deps struct {
	Store      store
	Billing    billing
	Salvage    salvage
	Authorizer authorizer
	Audit      auditSink
	Now        func() time.Time
}

// T is the owner resave facade.
type T struct {
	store      store
	billing    billing
	salvage    salvage
	authorizer authorizer
	audit      auditSink
	now        func() time.Time
}

// New validates the rescue dependencies. Store, Billing, Authorizer and Now are
// required; the salvage seam and audit sink are optional and fail closed / skip
// at the call site, matching the recovery axis wiring.
func New(deps Deps) (*T, error) {
	if deps.Store == nil || deps.Billing == nil || deps.Authorizer == nil || deps.Now == nil {
		return nil, fmt.Errorf("%w: rescue Store, Billing, Authorizer and Now are required", api.ErrInvalid)
	}
	return &T{
		store: deps.Store, billing: deps.Billing, salvage: deps.Salvage,
		authorizer: deps.Authorizer, audit: deps.Audit, now: deps.Now,
	}, nil
}

// rescueCheckpoint is the manual-attempt gate persisted on the task row. It is
// the existing media_recovery_json column's checkpoint shape; the only facts
// the owner resave gate needs are the attempt count and the last manual instant.
type rescueCheckpoint struct {
	ManualAttempts int       `json:"manual_attempts"`
	LastManualAt   time.Time `json:"last_manual_at"`
}

// Rescue re-persists the produced media for one of the caller's own failed
// tasks. A succeeded task answers the replay shape without a second salvage or
// write; a running/queued/canceled task, a non-refunded-billing inconsistency,
// a refunded order or any task without registered produced media refuses to the
// conflict or administrator recovery axis.
func (t *T) Rescue(ctx context.Context, principal api.Principal, taskID string) (api.TaskRescueResult, error) {
	if strings.TrimSpace(principal.UserID) == "" || principal.OwnerKind != "user" {
		return api.TaskRescueResult{}, fmt.Errorf("%w: an owner user principal is required", api.ErrInvalid)
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return api.TaskRescueResult{}, fmt.Errorf("%w: task id is required", api.ErrInvalid)
	}
	now := t.now().UTC()

	facts, found, err := t.store.LoadRescueFacts(ctx, principal.UserID, taskID)
	if err != nil {
		return api.TaskRescueResult{}, errclass.Wrap(errclass.ClassUnavailable, "task.store", "task rescue: read facts unavailable", err)
	}
	if !found {
		return api.TaskRescueResult{}, api.ErrNotFound
	}

	if err := t.authorizer.AuthorizeCancel(ctx, principal,
		api.Target{Kind: facts.TargetKind, ID: facts.TargetID}, facts.ConsumerKind, identityWriteCapability); err != nil {
		if errors.Is(err, api.ErrDenied) {
			return api.TaskRescueResult{}, fmt.Errorf("%w: %w", api.ErrDenied, err)
		}
		return api.TaskRescueResult{}, err
	}

	// An already-sealed task answers the replay shape; no second salvage, seal or
	// checkpoint write runs.
	if facts.Status == "succeeded" {
		return api.TaskRescueResult{TaskID: taskID, Status: "replayed", Replayed: true, Resource: firstResource(facts.Resources)}, nil
	}
	if facts.Status != "failed" {
		return api.TaskRescueResult{}, fmt.Errorf("%w: task status %q does not allow resave", api.ErrRecoveryStateConflict, facts.Status)
	}

	// Only a provider-succeeded, result-persistence-failed task carries
	// salvageable produced media here. A provider failure or an unregistered
	// half-produced result stays on the administrator recovery axis.
	if !facts.ProviderSucceeded || !facts.ResultPersistFailed {
		return api.TaskRescueResult{}, fmt.Errorf("%w: task has no salvageable produced media", api.ErrRecoveryStateConflict)
	}
	if len(facts.Resources) == 0 {
		return api.TaskRescueResult{}, fmt.Errorf("%w: produced media is not registered; contact an administrator", api.ErrRecoveryStateConflict)
	}

	orderID := strings.TrimSpace(facts.OrderID)
	if orderID == "" {
		return api.TaskRescueResult{}, fmt.Errorf("%w: task has no billing order", api.ErrRecoveryStateConflict)
	}
	order, err := t.billing.Order(ctx, orderID)
	if err != nil {
		return api.TaskRescueResult{}, errclass.Wrap(errclass.ClassUnavailable, "task.billing", "task rescue: order read unavailable", err)
	}
	if order.ID != orderID || order.UserID != principal.UserID {
		return api.TaskRescueResult{}, fmt.Errorf("%w: billing order does not belong to this task", api.ErrConflict)
	}
	if order.Status == "refunded" {
		// The owner self-service gate carries no billing decision: a refunded task
		// can be recovered only through the administrator recovery axis with an
		// explicit restore_charge / waive decision under a persisted idempotency key.
		return api.TaskRescueResult{}, api.ErrMediaRecoveryRefunded
	}

	checkpoint, err := decodeRescueCheckpoint(facts.CheckpointJSON)
	if err != nil {
		return api.TaskRescueResult{}, errclass.Wrap(errclass.ClassUnavailable, "task.store", "task rescue: checkpoint unavailable", err)
	}
	if checkpoint.ManualAttempts >= rescueMaxManualAttempts {
		return api.TaskRescueResult{}, fmt.Errorf("%w: resave attempt limit reached; contact an administrator", api.ErrConflict)
	}
	if !checkpoint.LastManualAt.IsZero() && now.Sub(checkpoint.LastManualAt) < rescueMinInterval {
		return api.TaskRescueResult{}, fmt.Errorf("%w: resave interval is at least one minute", api.ErrConflict)
	}

	if t.salvage == nil {
		return api.TaskRescueResult{}, errclass.Wrap(errclass.ClassUnavailable, "task.assets", "task rescue: assets salvage port not wired", api.ErrRecoveryUnavailable)
	}
	resource := facts.Resources[0]
	result, err := t.salvage.Salvage(ctx, api.TaskSalvageRequest{
		ResourceID:   resource.ID,
		OwnerUserID:  principal.UserID,
		Kind:         resource.Kind,
		ReferenceKey: "rescue:" + taskID,
	})
	if err != nil {
		return api.TaskRescueResult{}, errclass.Wrap(errclass.ClassUnavailable, "task.assets", "task rescue: media salvage failed", err)
	}
	sealed := api.TaskResource{ID: result.Resource.ID, Kind: result.Resource.Kind}

	checkpoint.ManualAttempts++
	checkpoint.LastManualAt = now
	checkpointJSON, err := json.Marshal(checkpoint)
	if err != nil {
		return api.TaskRescueResult{}, fmt.Errorf("%w: encode rescue checkpoint", api.ErrInvalid)
	}

	entry := auditmodel.Entry{
		ActorUserID: principal.UserID,
		Action:      api.AuditActionMediaRescue,
		TargetType:  api.AuditTargetTypeTask,
		TargetID:    taskID,
		Summary:     "owner resave persisted produced media",
	}
	moved, err := t.store.CompleteRecovered(ctx, taskID, principal.UserID, sealed, now, func(txn tx.Tx) error {
		if t.audit == nil {
			return nil
		}
		return t.audit.AppendTx(ctx, txn, entry)
	})
	if err != nil {
		return api.TaskRescueResult{}, errclass.Wrap(errclass.ClassUnavailable, "task.store", "task rescue: seal unavailable", err)
	}
	if !moved {
		return api.TaskRescueResult{}, fmt.Errorf("%w: task state changed during resave", api.ErrRecoveryStateConflict)
	}
	// The checkpoint write follows the seal; a missed increment can only
	// under-count the advisory attempt gate, never double-charge or unseal.
	if err := t.store.SaveRescueCheckpoint(ctx, principal.UserID, taskID, string(checkpointJSON), now); err != nil {
		return api.TaskRescueResult{}, errclass.Wrap(errclass.ClassUnavailable, "task.store", "task rescue: checkpoint unavailable", err)
	}

	return api.TaskRescueResult{TaskID: taskID, Status: "recovered", Replayed: false, Resource: &sealed}, nil
}

// decodeRescueCheckpoint parses the persisted manual-attempt checkpoint. An
// empty or unparseable checkpoint degrades to a fresh zero checkpoint; the
// eligibility facts themselves are never inferred from it.
func decodeRescueCheckpoint(raw string) (rescueCheckpoint, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return rescueCheckpoint{}, nil
	}
	var checkpoint rescueCheckpoint
	if err := json.Unmarshal([]byte(raw), &checkpoint); err != nil {
		return rescueCheckpoint{}, err
	}
	return checkpoint, nil
}

func firstResource(resources []api.TaskResource) *api.TaskResource {
	if len(resources) == 0 {
		return nil
	}
	out := resources[0]
	return &out
}
