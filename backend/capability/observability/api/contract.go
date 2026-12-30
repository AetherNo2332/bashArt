// axis: none

// Package api is the contract surface of the observability capability.
//
// It declares one read-only snapshot of the running process: the process
// runtime axis (goroutines, heap, GC, uptime), the database connection pool,
// the projection of the Redis INFO reply and the static build summary. Every
// type here is evidence an administrator reads; none of them is a control, so
// the capability holds no write path, no cache and no timer.
//
// Excluded by design (A10): host / disk / load-average / host memory, database
// internal statistics, Redis cacheGroups, hostname, pid, and any cache-clear
// write endpoint. There is no automatic refresh: a snapshot is read on request.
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
	// Subsystems are the subsystems this process actually enabled, named by the
	// composition root in wiring order.
	Subsystems []string `json:"subsystems,omitempty"`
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
}

// RedisPoolStats is the read-only projection of the RESP client's connection
// pool. Counters are cumulative since the handle was opened; an adapter that
// exposes no pool leaves every counter at zero rather than reporting a full
// idle pool as a fact.
type RedisPoolStats struct {
	Hits     int64 `json:"hits"`
	Misses   int64 `json:"misses"`
	Timeouts int64 `json:"timeouts"`
	Total    int64 `json:"total"`
	Idle     int64 `json:"idle"`
	Stale    int64 `json:"stale"`
	Pending  int64 `json:"pending"`
}

// RedisStats is the read-only projection of one Redis INFO reply (server,
// clients, memory and stats sections) plus the client pool read. A counter the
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
	// Pool is the client connection pool projection.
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
	// succeeded, Redis is configured and connected, and the runtime axis is
	// valid.
	StatusHealthy Status = "healthy"
	// StatusDegraded reports at least one axis did not answer its read.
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
