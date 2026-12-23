package snapshot

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/observability/api"
)

const redisSampleInfo = `# Server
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

func sampleClock() time.Time { return time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC) }

// fakeDatabase answers with the configured pool counters or failure.
type fakeDatabase struct {
	stats api.DatabaseStats
	err   error
	calls int
}

func (f *fakeDatabase) DatabaseStats(context.Context) (api.DatabaseStats, error) {
	f.calls++
	if f.err != nil {
		return api.DatabaseStats{}, f.err
	}
	return f.stats, nil
}

// fakeRedis answers with the configured INFO reply or failure.
type fakeRedis struct {
	info  string
	err   error
	calls int
}

func (f *fakeRedis) RedisInfo(context.Context) (string, error) {
	f.calls++
	if f.err != nil {
		return "", f.err
	}
	return f.info, nil
}

func newSnapshot(t *testing.T, database databaseProbe, redis redisProbe) *T {
	t.Helper()
	snapshots, err := New(Deps{
		Database:  database,
		Redis:     redis,
		Build:     api.BuildSummary{Version: "v1", Revision: "abc", DatabaseDriver: "sqlite"},
		StartedAt: sampleClock().Add(-time.Hour),
		Now:       sampleClock,
	})
	if err != nil {
		t.Fatalf("new snapshot: %v", err)
	}
	return snapshots
}

func TestNew_RequiresTheClock(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("New accepted a dependency statement without a clock")
	}
}

func TestNew_FallsBackToConstructionTimeForTheUptime(t *testing.T) {
	snapshots, err := New(Deps{Now: sampleClock})
	if err != nil {
		t.Fatalf("new snapshot: %v", err)
	}
	if process := snapshots.Process().Process; process.UptimeSeconds != 0 {
		t.Fatalf("uptime = %d, want 0 when the process start instant is unknown", process.UptimeSeconds)
	}
}

func TestProcess_ReadsTheRuntimeWithoutAnyPort(t *testing.T) {
	snapshots := newSnapshot(t, nil, nil)
	process := snapshots.Process()
	if !process.CollectedAt.Equal(sampleClock()) {
		t.Fatalf("collected_at = %s, want the injected clock reading", process.CollectedAt)
	}
	if process.Process.UptimeSeconds != 3600 {
		t.Fatalf("uptime = %d, want 3600", process.Process.UptimeSeconds)
	}
	if process.Process.Goroutines < 1 {
		t.Fatalf("goroutines = %d, want at least the running test", process.Process.Goroutines)
	}
	if process.Process.GoVersion == "" || process.Process.OS == "" || process.Process.Arch == "" {
		t.Fatalf("runtime identity is incomplete: %+v", process.Process)
	}
	if process.Build.DatabaseDriver != "sqlite" {
		t.Fatalf("build summary = %+v, want the injected driver", process.Build)
	}
}

func TestSnapshot_ProjectsEveryAxis(t *testing.T) {
	database := &fakeDatabase{stats: api.DatabaseStats{MaxOpenConnections: 20, InUse: 4, WaitCount: 9}}
	redis := &fakeRedis{info: redisSampleInfo}
	snapshots := newSnapshot(t, database, redis)

	snapshot, err := snapshots.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if database.calls != 1 || redis.calls != 1 {
		t.Fatalf("port calls = %d/%d, want exactly one read per axis", database.calls, redis.calls)
	}
	if snapshot.Database.InUse != 4 || snapshot.Database.WaitCount != 9 {
		t.Fatalf("database = %+v, want the port's counters", snapshot.Database)
	}
	if snapshot.Redis.Version != "7.2.4" || snapshot.Redis.ConnectedClients != 12 || snapshot.Redis.OpsPerSecond != 42 {
		t.Fatalf("redis = %+v, want the INFO projection", snapshot.Redis)
	}
	if snapshot.Redis.HitRatePercent != 75 {
		t.Fatalf("hit rate = %v, want 75", snapshot.Redis.HitRatePercent)
	}
	if !snapshot.CollectedAt.Equal(sampleClock()) {
		t.Fatalf("collected_at = %s, want the injected clock reading", snapshot.CollectedAt)
	}
}

func TestSnapshot_RefusesAnUnwiredDatabaseProbe(t *testing.T) {
	snapshots := newSnapshot(t, nil, &fakeRedis{info: redisSampleInfo})
	if _, err := snapshots.Snapshot(context.Background()); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("err = %v, want api.ErrUnavailable", err)
	}
}

func TestSnapshot_RefusesAnUnwiredRedisProbe(t *testing.T) {
	snapshots := newSnapshot(t, &fakeDatabase{}, nil)
	_, err := snapshots.Snapshot(context.Background())
	if !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("err = %v, want api.ErrUnavailable", err)
	}
	if !strings.Contains(err.Error(), "redis") {
		t.Fatalf("err = %v, want the unwired axis named", err)
	}
}

func TestSnapshot_KeepsTheSentinelOfTheFailingAxis(t *testing.T) {
	brokenDatabase := errors.New("pool exhausted")
	snapshots := newSnapshot(t, &fakeDatabase{err: brokenDatabase}, &fakeRedis{info: redisSampleInfo})
	_, err := snapshots.Snapshot(context.Background())
	if !errors.Is(err, api.ErrDatabaseUnavailable) || !errors.Is(err, brokenDatabase) {
		t.Fatalf("err = %v, want api.ErrDatabaseUnavailable wrapping the cause", err)
	}

	brokenRedis := errors.New("INFO refused")
	snapshots = newSnapshot(t, &fakeDatabase{}, &fakeRedis{err: brokenRedis})
	_, err = snapshots.Snapshot(context.Background())
	if !errors.Is(err, api.ErrRedisUnavailable) || !errors.Is(err, brokenRedis) {
		t.Fatalf("err = %v, want api.ErrRedisUnavailable wrapping the cause", err)
	}
}

func TestProjectRedis_ToleratesAMissingReply(t *testing.T) {
	empty := projectRedis("")
	if empty.HitRatePercent != 0 || empty.Version != "" || empty.UsedMemoryBytes != 0 {
		t.Fatalf("empty INFO projected %+v, want zero values", empty)
	}
	partial := projectRedis("used_memory:2048\nkeyspace_hits:not-a-number")
	if partial.UsedMemoryBytes != 2048 {
		t.Fatalf("used memory = %d, want 2048", partial.UsedMemoryBytes)
	}
	if partial.KeyspaceHits != 0 || partial.HitRatePercent != 0 {
		t.Fatalf("unparsable counters = %+v, want zeros", partial)
	}
}

func TestHitRatePercent_IsZeroWithoutLookups(t *testing.T) {
	if rate := hitRatePercent(0, 0); rate != 0 {
		t.Fatalf("rate = %v, want 0", rate)
	}
	if rate := hitRatePercent(1, 2); rate != 33.33 {
		t.Fatalf("rate = %v, want 33.33 rounded to two decimals", rate)
	}
}

func TestUptimeSeconds_ClampsABackwardsClock(t *testing.T) {
	collected := sampleClock()
	if uptime := uptimeSeconds(collected.Add(time.Hour), collected); uptime != 0 {
		t.Fatalf("uptime = %d, want 0", uptime)
	}
}
