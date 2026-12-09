package bus

import (
	"context"
	"sync"

	"yingce/backend/internal/eventbus/contract"
)

// DefaultSubscriptionBuffer is the default pending capacity of a subscription.
const DefaultSubscriptionBuffer = 128

const (
	defaultDedupCapacity  = 1024
	defaultReplayCapacity = 256
)

// MemoryBusOptions tunes the in-process transport. Zero or negative values
// select the documented defaults.
type MemoryBusOptions struct {
	Buffer         int // per-subscriber buffer, default 128
	DedupCapacity  int // publish deduplication window, default 1024
	ReplayCapacity int // replay window, default 256
}

// MemoryBus is a process-local EventBus used for single-instance deployments,
// tests, and shared mechanics. Rooms are keyed by Scope.Key.
type MemoryBus struct {
	mu     sync.Mutex
	rooms  map[string]map[*Subscription]struct{}
	buffer int

	dedup  *DedupWindow
	replay *ReplayWindow

	// afterInsert is a test seam invoked after a subscriber becomes visible in
	// its room and before Subscribe returns. Production keeps it nil; tests may
	// block it to exercise the insertion/return window deterministically.
	afterInsert func()
}

// NewMemoryBus builds an in-process bus with bounded buffers and windows.
func NewMemoryBus(options MemoryBusOptions) *MemoryBus {
	buffer := options.Buffer
	if buffer <= 0 {
		buffer = DefaultSubscriptionBuffer
	}
	dedupCapacity := options.DedupCapacity
	if dedupCapacity <= 0 {
		dedupCapacity = defaultDedupCapacity
	}
	replayCapacity := options.ReplayCapacity
	if replayCapacity <= 0 {
		replayCapacity = defaultReplayCapacity
	}
	return &MemoryBus{
		rooms:  make(map[string]map[*Subscription]struct{}),
		buffer: buffer,
		dedup:  NewDedupWindow(dedupCapacity),
		replay: NewReplayWindow(replayCapacity),
	}
}

// Publish fans an envelope out to every subscriber in its scope. A duplicate
// (same scope and non-empty ID) is acknowledged without re-delivery.
func (b *MemoryBus) Publish(ctx context.Context, envelope contract.Envelope) PublishResult {
	if !envelope.Scope.Valid() {
		return PublishResult{Err: contract.ErrInvalidScope}
	}
	if ctx != nil && ctx.Err() != nil {
		return PublishResult{Err: ctx.Err()}
	}
	roomKey := envelope.Scope.Key()
	if envelope.ID != "" {
		dedupKey := roomKey + "\x00" + envelope.ID
		if !b.dedup.Accept(dedupKey) {
			return PublishResult{Accepted: true, Duplicate: true}
		}
	}
	if envelope.Seq > 0 {
		b.replay.Append(envelope)
	}

	b.mu.Lock()
	subscribers := make([]*Subscription, 0, len(b.rooms[roomKey]))
	for subscription := range b.rooms[roomKey] {
		subscribers = append(subscribers, subscription)
	}
	b.mu.Unlock()

	result := PublishResult{Accepted: true}
	for _, subscription := range subscribers {
		delivered, full := subscription.offer(envelope)
		switch {
		case delivered:
			result.Delivered++
		case full:
			if subscription.closeWith(ErrSubscriberOverflow) {
				result.Overflowed++
			}
		}
	}
	return result
}

// Subscribe registers a room subscriber. The after cursor is an opaque replay
// hint here; catch-up is performed by the SSE handler or the domain.
func (b *MemoryBus) Subscribe(ctx context.Context, scope contract.Scope, after contract.Cursor) (*Subscription, error) {
	if !scope.Valid() {
		return nil, contract.ErrInvalidScope
	}
	ctx = nonNilContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	_ = after

	subscription := newSubscription(b.buffer)
	roomKey := scope.Key()
	// Install cleanup before the subscription becomes visible in the room.
	// Otherwise a concurrent Publish could overflow and close it first, leaving
	// a closed subscription registered forever.
	subscription.setOnClose(func() {
		b.removeSubscriber(roomKey, subscription)
	})
	b.mu.Lock()
	room := b.rooms[roomKey]
	if room == nil {
		room = make(map[*Subscription]struct{})
		b.rooms[roomKey] = room
	}
	room[subscription] = struct{}{}
	afterInsert := b.afterInsert
	b.mu.Unlock()
	if afterInsert != nil {
		afterInsert()
	}
	watchSubscriptionContext(ctx, subscription)
	return subscription, nil
}

// Replay delegates to the bounded numeric replay window.
func (b *MemoryBus) Replay(ctx context.Context, scope contract.Scope, after contract.Cursor, limit int) ([]contract.Envelope, error) {
	if !scope.Valid() {
		return nil, contract.ErrInvalidScope
	}
	return b.replay.Replay(ctx, scope, after, limit)
}

func (b *MemoryBus) removeSubscriber(roomKey string, subscription *Subscription) {
	b.mu.Lock()
	defer b.mu.Unlock()
	room := b.rooms[roomKey]
	if room == nil {
		return
	}
	delete(room, subscription)
	if len(room) == 0 {
		delete(b.rooms, roomKey)
	}
}
