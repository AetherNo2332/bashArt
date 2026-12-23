// axis: eventbus.bus | root: T

// Package bus enforces one invariant: a bus is a topic-keyed, coalescing wake hub.
// It holds no domain semantics and no durable state.
package bus

import (
	"context"
	"strings"
	"sync"

	"bashart/backend/capability/eventbus/api"
)

// Deps is the bus's own dependency statement. The in-process hub needs no
// ports; the struct exists so the constructor keeps the one-argument shape.
type Deps struct{}

type subscriber struct {
	ch chan api.Message
}

// T is the concurrency-safe in-process hub.
type T struct {
	mu     sync.Mutex
	topics map[string]map[*subscriber]struct{}
}

// New freezes an empty hub.
func New(_ Deps) (*T, error) {
	return &T{topics: make(map[string]map[*subscriber]struct{})}, nil
}

// Publish fans one wake out to every subscriber of msg.Topic. Delivery never
// blocks: a subscriber that already has an unread wake keeps it (coalesced).
func (t *T) Publish(ctx context.Context, msg api.Message) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(msg.Topic) == "" {
		return api.ErrInvalidTopic
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for sub := range t.topics[msg.Topic] {
		select {
		case sub.ch <- api.Message{Topic: msg.Topic, Payload: append([]byte(nil), msg.Payload...)}:
		default:
		}
	}
	return nil
}

// Subscribe registers a one-slot wake channel for topic. The channel closes
// when ctx ends.
func (t *T) Subscribe(ctx context.Context, topic string) (<-chan api.Message, error) {
	if strings.TrimSpace(topic) == "" {
		return nil, api.ErrInvalidTopic
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sub := &subscriber{ch: make(chan api.Message, 1)}
	t.mu.Lock()
	set := t.topics[topic]
	if set == nil {
		set = make(map[*subscriber]struct{})
		t.topics[topic] = set
	}
	set[sub] = struct{}{}
	t.mu.Unlock()
	go func() {
		<-ctx.Done()
		t.mu.Lock()
		defer t.mu.Unlock()
		if set := t.topics[topic]; set != nil {
			delete(set, sub)
			if len(set) == 0 {
				delete(t.topics, topic)
			}
		}
		close(sub.ch)
	}()
	return sub.ch, nil
}
