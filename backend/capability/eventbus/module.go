// Package eventbus is the generic in-process wake bus capability. The domain
// root is a thin aggregate: it wires the bus invariant and exposes nothing else.
package eventbus

import (
	"context"

	"bashart/backend/capability/eventbus/api"
	"bashart/backend/capability/eventbus/bus"
)

// Module is the eventbus aggregate. It holds one immutable subpackage facade
// and implements api.Bus.
type Module struct {
	bus *bus.T
}

// New is the only constructor of the eventbus capability.
func New(deps api.Deps) (*Module, error) {
	inner, err := bus.New(bus.Deps{})
	if err != nil {
		return nil, err
	}
	return &Module{bus: inner}, nil
}

// Publish fans one opaque wake out to the topic's subscribers.
func (m *Module) Publish(ctx context.Context, msg api.Message) error {
	return m.bus.Publish(ctx, msg)
}

// Subscribe returns a coalescing wake channel for topic.
func (m *Module) Subscribe(ctx context.Context, topic string) (<-chan api.Message, error) {
	return m.bus.Subscribe(ctx, topic)
}
