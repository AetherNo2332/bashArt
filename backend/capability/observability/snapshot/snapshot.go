// axis: observability.snapshot | root: T

// Package snapshot enforces the read-only performance snapshot invariant: one
// collection reads the process runtime axis, the database pool, the migration
// state and the Redis INFO reply, and either projects every axis or fails with a
// classified error.
//
// It owns no persistence, no cache and no timer: a snapshot is read on request,
// never polled, and nothing here mutates the process or its backends.
package snapshot

import (
	"context"
	"errors"
	"fmt"
	"time"

	"bashart/backend/capability/observability/api"
)

// databaseProbe is the snapshot's own narrow port over the database pool.
type databaseProbe interface {
	DatabaseStats(ctx context.Context) (api.DatabaseStats, error)
}

// redisProbe is the snapshot's own narrow port over the Redis INFO read.
type redisProbe interface {
	RedisInfo(ctx context.Context) (api.RedisInfo, error)
}

// redisRuntime is the snapshot's own narrow port over the Redis client runtime
// read: the DBSize key count. It mirrors api.RedisKeysReader without naming the
// deps.go port type in this subpackage.
type redisRuntime interface {
	RedisKeys(ctx context.Context) (int64, error)
}

// schemaProbe is the snapshot's own narrow port over the database migration
// state. It mirrors api.SchemaProbe without naming the deps.go port type here.
type schemaProbe interface {
	SchemaVersions(ctx context.Context) (api.SchemaVersions, error)
}

// Deps is the snapshot invariant's dependency statement. The database and Redis
// probes are optional; a nil probe means that axis is not wired. Schema is
// optional too: a nil schema probe reads as "not verified" (fail-closed), never
// as up to date.
type Deps struct {
	Database     databaseProbe
	Redis        redisProbe
	RedisRuntime redisRuntime
	Schema       schemaProbe
	Build        api.BuildSummary
	StartedAt    time.Time
	Now          func() time.Time
}

// T is the snapshot facade. All fields are immutable references, so every method
// is safe for concurrent use.
type T struct {
	database  databaseProbe
	redis     redisProbe
	runtime   redisRuntime
	schema    schemaProbe
	build     api.BuildSummary
	startedAt time.Time
	now       func() time.Time
}

// New validates the clock and freezes the ports.
func New(deps Deps) (*T, error) {
	if deps.Now == nil {
		return nil, errors.New("snapshot: Deps.Now is required")
	}
	startedAt := deps.StartedAt
	if startedAt.IsZero() {
		startedAt = deps.Now()
	}
	return &T{
		database:  deps.Database,
		redis:     deps.Redis,
		runtime:   deps.RedisRuntime,
		schema:    deps.Schema,
		build:     deps.Build,
		startedAt: startedAt,
		now:       deps.Now,
	}, nil
}

// Process returns the axis that needs no external port: the process runtime and
// the static build summary. It always succeeds, so a failing backend never hides
// the process it runs in.
func (t *T) Process() api.ProcessSnapshot {
	collectedAt := t.now()
	return api.ProcessSnapshot{
		CollectedAt: collectedAt,
		Process:     projectRuntime(t.startedAt, collectedAt),
		Build:       t.build,
	}
}

// Snapshot reads every axis and projects them into one snapshot. A missing probe
// is ErrUnavailable and a failing probe keeps its own sentinel; a caller never
// receives a partial snapshot, because zeros read as a healthy backend.
//
// The schema axis is the exception: an unwired or failing schema probe does not
// fail the whole snapshot, it reports Ready=false with an empty version pair, and
// the aggregate status degrades.
func (t *T) Snapshot(ctx context.Context) (api.ObservabilitySnapshot, error) {
	process := t.Process()

	if t.database == nil {
		return api.ObservabilitySnapshot{}, fmt.Errorf("%w: the database probe is not wired", api.ErrUnavailable)
	}
	database, err := t.database.DatabaseStats(ctx)
	if err != nil {
		return api.ObservabilitySnapshot{}, fmt.Errorf("%w: %w", api.ErrDatabaseUnavailable, err)
	}
	// The ping already succeeded, so the pool is connected on this path.
	database.Connected = true

	redisConfigured := t.redis != nil
	if !redisConfigured {
		return api.ObservabilitySnapshot{}, fmt.Errorf("%w: the redis probe is not wired", api.ErrUnavailable)
	}
	info, err := t.redis.RedisInfo(ctx)
	if err != nil {
		return api.ObservabilitySnapshot{}, fmt.Errorf("%w: %w", api.ErrRedisUnavailable, err)
	}
	redis := projectRedisInfo(info)
	redis.Configured = true
	redis.Connected = true
	t.projectRedisRuntime(ctx, &redis)

	schema := t.projectSchema(ctx)

	status := deriveStatus(database.Connected, redis.Configured, redis.Connected, true, schema.Ready)
	return api.ObservabilitySnapshot{
		ProcessSnapshot: process,
		Status:          status,
		Database:        database,
		Redis:           redis,
		Schema:          schema,
	}, nil
}

// projectRedisRuntime fills the DBSize read from the optional runtime port. A
// missing port or a failing runtime read leaves the key count at zero; the INFO
// axis already answered, so a runtime read failure does not degrade the whole
// snapshot.
func (t *T) projectRedisRuntime(ctx context.Context, redis *api.RedisStats) {
	if t.runtime == nil {
		return
	}
	if keys, err := t.runtime.RedisKeys(ctx); err == nil {
		redis.Keys = keys
	}
}

// projectSchema projects the migration state onto the schema axis. An unwired
// probe is treated as not verified, not as up to date: Ready=false with empty
// current / expected and an empty pending list (fail-closed). A failing read
// takes the same shape so the diagnostic page stays readable while the aggregate
// status degrades.
func (t *T) projectSchema(ctx context.Context) api.SchemaStats {
	if t.schema == nil {
		return api.SchemaStats{Pending: []string{}}
	}
	versions, err := t.schema.SchemaVersions(ctx)
	if err != nil {
		return api.SchemaStats{Pending: []string{}}
	}
	return projectSchemaVersions(versions)
}
