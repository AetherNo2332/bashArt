package assembly

import (
	"context"
	"database/sql"
	"net/http"
	"time"

	"bashart/backend/capability/identity"
	"bashart/backend/capability/observability"
	observabilityapi "bashart/backend/capability/observability/api"
	observabilitysurface "bashart/backend/capability/observability/surface/http"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
)

// Compile-time contract bindings between capability/observability and the
// composition root's adapters.
var (
	_ observabilityapi.SnapshotReader  = (*observability.Module)(nil)
	_ observabilityapi.DatabaseProbe   = databasePoolProbe{}
	_ observabilityapi.RedisProbe      = redisInfoProbe{}
	_ observabilityapi.RedisKeysReader = redisRuntimeProbe{}
	_ observabilityapi.RedisPoolReader = redisPoolProbe{}
	_ observabilityapi.SchemaProbe     = schemaProbe{}
)

// RedisPoolStats is the client-side Redis connection-pool snapshot the process
// shell hands to the composition root. It aliases the capability's wire type so
// cmd/ can name the shape without importing a capability api package (guard G2:
// cmd/ reaches assembly/, foundation/, migrations/ and its own subtree only).
type RedisPoolStats = observabilityapi.RedisPoolStats

// ObservabilityDeps carries the process-level read-only probes of the
// administrator performance surface. The database probe is built from the
// Slice1 handle; the process-owned probe inputs are injected here.
type ObservabilityDeps struct {
	// RedisInfo runs one INFO command and returns the raw reply text. A nil
	// function means the driver in use exposes no INFO (the in-process memory
	// commander): the full snapshot then fails closed with 503 instead of
	// reporting an empty Redis axis as healthy.
	RedisInfo func(context.Context) (string, error)
	// RedisDBSize returns the number of keys in the configured logical database
	// (DBSize). A nil function leaves the key count at zero; the capability
	// never fabricates a key-count verdict.
	RedisDBSize func(context.Context) (int64, error)
	// RedisPool reads the client connection-pool counters of this process. The
	// read is the driver's own in-memory pool accounting: no round trip and no
	// failure mode, which is why it is a plain function instead of an IO port.
	// A nil function leaves the pool port unwired: the snapshot then reports a
	// zero pool and the aggregate status ignores the axis.
	RedisPool func() RedisPoolStats
	// Version, Revision and BuildTime describe the running process image. Empty
	// strings report "unknown" rather than a zero value.
	Version   string
	Revision  string
	BuildTime string
	// StartedAt is the process start instant behind the uptime. A zero value
	// degrades to the moment the capability was built.
	StartedAt time.Time
}

// databasePoolProbe adapts the process *sql.DB pool and the dialect-aware
// handle to the read port. The capability never sees database/sql; every counter
// is copied as-is, the ping round trip and the on-disk size are measured here.
type databasePoolProbe struct {
	db     *sql.DB
	handle *sqldb.DB
}

// DatabaseStats returns the pool counters, the database size plus one ping. A
// failing ping or size read is an error so the snapshot never reports an idle
// pool or an empty database as healthy.
func (p databasePoolProbe) DatabaseStats(ctx context.Context) (observabilityapi.DatabaseStats, error) {
	if p.db == nil || p.handle == nil {
		return observabilityapi.DatabaseStats{}, observabilityapi.ErrUnavailable
	}
	started := time.Now()
	if err := p.db.PingContext(ctx); err != nil {
		return observabilityapi.DatabaseStats{}, err
	}
	size, err := p.handle.DatabaseBytes(ctx)
	if err != nil {
		return observabilityapi.DatabaseStats{}, err
	}
	stats := p.db.Stats()
	latencyMs := time.Since(started).Milliseconds()
	if latencyMs < 1 {
		latencyMs = 1
	}
	return observabilityapi.DatabaseStats{
		PingLatencyMs:      latencyMs,
		MaxOpenConnections: stats.MaxOpenConnections,
		OpenConnections:    stats.OpenConnections,
		InUse:              stats.InUse,
		Idle:               stats.Idle,
		WaitCount:          stats.WaitCount,
		WaitDurationMs:     stats.WaitDuration.Milliseconds(),
		MaxIdleClosed:      stats.MaxIdleClosed,
		MaxLifetimeClosed:  stats.MaxLifetimeClosed,
		DatabaseBytes:      size,
	}, nil
}

// redisInfoProbe adapts the process Redis client's INFO command to the read
// port. The measured round trip is the INFO command this diagnostic path
// depends on, not a separate PING.
type redisInfoProbe struct {
	info func(context.Context) (string, error)
}

// RedisInfo returns the raw INFO reply plus its round trip. The projection stays
// in the capability.
func (p redisInfoProbe) RedisInfo(ctx context.Context) (observabilityapi.RedisInfo, error) {
	if p.info == nil {
		return observabilityapi.RedisInfo{}, observabilityapi.ErrUnavailable
	}
	started := time.Now()
	text, err := p.info(ctx)
	if err != nil {
		return observabilityapi.RedisInfo{}, err
	}
	latencyMs := time.Since(started).Milliseconds()
	if latencyMs < 1 {
		latencyMs = 1
	}
	return observabilityapi.RedisInfo{Text: text, LatencyMs: latencyMs}, nil
}

// redisRuntimeProbe adapts the optional DBSize read onto the Redis runtime port.
type redisRuntimeProbe struct {
	dbSize func(context.Context) (int64, error)
}

// RedisKeys returns the DBSize of the configured logical database.
func (p redisRuntimeProbe) RedisKeys(ctx context.Context) (int64, error) {
	if p.dbSize == nil {
		return 0, nil
	}
	return p.dbSize(ctx)
}

// redisPoolProbe adapts the local pool snapshot onto the Redis pool read port.
// The counters describe the connections this process opened, not a server
// metric: the driver keeps them in memory, so the adapter sends no command and
// the read has no failure mode.
type redisPoolProbe struct {
	stats func() RedisPoolStats
}

// RedisPool returns one copy of the local counters. The error is always nil:
// reading the pool is memory accounting, not IO.
func (p redisPoolProbe) RedisPool(context.Context) (observabilityapi.RedisPoolStats, error) {
	return p.stats(), nil
}

// observabilityRedisPool decides the pool port of one process: an injected read
// becomes the adapter, an absent read leaves the port nil so the snapshot
// reports a zero pool instead of a fabricated one.
func observabilityRedisPool(read func() RedisPoolStats) observabilityapi.RedisPoolReader {
	if read == nil {
		return nil
	}
	return redisPoolProbe{stats: read}
}

// schemaProbe reads the applied and expected migration version sets from the
// process database. The capability never imports the migration package: this
// adapter fills the sets, and the projection compares them.
type schemaProbe struct {
	db *sql.DB
}

// SchemaVersions returns the applied and expected version sets of this process.
func (p schemaProbe) SchemaVersions(ctx context.Context) (observabilityapi.SchemaVersions, error) {
	if p.db == nil {
		return observabilityapi.SchemaVersions{}, observabilityapi.ErrUnavailable
	}
	versions, err := migrations.ReadVersions(ctx, p.db)
	if err != nil {
		return observabilityapi.SchemaVersions{}, err
	}
	return observabilityapi.SchemaVersions{Applied: versions.Applied, Expected: versions.Expected}, nil
}

// wireObservability builds the read-only performance module and its surface.
// Every route is GET: the capability performs no write and clears no cache.
func wireObservability(deps Slice1Deps, handle *sqldb.DB, now func() time.Time, auth *identity.Module) (http.Handler, error) {
	var redisProbe observabilityapi.RedisProbe
	if deps.Observability.RedisInfo != nil {
		redisProbe = redisInfoProbe{info: deps.Observability.RedisInfo}
	}
	var redisRuntime observabilityapi.RedisKeysReader
	if deps.Observability.RedisDBSize != nil {
		redisRuntime = redisRuntimeProbe{dbSize: deps.Observability.RedisDBSize}
	}
	redisPool := observabilityRedisPool(deps.Observability.RedisPool)
	module, err := observability.New(observabilityapi.Deps{
		Database:     databasePoolProbe{db: deps.DB, handle: handle},
		Redis:        redisProbe,
		RedisRuntime: redisRuntime,
		RedisPool:    redisPool,
		Schema:       schemaProbe{db: deps.DB},
		Build: observabilityapi.BuildSummary{
			Version:        deps.Observability.Version,
			Revision:       deps.Observability.Revision,
			BuildTime:      deps.Observability.BuildTime,
			DatabaseDriver: deps.SQLDialect,
		},
		StartedAt: deps.Observability.StartedAt,
		Now:       now,
	})
	if err != nil {
		return nil, errclass.Wrap(errclass.ClassInternal, "assembly.observability", "observability module wiring failed", err)
	}
	handler, err := observabilitysurface.New(observabilitysurface.Deps{
		Snapshots: module,
		Authorize: adminActor(auth),
	})
	if err != nil {
		return nil, errclass.Wrap(errclass.ClassInternal, "assembly.observability.surface", "observability http wiring failed", err)
	}
	return handler, nil
}
