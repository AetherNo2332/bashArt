package eventbus

import (
	"context"
	"sync"
	"testing"
	"time"
)

const (
	testWaitTimeout = time.Second
	testNoEventWait = 75 * time.Millisecond
)

func testScope(id string) Scope {
	return Scope{User: "user-1", Domain: "canvas", ID: id, Epoch: "epoch-1"}
}

func mustSubscribe(t *testing.T, bus *MemoryBus, scope Scope, after Cursor) *Subscription {
	t.Helper()
	subscription, err := bus.Subscribe(context.Background(), scope, after)
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	t.Cleanup(subscription.Close)
	return subscription
}

func receiveEnvelope(t *testing.T, events <-chan Envelope) Envelope {
	t.Helper()
	select {
	case envelope, ok := <-events:
		if !ok {
			t.Fatal("events channel closed before an envelope arrived")
		}
		return envelope
	case <-time.After(testWaitTimeout):
		t.Fatal("timed out waiting for envelope")
		return Envelope{}
	}
}

func expectNoEnvelope(t *testing.T, events <-chan Envelope) {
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

// recordingSubscriber wraps a real subscriber so tests can wait until the
// transport has registered its subscription before publishing events.
type recordingSubscriber struct {
	inner Subscriber
	ready chan struct{}
	once  sync.Once

	mu   sync.Mutex
	last *Subscription
}

func newRecordingSubscriber(inner Subscriber) *recordingSubscriber {
	return &recordingSubscriber{inner: inner, ready: make(chan struct{})}
}

func (r *recordingSubscriber) Subscribe(ctx context.Context, scope Scope, after Cursor) (*Subscription, error) {
	subscription, err := r.inner.Subscribe(ctx, scope, after)
	if err == nil && subscription != nil {
		r.mu.Lock()
		r.last = subscription
		r.mu.Unlock()
		r.once.Do(func() { close(r.ready) })
	}
	return subscription, err
}

func (r *recordingSubscriber) waitReady(t *testing.T) *Subscription {
	t.Helper()
	select {
	case <-r.ready:
	case <-time.After(testWaitTimeout):
		t.Fatal("timed out waiting for subscription")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.last
}
