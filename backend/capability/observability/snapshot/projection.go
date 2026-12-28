package snapshot

import (
	"math"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"bashart/backend/capability/observability/api"
)

// projectRuntime reads the Go runtime of this process directly. It is a pure
// projection of two instants plus the runtime's own counters: no port, no host
// probe and no background sampler.
func projectRuntime(startedAt, collectedAt time.Time) api.ProcessRuntime {
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	process := api.ProcessRuntime{
		UptimeSeconds:  uptimeSeconds(startedAt, collectedAt),
		GoVersion:      runtime.Version(),
		OS:             runtime.GOOS,
		Arch:           runtime.GOARCH,
		NumCPU:         runtime.NumCPU(),
		GOMAXPROCS:     runtime.GOMAXPROCS(0),
		Goroutines:     runtime.NumGoroutine(),
		HeapAllocBytes: stats.HeapAlloc,
		HeapSysBytes:   stats.HeapSys,
		HeapObjects:    stats.HeapObjects,
		SysBytes:       stats.Sys,
		GCCount:        stats.NumGC,
	}
	if stats.LastGC > 0 {
		last := time.Unix(0, int64(stats.LastGC)).UTC()
		process.LastGCAt = &last
	}
	return process
}

// uptimeSeconds clamps a negative age to zero, so a clock that moved backwards
// never reports a negative uptime.
func uptimeSeconds(startedAt, collectedAt time.Time) int64 {
	age := collectedAt.Sub(startedAt)
	if age <= 0 {
		return 0
	}
	return int64(age.Seconds())
}

// deriveStatus projects the axis health facts into one aggregate status. It is a
// pure derivation: the snapshot is healthy only when the database ping
// succeeded, Redis is configured and connected, the runtime axis is valid and the
// applied schema equals the expected one. Every other combination degrades. No
// axis is probed again here.
func deriveStatus(dbConnected, redisConfigured, redisConnected, runtimeValid, schemaReady bool) api.Status {
	if dbConnected && redisConfigured && redisConnected && runtimeValid && schemaReady {
		return api.StatusHealthy
	}
	return api.StatusDegraded
}

// projectRedisInfo projects one INFO read onto the Redis axis: the reply text
// plus the measured command round trip. The latency is the INFO round trip the
// diagnostic path actually depends on, clamped to at least 1 ms so a fast reply
// never reads as "no measurement".
func projectRedisInfo(info api.RedisInfo) api.RedisStats {
	redis := projectInfoReply(info.Text)
	redis.LatencyMs = info.LatencyMs
	if redis.LatencyMs < 1 {
		redis.LatencyMs = 1
	}
	return redis
}

// projectInfoReply projects the INFO text onto the Redis axis. A counter the
// reply does not carry stays zero instead of being invented.
func projectInfoReply(info string) api.RedisStats {
	values := parseInfoReply(info)
	hits := infoInt(values, "keyspace_hits")
	misses := infoInt(values, "keyspace_misses")
	return api.RedisStats{
		Version:          values["redis_version"],
		UptimeSeconds:    infoInt(values, "uptime_in_seconds"),
		UsedMemoryBytes:  infoInt(values, "used_memory"),
		PeakMemoryBytes:  infoInt(values, "used_memory_peak"),
		MaxMemoryBytes:   infoInt(values, "maxmemory"),
		MaxMemoryPolicy:  values["maxmemory_policy"],
		ConnectedClients: infoInt(values, "connected_clients"),
		BlockedClients:   infoInt(values, "blocked_clients"),
		OpsPerSecond:     infoInt(values, "instantaneous_ops_per_sec"),
		KeyspaceHits:     hits,
		KeyspaceMisses:   misses,
		HitRatePercent:   hitRatePercent(hits, misses),
		ExpiredKeys:      infoInt(values, "expired_keys"),
		EvictedKeys:      infoInt(values, "evicted_keys"),
	}
}

// parseInfoReply splits one INFO reply into its `key:value` pairs. Section
// headers ("# Server") and blank lines are skipped, and only the first colon
// separates the key so a value may carry colons of its own.
func parseInfoReply(info string) map[string]string {
	values := make(map[string]string)
	for _, line := range strings.Split(info, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		values[strings.TrimSpace(key)] = strings.TrimSpace(value)
	}
	return values
}

// infoInt reads one integer counter; an absent or unparsable value reads as zero.
func infoInt(values map[string]string, key string) int64 {
	parsed, err := strconv.ParseInt(values[key], 10, 64)
	if err != nil {
		return 0
	}
	return parsed
}

// hitRatePercent is the cache hit rate in percent, rounded to two decimals. No
// lookup at all reads as zero rather than as a perfect or an infinite rate.
func hitRatePercent(hits, misses int64) float64 {
	total := hits + misses
	if total <= 0 {
		return 0
	}
	return math.Round(float64(hits)/float64(total)*10000) / 100
}

// projectSchemaVersions compares the applied and expected version sets. Versions
// are zero-padded strings, so the lexicographic maximum is the numeric maximum.
// Ready is strict set equality; Pending is expected minus applied in ascending
// order and is always a list, never nil.
//
// The set comparison lives here, in the projection: the capability never imports
// the migration package and never re-derives the expected list.
func projectSchemaVersions(versions api.SchemaVersions) api.SchemaStats {
	applied := make(map[string]struct{}, len(versions.Applied))
	current := ""
	for _, version := range versions.Applied {
		applied[version] = struct{}{}
		if version > current {
			current = version
		}
	}
	expected := make(map[string]struct{}, len(versions.Expected))
	expectedTop := ""
	for _, version := range versions.Expected {
		expected[version] = struct{}{}
		if version > expectedTop {
			expectedTop = version
		}
	}

	pending := make([]string, 0, len(expected))
	for version := range expected {
		if _, ok := applied[version]; !ok {
			pending = append(pending, version)
		}
	}
	sort.Strings(pending)

	ready := len(applied) == len(expected)
	if ready {
		for version := range expected {
			if _, ok := applied[version]; !ok {
				ready = false
				break
			}
		}
	}

	return api.SchemaStats{
		Current:  current,
		Expected: expectedTop,
		Ready:    ready,
		Pending:  pending,
	}
}
