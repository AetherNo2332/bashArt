package transport

import (
	"context"
	"sync"
	"testing"
	"time"

	"yingce/backend/internal/eventbus/bus"
	"yingce/backend/internal/eventbus/contract"
)

const testWaitTimeout = time.Second

func testScope(id string) contract.Scope {
	return contract.Scope{User: "user-1", Domain: "canvas", ID: id, Epoch: "epoch-1"}
}

func waitClosed(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(testWaitTimeout):
		t.Fatal("timed out waiting for channel to close")
	}
}

// recordingSubscriber wraps a real subscriber so tests can wait until the
// transport has registered its subscription before publishing events.
type recordingSubscriber struct {
	inner bus.Subscriber
	ready chan struct{}
	once  sync.Once

	mu   sync.Mutex
	last *bus.Subscription
}

func newRecordingSubscriber(inner bus.Subscriber) *recordingSubscriber {
	return &recordingSubscriber{inner: inner, ready: make(chan struct{})}
}

func (r *recordingSubscriber) Subscribe(ctx context.Context, scope contract.Scope, after contract.Cursor) (*bus.Subscription, error) {
	subscription, err := r.inner.Subscribe(ctx, scope, after)
	if err == nil && subscription != nil {
		r.mu.Lock()
		r.last = subscription
		r.mu.Unlock()
		r.once.Do(func() { close(r.ready) })
	}
	return subscription, err
}

func (r *recordingSubscriber) waitReady(t *testing.T) *bus.Subscription {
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
