package bus

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"yingce/backend/internal/eventbus/contract"
)

func TestMemoryBusPublishSubscribe(t *testing.T) {
	bus := NewMemoryBus(MemoryBusOptions{})
	scope := testScope("room-1")
	subscription := mustSubscribe(t, bus, scope, "")

	envelope := contract.Envelope{
		ID:       "evt-1",
		Type:     "canvas_changed",
		Scope:    scope,
		Seq:      7,
		Revision: 3,
		Payload:  json.RawMessage(`{"nodeIds":["n1"]}`),
	}
	result := bus.Publish(context.Background(), envelope)
	if !result.Accepted || result.Duplicate || result.Delivered != 1 || result.Overflowed != 0 || result.Err != nil {
		t.Fatalf("unexpected publish result: %+v", result)
	}

	got := receiveEnvelope(t, subscription.Events())
	if got.ID != envelope.ID || got.Type != envelope.Type || got.Seq != envelope.Seq || got.Revision != envelope.Revision {
		t.Fatalf("unexpected envelope: %+v", got)
	}
	if string(got.Payload) != string(envelope.Payload) {
		t.Fatalf("payload changed: %s", got.Payload)
	}
	if got.Scope != scope {
		t.Fatalf("scope changed: %+v", got.Scope)
	}
}

func TestMemoryBusScopeIsolation(t *testing.T) {
	bus := NewMemoryBus(MemoryBusOptions{})
	scopeA := testScope("room-a")
	scopeB := testScope("room-b")
	subscriptionA := mustSubscribe(t, bus, scopeA, "")
	subscriptionB := mustSubscribe(t, bus, scopeB, "")

	result := bus.Publish(context.Background(), contract.Envelope{
		ID: "b-1", Type: "changed", Scope: scopeB, Seq: 1,
	})
	if result.Delivered != 1 {
		t.Fatalf("expected one delivery in room b, got %+v", result)
	}
	expectNoEnvelope(t, subscriptionA.Events())
	if got := receiveEnvelope(t, subscriptionB.Events()); got.ID != "b-1" {
		t.Fatalf("wrong event in room b: %+v", got)
	}

	result = bus.Publish(context.Background(), contract.Envelope{
		ID: "a-1", Type: "changed", Scope: scopeA, Seq: 1,
	})
	if result.Delivered != 1 {
		t.Fatalf("expected one delivery in room a, got %+v", result)
	}
	if got := receiveEnvelope(t, subscriptionA.Events()); got.ID != "a-1" {
		t.Fatalf("wrong event in room a: %+v", got)
	}
}

func TestMemoryBusDuplicateIDIsScoped(t *testing.T) {
	bus := NewMemoryBus(MemoryBusOptions{})
	scopeA := testScope("room-a")
	scopeB := testScope("room-b")
	subscriptionA := mustSubscribe(t, bus, scopeA, "")
	subscriptionB := mustSubscribe(t, bus, scopeB, "")

	envelope := contract.Envelope{ID: "shared-id", Type: "changed", Scope: scopeA, Seq: 1}
	first := bus.Publish(context.Background(), envelope)
	if !first.Accepted || first.Duplicate || first.Delivered != 1 {
		t.Fatalf("unexpected first publish: %+v", first)
	}
	second := bus.Publish(context.Background(), envelope)
	if !second.Accepted || !second.Duplicate || second.Delivered != 0 || second.Err != nil {
		t.Fatalf("duplicate was not reported: %+v", second)
	}
	receiveEnvelope(t, subscriptionA.Events())
	expectNoEnvelope(t, subscriptionA.Events())

	otherScope := envelope
	otherScope.Scope = scopeB
	result := bus.Publish(context.Background(), otherScope)
	if !result.Accepted || result.Duplicate || result.Delivered != 1 {
		t.Fatalf("same id in another scope must not be a duplicate: %+v", result)
	}
	receiveEnvelope(t, subscriptionB.Events())
}

func TestMemoryBusSlowSubscriberOverflow(t *testing.T) {
	bus := NewMemoryBus(MemoryBusOptions{Buffer: 1})
	scope := testScope("slow-room")
	subscription := mustSubscribe(t, bus, scope, "")

	first := bus.Publish(context.Background(), contract.Envelope{ID: "evt-1", Type: "changed", Scope: scope, Seq: 1})
	if first.Delivered != 1 || first.Overflowed != 0 {
		t.Fatalf("unexpected first publish: %+v", first)
	}
	second := bus.Publish(context.Background(), contract.Envelope{ID: "evt-2", Type: "changed", Scope: scope, Seq: 2})
	if !second.Accepted || second.Delivered != 0 || second.Overflowed != 1 || second.Err != nil {
		t.Fatalf("overflow was not reported: %+v", second)
	}
	if !errors.Is(subscription.Err(), ErrSubscriberOverflow) {
		t.Fatalf("subscription error = %v, want ErrSubscriberOverflow", subscription.Err())
	}
	waitClosed(t, subscription.Done())

	if got := receiveEnvelope(t, subscription.Events()); got.ID != "evt-1" {
		t.Fatalf("buffered event lost: %+v", got)
	}
	for envelope := range subscription.Events() {
		t.Fatalf("unexpected extra envelope: %+v", envelope)
	}
	if _, ok := <-subscription.Events(); ok {
		t.Fatal("events channel should stay closed")
	}
}

func TestMemoryBusCloseRacesWithPublish(t *testing.T) {
	bus := NewMemoryBus(MemoryBusOptions{Buffer: 4})
	scope := testScope("race-room")
	subscription := mustSubscribe(t, bus, scope, "")

	start := make(chan struct{})
	var publishers sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		publishers.Add(1)
		go func(worker int) {
			defer publishers.Done()
			<-start
			for index := 0; index < 100; index++ {
				bus.Publish(context.Background(), contract.Envelope{
					ID:    "evt-" + string(rune('a'+worker)) + "-" + string(rune('a'+index%26)),
					Type:  "changed",
					Scope: scope,
					Seq:   int64(index + 1),
				})
			}
		}(worker)
	}
	close(start)
	subscription.Close()
	subscription.Close()
	publishers.Wait()
	waitClosed(t, subscription.Done())

	result := bus.Publish(context.Background(), contract.Envelope{ID: "after-close", Type: "changed", Scope: scope, Seq: 999})
	if result.Delivered != 0 || result.Overflowed != 0 || result.Err != nil {
		t.Fatalf("closed subscription should not receive: %+v", result)
	}
}

func TestMemoryBusContextCancellation(t *testing.T) {
	bus := NewMemoryBus(MemoryBusOptions{})
	scope := testScope("cancel-room")
	ctx, cancel := context.WithCancel(context.Background())
	subscription, err := bus.Subscribe(ctx, scope, "")
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	cancel()
	waitClosed(t, subscription.Done())
	if subscription.Err() != nil {
		t.Fatalf("context cancellation should close cleanly, got %v", subscription.Err())
	}
	if _, ok := <-subscription.Events(); ok {
		t.Fatal("events channel should be closed after context cancellation")
	}
	if result := bus.Publish(context.Background(), contract.Envelope{ID: "late", Type: "changed", Scope: scope, Seq: 1}); result.Delivered != 0 {
		t.Fatalf("cancelled subscription should be detached: %+v", result)
	}
}

func TestMemoryBusRejectsInvalidScope(t *testing.T) {
	bus := NewMemoryBus(MemoryBusOptions{})
	if _, err := bus.Subscribe(context.Background(), contract.Scope{User: "u"}, ""); !errors.Is(err, contract.ErrInvalidScope) {
		t.Fatalf("subscribe error = %v, want contract.ErrInvalidScope", err)
	}
	result := bus.Publish(context.Background(), contract.Envelope{Scope: contract.Scope{Domain: "canvas"}})
	if result.Accepted || !errors.Is(result.Err, contract.ErrInvalidScope) {
		t.Fatalf("publish should reject invalid scope: %+v", result)
	}
	if _, err := bus.Replay(context.Background(), contract.Scope{}, "", 0); !errors.Is(err, contract.ErrInvalidScope) {
		t.Fatalf("replay error = %v, want contract.ErrInvalidScope", err)
	}
}

func TestMemoryBusReplayDelegatesToWindow(t *testing.T) {
	bus := NewMemoryBus(MemoryBusOptions{ReplayCapacity: 2})
	scope := testScope("replay-room")
	for _, seq := range []int64{1, 2, 3} {
		bus.Publish(context.Background(), contract.Envelope{
			ID: "evt-" + string(rune('0'+seq)), Type: "changed", Scope: scope, Seq: seq,
		})
	}
	replayed, err := bus.Replay(context.Background(), scope, "1", 0)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if len(replayed) != 2 || replayed[0].Seq != 2 || replayed[1].Seq != 3 {
		t.Fatalf("unexpected replay: %+v", replayed)
	}
}

// TestMemoryBusOverflowBetweenInsertAndReturnDoesNotLeak pins the subscribe /
// publish race: a subscriber is already visible in the room while Subscribe has
// not returned yet. A concurrent Publish may overflow it in that window. The
// cleanup hook must already be installed, otherwise the closed subscription
// stays in the room forever.
func TestMemoryBusOverflowBetweenInsertAndReturnDoesNotLeak(t *testing.T) {
	bus := NewMemoryBus(MemoryBusOptions{Buffer: 1})
	scope := testScope("leak-window")
	inserted := make(chan struct{})
	release := make(chan struct{})
	bus.afterInsert = func() {
		close(inserted)
		<-release
	}

	result := make(chan *Subscription, 1)
	subscribeErr := make(chan error, 1)
	go func() {
		subscription, err := bus.Subscribe(context.Background(), scope, "")
		if err != nil {
			subscribeErr <- err
			return
		}
		result <- subscription
	}()

	select {
	case <-inserted:
	case err := <-subscribeErr:
		t.Fatalf("subscribe: %v", err)
	case <-time.After(testWaitTimeout):
		t.Fatal("subscriber was never inserted")
	}

	// Buffer is one: the first publish fills it, the second overflows while
	// Subscribe is still paused after insertion and before returning.
	first := bus.Publish(context.Background(), contract.Envelope{Type: "leak", Scope: scope})
	if first.Delivered != 1 || first.Overflowed != 0 {
		t.Fatalf("unexpected fill publish: %+v", first)
	}
	second := bus.Publish(context.Background(), contract.Envelope{Type: "leak", Scope: scope})
	if second.Delivered != 0 || second.Overflowed != 1 {
		t.Fatalf("overflow publish: %+v", second)
	}
	close(release)

	var subscription *Subscription
	select {
	case subscription = <-result:
	case err := <-subscribeErr:
		t.Fatalf("subscribe: %v", err)
	case <-time.After(testWaitTimeout):
		t.Fatal("Subscribe did not return after the window was released")
	}
	if !errors.Is(subscription.Err(), ErrSubscriberOverflow) {
		t.Fatalf("subscription error = %v, want ErrSubscriberOverflow", subscription.Err())
	}
	waitClosed(t, subscription.Done())

	bus.mu.Lock()
	remaining := len(bus.rooms[scope.Key()])
	bus.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("overflowed subscription remained in the room: %d", remaining)
	}
	// A later publish must not traverse or re-overflow the leaked subscriber.
	later := bus.Publish(context.Background(), contract.Envelope{Type: "leak", Scope: scope})
	if later.Delivered != 0 || later.Overflowed != 0 || later.Err != nil {
		t.Fatalf("publish after overflow: %+v", later)
	}
}
