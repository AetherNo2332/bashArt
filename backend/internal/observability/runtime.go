package observability

import (
	"context"
	"time"
)

// Runtime owns the in-process event aggregator and the configured exporter.
// The composition root records through one value and closes it during drain.
type Runtime struct {
	aggregator *Aggregator
	exporter   *Exporter
}

func NewRuntime(capacity int) *Runtime {
	return &Runtime{aggregator: NewAggregator(capacity), exporter: NewConfiguredExporter()}
}

func (r *Runtime) Record(event Event) {
	if r == nil {
		return
	}
	if r.aggregator == nil {
		r.aggregator = NewAggregator(4096)
	}
	r.aggregator.Record(event)
	if r.exporter != nil {
		_ = r.exporter.Emit(event)
	}
}

func (r *Runtime) Snapshot(window time.Duration) Snapshot {
	if r == nil || r.aggregator == nil {
		return Snapshot{}
	}
	return r.aggregator.Snapshot(window)
}

func (r *Runtime) CloseContext(ctx context.Context) {
	if r == nil || r.exporter == nil {
		return
	}
	r.exporter.CloseContext(ctx)
}
