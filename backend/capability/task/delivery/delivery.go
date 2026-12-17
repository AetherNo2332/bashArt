// Package delivery owns the dispatch side of capability/task's durable
// terminal-result outbox. The terminal task write enqueues the result in the
// same transaction; this facade claims due rows with a lease, calls the
// consumer sink registered by assembly, then marks delivered or records a
// retryable failure. Exactly one lease holder dispatches a due row at a time;
// a consumer de-duplicates by the stable task id and terminal receipt.
package delivery

import (
	"context"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/task/api"
)

type store interface {
	ListDueDeliveries(ctx context.Context, now time.Time, limit int) ([]api.TaskSnapshot, error)
	ClaimDelivery(ctx context.Context, taskID, workerID string, now time.Time, lease time.Duration) (bool, error)
	MarkDelivered(ctx context.Context, taskID, workerID string, now time.Time) (bool, error)
	RecordDeliveryFailure(ctx context.Context, taskID, workerID, state, lastError string, next, now time.Time) (bool, error)
}

type router interface {
	Deliver(ctx context.Context, consumer, taskID string, completion api.Completion) error
}

// Deps is the delivery facade's complete dependency statement.
type Deps struct {
	Store  store
	Router router
	Now    func() time.Time
}

// T is the terminal-result delivery facade.
type T struct {
	store  store
	router router
	now    func() time.Time
}

const (
	defaultLease = 30 * time.Second
	maxAttempts  = 8
	baseBackoff  = 5 * time.Second
	maxBackoff   = 30 * time.Minute
)

// New validates the delivery dependencies.
func New(deps Deps) (*T, error) {
	if deps.Store == nil || deps.Router == nil || deps.Now == nil {
		return nil, fmt.Errorf("%w: delivery Store, Router and Now are required", api.ErrInvalid)
	}
	return &T{store: deps.Store, router: deps.Router, now: deps.Now}, nil
}

// DeliverPending claims and dispatches at most limit due pending deliveries.
// A sink error is not lost: the row keeps a durable attempt count, its last
// error and the next due time; after maxAttempts the state becomes "failed"
// for inspection instead of infinite retry. It returns the number marked
// delivered in this call.
func (t *T) DeliverPending(ctx context.Context, workerID string, limit int) (int, error) {
	if strings.TrimSpace(workerID) == "" {
		return 0, fmt.Errorf("%w: delivery worker id is required", api.ErrInvalid)
	}
	if limit <= 0 {
		limit = 10
	}
	now := t.now().UTC()
	due, err := t.store.ListDueDeliveries(ctx, now, limit)
	if err != nil {
		return 0, err
	}
	delivered := 0
	for _, snapshot := range due {
		if err := ctx.Err(); err != nil {
			return delivered, err
		}
		claimed, err := t.store.ClaimDelivery(ctx, snapshot.ID, workerID, now, defaultLease)
		if err != nil {
			return delivered, err
		}
		if !claimed {
			continue
		}
		completion := completionOf(snapshot)
		deliverErr := t.router.Deliver(ctx, snapshot.ConsumerKind, snapshot.ID, completion)
		finishedAt := t.now().UTC()
		if deliverErr == nil {
			ok, err := t.store.MarkDelivered(ctx, snapshot.ID, workerID, finishedAt)
			if err != nil {
				return delivered, err
			}
			if ok {
				delivered++
			}
			continue
		}
		attempts := snapshot.Execution.DeliveryAttempts + 1
		state := "pending"
		next := finishedAt.Add(backoff(attempts))
		if attempts >= maxAttempts {
			state = "failed"
			next = finishedAt
		}
		if _, err := t.store.RecordDeliveryFailure(ctx, snapshot.ID, workerID, state,
			deliverErr.Error(), next, finishedAt); err != nil {
			return delivered, err
		}
	}
	return delivered, nil
}

// completionOf rebuilds the terminal completion from the durable task snapshot
// written with the terminal state. The sink receives the status, error text and
// result payload; it never receives a settled amount.
func completionOf(snapshot api.TaskSnapshot) api.Completion {
	status := strings.ToLower(strings.TrimSpace(snapshot.Execution.Status))
	if status == "cancelled" {
		status = "canceled"
	}
	completion := api.Completion{
		Status: status, Error: snapshot.Execution.Error, Resources: snapshot.Resources,
		OwnerUserID: snapshot.UserID, BusinessRef: snapshot.BusinessRef,
	}
	if len(snapshot.Result) > 0 {
		completion.ResultJSON = string(snapshot.Result)
	}
	return completion
}

func backoff(attempt int) time.Duration {
	if attempt <= 1 {
		return baseBackoff
	}
	delay := baseBackoff
	for i := 1; i < attempt; i++ {
		if delay >= maxBackoff {
			return maxBackoff
		}
		delay *= 2
	}
	if delay > maxBackoff {
		return maxBackoff
	}
	return delay
}
