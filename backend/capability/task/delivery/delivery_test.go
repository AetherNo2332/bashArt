package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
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
		Resources: []api.TaskResource{{ID: "res-1", Kind: "image"}},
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
	if router.completion.Status != "succeeded" || string(router.completion.ResultJSON) != `{"ok":true}` ||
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

type recordingSink struct {
	mu         sync.Mutex
	calls      int
	taskID     string
	completion api.Completion
	err        error
}

func (s *recordingSink) Deliver(_ context.Context, taskID string, completion api.Completion) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	s.taskID = taskID
	s.completion = completion
	return s.err
}

type funcSink func(context.Context, string, api.Completion) error

func (f funcSink) Deliver(ctx context.Context, taskID string, completion api.Completion) error {
	return f(ctx, taskID, completion)
}

func TestRouterZeroValueAcceptsPostConstructionRegistration(t *testing.T) {
	ctx := context.Background()
	var router Router
	if err := router.Deliver(ctx, "workbench", "task-1", api.Completion{Status: "succeeded"}); !errors.Is(err, ErrUnknownConsumer) {
		t.Fatalf("empty router unknown consumer err = %v", err)
	}
	sink := &recordingSink{}
	if err := router.Register(" workbench ", sink); err != nil {
		t.Fatalf("post-construction Register: %v", err)
	}
	if err := router.Deliver(ctx, "workbench", "task-1", api.Completion{Status: "succeeded"}); err != nil {
		t.Fatalf("Deliver: %v", err)
	}
	if sink.calls != 1 || sink.taskID != "task-1" || sink.completion.Status != "succeeded" {
		t.Fatalf("sink received calls=%d task=%q completion=%+v", sink.calls, sink.taskID, sink.completion)
	}
	if err := router.Register("workbench", &recordingSink{}); !errors.Is(err, ErrDuplicateSink) {
		t.Fatalf("duplicate Register err = %v", err)
	}
	if err := router.Register("", sink); !errors.Is(err, ErrInvalidSink) {
		t.Fatalf("blank consumer err = %v", err)
	}
	if err := router.Register("nil", nil); !errors.Is(err, ErrInvalidSink) {
		t.Fatalf("nil sink err = %v", err)
	}
	var typedNil *recordingSink
	if err := router.Register("typed-nil", typedNil); !errors.Is(err, ErrInvalidSink) {
		t.Fatalf("typed nil sink err = %v", err)
	}
	if err := router.Deliver(ctx, "missing", "task-1", api.Completion{}); !errors.Is(err, ErrUnknownConsumer) {
		t.Fatalf("unknown consumer err = %v", err)
	}
}

func TestDeliverySeesSinkRegisteredAfterNew(t *testing.T) {
	svc, store, _, now := fixture()
	_ = svc
	router := &Router{}
	service, err := New(Deps{Store: store, Router: router, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	// Register after delivery.New was constructed: the same Router instance is
	// visible because Deps.Router holds the interface to this pointer.
	sink := &recordingSink{}
	if err := router.Register("workbench", sink); err != nil {
		t.Fatal(err)
	}
	delivered, err := service.DeliverPending(context.Background(), "dispatcher-1", 5)
	if err != nil || delivered != 1 || sink.calls != 1 {
		t.Fatalf("post-registration delivery: delivered=%d calls=%d err=%v", delivered, sink.calls, err)
	}
}

func TestDeliveryRouterSinkFailureStillRecordsPendingBackoff(t *testing.T) {
	_, store, _, now := fixture()
	router := &Router{}
	failing := &recordingSink{err: errors.New("sink unavailable")}
	if err := router.Register("workbench", failing); err != nil {
		t.Fatal(err)
	}
	service, err := New(Deps{Store: store, Router: router, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	if delivered, err := service.DeliverPending(context.Background(), "dispatcher-1", 5); err != nil || delivered != 0 {
		t.Fatalf("failing sink: delivered=%d err=%v", delivered, err)
	}
	if len(store.delivered) != 0 || len(store.failures) != 1 || store.failures[0].state != "pending" ||
		store.failures[0].lastError != "sink unavailable" || !store.failures[0].next.Equal(now.Add(5*time.Second)) {
		t.Fatalf("failure ledger = delivered=%v failures=%+v", store.delivered, store.failures)
	}
}

func TestDeliveryRouterRetryAfterFailureDeliversExactlyOnce(t *testing.T) {
	_, store, _, now := fixture()
	router := &Router{}
	failing := &recordingSink{err: errors.New("sink unavailable")}
	if err := router.Register("workbench", failing); err != nil {
		t.Fatal(err)
	}
	service, err := New(Deps{Store: store, Router: router, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	if delivered, err := service.DeliverPending(context.Background(), "dispatcher-1", 5); err != nil || delivered != 0 {
		t.Fatalf("first attempt delivered=%d err=%v", delivered, err)
	}
	if len(store.failures) != 1 || len(store.delivered) != 0 {
		t.Fatalf("first attempt ledger failures=%d delivered=%v", len(store.failures), store.delivered)
	}
	// The same due task is retried after backoff and the consumer succeeds.
	// A duplicate delivery pass must not invoke the sink a second time.
	failing.err = nil
	if delivered, err := service.DeliverPending(context.Background(), "dispatcher-1", 5); err != nil || delivered != 1 {
		t.Fatalf("retry delivered=%d err=%v", delivered, err)
	}
	if failing.calls != 2 || len(store.delivered) != 1 || store.delivered[0] != "task-1" {
		t.Fatalf("retry sink calls=%d delivered=%v", failing.calls, store.delivered)
	}
	store.due = nil
	if delivered, err := service.DeliverPending(context.Background(), "dispatcher-1", 5); err != nil || delivered != 0 {
		t.Fatalf("empty replay delivered=%d err=%v", delivered, err)
	}
	if failing.calls != 2 || len(store.delivered) != 1 {
		t.Fatalf("replay invoked sink again: calls=%d delivered=%v", failing.calls, store.delivered)
	}
}

func TestRouterConcurrentRegisterAndDeliver(t *testing.T) {
	ctx := context.Background()
	router := &Router{}
	var baseCalls atomic.Int64
	if err := router.Register("base", funcSink(func(context.Context, string, api.Completion) error {
		baseCalls.Add(1)
		return nil
	})); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			name := "consumer-" + string(rune('a'+i))
			if err := router.Register(name, &recordingSink{}); err != nil {
				t.Errorf("concurrent Register %s: %v", name, err)
			}
			_ = router.Deliver(ctx, name, "task", api.Completion{Status: "succeeded"})
		}()
	}
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := router.Deliver(ctx, "base", "task", api.Completion{Status: "succeeded"}); err != nil {
				t.Errorf("concurrent Deliver base: %v", err)
			}
			_ = router.Deliver(ctx, "unknown", "task", api.Completion{Status: "succeeded"})
		}()
	}
	wg.Wait()
	if baseCalls.Load() != 32 {
		t.Fatalf("base sink calls = %d, want 32", baseCalls.Load())
	}
	for i := 0; i < 16; i++ {
		name := "consumer-" + string(rune('a'+i))
		if err := router.Deliver(ctx, name, "task-2", api.Completion{Status: "succeeded"}); err != nil {
			t.Fatalf("registered consumer %s not visible: %v", name, err)
		}
	}
}
