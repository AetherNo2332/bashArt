// Package retry hardens the retry ceiling. A retry without an idempotency row,
// without an explicitly authorized maximum charge, or without a valid billing
// order fails closed. There is no silent nil return in those cases.
package retry

import (
	"context"
	"fmt"
	"strings"

	"bashart/backend/capability/task/api"
)

type store interface {
	LoadRetry(ctx context.Context, userID, taskID string) (maxCharge int64, maxChargeSet, mediaRecovery bool, billingOrderID string, found bool, err error)
}

type billing interface {
	Order(ctx context.Context, orderID string) (api.Order, error)
}

// Deps is the retry facade's dependency statement.
type Deps struct {
	Store   store
	Billing billing
}

// T is the retry-cap facade.
type T struct {
	store   store
	billing billing
}

// New validates the retry dependencies.
func New(deps Deps) (*T, error) {
	if deps.Store == nil || deps.Billing == nil {
		return nil, fmt.Errorf("%w: retry Store and Billing are required", api.ErrInvalid)
	}
	return &T{store: deps.Store, billing: deps.Billing}, nil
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
			return 0, fmt.Errorf("%w: refunded task cannot be re-executed for media recovery", api.ErrMediaRecoveryRefunded)
		}
		return 0, fmt.Errorf("%w: refunded billing order is not a valid retry base", api.ErrRetryCapUnavailable)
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
