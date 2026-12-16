package workerhttp

import (
	"context"
	"errors"
	"fmt"
	"time"

	"bashart/backend/capability/agent/store"
	identityapi "bashart/backend/capability/identity/api"
	taskapi "bashart/backend/capability/task/api"
)

// DispatcherDeps is the dispatch tick's external dependency statement: the
// agent store, identity principal issuer and the Task control-lease submitter.
type DispatcherDeps struct {
	Store              *store.S
	TaskPrincipal      func(ctx context.Context, userID string) (identityapi.Principal, error)
	SubmitControlLease func(ctx context.Context, principal taskapi.Principal, submission taskapi.Submission) (taskapi.Handle, error)
	Now                func() time.Time
	NewID              func() (string, error)
}

// Dispatcher turns ready queued messages into a Run plus its unbilled
// agent.run control lease: ClaimQueuedMessage → StartRunForMessage →
// SubmitControlLease. A tick only claims what is dispatchable; all CAS
// conditions are checked again by the store.
type Dispatcher struct {
	deps DispatcherDeps
}

// NewDispatcher validates the dependency statement.
func NewDispatcher(deps DispatcherDeps) (*Dispatcher, error) {
	if deps.Store == nil || deps.TaskPrincipal == nil || deps.SubmitControlLease == nil || deps.Now == nil || deps.NewID == nil {
		return nil, errors.New("agent/workerhttp: dispatcher requires Store, TaskPrincipal, SubmitControlLease, Now and NewID")
	}
	return &Dispatcher{deps: deps}, nil
}

func identityToTaskPrincipal(p identityapi.Principal) taskapi.Principal {
	caps := make([]string, 0, len(p.Capabilities))
	for _, c := range p.Capabilities {
		caps = append(caps, string(c))
	}
	return taskapi.Principal{
		UserID: p.UserID, SessionID: p.SessionID, OwnerKind: p.OwnerKind, Actor: p.Actor,
		Role: p.Role, Status: p.Status, Capabilities: caps, IssuedAt: p.IssuedAt, ExpiresAt: p.ExpiresAt,
	}
}

// Tick dispatches up to limit ready queued messages. It returns the number of
// runs bound; a task-submit failure is returned after the run was bound (the
// caller can retry the same Task idempotency key rather than starting a second
// run).
func (d *Dispatcher) Tick(ctx context.Context, limit int) (int, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	ready, err := d.deps.Store.NextDispatchableMessages(ctx, limit)
	if err != nil {
		return 0, err
	}
	processed := 0
	for _, item := range ready {
		q, _, err := d.deps.Store.GetQueue(ctx, item.UserID, item.SessionID)
		if err != nil {
			return processed, err
		}
		msg, err := d.deps.Store.ClaimQueuedMessage(ctx, item.UserID, item.SessionID, item.MessageID, q.Revision)
		if err != nil {
			if errors.Is(err, store.ErrConflict) || errors.Is(err, store.ErrQueuePaused) {
				continue
			}
			return processed, err
		}
		runID, err := d.deps.NewID()
		if err != nil {
			return processed, err
		}
		run, err := d.deps.Store.StartRunForMessage(ctx, item.UserID, item.SessionID, msg.ID, store.Run{ID: runID})
		if err != nil {
			return processed, err
		}
		principal, err := d.deps.TaskPrincipal(ctx, item.UserID)
		if err != nil {
			return processed, err
		}
		if principal.UserID != item.UserID || principal.Status != "active" {
			return processed, fmt.Errorf("agent/workerhttp: dispatch principal for %s is not the active owner", item.UserID)
		}
		taskPrincipal := identityToTaskPrincipal(principal)
		handle, err := d.deps.SubmitControlLease(ctx, taskPrincipal, taskapi.Submission{
			Target: taskapi.Target{Kind: "agent", ID: item.UserID}, ConsumerKind: "agent",
			BusinessRef: run.ID, IdempotencyKey: "agent.run:" + run.ID,
			Intent: taskapi.Intent{Capability: "agent.run", Operation: "run"},
		})
		if err != nil {
			return processed, fmt.Errorf("agent/workerhttp: submit run control lease for %s: %w", run.ID, err)
		}
		if handle.TaskID == "" {
			return processed, fmt.Errorf("agent/workerhttp: submit run control lease for %s returned no task id", run.ID)
		}
		processed++
	}
	return processed, nil
}
