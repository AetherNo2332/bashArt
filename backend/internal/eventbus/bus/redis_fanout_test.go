package bus

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"yingce/backend/internal/eventbus/contract"
)

type fakeFanoutPublish struct {
	channel string
	payload []byte
}

type fakeFanoutHub struct {
	mu               sync.Mutex
	subscribers      map[string][]chan []byte
	published        []fakeFanoutPublish
	publishErr       error
	subscribeErr     error
	unsubscribeCount int
}

func newFakeFanoutHub() *fakeFanoutHub {
	return &fakeFanoutHub{subscribers: make(map[string][]chan []byte)}
}

func (h *fakeFanoutHub) Publish(ctx context.Context, channel string, payload []byte) error {
	h.mu.Lock()
	if h.publishErr != nil {
		err := h.publishErr
		h.mu.Unlock()
		return err
	}
	h.published = append(h.published, fakeFanoutPublish{channel: channel, payload: append([]byte(nil), payload...)})
	targets := append([]chan []byte(nil), h.subscribers[channel]...)
	h.mu.Unlock()
	for _, target := range targets {
		select {
		case target <- append([]byte(nil), payload...):
		default:
		}
	}
	return nil
}

func (h *fakeFanoutHub) Subscribe(ctx context.Context, channel string) (<-chan []byte, func(), error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.subscribeErr != nil {
		return nil, nil, h.subscribeErr
	}
	messages := make(chan []byte, 16)
	h.subscribers[channel] = append(h.subscribers[channel], messages)
	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			list := h.subscribers[channel]
			for index, candidate := range list {
				if candidate == messages {
					h.subscribers[channel] = append(list[:index], list[index+1:]...)
					break
				}
			}
			h.unsubscribeCount++
		})
	}
	return messages, unsubscribe, nil
}

func (h *fakeFanoutHub) inject(t *testing.T, channel string, message fanoutMessage) {
	t.Helper()
	payload, err := json.Marshal(message)
	if err != nil {
		t.Fatalf("marshal injected message: %v", err)
	}
	h.mu.Lock()
	targets := append([]chan []byte(nil), h.subscribers[channel]...)
	h.mu.Unlock()
	if len(targets) == 0 {
		t.Fatalf("no subscriber for channel %q", channel)
	}
	targets[0] <- payload
}

func (h *fakeFanoutHub) unsubscribeCalls() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.unsubscribeCount
}

func TestRedisFanoutRoundTrip(t *testing.T) {
	hub := newFakeFanoutHub()
	writer := NewRedisFanout("writer", hub, hub)
	reader := NewRedisFanout("reader", hub, hub)
	scope := testScope("fanout-room")
	subscription, err := reader.Subscribe(context.Background(), scope, "")
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	defer subscription.Close()

	envelope := contract.Envelope{
		ID: "evt-1", Type: "changed", Scope: scope, Seq: 3,
		Payload: json.RawMessage(`{"ok":true}`),
	}
	result := writer.Publish(context.Background(), envelope)
	if !result.Accepted || result.Err != nil {
		t.Fatalf("publish result: %+v", result)
	}
	if got := receiveEnvelope(t, subscription.Events()); got.ID != envelope.ID || got.Seq != envelope.Seq {
		t.Fatalf("round trip envelope = %+v", got)
	}

	hub.mu.Lock()
	published := append([]fakeFanoutPublish(nil), hub.published...)
	hub.mu.Unlock()
	if len(published) != 1 {
		t.Fatalf("published %d messages, want 1", len(published))
	}
	if published[0].channel != reader.Channel(scope) || published[0].channel != writer.Channel(scope) {
		t.Fatalf("unexpected channel: %q", published[0].channel)
	}
	var wire fanoutMessage
	if err := json.Unmarshal(published[0].payload, &wire); err != nil {
		t.Fatalf("decode wire message: %v", err)
	}
	if wire.Source != "writer" || wire.Envelope.ID != envelope.ID {
		t.Fatalf("unexpected wire message: %+v", wire)
	}
}

func TestRedisFanoutFiltersSelfSource(t *testing.T) {
	hub := newFakeFanoutHub()
	fanout := NewRedisFanout("self", hub, hub)
	scope := testScope("fanout-self")
	subscription, err := fanout.Subscribe(context.Background(), scope, "")
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	defer subscription.Close()

	envelope := contract.Envelope{ID: "evt-1", Type: "changed", Scope: scope, Seq: 1}
	hub.inject(t, fanout.Channel(scope), fanoutMessage{Source: "self", Envelope: envelope})
	expectNoEnvelope(t, subscription.Events())

	hub.inject(t, fanout.Channel(scope), fanoutMessage{Source: "other", Envelope: envelope})
	if got := receiveEnvelope(t, subscription.Events()); got.ID != envelope.ID {
		t.Fatalf("other-source envelope = %+v", got)
	}
}

func TestRedisFanoutPublishErrors(t *testing.T) {
	hub := newFakeFanoutHub()
	fanout := NewRedisFanout("writer", hub, hub)
	scope := testScope("fanout-errors")

	hub.publishErr = errors.New("publish failed")
	result := fanout.Publish(context.Background(), contract.Envelope{ID: "evt-1", Type: "changed", Scope: scope, Seq: 1})
	if result.Accepted || result.Err == nil {
		t.Fatalf("publish error was swallowed: %+v", result)
	}

	hub.publishErr = nil
	result = fanout.Publish(context.Background(), contract.Envelope{
		ID: "evt-2", Type: "changed", Scope: scope, Seq: 2,
		Payload: json.RawMessage(`{not-json`),
	})
	if result.Accepted || result.Err == nil {
		t.Fatalf("encoding error was swallowed: %+v", result)
	}

	if result := fanout.Publish(context.Background(), contract.Envelope{Scope: contract.Scope{User: "u"}}); !errors.Is(result.Err, contract.ErrInvalidScope) {
		t.Fatalf("invalid scope error = %v", result.Err)
	}
}

func TestRedisFanoutUnsubscribeOnCloseAndCancel(t *testing.T) {
	hub := newFakeFanoutHub()
	fanout := NewRedisFanout("self", hub, hub)
	scope := testScope("fanout-close")
	subscription, err := fanout.Subscribe(context.Background(), scope, "")
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	subscription.Close()
	subscription.Close()
	eventually(t, func() bool { return hub.unsubscribeCalls() == 1 })
	waitClosed(t, subscription.Done())

	ctx, cancel := context.WithCancel(context.Background())
	second, err := fanout.Subscribe(ctx, scope, "")
	if err != nil {
		t.Fatalf("subscribe second: %v", err)
	}
	cancel()
	waitClosed(t, second.Done())
	eventually(t, func() bool { return hub.unsubscribeCalls() == 2 })
}

func TestRedisFanoutSubscribeErrors(t *testing.T) {
	hub := newFakeFanoutHub()
	hub.subscribeErr = errors.New("subscribe failed")
	fanout := NewRedisFanout("self", hub, hub)
	if _, err := fanout.Subscribe(context.Background(), testScope("room"), ""); err == nil {
		t.Fatal("upstream subscribe error should be returned")
	}
	if _, err := fanout.Subscribe(context.Background(), contract.Scope{}, ""); !errors.Is(err, contract.ErrInvalidScope) {
		t.Fatalf("invalid scope error = %v", err)
	}
	if _, err := (*RedisFanout)(nil).Subscribe(context.Background(), testScope("room"), ""); !errors.Is(err, ErrFanoutUnavailable) {
		t.Fatalf("nil fanout error = %v", err)
	}
}

func TestRedisFanoutChannelIsolation(t *testing.T) {
	fanout := NewRedisFanout("self", nil, nil)
	scopeA := testScope("a")
	scopeB := testScope("b")
	channel := fanout.Channel(scopeA)
	if channel != fanout.Channel(scopeA) {
		t.Fatal("channel name is not stable")
	}
	if channel == fanout.Channel(scopeB) {
		t.Fatal("different scopes must use different channels")
	}
	if !strings.HasPrefix(channel, "eventbus:fanout:v1:") {
		t.Fatalf("unexpected channel prefix: %q", channel)
	}
	for _, r := range channel {
		if !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_:", r) {
			t.Fatalf("channel contains unsafe character %q: %q", r, channel)
		}
	}
}

func TestRedisFanoutSkipsMalformedAndForeignScopeMessages(t *testing.T) {
	hub := newFakeFanoutHub()
	fanout := NewRedisFanout("self", hub, hub)
	scope := testScope("fanout-filter")
	subscription, err := fanout.Subscribe(context.Background(), scope, "")
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	defer subscription.Close()

	hub.mu.Lock()
	upstream := hub.subscribers[fanout.Channel(scope)][0]
	hub.mu.Unlock()
	upstream <- []byte("not json")
	hub.inject(t, fanout.Channel(scope), fanoutMessage{
		Source:   "other",
		Envelope: contract.Envelope{ID: "foreign", Type: "changed", Scope: testScope("other"), Seq: 1},
	})
	hub.inject(t, fanout.Channel(scope), fanoutMessage{
		Source:   "other",
		Envelope: contract.Envelope{ID: "visible", Type: "changed", Scope: scope, Seq: 2},
	})
	if got := receiveEnvelope(t, subscription.Events()); got.ID != "visible" {
		t.Fatalf("foreign/malformed messages were delivered: %+v", got)
	}
}
