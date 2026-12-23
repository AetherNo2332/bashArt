// axis: task.delivery | root: Router

// Package delivery runs the dispatch side of capability/task's durable
// terminal-result outbox. The terminal task write enqueues the result in the
// same transaction; this facade claims due rows with a lease, calls the
// consumer sink registered by assembly, then marks delivered or records a
// retryable failure. Exactly one lease holder dispatches a due row at a time;
// a consumer de-duplicates by the stable task id and terminal receipt.
package delivery

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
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

// ResultSink is the consumer callback seam. The task capability remains the
// durable owner of delivery state; the consumer handles its own writeback and
// must de-duplicate by the stable task id and terminal completion.
type ResultSink interface {
	Deliver(ctx context.Context, taskID string, completion api.Completion) error
}

var (
	// ErrInvalidSink rejects a blank consumer kind or a nil sink.
	ErrInvalidSink = errors.New("task/delivery: consumer kind and sink must be non-empty")
	// ErrDuplicateSink rejects a second registration for the same consumer.
	ErrDuplicateSink = errors.New("task/delivery: result sink is already registered")
	// ErrUnknownConsumer rejects delivery when no sink is registered.
	ErrUnknownConsumer = errors.New("task/delivery: no result sink registered for consumer")
)

// Router is the single result-sink registry of capability/task. Its zero value
// is ready to use and remains visible through delivery.T after construction:
// assembly injects the same *Router into task.New and later calls Register for
// Workbench/Canvas/Drama/Agent consumers. Register and Deliver are safe for
// concurrent use; Deliver copies the sink under the read lock and invokes it
// after releasing the lock, so a slow consumer cannot block registrations.
type Router struct {
	mu    sync.RWMutex
	sinks map[string]ResultSink
}

func nilResultSink(sink ResultSink) bool {
	if sink == nil {
		return true
	}
	value := reflect.ValueOf(sink)
	switch value.Kind() {
	case reflect.Ptr, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan:
		return value.IsNil()
	}
	return false
}

// Register adds one consumer sink. It accepts post-construction registration,
// trims the consumer kind, and fails explicitly for a blank consumer, a nil
// sink, or a duplicate consumer kind.
func (r *Router) Register(consumer string, sink ResultSink) error {
	if r == nil {
		return fmt.Errorf("%w: router is nil", ErrInvalidSink)
	}
	consumer = strings.TrimSpace(consumer)
	if consumer == "" || nilResultSink(sink) {
		return ErrInvalidSink
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sinks == nil {
		r.sinks = make(map[string]ResultSink)
	}
	if _, exists := r.sinks[consumer]; exists {
		return fmt.Errorf("%w: %q", ErrDuplicateSink, consumer)
	}
	r.sinks[consumer] = sink
	return nil
}

// Deliver routes one terminal completion to the registered consumer. An empty
// router and an unknown consumer both fail closed with ErrUnknownConsumer.
func (r *Router) Deliver(ctx context.Context, consumer, taskID string, completion api.Completion) error {
	if r == nil {
		return fmt.Errorf("%w: router is nil", ErrUnknownConsumer)
	}
	consumer = strings.TrimSpace(consumer)
	r.mu.RLock()
	sink, ok := r.sinks[consumer]
	r.mu.RUnlock()
	if !ok || nilResultSink(sink) {
		return fmt.Errorf("%w: %q", ErrUnknownConsumer, consumer)
	}
	return sink.Deliver(ctx, taskID, completion)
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
