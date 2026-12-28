// Package observability is the root of the administrator-facing read-only
// performance capability. It joins the snapshot invariant subpackage and owns
// no persistence, no HTTP and no business rule of its own.
package observability

import (
	"context"

	"bashart/backend/capability/observability/api"
	"bashart/backend/capability/observability/snapshot"
)

// Module is the composition root of the observability capability. Every
// operation it exposes is transport-neutral, so an in-process caller and the
// HTTP surface read the same snapshot.
//
// The module is immutable after New and safe for concurrent use.
type Module struct {
	snapshots *snapshot.T
}

var _ api.SnapshotReader = (*Module)(nil)

// New validates the dependency statement and wires the snapshot subpackage. A
// nil probe is accepted: that axis is simply not wired, and reading the full
// snapshot then fails closed with api.ErrUnavailable. The schema probe is the
// exception: a nil schema probe keeps the snapshot readable and reports the
// schema axis as not ready (fail-closed). A nil Redis pool port is tolerated as
// well: the pool counters stay zero and the aggregate status ignores them.
func New(deps api.Deps) (*Module, error) {
	snapshots, err := snapshot.New(snapshot.Deps{
		Database:     deps.Database,
		Redis:        deps.Redis,
		RedisRuntime: deps.RedisRuntime,
		RedisPool:    deps.RedisPool,
		Schema:       deps.Schema,
		Build:        deps.Build,
		StartedAt:    deps.StartedAt,
		Now:          deps.Now,
	})
	if err != nil {
		return nil, err
	}
	return &Module{snapshots: snapshots}, nil
}

// ProcessSnapshot returns the process runtime axis, which needs no injected
// port and therefore never fails.
func (m *Module) ProcessSnapshot() api.ProcessSnapshot {
	return m.snapshots.Process()
}

// Snapshot returns the full read-only snapshot.
func (m *Module) Snapshot(ctx context.Context) (api.ObservabilitySnapshot, error) {
	return m.snapshots.Snapshot(ctx)
}
