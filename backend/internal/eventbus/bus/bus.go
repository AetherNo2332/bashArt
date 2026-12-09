package bus

import (
	"context"
	"errors"
	"sync"

	"yingce/backend/internal/eventbus/contract"
)

// ErrSubscriberOverflow marks a subscription that was closed because its buffer
// filled. The publisher is never blocked by a slow consumer.
var ErrSubscriberOverflow = errors.New("eventbus: subscriber overflow")

// PublishResult makes fan-out failures observable. A bus that only logs a
// failed delivery cannot tell the caller whether the event reached subscribers.
type PublishResult struct {
	Accepted   bool  // the bus accepted the event (duplicates count as accepted)
	Duplicate  bool  // the publish hit the deduplication window
	Delivered  int   // subscribers whose channel accepted the event
	Overflowed int   // subscribers closed because their buffer was full
	Err        error // encoding, fan-out, or upstream publish failure
}

// Publisher accepts envelopes for a channel.
type Publisher interface {
	Publish(ctx context.Context, envelope contract.Envelope) PublishResult
}

// Subscriber opens a scoped stream. The after cursor is interpreted by the
// implementation or domain; MemoryBus only uses it as a replay hint.
type Subscriber interface {
	Subscribe(ctx context.Context, scope contract.Scope, after contract.Cursor) (*Subscription, error)
}

// ReplaySource optionally provides short-window history for SSE catch-up.
type ReplaySource interface {
	Replay(ctx context.Context, scope contract.Scope, after contract.Cursor, limit int) ([]contract.Envelope, error)
}

// EventBus is the complete publish/subscribe surface of a transport.
type EventBus interface {
	Publisher
	Subscriber
}

// Subscription is a live stream of envelopes. Its channels are closed exactly
// once; Close is safe to race with Publish and with context cancellation.
type Subscription struct {
	events chan contract.Envelope
	done   chan struct{}

	mu     sync.Mutex
	closed bool
	err    error
	// onClose is guarded by mu and must be installed before the subscription is
	// shared with publishers or readers. It runs exactly once, after channels
	// close, to detach bus/upstream registrations.
	onClose func()

	once sync.Once
}

func newSubscription(buffer int) *Subscription {
	if buffer < 0 {
		buffer = 0
	}
	return &Subscription{
		events: make(chan contract.Envelope, buffer),
		done:   make(chan struct{}),
	}
}

// Events is closed when the subscription ends, including after overflow.
func (s *Subscription) Events() <-chan contract.Envelope {
	return s.events
}

// Done is closed when the subscription ends.
func (s *Subscription) Done() <-chan struct{} {
	return s.done
}

// Err is nil after an explicit Close and ErrSubscriberOverflow after a
// slow-consumer eviction.
func (s *Subscription) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// Close is idempotent. It closes Done and Events and releases the bus
// registration and any upstream reader exactly once.
func (s *Subscription) Close() {
	s.closeWith(nil)
}

// setOnClose installs the cleanup hook. It must be called before the
// subscription becomes visible to publishers, readers, or context watchers so a
// concurrent close always observes it. If the subscription is already closed
// the hook runs immediately instead of leaking its registration.
func (s *Subscription) setOnClose(onClose func()) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		if onClose != nil {
			onClose()
		}
		return
	}
	s.onClose = onClose
	s.mu.Unlock()
}

// closeWith returns true only for the goroutine that performed the close, which
// keeps overflow accounting accurate when publishers race.
func (s *Subscription) closeWith(err error) bool {
	closedHere := false
	s.once.Do(func() {
		s.mu.Lock()
		s.err = err
		s.closed = true
		onClose := s.onClose
		close(s.done)
		close(s.events)
		s.mu.Unlock()
		if onClose != nil {
			onClose()
		}
		closedHere = true
	})
	return closedHere
}

// offer performs a non-blocking send. Sends and channel closes share s.mu, so a
// concurrent Close can never cause send-on-closed-channel.
func (s *Subscription) offer(envelope contract.Envelope) (delivered, full bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false, false
	}
	select {
	case s.events <- envelope:
		return true, false
	default:
		return false, true
	}
}

// watchSubscriptionContext closes the subscription when the caller cancels and
// exits as soon as the subscription closes for any other reason.
func watchSubscriptionContext(ctx context.Context, subscription *Subscription) {
	if ctx == nil {
		return
	}
	go func() {
		select {
		case <-ctx.Done():
			subscription.Close()
		case <-subscription.done:
		}
	}()
}

func nonNilContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}
