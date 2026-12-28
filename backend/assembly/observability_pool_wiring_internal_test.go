package assembly

// White-box wiring test: the pool input is an unexported branch of the
// composition root (wireObservability), while the public surface is an
// administrator HTTP handler that needs a real database handle and a session.
// These assertions pin the invariant behind that branch: an absent pool read is
// not a failing axis, and an injected read is copied verbatim onto the wire.

import (
	"context"
	"testing"

	"bashart/backend/capability/observability"
	observabilityapi "bashart/backend/capability/observability/api"
	"bashart/backend/capability/observability/api/contracttest"
)

// An unwired pool read must leave the port nil: the snapshot then reports a
// zero pool and the aggregate status keeps the healthy verdict, exactly like a
// deployment whose driver exposes no client pool.
func TestObservabilityRedisPool_UnwiredInputLeavesThePortNil(t *testing.T) {
	if port := observabilityRedisPool(nil); port != nil {
		t.Fatalf("unwired pool input = %#v, want a nil port", port)
	}

	deps, _ := contracttest.NewDeps()
	deps.RedisPool = observabilityRedisPool(nil)
	module, err := observability.New(deps)
	if err != nil {
		t.Fatalf("build observability module: %v", err)
	}
	snapshot, err := module.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("snapshot with an unwired pool: %v", err)
	}
	if snapshot.Redis.Pool != (observabilityapi.RedisPoolStats{}) {
		t.Fatalf("pool = %+v, want the zero value", snapshot.Redis.Pool)
	}
	if snapshot.Status != observabilityapi.StatusHealthy {
		t.Fatalf("status = %q, want healthy: an unwired pool read must not degrade the snapshot", snapshot.Status)
	}
}

// Every one of the six counters the shell hands in reaches the wire snapshot
// unchanged, and a wired read keeps the aggregate status healthy.
func TestObservabilityRedisPool_WiredInputIsCopiedVerbatim(t *testing.T) {
	want := observabilityapi.RedisPoolStats{TotalConns: 6, IdleConns: 2, PendingRequests: 1, Hits: 120, Misses: 8, Timeouts: 3}
	port := observabilityRedisPool(func() observabilityapi.RedisPoolStats { return want })
	got, err := port.RedisPool(context.Background())
	if err != nil {
		t.Fatalf("pool read returned an error: %v", err)
	}
	if got != want {
		t.Fatalf("pool = %+v, want %+v", got, want)
	}

	deps, _ := contracttest.NewDeps()
	deps.RedisPool = port
	module, err := observability.New(deps)
	if err != nil {
		t.Fatalf("build observability module: %v", err)
	}
	snapshot, err := module.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("snapshot with a wired pool: %v", err)
	}
	if snapshot.Redis.Pool != want {
		t.Fatalf("snapshot pool = %+v, want %+v", snapshot.Redis.Pool, want)
	}
	if snapshot.Status != observabilityapi.StatusHealthy {
		t.Fatalf("status = %q, want healthy", snapshot.Status)
	}
}
