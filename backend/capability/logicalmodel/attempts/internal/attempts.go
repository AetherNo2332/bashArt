package internal

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/logicalmodel/api"
)

// Store is the internal attempt port.
type Store interface {
	InsertAttempt(ctx context.Context, attempt api.RouteAttempt) (api.RouteAttempt, error)
	AttemptByID(ctx context.Context, id string) (api.RouteAttempt, error)
	LatestAttempt(ctx context.Context, taskID string, routeRun int) (api.RouteAttempt, error)
	UpdateAttempt(ctx context.Context, attempt api.RouteAttempt, expected api.DispatchState) error
}

// Deps is the internal dependency statement.
type Deps struct {
	Store Store
	Now   func() time.Time
}

// T enforces dispatch transitions.
type T struct {
	store Store
	now   func() time.Time
}

// New validates the port.
func New(deps Deps) (*T, error) {
	if deps.Store == nil {
		return nil, errors.New("logicalmodel/attempts: Store is required")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &T{store: deps.Store, now: now}, nil
}

// Start creates the selected attempt in not_sent state. The unique
// (task_id, route_run, attempt_number) index makes the replay return the row.
func (t *T) Start(ctx context.Context, attempt api.RouteAttempt) (api.RouteAttempt, error) {
	if strings.TrimSpace(attempt.TaskID) == "" || attempt.AttemptNumber < 1 || attempt.RouteRun < 0 {
		return api.RouteAttempt{}, fmt.Errorf("%w: invalid attempt identity", api.ErrInvalid)
	}
	if attempt.DispatchState == "" {
		attempt.DispatchState = api.DispatchNotSent
	}
	if attempt.DispatchState != api.DispatchNotSent {
		return api.RouteAttempt{}, fmt.Errorf("%w: a new attempt must start not_sent", api.ErrInvalidState)
	}
	if attempt.Status == "" {
		attempt.Status = "selected"
	}
	if attempt.StartedAt.IsZero() {
		attempt.StartedAt = t.now().UTC()
	}
	return t.store.InsertAttempt(ctx, attempt)
}

// Advance applies the legal transition table and makes "accepted" require a
// provider request id.
func (t *T) Advance(ctx context.Context, id string, state api.DispatchState, providerRequestID, code, message string) (api.RouteAttempt, error) {
	attempt, err := t.store.AttemptByID(ctx, id)
	if err != nil {
		return api.RouteAttempt{}, err
	}
	providerRequestID = strings.TrimSpace(providerRequestID)
	if state == attempt.DispatchState {
		return attempt, nil
	}
	if state == api.DispatchAccepted && providerRequestID == "" {
		return api.RouteAttempt{}, api.ErrRouteDispatchUncertain
	}
	allowed := false
	switch attempt.DispatchState {
	case api.DispatchNotSent:
		allowed = state == api.DispatchSubmissionUnknown
	case api.DispatchSubmissionUnknown:
		allowed = state == api.DispatchAccepted || state == api.DispatchRejectedNoJob
	case api.DispatchAccepted, api.DispatchRejectedNoJob:
		allowed = false
	default:
		allowed = false
	}
	if !allowed {
		return api.RouteAttempt{}, fmt.Errorf("%w: %s -> %s", api.ErrInvalidState, attempt.DispatchState, state)
	}
	previousState := attempt.DispatchState
	attempt.DispatchState = state
	if providerRequestID != "" {
		attempt.ProviderRequestID = providerRequestID
	}
	attempt.FailureCode, attempt.FailureMessage = code, message
	if state == api.DispatchAccepted {
		attempt.Status = "accepted"
	} else if state == api.DispatchRejectedNoJob {
		attempt.Status = "rejected"
	} else {
		attempt.Status = "dispatching"
	}
	if state == api.DispatchAccepted || state == api.DispatchRejectedNoJob {
		attempt.CompletedAt = t.now().UTC()
	}
	if err := t.store.UpdateAttempt(ctx, attempt, previousState); err != nil {
		return api.RouteAttempt{}, err
	}
	return attempt, nil
}

// Recover reads the latest attempt and refuses to create again when dispatch
// was ambiguous. The bool is true only when the caller must skip create and
// resume by provider_request_id.
func (t *T) Recover(ctx context.Context, taskID string, routeRun, attempts int) (api.RouteAttempt, bool, error) {
	attempt, err := t.store.LatestAttempt(ctx, taskID, routeRun)
	if err != nil {
		return api.RouteAttempt{}, false, err
	}
	if attempts > 1 && strings.TrimSpace(attempt.ProviderRequestID) == "" {
		return api.RouteAttempt{}, false, fmt.Errorf("%w: attempts=%d without a provider_request_id", api.ErrRouteDispatchUncertain, attempts)
	}
	switch attempt.DispatchState {
	case api.DispatchAccepted:
		if strings.TrimSpace(attempt.ProviderRequestID) == "" {
			return api.RouteAttempt{}, false, fmt.Errorf("%w: accepted attempt has no provider_request_id", api.ErrRouteDispatchUncertain)
		}
		return attempt, true, nil
	case api.DispatchSubmissionUnknown:
		if strings.TrimSpace(attempt.ProviderRequestID) == "" {
			return api.RouteAttempt{}, false, fmt.Errorf("%w: submission outcome is ambiguous", api.ErrRouteDispatchUncertain)
		}
		return attempt, true, nil
	case api.DispatchNotSent, api.DispatchRejectedNoJob:
		return attempt, false, nil
	default:
		return api.RouteAttempt{}, false, fmt.Errorf("%w: unknown dispatch state %q", api.ErrInvalidState, attempt.DispatchState)
	}
}
