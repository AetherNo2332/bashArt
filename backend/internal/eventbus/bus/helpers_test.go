package bus

import (
	"context"
	"testing"
	"time"

	"yingce/backend/internal/eventbus/contract"
)

const (
	testWaitTimeout = time.Second
	testNoEventWait = 75 * time.Millisecond
)

func testScope(id string) contract.Scope {
	return contract.Scope{User: "user-1", Domain: "canvas", ID: id, Epoch: "epoch-1"}
}

func mustSubscribe(t *testing.T, bus *MemoryBus, scope contract.Scope, after contract.Cursor) *Subscription {
	t.Helper()
	subscription, err := bus.Subscribe(context.Background(), scope, after)
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	t.Cleanup(subscription.Close)
	return subscription
}

func receiveEnvelope(t *testing.T, events <-chan contract.Envelope) contract.Envelope {
	t.Helper()
	select {
	case envelope, ok := <-events:
		if !ok {
			t.Fatal("events channel closed before an envelope arrived")
		}
		return envelope
	case <-time.After(testWaitTimeout):
		t.Fatal("timed out waiting for envelope")
		return contract.Envelope{}
	}
}

func expectNoEnvelope(t *testing.T, events <-chan contract.Envelope) {
	t.Helper()
	select {
	case envelope, ok := <-events:
		if ok {
			t.Fatalf("unexpected envelope: %+v", envelope)
		}
		t.Fatal("events channel closed unexpectedly")
	case <-time.After(testNoEventWait):
	}
}

func waitClosed(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(testWaitTimeout):
		t.Fatal("timed out waiting for channel to close")
	}
}

func eventually(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(testWaitTimeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition was not met before timeout")
}
