package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/task/api"
)

type failure struct {
	taskID, workerID, state, lastError string
	next, now                          time.Time
}

type fakeStore struct {
	due         []api.TaskSnapshot
	claimable   bool
	claimCalls  int
	claimed     []string
	delivered   []string
	deliveredAt []time.Time
	failures    []failure
}

func (s *fakeStore) ListDueDeliveries(context.Context, time.Time, int) ([]api.TaskSnapshot, error) {
	return s.due, nil
}
func (s *fakeStore) ClaimDelivery(_ context.Context, taskID, _ string, _ time.Time, _ time.Duration) (bool, error) {
	s.claimCalls++
	if !s.claimable {
		return false, nil
	}
	s.claimed = append(s.claimed, taskID)
	return true, nil
}
func (s *fakeStore) MarkDelivered(_ context.Context, taskID, _ string, now time.Time) (bool, error) {
	s.delivered = append(s.delivered, taskID)
	s.deliveredAt = append(s.deliveredAt, now)
	return true, nil
}
func (s *fakeStore) RecordDeliveryFailure(_ context.Context, taskID, workerID, state, lastError string, next, now time.Time) (bool, error) {
	s.failures = append(s.failures, failure{taskID: taskID, workerID: workerID, state: state, lastError: lastError, next: next, now: now})
	return true, nil
}

type fakeRouter struct {
	calls        int
	lastConsumer string
	lastTaskID   string
	completion   api.Completion
	err          error
}

func (r *fakeRouter) Deliver(_ context.Context, consumer, taskID string, completion api.Completion) error {
	r.calls++
	r.lastConsumer, r.lastTaskID, r.completion = consumer, taskID, completion
	return r.err
}

func fixture() (*T, *fakeStore, *fakeRouter, time.Time) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	store := &fakeStore{claimable: true, due: []api.TaskSnapshot{{
		ID: "task-1", UserID: "owner-1", ConsumerKind: "workbench", BusinessRef: "business-1",
		Execution: api.Execution{Status: "succeeded", DeliveryState: "pending"},
		Result:    json.RawMessage(`{"ok":true}`),
		Resources: []api.Resource{{ID: "res-1", Kind: "image"}},
	}}}
	router := &fakeRouter{}
	svc, err := New(Deps{Store: store, Router: router, Now: func() time.Time { return now }})
	if err != nil {
		panic(err)
	}
	return svc, store, router, now
}

func TestDeliverPending_ClaimsDispatchesAndMarksDelivered(t *testing.T) {
	svc, store, router, now := fixture()
	delivered, err := svc.DeliverPending(context.Background(), "dispatcher-1", 5)
	if err != nil || delivered != 1 {
		t.Fatalf("delivered=%d err=%v", delivered, err)
	}
	if router.calls != 1 || router.lastConsumer != "workbench" || router.lastTaskID != "task-1" {
		t.Fatalf("router call = consumer %q task %q calls %d", router.lastConsumer, router.lastTaskID, router.calls)
	}
	if router.completion.Status != "succeeded" || router.completion.ResultJSON != `{"ok":true}` ||
		len(router.completion.Resources) != 1 || router.completion.OwnerUserID != "owner-1" ||
		router.completion.BusinessRef != "business-1" {
		t.Fatalf("completion = %+v", router.completion)
	}
	if len(store.delivered) != 1 || !store.deliveredAt[0].Equal(now) {
		t.Fatalf("mark delivered = %v at %v", store.delivered, store.deliveredAt)
	}
}

func TestDeliverPending_ClaimedByAnotherIsSkipped(t *testing.T) {
	svc, store, router, _ := fixture()
	store.claimable = false
	delivered, err := svc.DeliverPending(context.Background(), "dispatcher-1", 5)
	if err != nil || delivered != 0 {
		t.Fatalf("delivered=%d err=%v", delivered, err)
	}
	if router.calls != 0 || len(store.delivered) != 0 {
		t.Fatalf("unclaimed delivery dispatched: router=%d delivered=%v", router.calls, store.delivered)
	}
}

func TestDeliverPending_SinkFailureRecordsBackoffThenCeiling(t *testing.T) {
	svc, store, router, now := fixture()
	router.err = errors.New("consumer sink unavailable")
	if delivered, err := svc.DeliverPending(context.Background(), "dispatcher-1", 5); err != nil || delivered != 0 {
		t.Fatalf("delivered=%d err=%v", delivered, err)
	}
	if len(store.failures) != 1 || store.failures[0].state != "pending" ||
		store.failures[0].lastError != "consumer sink unavailable" ||
		!store.failures[0].next.Equal(now.Add(5*time.Second)) {
		t.Fatalf("failure = %+v", store.failures)
	}
	// Attempts at the ceiling become terminal "failed" for inspection.
	store.due[0].Execution.DeliveryAttempts = maxAttempts - 1
	if _, err := svc.DeliverPending(context.Background(), "dispatcher-1", 5); err != nil {
		t.Fatal(err)
	}
	if len(store.failures) != 2 || store.failures[1].state != "failed" {
		t.Fatalf("ceiling failure = %+v", store.failures)
	}
}

func TestDeliverPending_RequiresWorker(t *testing.T) {
	svc, _, _, _ := fixture()
	if _, err := svc.DeliverPending(context.Background(), "  ", 5); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("blank worker err=%v", err)
	}
}
