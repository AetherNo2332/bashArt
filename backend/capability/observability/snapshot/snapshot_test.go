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

// fakeRedis answers with the configured INFO read or failure.
type fakeRedis struct {
	info  api.RedisInfo
	err   error
	calls int
}

func (f *fakeRedis) RedisInfo(context.Context) (api.RedisInfo, error) {
	f.calls++
	if f.err != nil {
		return api.RedisInfo{}, f.err
	}
	return f.info, nil
}

// fakeRuntime answers the optional DBSize read, or fails on demand.
type fakeRuntime struct {
	keys      int64
	keysErr   error
	keysCalls int
}

func (f *fakeRuntime) RedisKeys(context.Context) (int64, error) {
	f.keysCalls++
	if f.keysErr != nil {
		return 0, f.keysErr
	}
	return f.keys, nil
}

// fakeRedisPool answers the optional client pool read, or fails on demand.
type fakeRedisPool struct {
	stats api.RedisPoolStats
	err   error
	calls int
}

func (f *fakeRedisPool) RedisPool(context.Context) (api.RedisPoolStats, error) {
	f.calls++
	if f.err != nil {
		return api.RedisPoolStats{}, f.err
	}
	return f.stats, nil
}

// fakeSchema answers the optional migration-state read, or fails on demand.
type fakeSchema struct {
	versions api.SchemaVersions
	err      error
	calls    int
}

func (f *fakeSchema) SchemaVersions(context.Context) (api.SchemaVersions, error) {
	f.calls++
	if f.err != nil {
		return api.SchemaVersions{}, f.err
	}
	return f.versions, nil
}

// readySchema is the applied == expected sample used by the default helpers, so
// the healthy path is reachable.
func readySchema() api.SchemaVersions {
	return api.SchemaVersions{Applied: []string{"00001", "00002"}, Expected: []string{"00001", "00002"}}
}

func newSnapshot(t *testing.T, database databaseProbe, redis redisProbe) *T {
	t.Helper()
	return newSnapshotWithDeps(t, Deps{Database: database, Redis: redis, Schema: &fakeSchema{versions: readySchema()}})
}

func newSnapshotWithRuntime(t *testing.T, database databaseProbe, redis redisProbe, runtime redisRuntime) *T {
	t.Helper()
	return newSnapshotWithDeps(t, Deps{Database: database, Redis: redis, RedisRuntime: runtime, Schema: &fakeSchema{versions: readySchema()}})
}

func newSnapshotWithDeps(t *testing.T, deps Deps) *T {
	t.Helper()
	deps.Build = api.BuildSummary{Version: "v1", Revision: "abc", BuildTime: "2026-12-24T09:00:00Z", DatabaseDriver: "sqlite"}
	deps.StartedAt = sampleClock().Add(-time.Hour)
	deps.Now = sampleClock
	snapshots, err := New(deps)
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
	if process.Build.Version != "v1" || process.Build.Revision != "abc" {
		t.Fatalf("build summary = %+v, want version and revision carried through", process.Build)
	}
	if process.Build.BuildTime != "2026-12-24T09:00:00Z" {
		t.Fatalf("build summary = %+v, want build_time carried through", process.Build)
	}
}

func TestSnapshot_ProjectsEveryAxis(t *testing.T) {
	database := &fakeDatabase{stats: api.DatabaseStats{MaxOpenConnections: 20, InUse: 4, WaitCount: 9, DatabaseBytes: 2048}}
	redis := &fakeRedis{info: api.RedisInfo{Text: redisSampleInfo, LatencyMs: 3}}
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
	if snapshot.Database.DatabaseBytes != 2048 {
		t.Fatalf("database_bytes = %d, want the port's size", snapshot.Database.DatabaseBytes)
	}
	if snapshot.Redis.Version != "7.2.4" || snapshot.Redis.ConnectedClients != 12 || snapshot.Redis.OpsPerSecond != 42 {
		t.Fatalf("redis = %+v, want the INFO projection", snapshot.Redis)
	}
	if snapshot.Redis.HitRatePercent != 75 {
		t.Fatalf("hit rate = %v, want 75", snapshot.Redis.HitRatePercent)
	}
	if snapshot.Redis.LatencyMs != 3 {
		t.Fatalf("redis.latency_ms = %d, want the INFO round trip", snapshot.Redis.LatencyMs)
	}
	if !snapshot.CollectedAt.Equal(sampleClock()) {
		t.Fatalf("collected_at = %s, want the injected clock reading", snapshot.CollectedAt)
	}
}

func TestSnapshot_ProjectsConnectedFlagsAndRuntimeStats(t *testing.T) {
	database := &fakeDatabase{stats: api.DatabaseStats{MaxOpenConnections: 20, InUse: 4}}
	runtime := &fakeRuntime{keys: 42}
	snapshots := newSnapshotWithRuntime(t, database, &fakeRedis{info: api.RedisInfo{Text: redisSampleInfo, LatencyMs: 1}}, runtime)

	snapshot, err := snapshots.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if !snapshot.Database.Connected {
		t.Fatalf("database.connected = false, want true on the ping success path")
	}
	if !snapshot.Redis.Configured || !snapshot.Redis.Connected {
		t.Fatalf("redis = %+v, want configured and connected", snapshot.Redis)
	}
	if snapshot.Redis.Keys != 42 {
		t.Fatalf("redis.keys = %d, want the DBSize read", snapshot.Redis.Keys)
	}
	if runtime.keysCalls != 1 {
		t.Fatalf("runtime calls = %d, want one DBSize read", runtime.keysCalls)
	}
	if snapshot.Status != api.StatusHealthy {
		t.Fatalf("status = %q, want healthy", snapshot.Status)
	}
}

func TestSnapshot_LeavesRuntimeCountersZeroWhenTheRuntimeReadFails(t *testing.T) {
	runtime := &fakeRuntime{keysErr: errors.New("no DBSize")}
	snapshots := newSnapshotWithRuntime(t, &fakeDatabase{}, &fakeRedis{info: api.RedisInfo{Text: redisSampleInfo, LatencyMs: 1}}, runtime)

	snapshot, err := snapshots.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snapshot.Redis.Keys != 0 {
		t.Fatalf("redis.keys = %d, want zero on a failed runtime read", snapshot.Redis.Keys)
	}
	if !snapshot.Redis.Connected {
		t.Fatalf("redis.connected = false, want the INFO read to keep the axis connected")
	}
}

func TestSnapshot_ProjectsTheReadySchema(t *testing.T) {
	schema := &fakeSchema{versions: readySchema()}
	snapshots := newSnapshotWithDeps(t, Deps{
		Database: &fakeDatabase{},
		Redis:    &fakeRedis{info: api.RedisInfo{Text: redisSampleInfo, LatencyMs: 1}},
		Schema:   schema,
	})

	snapshot, err := snapshots.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if schema.calls != 1 {
		t.Fatalf("schema reads = %d, want 1", schema.calls)
	}
	if !snapshot.Schema.Ready {
		t.Fatalf("schema.ready = false, want true when applied equals expected")
	}
	if snapshot.Schema.Current != "00002" || snapshot.Schema.Expected != "00002" {
		t.Fatalf("schema = %+v, want the highest applied and expected versions", snapshot.Schema)
	}
	if snapshot.Schema.Pending == nil || len(snapshot.Schema.Pending) != 0 {
		t.Fatalf("schema.pending = %#v, want an empty non-nil list", snapshot.Schema.Pending)
	}
	if snapshot.Status != api.StatusHealthy {
		t.Fatalf("status = %q, want healthy", snapshot.Status)
	}
}

func TestSnapshot_ProjectsThePendingSchemaAndDegrades(t *testing.T) {
	snapshots := newSnapshotWithDeps(t, Deps{
		Database: &fakeDatabase{},
		Redis:    &fakeRedis{info: api.RedisInfo{Text: redisSampleInfo, LatencyMs: 1}},
		Schema: &fakeSchema{versions: api.SchemaVersions{
			Applied:  []string{"00001", "00003"},
			Expected: []string{"00001", "00002", "00003", "00004"},
		}},
	})

	snapshot, err := snapshots.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snapshot.Schema.Ready {
		t.Fatal("schema.ready = true, want false while versions are pending")
	}
	if snapshot.Schema.Current != "00003" || snapshot.Schema.Expected != "00004" {
		t.Fatalf("schema = %+v, want the highest applied and expected versions", snapshot.Schema)
	}
	if strings.Join(snapshot.Schema.Pending, ",") != "00002,00004" {
		t.Fatalf("schema.pending = %v, want the ascending expected-minus-applied set", snapshot.Schema.Pending)
	}
	if snapshot.Status != api.StatusDegraded {
		t.Fatalf("status = %q, want degraded when the schema is not ready", snapshot.Status)
	}
}

// TestSnapshot_TreatsAnUnwiredSchemaProbeAsNotReady pins the fail-closed rule: a
// deployment that injected no schema probe reads as "not verified", never as
// "up to date", and the empty pending list is still a list.
func TestSnapshot_TreatsAnUnwiredSchemaProbeAsNotReady(t *testing.T) {
	snapshots, err := New(Deps{
		Database: &fakeDatabase{},
		Redis:    &fakeRedis{info: api.RedisInfo{Text: redisSampleInfo, LatencyMs: 1}},
		Now:      sampleClock,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	snapshot, err := snapshots.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snapshot.Schema.Ready {
		t.Fatal("schema.ready = true, want false when no schema probe is wired")
	}
	if snapshot.Schema.Current != "" || snapshot.Schema.Expected != "" {
		t.Fatalf("schema = %+v, want empty version strings", snapshot.Schema)
	}
	if snapshot.Schema.Pending == nil || len(snapshot.Schema.Pending) != 0 {
		t.Fatalf("schema.pending = %#v, want an empty non-nil list", snapshot.Schema.Pending)
	}
	if snapshot.Status != api.StatusDegraded {
		t.Fatalf("status = %q, want degraded", snapshot.Status)
	}
}

func TestSnapshot_TreatsAFailingSchemaReadAsNotReady(t *testing.T) {
	snapshots := newSnapshotWithDeps(t, Deps{
		Database: &fakeDatabase{},
		Redis:    &fakeRedis{info: api.RedisInfo{Text: redisSampleInfo, LatencyMs: 1}},
		Schema:   &fakeSchema{err: errors.New("migrations unavailable")},
	})

	snapshot, err := snapshots.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snapshot.Schema.Ready || snapshot.Schema.Pending == nil {
		t.Fatalf("schema = %+v, want not ready with an empty non-nil pending list", snapshot.Schema)
	}
	if snapshot.Status != api.StatusDegraded {
		t.Fatalf("status = %q, want degraded", snapshot.Status)
	}
}

func TestSnapshot_StatusIsDegradedIsDerivedPurely(t *testing.T) {
	// The snapshot endpoint fails closed on an unwired or failing axis; the
	// aggregate status is still derived from the collected axis facts.
	cases := []struct {
		name            string
		dbConnected     bool
		redisConfigured bool
		redisConnected  bool
		runtimeValid    bool
		schemaReady     bool
		want            api.Status
	}{
		{"healthy", true, true, true, true, true, api.StatusHealthy},
		{"database down", false, true, true, true, true, api.StatusDegraded},
		{"redis not configured", true, false, false, true, true, api.StatusDegraded},
		{"redis disconnected", true, true, false, true, true, api.StatusDegraded},
		{"runtime invalid", true, true, true, false, true, api.StatusDegraded},
		{"schema not ready", true, true, true, true, false, api.StatusDegraded},
		{"nothing answers", false, false, false, false, false, api.StatusDegraded},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := deriveStatus(tc.dbConnected, tc.redisConfigured, tc.redisConnected, tc.runtimeValid, tc.schemaReady); got != tc.want {
				t.Fatalf("status = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSnapshot_RefusesAnUnwiredDatabaseProbe(t *testing.T) {
	snapshots := newSnapshot(t, nil, &fakeRedis{info: api.RedisInfo{Text: redisSampleInfo, LatencyMs: 1}})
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
	snapshots := newSnapshot(t, &fakeDatabase{err: brokenDatabase}, &fakeRedis{info: api.RedisInfo{Text: redisSampleInfo, LatencyMs: 1}})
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

func TestProjectRedisInfo_ToleratesAMissingReply(t *testing.T) {
	empty := projectRedisInfo(api.RedisInfo{})
	if empty.HitRatePercent != 0 || empty.Version != "" || empty.UsedMemoryBytes != 0 {
		t.Fatalf("empty INFO projected %+v, want zero values", empty)
	}
	// A missing measurement still reads as one millisecond, not as "no reading".
	if empty.LatencyMs != 1 {
		t.Fatalf("latency = %d, want 1 on the success path", empty.LatencyMs)
	}
	partial := projectRedisInfo(api.RedisInfo{Text: "used_memory:2048\nkeyspace_hits:not-a-number", LatencyMs: 5})
	if partial.UsedMemoryBytes != 2048 {
		t.Fatalf("used memory = %d, want 2048", partial.UsedMemoryBytes)
	}
	if partial.KeyspaceHits != 0 || partial.HitRatePercent != 0 {
		t.Fatalf("unparsable counters = %+v, want zeros", partial)
	}
	if partial.LatencyMs != 5 {
		t.Fatalf("latency = %d, want the measured round trip", partial.LatencyMs)
	}
}

func TestProjectSchemaVersions_ComparesSets(t *testing.T) {
	cases := []struct {
		name     string
		versions api.SchemaVersions
		want     api.SchemaStats
	}{
		{
			name:     "empty pair reads as ready",
			versions: api.SchemaVersions{Applied: []string{}, Expected: []string{}},
			want:     api.SchemaStats{Current: "", Expected: "", Ready: true, Pending: []string{}},
		},
		{
			name:     "applied ahead of expected is not ready",
			versions: api.SchemaVersions{Applied: []string{"00001", "00002"}, Expected: []string{"00001"}},
			want:     api.SchemaStats{Current: "00002", Expected: "00001", Ready: false, Pending: []string{}},
		},
		{
			name:     "pending sorts ascending",
			versions: api.SchemaVersions{Applied: []string{"00003"}, Expected: []string{"00002", "00003", "00001"}},
			want:     api.SchemaStats{Current: "00003", Expected: "00003", Ready: false, Pending: []string{"00001", "00002"}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := projectSchemaVersions(tc.versions)
			if got.Ready != tc.want.Ready || got.Current != tc.want.Current || got.Expected != tc.want.Expected {
				t.Fatalf("schema = %+v, want %+v", got, tc.want)
			}
			if strings.Join(got.Pending, ",") != strings.Join(tc.want.Pending, ",") {
				t.Fatalf("pending = %v, want %v", got.Pending, tc.want.Pending)
			}
			if got.Pending == nil {
				t.Fatal("pending must be an empty list, never nil")
			}
		})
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

// TestSnapshot_LeavesThePoolZeroWithoutAPoolPort pins the unwired-pool rule: a
// deployment that injected no pool read still reports every other axis, Pool
// stays at its zero value, and the aggregate status is unaffected.
func TestSnapshot_LeavesThePoolZeroWithoutAPoolPort(t *testing.T) {
	snapshots := newSnapshot(t, &fakeDatabase{}, &fakeRedis{info: api.RedisInfo{Text: redisSampleInfo, LatencyMs: 1}})

	snapshot, err := snapshots.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snapshot.Redis.Pool != (api.RedisPoolStats{}) {
		t.Fatalf("redis.pool = %+v, want the zero value when no pool port is wired", snapshot.Redis.Pool)
	}
	if snapshot.Status != api.StatusHealthy {
		t.Fatalf("status = %q, want healthy: an unwired pool read must not degrade the snapshot", snapshot.Status)
	}
}

// TestSnapshot_ProjectsTheRedisPoolCounters pins the mapping of all six client
// pool counters onto the wire shape.
func TestSnapshot_ProjectsTheRedisPoolCounters(t *testing.T) {
	pool := &fakeRedisPool{stats: api.RedisPoolStats{
		TotalConns: 6, IdleConns: 2, PendingRequests: 1, Hits: 120, Misses: 8, Timeouts: 3,
	}}
	snapshots := newSnapshotWithDeps(t, Deps{
		Database:  &fakeDatabase{},
		Redis:     &fakeRedis{info: api.RedisInfo{Text: redisSampleInfo, LatencyMs: 1}},
		RedisPool: pool,
		Schema:    &fakeSchema{versions: readySchema()},
	})

	snapshot, err := snapshots.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	want := api.RedisPoolStats{TotalConns: 6, IdleConns: 2, PendingRequests: 1, Hits: 120, Misses: 8, Timeouts: 3}
	if snapshot.Redis.Pool != want {
		t.Fatalf("redis.pool = %+v, want %+v", snapshot.Redis.Pool, want)
	}
	if pool.calls != 1 {
		t.Fatalf("pool reads = %d, want exactly one read", pool.calls)
	}
	if snapshot.Status != api.StatusHealthy {
		t.Fatalf("status = %q, want healthy", snapshot.Status)
	}
}

// TestSnapshot_FailsOnAFailingPoolRead pins the fail-closed rule: a wired pool
// read that fails is the Redis axis error, never a zero pool.
func TestSnapshot_FailsOnAFailingPoolRead(t *testing.T) {
	broken := errors.New("pool stats unavailable")
	snapshots := newSnapshotWithDeps(t, Deps{
		Database:  &fakeDatabase{},
		Redis:     &fakeRedis{info: api.RedisInfo{Text: redisSampleInfo, LatencyMs: 1}},
		RedisPool: &fakeRedisPool{err: broken},
		Schema:    &fakeSchema{versions: readySchema()},
	})

	_, err := snapshots.Snapshot(context.Background())
	if !errors.Is(err, api.ErrRedisUnavailable) || !errors.Is(err, broken) {
		t.Fatalf("err = %v, want api.ErrRedisUnavailable wrapping the cause", err)
	}
}
