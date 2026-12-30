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
)

// Compile-time contract bindings between capability/observability and the
// composition root's adapters.
var (
	_ observabilityapi.SnapshotReader = (*observability.Module)(nil)
	_ observabilityapi.DatabaseProbe  = databasePoolProbe{}
	_ observabilityapi.RedisProbe     = redisInfoProbe{}
)

// ObservabilityDeps carries the process-level read-only probes of the
// administrator performance surface. The database probe is built from the
// Slice1 handle; only the two process-owned inputs are injected here.
type ObservabilityDeps struct {
	// RedisInfo runs one INFO command and returns the raw reply text. A nil
	// function means the driver in use exposes no INFO (the in-process memory
	// commander): the full snapshot then fails closed with 503 instead of
	// reporting an empty Redis axis as healthy.
	RedisInfo func(context.Context) (string, error)
	// RedisDBSize returns the number of keys in the configured logical database
	// (DBSize). A nil function leaves the key count at zero; the capability
	// never fabricates a pool or key-count verdict.
	RedisDBSize func(context.Context) (int64, error)
	// Version, Revision and BuildTime describe the running process image. Empty
	// strings report "unknown" rather than a zero value.
	Version   string
	Revision  string
	BuildTime string
	// StartedAt is the process start instant behind the uptime. A zero value
	// degrades to the moment the capability was built.
	StartedAt time.Time
}

// databasePoolProbe adapts the process *sql.DB pool to the read port. The
// capability never sees database/sql; every counter is copied as-is and the
// ping round trip is measured here.
type databasePoolProbe struct {
	db *sql.DB
}

// DatabaseStats returns the pool counters plus one ping. A failing ping is an
// error so the snapshot never reports an idle pool as healthy.
func (p databasePoolProbe) DatabaseStats(ctx context.Context) (observabilityapi.DatabaseStats, error) {
	if p.db == nil {
		return observabilityapi.DatabaseStats{}, observabilityapi.ErrUnavailable
	}
	started := time.Now()
	if err := p.db.PingContext(ctx); err != nil {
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
	}, nil
}

// redisInfoProbe adapts the process RESP client's INFO command to the read port.
type redisInfoProbe struct {
	info func(context.Context) (string, error)
}

// RedisInfo returns the raw INFO reply. The projection stays in the capability.
func (p redisInfoProbe) RedisInfo(ctx context.Context) (string, error) {
	if p.info == nil {
		return "", observabilityapi.ErrUnavailable
	}
	return p.info(ctx)
}

// redisRuntimeProbe adapts the optional DBSize read onto the richer Redis
// runtime port. Pool counters stay zero: the in-process client tracks no
// connection pool, so the capability reports zero rather than a fabricated
// pool verdict.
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

// RedisPool returns the client pool counters. The current RESP client owns a
// single dialed connection and tracks no pool, so every counter is zero.
func (p redisRuntimeProbe) RedisPool(_ context.Context) (observabilityapi.RedisPoolStats, error) {
	return observabilityapi.RedisPoolStats{}, nil
}

// wireObservability builds the read-only performance module and its surface.
// Every route is GET: the capability performs no write and clears no cache.
func wireObservability(deps Slice1Deps, now func() time.Time, auth *identity.Module) (http.Handler, error) {
	var redisProbe observabilityapi.RedisProbe
	if deps.Observability.RedisInfo != nil {
		redisProbe = redisInfoProbe{info: deps.Observability.RedisInfo}
	}
	var redisRuntime observabilityapi.RedisRuntimeStats
	if deps.Observability.RedisDBSize != nil {
		redisRuntime = redisRuntimeProbe{dbSize: deps.Observability.RedisDBSize}
	}
	module, err := observability.New(observabilityapi.Deps{
		Database:  databasePoolProbe{db: deps.DB},
		Redis:     redisProbe,
		RedisRuntime: redisRuntime,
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
