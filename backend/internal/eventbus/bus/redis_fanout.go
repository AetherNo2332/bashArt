package bus

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"

	"yingce/backend/internal/eventbus/contract"
)

// ErrFanoutUnavailable means a RedisFanout was built without the required
// publisher or subscriber port.
var ErrFanoutUnavailable = errors.New("eventbus: fanout unavailable")

// FanoutPublisher is the minimal cross-instance publish port. Implementations
// usually wrap Redis Pub/Sub but may be any fan-out transport.
type FanoutPublisher interface {
	Publish(ctx context.Context, channel string, payload []byte) error
}

// FanoutSubscriber is the minimal cross-instance subscribe port. The returned
// function must release the upstream subscription.
type FanoutSubscriber interface {
	Subscribe(ctx context.Context, channel string) (<-chan []byte, func(), error)
}

// RedisFanout adapts a lightweight pub/sub port to EventBus semantics. It does
// not import a Redis client, repository, or database package.
type RedisFanout struct {
	selfID     string
	publisher  FanoutPublisher
	subscriber FanoutSubscriber
	buffer     int
}

// NewRedisFanout builds the adapter. selfID identifies this process so messages
// echoed by the fan-out layer are not delivered twice.
func NewRedisFanout(selfID string, publisher FanoutPublisher, subscriber FanoutSubscriber) *RedisFanout {
	return &RedisFanout{
		selfID:     selfID,
		publisher:  publisher,
		subscriber: subscriber,
		buffer:     DefaultSubscriptionBuffer,
	}
}

// Channel returns the stable, scope-isolated fan-out channel name.
func (f *RedisFanout) Channel(scope contract.Scope) string {
	return "eventbus:fanout:v1:" + base64.RawURLEncoding.EncodeToString([]byte(scope.Key()))
}

// Publish serializes the source and envelope, then hands them to the fan-out
// port. Upstream failures are returned in PublishResult.Err.
func (f *RedisFanout) Publish(ctx context.Context, envelope contract.Envelope) PublishResult {
	if f == nil || f.publisher == nil {
		return PublishResult{Err: ErrFanoutUnavailable}
	}
	if !envelope.Scope.Valid() {
		return PublishResult{Err: contract.ErrInvalidScope}
	}
	ctx = nonNilContext(ctx)
	if err := ctx.Err(); err != nil {
		return PublishResult{Err: err}
	}
	payload, err := json.Marshal(fanoutMessage{Source: f.selfID, Envelope: envelope})
	if err != nil {
		return PublishResult{Err: err}
	}
	if err := f.publisher.Publish(ctx, f.Channel(envelope.Scope), payload); err != nil {
		return PublishResult{Err: err}
	}
	return PublishResult{Accepted: true}
}

// Subscribe opens the upstream channel, drops this process's own messages, and
// exposes a local Subscription. Closing the subscription cancels the upstream
// reader and calls its unsubscribe function exactly once.
func (f *RedisFanout) Subscribe(ctx context.Context, scope contract.Scope, after contract.Cursor) (*Subscription, error) {
	if f == nil || f.subscriber == nil {
		return nil, ErrFanoutUnavailable
	}
	if !scope.Valid() {
		return nil, contract.ErrInvalidScope
	}
	ctx = nonNilContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	_ = after

	streamCtx, cancel := context.WithCancel(ctx)
	messages, unsubscribe, err := f.subscriber.Subscribe(streamCtx, f.Channel(scope))
	if err != nil {
		cancel()
		return nil, err
	}

	subscription := newSubscription(f.buffer)
	subscription.setOnClose(func() {
		cancel()
		if unsubscribe != nil {
			unsubscribe()
		}
	})
	watchSubscriptionContext(ctx, subscription)
	go f.readFanout(streamCtx, scope, messages, subscription)
	return subscription, nil
}

func (f *RedisFanout) readFanout(ctx context.Context, scope contract.Scope, messages <-chan []byte, subscription *Subscription) {
	scopeKey := scope.Key()
	for {
		select {
		case <-ctx.Done():
			return
		case payload, ok := <-messages:
			if !ok {
				subscription.closeWith(nil)
				return
			}
			var message fanoutMessage
			if json.Unmarshal(payload, &message) != nil {
				continue
			}
			if message.Source == f.selfID {
				continue
			}
			// The channel already isolates scopes; this second check protects
			// against a misbehaving upstream that reuses a channel name.
			if message.Envelope.Scope.Key() != scopeKey {
				continue
			}
			if delivered, full := subscription.offer(message.Envelope); !delivered && full {
				subscription.closeWith(ErrSubscriberOverflow)
				return
			}
		}
	}
}

type fanoutMessage struct {
	Source   string            `json:"source"`
	Envelope contract.Envelope `json:"envelope"`
}
