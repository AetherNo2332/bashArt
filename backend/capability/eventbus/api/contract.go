// Package api holds the generic eventbus contract. The bus carries opaque
// notifications: it never parses payloads, never knows a producer or a
// consumer domain, and never stores authoritative state. A published message
// is a wake-up signal; the receiver reads the authoritative state from the
// producer's own store.
package api

import "context"

// Message is one opaque notification on a topic.
// seam: eventbus / 进程内不透明唤醒消息，不出 wire
type Message struct {
	Topic   string
	Payload []byte
}

// Bus is the generic publish/subscribe contract.
//
// Semantics:
//   - Topics are opaque non-empty strings chosen by the producer.
//   - Delivery is coalescing and at-most-once: a subscriber whose buffered
//     channel already holds an unread message keeps that one pending wake and
//     the newer publish is folded into it. A consumer must therefore re-read
//     authoritative state up to its head after every wake, never count wakes.
//   - Subscribe returns a channel that is closed when ctx ends.
//   - The bus is in-process only; no cross-instance backplane is promised.
type Bus interface {
	Publish(ctx context.Context, msg Message) error
	Subscribe(ctx context.Context, topic string) (<-chan Message, error)
}
