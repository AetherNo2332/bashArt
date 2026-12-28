// axis: none

package api

import (
	"context"
	"time"
)

// DatabaseProbe reads the connection pool of the process database handle. The
// composition root implements it over its own *sql.DB; the capability never sees
// database/sql, a driver type or a pool implementation.
type DatabaseProbe interface {
	// DatabaseStats returns the cumulative pool counters, the database size plus
	// one ping round trip. A failed ping or size read is an error: the snapshot
	// never reports a zero pool or an empty database as healthy.
	DatabaseStats(ctx context.Context) (DatabaseStats, error)
}

// RedisProbe reads the raw INFO reply of the process Redis server. The text is
// evidence, not a DTO: the projection belongs to the capability, so the adapter
// runs exactly one command and a test can replay a recorded reply.
type RedisProbe interface {
	// RedisInfo returns the `INFO` reply text (server, clients, memory and stats
	// sections) plus its round trip. An unreachable server is an error, never an
	// empty reply.
	RedisInfo(ctx context.Context) (RedisInfo, error)
}

// RedisKeysReader is the client-side runtime read port of the Redis axis. The
// adapter supplies the DBSize read over the client, while the capability never
// imports the driver. A probe that implements no such read leaves the key count
// at zero; it never fabricates it.
type RedisKeysReader interface {
	// RedisKeys returns the number of keys in the configured logical database
	// (DBSize).
	RedisKeys(ctx context.Context) (int64, error)
}

// RedisPoolReader is the client-side connection pool read port of the Redis
// axis. The composition root implements it over the go-redis driver's own pool
// statistics; the capability never imports the driver or its pool type.
//
// A nil port means the pool read is not wired: the snapshot leaves Pool at its
// zero value and the aggregate status ignores it, because an unwired read is a
// deployment fact rather than a failing backend. A wired port that returns an
// error fails the snapshot exactly like a failing RedisProbe, so the wire never
// carries a fabricated zero pool.
type RedisPoolReader interface {
	// RedisPool returns the instantaneous pool state plus its cumulative
	// request counters.
	RedisPool(ctx context.Context) (RedisPoolStats, error)
}

// SchemaProbe reads the migration state of the process database. The capability
// never imports the migration package: the composition root fills the sets from
// its own migration registry, and the projection compares them.
type SchemaProbe interface {
	// SchemaVersions returns the applied and expected version sets. A failed read
	// is an error, never an empty pair that would read as up to date.
	SchemaVersions(ctx context.Context) (SchemaVersions, error)
}

// Deps is the complete dependency statement of the observability capability:
// the read-only probes, the static build summary, the process start instant and
// the clock. There is no option bag and no post-construction injection.
//
// Every probe is optional: a nil probe means that axis is not wired, and the
// snapshot answers with the classified ErrUnavailable instead of reporting zeros
// as if the backend were healthy. A nil schema probe is the exception that does
// not fail the snapshot: the schema axis then reports Ready=false (fail-closed),
// because the process subset and the other axes stay readable without it.
type Deps struct {
	Database DatabaseProbe
	Redis    RedisProbe
	// RedisRuntime is the optional DBSize read over the Redis axis. Nil means
	// the adapter exposes no such read; the key count stays zero.
	RedisRuntime RedisKeysReader
	// RedisPool is the optional client connection pool read. Nil means the pool
	// is not wired: Pool stays zero and the aggregate status ignores it.
	RedisPool RedisPoolReader
	// Schema is the optional migration-state read. Nil means not verified, so the
	// schema axis reports Ready=false instead of up to date.
	Schema SchemaProbe
	// Build is the static build and wiring summary.
	Build BuildSummary
	// StartedAt is the process start instant used for the uptime. A zero value
	// means "the moment New ran".
	StartedAt time.Time
	// Now is the clock of collected_at. Required, so a test reads a fixed
	// timestamp instead of the wall clock.
	Now func() time.Time
}
