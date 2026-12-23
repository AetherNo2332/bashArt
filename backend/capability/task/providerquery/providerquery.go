// axis: task.providerquery | root: T

// Package providerquery serves the read-only provider fact view of one task.
// It reads only the durable task snapshot through the store port: there is no
// provider, outbound or billing dependency, so answering a query can never
// send an upstream request or move task, order or lease state. The
// authenticated principal must own the task; a foreign or missing task is the
// same ErrNotFound.
package providerquery

import (
	"context"
	"fmt"
	"strings"

	"bashart/backend/capability/task/api"
)

type store interface {
	ReadTask(ctx context.Context, taskID string) (api.TaskSnapshot, error)
}

// Deps is the provider query facade's dependency statement.
type Deps struct {
	Store store
}

// T is the provider query facade.
type T struct {
	store store
}

// New validates the provider query dependencies.
func New(deps Deps) (*T, error) {
	if deps.Store == nil {
		return nil, fmt.Errorf("%w: provider query Store is required", api.ErrInvalid)
	}
	return &T{store: deps.Store}, nil
}

// Query projects the durable task snapshot onto the provider fact view. It
// performs a single owner-scoped read and no write; provider_request_id and
// provider_cancel_status are existing recorded facts, never a live upstream
// lookup.
func (t *T) Query(ctx context.Context, principal api.Principal, taskID string) (api.ProviderQuery, error) {
	if strings.TrimSpace(principal.UserID) == "" || principal.OwnerKind != "user" {
		return api.ProviderQuery{}, fmt.Errorf("%w: an owner user principal is required", api.ErrInvalid)
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return api.ProviderQuery{}, fmt.Errorf("%w: task id is required", api.ErrInvalid)
	}
	snapshot, err := t.store.ReadTask(ctx, taskID)
	if err != nil {
		return api.ProviderQuery{}, err
	}
	if snapshot.UserID != principal.UserID {
		return api.ProviderQuery{}, api.ErrNotFound
	}
	return api.ProviderQuery{
		TaskID:               snapshot.ID,
		Source:               api.ProviderQuerySourceLocal,
		Status:               snapshot.Execution.Status,
		Stage:                snapshot.Execution.Stage,
		Attempts:             snapshot.Execution.Attempts,
		ProviderRequestID:    snapshot.Execution.ProviderRequestID,
		ProviderCancelStatus: snapshot.Execution.ProviderCancelStatus,
		CancelRequested:      snapshot.Execution.CancelRequested,
		CancelRequestedAt:    snapshot.Execution.CancelRequestedAt,
		CancelReason:         snapshot.Execution.CancelReason,
		Error:                snapshot.Execution.Error,
		UpdatedAt:            snapshot.UpdatedAt,
		CompletedAt:          snapshot.CompletedAt,
	}, nil
}
