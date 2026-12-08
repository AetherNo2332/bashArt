package tool

import "errors"

// ErrUnregisteredTool reports a tool name that has neither a route nor a
// fallback consumer. It is a configuration error, not a model-output error.
var ErrUnregisteredTool = errors.New("agent tool is not registered")

// ErrNoConsumer reports a dispatcher that has no consumer at all, or a routed
// consumer that declined and left no fallback.
var ErrNoConsumer = errors.New("agent tool has no consumer")

// Consumer handles one dispatch request. handled=false lets the dispatcher try
// the fallback; a nil error with handled=true means the call was consumed.
type Consumer[C any] func(C) (handled bool, err error)

// Dispatcher is the generic Agent tool dispatch skeleton. Business routing stays
// with the caller: this type only enforces the two failure boundaries that are
// easy to lose when dispatch is inlined — an unregistered tool and a missing
// consumer must fail closed instead of silently returning nil.
type Dispatcher[C any] struct {
	name     string
	routes   map[string]Consumer[C]
	fallback Consumer[C]
}

// NewDispatcher creates an empty dispatcher. name is used only for diagnostics.
func NewDispatcher[C any](name string) *Dispatcher[C] {
	return &Dispatcher[C]{name: name, routes: map[string]Consumer[C]{}}
}

// Route registers the consumer for one exact tool name.
func (d *Dispatcher[C]) Route(name string, consumer Consumer[C]) *Dispatcher[C] {
	if d != nil && name != "" && consumer != nil {
		d.routes[name] = consumer
	}
	return d
}

// Fallback registers the consumer used when no exact route matched or the
// routed consumer declined.
func (d *Dispatcher[C]) Fallback(consumer Consumer[C]) *Dispatcher[C] {
	if d != nil && consumer != nil {
		d.fallback = consumer
	}
	return d
}

// Dispatch runs the exact route first and then the fallback. Empty or unknown
// tools fail closed with a typed sentinel; they never fall through as success.
func (d *Dispatcher[C]) Dispatch(name string, request C) error {
	if d == nil || (len(d.routes) == 0 && d.fallback == nil) {
		return ErrNoConsumer
	}
	if name == "" {
		return ErrUnregisteredTool
	}
	if consumer, ok := d.routes[name]; ok {
		handled, err := consumer(request)
		if handled {
			return err
		}
	}
	if d.fallback == nil {
		return ErrUnregisteredTool
	}
	handled, err := d.fallback(request)
	if !handled {
		return ErrNoConsumer
	}
	return err
}
