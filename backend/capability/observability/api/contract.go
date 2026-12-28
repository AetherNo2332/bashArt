// axis: none

// Package api is the contract surface of the observability capability.
//
// It declares one read-only snapshot of the running process: the process
// runtime axis (goroutines, heap, GC, uptime), the database connection pool,
// the database migration state, the projection of the Redis INFO reply and the
// static build summary. Every type here is evidence an administrator reads; none
// of them is a control, so the capability holds no write path, no cache and no
// timer.
//
// Excluded by design (A10): host / disk / load-average / host memory, database
// internal statistics, Redis cacheGroups, hostname, pid, and any cache-clear
// write endpoint. The Redis client connection pool is part of the Redis axis: the
// go-redis driver maintains real counters on its own pool, so the wire carries
// the six counters an administrator reads instead of a dump of every driver
// field. There is no automatic refresh: a snapshot is read on request.
package api

import (
	"context"
	"time"
)

// ObservabilitySnapshot is one read-only performance snapshot.
type ObservabilitySnapshot struct {
	// ProcessSnapshot is the subset that needs no external port.
	ProcessSnapshot
	// Status is the aggregate health derived from the three axes below. It is a
	// pure projection: the snapshot neither writes nor caches it.
	Status Status `json:"status"`
	// Database is the connection pool of the process database handle.
	Database DatabaseStats `json:"database"`
	// Redis is the projection of the server INFO reply.
	Redis RedisStats `json:"redis"`
	// Schema is the applied-versus-expected migration state. It sits on the
	// snapshot layer, not inside DatabaseStats, because the process-only subset
	// must stay readable with no injected port.
	Schema SchemaStats `json:"schema"`
}

// ProcessSnapshot is the always-available axis: the process runtime plus the
// static build summary. It needs no injected port, so an administrator can
// still read it while a backend is failing.
type ProcessSnapshot struct {
	// CollectedAt is the injected clock reading of this collection.
	CollectedAt time.Time      `json:"collected_at"`
	Process     ProcessRuntime `json:"process"`
	Build       BuildSummary   `json:"build"`
}

// ProcessRuntime is the process runtime axis, read from the Go runtime of this
// process. It describes the process only: no host, disk or load-average probe.
type ProcessRuntime struct {
	// UptimeSeconds is the process uptime at collection time, clamped at zero so
	// a skewed clock never reports a negative age.
	UptimeSeconds int64  `json:"uptime_seconds"`
	GoVersion     string `json:"go_version"`
	OS            string `json:"os"`
	Arch          string `json:"arch"`
	NumCPU        int    `json:"num_cpu"`
	GOMAXPROCS    int    `json:"gomaxprocs"`
	Goroutines    int    `json:"goroutines"`
	// HeapAllocBytes is the live heap, HeapSysBytes the heap reserved from the
	// OS and SysBytes everything the runtime took from the OS.
	HeapAllocBytes uint64 `json:"heap_alloc_bytes"`
	HeapSysBytes   uint64 `json:"heap_sys_bytes"`
	HeapObjects    uint64 `json:"heap_objects"`
	SysBytes       uint64 `json:"sys_bytes"`
	GCCount        uint32 `json:"gc_count"`
	// LastGCAt is nil when this process has not completed a GC yet.
	LastGCAt *time.Time `json:"last_gc_at,omitempty"`
}

// BuildSummary is the static summary the composition root knows at construction
// time. The snapshot does not derive it from the wired ports: a port may serve a
// subsystem that configuration disabled, and a version is never a runtime fact.
type BuildSummary struct {
	Version  string `json:"version"`
	Revision string `json:"revision"`
	// BuildTime is the RFC 3339 instant this process image was built. It is
	// filled by the composition root; an empty string means unknown, not zero.
	BuildTime      string `json:"build_time"`
	DatabaseDriver string `json:"database_driver"`
}

// DatabaseStats is the read-only snapshot of the process database connection
// pool. Every counter is cumulative since the handle was opened.
type DatabaseStats struct {
	// Connected reports the probe's ping succeeded. A failed ping is an error
	// instead of a zero pool, so this flag is true only on the success path.
	Connected bool `json:"connected"`
	// PingLatencyMs is the measured round trip of the adapter's ping, at least 1
	// when the ping succeeded.
	PingLatencyMs      int64 `json:"ping_latency_ms"`
	MaxOpenConnections int   `json:"max_open_connections"`
	OpenConnections    int   `json:"open_connections"`
	InUse              int   `json:"in_use"`
	Idle               int   `json:"idle"`
	// WaitCount and WaitDurationMs are the cumulative acquire waits.
	WaitCount         int64 `json:"wait_count"`
	WaitDurationMs    int64 `json:"wait_duration_ms"`
	MaxIdleClosed     int64 `json:"max_idle_closed"`
	MaxLifetimeClosed int64 `json:"max_lifetime_closed"`
	// DatabaseBytes is the on-disk size of the whole database. A failed read is
	// an axis error rather than zero, because zero reads as "the database is
	// empty".
	DatabaseBytes int64 `json:"database_bytes"`
}

// SchemaStats is the migration-state projection of the process database: the
// applied and expected top versions plus the pending set. It is a set comparison
// performed by the projection, so the capability never imports the migration
// package.
//
// An unwired schema probe is not a ready schema: the snapshot reports Ready=false
// with empty Current / Expected and an empty Pending list, so a deployment that
// injected no probe reads as "not verified" instead of "up to date"
// (fail-closed).
type SchemaStats struct {
	// Current is the highest applied version. Empty means nothing is applied.
	Current string `json:"current"`
	// Expected is the highest version this binary ships.
	Expected string `json:"expected"`
	// Ready reports the applied and expected sets are strictly equal.
	Ready bool `json:"ready"`
	// Pending is expected minus applied in ascending order. It is always a list,
	// never null.
	Pending []string `json:"pending"`
}

// RedisPoolStats is the state of the process Redis client connection pool: the
// instantaneous connection counts plus the cumulative request counters the
// go-redis driver maintains on its own pool. Every field is an int64 so the wire
// carries one numeric shape per counter, and a counter the driver does not
// report reads as zero instead of a fabricated value.
type RedisPoolStats struct {
	// TotalConns is the connections the pool currently holds, in use plus idle.
	TotalConns int64 `json:"total_conns"`
	// IdleConns is the connections currently idle in the pool.
	IdleConns int64 `json:"idle_conns"`
	// PendingRequests is the requests waiting for a connection at read time.
	PendingRequests int64 `json:"pending_requests"`
	// Hits is the cumulative count of requests served from the pool without
	// waiting.
	Hits int64 `json:"hits"`
	// Misses is the cumulative count of requests that had to wait for a
	// connection.
	Misses int64 `json:"misses"`
	// Timeouts is the cumulative count of requests whose wait for a connection
	// timed out.
	Timeouts int64 `json:"timeouts"`
}

// RedisStats is the read-only projection of one Redis INFO reply (server,
// clients, memory and stats sections) plus the client-side key count, the
// client-side pool counters and the measured INFO round trip. A counter the
// server does not report stays zero, and HitRatePercent stays zero when the
// server reported no lookup at all, so a reader is never shown an invented rate.
type RedisStats struct {
	// Configured reports a Redis probe was wired for this process. It is the
	// deployment-level fact, independent of whether the server answered.
	Configured bool `json:"configured"`
	// Connected reports the probe's read succeeded against the server.
	Connected bool `json:"connected"`
	// Keys is the number of keys in the configured logical database (DBSize). It
	// stays zero when the adapter exposes no such read.
	Keys int64 `json:"keys"`
	// LatencyMs is the round trip of the INFO command in milliseconds, at least 1
	// on the success path. It is not a separate PING: the INFO read is the command
	// this diagnostic path actually depends on. A failed read is an axis error, so
	// the field is meaningful only when Connected is true.
	LatencyMs int64 `json:"latency_ms"`
	// Pool is the client-side connection pool of this process. It stays at its
	// zero value when no pool port is wired; a wired read failure is an axis
	// error rather than a zero pool, so a reader never sees a fabricated idle
	// pool.
	Pool RedisPoolStats `json:"pool"`

	Version         string `json:"version"`
	UptimeSeconds   int64  `json:"uptime_seconds"`
	UsedMemoryBytes int64  `json:"used_memory_bytes"`
	PeakMemoryBytes int64  `json:"peak_memory_bytes"`
	// MaxMemoryBytes is zero when the server runs without a memory limit.
	MaxMemoryBytes   int64  `json:"max_memory_bytes"`
	MaxMemoryPolicy  string `json:"max_memory_policy"`
	ConnectedClients int64  `json:"connected_clients"`
	BlockedClients   int64  `json:"blocked_clients"`
	OpsPerSecond     int64  `json:"ops_per_second"`
	KeyspaceHits     int64  `json:"keyspace_hits"`
	KeyspaceMisses   int64  `json:"keyspace_misses"`
	// HitRatePercent is keyspace_hits / (hits + misses) in percent, rounded to
	// two decimals.
	HitRatePercent float64 `json:"hit_rate_percent"`
	ExpiredKeys    int64   `json:"expired_keys"`
	EvictedKeys    int64   `json:"evicted_keys"`
}

// Status is the aggregate health of this process as projected by the snapshot.
// It is derived once, here on the read path: no reader recomputes it from the
// raw axis counters, and the snapshot neither writes nor caches it.
type Status string

const (
	// StatusHealthy reports every wired axis answered: the database ping
	// succeeded, Redis is configured and connected, the schema is ready and the
	// runtime axis is valid.
	StatusHealthy Status = "healthy"
	// StatusDegraded reports at least one axis did not answer its read, or the
	// applied schema does not match the expected one.
	StatusDegraded Status = "degraded"
)

// SnapshotReader is the read-only contract the HTTP surface projects. The
// capability's Module satisfies it.
type SnapshotReader interface {
	// ProcessSnapshot returns the axis that needs no external port.
	ProcessSnapshot() ProcessSnapshot
	// Snapshot returns the full snapshot, or a classified error when an axis
	// cannot be read. It never returns a partial snapshot pretending to be whole.
	Snapshot(ctx context.Context) (ObservabilitySnapshot, error)
}
