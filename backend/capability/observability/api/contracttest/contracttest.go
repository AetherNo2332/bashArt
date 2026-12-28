// axis: none

// Package contracttest runs the observability contract against the wired module.
// It depends only on api/ plus zero-IO probes, so a consumer proves two things at
// once: the contract is implementable without a database handle or a Redis
// client, and the documented construction rules hold.
//
// Run is generic so a consumer can pass its own constructor directly
// (contracttest.Run(t, observability.New)) without naming api.Deps in its test
// file: ports declared in api/deps.go may only be referenced by assembly/,
// module.go and api/** (guard G3).
package contracttest

import (
	"context"
	"testing"
	"time"

	"bashart/backend/capability/observability/api"
)

// Deps is the capability's dependency statement, aliased so a consumer test
// never spells api.Deps.
type Deps = api.Deps

// RedisSampleInfo is one recorded INFO reply, with every section the snapshot
// projects: server, clients, memory and stats.
const RedisSampleInfo = `# Server
redis_version:7.2.4
uptime_in_seconds:86400

# Clients
connected_clients:12
blocked_clients:1

# Memory
used_memory:1048576
used_memory_peak:2097152
maxmemory:0
maxmemory_policy:noeviction

# Stats
instantaneous_ops_per_sec:42
keyspace_hits:300
keyspace_misses:100
expired_keys:7
evicted_keys:3`

// Ports are the zero-IO probes: they answer with the configured snapshot and
// fail only when a test asks them to. One value satisfies every read port of the
// capability, so a consumer never has to build five fakes to test one axis.
type Ports struct {
	Database    api.DatabaseStats
	DatabaseErr error

	RedisText      string
	RedisLatencyMs int64
	RedisErr       error

	Keys    int64
	KeysErr error

	Pool    api.RedisPoolStats
	PoolErr error

	Schema    api.SchemaVersions
	SchemaErr error
}

// DatabaseStats answers with the configured pool counters or failure.
func (p *Ports) DatabaseStats(context.Context) (api.DatabaseStats, error) {
	if p.DatabaseErr != nil {
		return api.DatabaseStats{}, p.DatabaseErr
	}
	return p.Database, nil
}

// RedisInfo answers with the configured INFO reply and round trip, or failure.
func (p *Ports) RedisInfo(context.Context) (api.RedisInfo, error) {
	if p.RedisErr != nil {
		return api.RedisInfo{}, p.RedisErr
	}
	return api.RedisInfo{Text: p.RedisText, LatencyMs: p.RedisLatencyMs}, nil
}

// RedisKeys answers with the configured DBSize or failure.
func (p *Ports) RedisKeys(context.Context) (int64, error) {
	if p.KeysErr != nil {
		return 0, p.KeysErr
	}
	return p.Keys, nil
}

// RedisPool answers with the configured client pool counters or failure.
func (p *Ports) RedisPool(context.Context) (api.RedisPoolStats, error) {
	if p.PoolErr != nil {
		return api.RedisPoolStats{}, p.PoolErr
	}
	return p.Pool, nil
}

// SchemaVersions answers with the configured applied / expected sets or failure.
func (p *Ports) SchemaVersions(context.Context) (api.SchemaVersions, error) {
	if p.SchemaErr != nil {
		return api.SchemaVersions{}, p.SchemaErr
	}
	return p.Schema, nil
}

// NewDeps returns a valid dependency statement plus the probes it is wired to. A
// consumer replaces the part it cares about and never has to name api.Deps
// directly (guard G3). The default schema sample has applied == expected, so the
// ready path is exercised by default and a test that wants a pending version
// overrides ports.Schema.
func NewDeps() (api.Deps, *Ports) {
	ports := &Ports{
		Database: api.DatabaseStats{
			PingLatencyMs:      1,
			MaxOpenConnections: 20,
			OpenConnections:    2,
			InUse:              1,
			Idle:               1,
			WaitCount:          3,
			WaitDurationMs:     6,
			DatabaseBytes:      1048576,
		},
		RedisText:      RedisSampleInfo,
		RedisLatencyMs: 2,
		Keys:           42,
		Pool:           api.RedisPoolStats{TotalConns: 6, IdleConns: 2, PendingRequests: 1, Hits: 120, Misses: 8, Timeouts: 3},
		Schema: api.SchemaVersions{
			Applied:  []string{"00001", "00002"},
			Expected: []string{"00001", "00002"},
		},
	}
	return api.Deps{
		Database:     ports,
		Redis:        ports,
		RedisRuntime: ports,
		RedisPool:    ports,
		Schema:       ports,
		Build:        api.BuildSummary{Version: "test", Revision: "deadbeef", DatabaseDriver: "sqlite"},
		StartedAt:    time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC),
		Now:          func() time.Time { return time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC) },
	}, ports
}

// Run drives the capability constructor over the contract's dependency
// statement: a missing clock must fail closed, and a valid statement must build
// the capability.
func Run[T any](t *testing.T, newModule func(api.Deps) (T, error)) {
	t.Helper()
	deps, _ := NewDeps()
	if _, err := newModule(deps); err != nil {
		t.Fatalf("valid deps rejected: %v", err)
	}
	missingClock, _ := NewDeps()
	missingClock.Now = nil
	if _, err := newModule(missingClock); err == nil {
		t.Fatal("the constructor accepted a dependency statement without a clock")
	}
	unwired, _ := NewDeps()
	unwired.Database = nil
	unwired.Redis = nil
	if _, err := newModule(unwired); err != nil {
		t.Fatalf("an unwired port must still build the module: %v", err)
	}
}
