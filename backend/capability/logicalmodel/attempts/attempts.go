// axis: logicalmodel.attempts | root: T

package attempts

import (
	"context"
	"time"

	"bashart/backend/capability/logicalmodel/api"
	"bashart/backend/capability/logicalmodel/attempts/internal"
)

// Store is the narrow attempt-journal port.
type Store interface {
	InsertAttempt(ctx context.Context, attempt api.RouteAttempt) (api.RouteAttempt, error)
	AttemptByID(ctx context.Context, id string) (api.RouteAttempt, error)
	LatestAttempt(ctx context.Context, taskID string, routeRun int) (api.RouteAttempt, error)
	UpdateAttempt(ctx context.Context, attempt api.RouteAttempt, expected api.DispatchState) error
}

// Deps is the complete dependency statement.
type Deps struct {
	Store Store
	Now   func() time.Time
}

// T guards dispatch-state transitions and duplicate-dispatch uncertainty.
type T struct {
	inner *internal.T
}

// New validates the dependency statement.
func New(deps Deps) (*T, error) {
	inner, err := internal.New(internal.Deps{Store: deps.Store, Now: deps.Now})
	if err != nil {
		return nil, err
	}
	return &T{inner: inner}, nil
}

// Start idempotently creates the not_sent journal row.
func (t *T) Start(ctx context.Context, attempt api.RouteAttempt) (api.RouteAttempt, error) {
	return t.inner.Start(ctx, attempt)
}

// Advance applies one legal dispatch-state transition.
func (t *T) Advance(ctx context.Context, id string, state api.DispatchState, providerRequestID, code, message string) (api.RouteAttempt, error) {
	return t.inner.Advance(ctx, id, state, providerRequestID, code, message)
}

// Recover returns the latest attempt and whether to skip create and resume poll.
func (t *T) Recover(ctx context.Context, taskID string, routeRun, attempts int) (api.RouteAttempt, bool, error) {
	return t.inner.Recover(ctx, taskID, routeRun, attempts)
}
