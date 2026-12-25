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

// wireObservability builds the read-only performance module and its surface.
// Every route is GET: the capability performs no write and clears no cache.
func wireObservability(deps Slice1Deps, now func() time.Time, auth *identity.Module) (http.Handler, error) {
	var redisProbe observabilityapi.RedisProbe
	if deps.Observability.RedisInfo != nil {
		redisProbe = redisInfoProbe{info: deps.Observability.RedisInfo}
	}
	module, err := observability.New(observabilityapi.Deps{
		Database:  databasePoolProbe{db: deps.DB},
		Redis:     redisProbe,
		Build:     observabilityapi.BuildSummary{DatabaseDriver: deps.SQLDialect},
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
