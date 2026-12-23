// axis: none

// Package api is the contract surface of the observability capability.
//
// It declares one read-only snapshot of the running process: the process
// runtime axis (goroutines, heap, GC, uptime), the database connection pool,
// the projection of the Redis INFO reply and the static build summary. Every
// type here is evidence an administrator reads; none of them is a control, so
// the capability holds no write path, no cache and no timer.
package api

import (
	"context"
	"time"
)

// Snapshot is one read-only performance snapshot.
type Snapshot struct {
	// ProcessSnapshot is the subset that needs no external port.
	ProcessSnapshot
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
	Version        string `json:"version"`
	Revision       string `json:"revision"`
	DatabaseDriver string `json:"database_driver"`
	// Subsystems are the subsystems this process actually enabled, named by the
	// composition root in wiring order.
	Subsystems []string `json:"subsystems,omitempty"`
}

// DatabaseStats is the read-only snapshot of the process database connection
// pool. Every counter is cumulative since the handle was opened.
type DatabaseStats struct {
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

// RedisStats is the read-only projection of one Redis INFO reply (server,
// clients, memory and stats sections). A counter the server does not report
// stays zero, and HitRatePercent stays zero when the server reported no lookup
// at all, so a reader is never shown an invented rate.
type RedisStats struct {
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

// SnapshotReader is the read-only contract the HTTP surface projects. The
// capability's Module satisfies it.
type SnapshotReader interface {
	// ProcessSnapshot returns the axis that needs no external port.
	ProcessSnapshot() ProcessSnapshot
	// Snapshot returns the full snapshot, or a classified error when an axis
	// cannot be read. It never returns a partial snapshot pretending to be whole.
	Snapshot(ctx context.Context) (Snapshot, error)
}
