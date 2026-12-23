// axis: task.cancel | root: T

// Package cancel handles the single authorized cancellation entry of capability/
// task. It is a compare-and-set state machine over the durable task facts:
// queued work (or a running task whose lease already expired) becomes terminal
// canceled at once; a running task with a live lease records a durable cancel
// request that its worker observes on the next lease renewal; a task the
// provider already accepted also records that an upstream cancel is unresolved.
// Task never refunds and never re-dispatches from here: billing owns the single
// refund path and an unknown upstream outcome stays inspectable.
package cancel

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/task/api"
)

type store interface {
	LoadExecution(ctx context.Context, taskID string) (api.ExecutionTask, error)
	FinishCanceled(ctx context.Context, taskID string, epoch int64, fromStatus, actor, reason string, now time.Time) (bool, error)
	RequestCancel(ctx context.Context, taskID string, epoch int64, actor, reason string, providerAccepted bool, now time.Time) (bool, error)
}

type authorizer interface {
	AuthorizeCancel(ctx context.Context, principal api.Principal, target api.Target, consumerKind, capability string) error
}

// identityWriteCapability is the identity permission cancellation asks for: a
// cancel is a write-side decision on the task target. The task's semantic
// capability is not an identity permission.
const identityWriteCapability = "write"

// Deps is the cancel facade's complete dependency statement.
type Deps struct {
	Store      store
	Authorizer authorizer
	Now        func() time.Time
}

// T is the cancellation facade.
type T struct {
	store      store
	authorizer authorizer
	now        func() time.Time
}

// New validates the cancellation dependencies.
func New(deps Deps) (*T, error) {
	if deps.Store == nil || deps.Authorizer == nil || deps.Now == nil {
		return nil, fmt.Errorf("%w: cancel Store, Authorizer and Now are required", api.ErrInvalid)
	}
	return &T{store: deps.Store, authorizer: deps.Authorizer, now: deps.Now}, nil
}

// cancelAttempts bounds the compare-and-set retry loop. A concurrent claimant
// or completion changes the epoch/status between the read and the conditional
// write; the loop then re-reads the durable state and applies the rule for the
// new state instead of guessing.
const cancelAttempts = 6

// Cancel authorizes the acting owner against the durable task owner and the
// consuming domain's current owner fact, then applies the state rule for the
// task's live status. A terminal task is a conflict; repeated cancellation of
// a canceled task or of an already requested running task is an idempotent
// replay. No path writes a settled amount or calls billing.
func (t *T) Cancel(ctx context.Context, principal api.Principal, taskID, reason string) (api.Handle, error) {
	if strings.TrimSpace(principal.UserID) == "" || principal.OwnerKind != "user" {
		return api.Handle{}, fmt.Errorf("%w: an owner user principal is required", api.ErrInvalid)
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return api.Handle{}, fmt.Errorf("%w: task id is required", api.ErrInvalid)
	}
	reason = strings.TrimSpace(reason)
	for attempt := 0; attempt < cancelAttempts; attempt++ {
		task, err := t.store.LoadExecution(ctx, taskID)
		if err != nil {
			if errors.Is(err, api.ErrNotFound) {
				return api.Handle{}, api.ErrNotFound
			}
			return api.Handle{}, err
		}
		// Cross-owner cancellation is indistinguishable from a missing task.
		if task.UserID != principal.UserID {
			return api.Handle{}, api.ErrNotFound
		}
		if err := t.authorizer.AuthorizeCancel(ctx, principal,
			api.Target{Kind: task.TargetKind, ID: task.TargetID}, task.ConsumerKind, identityWriteCapability); err != nil {
			if errors.Is(err, api.ErrDenied) {
				return api.Handle{}, fmt.Errorf("%w: %w", api.ErrDenied, err)
			}
			return api.Handle{}, err
		}
		now := t.now().UTC()
		switch task.Status {
		case "canceled":
			return api.Handle{TaskID: taskID, OrderID: task.BillingOrderID, Status: "canceled", Replayed: true,
				CancelRequested: true, ProviderCancelStatus: task.ProviderCancelStatus}, nil
		case "succeeded", "failed":
			return api.Handle{TaskID: taskID, OrderID: task.BillingOrderID, Status: task.Status,
					CancelRequested:      !task.CancelRequestedAt.IsZero(),
					ProviderCancelStatus: task.ProviderCancelStatus},
				fmt.Errorf("%w: task is already %s", api.ErrConflict, task.Status)
		case "queued":
			changed, err := t.store.FinishCanceled(ctx, taskID, task.TaskEpoch, "queued", principal.UserID, reason, now)
			if err != nil {
				return api.Handle{}, err
			}
			if changed {
				return api.Handle{TaskID: taskID, OrderID: task.BillingOrderID, Status: "canceled", CancelRequested: true}, nil
			}
		case "running":
			if strings.TrimSpace(task.LeaseOwner) == "" || !task.LeaseExpiresAt.After(now) {
				changed, err := t.store.FinishCanceled(ctx, taskID, task.TaskEpoch, "running", principal.UserID, reason, now)
				if err != nil {
					return api.Handle{}, err
				}
				if changed {
					return api.Handle{TaskID: taskID, OrderID: task.BillingOrderID, Status: "canceled",
						CancelRequested: true, ProviderCancelStatus: task.ProviderCancelStatus}, nil
				}
				continue
			}
			if !task.CancelRequestedAt.IsZero() {
				return api.Handle{TaskID: taskID, OrderID: task.BillingOrderID, Status: "running", CancelRequested: true,
					ProviderCancelStatus: task.ProviderCancelStatus, Replayed: true}, nil
			}
			providerAccepted := strings.TrimSpace(task.ProviderRequestID) != ""
			changed, err := t.store.RequestCancel(ctx, taskID, task.TaskEpoch, principal.UserID, reason, providerAccepted, now)
			if err != nil {
				return api.Handle{}, err
			}
			if !changed {
				continue
			}
			result := api.Handle{TaskID: taskID, OrderID: task.BillingOrderID, Status: "running", CancelRequested: true}
			if providerAccepted {
				result.ProviderCancelStatus = "requested"
			}
			return result, nil
		default:
			return api.Handle{}, fmt.Errorf("%w: task status %q cannot be canceled", api.ErrConflict, task.Status)
		}
	}
	return api.Handle{}, fmt.Errorf("%w: cancellation contended with a concurrent transition", api.ErrConflict)
}
